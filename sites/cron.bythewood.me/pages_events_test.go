package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func calGet(t *testing.T, h http.HandlerFunc, path string, vals ...string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", path, nil)
	for i := 0; i+1 < len(vals); i += 2 {
		r.SetPathValue(vals[i], vals[i+1])
	}
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func calPost(t *testing.T, h http.HandlerFunc, path string, form url.Values, vals ...string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(vals); i += 2 {
		r.SetPathValue(vals[i], vals[i+1])
	}
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func mustEvent(t *testing.T, s *site, ev Event, alerts []Alert) Event {
	t.Helper()
	got, err := s.store.CreateEvent(ev, alerts, Who{By: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCalGridSpansCrossAWeek(t *testing.T) {
	s, _ := newTestSite(t)
	// March 2027 opens on a Monday, so a Friday to Tuesday span crosses a week.
	mustEvent(t, s, Event{Title: "Beach", Category: "off", Start: NewDate(2027, 3, 5), End: NewDate(2027, 3, 9)}, []Alert{})
	mustEvent(t, s, Event{Title: "Shift", Category: "partner", Start: NewDate(2027, 3, 10), StartTime: "23:00", EndTime: "07:00"}, []Alert{})
	start, end := NewDate(2027, 2, 28), NewDate(2027, 4, 3)
	occs, err := s.store.Occurrences(start, end)
	if err != nil {
		t.Fatal(err)
	}
	weeks := calGrid(start, end, NewDate(2027, 3, 2), NewDate(2027, 3, 2), time.March, occs, nil, 0, ny, func(d Date) string { return d.String() })
	if len(weeks) != 5 {
		t.Fatalf("%d weeks", len(weeks))
	}
	b1, b2 := weeks[0].Bars, weeks[1].Bars
	if len(b1) != 1 || b1[0].A != 6 || b1[0].B != 8 || !b1[0].ClipR || b1[0].ClipL || b1[0].Title != "Beach" {
		t.Errorf("first week bar %+v", b1)
	}
	if len(b2) != 1 || b2[0].A != 1 || b2[0].B != 4 || !b2[0].ClipL || b2[0].ClipR || b2[0].Title != "Beach" {
		t.Errorf("second week bar %+v", b2)
	}
	if weeks[0].Lanes != 1 || weeks[2].Lanes != 0 {
		t.Errorf("lanes %d %d", weeks[0].Lanes, weeks[2].Lanes)
	}
	wed, thu := weeks[1].Cells[3], weeks[1].Cells[4]
	if len(wed.Items) != 1 || wed.Items[0].Time != "11p to 7a" || wed.Items[0].Morning {
		t.Errorf("shift night %+v", wed.Items)
	}
	if len(thu.Items) != 1 || !thu.Items[0].Morning || thu.Items[0].Time != "to 7a" {
		t.Errorf("shift morning %+v", thu.Items)
	}
}

func TestCalGridCapsADay(t *testing.T) {
	d := NewDate(2027, 3, 3)
	var occs []Occurrence
	for i := range 6 {
		ev := Event{ID: int64(i + 1), Title: "thing " + strconv.Itoa(i), Category: "event", Start: d}
		occs = append(occs, ev.occurrence(d, Override{}))
	}
	weeks := calGrid(NewDate(2027, 2, 28), NewDate(2027, 3, 6), d, d, time.March, occs, nil, 2, ny, func(Date) string { return "" })
	c := weeks[0].Cells[3]
	if len(c.Items) != calRows-1 || c.More != 7-(calRows-1) || c.Items[0].Overdue != 2 {
		t.Errorf("items %d more %d first %+v", len(c.Items), c.More, c.Items[0])
	}
}

func TestCalendarHome(t *testing.T) {
	s, _ := newTestSite(t)
	today := DateOf(time.Now().In(ny))
	mustEvent(t, s, Event{Title: "Call the bank", Category: "todo", Start: today.AddDays(-1)}, []Alert{})
	mustEvent(t, s, Event{Title: "Partner works", Category: "partner", Start: today, StartTime: "23:00", EndTime: "07:00"}, []Alert{})
	mustEvent(t, s, Event{Title: "Dentist", Category: "event", Start: today, StartTime: "14:30"}, nil)

	w := calGet(t, s.calendarHome, "/")
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "</html>") {
		t.Fatalf("home %d", w.Code)
	}
	for _, want := range []string{"one todo overdue", "1 overdue", "Move to today", "Partner works", "11p to 7a", "2:30p",
		"<title>Calendar &middot; cron</title>", `aria-pressed="true"`, "1 hour before", "added by test"} {
		if !strings.Contains(body, want) {
			t.Errorf("home is missing %q", want)
		}
	}

	w = calGet(t, s.calendarHome, "/?hide=partner,nope")
	body = w.Body.String()
	if strings.Contains(body, `class="it c-partner`) || strings.Contains(body, "Partner works</a>") {
		t.Error("a hidden category was drawn")
	}
	if !strings.Contains(body, `class="fc c-partner off"`) || strings.Contains(body, "nope") {
		t.Error("the partner chip isn't off, or a bad filter was kept")
	}
	if !strings.Contains(body, "hide=partner") {
		t.Error("links don't carry the filter")
	}

	w = calGet(t, s.calendarHome, "/?hide=todo")
	if strings.Contains(w.Body.String(), "overdue") {
		t.Error("overdue shows with todos hidden")
	}

	w = calGet(t, s.calendarHome, "/?m=2031-05")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "May 2031, nothing on it yet.") {
		t.Errorf("another month %d", w.Code)
	}

	w = calGet(t, s.calendarPage, "/calendar?m=2026-12")
	if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/?m=2026-12" {
		t.Errorf("old calendar %d %q", w.Code, w.Header().Get("Location"))
	}
	w = calGet(t, s.calendarHome, "/?paused=3")
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/jobs?") {
		t.Errorf("pause toast went %q", w.Header().Get("Location"))
	}
	w = calGet(t, s.home, "/jobs")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<title>Jobs &middot; cron</title>") {
		t.Errorf("jobs %d", w.Code)
	}
}

