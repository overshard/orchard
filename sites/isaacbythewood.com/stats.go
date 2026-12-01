package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	statusID       = "a40ff31d-18b0-49c3-9a36-deb02c909204"
	analyticsID    = "30e69c06-9beb-4283-8919-8c7a686ab013"
	statsInterval  = 5 * time.Minute
	statsFetchWait = 10 * time.Second
)

// The sibling container first, then the public site for a local checkout.
var (
	statusSummarySources = []string{
		"http://orchard-status:8000/" + statusID + "/summary.json",
		"https://status.bythewood.me/" + statusID + "/summary.json",
	}
	analyticsSummarySources = []string{
		"http://orchard-analytics:8000/" + analyticsID + "/summary.json",
		"https://analytics.bythewood.me/" + analyticsID + "/summary.json",
	}
)

type statusSummary struct {
	Status  int64     `json:"status"`
	AvgMS   int64     `json:"avg_ms"`
	Up30    *float64  `json:"up30"`
	HourP50 []float64 `json:"hour_p50"`
	HourUp  []float64 `json:"hour_up"`
	Days    []struct {
		Kind   string  `json:"kind"`
		Uptime float64 `json:"uptime"`
	} `json:"days"`
	Scores *struct {
		Performance   int64 `json:"Performance"`
		Accessibility int64 `json:"Accessibility"`
		BestPractices int64 `json:"Best practices"`
		SEO           int64 `json:"SEO"`
	} `json:"scores"`
}

type analyticsSummary struct {
	Days      int      `json:"days"`
	Visitors  int64    `json:"visitors"`
	PageViews int64    `json:"page_views"`
	Daily     []int64  `json:"daily"`
	LCP       *float64 `json:"lcp_p75"`
	LCPGood   float64  `json:"lcp_good"`
	LCPPoor   float64  `json:"lcp_poor"`
}

// Reading is one paper tag on the menu's painting strip.
type Reading struct {
	Key, Value, Unit, Note string
	Chart                  template.HTML
}

// StatsCache keeps the last good summaries from status and analytics and is
// safe for concurrent use.
type StatsCache struct {
	mu        sync.RWMutex
	status    *statusSummary
	analytics *analyticsSummary
	client    *http.Client
}

func NewStatsCache() *StatsCache {
	return &StatsCache{client: &http.Client{Timeout: statsFetchWait}}
}

func (c *StatsCache) Start(ctx context.Context) {
	go func() {
		c.refresh(ctx)
		ticker := time.NewTicker(statsInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.refresh(ctx)
			}
		}
	}()
}

func (c *StatsCache) refresh(ctx context.Context) {
	var st statusSummary
	if fetchFirst(ctx, c.client, statusSummarySources, &st) {
		c.mu.Lock()
		c.status = &st
		c.mu.Unlock()
	}
	var an analyticsSummary
	if fetchFirst(ctx, c.client, analyticsSummarySources, &an) {
		c.mu.Lock()
		c.analytics = &an
		c.mu.Unlock()
	}
}

func fetchFirst(ctx context.Context, client *http.Client, sources []string, into any) bool {
	for _, src := range sources {
		err := fetchJSON(ctx, client, src, into)
		if err == nil {
			return true
		}
		slog.Info("menu stats", slog.Any("source", src), slog.Any("err", err))
	}
	return false
}

func fetchJSON(ctx context.Context, client *http.Client, url string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "isaacbythewood.com")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(into)
}

// Readings always has one slot per strip, all empty until both summaries have
// arrived so the strip shows the painting alone instead of half a set of tags.
func (c *StatsCache) Readings() []Reading {
	c.mu.RLock()
	st, an := c.status, c.analytics
	c.mu.RUnlock()
	out := make([]Reading, 6)
	if st != nil && an != nil {
		copy(out, buildReadings(st, an))
	}
	return out
}

