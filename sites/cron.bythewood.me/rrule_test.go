package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func dt(s string) Date {
	v, err := ParseDate(s)
	if err != nil {
		panic(err)
	}
	return v
}

func dateList(list ...string) []Date {
	var out []Date
	for _, s := range list {
		out = append(out, dt(s))
	}
	return out
}

func mustRule(t *testing.T, s string) RRule {
	t.Helper()
	r, err := ParseRRule(s)
	if err != nil {
		t.Fatalf("%q: %v", s, err)
	}
	return r
}

func TestRRuleRoundTrip(t *testing.T) {
	for in, want := range map[string]string{
		"FREQ=YEARLY;BYMONTH=11;BYDAY=4TH":                  "FREQ=YEARLY;BYMONTH=11;BYDAY=4TH",
		"RRULE:freq=monthly;byday=-1fr":                     "FREQ=MONTHLY;BYDAY=-1FR",
		"FREQ=WEEKLY;INTERVAL=2;BYDAY=TU,TH;WKST=SU":        "FREQ=WEEKLY;INTERVAL=2;BYDAY=TU,TH;WKST=SU",
		"FREQ=DAILY;INTERVAL=1;WKST=MO;COUNT=3":             "FREQ=DAILY;COUNT=3",
		"FREQ=MONTHLY;BYMONTHDAY=-1;UNTIL=20271231T045959Z": "FREQ=MONTHLY;BYMONTHDAY=-1;UNTIL=20271231",
		"FREQ=YEARLY;BYEASTER=-2":                           "FREQ=YEARLY;BYEASTER=-2",
		"FREQ=YEARLY;BYMONTH=1;BYDAY=+3MO":                  "FREQ=YEARLY;BYMONTH=1;BYDAY=3MO",
	} {
		if got := mustRule(t, in).String(); got != want {
			t.Errorf("%q came back %q, want %q", in, got, want)
		}
	}
}

func TestRRuleRejects(t *testing.T) {
	for rule, says := range map[string]string{
		"FREQ=MONTHLY;BYSETPOS=-1;BYDAY=MO,TU": "BYSETPOS",
		"FREQ=YEARLY;BYWEEKNO=20":              "BYWEEKNO",
		"FREQ=YEARLY;BYYEARDAY=100":            "BYYEARDAY",
		"FREQ=DAILY;BYHOUR=9":                  "BYHOUR",
		"FREQ=HOURLY":                          "HOURLY",
		"FREQ=YEARLY;BYDAY=1MO":                "BYMONTH",
		"FREQ=WEEKLY;BYDAY=1MO":                "MONTHLY",
		"FREQ=WEEKLY;BYMONTHDAY=3":             "WEEKLY",
		"FREQ=DAILY;COUNT=3;UNTIL=20270101":    "not both",
		"FREQ=MONTHLY;BYEASTER=1":              "BYEASTER",
		"FREQ=MONTHLY;BYMONTHDAY=32":           "outside",
		"FREQ=MONTHLY;BYDAY=6MO":               "BYDAY",
		"INTERVAL=2":                           "FREQ",
		"FREQ=DAILY;FREQ=DAILY":                "twice",
		"":                                     "FREQ",
	} {
		_, err := ParseRRule(rule)
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%q gave %v, want an error saying %s", rule, err, says)
		}
	}
}

