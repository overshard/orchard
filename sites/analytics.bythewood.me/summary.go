package main

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
)

const summaryDays = 28

// Summary is a public property's last four weeks as JSON, the same numbers its
// public dashboard already shows, for the portfolio's menu.
type Summary struct {
	Days      int      `json:"days"`
	Visitors  int64    `json:"visitors"`
	PageViews int64    `json:"page_views"`
	Daily     []int64  `json:"daily"`
	LCP       *float64 `json:"lcp_p75"`
	LCPGood   float64  `json:"lcp_good"`
	LCPPoor   float64  `json:"lcp_poor"`
}

func (s *site) summary(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	ctx := r.Context()
	p, err := lookupProperty(ctx, s.db, id)
	if err != nil {
		slog.Info("summary lookup", slog.Any("err", err))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "database error"})
		return
	}
	if p == nil || !p.IsPublic {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}

	today := time.Now().In(eastern)
	startMS, _ := parseDateToMS(today.AddDate(0, 0, -summaryDays).Format("2006-01-02"), false)
	endMS, _ := parseDateToMS(today.Format("2006-01-02"), true)
	c := readPeriod(ctx, s.db, newScope(p.ID, startMS, endMS, nil), newBuckets(today, summaryDays))
	out := Summary{Days: summaryDays, Visitors: int64(c.Visitors), PageViews: int64(c.PageViews)}
	for _, v := range c.visitors {
		out.Daily = append(out.Daily, int64(v))
	}
	for _, spec := range vitalSpecs {
		if spec.Name == "LCP" {
			out.LCPGood, out.LCPPoor = spec.Good, spec.Poor
		}
	}
	for _, v := range readRealUsers(ctx, s.db, p.ID, startMS, endMS, false).Vitals {
		if v.Name == "LCP" {
			out.LCP = v.P75
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}
