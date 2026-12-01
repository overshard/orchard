package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// The 1D and 5D views and a past day's drill down draw five minute closes from
// 4am to 8pm, the same span as the cards. An index draws its future, since the
// cash index has nothing outside the session and a spike there still counts.

const (
	intradayFresh = 5 * time.Minute

	// Yahoo serves five minute bars this far back and no further.
	intradayReach = 59 * 24 * time.Hour
)

type intradayPayload struct {
	Chart struct {
		Result []struct {
			Timestamp  []int64 `json:"timestamp"`
			Indicators struct {
				Quote []struct {
					Close []*float64 `json:"close"`
				} `json:"quote"`
			} `json:"indicators"`
		} `json:"result"`
	} `json:"chart"`
}

func intradaySymbol(in Instrument) string {
	if in.Future != "" {
		return in.Future
	}
	return in.Cash
}

// inDay keeps the bars between 4am and 8pm New York on their own day.
func inDay(t int64) bool {
	ny := time.Unix(t, 0).In(easternTime())
	mins := ny.Hour()*60 + ny.Minute()
	return mins >= 4*60 && mins <= 20*60
}

func fetchIntraday(ctx context.Context, g *Guard, symbol string, q url.Values) (daySeries, error) {
	q.Set("interval", "5m")
	q.Set("includePrePost", "true")
	var p intradayPayload
	if err := getJSON(ctx, g, "yahoochart", chartURL+url.PathEscape(symbol)+"?"+q.Encode(), &p); err != nil {
		return daySeries{}, err
	}
	if len(p.Chart.Result) == 0 || len(p.Chart.Result[0].Indicators.Quote) == 0 {
		return daySeries{}, errors.New("yahoo chart: no series in response")
	}
	r := p.Chart.Result[0]
	var d daySeries
	for i, c := range r.Indicators.Quote[0].Close {
		if c == nil || math.IsNaN(*c) || i >= len(r.Timestamp) || !inDay(r.Timestamp[i]) {
			continue
		}
		d.closes = append(d.closes, *c)
		d.times = append(d.times, r.Timestamp[i])
	}
	if len(d.closes) == 0 {
		return daySeries{}, errors.New("yahoo chart: no bars")
	}
	return d, nil
}

const chartURL = "https://query1.finance.yahoo.com/v8/finance/chart/"

// intradayBook caches a fetch per symbol and span, so every open sheet shares
// one request in five minutes. A past day doesn't change and keeps for a day.
type intradayBook struct {
	g     *Guard
	fetch func(ctx context.Context, symbol string, q url.Values) (daySeries, error)

	mu      sync.Mutex
	entries map[string]intradayEntry
}

type intradayEntry struct {
	data    daySeries
	fetched time.Time
	keep    time.Duration
}

func newIntradayBook(g *Guard) *intradayBook {
	b := &intradayBook{g: g, entries: map[string]intradayEntry{}}
	b.fetch = func(ctx context.Context, symbol string, q url.Values) (daySeries, error) {
		return fetchIntraday(ctx, g, symbol, q)
	}
	return b
}

// get is the last five days, or one past day when day is set.
func (b *intradayBook) get(ctx context.Context, symbol string, day time.Time, now time.Time) (daySeries, error) {
	key, keep := symbol+":5d", intradayFresh
	q := url.Values{}
	if day.IsZero() {
		q.Set("range", "5d")
	} else {
		key = symbol + ":" + day.Format("2006-01-02")
		q.Set("period1", strconv.FormatInt(day.Unix(), 10))
		q.Set("period2", strconv.FormatInt(day.Add(24*time.Hour).Unix(), 10))
		if now.Sub(day) > 30*time.Hour {
			keep = 24 * time.Hour
		}
	}

	b.mu.Lock()
	e, ok := b.entries[key]
	b.mu.Unlock()
	if ok && now.Sub(e.fetched) < e.keep {
		return e.data, nil
	}
	d, err := b.fetch(ctx, symbol, q)
	if err != nil {
		if ok {
			return e.data, nil
		}
		return daySeries{}, err
	}
	b.mu.Lock()
	b.entries[key] = intradayEntry{data: d, fetched: now, keep: keep}
	b.mu.Unlock()
	return d, nil
}

func (s *site) intraday(w http.ResponseWriter, r *http.Request, in Instrument) {
	now := time.Now()
	var day time.Time
	if v := r.URL.Query().Get("day"); v != "" {
		d, err := time.ParseInLocation("2006-01-02", v, easternTime())
		if err != nil || now.Sub(d) > intradayReach || d.After(now) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Five minute bars only go back about sixty days"})
			return
		}
		day = d
	}

	// One sheet's fetch is every sheet's, so a closed tab mustn't cancel it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
	defer cancel()
	symbol := intradaySymbol(in)
	d, err := s.intradayBook.get(ctx, symbol, day, now)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Yahoo didn't answer, try again in a minute"})
		return
	}

	label := in.Label
	if in.Future != "" {
		label = in.FutureLabel
	}
	v := ChartView{Key: in.Key, Label: label, Symbol: symbol, Decimals: in.Decimals, Moves: []Move{}, Intraday: true}
	for i, c := range d.closes {
		v.Points = append(v.Points, [2]float64{float64(d.times[i]), c})
	}
	if marketWide(in.Key) && s.store.moves != nil {
		v.Marked = true
		v.Moves = s.store.moves.since(d.times[0])
	}
	_ = json.NewEncoder(w).Encode(v)
}
