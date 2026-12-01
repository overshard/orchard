package main

import (
	"context"
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// flat is n five minute bars at p ending at end.
func flat(n int, p float64, end int64) ([]float64, []int64) {
	closes, times := make([]float64, n), make([]int64, n)
	for i := range n {
		closes[i], times[i] = p, end-int64(n-1-i)*300
	}
	return closes, times
}

func TestFindSpike(t *testing.T) {
	now := time.Date(2026, 12, 1, 14, 0, 0, 0, easternTime()).Unix()
	for _, c := range []struct {
		name  string
		drop  float64
		over  int
		found bool
	}{
		{"half a percent in twenty minutes", 0.006, 4, true},
		{"too small", 0.004, 4, false},
		{"too slow", 0.006, 9, false},
	} {
		closes, times := flat(30, 6000, now)
		for k := 1; k <= c.over; k++ {
			closes[len(closes)-1-c.over+k] = 6000 * (1 - c.drop*float64(k)/float64(c.over))
		}
		_, _, ok := findSpike(closes, times, now, spikeThreshold(18))
		if ok != c.found {
			t.Errorf("%s: found %t", c.name, ok)
		}
	}
}

func TestSpikeThresholdRisesWithTheVIX(t *testing.T) {
	if got := spikeThreshold(15); got != 0.5 {
		t.Errorf("VIX 15 threshold %v", got)
	}
	if got := spikeThreshold(40); got != 1.0 {
		t.Errorf("VIX 40 threshold %v", got)
	}
}

func TestOverlappingSpikesAreOneMove(t *testing.T) {
	b := &moveBook{}
	now := time.Date(2026, 12, 1, 14, 0, 0, 0, easternTime())
	at := now.Unix()
	b.addSpike(Move{Symbol: "^GSPC", Start: at - 1800, End: at - 900, From: 6000, To: 5965}, now)
	b.addSpike(Move{Symbol: "^GSPC", Start: at - 1200, End: at, From: 5990, To: 5950}, now)
	b.addSpike(Move{Symbol: "^GSPC", Start: at - 600, End: at, From: 5950, To: 5990}, now)
	if len(b.moves) != 2 {
		t.Fatalf("%d moves, want the two drops as one and the bounce", len(b.moves))
	}
	m := b.moves[0]
	if m.From != 6000 || m.To != 5950 || m.Pct != -0.83 {
		t.Errorf("merged drop %v to %v, %v%%", m.From, m.To, m.Pct)
	}
}

func TestBigDaysAreBookedOnceTheyClose(t *testing.T) {
	b := &moveBook{}
	day := func(d int) int64 { return time.Date(2026, 11, d, 9, 30, 0, 0, easternTime()).Unix() }
	series := daySeries{closes: []float64{6000, 6010, 5900, 5905, 6000}, times: []int64{day(23), day(24), day(25), day(26), day(30)}}

	b.addDays(series, time.Date(2026, 11, 30, 15, 0, 0, 0, easternTime()))
	if len(b.moves) != 1 || b.moves[0].ID != "day-2026-11-25" {
		t.Fatalf("got %+v, want only the 25th before today's close", b.moves)
	}
	b.addDays(series, time.Date(2026, 11, 30, 16, 30, 0, 0, easternTime()))
	b.addDays(series, time.Date(2026, 11, 30, 17, 0, 0, 0, easternTime()))
	if len(b.moves) != 2 || b.moves[1].ID != "day-2026-11-30" || b.moves[1].Pct != 1.61 {
		t.Fatalf("got %+v, want the 30th once", b.moves)
	}
}

func TestMovesSurviveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "moves.json")
	b := openMoves(path)
	now := time.Now()
	b.addSpike(Move{Symbol: "ES=F", Start: now.Unix() - 600, End: now.Unix(), From: 6000, To: 6040}, now)
	if got := openMoves(path).since(0); len(got) != 1 || got[0].State != "pending" {
		t.Fatalf("reloaded %+v", got)
	}
}

type moveGateway struct {
	searches []string
	answers  []moveAnswer
	prompts  []string
}

func (g *moveGateway) Structured(_ context.Context, _, user string, _ map[string]any, _ int, out any) error {
	g.prompts = append(g.prompts, user)
	a := g.answers[0]
	if len(g.answers) > 1 {
		g.answers = g.answers[1:]
	}
	raw, _ := json.Marshal(a)
	return json.Unmarshal(raw, out)
}

func (g *moveGateway) Search(_ context.Context, query string, _ []string) ([]Hit, error) {
	g.searches = append(g.searches, query)
	return []Hit{{Title: "Stocks slide after tariff post", URL: "https://example.com/" + query, Snippet: "Stocks fell after a post on tariffs on China."}}, nil
}

