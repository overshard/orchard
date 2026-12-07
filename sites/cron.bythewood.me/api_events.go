package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"
)

// The event routes need a key scoped calendar or all, and they say who made
// each change by the key's name so the log reads claude or the web page.
func (s *site) eventAPIRoutes(mux *http.ServeMux) {
	cal := func(h func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
		return s.apiScoped("calendar", h)
	}
	mux.HandleFunc("POST /api/events/parse", cal(s.apiEvParse))
	mux.HandleFunc("POST /api/events", cal(s.apiEvCreate))
	mux.HandleFunc("POST /api/events/batch", cal(s.apiEvBatch))
	mux.HandleFunc("GET /api/events", cal(s.apiEvList))
	mux.HandleFunc("GET /api/events/{id}", cal(s.apiEvGet))
	mux.HandleFunc("PATCH /api/events/{id}", cal(s.apiEvPatch))
	mux.HandleFunc("DELETE /api/events/{id}", cal(s.apiEvDelete))
	mux.HandleFunc("POST /api/events/{id}/occ/{date}", cal(s.apiEvOcc))
	mux.HandleFunc("POST /api/events/{id}/done", cal(s.apiEvDone(true)))
	mux.HandleFunc("POST /api/events/{id}/undone", cal(s.apiEvDone(false)))
	mux.HandleFunc("GET /api/changes", cal(s.apiEvChanges))
	mux.HandleFunc("POST /api/changes/{id}/undo", cal(s.apiEvUndo))
	mux.HandleFunc("POST /api/changes/group/{group}/undo", cal(s.apiEvUndoGroup))
}

// apiEvInput is an event as the API takes it. A nil field is left as it was,
// and nil alerts means the category's defaults on a create and the alerts it
// has on a save. Text is read by the quick add parser and the rest go on top.
type apiEvInput struct {
	Text     *string `json:"text,omitempty"`
	UID      *string `json:"uid,omitempty"`
	Title    *string `json:"title,omitempty"`
	Category *string `json:"category,omitempty"`
	Start    *string `json:"start,omitempty"`
	End      *string `json:"end,omitempty"`
	// StartDate and EndDate are start and end under the names an event is
	// read back with, so a GET can be sent back as it is.
	StartDate *string      `json:"start_date,omitempty"`
	EndDate   *string      `json:"end_date,omitempty"`
	AllDay    *bool        `json:"all_day,omitempty"`
	StartTime *string      `json:"start_time,omitempty"`
	EndTime   *string      `json:"end_time,omitempty"`
	RRule     *string      `json:"rrule,omitempty"`
	ExDates   []string     `json:"exdates,omitempty"`
	Notes     *string      `json:"notes,omitempty"`
	Alerts    []apiEvAlert `json:"alerts,omitempty"`
	Version   *int         `json:"version,omitempty"`
}

type apiEvAlert struct {
	DaysBefore    int    `json:"days_before,omitempty"`
	AtTime        string `json:"at_time,omitempty"`
	MinutesBefore int    `json:"minutes_before,omitempty"`
}

// apiEvProblems is what the parser couldn't settle, answered with a 422.
type apiEvProblems []string

func (p apiEvProblems) Error() string { return "couldn't read that: " + strings.Join(p, ", ") }

// apiEvPlan is an event checked and ready to save.
type apiEvPlan struct {
	ev     Event
	alerts []Alert
	skips  []Date
	// skipsSet is exdates being sent at all, which replaces the skips a
	// saved over event has.
	skipsSet bool
}

func apiEvDecode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("bad json: %w", err)
	}
	return nil
}

func apiEvFail(w http.ResponseWriter, err error) {
	var p apiEvProblems
	switch {
	case errors.As(err, &p):
		writeJSON(w, 422, map[string]any{"error": err.Error(), "problems": []string(p)})
	case errors.Is(err, sql.ErrNoRows):
		fail(w, 404, errors.New("no such event"))
	case errors.Is(err, ErrNoGroup):
		fail(w, 404, err)
	case apiEvStoreErr(err):
		fail(w, 500, err)
	case errors.Is(err, ErrVersion), errors.Is(err, ErrUIDTaken), strings.Contains(err.Error(), "can't be undone"):
		fail(w, 409, err)
	case errors.Is(err, ErrNotOcc):
		fail(w, 422, err)
	default:
		fail(w, 400, err)
	}
}

// apiEvStoreErr is a failure of the database itself rather than of what was
// sent.
func apiEvStoreErr(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) || errors.Is(err, sql.ErrTxDone) || errors.Is(err, sql.ErrConnDone)
}

func (s *site) apiEvToday(now time.Time) Date { return DateOf(now.In(s.loc)) }