func TestEventPages(t *testing.T) {
	s, _ := newTestSite(t)
	today := DateOf(time.Now().In(ny))
	ev := mustEvent(t, s, Event{Title: "Secret plans", Category: "event", Start: today, StartTime: "09:00", RRule: "FREQ=WEEKLY"}, nil)
	id := strconv.FormatInt(ev.ID, 10)

	w := calGet(t, s.calEventPage, "/events/"+id, "id", id)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "</html>") || !strings.Contains(body, "Secret plans") {
		t.Fatalf("event page %d", w.Code)
	}
	if !strings.Contains(body, "<title>Event &middot; cron</title>") {
		t.Error("the page title isn't generic")
	}
	if strings.Contains(body, `name="scope"`) {
		t.Error("scope asked without a day")
	}
	w = calGet(t, s.calEventPage, "/events/"+id+"?d="+today.AddDays(7).String(), "id", id)
	if !strings.Contains(w.Body.String(), `name="scope" value="one" checked`) {
		t.Error("from a day it doesn't default to only this one")
	}
	if w = calGet(t, s.calEventPage, "/events/999", "id", "999"); w.Code != 404 {
		t.Errorf("missing event %d", w.Code)
	}
	if w = calGet(t, s.calNewPage, "/events/new?d=2027-01-04"); w.Code != 200 || !strings.Contains(w.Body.String(), `value="2027-01-04"`) {
		t.Errorf("new %d", w.Code)
	}

	// Only this one moves that day and leaves the series alone.
	next := today.AddDays(7)
	form := url.Values{"title": {"Secret plans"}, "category": {"event"}, "date": {next.AddDays(1).String()}, "start_time": {"10:00"},
		"repeat": {"weekly"}, "every": {"1"}, "byday": {calWeekCodes[today.Weekday()]}, "ends": {"never"}, "monthly": {"date"},
		"occ": {next.String()}, "scope": {"one"}, "version": {"1"}, "alert_n": {"1"}, "alert_unit": {"hours"}}
	w = calPost(t, s.calSave, "/events/"+id, form, "id", id)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("save one %d %s", w.Code, w.Body.String())
	}
	ov, _ := s.store.Overrides(ev.ID)
	if len(ov) != 1 || ov[0].Orig != next || ov[0].MovedDate != next.AddDays(1) || ov[0].MovedStart != "10:00" {
		t.Errorf("overrides %+v", ov)
	}
	if got, _ := s.store.Event(ev.ID); got.Start != today || got.StartTime != "09:00" {
		t.Errorf("series changed %+v", got)
	}

	// Only this one refuses a new title.
	form.Set("title", "Other")
	form.Set("version", "2")
	if w = calPost(t, s.calSave, "/events/"+id, form, "id", id); w.Code != 400 {
		t.Errorf("a title change for one day saved, %d", w.Code)
	}

	// Every time shifts the series by the days the date moved from where
	// this day is now.
	form.Set("scope", "all")
	form.Set("date", next.AddDays(2).String())
	if w = calPost(t, s.calSave, "/events/"+id, form, "id", id); w.Code != http.StatusSeeOther {
		t.Fatalf("save all %d %s", w.Code, w.Body.String())
	}
	got, _ := s.store.Event(ev.ID)
	if got.Title != "Other" || got.Start != today.AddDays(1) || got.StartTime != "10:00" || got.RRule != "FREQ=WEEKLY;BYDAY="+calWeekCodes[today.Weekday()] {
		t.Errorf("every time gave %+v", got)
	}
	if al, _ := s.store.Alerts(ev.ID); len(al) != 1 || al[0].MinutesBefore != 60 {
		t.Errorf("alerts %+v", al)
	}

	if w = calPost(t, s.calDelete, "/events/"+id+"/delete", url.Values{}, "id", id); w.Code != http.StatusSeeOther {
		t.Errorf("delete %d", w.Code)
	}
	if _, err := s.store.Event(ev.ID); err == nil {
		t.Error("not deleted")
	}
}

