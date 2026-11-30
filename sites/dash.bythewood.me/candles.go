package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// The candle sheet a card opens into. The strip's spark endpoint only carries
// closes, so this asks v8/finance/chart for one symbol's full candles, and only
// while somebody has a sheet open.

const chartURL = "https://query1.finance.yahoo.com/v8/finance/chart/"

const barSeconds = 300

// The VIX has no volume on Yahoo, and VWAP and every volume rule need it.
func candleInstrument(key string) (Instrument, bool) {
	for _, in := range instruments {
		if in.Key == key && in.Key != "vix" {
			return in, true
		}
	}
	return Instrument{}, false
}

type rawBar struct {
	t          int64
	o, h, l, c float64
	v          float64
}

type window struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

type chartData struct {
	bars    []rawBar
	periods []window
}

type chartPayload struct {
	Chart struct {
		Result []struct {
			Meta struct {
				TradingPeriods json.RawMessage `json:"tradingPeriods"`
			} `json:"meta"`
			Timestamp  []int64 `json:"timestamp"`
			Indicators struct {
				Quote []struct {
					Open   []*float64 `json:"open"`
					High   []*float64 `json:"high"`
					Low    []*float64 `json:"low"`
					Close  []*float64 `json:"close"`
					Volume []*float64 `json:"volume"`
				} `json:"quote"`
			} `json:"indicators"`
		} `json:"result"`
	} `json:"chart"`
}

// parseChart keeps every bar with all four prices. Yahoo writes a null for a
// slot nothing traded in, and a missing volume is read as none.
func parseChart(p chartPayload) (chartData, error) {
	if len(p.Chart.Result) == 0 || len(p.Chart.Result[0].Indicators.Quote) == 0 {
		return chartData{}, errors.New("yahoo chart: no series in response")
	}
	r := p.Chart.Result[0]
	q := r.Indicators.Quote[0]
	at := func(xs []*float64, i int) (float64, bool) {
		if i >= len(xs) || xs[i] == nil || math.IsNaN(*xs[i]) {
			return 0, false
		}
		return *xs[i], true
	}
	var d chartData
	for i, t := range r.Timestamp {
		o, ok1 := at(q.Open, i)
		h, ok2 := at(q.High, i)
		l, ok3 := at(q.Low, i)
		c, ok4 := at(q.Close, i)
		if !ok1 || !ok2 || !ok3 || !ok4 {
			continue
		}
		v, _ := at(q.Volume, i)
		d.bars = append(d.bars, rawBar{t: t, o: o, h: h, l: l, c: c, v: v})
	}
	// Regular hours come as a list of one window a day, and a range with extended
	// hours sends another shape, which leaves the clock to decide.
	var days [][]window
	if json.Unmarshal(r.Meta.TradingPeriods, &days) == nil {
		for _, day := range days {
			if len(day) > 0 {
				d.periods = append(d.periods, window{day[0].Start, day[len(day)-1].End})
			}
		}
	}
	return d, nil
}

func fetchChart(ctx context.Context, g *Guard, symbol, rng string) (chartData, error) {
	q := url.Values{}
	q.Set("range", rng)
	q.Set("interval", "5m")
	q.Set("includePrePost", "false")
	var p chartPayload
	if err := getJSON(ctx, g, "yahoochart", chartURL+url.PathEscape(symbol)+"?"+q.Encode(), &p); err != nil {
		return chartData{}, err
	}
	return parseChart(p)
}

// sessionOf is the stretch the sheet draws around the bar at t. An index gets
// its exchange session, which also catches a half day. Anything that trades
// round the clock gets the strip's 4am to 8pm day.
func sessionOf(in Instrument, t int64, periods []window) window {
	if in.Future == "" {
		start := dayStart(time.Unix(t, 0))
		axis := dayAxis(start)
		return window{axis.start, max(axis.end, t+barSeconds)}
	}
	for _, p := range periods {
		if t >= p.Start && t <= p.End {
			return p
		}
	}
	axis := dayAxis(dayStart(time.Unix(t, 0)))
	return window{axis.open, axis.bell}
}

func (w window) slots() int {
	return int((w.End - w.Start + barSeconds - 1) / barSeconds)
}

// A half day ends on a bar stamped at the close itself, which belongs to the
// candle before it.
func barsIn(raw []rawBar, w window) []Bar {
	var out []Bar
	for _, r := range raw {
		if r.t == w.End && len(out) > 0 {
			o := &out[len(out)-1]
			o.H, o.L, o.C, o.V = math.Max(o.H, r.h), math.Min(o.L, r.l), r.c, o.V+r.v
			continue
		}
		if r.t >= w.Start && r.t < w.End {
			out = append(out, Bar{T: r.t, Slot: int((r.t - w.Start) / barSeconds), O: r.o, H: r.h, L: r.l, C: r.c, V: r.v})
		}
	}
	return out
}