// apiEvFromParsed is the parser's reading as fields the create route takes.
func apiEvFromParsed(p Parsed) apiEvInput {
	ptr := func(v string) *string { return &v }
	in := apiEvInput{Title: ptr(p.Title), Category: ptr(p.Category), Start: ptr(p.Start), ExDates: p.ExDates}
	if p.End != "" {
		in.End = ptr(p.End)
	}
	if p.StartTime != "" {
		in.StartTime = ptr(p.StartTime)
	}
	if p.EndTime != "" {
		in.EndTime = ptr(p.EndTime)
	}
	if p.RRule != "" {
		in.RRule = ptr(p.RRule)
	}
	for _, a := range p.Alerts {
		if a.Timed {
			in.Alerts = append(in.Alerts, apiEvAlert{MinutesBefore: a.MinutesBefore})
		} else {
			in.Alerts = append(in.Alerts, apiEvAlert{DaysBefore: a.DaysBefore, AtTime: a.At})
		}
	}
	return in
}

// apiEvOverlay puts every field set in src over dst.
func apiEvOverlay(dst *apiEvInput, src apiEvInput) {
	if src.Start == nil {
		src.Start = src.StartDate
	}
	if src.End == nil {
		src.End = src.EndDate
	}
	for _, f := range []struct{ d, s **string }{{&dst.UID, &src.UID}, {&dst.Title, &src.Title}, {&dst.Category, &src.Category},
		{&dst.Start, &src.Start}, {&dst.End, &src.End}, {&dst.StartTime, &src.StartTime}, {&dst.EndTime, &src.EndTime},
		{&dst.RRule, &src.RRule}, {&dst.Notes, &src.Notes}} {
		if *f.s != nil {
			*f.d = *f.s
		}
	}
	if src.AllDay != nil {
		dst.AllDay = src.AllDay
	}
	if src.ExDates != nil {
		dst.ExDates = src.ExDates
	}
	if src.Alerts != nil {
		dst.Alerts = src.Alerts
	}
}

// apiEvClock takes 23:00 the way it's stored and 11pm or 7:30am the way it's said.
func apiEvClock(v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return "", nil
	}
	if _, _, err := parseHHMM(v); err == nil {
		return v, nil
	}
	if c, _, ok := qReadClock(v); ok {
		return fmt.Sprintf("%02d:%02d", c.h, c.m), nil
	}
	return "", fmt.Errorf("%q isn't a time like 23:00 or 11pm", v)
}

// apiEvBuild reads in over base and checks the result. Text is parsed first
// and refused with its problems when the parser had any.
func (s *site) apiEvBuild(in apiEvInput, base Event, now time.Time) (apiEvPlan, error) {
	if in.Text != nil {
		p := ParseQuick(*in.Text, now, s.loc)
		if len(p.Problems) > 0 {
			return apiEvPlan{}, apiEvProblems(p.Problems)
		}
		parsed := apiEvFromParsed(p)
		apiEvOverlay(&parsed, in)
		in = parsed
	}
	if in.Start == nil {
		in.Start = in.StartDate
	}
	if in.End == nil {
		in.End = in.EndDate
	}
	ev := base
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&ev.UID, in.UID)
	set(&ev.Title, in.Title)
	set(&ev.Category, in.Category)
	set(&ev.RRule, in.RRule)
	if in.Notes != nil {
		ev.Notes = strings.TrimSpace(strings.ReplaceAll(*in.Notes, "\r\n", "\n"))
	}
	ev.Category = strings.ToLower(ev.Category)
	var err error
	if in.Start != nil {
		ev.Start = Date{}
		if strings.TrimSpace(*in.Start) != "" {
			if ev.Start, err = ParseDate(*in.Start); err != nil {
				return apiEvPlan{}, fmt.Errorf("start: %w", err)
			}
		}
	}
	if in.End != nil {
		ev.End = Date{}
		if strings.TrimSpace(*in.End) != "" {
			if ev.End, err = ParseDate(*in.End); err != nil {
				return apiEvPlan{}, fmt.Errorf("end: %w", err)
			}
		}
	}
	if in.StartTime != nil {
		if ev.StartTime, err = apiEvClock(*in.StartTime); err != nil {
			return apiEvPlan{}, fmt.Errorf("start_time: %w", err)
		}
		ev.AllDay = ev.StartTime == ""
		if ev.AllDay {
			ev.EndTime = ""
		}
	}
	if in.EndTime != nil {
		if ev.EndTime, err = apiEvClock(*in.EndTime); err != nil {
			return apiEvPlan{}, fmt.Errorf("end_time: %w", err)
		}
	}
	if in.AllDay != nil {
		switch {
		case *in.AllDay:
			ev.AllDay, ev.StartTime, ev.EndTime = true, "", ""
		case ev.StartTime == "":
			return apiEvPlan{}, errors.New("an event that isn't all day needs a start_time")
		default:
			ev.AllDay = false
		}
	}
	if err := ev.normalize(); err != nil {
		return apiEvPlan{}, err
	}

	plan := apiEvPlan{ev: ev, skipsSet: in.ExDates != nil}
	if in.Alerts != nil {
		plan.alerts = []Alert{}
		for _, a := range in.Alerts {
			plan.alerts = append(plan.alerts, Alert{DaysBefore: a.DaysBefore, AtTime: a.AtTime, MinutesBefore: a.MinutesBefore, Enabled: true})
		}
		if err := checkAlerts(ev, plan.alerts); err != nil {
			return apiEvPlan{}, err
		}
	}
	for _, v := range in.ExDates {
		d, err := ParseDate(v)
		if err != nil {
			return apiEvPlan{}, fmt.Errorf("exdates: %w", err)
		}
		if !ev.Lands(d) {
			return apiEvPlan{}, fmt.Errorf("exdates: %s isn't one of its dates", d)
		}
		plan.skips = append(plan.skips, d)
	}
	return plan, nil
}

