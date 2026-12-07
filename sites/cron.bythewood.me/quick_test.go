package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func quickNow(t *testing.T) (time.Time, *time.Location) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	return time.Date(2026, 12, 1, 15, 0, 0, 0, loc), loc // a Tuesday
}

// Each want is title|category|start|end|start time|end time|rrule, and every
// field is checked, so an empty one means it has to come back empty.
func TestParseQuick(t *testing.T) {
	now, loc := quickNow(t)
	cases := []struct {
		in, want string
		alerts   []QuickAlert
		ex       []string
		problem  string
	}{
		// The partner's shifts
		{in: "partner works every other mon wed fri 11p to 7a", want: "Partner works|partner|2026-12-01||23:00|07:00|FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE,FR"},
		{in: "partner works every other mon, wed, fri 11p to 7a", want: "Partner works|partner|2026-12-01||23:00|07:00|FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE,FR"},
		{in: "partner works mon/wed/fri 11p-7a every other week", want: "Partner works|partner|2026-12-01||23:00|07:00|FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE,FR"},
		{in: "partner works every other mon wed fri 11p-7a starting dec 1", want: "Partner works|partner|2026-12-01||23:00|07:00|FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE,FR"},
		{in: "partner works tonight 11p-7a", want: "Partner works|partner|2026-12-01||23:00|07:00|"},
		{in: "partner 11p to 7a sat", want: "Partner|partner|2026-12-05||23:00|07:00|"},
		{in: "partner nights fri sat sun 11p to 7a", want: "Partner nights|partner|2026-12-04||23:00|07:00|FREQ=WEEKLY;BYDAY=FR,SA,SU"},
		{in: "partner works dec 1, 3, 5 11p to 7a", want: "Partner works|partner|2026-12-01||23:00|07:00|FREQ=DAILY;UNTIL=20261205", ex: []string{"2026-12-02", "2026-12-04"}},
		{in: "partner works dec 5 night 11p to 7a", want: "Partner works|partner|2026-12-05||23:00|07:00|"},
		{in: "partner's shift tomorrow 11p-7a", want: "Partner's shift|partner|2026-12-02||23:00|07:00|"},
		{in: "Partner’s shift sat 11p-7a", want: "Partner’s shift|partner|2026-12-05||23:00|07:00|"},
		{in: "partner off mar 2-4", want: "Partner off|off|2026-12-24|2026-12-26|||"},

		// Alerts
		{in: "dentist thu 2:30p alert 1h", want: "Dentist|event|2026-12-03||14:30||", alerts: []QuickAlert{{MinutesBefore: 60, Timed: true}}},
		{in: "dentist dec 10 at 2:30 remind me 30 mins before", want: "Dentist|event|2026-12-10||14:30||", alerts: []QuickAlert{{MinutesBefore: 30, Timed: true}}},
		{in: "dentist dec 10 2:30p remind me 1 day before and 2 hours before", want: "Dentist|event|2026-12-10||14:30||", alerts: []QuickAlert{{MinutesBefore: 1440, Timed: true}, {MinutesBefore: 120, Timed: true}}},
		{in: "dentist dec 10 2:30p remind me the day before", want: "Dentist|event|2026-12-10||14:30||", alerts: []QuickAlert{{DaysBefore: 1, At: "06:00"}}},
		{in: "mom bday may 3 remind week before and day of", want: "Mom bday|birthday|2027-05-03||||FREQ=YEARLY", alerts: []QuickAlert{{DaysBefore: 7, At: "06:00"}, {DaysBefore: 0, At: "06:00"}}},
		{in: "robin bday dec 9 and remind me the morning of", want: "Robin bday|birthday|2026-12-09||||FREQ=YEARLY", alerts: []QuickAlert{{DaysBefore: 0, At: "06:00"}}},
		{in: "trash every tue and remind me at 11pm", want: "Trash|event|2026-12-01||||FREQ=WEEKLY;BYDAY=TU", alerts: []QuickAlert{{DaysBefore: 0, At: "23:00"}}},
		{in: "off dec 24 remind day before at 6pm", want: "Time off|off|2026-12-24||||", alerts: []QuickAlert{{DaysBefore: 1, At: "18:00"}}},
		{in: "renew license jan 15 remind me 2 weeks before", want: "Renew license|event|2027-01-15||||", alerts: []QuickAlert{{DaysBefore: 14, At: "06:00"}}},

		// Time off
		{in: "off dec 24 to jan 1", want: "Time off|off|2026-12-24|2027-01-01|||"},
		{in: "off mon-fri", want: "Time off|off|2026-12-07|2026-12-11|||"},
		{in: "vacation dec 21-23", want: "Vacation|off|2026-12-21|2026-12-23|||"},
		{in: "vacation december 21 to 23", want: "Vacation|off|2026-12-21|2026-12-23|||"},
		{in: "off 12/24 - 1/2", want: "Time off|off|2026-12-24|2027-01-02|||"},
		{in: "pto 12/24 to 1/2", want: "PTO|off|2026-12-24|2027-01-02|||"},
		{in: "off friday", want: "Time off|off|2026-12-04||||"},
		{in: "off next week", want: "Time off|off|2026-12-07|2026-12-11|||"},
		{in: "day off tomorrow", want: "Day off|off|2026-12-02||||"},
		{in: "time off dec 28", want: "Time off|off|2026-12-28||||"},
		{in: "beach vacation dec 28-30", want: "Beach vacation|off|2026-12-28|2026-12-30|||"},
		{in: "drop off car mon 8a", want: "Drop off car|event|2026-12-07||08:00||"},
		{in: "turn off water heater sat", want: "Turn off water heater|event|2026-12-05||||"},
		{in: "kick off meeting thu 10a", want: "Kick off meeting|event|2026-12-03||10:00||"},
		{in: "coffee with off-site team mon 9a", want: "Coffee with off-site team|event|2026-12-07||09:00||"},
		{in: "beach trip dec 28-30", want: "Beach trip|event|2026-12-28|2026-12-30|||"},
		{in: "work mon-fri 9a", want: "Work|event|2026-12-01||09:00||FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR"},
		{in: "off dec 24 until jan 1", want: "Time off|off|2026-12-24|2027-01-01|||"},

		// Todos
		{in: "todo call the bank friday", want: "Call the bank|todo|2026-12-04||||"},
		{in: "todo: return books by friday", want: "Return books|todo|2026-12-04||||"},
		{in: "todo email jim in 2 weeks", want: "Email jim|todo|2026-12-15||||"},
		{in: "todo call bank fri 3pm", want: "Call bank|todo|2026-12-04||15:00||"},
		{in: "todo pay tax dec 11 every year", want: "Pay tax|todo|2026-12-11||||FREQ=YEARLY"},
		{in: "task file expenses tomorrow", want: "File expenses|todo|2026-12-02||||"},
		{in: "remind me to call mom friday", want: "Call mom|todo|2026-12-04||||"},
		{in: "todo buy milk", want: "Buy milk|todo|||||"},
		{in: "task: renew passport", want: "Renew passport|todo|||||"},
		{in: "buy milk", want: "Buy milk|event|||||", problem: "needs a date"},
		{in: "by friday", want: "|event|2026-12-04||||"},
		{in: "partner's cousin over for chili sunday", want: "Partner's cousin over for chili|event|2026-12-06||||"},
		{in: "dinner with partner fri 6p", want: "Dinner with partner|event|2026-12-04||18:00||"},
		{in: "todo ask partner about dinner fri", want: "Ask partner about dinner|todo|2026-12-04||||"},

		// Birthdays and holidays
		{in: "mom's birthday may 3", want: "Mom's birthday|birthday|2027-05-03||||FREQ=YEARLY"},
		{in: "mom bday 5/3", want: "Mom bday|birthday|2027-05-03||||FREQ=YEARLY"},
		{in: "partner bday june 2", want: "Partner bday|birthday|2027-06-02||||FREQ=YEARLY"},
		{in: "thanksgiving 4th thursday of november", want: "Thanksgiving|event|2027-11-25||||FREQ=YEARLY;BYMONTH=11;BYDAY=4TH"},
		{in: "mother's day second sunday in may", want: "Mother's day|event|2027-05-09||||FREQ=YEARLY;BYMONTH=5;BYDAY=2SU"},
		{in: "memorial day last monday of may", want: "Memorial day|event|2027-05-31||||FREQ=YEARLY;BYMONTH=5;BYDAY=-1MO"},
		{in: "dec 24 christmas eve party 11pm", want: "Christmas eve party|event|2026-12-24||23:00||"},
		{in: "anniversary june 14 every year", want: "Anniversary|event|2027-06-14||||FREQ=YEARLY"},

		// Monthly
		{in: "book club last thu of every month 11pm", want: "Book club|event|2026-12-31||23:00||FREQ=MONTHLY;BYDAY=-1TH"},
		{in: "book club 1st wed of the month 11pm", want: "Book club|event|2026-12-02||23:00||FREQ=MONTHLY;BYDAY=1WE"},
		{in: "pay water bill on the 1st of every month", want: "Pay water bill|event|2026-12-01||||FREQ=MONTHLY;BYMONTHDAY=1"},
		{in: "pay water bill on the 1st every month", want: "Pay water bill|event|2026-12-01||||FREQ=MONTHLY;BYMONTHDAY=1"},
		{in: "pay water bill monthly on the 1st", want: "Pay water bill|event|2026-12-01||||FREQ=MONTHLY;BYMONTHDAY=1"},
		{in: "pay water bill the 1st of every month", want: "Pay water bill|event|2026-12-01||||FREQ=MONTHLY;BYMONTHDAY=1"},
		{in: "water plants the 15th of every month", want: "Water plants|event|2026-12-15||||FREQ=MONTHLY;BYMONTHDAY=15"},
		{in: "pay card on the 5th", want: "Pay card|event|2026-12-05||||"},
		{in: "fourth of july party the 4th of july", want: "Fourth of july party|event|2027-07-04||||"},
		{in: "last day of every month", want: "|event|2026-12-31||||FREQ=MONTHLY;BYMONTHDAY=-1"},
		{in: "monthly on the last day", want: "|event|2026-12-31||||FREQ=MONTHLY;BYMONTHDAY=-1"},
		{in: "pay credit card on the last day of every month", want: "Pay credit card|event|2026-12-31||||FREQ=MONTHLY;BYMONTHDAY=-1"},
		{in: "every 2nd and 4th thursday", want: "|event|2026-12-10||||FREQ=MONTHLY;BYDAY=2TH,4TH"},
		{in: "every 1st and 3rd monday 8am", want: "|event|2026-12-07||08:00||FREQ=MONTHLY;BYDAY=1MO,3MO"},
		{in: "book club the 1st and last friday of the month", want: "Book club|event|2026-12-04||||FREQ=MONTHLY;BYDAY=1FR,-1FR"},
		{in: "standup every quarter", want: "Standup every quarter|event|||||", problem: "couldn't read the repeat"},

		// Weekly
		{in: "lunch with sam every other friday at noon until march", want: "Lunch with sam|event|2026-12-04||12:00||FREQ=WEEKLY;INTERVAL=2;BYDAY=FR;UNTIL=20270331"},
		{in: "gym mon wed fri 6am", want: "Gym|event|2026-12-02||06:00||FREQ=WEEKLY;BYDAY=MO,WE,FR"},
		{in: "gym every mon, wed, fri 6am", want: "Gym|event|2026-12-02||06:00||FREQ=WEEKLY;BYDAY=MO,WE,FR"},
		{in: "gym mondays 6am", want: "Gym|event|2026-12-07||06:00||FREQ=WEEKLY;BYDAY=MO"},
		{in: "biweekly payday fri", want: "Payday|event|2026-12-04||||FREQ=WEEKLY;INTERVAL=2;BYDAY=FR"},
		{in: "payday every other friday", want: "Payday|event|2026-12-04||||FREQ=WEEKLY;INTERVAL=2;BYDAY=FR"},
		{in: "payday every 2 weeks on fri", want: "Payday|event|2026-12-04||||FREQ=WEEKLY;INTERVAL=2;BYDAY=FR"},
		{in: "gym every weekend", want: "Gym|event|2026-12-05||||FREQ=WEEKLY;BYDAY=SA,SU"},
		{in: "lunch every weekday at noon", want: "Lunch|event|2026-12-01||12:00||FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR"},
		{in: "gym weekdays 3pm until june", want: "Gym|event|2026-12-01||15:00||FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR;UNTIL=20270630"},
		{in: "weekly standup monday 10am", want: "Standup|event|2026-12-07||10:00||FREQ=WEEKLY;BYDAY=MO"},
		{in: "trash night every tuesday", want: "Trash night|event|2026-12-01||||FREQ=WEEKLY;BYDAY=TU"},
		{in: "take out trash every sunday night", want: "Take out trash|event|2026-12-06||21:00||FREQ=WEEKLY;BYDAY=SU"},
		{in: "standup every day at 9", want: "Standup|event|2026-12-01||09:00||FREQ=DAILY"},
		{in: "vitamins every morning", want: "Vitamins|event|2026-12-01||09:00||FREQ=DAILY"},
		{in: "piano lessons every tue 4pm for 6 times", want: "Piano lessons|event|2026-12-01||16:00||FREQ=WEEKLY;BYDAY=TU;COUNT=6"},
		{in: "class every thu 6pm until dec 1", want: "Class|event|2026-12-03||18:00||FREQ=WEEKLY;BYDAY=TH;UNTIL=20261201", problem: "is before the start"},
		{in: "standup weekdays 9a skip dec 25", want: "Standup|event|2026-12-01||09:00||FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR", ex: []string{"2026-12-25"}},
		{in: "standup weekdays 9a except dec 24 and 31", want: "Standup|event|2026-12-01||09:00||FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR", ex: []string{"2026-12-24", "2026-12-31"}},

		// Dates and times
		{in: "dentist tuesday at 3", want: "Dentist|event|2026-12-08||15:00||"},
		{in: "call dad tue 5pm", want: "Call dad|event|2026-12-01||17:00||"},
		{in: "dentist dec 10 at 2:30", want: "Dentist|event|2026-12-10||14:30||"},
		{in: "dec 10 at 2:30", want: "|event|2026-12-10||14:30||"},
		{in: "dentist 10 dec 2:30pm", want: "Dentist|event|2026-12-10||14:30||"},
		{in: "10 dec 2:30pm", want: "|event|2026-12-10||14:30||"},
		{in: "dentist 2026-12-10 14:30", want: "Dentist|event|2026-12-10||14:30||"},
		{in: "dentist december 10th 2:30pm", want: "Dentist|event|2026-12-10||14:30||"},
		{in: "dentist 2:30 thursday", want: "Dentist|event|2026-12-03||14:30||"},
		{in: "dentist 1/2", want: "Dentist|event|2027-01-02||||"},
		{in: "haircut next friday 10am", want: "Haircut|event|2026-12-04||10:00||"},
		{in: "call mom tomorrow morning", want: "Call mom|event|2026-12-02||09:00||"},
		{in: "tomorrow morning", want: "|event|2026-12-02||09:00||"},
		{in: "sunday night", want: "|event|2026-12-06||21:00||"},
		{in: "walk tomorrow afternoon", want: "Walk|event|2026-12-02||14:00||"},
		{in: "drinks friday evening", want: "Drinks|event|2026-12-04||18:00||"},
		{in: "meeting at 9", want: "Meeting|event|2026-12-02||09:00||"},
		{in: "meeting at 9am", want: "Meeting|event|2026-12-02||09:00||"},
		{in: "fix dinner at 6pm", want: "Fix dinner|event|2026-12-01||18:00||"},
		{in: "dinner tonight 8pm", want: "Dinner|event|2026-12-01||20:00||"},
		{in: "call mom tomorrow after work", want: "Call mom|event|2026-12-02||17:30||"},
		{in: "todo send report by eod", want: "Send report|todo|2026-12-01||17:30||"},
		{in: "gym after work 6pm", want: "Gym|event|2026-12-01||18:00||"},
		{in: "noon lunch with sam", want: "Lunch with sam|event|2026-12-02||12:00||"},
		{in: "dinner with friends sat 6", want: "Dinner with friends|event|2026-12-05||18:00||"},
		{in: "flight to denver jan 3 6:15a", want: "Flight to denver|event|2027-01-03||06:15||"},
		{in: "the office party fri 5:30pm", want: "The office party|event|2026-12-04||17:30||"},
		{in: "call jan tomorrow", want: "Call jan|event|2026-12-02||||"},
		{in: "pick up sun hats saturday", want: "Pick up sun hats|event|2026-12-05||||"},
		{in: "dinner sun", want: "Dinner|event|2026-12-06||||"},
		{in: "sun-dried tomatoes for dinner fri", want: "Sun-dried tomatoes for dinner|event|2026-12-04||||"},
		{in: "march in the parade dec 12", want: "March in the parade|event|2026-12-12||||"},
		{in: "vet in a week", want: "Vet|event|2026-12-08||||"},
		{in: "vet in 1 week", want: "Vet|event|2026-12-08||||"},
		{in: "in 3 days call the vet", want: "Call the vet|event|2026-12-04||||"},
		{in: "call the vet in 3 days", want: "Call the vet|event|2026-12-04||||"},
		{in: "check oven in 2 hours", want: "Check oven|event|2026-12-01||17:00||"},
		{in: "vet next month", want: "Vet|event|2027-01-01||||"},
		{in: "renew passport march", want: "Renew passport|event|2027-03-01||||"},
		{in: "renew passport by march 1", want: "Renew passport|event|2027-03-01||||"},
		{in: "dentist next week", want: "Dentist|event|2026-12-07||||"},
		{in: "starting dec 1", want: "|event|2026-12-01||||"},
		{in: "skip dec 24", want: "|event|||||", ex: []string{"2026-12-24"}, problem: "needs a date"},
		{in: "concert 7-10pm dec 12", want: "Concert|event|2026-12-12||19:00|22:00|"},
		{in: "shift dec 12 from 9 to 5", want: "Shift|event|2026-12-12||09:00|17:00|"},
		{in: "party dec 31 9pm to 1", want: "Party|event|2026-12-31||21:00|01:00|"},
		{in: "Dentist Thu 2:30 P.M.", want: "Dentist|event|2026-12-03||14:30||"},
		{in: "Call Bob about the Mon report fri", want: "Call Bob about the Mon report|event|2026-12-04||||"},
	}
	for _, c := range cases {
		p := ParseQuick(c.in, now, loc)
		got := strings.Join([]string{p.Title, p.Category, p.Start, p.End, p.StartTime, p.EndTime, p.RRule}, "|")
		if got != c.want {
			t.Errorf("%q\n got %s\nwant %s\n say %s %v", c.in, got, c.want, p.Say, p.Problems)
		}
		if !reflect.DeepEqual(p.Alerts, c.alerts) {
			t.Errorf("%q alerts %+v, want %+v", c.in, p.Alerts, c.alerts)
		}
		if !slices.Equal(p.ExDates, c.ex) {
			t.Errorf("%q exdates %v, want %v", c.in, p.ExDates, c.ex)
		}
		hasProblem := slices.ContainsFunc(p.Problems, func(s string) bool { return c.problem != "" && strings.Contains(s, c.problem) })
		if c.problem != "" && !hasProblem || c.problem == "" && len(p.Problems) > 0 {
			t.Errorf("%q problems %v, want %q", c.in, p.Problems, c.problem)
		}
		if p.Say == "" {
			t.Errorf("%q has no say line", c.in)
		}
	}
}