func TestRRuleExpands(t *testing.T) {
	cases := []struct {
		rule, start, from, to string
		want                  []Date
	}{
		// RFC 5545's own pair, where WKST moves which weeks count.
		{"FREQ=WEEKLY;INTERVAL=2;COUNT=4;BYDAY=TU,SU;WKST=MO", "1997-08-05", "1997-01-01", "1998-01-01",
			dateList("1997-08-05", "1997-08-10", "1997-08-19", "1997-08-24")},
		{"FREQ=WEEKLY;INTERVAL=2;COUNT=4;BYDAY=TU,SU;WKST=SU", "1997-08-05", "1997-01-01", "1998-01-01",
			dateList("1997-08-05", "1997-08-17", "1997-08-19", "1997-08-31")},
		{"FREQ=MONTHLY;BYMONTHDAY=-1", "2026-01-31", "2026-01-01", "2026-04-30",
			dateList("2026-01-31", "2026-02-28", "2026-03-31", "2026-04-30")},
		{"FREQ=MONTHLY;BYDAY=-1FR", "2026-01-30", "2026-01-01", "2026-03-31",
			dateList("2026-01-30", "2026-02-27", "2026-03-27")},
		{"FREQ=MONTHLY;BYDAY=1TU", "2026-12-01", "2026-12-01", "2027-02-28",
			dateList("2026-12-01", "2027-01-05", "2027-02-02")},
		// A 31st with no BY part skips the short months, as the RFC says.
		{"FREQ=MONTHLY", "2026-01-31", "2026-01-01", "2026-05-31",
			dateList("2026-01-31", "2026-03-31", "2026-05-31")},
		{"FREQ=DAILY;COUNT=3", "2026-12-30", "2026-01-01", "2027-12-31",
			dateList("2026-12-30", "2026-12-31", "2027-01-01")},
		{"FREQ=DAILY;INTERVAL=3;UNTIL=20261210", "2026-12-01", "2026-12-01", "2026-12-31",
			dateList("2026-12-01", "2026-12-04", "2026-12-07", "2026-12-10")},
		{"FREQ=WEEKLY", "2026-12-02", "2026-12-01", "2026-12-20",
			dateList("2026-12-02", "2026-12-09", "2026-12-16")},
		{"FREQ=WEEKLY;BYDAY=MO,WE,FR;COUNT=4", "2026-12-02", "2026-12-01", "2026-12-31",
			dateList("2026-12-02", "2026-12-04", "2026-12-07", "2026-12-09")},
		{"FREQ=YEARLY", "2024-02-29", "2024-01-01", "2028-12-31",
			dateList("2024-02-29", "2025-02-28", "2026-02-28", "2027-02-28", "2028-02-29")},
		{"FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29", "2024-02-29", "2025-01-01", "2025-12-31",
			dateList("2025-02-28")},
		{"FREQ=YEARLY;BYEASTER=0", "2026-04-05", "2026-01-01", "2028-12-31",
			dateList("2026-04-05", "2027-03-28", "2028-04-16")},
		{"FREQ=YEARLY;BYEASTER=-2", "2026-04-03", "2026-01-01", "2027-12-31",
			dateList("2026-04-03", "2027-03-26")},
		{"FREQ=YEARLY;INTERVAL=4;BYMONTH=11;BYDAY=1TU", "2024-11-05", "2024-01-01", "2032-12-31",
			dateList("2024-11-05", "2028-11-07", "2032-11-02")},
		{"FREQ=DAILY;BYMONTH=2;BYMONTHDAY=30", "2026-01-01", "2026-01-01", "2100-01-01", nil},
		// COUNT counts every instance before from, so a 2010 COUNT=3 is over.
		{"FREQ=YEARLY;COUNT=3", "2010-06-01", "2026-01-01", "2027-01-01", nil},
	}
	for _, c := range cases {
		r := mustRule(t, c.rule)
		got := r.Between(dt(c.start), dt(c.from), dt(c.to))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s from %s: got %v, want %v", c.rule, c.start, got, c.want)
		}
	}
}

func TestEaster(t *testing.T) {
	for y, want := range map[int]string{2024: "2024-03-31", 2025: "2025-04-20", 2026: "2026-04-05", 2038: "2038-04-25", 2285: "2285-03-22"} {
		if got := easter(y); got != dt(want) {
			t.Errorf("Easter %d is %s, want %s", y, got, want)
		}
	}
}

