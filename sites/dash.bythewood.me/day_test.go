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
	w := Weather{Sunrise: "7:25am", Sunset: "5:09pm"}
	p := calendarPart(dayAt("2026-12-14 09:00"), w)
	// Monday -15 and 9h44m of daylight about -6.
	if p.Score != 29 || len(p.Signals) != 2 || p.Signals[0].Label != "MONDAY" {
		t.Errorf("monday: %+v", p)
	}
	if p := calendarPart(dayAt("2026-11-26 09:00"), Weather{}); p.Score != 85 || p.Signals[0].Label != "THANKSGIVING" {
		t.Errorf("thanksgiving: %+v", p)
	}
	if p := calendarPart(dayAt("2026-11-25 09:00"), Weather{}); p.Signals[1].Label != "THANKSGIVING TOMORROW" {
		t.Errorf("the day before: %+v", p)
	}
	if p := calendarPart(dayAt("2026-09-04 09:00"), Weather{}); p.Signals[1].Label != "LONG WEEKEND" {
		t.Errorf("friday before labor day: %+v", p)
	}
	if p := calendarPart(dayAt("2026-12-22 09:00"), Weather{}); p.Signals[1].Label != "HOLIDAY SEASON" {
		t.Errorf("christmas week: %+v", p)
	}
}

func TestWeatherPart(t *testing.T) {
	nice := weatherPart(Weather{Temperature: "70", Feels: "70", Condition: "Clear", Wind: "5 mph"}, Air{AQI: 20, Known: true}, nil)
	if !nice.Known || nice.Score != 85 {
		t.Errorf("nice day: %+v", nice)
	}
	warned := weatherPart(Weather{Temperature: "70", Feels: "70", Condition: "Clear", Wind: "5 mph"}, Air{}, []Alert{{Event: "Tornado Warning", Severity: "Extreme"}})
	if warned.Score != 10 {
		t.Errorf("an extreme alert should cap the part at 10: %+v", warned)
	}
	wet := weatherPart(Weather{Feels: "57", Condition: "Rain", Wind: "5 mph", Hours: []Hour{{Rain: 90}}}, Air{}, nil)
	if wet.Score >= 50 {
		t.Errorf("cold rain all day should be under 50: %+v", wet)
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
	if p := marketPart(m, Signal{}, nil, Rates{}); !p.Known || p.Score > 10 {
		t.Errorf("selloff: %+v", p)
	}
	sectors := []SectorCell{{Raw: 1}, {Raw: 1}, {Raw: -1}, {Raw: 1}, {Label: "S&P", Benchmark: true, Raw: -5}}
	m = Market{Session: "regular", Cards: []Card{{Key: "sp500", Percent: "+0.50%"}, {Key: "vix", Price: "16.00"}, {Key: "oil", Percent: "+4.00%"}}}
	p := marketPart(m, Signal{}, sectors, Rates{Rows: []RateRow{{Label: "10Y", Change: "+10bp"}}})
	want := map[string]int{"S&P +0.50%": 5, "VIX 16.00": 3, "3 OF 4 SECTORS UP": 3, "OIL +4.00%": -4, "10Y +10bp": -4}
	for _, s := range p.Signals {
		if want[s.Label] != s.Delta {
			t.Errorf("%s: got %d, want %d", s.Label, s.Delta, want[s.Label])
		}
	}
	if len(p.Signals) != len(want) {
		t.Errorf("signals: %+v", p.Signals)
	}
	if p := marketPart(Market{Cards: []Card{{Key: "sp500", Percent: ""}}}, Signal{}, nil, Rates{}); p.Known {
		t.Errorf("no baseline should be unknown: %+v", p)
	}
}

func TestNewsPart(t *testing.T) {
	if p := newsPart(Brief{}); p.Known {
		t.Errorf("no read should be unknown: %+v", p)
	}
	b := Brief{Read: &Read{Level: "steady"}, Mood: &Mood{Tone: -1, Events: 20, Bad: 2}}
	if p := newsPart(b); p.Score != 29 {
		t.Errorf("bad news: %+v", p)
	}
	b = Brief{Read: &Read{Level: "quiet"}}
	if p := newsPart(b); p.Score != 56 {
		t.Errorf("quiet: %+v", p)
	}
}

func TestDayLevel(t *testing.T) {
	for _, c := range []struct {
		top  int
		mood *Mood
		want string
	}{
		{3, nil, "quiet"},
		{3, &Mood{Bad: heavyDay - 1}, "quiet"},
		{3, &Mood{Bad: heavyDay}, "steady"},
		{6, &Mood{Bad: heavyDay}, "steady"},
		{9, &Mood{Bad: heavyDay}, "major"},
	} {
		if got, _ := dayLevel(c.top, 11, c.mood); got != c.want {
			t.Errorf("%d of 11 with %+v: %s, want %s", c.top, c.mood, got, c.want)
		}
	}
}

func TestNewsMood(t *testing.T) {
	m := newsMood([]eventRating{{N: 1, Impact: 5, Tone: -2}, {N: 2, Impact: 2, Tone: 2}, {N: 3, Impact: 1, Tone: 2}, {}})
	if m.Events != 2 || m.Bad != 1 || m.Tone != -0.86 {
		t.Errorf("got %+v", m)
	}
}

func TestTechPart(t *testing.T) {
	now := dayAt("2026-12-15 09:00")
	adv := Advisories{At: now, Rows: []Advisory{{Tag: "EXPLOITED", Added: "2026-12-10"}, {Tag: "EXPLOITED", Added: "2026-11-01"}}}
	rows := []Incident{{Name: "CLOUDFLARE", State: "elsewhere", Worst: "minor"}, {Name: "GITHUB", State: "hit", Worst: "major"}}
	hn := []Story{{Title: "Big Cloud outage takes down half the web"}, {Title: "Show HN: a frog"}}
	mood := -1
	feeds := Brief{Points: []Point{{Label: "HACKER NEWS", Mood: &mood}}}
	p := techPart(adv, rows, hn, nil, feeds, now)
	want := map[string]int{"1 EXPLOITED THIS WEEK": -5, "MAJOR AT GITHUB": -10, "1 OUTAGE OR BREACH TITLES": -3, "HACKER NEWS TONE -1": -5}
	for _, s := range p.Signals {
		if want[s.Label] != s.Delta {
			t.Errorf("%s: got %d, want %d", s.Label, s.Delta, want[s.Label])
		}
	}
	if p.Score != 27 {
		t.Errorf("score %d: %+v", p.Score, p.Signals)
	}
	if p := techPart(Advisories{}, nil, nil, nil, Brief{}, now); p.Known {
		t.Errorf("no sources should be unknown: %+v", p)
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
