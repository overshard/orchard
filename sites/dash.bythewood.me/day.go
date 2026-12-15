package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Day is how the day is going in one number, 0 awful and 100 great. Each part
// is on a fixed scale where 50 is an ordinary day, and the total is the
// weighted average of the parts that are known.
type Day struct {
	Score   int       `json:"score"`
	Known   bool      `json:"known"`
	Level   string    `json:"level"`
	Label   string    `json:"label"`
	Verdict string    `json:"verdict"`
	Flag    string    `json:"flag,omitempty"`
	Date    string    `json:"date"`
	Parts   []DayPart `json:"parts"`
	History []DayMark `json:"history"`
}

type DayPart struct {
	Key    string `json:"key"`
	Weight int    `json:"weight"`
	Score  int    `json:"score"`
	Known  bool   `json:"known"`
	Level  string `json:"level"`
	Why    string `json:"why"`
}

// DayMark is one day on the strip, the last total that day had.
type DayMark struct {
	Day   string `json:"day"`
	Score int    `json:"score"`
	Level string `json:"level,omitempty"`
}

const (
	dayDays = 30

	// A part this low is called out under the gauge, since one awful part can
	// average away into a total that looks fine.
	dayFlagBelow = 20
)

func buildDay(st State, now time.Time, past map[string]int) Day {
	now = now.In(easternTime())
	parts := []DayPart{
		weatherPart(st.Weather, st.Air, st.Alerts),
		marketPart(st.Market),
		newsPart(st.Briefs.News),
		calendarPart(now),
		techPart(st.Incidents),
	}

	var sum, weights float64
	for _, p := range parts {
		if p.Known {
			sum += float64(p.Score * p.Weight)
			weights += float64(p.Weight)
		}
	}

	d := Day{Date: strings.ToUpper(now.Format("Mon Jan 2")), Parts: parts}
	for i := range d.Parts {
		d.Parts[i].Level = partLevel(d.Parts[i])
	}
	// The calendar is always known, so a total from it alone is not a day.
	if weights > 10 {
		d.Known = true
		d.Score = int(math.Round(sum / weights))
		d.Level, d.Label = dayBand(d.Score)
		d.Verdict = dayVerdict(parts)
		d.Flag = dayFlag(parts)
	} else {
		d.Level, d.Label = "unknown", "WAITING"
		d.Verdict = "Waiting on the weather, the markets and the news."
	}
	d.History = dayHistory(past, now, d)
	return d
}

func dayBand(score int) (string, string) {
	switch {
	case score >= 80:
		return "great", "GREAT"
	case score >= 60:
		return "good", "GOOD"
	case score >= 45:
		return "typical", "TYPICAL"
	case score >= 25:
		return "rough", "ROUGH"
	default:
		return "awful", "AWFUL"
	}
}

func partLevel(p DayPart) string {
	switch {
	case !p.Known:
		return "unknown"
	case p.Score < dayFlagBelow:
		return "awful"
	case p.Score < 45:
		return "rough"
	case p.Score >= 60:
		return "good"
	default:
		return "typical"
	}
}

func clampScore(v float64) int {
	return int(math.Round(math.Max(0, math.Min(100, v))))
}