// apiEvFit gives a plan saving over an event by uid the category's defaults
// when it sent no alerts and the ones there no longer fit, as a PATCH does.
func (s *site) apiEvFit(plan apiEvPlan) apiEvPlan {
	if plan.alerts != nil {
		return plan
	}
	if old, err := s.store.EventByUID(plan.ev.UID); err == nil {
		if have, err := s.store.Alerts(old.ID); err == nil && checkAlerts(plan.ev, have) != nil {
			plan.alerts = defaultAlerts(plan.ev)
		}
	}
	return plan
}

// apiEvSave creates the plan's event, or saves over the one with its uid so a
// retry never adds it twice, and makes its exdates the skips it has.
func (s *site) apiEvSave(plan apiEvPlan, w Who) (Event, bool, error) {
	plan = s.apiEvFit(plan)
	ev, created, err := s.store.UpsertEvent(plan.ev, plan.alerts, w)
	if err != nil {
		return ev, false, err
	}
	if !created && plan.skipsSet {
		have, err := s.store.Overrides(ev.ID)
		if err != nil {
			return ev, created, err
		}
		for _, o := range have {
			if o.Cancelled && !slices.Contains(plan.skips, o.Orig) {
				if err := s.store.PutBack(ev.ID, o.Orig, w); err != nil && !errors.Is(err, ErrNotOcc) {
					return ev, created, err
				}
			}
		}
	}
	for _, d := range plan.skips {
		if err := s.store.Skip(ev.ID, d, w); err != nil {
			return ev, created, err
		}
	}
	if plan.skipsSet {
		ev, err = s.store.Event(ev.ID)
	}
	return ev, created, err
}

type apiEvOcc struct {
	EventID   int64  `json:"event_id"`
	Title     string `json:"title"`
	Category  string `json:"category"`
	Orig      string `json:"orig"`
	Date      string `json:"date"`
	End       string `json:"end,omitempty"`
	AllDay    bool   `json:"all_day"`
	StartTime string `json:"start_time,omitempty"`
	EndTime   string `json:"end_time,omitempty"`
	NextDay   bool   `json:"next_day,omitempty"`
	Repeats   bool   `json:"repeats,omitempty"`
	Done      bool   `json:"done,omitempty"`
	Moved     bool   `json:"moved,omitempty"`
	When      string `json:"when"`
}

func (s *site) apiEvOccJSON(oc Occurrence, now time.Time) apiEvOcc {
	out := apiEvOcc{EventID: oc.Event.ID, Title: oc.Event.Title, Category: oc.Event.Category, Orig: oc.Orig.String(),
		Date: oc.Date.String(), AllDay: oc.StartTime == "", StartTime: oc.StartTime, EndTime: oc.EndTime,
		NextDay: oc.NextDay, Repeats: oc.Event.RRule != "", Done: oc.Done, Moved: oc.Moved, When: sayWhen(oc, now, s.loc)}
	if oc.End.After(oc.Date) {
		out.End = oc.End.String()
	}
	return out
}

type apiEvAlertJSON struct {
	ID            int64  `json:"id,omitempty"`
	DaysBefore    int    `json:"days_before"`
	AtTime        string `json:"at_time,omitempty"`
	MinutesBefore int    `json:"minutes_before"`
	NextFire      string `json:"next_fire,omitempty"`
	Say           string `json:"say"`
}

func (s *site) apiEvAlerts(list []Alert) []apiEvAlertJSON {
	out := []apiEvAlertJSON{}
	for _, a := range list {
		out = append(out, apiEvAlertJSON{ID: a.ID, DaysBefore: a.DaysBefore, AtTime: a.AtTime, MinutesBefore: a.MinutesBefore,
			NextFire: s.rfc(a.NextFire), Say: apiEvSayAlert(a)})
	}
	return out
}

