package main

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (s *site) calendarRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /jobs", s.auth.RequireAuth(s.home))
	mux.HandleFunc("GET /events/new", s.auth.RequireAuth(s.calNewPage))
	mux.HandleFunc("GET /events/{id}", s.auth.RequireAuth(s.calEventPage))
	mux.HandleFunc("POST /events", s.auth.RequireAuth(s.calCreate))
	mux.HandleFunc("POST /events/{id}", s.auth.RequireAuth(s.calSave))
	mux.HandleFunc("POST /events/{id}/delete", s.auth.RequireAuth(s.calDelete))
	mux.HandleFunc("POST /events/{id}/done", s.auth.RequireAuth(s.calOcc("done")))
	mux.HandleFunc("POST /events/{id}/skip", s.auth.RequireAuth(s.calOcc("skip")))
	mux.HandleFunc("POST /events/{id}/putback", s.auth.RequireAuth(s.calOcc("putback")))
	mux.HandleFunc("POST /events/{id}/move", s.auth.RequireAuth(s.calOcc("move")))
	mux.HandleFunc("POST /events/quick", s.auth.RequireAuth(s.calQuick))
	mux.HandleFunc("POST /events/parse", s.auth.RequireAuthJSON(s.calParse))
	mux.HandleFunc("POST /events/dates", s.auth.RequireAuthJSON(s.calDates))
	mux.HandleFunc("POST /changes/{id}/undo", s.auth.RequireAuth(s.calUndo))
	mux.HandleFunc("POST /changes/undo-group", s.auth.RequireAuthJSON(s.calUndoGroup))
}

var calWho = Who{By: "you"}

// ------------------------------------------------------------ flash

const calFlashCookie = "cal_flash"

// calFlash leaves a toast for the page a redirect lands on, in a cookie so no
// text a stranger could write rides in a link.
func calFlash(w http.ResponseWriter, kind, text string) {
	http.SetCookie(w, &http.Cookie{Name: calFlashCookie, Value: url.QueryEscape(kind + "|" + text), Path: "/",
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 60})
}

func calTakeFlash(w http.ResponseWriter, r *http.Request) (kind, text string) {
	c, err := r.Cookie(calFlashCookie)
	if err != nil {
		return "", ""
	}
	http.SetCookie(w, &http.Cookie{Name: calFlashCookie, Path: "/", Secure: true, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: -1})
	v, _ := url.QueryUnescape(c.Value)
	kind, text, _ = strings.Cut(v, "|")
	return kind, text
}

