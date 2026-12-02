package main

import (
	"math/bits"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// monthItem is one job on one day of the month calendar, its first fire that
// day and how many fires it has that day.
type monthItem struct {
	JobID   int64
	Name    string
	Kind    string
	At      time.Time
	Count   int
	Once    bool
	Snooze  bool
	Failing bool
}

type monthDay struct {
	Day   time.Time
	In    bool
	Today bool
	Past  bool
	Items []monthItem
}

type month struct {
	Start, Prev, Next time.Time
	Weeks             [][]monthDay
	Fires, Days       int
}

// month lays out the weeks that hold first, Sunday first, with every enabled
// job on the days it fires. A repeating job is drawn from its cron line across
// the whole month, past days too, so the pattern reads at a glance.
func (s *site) month(jobs []Job, first, now time.Time) month {
	now = now.In(s.loc)
	today := midnight(now)
	first = time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, s.loc)
	end := first.AddDate(0, 1, 0)
	m := month{Start: first, Prev: first.AddDate(0, -1, 0), Next: end}

	byDay := map[int][]monthItem{}
	for _, j := range jobs {
		if !j.Enabled {
			continue
		}
		it := monthItem{JobID: j.ID, Name: j.Name, Kind: j.Kind, Once: j.Once(), Snooze: j.CreatedBy == "snooze", Failing: j.LastErr != ""}
		if j.Once() {
			if at := j.At.In(s.loc); !j.At.IsZero() && !at.Before(first) && at.Before(end) {
				it.At, it.Count = at, 1
				byDay[at.Day()] = append(byDay[at.Day()], it)
			}
			continue
		}
		e, err := ParseCron(j.Cron)
		if err != nil {
			continue
		}
		perDay := bits.OnesCount64(e.hour) * bits.OnesCount64(e.min)
		for d := first; d.Before(end); d = d.AddDate(0, 0, 1) {
			t, ok := e.Next(d.Add(-time.Second), s.loc)
			if !ok || !sameDay(t, d) {
				continue
			}
			it.At, it.Count = t, perDay
			byDay[d.Day()] = append(byDay[d.Day()], it)
		}
	}

	start := first.AddDate(0, 0, -int(first.Weekday()))
	for d := start; d.Before(end) || d.Weekday() != time.Sunday; d = d.AddDate(0, 0, 1) {
		if d.Weekday() == time.Sunday {
			m.Weeks = append(m.Weeks, nil)
		}
		md := monthDay{Day: d, In: d.Month() == first.Month(), Today: sameDay(d, today), Past: d.Before(today)}
		if md.In {
			md.Items = byDay[d.Day()]
			slices.SortStableFunc(md.Items, func(a, b monthItem) int { return a.At.Compare(b.At) })
			for _, it := range md.Items {
				m.Fires += it.Count
			}
			if len(md.Items) > 0 {
				m.Days++
			}
		}
		m.Weeks[len(m.Weeks)-1] = append(m.Weeks[len(m.Weeks)-1], md)
	}
	return m
}

// List is the days of the month that have anything, for a phone, where the
// grid only has room for dots.
func (m month) List() []monthDay {
	var out []monthDay
	for _, w := range m.Weeks {
		for _, d := range w {
			if d.In && len(d.Items) > 0 {
				out = append(out, d)
			}
		}
	}
	return out
}

// calendarPage is the old address of the month, which is the home page now.
func (s *site) calendarPage(w http.ResponseWriter, r *http.Request) {
	to := "/"
	if r.URL.RawQuery != "" {
		to += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, to, http.StatusMovedPermanently)
}

// calCat is one filter on the calendar, a category or the jobs layer, with
// the short mark it carries where colour alone can't be told apart.
type calCat struct{ ID, Label, Mark string }

var calCatNames = map[string]calCat{
	"holiday":  {"holiday", "Holidays", "hol"},
	"birthday": {"birthday", "Birthdays", "bday"},
	"event":    {"event", "Events", "evt"},
	"todo":     {"todo", "Todos", "todo"},
	"off":      {"off", "Time off", "off"},
	"whitney":  {"whitney", "Whitney", "whit"},
	"jobs":     {"jobs", "Jobs", "job"},
}

// calCats is every category and then jobs, in the order the filters show.
func calCats() []calCat {
	var out []calCat
	for _, id := range append(slices.Clone(Categories), "jobs") {
		c, ok := calCatNames[id]
		if !ok {
			c = calCat{id, capital(id), id}
		}
		out = append(out, c)
	}
	return out
}

// calItem is one line in a day of the month grid.
type calItem struct {
	EventID, JobID int64
	Orig           Date
	Title          string
	Cat            string
	Time           string
	Min            int
	Timed          bool
	Todo, Done     bool
	Job            bool
	// Morning is the tail of an overnight item from the day before, drawn faint.
	Morning bool
	Overdue int
}

// rank orders a day's items, all-day ones first, then todos, then by time,
// and jobs last.
func (it calItem) rank() int {
	switch {
	case it.Overdue > 0:
		return -1
	case it.Job:
		return 3
	case it.Timed || it.Morning:
		return 2
	case it.Todo:
		return 1
	}
	return 0
}

// calBar is a span of days drawn across one week row, cut at the row's edges.
type calBar struct {
	EventID      int64
	Title, Cat   string
	Mark         string
	A, B, Row    int
	ClipL, ClipR bool
	Time         string
	// Wide is a bar across two days or more, which has room for its title on a phone.
	Wide bool
}