// number reads a figure the other panels already formatted for the page.
func number(s string) (float64, bool) {
	s = strings.NewReplacer(",", "", "%", "", "+", "", "°", "").Replace(strings.TrimSpace(s))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

var conditionScore = map[string]float64{
	"Clear": 8, "Partly cloudy": 4, "Overcast": -4, "Fog": -6, "Drizzle": -10,
	"Rain": -18, "Showers": -12, "Snow": -10, "Snow showers": -8, "Thunderstorms": -22,
}

// An alert caps the part instead of nudging it, since a sunny 70 with a
// tornado warning is not a good day.
var alertCap = map[string]float64{"Extreme": 10, "Severe": 25}

func weatherPart(w Weather, air Air, alerts []Alert) DayPart {
	p := DayPart{Key: "WX", Weight: 30}
	feels, ok := number(w.Feels)
	if w.Unavailable || !ok {
		p.Why = "No weather yet"
		return p
	}
	p.Known = true

	// Comfortable is 62 to 76 felt, and heat costs more per degree than cold.
	score := 80.0
	switch {
	case feels < 62:
		score -= (62 - feels) * 1.6
	case feels > 76:
		score -= (feels - 76) * 2.2
	}
	score += conditionScore[w.Condition]
	if rain, ok := number(w.Rain); ok && rain > 30 {
		score -= (rain - 30) * 0.12
	}
	if wind, ok := number(strings.TrimSuffix(w.Wind, " mph")); ok && wind > 20 {
		score -= 8
	}
	why := []string{fmt.Sprintf("%s°F feels %s", w.Temperature, w.Feels), strings.ToLower(w.Condition)}
	if air.Known {
		switch {
		case air.AQI > 100:
			score -= 5 + float64(air.AQI-100)*0.3
		case air.AQI > 50:
			score -= 5
		}
		why = append(why, fmt.Sprintf("AQI %d", air.AQI))
	}

	worst := ""
	for _, a := range alerts {
		if a.cancel {
			continue
		}
		if c, ok := alertCap[a.Severity]; ok {
			score = math.Min(score, c)
		} else if a.Severity == "Moderate" {
			score -= 15
		} else {
			score -= 5
		}
		if worst == "" {
			worst = a.Event
		}
	}
	if worst != "" {
		why = append(why, worst)
	} else {
		why = append(why, "no alerts")
	}
	p.Score = clampScore(score)
	p.Why = strings.Join(why, ", ")
	return p
}

func marketPart(m Market) DayPart {
	p := DayPart{Key: "MKT", Weight: 30}
	var spx, vix *Card
	for i := range m.Cards {
		switch m.Cards[i].Key {
		case "sp500":
			spx = &m.Cards[i]
		case "vix":
			vix = &m.Cards[i]
		}
	}
	if spx == nil || spx.Unavailable {
		p.Why = "No market data yet"
		return p
	}
	pct, ok := number(spx.Percent)
	if !ok {
		p.Why = "No move off the last close yet"
		return p
	}
	p.Known = true

	score := 50 + pct*12
	why := []string{"S&P " + spx.Percent}
	if m.Session != "regular" {
		why[0] += " " + sessionWord(m.Session)
	}
	if vix != nil && !vix.Unavailable {
		if v, ok := number(vix.Price); ok {
			score += math.Max(-25, math.Min(8, (18-v)*1.5))
			why = append(why, "VIX "+vix.Price)
		}
	}
	if dd := m.DrawdownPct; dd < -5 {
		score -= -dd - 5
		why = append(why, fmt.Sprintf("%.1f%% off the high", -dd))
	}
	p.Score = clampScore(score)
	p.Why = strings.Join(why, ", ")
	return p
}

func sessionWord(session string) string {
	switch session {
	case "pre":
		return "in futures"
	case "post":
		return "after hours"
	default:
		return "last session"
	}
}

// The read's level is already counted in Go off how many outlets carry the top
// story, and the rater's impact says whether a big story changes anything.
func newsPart(b Brief) DayPart {
	p := DayPart{Key: "NEWS", Weight: 25}
	r := b.Read
	if r == nil {
		p.Why = "No news read yet"
		return p
	}
	p.Known = true
	var score float64
	switch r.Level {
	case "quiet":
		score = 62
	case "major":
		score = map[int]float64{5: 18, 4: 28, 3: 40}[r.Impact]
		if score == 0 {
			score = 45
		}
	default:
		score = 50
		if r.Impact >= 4 {
			score = 40
		}
	}
	why := strings.ToLower(r.Label)
	if r.Impact > 0 {
		why += fmt.Sprintf(", top story rated %d of 5", r.Impact)
	}
	p.Score = clampScore(score)
	p.Why = strings.ToUpper(why[:1]) + why[1:]
	return p
}

// Monday is the low point and Saturday the high, the same weekly cycle every
// study of daily mood finds. Sunday sags once the evening starts.
var weekdayScore = map[time.Weekday]float64{
	time.Monday: 35, time.Tuesday: 42, time.Wednesday: 50, time.Thursday: 55,
	time.Friday: 70, time.Saturday: 85, time.Sunday: 75,
}

func calendarPart(now time.Time) DayPart {
	p := DayPart{Key: "CAL", Weight: 10, Known: true}
	score := weekdayScore[now.Weekday()]
	why := now.Weekday().String()
	if now.Weekday() == time.Sunday && now.Hour() >= 16 {
		score = 62
		why = "Sunday evening"
	}
	if h := usHoliday(now); h != "" {
		score = math.Max(score, 85)
		why = h
	}
	p.Score = clampScore(score)
	p.Why = why
	return p
}

// usHoliday names the federal holiday on t, worked out from the rules instead
// of a list so it never needs next year added.
func usHoliday(t time.Time) string {
	y, m, d := t.Date()
	nth := func(month time.Month, wd time.Weekday, n int) int {
		first := time.Date(y, month, 1, 0, 0, 0, 0, time.UTC).Weekday()
		return 1 + (int(wd)-int(first)+7)%7 + (n-1)*7
	}
	last := func(month time.Month, wd time.Weekday) int {
		end := time.Date(y, month+1, 0, 0, 0, 0, 0, time.UTC)
		return end.Day() - (int(end.Weekday())-int(wd)+7)%7
	}
	switch {
	case m == time.January && d == 1:
		return "New Year's Day"
	case m == time.January && d == nth(time.January, time.Monday, 3):
		return "MLK Day"
	case m == time.February && d == nth(time.February, time.Monday, 3):
		return "Presidents' Day"
	case m == time.May && d == last(time.May, time.Monday):
		return "Memorial Day"
	case m == time.June && d == 19:
		return "Juneteenth"
	case m == time.July && d == 4:
		return "Independence Day"
	case m == time.September && d == nth(time.September, time.Monday, 1):
		return "Labor Day"
	case m == time.October && d == nth(time.October, time.Monday, 2):
		return "Columbus Day"
	case m == time.November && d == 11:
		return "Veterans Day"
	case m == time.November && d == nth(time.November, time.Thursday, 4):
		return "Thanksgiving"
	case m == time.December && d == 25:
		return "Christmas"
	}
	return ""
}

// Tech only moves off 50 for an outage at a provider, since a grumpy front
// page doesn't change anybody's day.
func techPart(rows []Incident) DayPart {
	p := DayPart{Key: "TECH", Weight: 5}
	score := 55.0
	var hit, elsewhere []string
	for _, r := range rows {
		switch r.State {
		case "ok", "elsewhere", "hit":
			p.Known = true
		}
		switch r.State {
		case "hit":
			hit = append(hit, titleCase(r.Name))
		case "elsewhere":
			elsewhere = append(elsewhere, titleCase(r.Name))
		}
	}
	if !p.Known {
		p.Why = "No status pages yet"
		return p
	}
	score -= 20*float64(len(hit)) + 6*float64(len(elsewhere))
	switch {
	case len(hit) > 0:
		p.Why = strings.Join(hit, " and ") + " incident open"
	case len(elsewhere) > 0:
		p.Why = "Open incidents at " + strings.Join(elsewhere, " and ")
	default:
		p.Why = "No provider incidents open"
	}
	p.Score = clampScore(score)
	return p
}

func titleCase(s string) string {
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		if w == "ovh" {
			words[i] = "OVH"
			continue
		}
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

var partNoun = map[string]string{
	"WX": "the weather", "MKT": "markets", "NEWS": "the news", "CAL": "the calendar", "TECH": "tech",
}

// dayVerdict names what's pulling the day up and down, weighted so a bad tech
// morning doesn't outrank the weather.
func dayVerdict(parts []DayPart) string {
	var up, down []DayPart
	for _, p := range parts {
		if !p.Known || p.Weight < 10 {
			continue
		}
		if p.Score >= 60 {
			up = append(up, p)
		} else if p.Score < 40 {
			down = append(down, p)
		}
	}
	pull := func(ps []DayPart) []DayPart {
		sort.SliceStable(ps, func(i, j int) bool {
			return math.Abs(float64(ps[i].Score-50)*float64(ps[i].Weight)) > math.Abs(float64(ps[j].Score-50)*float64(ps[j].Weight))
		})
		if len(ps) > 2 {
			ps = ps[:2]
		}
		return ps
	}
	names := func(ps []DayPart) string {
		var out []string
		for _, p := range ps {
			out = append(out, partNoun[p.Key])
		}
		return strings.Join(out, " and ")
	}
	up, down = pull(up), pull(down)
	var s string
	switch {
	case len(up) > 0 && len(down) > 0:
		s = names(up) + " helping, " + names(down) + " dragging"
	case len(up) > 0:
		s = names(up) + " helping, nothing dragging"
	case len(down) > 0:
		s = names(down) + " dragging, nothing helping"
	default:
		return "Nothing pulling hard either way."
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

func dayFlag(parts []DayPart) string {
	var low []string
	for _, p := range parts {
		if p.Known && p.Weight >= 10 && p.Score < dayFlagBelow {
			low = append(low, p.Key)
		}
	}
	if len(low) == 0 {
		return ""
	}
	return strings.Join(low, " AND ") + " UNDER 20, ROUGHER THAN THE TOTAL SAYS"
}

func dayHistory(past map[string]int, now time.Time, today Day) []DayMark {
	out := make([]DayMark, dayDays)
	for i := range out {
		d := now.AddDate(0, 0, i-dayDays+1)
		m := DayMark{Day: strings.ToUpper(d.Format("Mon Jan 2"))}
		if i == dayDays-1 {
			if today.Known {
				m.Score, m.Level = today.Score, today.Level
			}
		} else if s, ok := past[d.Format("2006-01-02")]; ok {
			m.Score = s
			m.Level, _ = dayBand(s)
		}
		out[i] = m
	}
	return out
}

// dayBook keeps each New York day's latest total, saved to the volume so the
// strip survives a deploy. Store's lock covers it.
type dayBook struct {
	path  string
	days  map[string]int
	dirty bool
}

func loadDayBook(path string) *dayBook {
	b := &dayBook{path: path, days: map[string]int{}}
	if path == "" {
		return b
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn("day history unreadable", slog.String("component", "day"), slog.Any("err", err))
		}
		return b
	}
	if err := json.Unmarshal(raw, &b.days); err != nil {
		slog.Warn("day history unreadable", slog.String("component", "day"), slog.Any("err", err))
		b.days = map[string]int{}
	}
	return b
}

func (b *dayBook) record(d Day, now time.Time) {
	if !d.Known {
		return
	}
	key := now.In(easternTime()).Format("2006-01-02")
	if old, ok := b.days[key]; ok && old == d.Score {
		return
	}
	b.days[key] = d.Score
	cutoff := now.In(easternTime()).AddDate(0, 0, -dayDays-5).Format("2006-01-02")
	for k := range b.days {
		if k < cutoff {
			delete(b.days, k)
		}
	}
	b.dirty = true
}

// snapshot returns the days and whether they need writing, and marks them
// written, so the file write can happen outside the lock.
func (b *dayBook) snapshot() (map[string]int, bool) {
	out := make(map[string]int, len(b.days))
	for k, v := range b.days {
		out[k] = v
	}
	dirty := b.dirty && b.path != ""
	b.dirty = false
	return out, dirty
}

func saveDayBook(path string, days map[string]int) {
	raw, err := json.Marshal(days)
	if err == nil {
		tmp := path + ".tmp"
		if err = os.WriteFile(tmp, raw, 0o644); err == nil {
			err = os.Rename(tmp, path)
		}
	}
	if err != nil {
		slog.Warn("day history not saved", slog.String("component", "day"), slog.Any("err", err))
	}
}