func TestParseQuickTokens(t *testing.T) {
	now, loc := quickNow(t)
	in := "dentist thu 2:30p alert 1h"
	p := ParseQuick(in, now, loc)
	var got []string
	for _, k := range p.Tokens {
		got = append(got, k.Kind+":"+in[k.Start:k.End])
	}
	want := []string{"date:thu", "time:2:30p", "alert:alert 1h"}
	if !slices.Equal(got, want) {
		t.Errorf("tokens %v, want %v", got, want)
	}

	in = "partner works every other mon wed fri 11p to 7a skip dec 24"
	p = ParseQuick(in, now, loc)
	got = nil
	for _, k := range p.Tokens {
		got = append(got, k.Kind+":"+in[k.Start:k.End])
	}
	want = []string{"category:partner", "repeat:every other", "repeat:mon wed fri", "time:11p to 7a", "skip:skip dec 24"}
	if !slices.Equal(got, want) {
		t.Errorf("tokens %v, want %v", got, want)
	}

	in = "off dec 24 to jan 1"
	p = ParseQuick(in, now, loc)
	got = nil
	for _, k := range p.Tokens {
		got = append(got, k.Kind+":"+in[k.Start:k.End])
	}
	want = []string{"category:off", "date:dec 24 to jan 1"}
	if !slices.Equal(got, want) {
		t.Errorf("tokens %v, want %v", got, want)
	}
}