func apiEvSayAlert(a Alert) string {
	return qSayAlert(QuickAlert{DaysBefore: a.DaysBefore, At: a.AtTime, MinutesBefore: a.MinutesBefore, Timed: !a.ByDay()})
}

// apiEvNext is the next n occurrences from from, overrides applied.
func apiEvNext(ev Event, ov map[Date]Override, from Date, n int) []Occurrence {
	var out []Occurrence
	scanned := 0
	for d := range ev.Dates(from.AddDays(-ev.span())) {
		if scanned++; scanned > maxScan || len(out) == n {
			break
		}
		o := ov[d]
		if o.Cancelled {
			continue
		}
		if oc := ev.occurrence(d, o); !oc.End.Before(from) {
			out = append(out, oc)
		}
	}
	return out
}

type apiEvResult struct {
	Event     Event            `json:"event"`
	Alerts    []apiEvAlertJSON `json:"alerts"`
	Overrides []apiEvOverride  `json:"overrides,omitempty"`
	Next      []apiEvOcc       `json:"next"`
	Say       string           `json:"say"`
	Created   bool             `json:"created,omitempty"`
	Would     string           `json:"would,omitempty"`
	Group     string           `json:"group,omitempty"`
}

type apiEvOverride struct {
	Orig       string `json:"orig"`
	Cancelled  bool   `json:"cancelled,omitempty"`
	Done       bool   `json:"done,omitempty"`
	MovedDate  string `json:"moved_date,omitempty"`
	MovedStart string `json:"moved_start,omitempty"`
	MovedEnd   string `json:"moved_end,omitempty"`
}

// apiEvDescribe is an event with its alerts, its next four dates and a line
// saying all of it, for a saved event or one that's only planned.
func (s *site) apiEvDescribe(ev Event, alerts []Alert, ov []Override, now time.Time) apiEvResult {
	next := apiEvNext(ev, overrideMap(ov), s.apiEvToday(now), 4)
	out := apiEvResult{Event: ev, Alerts: s.apiEvAlerts(alerts), Next: []apiEvOcc{}, Say: s.apiEvSay(ev, alerts, next, now)}
	for _, oc := range next {
		out.Next = append(out.Next, s.apiEvOccJSON(oc, now))
	}
	for _, o := range ov {
		out.Overrides = append(out.Overrides, apiEvOverride{Orig: o.Orig.String(), Cancelled: o.Cancelled, Done: !o.DoneAt.IsZero(),
			MovedDate: o.MovedDate.String(), MovedStart: o.MovedStart, MovedEnd: o.MovedEnd})
	}
	return out
}

func (s *site) apiEvStored(id int64, now time.Time) (apiEvResult, error) {
	ev, err := s.store.Event(id)
	if err != nil {
		return apiEvResult{}, err
	}
	alerts, err := s.store.Alerts(id)
	if err != nil {
		return apiEvResult{}, err
	}
	ov, err := s.store.Overrides(id)
	if err != nil {
		return apiEvResult{}, err
	}
	return s.apiEvDescribe(ev, alerts, ov, now), nil
}

// apiEvPlanned describes a plan without saving it. Its alerts are the ones it
// would end up with, the defaults or what an event with its uid has now.
func (s *site) apiEvPlanned(plan apiEvPlan, now time.Time) apiEvResult {
	plan = s.apiEvFit(plan)
	alerts, would := plan.alerts, "create"
	if old, err := s.store.EventByUID(plan.ev.UID); err == nil {
		would = "update"
		if alerts == nil {
			alerts, _ = s.store.Alerts(old.ID)
		}
	}
	if alerts == nil {
		alerts = defaultAlerts(plan.ev)
	}
	if plan.ev.Undated() {
		alerts = []Alert{}
	}
	var ov []Override
	for _, d := range plan.skips {
		ov = append(ov, Override{Orig: d, Cancelled: true})
	}
	out := s.apiEvDescribe(plan.ev, alerts, ov, now)
	out.Would = would
	return out
}