func explainOnce(t *testing.T, kind string, gw *moveGateway) Move {
	t.Helper()
	b := &moveBook{}
	now := time.Date(2026, 12, 1, 14, 0, 0, 0, easternTime())
	b.moves = []Move{{ID: "m", Kind: kind, Day: "2026-12-01", Symbol: "^GSPC", Start: now.Unix() - 1200,
		End: now.Unix(), From: 6000, To: 5960, Pct: -0.67, State: "pending", Links: []Link{}}}
	x := &Explainer{guard: NewGuard(t.TempDir()), model: gw, book: b,
		free: func(context.Context, Move, time.Time) []evidence { return nil }}
	x.explain(context.Background(), b.moves[0], now)
	return b.moves[0]
}

// The feeds had nothing, the news sites only suggested a cause and the wider
// search tied it down, so it took both searches.
func TestExplainClimbsTheLevels(t *testing.T) {
	gw := &moveGateway{answers: []moveAnswer{
		{Verdict: "partial", Line: "Stocks fell after a post on tariffs.", Cites: []int{1}},
		{Verdict: "clear", Line: "Stocks fell after a post on tariffs on China.", Cites: []int{2, 9}},
	}}
	m := explainOnce(t, "spike", gw)
	if len(gw.searches) != 2 {
		t.Errorf("%d searches, want 2", len(gw.searches))
	}
	if m.State != "clear" || len(m.Links) != 1 || m.Explained != -0.67 {
		t.Errorf("settled %+v", m)
	}
	if !strings.Contains(gw.prompts[0], "between 1:40 PM and 2:00 PM ET on Tuesday, December 1, 2026") {
		t.Errorf("prompt %q", gw.prompts[0])
	}
}

// A spike the news hasn't caught up with is looked at again, and a line naming
// something its sources don't have is never shown.
func TestUnexplainedSpikeWaitsForTheNews(t *testing.T) {
	gw := &moveGateway{answers: []moveAnswer{{Verdict: "clear", Line: "Stocks fell after Nvidia warned.", Cites: []int{1}}}}
	m := explainOnce(t, "spike", gw)
	if m.State != "pending" || m.Text != "" || m.Tries != 1 || m.Next <= m.End {
		t.Errorf("settled %+v", m)
	}
}

func TestUnexplainedDayIsSaidPlainly(t *testing.T) {
	gw := &moveGateway{answers: []moveAnswer{{Verdict: "unclear"}}}
	m := explainOnce(t, "day", gw)
	if m.State != "unclear" || m.Text != "" || len(m.Links) != 0 {
		t.Errorf("settled %+v", m)
	}
}

func TestIntradayIsCachedFiveMinutes(t *testing.T) {
	b := newIntradayBook(NewGuard(t.TempDir()))
	calls := 0
	b.fetch = func(context.Context, string, url.Values) (daySeries, error) {
		calls++
		return daySeries{closes: []float64{1}, times: []int64{1}}, nil
	}
	now := time.Now()
	for _, at := range []time.Duration{0, 4 * time.Minute, 6 * time.Minute} {
		if _, err := b.get(context.Background(), "ES=F", time.Time{}, now.Add(at)); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Errorf("%d fetches over six minutes, want 2", calls)
	}
	old := now.AddDate(0, 0, -10)
	for _, at := range []time.Duration{0, 6 * time.Hour} {
		_, _ = b.get(context.Background(), "ES=F", old, now.Add(at))
	}
	if calls != 3 {
		t.Errorf("a past day was fetched %d times, want once", calls-2)
	}
}

// A slide over an hour that would cross the threshold at several bars is one
// spike, and a day's VIX raises that day's threshold.
func TestBackfillFoldsASlideIntoOneSpike(t *testing.T) {
	day := time.Date(2026, 11, 20, 10, 0, 0, 0, easternTime())
	closes, times := flat(40, 7100, day.Add(2*time.Hour).Unix())
	for k := 10; k < 25; k++ {
		closes[k] = 7100 * (1 - 0.0012*float64(k-9))
	}
	for k := 25; k < 40; k++ {
		closes[k] = closes[24]
	}
	b := &moveBook{}
	calm := daySeries{closes: []float64{18}, times: []int64{day.Unix()}}
	b.backfillSpikes(daySeries{closes: closes, times: times}, calm, day.AddDate(0, 0, 3))
	if len(b.moves) != 1 || b.moves[0].Pct > -1.7 {
		t.Fatalf("got %+v, want one spike for the whole slide", b.moves)
	}
	b = &moveBook{}
	wild := daySeries{closes: []float64{80}, times: []int64{day.Unix()}}
	b.backfillSpikes(daySeries{closes: closes, times: times}, wild, day.AddDate(0, 0, 3))
	if len(b.moves) != 0 {
		t.Errorf("a VIX of 80 still marked %d spikes", len(b.moves))
	}
}
