package main

import (
	"encoding/json"
	"log/slog"
	"math"
	"os"
	"slices"
	"sync"
	"time"
)

// A move is a stretch of the S&P worth explaining: half a percent or more inside
// half an hour, or a session that closed 1.5% or more off the one before. The
// explainer in explain.go works out why and the daily chart marks it.

const (
	spikeSpan  = 30 * 60
	spikeFloor = 0.5
	bigDay     = 1.5

	// How far back each poll looks, so a spike that fell between two idle
	// polls is still caught.
	spikeLook = 2 * 60 * 60
)

// The floor rises with the VIX, since half a percent in half an hour is a
// jolt on a calm day and an ordinary stretch with the VIX at 35.
func spikeThreshold(vix float64) float64 {
	return max(spikeFloor, spikeFloor*vix/20)
}

type Move struct {
	ID     string  `json:"id"`
	Kind   string  `json:"kind"`
	Day    string  `json:"day"`
	Start  int64   `json:"start"`
	End    int64   `json:"end"`
	From   float64 `json:"from"`
	To     float64 `json:"to"`
	Pct    float64 `json:"pct"`
	Symbol string  `json:"symbol"`

	// pending while the explainer still owes it a look, then clear, partial or
	// unclear by what the sources could say.
	State string `json:"state"`
	Text  string `json:"text"`
	Links []Link `json:"links"`

	Tries     int     `json:"tries"`
	Next      int64   `json:"next"`
	Explained float64 `json:"explained,omitempty"`
}

func (m Move) up() bool { return m.To >= m.From }

func pctOf(from, to float64) float64 {
	if from == 0 {
		return 0
	}
	return math.Round((to/from-1)*10000) / 100
}

func nyDay(t int64) string {
	return time.Unix(t, 0).In(easternTime()).Format("2006-01-02")
}

type moveBook struct {
	mu    sync.Mutex
	path  string
	moves []Move
}

func openMoves(path string) *moveBook {
	b := &moveBook{path: path}
	raw, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(raw, &b.moves); err != nil {
			slog.Warn("moves.json unreadable", slog.String("component", "moves"), slog.Any("err", err))
		}
	}
	return b
}

func (b *moveBook) save() {
	if b.path == "" {
		return
	}
	raw, err := json.Marshal(b.moves)
	if err == nil {
		err = os.WriteFile(b.path+".tmp", raw, 0o644)
	}
	if err == nil {
		err = os.Rename(b.path+".tmp", b.path)
	}
	if err != nil {
		slog.Warn("moves not saved", slog.String("component", "moves"), slog.Any("err", err))
	}
}

// findSpike is the biggest move between two bars no more than half an hour
// apart, ending inside the last look.
func findSpike(closes []float64, times []int64, now int64, threshold float64) (int, int, bool) {
	best, bi, bj := 0.0, 0, 0
	for j := range closes {
		if times[j] < now-spikeLook {
			continue
		}
		for i := j - 1; i >= 0 && times[j]-times[i] <= spikeSpan; i-- {
			if closes[i] == 0 {
				continue
			}
			if p := math.Abs(closes[j]/closes[i]-1) * 100; p >= threshold && p > best {
				best, bi, bj = p, i, j
			}
		}
	}
	return bi, bj, best > 0
}

// spikesIn is every spike in a run of bars, overlapping ones and all, for
// addSpike to fold together.
func spikesIn(closes []float64, times []int64, threshold func(t int64) float64) [][2]int {
	var out [][2]int
	for j := range closes {
		best, bi := 0.0, -1
		for i := j - 1; i >= 0 && times[j]-times[i] <= spikeSpan; i-- {
			if closes[i] == 0 {
				continue
			}
			if p := math.Abs(closes[j]/closes[i]-1) * 100; p >= threshold(times[j]) && p > best {
				best, bi = p, i
			}
		}
		if bi >= 0 {
			out = append(out, [2]int{bi, j})
		}
	}
	return out
}

// backfillSpikes books the spikes in the five minute bars Yahoo still has, on
// the futures since they cover the whole 4am to 8pm day. Today is left to watch.
func (b *moveBook) backfillSpikes(d daySeries, vix daySeries, now time.Time) {
	vixOn := map[string]float64{}
	for i, t := range vix.times {
		vixOn[nyDay(t)] = vix.closes[i]
	}
	today := nyDay(now.Unix())
	threshold := func(t int64) float64 { return spikeThreshold(vixOn[nyDay(t)]) }
	for _, s := range spikesIn(d.closes, d.times, threshold) {
		i, j := s[0], s[1]
		if nyDay(d.times[j]) == today || nyDay(d.times[i]) != nyDay(d.times[j]) {
			continue
		}
		b.addSpike(Move{Symbol: "ES=F", Start: d.times[i], End: d.times[j], From: d.closes[i], To: d.closes[j]}, now)
	}
}

