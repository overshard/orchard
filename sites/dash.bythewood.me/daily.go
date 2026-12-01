package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The chart a market card opens into, a year of daily closes with the moves
// worth explaining marked on it. Spark takes every card's symbol in one call,
// so the whole set costs one request a half hour.

const dailyEvery = 30 * time.Minute

type daySeries struct {
	closes []float64
	times  []int64
}

func fetchDaily(ctx context.Context, g *Guard) (map[string]daySeries, error) {
	var symbols []string
	for _, in := range instruments {
		symbols = append(symbols, in.Cash)
	}
	q := url.Values{}
	q.Set("symbols", strings.Join(symbols, ","))
	q.Set("range", "1y")
	q.Set("interval", "1d")

	var payload sparkPayload
	if err := getJSON(ctx, g, "yahoo", sparkURL+"?"+q.Encode(), &payload); err != nil {
		return nil, err
	}
	out := map[string]daySeries{}
	for _, r := range payload.Spark.Result {
		if len(r.Response) == 0 || len(r.Response[0].Indicators.Quote) == 0 {
			continue
		}
		var d daySeries
		ts := r.Response[0].Timestamp
		for i, c := range r.Response[0].Indicators.Quote[0].Close {
			if c != nil && i < len(ts) {
				d.closes = append(d.closes, *c)
				d.times = append(d.times, ts[i])
			}
		}
		if len(d.closes) > 0 {
			out[r.Symbol] = d
		}
	}
	return out, nil
}

func (s *Store) refreshDaily(ctx context.Context, g *Guard) {
	series, err := fetchDaily(ctx, g)
	if err != nil {
		pollFailed(ctx, "daily", "market", err)
		return
	}
	s.mu.Lock()
	s.daily = series
	s.mu.Unlock()
	if s.moves == nil {
		return
	}
	s.moves.addDays(series["^GSPC"], time.Now())
	if !s.spikesBooked {
		q := url.Values{}
		q.Set("range", "60d")
		if d, err := fetchIntraday(ctx, g, "ES=F", q); err == nil {
			s.moves.backfillSpikes(d, series["^VIX"], time.Now())
			s.spikesBooked = true
		}
	}
}

// marketWide is the cards a move on the S&P means something on. Gold, crude
// and bitcoin have their own reasons and get the chart without the marks.
func marketWide(key string) bool {
	switch key {
	case "sp500", "dow", "nasdaq", "russell", "vix":
		return true
	}
	return false
}

func chartInstrument(key string) (Instrument, bool) {
	for _, in := range instruments {
		if in.Key == key {
			return in, true
		}
	}
	return Instrument{}, false
}

// ChartView is one sheet. Points are a day's unix time and its close.
type ChartView struct {
	Key      string       `json:"key"`
	Label    string       `json:"label"`
	Symbol   string       `json:"symbol"`
	Decimals int          `json:"decimals"`
	Points   [][2]float64 `json:"points"`
	Moves    []Move       `json:"moves"`
	Marked   bool         `json:"marked"`
	Intraday bool         `json:"intraday"`
}

func (s *site) chart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	in, ok := chartInstrument(r.PathValue("key"))
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "no chart for that card"})
		return
	}
	if q := r.URL.Query(); q.Get("range") == "5d" || q.Has("day") {
		s.intraday(w, r, in)
		return
	}
	s.store.mu.RLock()
	d := s.store.daily[in.Cash]
	s.store.mu.RUnlock()
	if len(d.closes) == 0 {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Yahoo hasn't answered yet, try again in a minute"})
		return
	}

	v := ChartView{Key: in.Key, Label: in.Label, Symbol: in.Cash, Decimals: in.Decimals, Moves: []Move{}}
	for i, c := range d.closes {
		v.Points = append(v.Points, [2]float64{float64(d.times[i]), c})
	}
	if marketWide(in.Key) && s.store.moves != nil {
		v.Marked = true
		v.Moves = s.store.moves.since(d.times[0])
	}
	_ = json.NewEncoder(w).Encode(v)
}