func buildReadings(st *statusSummary, an *analyticsSummary) []Reading {
	out := make([]Reading, 0, 6)

	state := "up right now"
	if st.Status != 200 {
		state = "not answering"
	}
	out = append(out, Reading{Key: "STATUS", Value: strconv.FormatInt(st.Status, 10), Note: state + ", by hour", Chart: blocks(st.HourUp, 24, nil)})

	out = append(out, Reading{Key: "RESPONSE", Value: strconv.FormatInt(st.AvgMS, 10), Unit: "MS", Note: "median by hour", Chart: line(st.HourP50)})

	up := "--"
	if st.Up30 != nil {
		up = strconv.FormatFloat(math.Floor(*st.Up30*100)/100, 'f', 2, 64)
	}
	var days []float64
	var kinds []string
	for _, d := range st.Days {
		days = append(days, d.Uptime)
		kinds = append(kinds, d.Kind)
	}
	out = append(out, Reading{Key: "UPTIME 30D", Value: up, Unit: "%", Note: "by day", Chart: blocks(days, 30, kinds)})

	daily := make([]float64, len(an.Daily))
	for i, v := range an.Daily {
		daily[i] = float64(v)
	}
	out = append(out, Reading{Key: fmt.Sprintf("VISITORS %dD", an.Days), Value: strconv.FormatInt(an.Visitors, 10), Note: strconv.FormatInt(an.PageViews, 10) + " page views", Chart: line(daily)})

	if s := st.Scores; s != nil {
		scores := []int64{s.Performance, s.Accessibility, s.BestPractices, s.SEO}
		var sum int64
		for _, v := range scores {
			sum += v
		}
		out = append(out, Reading{Key: "LIGHTHOUSE", Value: strconv.FormatInt(sum/4, 10), Unit: "AVG", Note: "perf, a11y, bp, seo", Chart: bars(scores)})
	}

	if an.LCP != nil {
		out = append(out, Reading{Key: "LOAD, REAL VISITORS", Value: strconv.Itoa(int(*an.LCP)), Unit: "MS", Note: "LCP p75, under 2.5s is good", Chart: gauge(*an.LCP, an.LCPGood, an.LCPPoor)})
	}
	return out
}

// The charts draw onto a 120 by 26 viewBox and are coloured by class in CSS.
const chartOpen = `<svg viewBox="0 0 120 26" preserveAspectRatio="none" aria-hidden="true">`

// blocks draws the last n values as cells, a full one for 100, a short one for
// anything less, and a dim one where there's no data or a day was marked bad.
func blocks(vals []float64, n int, kinds []string) template.HTML {
	if len(vals) > n {
		if kinds != nil {
			kinds = kinds[len(kinds)-n:]
		}
		vals = vals[len(vals)-n:]
	}
	var b strings.Builder
	b.WriteString(chartOpen)
	gap := 1.5
	w := (120 - gap*float64(n-1)) / float64(n)
	off := n - len(vals)
	for i := range n {
		x := float64(i) * (w + gap)
		cls, h := "na", 26.0
		if j := i - off; j >= 0 {
			v := vals[j]
			kind := ""
			if kinds != nil {
				kind = kinds[j]
			}
			switch {
			case kind == "none" || math.IsNaN(v):
				cls = "na"
			case kind == "bad" || v < 99.5:
				cls = "bad"
			default:
				cls = "ok"
			}
		}
		fmt.Fprintf(&b, `<rect class="%s" x="%.2f" y="%.1f" width="%.2f" height="%.1f"/>`, cls, x, 26-h, w, h)
	}
	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}

// line scales to its own max so a quiet stretch still has a shape.
func line(vals []float64) template.HTML {
	if len(vals) < 2 {
		return ""
	}
	hi := 0.0
	for _, v := range vals {
		hi = math.Max(hi, v)
	}
	if hi == 0 {
		hi = 1
	}
	var pts strings.Builder
	step := 118.0 / float64(len(vals)-1)
	for i, v := range vals {
		fmt.Fprintf(&pts, "%.1f,%.1f ", 1+float64(i)*step, 24-v/hi*21)
	}
	p := strings.TrimSpace(pts.String())
	return template.HTML(chartOpen +
		`<polygon class="area" points="1,25 ` + p + ` 119,25"/>` +
		`<polyline class="stroke" points="` + p + `" vector-effect="non-scaling-stroke"/></svg>`)
}

func bars(scores []int64) template.HTML {
	var b strings.Builder
	b.WriteString(chartOpen)
	w := 120.0 / float64(len(scores))
	for i, v := range scores {
		h := float64(v) / 100 * 24
		fmt.Fprintf(&b, `<rect class="na" x="%.1f" y="0" width="%.1f" height="24"/>`, float64(i)*w+2, w-4)
		fmt.Fprintf(&b, `<rect class="ok" x="%.1f" y="%.1f" width="%.1f" height="%.1f"/>`, float64(i)*w+2, 24-h, w-4, h)
	}
	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}

// gauge runs from zero to past the poor line, with the good, needs work and
// poor zones and a mark at the value.
func gauge(v, good, poor float64) template.HTML {
	if good <= 0 || poor <= good {
		return ""
	}
	end := poor * 1.25
	x := func(n float64) float64 { return math.Min(n, end) / end * 120 }
	return template.HTML(fmt.Sprintf(chartOpen+
		`<rect class="ok" x="0" y="10" width="%.1f" height="6"/>`+
		`<rect class="na" x="%.1f" y="10" width="%.1f" height="6"/>`+
		`<rect class="bad" x="%.1f" y="10" width="%.1f" height="6"/>`+
		`<rect class="mark" x="%.1f" y="3" width="2.5" height="20"/></svg>`,
		x(good), x(good), x(poor)-x(good), x(poor), 120-x(poor), math.Max(x(v)-1.25, 0)))
}