func TestEventCreateForm(t *testing.T) {
	s, _ := newTestSite(t)
	form := url.Values{"title": {"Pay water bill"}, "category": {"todo"}, "date": {"2027-01-01"}, "all_day": {"on"},
		"repeat": {"monthly"}, "every": {"1"}, "monthly": {"date"}, "ends": {"after"}, "count": {"12"},
		"alert_n": {"0", ""}, "alert_unit": {"days", "days"}, "alert_at": {"08:00", "09:00"}}
	w := calPost(t, s.calCreate, "/events", form)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("create %d %s", w.Code, w.Body.String())
	}
	occ, _ := s.store.Search("Pay water bill", NewDate(2027, 1, 1), NewDate(2028, 12, 31), "")
	if len(occ) != 12 || occ[11].Date != NewDate(2027, 12, 1) {
		t.Fatalf("%d dates", len(occ))
	}
	al, _ := s.store.Alerts(occ[0].Event.ID)
	if len(al) != 1 || al[0].AtTime != "08:00" || al[0].DaysBefore != 0 {
		t.Errorf("alerts %+v", al)
	}
	f := calFormOf(occ[0].Event, al, occ[0])
	if f.Repeat != "monthly" || f.Ends != "after" || f.Count != 12 || f.Custom != "" {
		t.Errorf("form back %+v", f)
	}

	// A rule the fields can't say is kept as it is.
	ev := Event{Start: NewDate(2027, 1, 1), RRule: "FREQ=MONTHLY;BYMONTHDAY=1,15"}
	if f := calFormOf(ev, nil, ev.occurrence(ev.Start, Override{})); f.Repeat != "custom" || f.KeepRule == "" {
		t.Errorf("custom %+v", f)
	}
}