// apiEvSay reads an event back in words, so whoever asked can check it
// landed where they meant.
func (s *site) apiEvSay(ev Event, alerts []Alert, next []Occurrence, now time.Time) string {
	today := s.apiEvToday(now)
	day := func(d Date) string {
		if d.Year != today.Year {
			return d.utc().Format("Mon Jan 2, 2006")
		}
		return d.utc().Format("Mon Jan 2")
	}
	say := ev.Title
	switch ev.Category {
	case "todo":
		say += " as a todo"
	case "off":
		say += " as time off"
	case "birthday":
		say += " as a birthday"
	case "holiday":
		say += " as a holiday"
	case "partner":
		say += " on " + partnerName + "'s calendar"
	}
	if ev.Undated() {
		return say + " with no date, on the undated list, no alerts."
	}
	if ev.RRule == "" {
		if ev.End.IsZero() {
			say += " on " + day(ev.Start)
		} else {
			say += " from " + day(ev.Start) + " to " + day(ev.End)
		}
	}
	if ev.StartTime != "" {
		st := apiEvClockSay(ev.StartTime)
		if ev.EndTime != "" {
			say += " from " + st + " to " + apiEvClockSay(ev.EndTime)
			if ev.EndTime < ev.StartTime {
				say += " the next day"
			}
		} else {
			say += " at " + st
		}
	} else if ev.RRule == "" {
		say += ", all day"
	}
	if ev.RRule != "" {
		say += ", " + apiEvSayRule(ev.RRule, day) + ", starting " + day(ev.Start)
		var dates []string
		for _, oc := range next {
			if len(dates) < 3 {
				dates = append(dates, day(oc.Date))
			}
		}
		if ev.span() > 0 {
			say += fmt.Sprintf(", %d days each time", ev.span()+1)
		}
		if len(dates) == 0 {
			say += ", with no dates left"
		} else {
			say += ", next " + qList(dates)
		}
	}
	if len(alerts) == 0 {
		return say + ", no alerts."
	}
	var as []string
	for _, a := range alerts {
		as = append(as, apiEvSayAlert(a))
	}
	return say + ", alert " + qList(as) + "."
}

func apiEvClockSay(hhmm string) string {
	h, m, err := parseHHMM(hhmm)
	if err != nil {
		return hhmm
	}
	return clock{h, m}.String()
}

func apiEvSayRule(rule string, day func(Date) string) string {
	r, err := ParseRRule(rule)
	if err != nil {
		return "repeating " + rule
	}
	every := func(unit string) string {
		switch r.Interval {
		case 0, 1:
			return "every " + unit
		case 2:
			return "every other " + unit
		}
		return "every " + strconv.Itoa(r.Interval) + " " + unit + "s"
	}
	nth := func(d NthDay) string {
		return "the " + qSayNth(d.N) + " " + d.Day.String()[:3]
	}
	var say string
	switch {
	case r.HasEaster:
		say = "every year at Easter"
		if r.Easter != 0 {
			say += fmt.Sprintf(" %+d days", r.Easter)
		}
	case r.Freq == "DAILY":
		say = every("day")
	case r.Freq == "WEEKLY":
		say = every("week")
		var names []string
		for _, d := range r.ByDay {
			names = append(names, d.Day.String()[:3])
		}
		if len(names) > 0 {
			say += " on " + qList(names)
		}
	case r.Freq == "MONTHLY" && len(r.ByMonthDay) > 0:
		var days []string
		for _, n := range r.ByMonthDay {
			if n < 0 {
				days = append(days, "the last day")
			} else {
				days = append(days, "the "+ordinal(n))
			}
		}
		say = every("month") + " on " + qList(days)
	case r.Freq == "MONTHLY" && len(r.ByDay) > 0 && r.ByDay[0].N != 0:
		var ds []string
		for _, d := range r.ByDay {
			ds = append(ds, nth(d))
		}
		say = qList(ds) + " of " + every("month")
	case r.Freq == "MONTHLY" && len(r.ByDay) > 0:
		var names []string
		for _, d := range r.ByDay {
			names = append(names, d.Day.String()[:3])
		}
		say = "every " + qList(names)
		if r.Interval > 1 {
			say += " in " + every("month")
		}
	case r.Freq == "MONTHLY":
		say = every("month")
	case r.Freq == "YEARLY" && len(r.ByDay) > 0 && r.ByDay[0].N != 0 && len(r.ByMonth) > 0:
		say = every("year") + " on " + nth(r.ByDay[0]) + " of " + time.Month(r.ByMonth[0]).String()
	default:
		say = every(strings.ToLower(strings.TrimSuffix(r.Freq, "LY")))
	}
	if r.Count > 0 {
		say += ", " + plural(r.Count, "time", "times")
	}
	if !r.Until.IsZero() {
		say += " until " + day(r.Until)
	}
	return say
}

type apiEvParseJSON struct {
	Event         *apiEvInput      `json:"event,omitempty"`
	Say           string           `json:"say"`
	Problems      []string         `json:"problems"`
	Next          []apiEvOcc       `json:"next"`
	Alerts        []apiEvAlertJSON `json:"alerts"`
	DefaultAlerts bool             `json:"default_alerts"`
	Tokens        []QuickToken     `json:"tokens"`
}

