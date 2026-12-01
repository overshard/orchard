package main

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// Summary is a public property's headline numbers as JSON, the same ones its
// public page already shows, for the portfolio's menu.
type Summary struct {
	Status   int64     `json:"status"`
	AvgMS    int64     `json:"avg_ms"`
	Up30     *float64  `json:"up30"`
	Days     []DayView `json:"days"`
	HourP50  []float64 `json:"hour_p50"`
	HourUp   []float64 `json:"hour_up"`
	Scores   *Scores   `json:"scores"`
	Incident bool      `json:"incident"`
}

func (s *site) summary(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	p, err := getProperty(r.Context(), s.db, id)
	if err != nil {
		slog.Info("summary", slog.Any("id", id), slog.Any("err", err))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal server error"})
		return
	}
	if p == nil || !p.IsPublic {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	view, err := s.buildPropertyView(r.Context(), p)
	if err != nil {
		slog.Info("summary", slog.Any("id", id), slog.Any("err", err))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal server error"})
		return
	}
	out := Summary{Status: view.CurrentStatus, AvgMS: view.AvgResponseTime, Scores: view.AuditScores}
	hist, err := loadHistories(r.Context(), s.db, []*Property{p}, time.Now())
	if err != nil {
		slog.Info("summary history", slog.Any("id", id), slog.Any("err", err))
	} else if h := hist[p.ID]; h != nil {
		out.Up30 = h.Up30
		out.HourP50 = h.HourP50
		out.HourUp = h.HourUp
		out.Incident = h.Open != nil
		for _, d := range h.Ticks30() {
			d.Hours = nil
			out.Days = append(out.Days, d)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}
