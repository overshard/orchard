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
	Key     string      `json:"key"`
	Weight  int         `json:"weight"`
	Score   int         `json:"score"`
	Known   bool        `json:"known"`
	Level   string      `json:"level"`
	Why     string      `json:"why,omitempty"`
	Signals []DaySignal `json:"signals,omitempty"`
}

// DaySignal is one source's say in a part, as points off an ordinary day.
type DaySignal struct {
	Label string `json:"label"`
	Delta int    `json:"delta"`
}

func (s DaySignal) Signed() string {
	if s.Delta > 0 {
		return fmt.Sprintf("+%d", s.Delta)
	}
	return strconv.Itoa(s.Delta)
}

func (s DaySignal) Dir() string {
	switch {
	case s.Delta > 0:
		return "up"
	case s.Delta < 0:
		return "down"
	}
	return "flat"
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
		marketPart(st.Market, st.Signal, st.Sectors, st.Rates),
		newsPart(st.Briefs.News),
		techPart(st.Advisories, st.Incidents, st.HN, st.Lobsters, st.Briefs.Feeds, now),
		calendarPart(now, st.Weather),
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
	s = strings.NewReplacer(",", "", "%", "", "+", "", "°", "", "bp", "").Replace(strings.TrimSpace(s))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

// signals adds up what each source says against an ordinary day of 50, and
// leaves out a source that says nothing so the row only shows what moved it.
type signals []DaySignal

func (ss *signals) add(label string, delta float64) {
	*ss = append(*ss, DaySignal{Label: label, Delta: int(math.Round(delta))})
}

func (ss signals) part(p DayPart) DayPart {
	score := 50.0
	for _, s := range ss {
		score += float64(s.Delta)
	}
	p.Known = true
	p.Score = clampScore(score)
	p.Signals = ss
	return p
}

var conditionScore = map[string]float64{
	"Clear": 8, "Partly cloudy": 4, "Overcast": -4, "Fog": -6, "Drizzle": -10,
	"Rain": -18, "Showers": -12, "Snow": -10, "Snow showers": -8, "Thunderstorms": -22,
}

// An alert caps the part instead of nudging it, since a sunny 70 with a
// tornado warning is not a good day.
var alertCap = map[string]float64{"Extreme": 10, "Severe": 25}

func weatherPart(w Weather, air Air, alerts []Alert) DayPart {
	p := DayPart{Key: "WX", Weight: 25}
	feels, ok := number(w.Feels)
	if w.Unavailable || !ok {
		p.Why = "No weather yet"
		return p
	}
	var ss signals

	// Comfortable is 62 to 76 felt, and heat costs more per degree than cold.
	comfort := 25.0
	switch {
	case feels < 62:
		comfort -= (62 - feels) * 1.6
	case feels > 76:
		comfort -= (feels - 76) * 2.2
	}
	ss.add(fmt.Sprintf("FEELS %.0f°F", feels), comfort)
	if d := conditionScore[w.Condition]; d != 0 {
		ss.add(strings.ToUpper(w.Condition)+" NOW", d)
	}

	// The hours ahead, since rain at five matters more than sun at nine.
	ahead := 0
	for _, h := range w.Hours {
		ahead = max(ahead, h.Rain)
	}
	if ahead > 40 {
		ss.add(fmt.Sprintf("RAIN %d%% LATER", ahead), -float64(ahead-40)*0.2)
	}
	if high, ok := number(w.High); ok {
		if low, ok := number(w.Low); ok && high-low >= 25 {
			ss.add(fmt.Sprintf("%.0f° SWING", high-low), -4)
		}
	}
	if wind, ok := number(strings.TrimSuffix(w.Wind, " mph")); ok && wind > 18 {
		ss.add(fmt.Sprintf("WIND %.0f MPH", wind), -(wind-18)*0.6)
	}
	if air.Known {
		switch {
		case air.AQI > 100:
			ss.add(fmt.Sprintf("AQI %d", air.AQI), -5-float64(air.AQI-100)*0.3)
		case air.AQI > 50:
			ss.add(fmt.Sprintf("AQI %d", air.AQI), -5)
		default:
			ss.add(fmt.Sprintf("AQI %d", air.AQI), 2)
		}
	}
	if air.PollenKnown && !air.PollenOff && air.PollenLevel >= 2 {
		ss.add("POLLEN "+air.PollenState, -4*float64(air.PollenLevel-1))
	}
	if uv, ok := number(w.UV); ok && uv >= 8 {
		ss.add(fmt.Sprintf("UV %.0f", uv), -4)
	}

	capAt := 100.0
	for _, a := range alerts {
		if a.cancel {
			continue
		}
		if c, ok := alertCap[a.Severity]; ok {
			capAt = math.Min(capAt, c)
			ss.add(strings.ToUpper(a.Event), 0)
		} else if a.Severity == "Moderate" {
			ss.add(strings.ToUpper(a.Event), -15)
		} else {
			ss.add(strings.ToUpper(a.Event), -5)
		}
	}
	p = ss.part(p)
	p.Score = min(p.Score, int(capAt))
	return p
}

func marketPart(m Market, sig Signal, sectors []SectorCell, rates Rates) DayPart {
	p := DayPart{Key: "MKT", Weight: 25}
	cards := map[string]Card{}
	for _, c := range m.Cards {
		if !c.Unavailable {
			cards[c.Key] = c
		}
	}
	spx, ok := cards["sp500"]
	pct, known := number(spx.Percent)
	if !ok || !known {
		p.Why = "No market data yet"
		return p
	}
	var ss signals
	label := "S&P " + spx.Percent
	if m.Session != "regular" {
		label += " " + strings.ToUpper(sessionWord(m.Session))
	}
	ss.add(label, pct*10)

	// Small caps are the closest the indexes get to main street.
	if rut, ok := number(cards["russell"].Percent); ok && math.Abs(rut) >= 0.5 {
		ss.add("RUSSELL "+cards["russell"].Percent, rut*3)
	}
	if vix, ok := number(cards["vix"].Price); ok {
		ss.add("VIX "+cards["vix"].Price, math.Max(-25, math.Min(8, (18-vix)*1.5)))
	}
	for _, c := range sig.Conditions {
		v, ok := number(c.Value)
		if !ok {
			continue
		}
		switch c.Label {
		case "5 DAY":
			if v <= -2 {
				ss.add("5 DAY "+c.Value, (v+2)*2)
			} else if v >= 2 {
				ss.add("5 DAY "+c.Value, 3)
			}
		case "OFF 52W HIGH":
			if v <= -5 {
				ss.add(c.Value+" OFF HIGH", v+5)
			}
		}
	}
	up, all := 0, 0
	for _, c := range sectors {
		if c.Benchmark || c.Unavailable {
			continue
		}
		all++
		if c.Raw > 0 {
			up++
		}
	}
	if all > 0 && m.Session == "regular" {
		ss.add(fmt.Sprintf("%d OF %d SECTORS UP", up, all), (float64(up)/float64(all)-0.5)*12)
	}
	// Oil is gas prices, which everybody pays.
	if oil, ok := number(cards["oil"].Percent); ok && math.Abs(oil) >= 2 {
		ss.add("OIL "+cards["oil"].Percent, math.Max(-6, math.Min(4, -oil)))
	}
	// The ten year is mortgages.
	for _, r := range rates.Rows {
		if r.Label != "10Y" || r.Unavailable {
			continue
		}
		if bp, ok := number(r.Change); ok && math.Abs(bp) >= 5 {
			ss.add("10Y "+r.Change, math.Max(-6, math.Min(4, -bp*0.4)))
		}
	}
	return ss.part(p)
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

func newsPart(b Brief) DayPart {
	p := DayPart{Key: "NEWS", Weight: 25}
	if b.Read == nil && b.Mood == nil {
		p.Why = "No news read yet"
		return p
	}
	var ss signals
	if m := b.Mood; m != nil && m.Events > 0 {
		ss.add(fmt.Sprintf("TONE %+.1f OVER %d EVENTS", m.Tone, m.Events), m.Tone*15)
		if m.Bad > 0 {
			ss.add(fmt.Sprintf("%d HEAVY BAD", m.Bad), -3*float64(min(m.Bad, 4)))
		}
		if m.Good > 0 {
			ss.add(fmt.Sprintf("%d GOOD", m.Good), 2*float64(min(m.Good, 4)))
		}
	}
	if r := b.Read; r != nil {
		switch r.Level {
		case "major":
			d := -6.0
			if r.Impact >= 4 {
				d = -12
			}
			ss.add("ONE STORY EVERYWHERE", d)
		case "quiet":
			ss.add("QUIET DAY", 6)
		}
	}
	// How big the top story is against the month, so a busy day reads as
	// busier than usual and not only as busy.
	if n := len(b.Intensity); n > 7 {
		var past []int
		for _, d := range b.Intensity[:n-1] {
			if d.Share > 0 {
				past = append(past, d.Share)
			}
		}
		if today := b.Intensity[n-1].Share; today > 0 && len(past) >= 5 {
			sort.Ints(past)
			usual := past[len(past)/2]
			if diff := today - usual; diff >= 8 || diff <= -8 {
				ss.add(fmt.Sprintf("TOP STORY %d%% VS %d%% USUAL", today, usual), math.Max(-10, math.Min(6, -float64(diff)*0.4)))
			}
		}
	}
	if len(ss) == 0 {
		ss.add("ORDINARY NEWS DAY", 0)
	}
	return ss.part(p)
}

// Monday is the low point and Saturday the high, the same weekly cycle every
// study of daily mood finds. Sunday sags once the evening starts.
var weekdayScore = map[time.Weekday]float64{
	time.Monday: -15, time.Tuesday: -8, time.Wednesday: 0, time.Thursday: 5,
	time.Friday: 20, time.Saturday: 35, time.Sunday: 25,
}

func calendarPart(now time.Time, w Weather) DayPart {
	p := DayPart{Key: "CAL", Weight: 10}
	var ss signals
	day := weekdayScore[now.Weekday()]
	label := strings.ToUpper(now.Weekday().String())
	if now.Weekday() == time.Sunday && now.Hour() >= 16 {
		day, label = 12, "SUNDAY EVENING"
	}
	if h := usHoliday(now); h != "" {
		day, label = math.Max(day, 35), strings.ToUpper(h)
	}
	ss.add(label, day)

	if h := usHoliday(now.AddDate(0, 0, 1)); h != "" && usHoliday(now) == "" {
		ss.add(strings.ToUpper(h)+" TOMORROW", 8)
	} else if now.Weekday() == time.Friday && usHoliday(now.AddDate(0, 0, 3)) != "" {
		ss.add("LONG WEEKEND", 8)
	}
	if _, m, d := now.Date(); m == time.December && d >= 20 || m == time.January && d == 1 {
		ss.add("HOLIDAY SEASON", 6)
	}

	// Daylight runs from about 9.6 hours in December to 14.8 in June here, and
	// the short days are a real drag.
	rise, errRise := time.ParseInLocation("3:04pm", w.Sunrise, easternTime())
	set, errSet := time.ParseInLocation("3:04pm", w.Sunset, easternTime())
	if errRise == nil && errSet == nil && set.After(rise) {
		hours := set.Sub(rise).Hours()
		ss.add(fmt.Sprintf("%.0fH %02.0fM DAYLIGHT", math.Floor(hours), math.Mod(hours*60, 60)), (hours-12.2)*2.5)
	}
	return ss.part(p)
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

// Words in a front page title that mean something broke for a lot of people.
var badTechWords = []string{
	"outage", "down for", "is down", "breach", "breached", "hacked", "ransomware",
	"exploited", "zero-day", "0-day", "compromised", "leaked", "leak", "layoffs",
	"laid off", "shutting down", "shuts down", "vulnerability", "backdoor",
}

func techPart(adv Advisories, rows []Incident, hn, lobsters []Story, feeds Brief, now time.Time) DayPart {
	p := DayPart{Key: "TECH", Weight: 15}
	var ss signals
	known := false

	// Watchlist products exploited in the wild this week, from KEV.
	if !adv.At.IsZero() {
		known = true
		week := now.AddDate(0, 0, -7).Format("2006-01-02")
		exploited, critical := 0, 0
		for _, a := range adv.Rows {
			if a.Added < week {
				continue
			}
			switch a.Tag {
			case "EXPLOITED":
				exploited++
			case "CRITICAL":
				critical++
			}
		}
		if exploited > 0 {
			ss.add(fmt.Sprintf("%d EXPLOITED THIS WEEK", exploited), -5*float64(min(exploited, 4)))
		}
		if critical > 0 {
			ss.add(fmt.Sprintf("%d CRITICAL THIS WEEK", critical), -2*float64(min(critical, 4)))
		}
		if exploited == 0 && critical == 0 {
			ss.add("NO NEW EXPLOITS", 4)
		}
	}

	// Only an outage big enough to hit everybody counts, since a minor ticket
	// for one region is every day at a provider that size.
	answered := false
	var down []string
	for _, r := range rows {
		if r.State == "unknown" {
			continue
		}
		answered = true
		if r.Worst == "major" || r.Worst == "critical" {
			down = append(down, titleCase(r.Name))
			ss.add(strings.ToUpper(r.Worst)+" AT "+r.Name, map[string]float64{"major": -10, "critical": -18}[r.Worst])
		}
	}
	if answered {
		known = true
		if len(down) == 0 {
			ss.add("NO MAJOR OUTAGES", 3)
		}
	}

	// The front pages, read two ways: titles that say something broke, and the
	// feeds desk's tone of each page as a whole.
	if len(hn)+len(lobsters) > 0 {
		known = true
		bad := 0
		for _, st := range append(append([]Story{}, hn...), lobsters...) {
			t := strings.ToLower(st.Title)
			for _, w := range badTechWords {
				if strings.Contains(t, w) {
					bad++
					break
				}
			}
		}
		if bad > 0 {
			ss.add(fmt.Sprintf("%d OUTAGE OR BREACH TITLES", bad), -3*float64(min(bad, 5)))
		} else {
			ss.add("FRONT PAGES CLEAN", 2)
		}
	}
	for _, pt := range feeds.Points {
		if pt.Mood != nil && pt.Label != "" {
			known = true
			if *pt.Mood != 0 {
				ss.add(fmt.Sprintf("%s TONE %+d", pt.Label, *pt.Mood), float64(*pt.Mood)*5)
			}
		}
	}
	if !known {
		p.Why = "No tech sources yet"
		return p
	}
	return ss.part(p)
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