// apiEvParse reads words the way the quick add box does and saves nothing.
// Its event field can be sent to POST /api/events as it is, with a uid added.
func (s *site) apiEvParse(w http.ResponseWriter, r *http.Request, _ string) {
	var body struct {
		Text string `json:"text"`
	}
	if err := apiEvDecode(r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	if strings.TrimSpace(body.Text) == "" {
		fail(w, 400, errors.New("send the words as text"))
		return
	}
	now := s.store.now()
	p := ParseQuick(body.Text, now, s.loc)
	out := apiEvParseJSON{Say: p.Say, Problems: p.Problems, Next: []apiEvOcc{}, Alerts: []apiEvAlertJSON{}, Tokens: p.Tokens}
	if out.Problems == nil {
		out.Problems = []string{}
	}
	if out.Tokens == nil {
		out.Tokens = []QuickToken{}
	}
	if p.Start != "" || p.Category == "todo" && len(p.Problems) == 0 {
		in := apiEvFromParsed(p)
		plan, err := s.apiEvBuild(in, Event{}, now)
		if err != nil {
			out.Problems = append(out.Problems, err.Error())
		} else {
			d := s.apiEvPlanned(plan, now)
			out.Event, out.Next, out.Alerts, out.DefaultAlerts = &in, d.Next, d.Alerts, plan.alerts == nil && !plan.ev.Undated()
		}
	}
	writeJSON(w, 200, out)
}

func (s *site) apiEvCreate(w http.ResponseWriter, r *http.Request, caller string) {
	var in apiEvInput
	if err := apiEvDecode(r, &in); err != nil {
		fail(w, 400, err)
		return
	}
	if in.Version != nil {
		fail(w, 400, errors.New("version goes on a PATCH"))
		return
	}
	now := s.store.now()
	plan, err := s.apiEvBuild(in, Event{}, now)
	if err != nil {
		apiEvFail(w, err)
		return
	}
	who := Who{By: caller, Group: newUID()}
	ev, created, err := s.apiEvSave(plan, who)
	s.sched.Wake()
	if err != nil {
		apiEvFail(w, err)
		return
	}
	out, err := s.apiEvStored(ev.ID, now)
	if err != nil {
		fail(w, 500, err)
		return
	}
	out.Created, out.Group = created, who.Group
	code := 200
	if created {
		code = 201
	}
	writeJSON(w, code, out)
}

// apiEvBatch saves a list as one change group, all of it or none of it. Each
// is checked before any is written, and a write that still fails undoes the
// group.
func (s *site) apiEvBatch(w http.ResponseWriter, r *http.Request, caller string) {
	var body struct {
		Events []apiEvInput `json:"events"`
		DryRun bool         `json:"dry_run"`
	}
	if err := apiEvDecode(r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	if len(body.Events) == 0 || len(body.Events) > 500 {
		fail(w, 400, errors.New("send 1 to 500 events"))
		return
	}
	now := s.store.now()
	plans := make([]apiEvPlan, len(body.Events))
	var bad []map[string]any
	for i, in := range body.Events {
		if in.Version != nil {
			bad = append(bad, map[string]any{"index": i, "error": "version goes on a PATCH"})
			continue
		}
		plan, err := s.apiEvBuild(in, Event{}, now)
		if err != nil {
			e := map[string]any{"index": i, "error": err.Error()}
			var p apiEvProblems
			if errors.As(err, &p) {
				e["problems"] = []string(p)
			}
			bad = append(bad, e)
		}
		plans[i] = plan
	}
	if len(bad) > 0 {
		writeJSON(w, 422, map[string]any{"error": "nothing was saved, fix these and send them all again", "errors": bad})
		return
	}
	if body.DryRun {
		out := []apiEvResult{}
		for _, p := range plans {
			out = append(out, s.apiEvPlanned(p, now))
		}
		writeJSON(w, 200, map[string]any{"dry_run": true, "events": out})
		return
	}

	who := Who{By: caller, Group: newUID()}
	ids := make([]int64, len(plans))
	created := make([]bool, len(plans))
	for i, p := range plans {
		ev, c, err := s.apiEvSave(p, who)
		if err != nil {
			if uerr := s.store.UndoGroup(who.Group, Who{By: caller}); uerr != nil && !strings.Contains(uerr.Error(), "no change in that group") {
				err = fmt.Errorf("%w, and undoing the rest failed too: %v", err, uerr)
			}
			s.sched.Wake()
			apiEvFail(w, fmt.Errorf("event %d: %w, nothing was kept", i, err))
			return
		}
		ids[i], created[i] = ev.ID, c
	}
	s.sched.Wake()
	out := []apiEvResult{}
	for i, id := range ids {
		res, err := s.apiEvStored(id, now)
		if err != nil {
			fail(w, 500, err)
			return
		}
		res.Created = created[i]
		out = append(out, res)
	}
	writeJSON(w, 201, map[string]any{"group": who.Group, "events": out})
}

func (s *site) apiEvList(w http.ResponseWriter, r *http.Request, _ string) {
	q := r.URL.Query()
	now := s.store.now()
	from, to := s.apiEvToday(now), Date{}
	var err error
	if v := q.Get("from"); v != "" {
		if from, err = ParseDate(v); err != nil {
			fail(w, 400, fmt.Errorf("from: %w", err))
			return
		}
	}
	if v := q.Get("to"); v != "" {
		if to, err = ParseDate(v); err != nil {
			fail(w, 400, fmt.Errorf("to: %w", err))
			return
		}
	} else {
		to = from.AddDays(60)
	}
	switch {
	case to.Before(from):
		fail(w, 400, errors.New("to is before from"))
		return
	case to.Sub(from) > 731:
		fail(w, 400, errors.New("ask for two years or less at a time"))
		return
	}
	cat := strings.ToLower(strings.TrimSpace(q.Get("category")))
	if cat != "" && !slices.Contains(Categories, cat) {
		fail(w, 400, fmt.Errorf("category is one of %s", strings.Join(Categories, ", ")))
		return
	}
	occs, err := s.store.Search(q.Get("q"), from, to, cat)
	if err != nil {
		fail(w, 500, err)
		return
	}
	out := []apiEvOcc{}
	for _, oc := range occs {
		out = append(out, s.apiEvOccJSON(oc, now))
	}
	undated := []apiEvUndated{}
	if cat == "" || cat == "todo" {
		list, err := s.store.Undated()
		if err != nil {
			fail(w, 500, err)
			return
		}
		find := strings.ToLower(strings.TrimSpace(q.Get("q")))
		for _, oc := range list {
			ev := oc.Event
			if find != "" && !strings.Contains(strings.ToLower(ev.Title+"\n"+ev.Notes), find) {
				continue
			}
			undated = append(undated, apiEvUndated{EventID: ev.ID, Title: ev.Title, Notes: ev.Notes, Done: oc.Done,
				DoneAt: s.rfc(oc.DoneAt), Created: s.rfc(ev.Created)})
		}
	}
	writeJSON(w, 200, map[string]any{"from": from, "to": to, "occurrences": out, "undated": undated})
}

// apiEvUndated is a todo with no date, open or done in the last week.
type apiEvUndated struct {
	EventID int64  `json:"event_id"`
	Title   string `json:"title"`
	Notes   string `json:"notes,omitempty"`
	Done    bool   `json:"done"`
	DoneAt  string `json:"done_at,omitempty"`
	Created string `json:"created_at"`
}

// apiEvDone ticks or unticks a todo with no date. A dated one is done a day
// at a time through its occ route.
func (s *site) apiEvDone(done bool) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, r *http.Request, caller string) {
		ev, err := s.store.Event(apiEvID(r))
		if err != nil {
			apiEvFail(w, err)
			return
		}
		if !ev.Undated() {
			fail(w, 422, errors.New("it has a date, so tick it with POST /api/events/{id}/occ/{date}"))
			return
		}
		who := Who{By: caller, Group: newUID()}
		if err := s.store.SetDone(ev.ID, Date{}, done, who); err != nil {
			apiEvFail(w, err)
			return
		}
		out, err := s.apiEvStored(ev.ID, s.store.now())
		if err != nil {
			fail(w, 500, err)
			return
		}
		out.Group = who.Group
		writeJSON(w, 200, out)
	}
}