func TestParseQuickSay(t *testing.T) {
	now, loc := quickNow(t)
	cases := []struct{ in, say string }{
		{"dentist thu 2:30p alert 1h", "Dentist on Thu Dec 3 at 2:30pm, alert 1 hour before."},
		{"partner works every other mon wed fri 11p to 7a", "Partner works on Partner's calendar from 11pm to 7am the next day, every other week on Mon, Wed and Fri from Tue Dec 1."},
		{"off dec 24 to jan 1", "Time off from Thu Dec 24 to Fri Jan 1, 2027, all day."},
		{"thanksgiving 4th thursday of november", "Thanksgiving, every year on the fourth Thursday of November from Thu Nov 25, 2027."},
		{"todo buy milk", "Buy milk as a todo, with no date yet."},
		{"every 2nd and 4th thursday", "Something, on the second and fourth Thursday of every month from Thu Dec 10."},
		{"pay water bill on the last day of every month", "Pay water bill, every month on the last day from Thu Dec 31."},
	}
	for _, c := range cases {
		if got := ParseQuick(c.in, now, loc).Say; got != c.say {
			t.Errorf("%q\n got %s\nwant %s", c.in, got, c.say)
		}
	}
}

func TestPartnerFrom(t *testing.T) {
	name, re := partnerFrom(" Jo , jojo ")
	if name != "Jo" || !re.MatchString("jojo works") || !re.MatchString("partner off") || re.MatchString("joe") {
		t.Errorf("got %q %v", name, re)
	}
	if name, _ := partnerFrom(""); name != "Partner" {
		t.Errorf("empty gave %q", name)
	}
}