func TestDayActionsAndUndo(t *testing.T) {
	s, _ := newTestSite(t)
	today := DateOf(time.Now().In(ny))
	todo := mustEvent(t, s, Event{Title: "Return books", Category: "todo", Start: today.AddDays(-3)}, []Alert{})
	id := strconv.FormatInt(todo.ID, 10)
	back := "/?d=" + today.String()
	w := calPost(t, s.calOcc("move"), "/", url.Values{"orig": {todo.Start.String()}, "to": {today.String()}, "back": {back}}, "id", id)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != back {
		t.Fatalf("move %d %q", w.Code, w.Header().Get("Location"))
	}
	if od, _ := s.store.OpenOverdue(today); len(od) != 0 {
		t.Error("still overdue after moving to today")
	}
	calPost(t, s.calOcc("done"), "/", url.Values{"orig": {todo.Start.String()}, "done": {"1"}, "back": {"//evil.example"}}, "id", id)
	occ, _ := s.store.Occurrences(today, today)
	if len(occ) != 1 || !occ[0].Done {
		t.Fatalf("not done %+v", occ)
	}
	body := calGet(t, s.calendarHome, "/").Body.String()
	if !strings.Contains(body, "Ticked Return books") || !strings.Contains(body, `class="ti done"`) {
		t.Error("recent changes or the struck through todo is missing")
	}
	cs, _ := s.store.Changes(1)
	w = calPost(t, s.calUndo, "/", url.Values{"back": {"//evil.example"}}, "id", strconv.FormatInt(cs[0].ID, 10))
	if w.Header().Get("Location") != "/" {
		t.Errorf("undo went to %q", w.Header().Get("Location"))
	}
	if occ, _ := s.store.Occurrences(today, today); len(occ) != 1 || occ[0].Done {
		t.Error("undo didn't untick it")
	}
}

func TestQuickAdd(t *testing.T) {
	s, _ := newTestSite(t)
	w := calPost(t, s.calParse, "/events/parse", url.Values{"q": {"dentist dec 10 2:30p"}})
	var p calPreview
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if !p.OK || p.Title != "Dentist" || len(p.Next) == 0 || len(p.Segs) < 2 || strings.Contains(w.Body.String(), "FREQ") {
		t.Errorf("preview %+v", p)
	}
	if body := calPost(t, s.calParse, "/events/parse", url.Values{"q": {"trash every tue 11p"}}).Body.String(); strings.Contains(body, "RRULE") || strings.Contains(body, "FREQ=") {
		t.Error("the preview shows the rule")
	}
	if err := json.Unmarshal(calPost(t, s.calParse, "/", url.Values{"q": {"just words"}}).Body.Bytes(), &p); err != nil || p.OK {
		t.Errorf("no date parsed as ok %+v", p)
	}
	if err := json.Unmarshal(calPost(t, s.calParse, "/", url.Values{"q": {"todo call the bank"}}).Body.Bytes(), &p); err != nil || !p.OK {
		t.Errorf("a todo with no date didn't read %+v", p)
	}

	w = calPost(t, s.calQuick, "/events/quick", url.Values{"q": {"dentist dec 10 2:30p"}, "back": {"/"}})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Add it") || !strings.Contains(w.Body.String(), "<title>Quick add &middot; cron</title>") {
		t.Errorf("preview page %d", w.Code)
	}
	w = calPost(t, s.calQuick, "/events/quick", url.Values{"q": {"just words"}, "back": {"/"}})
	if w.Code != 400 || strings.Contains(w.Body.String(), "Add it") {
		t.Errorf("an undated line offered to add, %d", w.Code)
	}
	w = calPost(t, s.calQuick, "/events/quick", url.Values{"q": {"partner works every other mon wed fri 11p to 7a skip dec 24"}, "back": {"/"}, "confirm": {"1"}})
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "d=") {
		t.Fatalf("add %d %q", w.Code, w.Header().Get("Location"))
	}
	occ, _ := s.store.Search("Partner", DateOf(time.Now().In(ny)), DateOf(time.Now().In(ny)).AddDays(60), "partner")
	if len(occ) == 0 || occ[0].StartTime != "23:00" {
		t.Errorf("partner %+v", occ)
	}
}