// previousClose is the print a session is measured from. An index's is the last
// bar before it opened, and the rest take the 4pm before their 4am start.
func previousClose(in Instrument, raw []rawBar, w window) float64 {
	cut := w.Start - 1
	if in.Future == "" {
		cut = lastBell(time.Unix(w.Start, 0)).Unix()
	}
	var prev float64
	for _, r := range raw {
		if r.t > cut {
			break
		}
		prev = r.c
	}
	return prev
}

// pastSessions splits sixty days of bars into the sessions before the current
// one, oldest first.
func pastSessions(in Instrument, raw []rawBar, periods []window, current window) []window {
	var out []window
	seen := map[int64]bool{}
	for _, r := range raw {
		w := sessionOf(in, r.t, periods)
		if w.Start >= current.Start || seen[w.Start] {
			continue
		}
		seen[w.Start] = true
		out = append(out, w)
	}
	return out
}

// baseline is what a normal session looks like for one symbol, built once a
// day off the last sixty days of five minute bars, as far back as Yahoo goes.
type baseline struct {
	session int64
	normal  []float64

	// How each rule did over those sessions, by candle size and type, as hits
	// and times seen.
	records map[int]map[string][2]int
}

var candleSteps = []int{5, 15}

func buildBaseline(in Instrument, d chartData, current window) *baseline {
	b := &baseline{session: current.Start, records: map[int]map[string][2]int{}}
	sessions := pastSessions(in, d.bars, d.periods, current)

	sums, counts := make([]float64, current.slots()), make([]float64, current.slots())
	days := make([][]Bar, 0, len(sessions))
	for _, w := range sessions {
		bars := barsIn(d.bars, w)
		days = append(days, bars)
		for _, x := range bars {
			if x.Slot < len(sums) {
				sums[x.Slot] += x.V
				counts[x.Slot]++
			}
		}
	}
	b.normal = make([]float64, len(sums))
	for i := range sums {
		if counts[i] > 0 {
			b.normal[i] = sums[i] / counts[i]
		}
	}

	for _, step := range candleSteps {
		rec := map[string][2]int{}
		k := step / 5
		for i, bars := range days {
			agg := aggregate(bars, k)
			prev := 0.0
			if in.Future != "" {
				prev = previousClose(in, d.bars, sessions[i])
			}
			p := detect(agg, normalFor(b.normal, agg, k), prev, orBarsFor(in, step))
			for _, m := range p.Marks {
				r := rec[m.Type]
				r[1]++
				if hit, ok := followThrough(agg, m, 30/step); ok {
					if hit {
						r[0]++
					}
				} else if leans[m.Type] != 0 {
					r[1]--
				}
				rec[m.Type] = r
			}
		}
		b.records[step] = rec
	}
	return b
}

func normalFor(normal []float64, bars []Bar, k int) []float64 {
	if len(normal) == 0 {
		return nil
	}
	out := make([]float64, len(bars))
	for i, b := range bars {
		for s := b.Slot * k; s < (b.Slot+1)*k && s < len(normal); s++ {
			out[i] += normal[s]
		}
	}
	return out
}

func orBarsFor(in Instrument, step int) int {
	if in.Future == "" {
		return 0
	}
	return 30 / step
}

// CandleView is one sheet, everything the browser draws.
type CandleView struct {
	Key      string            `json:"key"`
	Label    string            `json:"label"`
	Symbol   string            `json:"symbol"`
	Decimals int               `json:"decimals"`
	Step     int               `json:"step"`
	Start    int64             `json:"start"`
	Slots    int               `json:"slots"`
	Previous float64           `json:"previous"`
	Bars     []Bar             `json:"bars"`
	VWAP     []float64         `json:"vwap"`
	Normal   []float64         `json:"normal"`
	ORHigh   float64           `json:"or_high"`
	ORLow    float64           `json:"or_low"`
	ORBars   int               `json:"or_bars"`
	Lunch    []int             `json:"lunch"`
	Marks    []Reading         `json:"marks"`
	Records  map[string][2]int `json:"records"`
	Day      string            `json:"day"`
	Live     bool              `json:"live"`
	Updated  string            `json:"updated"`
	Session  string            `json:"session"`

	// The last candle is still printing, so it's drawn and no rule reads it.
	Forming bool `json:"forming"`
}