// calBack is where a form on the calendar goes back to, which must be a page
// here.
func calBack(r *http.Request) string {
	b := r.FormValue("back")
	for i := range len(b) {
		if b[i] < 0x20 || b[i] == 0x7f {
			return "/"
		}
	}
	// Browsers read /\ as //, so either would leave the site.
	if strings.HasPrefix(b, "//") || strings.HasPrefix(b, `/\`) {
		return "/"
	}
	u, err := url.Parse(b)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || !strings.HasPrefix(u.Path, "/") {
		return "/"
	}
	return b
}

// calBackTo is back with the selected day changed to d.
func calBackTo(back string, d Date) string {
	if d.IsZero() {
		return back
	}
	u, err := url.Parse(back)
	if err != nil || u.Path != "/" {
		u = &url.URL{Path: "/"}
	}
	q := u.Query()
	q.Set("m", d.String()[:7])
	q.Set("d", d.String())
	u.RawQuery = q.Encode()
	return u.String()
}

// calHideCookie keeps the last filters on this device, for an address that
// doesn't say any.
const calHideCookie = "cal_hide"

// ------------------------------------------------------------ words

func calDay(d, today Date) string {
	out := d.Weekday().String()[:3] + " " + d.Month.String()[:3] + " " + strconv.Itoa(d.Day)
	if d.Year != today.Year {
		out += " " + strconv.Itoa(d.Year)
	}
	return out
}

// calShortDay is Dec 4 with the year only when it isn't this one.
func calShortDay(d, today Date) string {
	out := d.Month.String()[:3] + " " + strconv.Itoa(d.Day)
	if d.Year != today.Year {
		out += " " + strconv.Itoa(d.Year)
	}
	return out
}

// calTimes is an occurrence's time of day in words, all day, 10a or 11p to 7a.
func calTimes(start, end string) string {
	switch {
	case start == "":
		return "all day"
	case end == "":
		return calClock(start)
	}
	return calClock(start) + " to " + calClock(end)
}

// calWhen is when an event happens, its date or span and its time.
func calWhen(ev Event, today Date) string {
	if ev.Undated() {
		return "no date, on the todo list"
	}
	out := calDay(ev.Start, today)
	if !ev.End.IsZero() {
		out += " to " + calDay(ev.End, today)
	}
	if ev.StartTime != "" {
		out += ", " + calTimes(ev.StartTime, ev.EndTime)
	}
	return out
}

func calAlertWords(a Alert) string {
	if a.ByDay() && len(a.AtTime) == 5 {
		return qSayAlert(QuickAlert{DaysBefore: a.DaysBefore, At: a.AtTime})
	}
	if a.MinutesBefore == 0 {
		return "when it starts"
	}
	return qSayAlert(QuickAlert{MinutesBefore: a.MinutesBefore, Timed: true})
}

func calAlertsWords(list []Alert) string {
	var out []string
	for _, a := range list {
		if a.Enabled {
			out = append(out, calAlertWords(a))
		}
	}
	if len(out) == 0 {
		return "no alert"
	}
	return strings.Join(out, " · ")
}

var calNth = []string{"", "first", "second", "third", "fourth", "fifth"}

// calRepeatWords reads an event's rule back in words, never as the rule.
func calRepeatWords(ev Event) string {
	r, ok := ev.rule()
	if !ok {
		return ""
	}
	n := max(r.Interval, 1)
	every := func(one, many string) string {
		switch n {
		case 1:
			return "every " + one
		case 2:
			return "every other " + one
		}
		return "every " + strconv.Itoa(n) + " " + many
	}
	var out string
	switch r.Freq {
	case "DAILY":
		out = every("day", "days")
	case "WEEKLY":
		out = every("week", "weeks")
		var days []string
		for _, d := range r.ByDay {
			days = append(days, d.Day.String()[:3])
		}
		if len(days) == 0 {
			days = []string{ev.Start.Weekday().String()[:3]}
		}
		if len(days) == 5 && !slices.Contains(days, "Sat") && !slices.Contains(days, "Sun") && n == 1 {
			out = "every weekday"
		} else {
			out += " on " + strings.Join(days, ", ")
		}
	case "MONTHLY":
		out = every("month", "months")
		switch {
		case len(r.ByDay) == 1 && r.ByDay[0].N != 0:
			out += " on the " + calNthWord(r.ByDay[0].N) + " " + r.ByDay[0].Day.String()
		case len(r.ByMonthDay) > 0:
			var ds []string
			for _, d := range r.ByMonthDay {
				if d == -1 {
					ds = append(ds, "last day")
				} else {
					ds = append(ds, ordinal(d))
				}
			}
			out += " on the " + strings.Join(ds, " and ")
		default:
			out += " on the " + ordinal(ev.Start.Day)
		}
	case "YEARLY":
		out = every("year", "years")
		switch {
		case r.HasEaster:
			out += " on Easter"
			if r.Easter != 0 {
				out = every("year", "years") + ", " + plural(calAbs(r.Easter), "day", "days") + map[bool]string{true: " after", false: " before"}[r.Easter > 0] + " Easter"
			}
		case len(r.ByDay) == 1 && r.ByDay[0].N != 0:
			m := ev.Start.Month
			if len(r.ByMonth) == 1 {
				m = time.Month(r.ByMonth[0])
			}
			out += " on the " + calNthWord(r.ByDay[0].N) + " " + r.ByDay[0].Day.String() + " of " + m.String()
		default:
			out += " on " + ev.Start.Month.String()[:3] + " " + strconv.Itoa(ev.Start.Day)
		}
	default:
		return "repeats"
	}
	switch {
	case r.Count > 0:
		out += ", " + plural(r.Count, "time", "times")
	case !r.Until.IsZero():
		out += ", until " + calDay(r.Until, r.Until)
	}
	return out
}

func calNthWord(n int) string {
	if n < 0 {
		return "last"
	}
	if n < len(calNth) {
		return calNth[n]
	}
	return ordinal(n)
}

func calAbs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// calNext is the next n dates an event lands on from from, skipped ones left
// out and moved ones where they went.
func calNext(ev Event, ov map[Date]Override, from Date, n int, today Date) []string {
	var out []string
	if ev.Undated() {
		return nil
	}
	if ev.RRule == "" {
		from = ev.Start
	}
	for d := range ev.Dates(from) {
		o := ov[d]
		if o.Cancelled {
			continue
		}
		oc := ev.occurrence(d, o)
		line := calDay(oc.Date, today)
		if oc.StartTime != "" {
			line += " " + calTimes(oc.StartTime, oc.EndTime)
		}
		out = append(out, line)
		if len(out) >= n {
			break
		}
	}
	return out
}

// ------------------------------------------------------------ the month

// calView is what the calendar's address picks, the month, the day and the
// filters turned off.
type calView struct {
	Month, Day Date
	Hide       []string
}

func calViewOf(q url.Values, today Date) calView {
	v := calView{Day: today}
	if d, err := ParseDate(q.Get("d")); err == nil && q.Get("d") != "" {
		v.Day = d
	}
	v.Month = NewDate(v.Day.Year, v.Day.Month, 1)
	if t, err := time.Parse("2006-01", q.Get("m")); err == nil {
		v.Month = NewDate(t.Year(), t.Month(), 1)
		if v.Day.Year != t.Year() || v.Day.Month != t.Month() {
			v.Day = v.Month
			if today.Year == t.Year() && today.Month == t.Month() {
				v.Day = today
			}
		}
	}
	for _, h := range strings.Split(q.Get("hide"), ",") {
		if _, ok := calCatNames[h]; (ok || slices.Contains(Categories, h)) && !slices.Contains(v.Hide, h) {
			v.Hide = append(v.Hide, h)
		}
	}
	slices.Sort(v.Hide)
	return v
}

func (v calView) hidden(cat string) bool { return slices.Contains(v.Hide, cat) }

func (v calView) url(m, d Date, hide []string) string {
	q := url.Values{}
	q.Set("m", m.String()[:7])
	q.Set("d", d.String())
	if len(hide) > 0 {
		q.Set("hide", strings.Join(hide, ","))
	}
	return "/?" + q.Encode()
}

func (v calView) URL() string { return v.url(v.Month, v.Day, v.Hide) }

// calChip is one filter toggle, a link that flips it.
type calChip struct {
	calCat
	On   bool
	Href string
	Hide string
}

// calEntry is one thing in the selected day's list.
type calEntry struct {
	EventID, JobID int64
	Orig           Date
	Title, Cat     string
	Mark           string
	When           string
	Repeat, Alerts string
	By             string
	Todo, Done     bool
	Repeats        bool
	Href           string
}

type calChange struct {
	ID         int64
	Text       string
	By, Ago    string
	Cat, Mark  string
	Undoable   bool
	At         time.Time
	EventTitle string
}

var calActions = map[string]string{"create": "Added", "update": "Changed", "delete": "Deleted", "skip": "Skipped a day of",
	"put back": "Put back a day of", "done": "Ticked", "undone": "Unticked", "move": "Moved a day of", "undo": "Undid a change to"}

func calChangeOf(c Change) calChange {
	out := calChange{ID: c.ID, By: c.By, Ago: ago(c.At), At: c.At, Undoable: true}
	verb := calActions[c.Action]
	if verb == "" {
		verb = capital(c.Action)
	}
	out.Text = verb + " " + c.Title()
	sn := c.After
	if sn == nil {
		sn = c.Before
	}
	if sn != nil {
		out.Cat = sn.Event.Category
		out.Mark = calCatNames[out.Cat].Mark
	}
	return out
}

func calSpell(n int) string { return strings.ToLower(spellNumber(n)) }

// calendarHome is the signed in home page, a month with the picked day beside
// it.
func (s *site) calendarHome(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Has("paused") || q.Has("resumed") {
		http.Redirect(w, r, "/jobs?"+r.URL.RawQuery, http.StatusSeeOther)
		return
	}
	now := time.Now().In(s.loc)
	today := DateOf(now)
	if !q.Has("hide") {
		if c, err := r.Cookie(calHideCookie); err == nil {
			h, _ := url.QueryUnescape(c.Value)
			q.Set("hide", h)
		}
	}
	v := calViewOf(q, today)
	if r.URL.Query().Has("hide") {
		http.SetCookie(w, &http.Cookie{Name: calHideCookie, Value: url.QueryEscape(strings.Join(v.Hide, ",")), Path: "/",
			Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 400 * 24 * 3600})
	}
	last := v.Month.AddDays(40)
	last = NewDate(last.Year, last.Month, 1).AddDays(-1)
	start := v.Month.AddDays(-int(v.Month.Weekday()))
	end := last.AddDays(6 - int(last.Weekday()))

	all, err := s.store.Occurrences(start, end)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	occs := slices.DeleteFunc(slices.Clone(all), func(oc Occurrence) bool { return v.hidden(oc.Event.Category) })
	jobs, _ := s.liveJobs()
	var checks []Job
	if !v.hidden("jobs") {
		lo, hi := start.In(s.loc), end.AddDays(1).In(s.loc)
		for _, j := range jobs {
			if j.Enabled && j.Once() && j.Kind == "prompt" && !j.At.Before(lo) && j.At.Before(hi) {
				checks = append(checks, j)
			}
		}
	}
	var overdue []Occurrence
	if !v.hidden("todo") {
		overdue, _ = s.store.OpenOverdue(today)
	}
	weeks := calGrid(start, end, today, v.Day, v.Month.Month, occs, checks, len(overdue), s.loc, func(d Date) string {
		return v.url(v.Month, d, v.Hide) + "#day"
	})

	// The head counts the month and the year's time off over everything, so a
	// filter can't make it lie.
	var events, open int
	for _, oc := range all {
		if oc.Date.Month != v.Month.Month || oc.Date.Year != v.Month.Year {
			continue
		}
		if oc.Event.Category == "todo" {
			if !oc.Done {
				open++
			}
		} else {
			events++
		}
	}
	offTaken, offBooked := s.calOffDays(today)

	thisMonth := v.Month.Year == today.Year && v.Month.Month == today.Month
	name := v.Month.Month.String()
	if v.Month.Year != today.Year {
		name += " " + strconv.Itoa(v.Month.Year)
	}
	head := template.HTML(template.HTMLEscapeString(name))
	switch {
	case thisMonth && len(overdue) > 0:
		head += template.HTML(`, <em class="bad">` + calSpell(len(overdue)) + ` ` + map[bool]string{true: "todo", false: "todos"}[len(overdue) == 1] + ` overdue</em>.`)
	case thisMonth:
		n := 0
		for _, oc := range occs {
			if !oc.Date.After(today) && !oc.End.Before(today) {
				n++
			}
		}
		if n == 0 {
			head += ", nothing today."
		} else {
			head += template.HTML(`, <em>` + calSpell(n) + ` ` + map[bool]string{true: "thing", false: "things"}[n == 1] + ` today</em>.`)
		}
	case events+open == 0:
		head += ", nothing on it yet."
	default:
		head += template.HTML(`, <em>` + template.HTMLEscapeString(plural(events+open, "thing", "things")) + `</em>.`)
	}

	var chips []calChip
	for _, c := range calCats() {
		hide := slices.Clone(v.Hide)
		if v.hidden(c.ID) {
			hide = slices.DeleteFunc(hide, func(h string) bool { return h == c.ID })
		} else {
			hide = append(hide, c.ID)
			slices.Sort(hide)
		}
		// An empty hide is kept in the link so it can clear the saved filters.
		href := v.url(v.Month, v.Day, hide)
		if len(hide) == 0 {
			href += "&hide="
		}
		chips = append(chips, calChip{calCat: c, On: !v.hidden(c.ID), Href: href, Hide: strings.Join(hide, ",")})
	}

	dayList := s.calDayList(v, occs, checks, today)
	var od []calEntry
	if v.Day == today {
		for _, oc := range overdue {
			e := s.calEntryOf(oc, today, map[int64][]Alert{})
			e.When = "from " + calDay(oc.Date, today)
			od = append(od, e)
		}
	}
	var changes []calChange
	if cs, err := s.store.Changes(8); err == nil {
		for _, c := range cs {
			changes = append(changes, calChangeOf(c))
		}
	}
	back := v.URL() + "#day"
	withBack := func(list []calEntry) {
		for i := range list {
			if list[i].EventID > 0 {
				list[i].Href += "&back=" + url.QueryEscape(back)
			}
		}
	}
	var todos, doneTodos []calEntry
	if list, err := s.store.Undated(); err == nil {
		for _, oc := range list {
			e := calEntry{EventID: oc.Event.ID, Title: oc.Event.Title, Cat: "todo", Mark: "todo", Todo: true, Done: oc.Done,
				By: calByWords(oc.Event.CreatedBy), Href: "/events/" + strconv.FormatInt(oc.Event.ID, 10) + "?back=" + url.QueryEscape(back)}
			if oc.Done {
				e.When = "done " + ago(oc.DoneAt)
				doneTodos = append(doneTodos, e)
			} else {
				e.When = "added " + ago(oc.Event.Created)
				todos = append(todos, e)
			}
		}
	}
	withBack(dayList)
	withBack(od)
	kind, text := calTakeFlash(w, r)
	prev := NewDate(v.Month.AddDays(-1).Year, v.Month.AddDays(-1).Month, 1)
	next := last.AddDays(1)
	pick := func(m Date) Date {
		if m.Year == today.Year && m.Month == today.Month {
			return today
		}
		return m
	}
	s.render(w, 200, "calendar.html", map[string]any{
		"Title": "Calendar", "Suite": s.chrome("calendar", jobs), "Headline": head, "View": v, "Weeks": weeks,
		"Chips": chips, "Today": today, "ThisMonth": thisMonth, "Events": events, "Open": open, "OffTaken": offTaken, "OffBooked": offBooked,
		"Prev": prev, "Next": next, "PrevHref": v.url(prev, pick(prev), v.Hide), "NextHref": v.url(next, pick(next), v.Hide),
		"TodayHref": v.url(NewDate(today.Year, today.Month, 1), today, v.Hide),
		"DayList":   dayList, "Overdue": od, "DayName": calDay(v.Day, today), "IsToday": v.Day == today,
		"Changes": changes, "Back": back, "Todos": todos, "DoneTodos": doneTodos, "FlashKind": kind, "Flash": text, "Examples": calExamples,
		"NewHref": "/events/new?d=" + v.Day.String() + "&back=" + url.QueryEscape(back), "MonthName": name, "OverdueN": len(overdue),
	})
}

var calExamples = []string{"dentist thu 2:30p", "off dec 24 to jan 1", "todo call the bank friday",
	"mom's birthday march 3", "trash every tue 7p", "partner works every other mon wed fri 11p to 7a"}

// calOffDays is how many days of this year were time off up to today and how
// many more are booked, each day counted once however many entries cover it.
func (s *site) calOffDays(today Date) (taken, booked int) {
	jan := NewDate(today.Year, time.January, 1)
	dec := NewDate(today.Year, time.December, 31)
	occs, err := s.store.Search("", jan, dec, "off")
	if err != nil {
		return 0, 0
	}
	seen := map[Date]bool{}
	for _, oc := range occs {
		for d := oc.Date; !d.After(oc.End) && !d.After(dec); d = d.AddDays(1) {
			if d.Before(jan) || seen[d] {
				continue
			}
			seen[d] = true
			if d.After(today) {
				booked++
			} else {
				taken++
			}
		}
	}
	return taken, booked
}

func (s *site) calEntryOf(oc Occurrence, today Date, alerts map[int64][]Alert) calEntry {
	ev := oc.Event
	list, ok := alerts[ev.ID]
	if !ok {
		list, _ = s.store.Alerts(ev.ID)
		alerts[ev.ID] = list
	}
	e := calEntry{EventID: ev.ID, Orig: oc.Orig, Title: ev.Title, Cat: ev.Category, Mark: calCatNames[ev.Category].Mark,
		When: calTimes(oc.StartTime, oc.EndTime), Repeat: calRepeatWords(ev), Alerts: calAlertsWords(list),
		By: calByWords(ev.CreatedBy), Todo: ev.Category == "todo", Done: oc.Done, Repeats: ev.RRule != "",
		Href: "/events/" + strconv.FormatInt(ev.ID, 10) + "?d=" + oc.Orig.String()}
	if oc.End.After(oc.Date) {
		e.When = calShortDay(oc.Date, today) + " to " + calShortDay(oc.End, today)
	}
	if e.Mark == "" {
		e.Mark = ev.Category
	}
	return e
}

// calByWords is who added something, left out when it was added here, since
// that's most of them.
func calByWords(by string) string {
	if by == calWho.By {
		return ""
	}
	return by
}

func (s *site) calDayList(v calView, occs []Occurrence, checks []Job, today Date) []calEntry {
	alerts := map[int64][]Alert{}
	var out []calEntry
	for _, oc := range occs {
		if oc.Date.After(v.Day) || oc.End.Before(v.Day) {
			continue
		}
		out = append(out, s.calEntryOf(oc, today, alerts))
	}
	for _, j := range checks {
		if DateOf(j.At.In(s.loc)) != v.Day {
			continue
		}
		out = append(out, calEntry{JobID: j.ID, Title: j.Name, Cat: "jobs", Mark: "job", When: s.clock(j.At),
			Alerts: "pushes when it finds something", By: j.CreatedBy, Href: "/jobs/" + strconv.FormatInt(j.ID, 10)})
	}
	return out
}

// ------------------------------------------------------------ day actions

// calOcc handles the buttons on one day of an event, then goes back to it.
func (s *site) calOcc(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		var orig Date
		var err error
		if action != "done" || r.FormValue("orig") != "" {
			orig, err = ParseDate(r.FormValue("orig"))
		}
		back := calBack(r)
		if err == nil {
			switch action {
			case "done":
				err = s.store.SetDone(id, orig, r.FormValue("done") == "1", calWho)
			case "skip":
				err = s.store.Skip(id, orig, calWho)
			case "putback":
				err = s.store.PutBack(id, orig, calWho)
			case "move":
				var to Date
				if to, err = ParseDate(r.FormValue("to")); err == nil {
					err = s.store.Move(id, orig, to, "", "", calWho)
				}
			}
		}
		if err != nil {
			calFlash(w, "bad", "That didn't save, "+err.Error())
		} else {
			s.sched.Wake()
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
	}
}

func (s *site) calUndo(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.Undo(id, calWho); err != nil {
		calFlash(w, "bad", "Couldn't undo that. "+capital(err.Error()))
	} else {
		s.sched.Wake()
		calFlash(w, "", "Undone")
	}
	http.Redirect(w, r, calBack(r), http.StatusSeeOther)
}

// calUndoGroup undoes a whole import or batch, for the import panel.
func (s *site) calUndoGroup(w http.ResponseWriter, r *http.Request) {
	if err := s.store.UndoGroup(r.FormValue("group"), calWho); err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	s.sched.Wake()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ------------------------------------------------------------ quick add

// calSeg is a piece of what was typed, a part the parser read or plain text.
type calSeg struct {
	Text string `json:"text"`
	Kind string `json:"kind"`
}

// calPreview is what the quick add box understood, for the live preview and
// the page shown without scripting.
type calPreview struct {
	OK       bool     `json:"ok"`
	Error    string   `json:"error,omitempty"`
	Title    string   `json:"title"`
	Category string   `json:"category"`
	Label    string   `json:"label"`
	When     string   `json:"when"`
	Repeat   string   `json:"repeat"`
	Alerts   string   `json:"alerts"`
	Next     []string `json:"next"`
	Segs     []calSeg `json:"segs"`
	Problems []string `json:"problems"`
	Say      string   `json:"say"`
}

// calFromParsed turns the quick add box's reading into an event and its
// alerts. A todo with no date goes on the undated list.
func calFromParsed(p Parsed) (Event, []Alert, error) {
	ev := Event{Title: p.Title, Category: p.Category, StartTime: p.StartTime, EndTime: p.EndTime, RRule: p.RRule}
	if p.Start == "" {
		if p.Category != "todo" {
			return ev, nil, errors.New("say when, like friday, dec 4 or every tuesday")
		}
	} else {
		d, err := ParseDate(p.Start)
		if err != nil {
			return ev, nil, err
		}
		ev.Start = d
	}
	if p.End != "" {
		d, err := ParseDate(p.End)
		if err != nil {
			return ev, nil, err
		}
		ev.End = d
	}
	ev.AllDay = ev.StartTime == ""
	var alerts []Alert
	for _, a := range p.Alerts {
		if a.Timed {
			alerts = append(alerts, Alert{MinutesBefore: a.MinutesBefore, Enabled: true})
		} else {
			alerts = append(alerts, Alert{DaysBefore: a.DaysBefore, AtTime: a.At, Enabled: true})
		}
	}
	if strings.TrimSpace(ev.Title) == "" {
		return ev, alerts, errors.New("say what it is")
	}
	check := ev
	if err := check.normalize(); err != nil {
		return ev, alerts, err
	}
	if alerts != nil {
		if err := checkAlerts(check, alerts); err != nil {
			return ev, alerts, err
		}
	}
	return ev, alerts, nil
}

func calSegs(in string, toks []QuickToken) []calSeg {
	toks = slices.Clone(toks)
	slices.SortFunc(toks, func(a, b QuickToken) int { return a.Start - b.Start })
	var out []calSeg
	at := 0
	for _, t := range toks {
		if t.Start < at || t.End > len(in) || t.Start >= t.End {
			continue
		}
		if t.Start > at {
			out = append(out, calSeg{Text: in[at:t.Start]})
		}
		out = append(out, calSeg{Text: in[t.Start:t.End], Kind: t.Kind})
		at = t.End
	}
	if at < len(in) {
		out = append(out, calSeg{Text: in[at:]})
	}
	return out
}

func (s *site) calPreviewOf(in string) (calPreview, Parsed, Event, []Alert, error) {
	now := time.Now().In(s.loc)
	today := DateOf(now)
	p := ParseQuick(in, now, s.loc)
	ev, alerts, err := calFromParsed(p)
	pv := calPreview{Title: ev.Title, Category: ev.Category, Segs: calSegs(in, p.Tokens), Problems: p.Problems, Say: p.Say}
	if pv.Category == "" {
		pv.Category = "event"
	}
	pv.Label = catLabel(pv.Category)
	if err != nil {
		pv.Error = err.Error()
		return pv, p, ev, alerts, err
	}
	pv.OK = true
	pv.When = calWhen(ev, today)
	pv.Repeat = calRepeatWords(ev)
	if pv.Repeat == "" {
		pv.Repeat = "once"
	}
	shown := alerts
	if ev.Undated() {
		shown = []Alert{}
	}
	if shown == nil {
		n := ev
		_ = n.normalize()
		shown = defaultAlerts(n)
	}
	pv.Alerts = calAlertsWords(shown)
	ov := map[Date]Override{}
	for _, x := range p.ExDates {
		if d, err := ParseDate(x); err == nil {
			ov[d] = Override{Cancelled: true}
		}
	}
	from := today
	if ev.Start.After(today) {
		from = ev.Start
	}
	pv.Next = calNext(ev, ov, from, 4, today)
	return pv, p, ev, alerts, nil
}

func (s *site) calParse(w http.ResponseWriter, r *http.Request) {
	pv, _, _, _, _ := s.calPreviewOf(r.FormValue("q"))
	writeJSON(w, 200, pv)
}

// calQuick adds what the quick add box says. Without confirm it shows what it
// understood first, which is the way it works without scripting.
func (s *site) calQuick(w http.ResponseWriter, r *http.Request) {
	in := strings.TrimSpace(r.FormValue("q"))
	back := calBack(r)
	if in == "" {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	pv, p, ev, alerts, err := s.calPreviewOf(in)
	if err != nil || r.FormValue("confirm") != "1" {
		jobs, _ := s.liveJobs()
		code := 200
		if err != nil {
			code = 400
		}
		s.render(w, code, "quick.html", map[string]any{"Title": "Quick add", "Suite": s.chrome("calendar", jobs),
			"Preview": pv, "Q": in, "Back": back})
		return
	}
	who := Who{By: calWho.By, Group: newUID()}
	got, err := s.store.CreateEvent(ev, alerts, who)
	if err != nil {
		calFlash(w, "bad", "Not added, "+err.Error())
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	for _, x := range p.ExDates {
		if d, err := ParseDate(x); err == nil {
			_ = s.store.Skip(got.ID, d, who)
		}
	}
	s.sched.Wake()
	calFlash(w, "ok", "Added "+got.Title+", "+pv.When)
	http.Redirect(w, r, calBackTo(back, got.Start), http.StatusSeeOther)
}

// ------------------------------------------------------------ the event page

// calAlertRow is one alert as the form edits it, N units before, and at a
// time of day when the unit is days.
type calAlertRow struct {
	N     int
	Unit  string
	At    string
	Blank bool
}

func calRowOf(a Alert) calAlertRow {
	switch {
	case a.ByDay():
		return calAlertRow{N: a.DaysBefore, Unit: "days", At: a.AtTime}
	case a.MinutesBefore > 0 && a.MinutesBefore%60 == 0:
		return calAlertRow{N: a.MinutesBefore / 60, Unit: "hours"}
	}
	return calAlertRow{N: a.MinutesBefore, Unit: "minutes"}
}

// calForm is the event form's fields, filled from an event or from what was
// posted.
type calForm struct {
	Event              Event
	Date, End          string
	StartTime, EndTime string
	AllDay             bool
	Occ                string
	Repeat             string
	Every              int
	Days               []string
	Monthly            string
	Ends               string
	Until              string
	Count              int
	Custom             string
	KeepRule           string
	Alerts             []calAlertRow
	Defaults           bool
	Scope              bool
	ScopePick          string
}

var calWeekCodes = []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}

// calDayChip is one weekday checkbox in the repeat fields.
type calDayChip struct {
	Code, Name string
	On         bool
}

func (f calForm) DayChips() []calDayChip {
	var out []calDayChip
	for i, c := range calWeekCodes {
		out = append(out, calDayChip{Code: c, Name: time.Weekday(i).String()[:3], On: slices.Contains(f.Days, c)})
	}
	return out
}

func (f calForm) date() Date { return dateOrZero(f.Date) }

// BlankAlert is the empty row at the end of the alerts, so one can be added
// without scripting.
func (f calForm) BlankAlert() calAlertRow {
	if f.AllDay {
		return calAlertRow{Unit: "days", At: "09:00", Blank: true}
	}
	return calAlertRow{Unit: "minutes", Blank: true}
}

func (f calForm) OccName() string {
	d := dateOrZero(f.Occ)
	return calDay(d, d)
}

func catLabel(id string) string {
	if c, ok := calCatNames[id]; ok {
		return c.Label
	}
	return capital(id)
}

// DateWords, NthWords and LastWords say the monthly choices for the form's
// date.
func (f calForm) DateWords() string {
	if d := f.date(); !d.IsZero() {
		return "on the " + ordinal(d.Day)
	}
	return "on the date"
}

func (f calForm) NthWords() string {
	if d := f.date(); !d.IsZero() {
		return "on the " + calNth[min((d.Day-1)/7+1, 5)] + " " + d.Weekday().String()
	}
	return "on the same weekday"
}

func (f calForm) LastWords() string {
	if d := f.date(); !d.IsZero() && d.AddDays(7).Month != d.Month {
		return "on the last " + d.Weekday().String()
	}
	return ""
}

// rule builds the repeat fields into a rule, starting on start.
func (f calForm) rule(start Date) (string, error) {
	if f.Repeat == "custom" {
		return f.KeepRule, nil
	}
	if f.Repeat == "" || f.Repeat == "none" {
		return "", nil
	}
	r := RRule{Interval: max(f.Every, 1), Wkst: time.Monday}
	switch f.Repeat {
	case "daily":
		r.Freq = "DAILY"
	case "weekly":
		r.Freq = "WEEKLY"
		for i, c := range calWeekCodes {
			if slices.Contains(f.Days, c) {
				r.ByDay = append(r.ByDay, NthDay{Day: time.Weekday(i)})
			}
		}
	case "monthly":
		r.Freq = "MONTHLY"
		switch f.Monthly {
		case "nth":
			r.ByDay = []NthDay{{N: min((start.Day-1)/7+1, 5), Day: start.Weekday()}}
		case "last":
			r.ByDay = []NthDay{{N: -1, Day: start.Weekday()}}
		}
	case "yearly":
		r.Freq = "YEARLY"
	default:
		return "", errors.New("repeat is none, daily, weekly, monthly or yearly")
	}
	switch f.Ends {
	case "on":
		u, err := ParseDate(f.Until)
		if err != nil || u.IsZero() {
			return "", errors.New("say the date it ends on")
		}
		if u.Before(start) {
			return "", errors.New("it ends before it starts")
		}
		r.Until = u
	case "after":
		if f.Count < 1 {
			return "", errors.New("say how many times")
		}
		r.Count = f.Count
	}
	return r.String(), nil
}

// calSameDates says two rules on one start give the same dates for a good
// while, which is how the form knows it can show a rule in its own fields.
func calSameDates(a, b string, start Date) bool {
	ra, errA := ParseRRule(a)
	rb, errB := ParseRRule(b)
	if errA != nil || errB != nil {
		return false
	}
	na, nb := ra.Between(start, start, start.AddDays(3660)), rb.Between(start, start, start.AddDays(3660))
	return slices.Equal(na[:min(len(na), 80)], nb[:min(len(nb), 80)])
}

// calFormOf fills the form from an event, showing occ, the occurrence it was
// opened from.
func calFormOf(ev Event, alerts []Alert, oc Occurrence) calForm {
	f := calForm{Event: ev, Date: oc.Date.String(), StartTime: oc.StartTime, EndTime: oc.EndTime, AllDay: ev.AllDay || ev.StartTime == "",
		Repeat: "none", Every: 1, Monthly: "date", Ends: "never"}
	if !oc.End.IsZero() && oc.End != oc.Date {
		f.End = oc.End.String()
	}
	for _, a := range alerts {
		f.Alerts = append(f.Alerts, calRowOf(a))
	}
	r, ok := ev.rule()
	if !ok {
		return f
	}
	f.Every = max(r.Interval, 1)
	switch r.Freq {
	case "DAILY":
		f.Repeat = "daily"
	case "WEEKLY":
		f.Repeat = "weekly"
		for _, d := range r.ByDay {
			f.Days = append(f.Days, calWeekCodes[d.Day])
		}
	case "MONTHLY":
		f.Repeat = "monthly"
		if len(r.ByDay) == 1 && r.ByDay[0].N < 0 {
			f.Monthly = "last"
		} else if len(r.ByDay) == 1 {
			f.Monthly = "nth"
		}
	case "YEARLY":
		f.Repeat = "yearly"
	}
	if len(f.Days) == 0 {
		f.Days = []string{calWeekCodes[ev.Start.Weekday()]}
	}
	switch {
	case r.Count > 0:
		f.Ends, f.Count = "after", r.Count
	case !r.Until.IsZero():
		f.Ends, f.Until = "on", r.Until.String()
	}
	// A rule the fields can't say is kept as it is and named in words.
	shown := f
	shown.Date = ev.Start.String()
	if rebuilt, err := shown.rule(ev.Start); err != nil || !calSameDates(rebuilt, ev.RRule, ev.Start) {
		f.Repeat, f.KeepRule, f.Custom = "custom", ev.RRule, calRepeatWords(ev)
	}
	return f
}

// calRead reads the posted form.
func calRead(r *http.Request) calForm {
	_ = r.ParseForm()
	f := calForm{
		Event:     Event{Title: strings.TrimSpace(r.FormValue("title")), Category: r.FormValue("category"), Notes: strings.TrimSpace(r.FormValue("notes"))},
		Date:      r.FormValue("date"),
		End:       r.FormValue("end_date"),
		StartTime: r.FormValue("start_time"),
		EndTime:   r.FormValue("end_time"),
		AllDay:    r.FormValue("all_day") == "on",
		Occ:       r.FormValue("occ"),
		Repeat:    r.FormValue("repeat"),
		Days:      r.Form["byday"],
		Monthly:   r.FormValue("monthly"),
		Ends:      r.FormValue("ends"),
		Until:     r.FormValue("until"),
		KeepRule:  r.FormValue("keep_rule"),
		Defaults:  r.FormValue("alerts_default") == "on",
		ScopePick: r.FormValue("scope"),
	}
	f.Every, _ = strconv.Atoi(r.FormValue("every"))
	f.Count, _ = strconv.Atoi(r.FormValue("count"))
	if f.Repeat == "custom" {
		f.Custom = "kept as it was"
	}
	ns, units, ats := r.Form["alert_n"], r.Form["alert_unit"], r.Form["alert_at"]
	for i := range ns {
		if strings.TrimSpace(ns[i]) == "" {
			continue
		}
		row := calAlertRow{Unit: "days"}
		row.N, _ = strconv.Atoi(strings.TrimSpace(ns[i]))
		if i < len(units) {
			row.Unit = units[i]
		}
		if i < len(ats) {
			row.At = ats[i]
		}
		f.Alerts = append(f.Alerts, row)
	}
	return f
}

// event turns the form into an event and its alerts, nil alerts meaning the
// category's own.
func (f calForm) event() (Event, []Alert, error) {
	ev := f.Event
	var start Date
	var err error
	if f.Date != "" || f.Event.Category != "todo" {
		if start, err = ParseDate(f.Date); err != nil || f.Date == "" {
			return ev, nil, errors.New("pick a date")
		}
	}
	ev.Start = start
	if f.End != "" {
		if ev.End, err = ParseDate(f.End); err != nil {
			return ev, nil, errors.New("the end date doesn't read as a date")
		}
	}
	if !f.AllDay && f.StartTime != "" {
		ev.StartTime, ev.EndTime = f.StartTime, f.EndTime
	}
	ev.AllDay = ev.StartTime == ""
	if ev.RRule, err = f.rule(start); err != nil {
		return ev, nil, err
	}
	if f.Defaults {
		return ev, nil, nil
	}
	alerts := []Alert{}
	for _, row := range f.Alerts {
		a := Alert{Enabled: true}
		switch row.Unit {
		case "minutes":
			a.MinutesBefore = row.N
		case "hours":
			a.MinutesBefore = row.N * 60
		default:
			a.DaysBefore, a.AtTime = row.N, row.At
			if a.AtTime == "" {
				a.AtTime = "09:00"
			}
		}
		alerts = append(alerts, a)
	}
	return ev, alerts, nil
}

// probe is the form's event for listing its dates, which don't hang on a
// title, so one not typed yet still shows them.
func (f calForm) probe() (Event, error) {
	ev, _, err := f.event()
	if err != nil {
		return ev, err
	}
	if strings.TrimSpace(ev.Title) == "" {
		ev.Title = "untitled"
	}
	return ev, ev.normalize()
}

func (s *site) calPathEvent(w http.ResponseWriter, r *http.Request) (Event, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	ev, err := s.store.Event(id)
	if err != nil {
		s.notFound(w, r, "That event was deleted, or never was.")
		return ev, false
	}
	return ev, true
}

// calOccOf is the occurrence of ev the page was opened from, or its first.
func (s *site) calOccOf(ev Event, d string) (Occurrence, map[Date]Override) {
	list, _ := s.store.Overrides(ev.ID)
	ov := overrideMap(list)
	orig := ev.Start
	if x, err := ParseDate(d); err == nil && d != "" && ev.Lands(x) {
		orig = x
	}
	return ev.occurrence(orig, ov[orig]), ov
}

func (s *site) calEventForm(w http.ResponseWriter, r *http.Request, code int, f calForm, ov map[Date]Override, errText string) {
	now := time.Now().In(s.loc)
	today := DateOf(now)
	ev := f.Event
	var skipped []Date
	for d, o := range ov {
		if o.Cancelled {
			skipped = append(skipped, d)
		}
	}
	slices.SortFunc(skipped, func(a, b Date) int { return a.Compare(b) })
	var next []string
	if probe, err := f.probe(); err == nil {
		from := today
		if probe.Start.After(today) {
			from = probe.Start
		}
		next = calNext(probe, ov, from, 6, today)
	}
	title := "New event"
	if ev.ID > 0 {
		title = "Event"
	}
	jobs, _ := s.liveJobs()
	on := "calendar"
	back := "/"
	if r.FormValue("back") != "" {
		back = calBack(r)
	} else if d := f.date(); !d.IsZero() {
		back = calBackTo("/", d)
	}
	kind, text := calTakeFlash(w, r)
	s.render(w, code, "event.html", map[string]any{"Title": title, "Suite": s.chrome(on, jobs), "Form": f, "Ev": ev,
		"Cats": Categories, "Skipped": skipped, "Next": next, "Error": errText,
		"Today": today, "Back": back, "FlashKind": kind, "Flash": text, "Repeat": calRepeatWords(ev),
		"RepeatOpts": []string{"none", "daily", "weekly", "monthly", "yearly"}})
}

func (s *site) calNewPage(w http.ResponseWriter, r *http.Request) {
	today := DateOf(time.Now().In(s.loc))
	d := today
	if x, err := ParseDate(r.URL.Query().Get("d")); err == nil && r.URL.Query().Get("d") != "" {
		d = x
	}
	cat := r.URL.Query().Get("category")
	if !slices.Contains(Categories, cat) {
		cat = "event"
	}
	f := calForm{Event: Event{Category: cat}, Date: d.String(), AllDay: true, Repeat: "none", Every: 1, Monthly: "date",
		Ends: "never", Defaults: true, Days: []string{calWeekCodes[d.Weekday()]}}
	s.calEventForm(w, r, 200, f, nil, "")
}

func (s *site) calEventPage(w http.ResponseWriter, r *http.Request) {
	ev, ok := s.calPathEvent(w, r)
	if !ok {
		return
	}
	alerts, _ := s.store.Alerts(ev.ID)
	d := r.URL.Query().Get("d")
	oc, ov := s.calOccOf(ev, d)
	f := calFormOf(ev, alerts, oc)
	// So a date given later brings the todo's own alerts.
	f.Defaults = ev.Undated()
	if ev.RRule != "" && d != "" {
		f.Occ, f.Scope, f.ScopePick = oc.Orig.String(), true, "one"
	}
	s.calEventForm(w, r, 200, f, ov, "")
}

func (s *site) calCreate(w http.ResponseWriter, r *http.Request) {
	f := calRead(r)
	ev, alerts, err := f.event()
	if err == nil {
		ev, err = s.store.CreateEvent(ev, alerts, calWho)
	}
	if err != nil {
		s.calEventForm(w, r, 400, f, nil, err.Error())
		return
	}
	s.sched.Wake()
	calFlash(w, "ok", "Added "+ev.Title)
	http.Redirect(w, r, calBackTo(calBack(r), ev.Start), http.StatusSeeOther)
}

// calSave saves the form over an event. From a day of a repeat, only this one
// moves that day and every time shifts the series by as many days as the
// date moved.
func (s *site) calSave(w http.ResponseWriter, r *http.Request) {
	ev, ok := s.calPathEvent(w, r)
	if !ok {
		return
	}
	f := calRead(r)
	f.Event.ID, f.Event.UID, f.Event.Version = ev.ID, ev.UID, ev.Version
	f.Event.CreatedBy, f.Event.UpdatedBy, f.Event.Created, f.Event.Updated = ev.CreatedBy, ev.UpdatedBy, ev.Created, ev.Updated
	version, _ := strconv.Atoi(r.FormValue("version"))
	oc, ov := s.calOccOf(ev, f.Occ)
	if f.Occ != "" && ev.RRule != "" {
		f.Scope = true
	}
	refuse := func(err error) { s.calEventForm(w, r, 400, f, ov, err.Error()) }

	nv, alerts, err := f.event()
	if err != nil {
		refuse(err)
		return
	}
	if f.Scope && f.ScopePick != "all" {
		have, _ := s.store.Alerts(ev.ID)
		same := nv.Title == ev.Title && nv.Category == ev.Category && nv.Notes == ev.Notes && nv.AllDay == ev.AllDay &&
			(f.Repeat == "custom" || calSameDates(nv.RRule, ev.RRule, ev.Start)) && nv.End.IsZero() == ev.End.IsZero() &&
			(alerts == nil || calSameAlerts(alerts, have))
		if !same {
			refuse(errors.New("only the date and time can change for one day, so pick every time to change the rest"))
			return
		}
		if version != ev.Version {
			refuse(ErrVersion)
			return
		}
		st, et := nv.StartTime, nv.EndTime
		if st == ev.StartTime && et == ev.EndTime {
			st, et = "", ""
		}
		if err := s.store.Move(ev.ID, oc.Orig, nv.Start, st, et, calWho); err != nil {
			refuse(err)
			return
		}
		s.sched.Wake()
		calFlash(w, "ok", "Moved that day of "+ev.Title)
		http.Redirect(w, r, calBackTo(calBack(r), nv.Start), http.StatusSeeOther)
		return
	}
	landed := nv.Start
	if !ev.Undated() && !nv.Undated() {
		shift := nv.Start.Sub(oc.Date)
		span := 0
		if !nv.End.IsZero() {
			span = nv.End.Sub(nv.Start)
		}
		nv.Start = ev.Start.AddDays(shift)
		nv.End = Date{}
		if span > 0 {
			nv.End = nv.Start.AddDays(span)
		}
		landed = oc.Date.AddDays(shift)
	}
	if nv.RRule != "" && f.Repeat != "custom" {
		// The weekday choices came from the date on the form, so build them
		// again on the series' own start.
		if nv.RRule, err = f.rule(nv.Start); err != nil {
			refuse(err)
			return
		}
	}
	got, err := s.store.UpdateEvent(nv, version, alerts, calWho)
	if err != nil {
		refuse(err)
		return
	}
	s.sched.Wake()
	calFlash(w, "ok", "Saved "+got.Title)
	http.Redirect(w, r, calBackTo(calBack(r), landed), http.StatusSeeOther)
}

func calSameAlerts(a, b []Alert) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].same(b[i]) {
			return false
		}
	}
	return true
}

func (s *site) calDelete(w http.ResponseWriter, r *http.Request) {
	ev, ok := s.calPathEvent(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteEvent(ev.ID, calWho); err != nil {
		calFlash(w, "bad", "Not deleted, "+err.Error())
		http.Redirect(w, r, "/events/"+strconv.FormatInt(ev.ID, 10), http.StatusSeeOther)
		return
	}
	s.sched.Wake()
	calFlash(w, "", "Deleted "+ev.Title+", undo it under recent changes")
	http.Redirect(w, r, calBackTo(calBack(r), ev.Start), http.StatusSeeOther)
}

// calDates is the next dates the event form would give, for its live list.
func (s *site) calDates(w http.ResponseWriter, r *http.Request) {
	f := calRead(r)
	today := DateOf(time.Now().In(s.loc))
	ev, err := f.probe()
	if err != nil {
		writeJSON(w, 200, map[string]any{"error": err.Error()})
		return
	}
	var ov map[Date]Override
	if id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64); id > 0 {
		list, _ := s.store.Overrides(id)
		ov = overrideMap(list)
	}
	from := today
	if ev.Start.After(today) {
		from = ev.Start
	}
	writeJSON(w, 200, map[string]any{"next": calNext(ev, ov, from, 6, today), "repeat": calRepeatWords(ev)})
}

// liveJobs is every job but the reminders that moved onto the calendar, which
// stay paused in the table until they're dropped.
func (s *site) liveJobs() ([]Job, error) {
	jobs, err := s.store.Jobs()
	return slices.DeleteFunc(jobs, func(j Job) bool { return j.MigratedTo != 0 }), err
}