// watch reads the S&P the strip just fetched, the cash index in the session and
// the future outside it.
func (b *moveBook) watch(quotes map[string]Quote, now time.Time) {
	symbol := "ES=F"
	if session, _ := equitySession(now); session == "regular" {
		symbol = "^GSPC"
	}
	q, ok := quotes[symbol]
	if !ok || len(q.Closes) != len(q.Times) {
		return
	}
	i, j, ok := findSpike(q.Closes, q.Times, now.Unix(), spikeThreshold(quotes["^VIX"].Price))
	if !ok {
		return
	}
	b.addSpike(Move{Symbol: symbol, Start: q.Times[i], End: q.Times[j],
		From: q.Closes[i], To: q.Closes[j]}, now)
}

// addSpike folds a spike into one already on the book that it overlaps in the
// same direction, since a slide over an hour is one story and not four.
func (b *moveBook) addSpike(m Move, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	m.Kind, m.Pct = "spike", pctOf(m.From, m.To)
	for k := range b.moves {
		e := &b.moves[k]
		if e.Kind != "spike" || e.up() != m.up() || e.Symbol != m.Symbol ||
			m.Start > e.End+spikeSpan || m.End < e.Start-spikeSpan {
			continue
		}
		if m.Start < e.Start {
			e.Start, e.From = m.Start, m.From
		}
		if m.End > e.End {
			e.End, e.To = m.End, m.To
		}
		e.Pct = pctOf(e.From, e.To)
		// A move that has grown half a percent past what was explained is a
		// different story, or at least a bigger one.
		if e.State != "pending" && math.Abs(e.Pct)-math.Abs(e.Explained) >= spikeFloor {
			e.State, e.Tries, e.Next = "pending", 0, now.Unix()
		}
		b.save()
		return
	}
	m.ID = "spike-" + time.Unix(m.Start, 0).UTC().Format("20060102T1504")
	m.Day = nyDay(m.Start)
	m.State, m.Next, m.Links = "pending", now.Unix(), []Link{}
	b.moves = append(b.moves, m)
	slog.Info("market spike", slog.String("component", "moves"), slog.String("id", m.ID), slog.Float64("pct", m.Pct))
	b.save()
}

// addDays books every big session in the year of daily closes that has
// finished, which on the first run is the backfill.
func (b *moveBook) addDays(d daySeries, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	today := nyDay(now.Unix())
	ny := now.In(easternTime())
	closed := ny.Hour()*60+ny.Minute() >= 16*60+10
	added := false
	for i := 1; i < len(d.closes); i++ {
		p := pctOf(d.closes[i-1], d.closes[i])
		day := nyDay(d.times[i])
		if math.Abs(p) < bigDay || (day == today && !closed) {
			continue
		}
		id := "day-" + day
		if slices.ContainsFunc(b.moves, func(m Move) bool { return m.ID == id }) {
			continue
		}
		at, _ := time.ParseInLocation("2006-01-02", day, easternTime())
		b.moves = append(b.moves, Move{ID: id, Kind: "day", Day: day, Symbol: "^GSPC",
			Start: at.Add(9*time.Hour + 30*time.Minute).Unix(), End: at.Add(16 * time.Hour).Unix(),
			From: d.closes[i-1], To: d.closes[i], Pct: p, State: "pending", Links: []Link{}})
		added = true
	}
	if added {
		b.save()
	}
}

// next is the move the explainer owes a look soonest. A spike goes first since
// it's news now, and the newest day before the older ones.
func (b *moveBook) next(now time.Time) (Move, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var pick *Move
	for k := range b.moves {
		m := &b.moves[k]
		if m.State != "pending" || m.Next > now.Unix() {
			continue
		}
		if pick == nil || sooner(*m, *pick) {
			pick = m
		}
	}
	if pick == nil {
		return Move{}, false
	}
	return *pick, true
}

func sooner(a, b Move) bool {
	if (a.Kind == "spike") != (b.Kind == "spike") {
		return a.Kind == "spike"
	}
	return a.End > b.End
}

func (b *moveBook) settle(id string, f func(*Move)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for k := range b.moves {
		if b.moves[k].ID == id {
			f(&b.moves[k])
			b.save()
			return
		}
	}
}

func (b *moveBook) since(from int64) []Move {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []Move{}
	for _, m := range b.moves {
		if m.End >= from {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b Move) int { return int(b.End - a.End) })
	return out
}