func buildView(in Instrument, d chartData, base *baseline, step int, now time.Time) (CandleView, error) {
	if len(d.bars) == 0 {
		return CandleView{}, errors.New("no bars")
	}
	last := d.bars[len(d.bars)-1]
	w := sessionOf(in, last.t, d.periods)
	k := step / 5
	bars := aggregate(barsIn(d.bars, w), k)
	if len(bars) == 0 {
		return CandleView{}, errors.New("no bars in session")
	}

	v := CandleView{
		Key: in.Key, Label: in.Label, Symbol: in.Cash, Decimals: in.Decimals, Step: step,
		Start: w.Start, Slots: (w.slots() + k - 1) / k, Bars: bars,
		Previous: previousClose(in, d.bars, w), ORBars: orBarsFor(in, step),
		Day:     time.Unix(w.Start, 0).In(easternTime()).Format("Mon Jan 2"),
		Updated: now.In(easternTime()).Format("3:04pm"),
		Records: map[string][2]int{},
	}
	v.Live = now.Unix() < w.End && now.Unix()-last.t < 20*60
	v.Session = "24H"
	if in.Future != "" {
		v.Session = "REGULAR SESSION"
		// 12:00 to 1:30, the stretch most desks are away and volume dries up.
		v.Lunch = []int{150 / step, 240 / step}
	}

	var normal []float64
	if base != nil && base.session == w.Start {
		normal = normalFor(base.normal, bars, k)
		v.Records = base.records[step]
	}
	v.Normal = normal

	prev := 0.0
	if in.Future != "" {
		prev = v.Previous
	}
	closed := len(bars)
	if end := w.Start + int64((bars[closed-1].Slot+1)*step*60); end > now.Unix() {
		v.Forming, closed = true, closed-1
	}
	p := detect(bars[:closed], normal, prev, v.ORBars)
	v.VWAP, v.ORHigh, v.ORLow = vwapOf(bars), p.ORH, p.ORL
	for _, m := range p.Marks {
		v.Marks = append(v.Marks, reading(m, v, p))
	}
	return v, nil
}

// candleBook holds the last fetch and the baseline per symbol, so ten open
// sheets still cost one request upstream.
type candleBook struct {
	g     *Guard
	fetch func(ctx context.Context, symbol, rng string) (chartData, error)

	mu      sync.Mutex
	entries map[string]*candleEntry
}

type candleEntry struct {
	mu        sync.Mutex
	data      chartData
	fetched   time.Time
	base      *baseline
	baseTried time.Time
}

func newCandleBook(g *Guard) *candleBook {
	b := &candleBook{g: g, entries: map[string]*candleEntry{}}
	b.fetch = func(ctx context.Context, symbol, rng string) (chartData, error) {
		return fetchChart(ctx, g, symbol, rng)
	}
	return b
}

func (b *candleBook) entry(key string) *candleEntry {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.entries[key]
	if !ok {
		e = &candleEntry{}
		b.entries[key] = e
	}
	return e
}

// Yahoo's edge caches for ten seconds, and a session that's shut doesn't need
// asking about more than every few minutes.
func (e *candleEntry) stale(now time.Time) bool {
	if e.fetched.IsZero() || len(e.data.bars) == 0 {
		return true
	}
	age := now.Sub(e.fetched)
	if now.Unix()-e.data.bars[len(e.data.bars)-1].t > 30*60 {
		return age > 5*time.Minute
	}
	return age > 30*time.Second
}

func (b *candleBook) view(ctx context.Context, in Instrument, step int, now time.Time) (CandleView, error) {
	e := b.entry(in.Key)
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.stale(now) {
		d, err := b.fetch(ctx, in.Cash, "5d")
		switch {
		case err == nil && len(d.bars) > 0:
			e.data, e.fetched = d, now
		case len(e.data.bars) == 0:
			if err == nil {
				err = errors.New("no bars")
			}
			return CandleView{}, err
		}
	}

	last := e.data.bars[len(e.data.bars)-1]
	w := sessionOf(in, last.t, e.data.periods)
	if (e.base == nil || e.base.session != w.Start) && now.Sub(e.baseTried) > 10*time.Minute {
		e.baseTried = now
		if d, err := b.fetch(ctx, in.Cash, "60d"); err == nil {
			e.base = buildBaseline(in, d, w)
		}
	}
	return buildView(in, e.data, e.base, step, now)
}

func (s *site) candles(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	in, ok := candleInstrument(r.PathValue("key"))
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "no candles for that card"})
		return
	}
	step := 5
	if r.URL.Query().Get("step") == "15" {
		step = 15
	}

	// One sheet's fetch is every sheet's, so a closed tab mustn't cancel it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 25*time.Second)
	defer cancel()
	v, err := s.candleBook.view(ctx, in, step, time.Now())
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Yahoo didn't answer, try again in a minute"})
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}