type calCell struct {
	Date                Date
	Col                 int
	In, Today, Past     bool
	Sel                 bool
	Items               []calItem
	More                int
	Href, Label, Number string
}

type calWeek struct {
	Cells []calCell
	Bars  []calBar
	Lanes int
}

// calMaxLanes is how many span bars a week row stacks before the rest are
// listed in their days like any other all-day item.
const (
	calMaxLanes = 3
	calRows     = 4
)

// calClock is a stored HH:MM the way the grid prints it, 7p or 2:30p.
func calClock(hhmm string) string {
	return strings.Replace(shortHHMM(hhmm), ":00", "", 1)
}

func calMinutes(hhmm string) int {
	h, m, _ := parseHHMM(hhmm)
	return h*60 + m
}

// calGrid lays out the weeks from start, a Sunday, to end, a Saturday, with
// each occurrence on its days and the one-off checks among jobs. href makes
// the link for a day.
func calGrid(start, end, today, sel Date, month time.Month, occs []Occurrence, jobs []Job, overdue int, loc *time.Location, href func(Date) string) []calWeek {
	days := map[Date][]calItem{}
	var spans []Occurrence
	for _, oc := range occs {
		if oc.End.After(oc.Date) {
			spans = append(spans, oc)
			continue
		}
		it := calItem{EventID: oc.Event.ID, Orig: oc.Orig, Title: oc.Event.Title, Cat: oc.Event.Category,
			Todo: oc.Event.Category == "todo", Done: oc.Done}
		if oc.StartTime != "" {
			it.Timed, it.Time, it.Min = true, calClock(oc.StartTime), calMinutes(oc.StartTime)
			if oc.NextDay {
				it.Time += " to " + calClock(oc.EndTime)
				m := it
				m.Morning, m.Time, m.Min = true, "to "+calClock(oc.EndTime), calMinutes(oc.EndTime)
				days[oc.Date.AddDays(1)] = append(days[oc.Date.AddDays(1)], m)
			}
		}
		days[oc.Date] = append(days[oc.Date], it)
	}
	for _, j := range jobs {
		t := j.At.In(loc)
		d := DateOf(t)
		days[d] = append(days[d], calItem{JobID: j.ID, Title: j.Name, Cat: "jobs", Job: true, Timed: true,
			Time: calClock(t.Format("15:04")), Min: t.Hour()*60 + t.Minute()})
	}
	if overdue > 0 {
		days[today] = append(days[today], calItem{Overdue: overdue, Cat: "todo"})
	}

	var weeks []calWeek
	for ws := start; !ws.After(end); ws = ws.AddDays(7) {
		we := ws.AddDays(6)
		w := calWeek{}
		var lanes []Date
		for _, oc := range spans {
			if oc.Date.After(we) || oc.End.Before(ws) {
				continue
			}
			a, b := oc.Date, oc.End
			if a.Before(ws) {
				a = ws
			}
			if b.After(we) {
				b = we
			}
			lane := 0
			for lane < len(lanes) && !lanes[lane].Before(a) {
				lane++
			}
			if lane >= calMaxLanes {
				for d := a; !d.After(b); d = d.AddDays(1) {
					days[d] = append(days[d], calItem{EventID: oc.Event.ID, Orig: oc.Orig, Title: oc.Event.Title, Cat: oc.Event.Category})
				}
				continue
			}
			if lane == len(lanes) {
				lanes = append(lanes, b)
			} else {
				lanes[lane] = b
			}
			bar := calBar{EventID: oc.Event.ID, Title: oc.Event.Title, Cat: oc.Event.Category, Mark: calCatNames[oc.Event.Category].Mark,
				A: a.Sub(ws) + 1, B: b.Sub(ws) + 2, Row: lane + 2, ClipL: oc.Date.Before(ws), ClipR: oc.End.After(we), Wide: b.Sub(a) >= 1}
			if oc.StartTime != "" && !bar.ClipL {
				bar.Time = calClock(oc.StartTime)
			}
			w.Bars = append(w.Bars, bar)
		}
		w.Lanes = len(lanes)
		room := max(1, calRows-w.Lanes)
		for i := range 7 {
			d := ws.AddDays(i)
			c := calCell{Date: d, Col: i + 1, In: d.Month == month, Today: d == today, Past: d.Before(today), Sel: d == sel,
				Href: href(d), Number: strconv.Itoa(d.Day)}
			if d.Day == 1 {
				c.Number = d.Month.String()[:3] + " 1"
			}
			items := days[d]
			slices.SortStableFunc(items, func(a, b calItem) int {
				if r := a.rank() - b.rank(); r != 0 {
					return r
				}
				return a.Min - b.Min
			})
			n := len(items)
			for _, b := range w.Bars {
				if i+1 >= b.A && i+1 < b.B {
					n++
				}
			}
			c.Label = d.Weekday().String()[:3] + " " + d.Month.String()[:3] + " " + strconv.Itoa(d.Day) + ", " + plural(n, "item", "items")
			if len(items) > room {
				c.More = len(items) - (room - 1)
				items = items[:room-1]
			}
			c.Items = items
			w.Cells = append(w.Cells, c)
		}
		weeks = append(weeks, w)
	}
	return weeks
}
