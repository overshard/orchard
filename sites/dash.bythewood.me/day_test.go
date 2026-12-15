package main

import (
	"testing"
	"time"
)

func dayAt(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, easternTime())
	if err != nil {
		panic(err)
	}
	return t
}

func TestUSHoliday(t *testing.T) {
	cases := map[string]string{
		"2026-11-26": "Thanksgiving",
		"2026-05-25": "Memorial Day",
		"2026-09-07": "Labor Day",
		"2027-01-18": "MLK Day",
		"2027-02-15": "Presidents' Day",
		"2026-10-12": "Columbus Day",
		"2026-12-25": "Christmas",
		"2026-12-15": "",
		"2026-11-19": "",
	}
	for day, want := range cases {
		if got := usHoliday(dayAt(day + " 12:00")); got != want {
			t.Errorf("%s: got %q, want %q", day, got, want)
		}
	}
}

func TestCalendarPart(t *testing.T) {
	if p := calendarPart(dayAt("2026-12-14 09:00")); p.Score != 35 || p.Why != "Monday" {
		t.Errorf("monday: %+v", p)
	}
	if p := calendarPart(dayAt("2026-12-13 18:00")); p.Score != 62 {
		t.Errorf("sunday evening: %+v", p)
	}
	if p := calendarPart(dayAt("2026-11-26 09:00")); p.Score != 85 || p.Why != "Thanksgiving" {
		t.Errorf("thanksgiving: %+v", p)
	}
}

func TestWeatherPart(t *testing.T) {
	nice := weatherPart(Weather{Temperature: "70", Feels: "70", Condition: "Clear", Rain: "0%", Wind: "5 mph"}, Air{AQI: 20, Known: true}, nil)
	if !nice.Known || nice.Score != 88 {
		t.Errorf("nice day: %+v", nice)
	}
	warned := weatherPart(Weather{Temperature: "70", Feels: "70", Condition: "Clear", Rain: "0%", Wind: "5 mph"}, Air{}, []Alert{{Event: "Tornado Warning", Severity: "Extreme"}})
	if warned.Score != 10 {
		t.Errorf("an extreme alert should cap the part at 10: %+v", warned)
	}
	if p := weatherPart(Weather{Unavailable: true}, Air{}, nil); p.Known {
		t.Errorf("unavailable weather should be unknown: %+v", p)
	}
}

func TestMarketPart(t *testing.T) {
	m := Market{Session: "regular", Cards: []Card{
		{Key: "sp500", Percent: "-3.10%"},
		{Key: "vix", Price: "29.00"},
	}}
	p := marketPart(m)
	if !p.Known || p.Score != 0 {
		t.Errorf("selloff: %+v", p)
	}
	m = Market{Session: "closed", Cards: []Card{{Key: "sp500", Percent: "+0.50%"}, {Key: "vix", Price: "16.00"}}}
	if p := marketPart(m); p.Score != 59 || p.Why != "S&P +0.50% last session, VIX 16.00" {
		t.Errorf("calm: %+v", p)
	}
	if p := marketPart(Market{Cards: []Card{{Key: "sp500", Percent: ""}}}); p.Known {
		t.Errorf("no baseline should be unknown: %+v", p)
	}
}

func TestNewsPart(t *testing.T) {
	if p := newsPart(Brief{}); p.Known {
		t.Errorf("no read should be unknown: %+v", p)
	}
	if p := newsPart(Brief{Read: &Read{Level: "major", Label: "MAJOR STORY", Impact: 5}}); p.Score != 18 {
		t.Errorf("major 5: %+v", p)
	}
	if p := newsPart(Brief{Read: &Read{Level: "quiet", Label: "QUIET DAY"}}); p.Score != 62 || p.Why != "Quiet day" {
		t.Errorf("quiet: %+v", p)
	}
}

func TestBuildDaySkipsUnknownParts(t *testing.T) {
	st := State{Briefs: Briefs{News: Brief{Read: &Read{Level: "steady", Label: "STEADY"}}}}
	d := buildDay(st, dayAt("2026-12-19 10:00"), nil)
	// News at 50 weighted 25 and a Saturday at 85 weighted 10.
	if !d.Known || d.Score != 60 || d.Label != "GOOD" {
		t.Errorf("got %d %s known=%v", d.Score, d.Label, d.Known)
	}
	if d := buildDay(State{}, dayAt("2026-12-19 10:00"), nil); d.Known {
		t.Errorf("the calendar alone should not make a day: %+v", d)
	}
}

func TestDayFlagAndHistory(t *testing.T) {
	st := State{
		Market: Market{Session: "regular", Cards: []Card{{Key: "sp500", Percent: "-3.10%"}, {Key: "vix", Price: "29.00"}}},
		Briefs: Briefs{News: Brief{Read: &Read{Level: "steady", Label: "STEADY"}}},
	}
	now := dayAt("2026-12-15 13:00")
	d := buildDay(st, now, map[string]int{"2026-12-14": 47})
	if d.Flag == "" {
		t.Errorf("a market part under 20 should be flagged: %+v", d)
	}
	if len(d.History) != dayDays || d.History[dayDays-2].Score != 47 || d.History[dayDays-1].Score != d.Score {
		t.Errorf("history: %+v", d.History[dayDays-2:])
	}
	if d.Verdict != "Markets dragging, nothing helping." {
		t.Errorf("verdict: %q", d.Verdict)
	}
}

func TestDayBookRecord(t *testing.T) {
	b := loadDayBook("")
	now := dayAt("2026-12-15 13:00")
	b.record(Day{Known: true, Score: 50}, now)
	b.record(Day{Known: true, Score: 50}, now)
	if _, dirty := b.snapshot(); dirty {
		t.Error("a book with no path is never written")
	}
	b.days["2026-10-01"] = 40
	b.record(Day{Known: true, Score: 51}, now)
	if _, ok := b.days["2026-10-01"]; ok || b.days["2026-12-15"] != 51 {
		t.Errorf("days: %v", b.days)
	}
}
