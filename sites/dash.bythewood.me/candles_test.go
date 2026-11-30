package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func loadChart(t *testing.T) chartData {
	t.Helper()
	raw, err := os.ReadFile("testdata/chart_gspc_5d.json")
	if err != nil {
		t.Fatal(err)
	}
	var p chartPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	d, err := parseChart(p)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func spxCandles() Instrument {
	in, _ := candleInstrument("sp500")
	return in
}

// The day after Thanksgiving shuts at 1pm, and Yahoo's own session hours are
// what put the right edge there.
func TestSessionFollowsYahooHours(t *testing.T) {
	d := loadChart(t)
	if len(d.bars) < 300 || len(d.periods) != 5 {
		t.Fatalf("%d bars, %d periods", len(d.bars), len(d.periods))
	}
	w := sessionOf(spxCandles(), d.bars[len(d.bars)-1].t, d.periods)
	start := time.Unix(w.Start, 0).In(easternTime())
	end := time.Unix(w.End, 0).In(easternTime())
	if start.Format("Mon 15:04") != "Fri 09:30" || end.Format("15:04") != "13:00" {
		t.Errorf("session %s to %s", start, end)
	}
	if w.slots() != 42 {
		t.Errorf("%d slots", w.slots())
	}
}

func TestViewIsTheLastSession(t *testing.T) {
	d := loadChart(t)
	now := time.Date(2026, 11, 30, 8, 0, 0, 0, easternTime())
	v, err := buildView(spxCandles(), d, nil, 5, now)
	if err != nil {
		t.Fatal(err)
	}
	if v.Day != "Fri Nov 27" || v.Live {
		t.Errorf("day %q live %v", v.Day, v.Live)
	}
	if len(v.Bars) == 0 || len(v.Bars) > v.Slots || len(v.VWAP) != len(v.Bars) {
		t.Errorf("%d bars, %d slots, %d vwap", len(v.Bars), v.Slots, len(v.VWAP))
	}
	// The previous close is the last bar of the session before, not anything
	// from the morning of the day it opens.
	var before rawBar
	for _, b := range d.bars {
		if b.t < v.Start {
			before = b
		}
	}
	if v.Previous != before.c || v.Previous == 0 {
		t.Errorf("previous %v, want %v", v.Previous, before.c)
	}

	v15, err := buildView(spxCandles(), d, nil, 15, now)
	if err != nil {
		t.Fatal(err)
	}
	if v15.Slots != 14 || v15.ORBars != 2 || v15.Bars[0].Slot != 0 || v15.Bars[len(v15.Bars)-1].C != d.bars[len(d.bars)-1].c {
		t.Errorf("15m view has %d slots, %d opening bars", v15.Slots, v15.ORBars)
	}
}

// The newest candle during the session is still printing, and a rule that read
// it could fire and then take it back.
func TestFormingCandleIsNotRead(t *testing.T) {
	d := loadChart(t)
	d.bars = d.bars[:len(d.bars)-20]
	last := d.bars[len(d.bars)-1]
	v, err := buildView(spxCandles(), d, nil, 5, time.Unix(last.t+60, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !v.Forming || len(v.VWAP) != len(v.Bars) {
		t.Fatalf("forming %v, %d vwap for %d bars", v.Forming, len(v.VWAP), len(v.Bars))
	}
	for _, m := range v.Marks {
		if m.At >= len(v.Bars)-1 {
			t.Errorf("%s read the forming candle", m.Type)
		}
	}
}

// A replay shows each mark at the candle it appears on live, which only holds
// if no rule ever reads a candle past the one it's on.
func TestRulesNeverLookAhead(t *testing.T) {
	d := loadChart(t)
	for _, w := range pastSessions(spxCandles(), d.bars, d.periods, window{Start: 1 << 62}) {
		bars := barsIn(d.bars, w)
		full := detect(bars, nil, 0, 6)
		for n := 1; n <= len(bars); n++ {
			part := detect(bars[:n], nil, 0, 6)
			var want []Mark
			for _, m := range full.Marks {
				if m.At < n {
					want = append(want, m)
				}
			}
			if !slices.Equal(part.Marks, want) {
				t.Fatalf("session %d, first %d bars: %v, want %v", w.Start, n, part.Marks, want)
			}
		}
	}
}

type barSpec struct{ o, h, l, c, v float64 }

func barsOf(specs []barSpec) []Bar {
	out := make([]Bar, len(specs))
	for i, s := range specs {
		out[i] = Bar{T: int64(i) * barSeconds, Slot: i, O: s.o, H: s.h, L: s.l, C: s.c, V: s.v}
	}
	return out
}

// drift is n quiet candles stepping by d from p.
func drift(p, d float64, n int) []barSpec {
	var out []barSpec
	for range n {
		next := p + d
		out = append(out, barSpec{p, max(p, next) + 0.3, min(p, next) - 0.3, next, 100})
		p = next
	}
	return out
}

func types(p Patterns) []string {
	var out []string
	for _, m := range p.Marks {
		out = append(out, m.Type)
	}
	return out
}

func TestShootingStarAndEngulfing(t *testing.T) {
	specs := drift(100, 1, 14)
	specs = append(specs,
		barSpec{114, 120, 113.8, 114.6, 100},
		barSpec{114.8, 115, 109.5, 110, 100},
	)
	got := types(detect(barsOf(specs), nil, 0, 0))
	if !slices.Contains(got, "star") || !slices.Contains(got, "bearengulf") {
		t.Errorf("marks %v", got)
	}
}

func TestHammer(t *testing.T) {
	specs := append(drift(120, -1, 14), barSpec{105.6, 106.4, 100, 106.2, 100})
	if got := types(detect(barsOf(specs), nil, 0, 0)); !slices.Contains(got, "hammer") {
		t.Errorf("marks %v", got)
	}
}

// A break of VWAP that comes back the next candle is a whipsaw, and one that
// holds two candles is a real loss of it.
func TestVWAPCrosses(t *testing.T) {
	specs := drift(100, 0.2, 10)
	specs = append(specs,
		barSpec{102, 102.2, 99, 99.2, 100},
		barSpec{99.2, 103, 99, 102.8, 100},
	)
	specs = append(specs, drift(102.8, 0, 3)...)
	specs = append(specs, barSpec{102.8, 103, 97, 97.5, 100})
	specs = append(specs, drift(97.5, -0.2, 4)...)
	got := types(detect(barsOf(specs), nil, 0, 0))
	if !slices.Contains(got, "whipsaw") || !slices.Contains(got, "lost") {
		t.Errorf("marks %v", got)
	}
}

// Volume is measured against what a normal session does in that slot, so the
// open's heavy volume isn't a spike and a quiet slot's double is.
func TestVolumeAgainstTheNormalSession(t *testing.T) {
	specs := drift(100, 0.1, 20)
	specs[0].v, specs[15].v = 500, 300
	normal := make([]float64, 20)
	for i := range normal {
		normal[i] = 100
	}
	normal[0] = 500
	p := detect(barsOf(specs), normal, 0, 0)
	var at []int
	for _, m := range p.Marks {
		if m.Type == "vol" {
			at = append(at, m.Bar)
		}
	}
	if !slices.Equal(at, []int{15}) {
		t.Errorf("spikes at %v", at)
	}
}

func TestOpeningRangeBreakout(t *testing.T) {
	specs := []barSpec{{100, 101, 99, 100.5, 300}, {100.5, 101.2, 100, 100.8, 300}}
	specs = append(specs, barSpec{100.8, 103, 100.7, 102.8, 400})
	normal := []float64{300, 300, 150}
	p := detect(barsOf(specs), normal, 0, 2)
	if got := types(p); !slices.Equal(got, []string{"orbup"}) || p.ORH != 101.2 {
		t.Errorf("marks %v, range high %v", got, p.ORH)
	}
}

func TestAggregateKeepsSlots(t *testing.T) {
	bars := barsOf(drift(100, 1, 7))
	bars = slices.Delete(bars, 1, 2)
	agg := aggregate(bars, 3)
	if len(agg) != 3 || agg[0].O != 100 || agg[0].C != 103 || agg[2].Slot != 2 || agg[0].V != 200 {
		t.Errorf("%+v", agg)
	}
}

func TestBaselineCountsEachRule(t *testing.T) {
	d := loadChart(t)
	w := sessionOf(spxCandles(), d.bars[len(d.bars)-1].t, d.periods)
	b := buildBaseline(spxCandles(), d, w)
	// Yahoo leaves the opening candle's volume at zero on an index.
	if len(b.normal) != w.slots() || b.normal[1] == 0 {
		t.Fatalf("normal %v", b.normal)
	}
	for _, step := range candleSteps {
		for typ, r := range b.records[step] {
			if r[0] > r[1] || r[1] < 0 {
				t.Errorf("%dm %s record %v", step, typ, r)
			}
		}
	}
}

// The same rule CONDITIONS lives by, a sheet that tells you what to do will
// do it at the worst moment.
func TestReadingsNeverSayWhatToDo(t *testing.T) {
	bars := barsOf(drift(100, 1, 12))
	v := CandleView{Bars: bars, Decimals: 2, Step: 5, Previous: 99, Lunch: []int{1, 3}}
	p := Patterns{ORH: 103, ORL: 99}
	banned := regexp.MustCompile(`\b(BUY|SELL|SHOULD|MUST|NOW IS)\b`)
	for _, typ := range []string{"gapup", "gapdown", "orbup", "orbdown", "star", "hammer", "doji", "bearengulf", "bullengulf", "whipsaw", "lost", "reclaim", "vol"} {
		r := reading(Mark{Type: typ, Bar: 2, At: 4, Gap: 0.004, RV: 2.5, Level: 103, From: 1}, v, p)
		for _, s := range []string{r.Title, r.Short, r.What, r.Means, r.Trust, r.Side, r.Group} {
			if s == "" {
				t.Errorf("%s has an empty field: %+v", typ, r)
			}
			if banned.MatchString(strings.ToUpper(s)) || strings.ContainsAny(s, "—–;") {
				t.Errorf("%s says %q", typ, s)
			}
		}
	}
}

func TestCandlesEndpoint(t *testing.T) {
	d := loadChart(t)
	book := newCandleBook(nil)
	calls := 0
	book.fetch = func(_ context.Context, symbol, rng string) (chartData, error) {
		calls++
		return d, nil
	}
	s := &site{candleBook: book}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/candles/{key}", s.candles)

	for _, c := range []struct {
		path string
		code int
	}{{"/api/candles/vix", 404}, {"/api/candles/nope", 404}, {"/api/candles/sp500", 200}, {"/api/candles/sp500?step=15", 200}} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", c.path, nil))
		if rec.Code != c.code || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s answered %d, %q", c.path, rec.Code, rec.Header().Get("Cache-Control"))
		}
	}
	// The 5d fetch and the 60d baseline once, then the cache for the second sheet.
	if calls != 2 {
		t.Errorf("%d upstream calls", calls)
	}
}