func TestCalRepeatWords(t *testing.T) {
	start := NewDate(2026, 12, 1)
	for rule, want := range map[string]string{
		"FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE,FR": "every other week on Mon, Wed, Fri",
		"FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR":      "every weekday",
		"FREQ=MONTHLY;BYDAY=-1FR":               "every month on the last Friday",
		"FREQ=YEARLY;BYMONTH=11;BYDAY=4TH":      "every year on the fourth Thursday of November",
		"FREQ=DAILY;COUNT=5":                    "every day, 5 times",
		"FREQ=YEARLY":                           "every year on Dec 1",
		"FREQ=MONTHLY;INTERVAL=3":               "every 3 months on the 1st",
	} {
		if got := calRepeatWords(Event{Start: start, RRule: rule}); got != want {
			t.Errorf("%s: %q, want %q", rule, got, want)
		}
	}
}

func TestCalendarKeepsFiltersAndBack(t *testing.T) {
	s, _ := newTestSite(t)
	today := DateOf(time.Now().In(ny))
	ev := mustEvent(t, s, Event{Title: "Dentist", Category: "event", Start: today, StartTime: "14:30"}, nil)

	w := calGet(t, s.calendarHome, "/?hide=partner")
	var saved *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == calHideCookie {
			saved = c
		}
	}
	if saved == nil {
		t.Fatal("the filter wasn't saved")
	}
	body := w.Body.String()
	if !strings.Contains(body, `#day"`) || !strings.Contains(body, "&amp;back=") {
		t.Error("day links don't land on the list, or events don't know the way back")
	}

	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(saved)
	w = httptest.NewRecorder()
	s.calendarHome(w, r)
	if !strings.Contains(w.Body.String(), `class="fc c-partner off"`) {
		t.Error("the saved filter wasn't used")
	}

	id := strconv.FormatInt(ev.ID, 10)
	back := "/?d=" + today.String() + "&hide=partner&m=" + today.String()[:7] + "#day"
	w = calGet(t, s.calEventPage, "/events/"+id+"?back="+url.QueryEscape(back), "id", id)
	if !strings.Contains(w.Body.String(), `name="back" value="/?d=`+today.String()+`&amp;hide=partner&amp;m=`) {
		t.Error("the event page lost the way back")
	}
	form := url.Values{"title": {"Dentist"}, "category": {"event"}, "date": {today.String()}, "start_time": {"15:00"},
		"repeat": {"none"}, "version": {"1"}, "back": {back}}
	w = calPost(t, s.calSave, "/events/"+id, form, "id", id)
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "hide=partner") || !strings.HasSuffix(loc, "#day") {
		t.Errorf("save went to %q", loc)
	}
}

