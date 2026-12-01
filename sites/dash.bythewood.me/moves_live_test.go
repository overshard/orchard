package main

import (
	"context"
	"os"
	"testing"
	"time"
)

// MOVES_LIVE=1 explains the newest big S&P day for real, or the one in
// MOVES_DAY, against the feeds and the gateway in LLM_URL with LLM_KEY. It
// spends a few cents.
func TestMovesLive(t *testing.T) {
	if os.Getenv("MOVES_LIVE") != "1" {
		t.Skip("set MOVES_LIVE=1")
	}
	g := NewGuard(t.TempDir())
	ctx := context.Background()
	series, err := fetchDaily(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	b := &moveBook{}
	b.addDays(series["^GSPC"], time.Now())
	for _, x := range b.moves {
		t.Logf("%s %.2f%%", x.Day, x.Pct)
	}
	m, ok := b.next(time.Now())
	if want := os.Getenv("MOVES_DAY"); want != "" {
		for _, x := range b.moves {
			if x.Day == want {
				m, ok = x, true
			}
		}
	}
	if !ok {
		t.Fatal("no big day")
	}
	x := &Explainer{guard: g, model: NewModel(os.Getenv("LLM_URL"), os.Getenv("LLM_KEY")), book: b}
	ev := x.feeds(ctx, m, time.Now())
	t.Logf("%s %.2f%%, %d free sources", m.Day, m.Pct, len(ev))
	x.explain(ctx, m, time.Now())
	for _, e := range b.moves {
		if e.ID == m.ID {
			t.Logf("%s: %s", e.State, e.Text)
			for _, l := range e.Links {
				t.Logf("  %s %s", l.Source, l.Title)
			}
		}
	}
}