func apiEvID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

func (s *site) apiEvGet(w http.ResponseWriter, r *http.Request, _ string) {
	out, err := s.apiEvStored(apiEvID(r), s.store.now())
	if err != nil {
		apiEvFail(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *site) apiEvPatch(w http.ResponseWriter, r *http.Request, caller string) {
	ev, err := s.store.Event(apiEvID(r))
	if err != nil {
		apiEvFail(w, err)
		return
	}
	var in apiEvInput
	if err := apiEvDecode(r, &in); err != nil {
		fail(w, 400, err)
		return
	}
	switch {
	case in.Version == nil:
		fail(w, 400, errors.New("send the version you loaded, from GET /api/events/{id}"))
		return
	case in.Text != nil:
		fail(w, 400, errors.New("text only goes on a create, send the fields to change"))
		return
	}
	now := s.store.now()
	plan, err := s.apiEvBuild(in, ev, now)
	if err != nil {
		apiEvFail(w, err)
		return
	}
	if plan.alerts == nil && plan.ev.AllDay != ev.AllDay {
		// Alerts made for a timed event don't fit an all-day one, so a switch
		// that sends none gets the category's defaults.
		if have, err := s.store.Alerts(ev.ID); err == nil && checkAlerts(plan.ev, have) != nil {
			plan.alerts = defaultAlerts(plan.ev)
		}
	}
	who := Who{By: caller, Group: newUID()}
	_, err = s.store.UpdateEvent(plan.ev, *in.Version, plan.alerts, who)
	for i := 0; err == nil && i < len(plan.skips); i++ {
		err = s.store.Skip(ev.ID, plan.skips[i], who)
	}
	s.sched.Wake()
	if err != nil {
		apiEvFail(w, err)
		return
	}
	out, err := s.apiEvStored(ev.ID, now)
	if err != nil {
		fail(w, 500, err)
		return
	}
	out.Group = who.Group
	writeJSON(w, 200, out)
}

func (s *site) apiEvDelete(w http.ResponseWriter, r *http.Request, caller string) {
	ev, err := s.store.Event(apiEvID(r))
	if err != nil {
		apiEvFail(w, err)
		return
	}
	who := Who{By: caller, Group: newUID()}
	if err := s.store.DeleteEvent(ev.ID, who); err != nil {
		apiEvFail(w, err)
		return
	}
	s.sched.Wake()
	writeJSON(w, 200, map[string]any{"deleted": ev.ID, "title": ev.Title, "group": who.Group})
}

// apiEvOcc changes one date of an event, named by the date the rule gave it.
func (s *site) apiEvOcc(w http.ResponseWriter, r *http.Request, caller string) {
	id := apiEvID(r)
	orig, err := ParseDate(r.PathValue("date"))
	if err != nil {
		fail(w, 400, err)
		return
	}
	var body struct {
		Action    string `json:"action"`
		To        string `json:"to"`
		StartTime string `json:"start_time"`
		EndTime   string `json:"end_time"`
	}
	if err := apiEvDecode(r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	who := Who{By: caller, Group: newUID()}
	switch body.Action {
	case "skip":
		err = s.store.Skip(id, orig, who)
	case "putback":
		err = s.store.PutBack(id, orig, who)
	case "done", "undone":
		err = s.store.SetDone(id, orig, body.Action == "done", who)
	case "move":
		to := orig
		if body.To != "" {
			if to, err = ParseDate(body.To); err != nil {
				fail(w, 400, fmt.Errorf("to: %w", err))
				return
			}
		}
		var st, et string
		if st, err = apiEvClock(body.StartTime); err == nil {
			if et, err = apiEvClock(body.EndTime); err == nil {
				err = s.store.Move(id, orig, to, st, et, who)
			}
		}
	default:
		fail(w, 400, errors.New("action is skip, putback, done, undone or move"))
		return
	}
	s.sched.Wake()
	if err != nil {
		apiEvFail(w, err)
		return
	}
	out, err := s.apiEvStored(id, s.store.now())
	if err != nil {
		fail(w, 500, err)
		return
	}
	out.Group = who.Group
	writeJSON(w, 200, out)
}

type apiEvChange struct {
	ID      int64  `json:"id"`
	Group   string `json:"group"`
	At      string `json:"at"`
	By      string `json:"by"`
	EventID int64  `json:"event_id"`
	Action  string `json:"action"`
	Title   string `json:"title"`
}

func (s *site) apiEvChanges(w http.ResponseWriter, r *http.Request, _ string) {
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit < 1 || limit > 500 {
		limit = 50
	}
	cs, err := s.store.Changes(limit)
	if err != nil {
		fail(w, 500, err)
		return
	}
	out := []apiEvChange{}
	for _, c := range cs {
		out = append(out, apiEvChange{ID: c.ID, Group: c.Group, At: s.rfc(c.At), By: c.By, EventID: c.EventID, Action: c.Action, Title: c.Title()})
	}
	writeJSON(w, 200, map[string]any{"changes": out})
}

func (s *site) apiEvUndo(w http.ResponseWriter, r *http.Request, caller string) {
	who := Who{By: caller, Group: newUID()}
	if err := s.store.Undo(apiEvID(r), who); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = errors.New("no such change")
			fail(w, 404, err)
			return
		}
		apiEvFail(w, err)
		return
	}
	s.sched.Wake()
	writeJSON(w, 200, map[string]any{"undone": apiEvID(r), "group": who.Group})
}

func (s *site) apiEvUndoGroup(w http.ResponseWriter, r *http.Request, caller string) {
	who := Who{By: caller, Group: newUID()}
	if err := s.store.UndoGroup(r.PathValue("group"), who); err != nil {
		apiEvFail(w, err)
		return
	}
	s.sched.Wake()
	writeJSON(w, 200, map[string]any{"undone": r.PathValue("group"), "group": who.Group})
}