func TestUndatedTodosPanel(t *testing.T) {
	s, _ := newTestSite(t)
	var p calPreview
	if err := json.Unmarshal(calPost(t, s.calParse, "/", url.Values{"q": {"todo buy milk"}}).Body.Bytes(), &p); err != nil || !p.OK ||
		p.When != "no date, on the todo list" || p.Alerts != "no alert" || len(p.Next) != 0 || len(p.Problems) != 0 {
		t.Errorf("preview %+v", p)
	}
	w := calPost(t, s.calQuick, "/events/quick", url.Values{"q": {"todo buy milk"}, "back": {"/?m=2030-01"}, "confirm": {"1"}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?m=2030-01" {
		t.Fatalf("quick add %d %q", w.Code, w.Header().Get("Location"))
	}
	u, _ := s.store.Undated()
	if len(u) != 1 || u[0].Event.Title != "Buy milk" {
		t.Fatalf("undated %+v", u)
	}
	id := strconv.FormatInt(u[0].Event.ID, 10)
	body := calGet(t, s.calendarHome, "/").Body.String()
	for _, want := range []string{`id="todos"`, "Buy milk", `action="/events/` + id + `/done"`, `aria-label="Give it a date: Buy milk"`} {
		if !strings.Contains(body, want) {
			t.Errorf("home is missing %q", want)
		}
	}
	if strings.Contains(body, "tdone") {
		t.Error("a done list with nothing done")
	}

	w = calPost(t, s.calOcc("done"), "/", url.Values{"orig": {""}, "done": {"1"}, "back": {"/"}}, "id", id)
	if w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Set-Cookie"), "bad") {
		t.Fatalf("done %d %v", w.Code, w.Header())
	}
	body = calGet(t, s.calendarHome, "/").Body.String()
	if !strings.Contains(body, `<details class="tdone">`) || !strings.Contains(body, `class="ti done"`) || !strings.Contains(body, "0 open") {
		t.Error("the done todo isn't under done")
	}

	page := calGet(t, s.calEventPage, "/events/"+id, "id", id).Body.String()
	if !strings.Contains(page, `name="date" value="">`) || !strings.Contains(page, "leave the date empty") || strings.Contains(page, "data-todo-hint hidden") {
		t.Error("the event page for an undated todo")
	}
	ev, _ := s.store.Event(u[0].Event.ID)
	date := DateOf(time.Now().In(ny)).AddDays(2)
	form := url.Values{"title": {"Buy milk"}, "category": {"todo"}, "date": {date.String()}, "all_day": {"on"}, "repeat": {"none"},
		"alerts_default": {"on"}, "version": {strconv.Itoa(ev.Version)}, "back": {"/"}}
	if w := calPost(t, s.calSave, "/events/"+id, form, "id", id); w.Code != http.StatusSeeOther {
		t.Fatalf("give it a date %d %s", w.Code, w.Body)
	}
	if ev, _ = s.store.Event(ev.ID); ev.Start != date {
		t.Errorf("start %v", ev.Start)
	}
	if a, _ := s.store.Alerts(ev.ID); len(a) != 1 {
		t.Errorf("alerts %+v", a)
	}

	form = url.Values{"title": {"Lunch"}, "category": {"event"}, "date": {""}, "all_day": {"on"}, "repeat": {"none"}, "alerts_default": {"on"}}
	if w := calPost(t, s.calCreate, "/events", form); w.Code != 400 || !strings.Contains(w.Body.String(), "pick a date") {
		t.Errorf("an event with no date %d", w.Code)
	}
	form.Set("category", "todo")
	if w := calPost(t, s.calCreate, "/events", form); w.Code != http.StatusSeeOther {
		t.Errorf("a todo with no date %d %s", w.Code, w.Body)
	}
	if page := calGet(t, s.calNewPage, "/events/new").Body.String(); !strings.Contains(page, "data-todo-hint hidden") || !strings.Contains(page, `name="date" value="`+DateOf(time.Now().In(ny)).String()+`" required`) {
		t.Error("a new event's date isn't required")
	}
}