// Skipping ahead by whole periods has to land on the same dates as walking
// from the start.
func TestRRuleSkipAheadMatchesWalk(t *testing.T) {
	for _, rule := range []string{
		"FREQ=WEEKLY;INTERVAL=3;BYDAY=MO,SA", "FREQ=WEEKLY;INTERVAL=2;WKST=SU", "FREQ=DAILY;INTERVAL=5",
		"FREQ=MONTHLY;INTERVAL=7;BYDAY=2WE", "FREQ=YEARLY;INTERVAL=3", "FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=1,-1",
	} {
		r := mustRule(t, rule)
		start, from, to := dt("2011-12-17"), dt("2026-11-15"), dt("2027-02-15")
		var walk []Date
		for x := range r.All(start, start) {
			if x.After(to) {
				break
			}
			if !x.Before(from) {
				walk = append(walk, x)
			}
		}
		if got := r.Between(start, from, to); !slices.Equal(got, walk) || len(got) == 0 {
			t.Errorf("%s: skip gave %v, walk gave %v", rule, got, walk)
		}
	}
}

// The calendar's rules have to give the same days the holiday cron lines do,
// for thirty years, before any job is moved over.
func TestRRuleMatchesCron(t *testing.T) {
	cases := []struct{ line, rule, start string }{
		{"0 9 * 11 thu#4", "FREQ=YEARLY;BYMONTH=11;BYDAY=4TH", "2010-11-25"},
		{"0 9 * 5 mon#l", "FREQ=YEARLY;BYMONTH=5;BYDAY=-1MO", "2010-05-31"},
		{"0 9 * 1 mon#3", "FREQ=YEARLY;BYMONTH=1;BYDAY=3MO", "2010-01-18"},
		{"0 9 * 2 mon#3", "FREQ=YEARLY;BYMONTH=2;BYDAY=3MO", "2010-02-15"},
		{"0 9 * 9 mon#1", "FREQ=YEARLY;BYMONTH=9;BYDAY=1MO", "2010-09-06"},
		{"0 9 * 10 mon#2", "FREQ=YEARLY;BYMONTH=10;BYDAY=2MO", "2010-10-11"},
		{"0 9 * 5 sun#2", "FREQ=YEARLY;BYMONTH=5;BYDAY=2SU", "2010-05-09"},
		{"0 9 * 6 sun#3", "FREQ=YEARLY;BYMONTH=6;BYDAY=3SU", "2010-06-20"},
		{"0 9 1 1 *", "FREQ=YEARLY", "2010-01-01"},
		{"0 9 14 2 *", "FREQ=YEARLY", "2010-02-14"},
		{"0 9 19 6 *", "FREQ=YEARLY;BYMONTH=6;BYMONTHDAY=19", "2010-06-19"},
		{"0 9 4 7 *", "FREQ=YEARLY", "2010-07-04"},
		{"0 9 11 11 *", "FREQ=YEARLY", "2010-11-11"},
		{"0 9 31 10 *", "FREQ=YEARLY", "2010-10-31"},
		{"0 9 24 12 *", "FREQ=YEARLY;BYMONTH=12;BYMONTHDAY=24", "2010-12-24"},
		{"0 9 25 12 *", "FREQ=YEARLY", "2010-12-25"},
		{"0 9 * * 2", "FREQ=WEEKLY;BYDAY=TU", "2010-01-05"},
		{"0 9 1 * *", "FREQ=MONTHLY;BYMONTHDAY=1", "2010-01-01"},
	}
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, ny)
	until := from.AddDate(30, 0, 0)
	for _, c := range cases {
		e, err := ParseCron(c.line)
		if err != nil {
			t.Fatal(err)
		}
		var want []Date
		for tm, ok := e.Next(from, ny); ok && tm.Before(until); tm, ok = e.Next(tm, ny) {
			want = append(want, DateOf(tm))
		}
		got := mustRule(t, c.rule).Between(dt(c.start), DateOf(from), DateOf(until.AddDate(0, 0, -1)))
		if !slices.Equal(got, want) || len(want) < 30 {
			t.Errorf("%s and %s differ over thirty years: %d dates against %d", c.line, c.rule, len(got), len(want))
		}
	}
}