func TestCalBackStaysHere(t *testing.T) {
	for in, want := range map[string]string{
		"/?m=2026-12&d=2026-12-04#day": "/?m=2026-12&d=2026-12-04#day",
		"/events/3":                    "/events/3",
		"":                             "/",
		"//evil.example":               "/",
		`/\evil.example`:               "/",
		"https://evil.example/":        "/",
		"javascript:alert(1)":          "/",
		"/ok\r\nSet-Cookie: x=1":       "/",
		"/tab\there":                   "/",
		"/del\x7f":                     "/",
		"events/3":                     "/",
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(url.Values{"back": {in}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if got := calBack(r); got != want {
			t.Errorf("calBack(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewEventShowsDates(t *testing.T) {
	s, _ := newTestSite(t)
	d := DateOf(time.Now().In(ny)).AddDays(3)
	w := calGet(t, s.calNewPage, "/events/new?d="+d.String())
	if body := w.Body.String(); strings.Contains(body, "No dates ahead") || !strings.Contains(body, calDay(d, DateOf(time.Now().In(ny)))) {
		t.Errorf("a new event with a date shows no dates")
	}
	w = calPost(t, s.calDates, "/events/dates", url.Values{"date": {d.String()}, "category": {"event"}, "all_day": {"on"}, "repeat": {"none"}})
	var got struct {
		Next  []string `json:"next"`
		Error string   `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Next) != 1 || got.Error != "" {
		t.Errorf("dates with no title yet %s", w.Body.String())
	}
}

func TestCalOffDaysTakenAndBooked(t *testing.T) {
	s, _ := newTestSite(t)
	today := NewDate(2026, 6, 10)
	mustEvent(t, s, Event{Title: "Off", Category: "off", Start: NewDate(2026, 6, 8), End: NewDate(2026, 6, 12)}, []Alert{})
	mustEvent(t, s, Event{Title: "Off again", Category: "off", Start: NewDate(2026, 6, 9)}, []Alert{})
	mustEvent(t, s, Event{Title: "Holiday", Category: "off", Start: NewDate(2026, 12, 24), End: NewDate(2027, 1, 2)}, []Alert{})
	taken, booked := s.calOffDays(today)
	if taken != 3 || booked != 2+8 {
		t.Errorf("taken %d booked %d", taken, booked)
	}
}

func TestCalGridTimedBeforeTodos(t *testing.T) {
	d := NewDate(2027, 3, 3)
	occs := []Occurrence{
		Event{ID: 1, Title: "todo", Category: "todo", Start: d}.occurrence(d, Override{}),
		Event{ID: 2, Title: "dentist", Category: "event", Start: d, StartTime: "14:30"}.occurrence(d, Override{}),
		Event{ID: 3, Title: "holiday", Category: "holiday", Start: d}.occurrence(d, Override{}),
	}
	weeks := calGrid(NewDate(2027, 2, 28), NewDate(2027, 3, 6), d, d, time.March, occs, nil, 0, ny, func(Date) string { return "" })
	var got []string
	for _, it := range weeks[0].Cells[3].Items {
		got = append(got, it.Title)
	}
	if strings.Join(got, ",") != "holiday,dentist,todo" {
		t.Errorf("a busy day shows %v", got)
	}
}

func TestSignedInPagesSkipAnalytics(t *testing.T) {
	s, _ := newTestSite(t)
	for name, h := range map[string]http.HandlerFunc{"keys": s.keysPage, "calendar": s.calendarHome, "runs": s.runsPage, "jobs": s.home} {
		w := calGet(t, h, "/")
		if strings.Contains(w.Body.String(), "collector.js") {
			t.Errorf("%s loads the analytics collector", name)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s is cacheable", name)
		}
	}
	w := calGet(t, s.root, "/")
	if !strings.Contains(w.Body.String(), "collector.js") {
		t.Error("the landing page lost its collector")
	}
	if w = calGet(t, s.home, "/jobs"); !strings.Contains(w.Body.String(), "<b>-</b>") {
		t.Error("the median tile with no checks isn't a dash")
	}
	if w = calGet(t, s.runsPage, "/runs"); !strings.Contains(w.Body.String(), "No runs.") || !strings.Contains(w.Body.String(), "The last 0, newest first.") {
		t.Error("the runs headline isn't spelled out")
	}
}
