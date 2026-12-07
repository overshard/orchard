package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"
	"time"
)

var Categories = []string{"holiday", "birthday", "event", "todo", "off", "partner"}

// Event is something on a day, once or repeating. Dates and times are the
// wall clock they were said in, so an 11p to 7a shift stays 11p to 7a across a
// clock change.
type Event struct {
	ID       int64  `json:"id"`
	UID      string `json:"uid"`
	Title    string `json:"title"`
	Category string `json:"category"`
	Notes    string `json:"notes"`
	Start    Date   `json:"start_date"`
	// End is the inclusive last day of a span, zero for one day.
	End       Date      `json:"end_date"`
	AllDay    bool      `json:"all_day"`
	StartTime string    `json:"start_time"`
	EndTime   string    `json:"end_time"`
	TZ        string    `json:"tz"`
	RRule     string    `json:"rrule"`
	CreatedBy string    `json:"created_by"`
	UpdatedBy string    `json:"updated_by"`
	Created   time.Time `json:"created_at"`
	Updated   time.Time `json:"updated_at"`
	Version   int       `json:"version"`
}

// Alert is one push for each occurrence of an event. A day alert has AtTime
// and fires DaysBefore the date at that time, and one without fires
// MinutesBefore a timed event starts.
type Alert struct {
	ID            int64     `json:"id"`
	EventID       int64     `json:"event_id"`
	DaysBefore    int       `json:"days_before"`
	AtTime        string    `json:"at_time"`
	MinutesBefore int       `json:"minutes_before"`
	Enabled       bool      `json:"enabled"`
	NextFire      time.Time `json:"next_fire"`
	NextOcc       Date      `json:"next_occ"`
	FiredOcc      Date      `json:"fired_occ"`
	Failures      int       `json:"failures"`
	SnoozeAt      time.Time `json:"snooze_at"`
	SnoozeOcc     Date      `json:"snooze_occ"`
}

func (a Alert) ByDay() bool { return a.AtTime != "" }

func (a Alert) same(b Alert) bool {
	return a.DaysBefore == b.DaysBefore && a.AtTime == b.AtTime && a.MinutesBefore == b.MinutesBefore
}

// Override is what was changed on one occurrence of an event, keyed by the
// date the rule gave it.
type Override struct {
	EventID    int64     `json:"event_id"`
	Orig       Date      `json:"orig_date"`
	Cancelled  bool      `json:"cancelled"`
	DoneAt     time.Time `json:"done_at"`
	MovedDate  Date      `json:"moved_date"`
	MovedStart string    `json:"moved_start"`
	MovedEnd   string    `json:"moved_end"`
}

func (o Override) empty() bool {
	return !o.Cancelled && o.DoneAt.IsZero() && o.MovedDate.IsZero() && o.MovedStart == "" && o.MovedEnd == ""
}

// Occurrence is one date an event lands on, with its override applied.
type Occurrence struct {
	Event Event
	// Orig is the date the rule gave it and Date where it is now.
	Orig      Date
	Date      Date
	End       Date
	StartTime string
	EndTime   string
	// NextDay is a timed end earlier than its start, the next morning.
	NextDay bool
	Done    bool
	DoneAt  time.Time
	Moved   bool
}

// Who says who made a write. Writes sharing a Group undo together, and an
// empty one gets a group of its own.
type Who struct {
	By    string
	Group string
}

var (
	ErrVersion  = errors.New("this event was changed since you loaded it, so load it again first")
	ErrUIDTaken = errors.New("an event with that uid already exists")
	ErrNotOcc   = errors.New("the event doesn't land on that date")
	ErrNoGroup  = errors.New("there's no change in that group")
)

func newUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// defaultAlerts is what an event gets when nobody said.
func defaultAlerts(ev Event) []Alert {
	day := func(n int, at string) Alert { return Alert{DaysBefore: n, AtTime: at, Enabled: true} }
	switch ev.Category {
	case "holiday":
		return []Alert{day(7, "06:00")}
	case "birthday":
		return []Alert{day(7, "06:00"), day(0, "06:00")}
	case "todo":
		return []Alert{day(0, "06:00")}
	case "off":
		return []Alert{day(1, "18:00")}
	case "partner":
		return []Alert{}
	}
	if ev.AllDay {
		return []Alert{day(0, "06:00")}
	}
	return []Alert{{MinutesBefore: 60, Enabled: true}}
}

// normalize checks an event and fills in what it may leave out.
func (ev *Event) normalize() error {
	ev.Title = strings.TrimSpace(ev.Title)
	if ev.Title == "" {
		return errors.New("an event needs a title")
	}
	if ev.Category == "" {
		ev.Category = "event"
	}
	if !slices.Contains(Categories, ev.Category) {
		return fmt.Errorf("category %q isn't one of %s", ev.Category, strings.Join(Categories, ", "))
	}
	if ev.Start.IsZero() {
		if ev.Category != "todo" {
			return errors.New("an event needs a start date")
		}
		switch {
		case ev.RRule != "":
			return errors.New("a todo with no date can't repeat, give it a date")
		case !ev.End.IsZero():
			return errors.New("a todo with no date has no last day")
		case ev.StartTime != "" || ev.EndTime != "":
			return errors.New("a todo with no date has no time, give it a date")
		}
	}
	if ev.End == ev.Start {
		ev.End = Date{}
	}
	if !ev.End.IsZero() && ev.End.Before(ev.Start) {
		return errors.New("the end date is before the start date")
	}
	if ev.StartTime == "" {
		if ev.EndTime != "" {
			return errors.New("an end time needs a start time")
		}
		ev.AllDay = true
	} else {
		if ev.AllDay {
			return errors.New("an all-day event has no times")
		}
		if _, _, err := parseHHMM(ev.StartTime); err != nil {
			return fmt.Errorf("start time: %w", err)
		}
		if ev.EndTime != "" {
			if _, _, err := parseHHMM(ev.EndTime); err != nil {
				return fmt.Errorf("end time: %w", err)
			}
		}
	}
	if ev.TZ == "" {
		ev.TZ = zone
	}
	if ev.RRule != "" {
		r, err := ParseRRule(ev.RRule)
		if err != nil {
			return err
		}
		ev.RRule = r.String()
	}
	if ev.UID == "" {
		ev.UID = newUID()
	}
	return nil
}

// Undated is a todo with no date, which sits on the list and never fires.
func (ev Event) Undated() bool { return ev.Start.IsZero() }

func checkAlerts(ev Event, alerts []Alert) error {
	for _, a := range alerts {
		if a.ByDay() {
			if _, _, err := parseHHMM(a.AtTime); err != nil {
				return fmt.Errorf("alert time: %w", err)
			}
			if a.DaysBefore < 0 || a.DaysBefore > 400 || a.MinutesBefore != 0 {
				return errors.New("a day alert is 0 to 400 days before at a time")
			}
			continue
		}
		if ev.AllDay {
			return errors.New("an all-day event's alerts are days before at a time")
		}
		if a.MinutesBefore < 0 || a.MinutesBefore > 40320 || a.DaysBefore != 0 {
			return errors.New("a timed alert is 0 to 40320 minutes before")
		}
	}
	return nil
}

func (ev Event) rule() (RRule, bool) {
	if ev.RRule == "" {
		return RRule{}, false
	}
	r, err := ParseRRule(ev.RRule)
	return r, err == nil
}

// Dates is every date the event lands on from from, before overrides.
func (ev Event) Dates(from Date) iter.Seq[Date] {
	if r, ok := ev.rule(); ok {
		return r.All(ev.Start, from)
	}
	return func(yield func(Date) bool) {
		if !ev.Start.Before(from) {
			yield(ev.Start)
		}
	}
}

// Lands says whether d is one of the event's dates.
func (ev Event) Lands(d Date) bool {
	for x := range ev.Dates(d) {
		return x == d
	}
	return false
}

// span is how many days past its first one an occurrence runs.
func (ev Event) span() int {
	if ev.End.IsZero() {
		return 0
	}
	return ev.End.Sub(ev.Start)
}

func (ev Event) occurrence(orig Date, o Override) Occurrence {
	oc := Occurrence{Event: ev, Orig: orig, Date: orig, StartTime: ev.StartTime, EndTime: ev.EndTime,
		Done: !o.DoneAt.IsZero(), DoneAt: o.DoneAt}
	if !o.MovedDate.IsZero() && o.MovedDate != orig {
		oc.Date, oc.Moved = o.MovedDate, true
	}
	if o.MovedStart != "" {
		oc.StartTime, oc.Moved = o.MovedStart, true
	}
	if o.MovedEnd != "" {
		oc.EndTime, oc.Moved = o.MovedEnd, true
	}
	if !oc.Date.IsZero() {
		oc.End = oc.Date.AddDays(ev.span())
	}
	oc.NextDay = oc.StartTime != "" && oc.EndTime != "" && oc.EndTime < oc.StartTime
	return oc
}

// startsAt is when the occurrence begins, midnight for an all-day one.
func (oc Occurrence) startsAt(loc *time.Location) time.Time {
	if oc.StartTime == "" {
		return oc.Date.In(loc)
	}
	return oc.Date.at(oc.StartTime, loc)
}

// querier is a *sql.DB or a *sql.Tx, since the store holds one connection
// and a transaction can't wait on the db for a second.
type querier interface {
	Exec(string, ...any) (sql.Result, error)
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

const eventCols = `id, uid, title, category, notes, start_date, end_date, all_day, start_time, end_time, tz, rrule,
  created_by, updated_by, created_at, updated_at, version`

func scanEvent(r scanner) (Event, error) {
	var ev Event
	var start, end string
	var allDay int
	var created, updated int64
	err := r.Scan(&ev.ID, &ev.UID, &ev.Title, &ev.Category, &ev.Notes, &start, &end, &allDay, &ev.StartTime, &ev.EndTime,
		&ev.TZ, &ev.RRule, &ev.CreatedBy, &ev.UpdatedBy, &created, &updated, &ev.Version)
	ev.Start, ev.End, ev.AllDay = dateOrZero(start), dateOrZero(end), allDay == 1
	ev.Created, ev.Updated = fromUnix(created), fromUnix(updated)
	return ev, err
}

func queryEvents(q querier, where string, args ...any) ([]Event, error) {
	rows, err := q.Query(`SELECT `+eventCols+` FROM events `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func getEvent(q querier, id int64) (Event, error) {
	return scanEvent(q.QueryRow(`SELECT `+eventCols+` FROM events WHERE id=?`, id))
}

const alertCols = `id, event_id, days_before, at_time, minutes_before, enabled, next_fire, next_occ, fired_occ,
  failures, snooze_at, snooze_occ`

func queryAlerts(q querier, where string, args ...any) ([]Alert, error) {
	rows, err := q.Query(`SELECT `+alertCols+` FROM alerts `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Alert{}
	for rows.Next() {
		var a Alert
		var enabled int
		var next, snooze int64
		var nextOcc, fired, snoozeOcc string
		if err := rows.Scan(&a.ID, &a.EventID, &a.DaysBefore, &a.AtTime, &a.MinutesBefore, &enabled, &next, &nextOcc,
			&fired, &a.Failures, &snooze, &snoozeOcc); err != nil {
			return nil, err
		}
		a.Enabled, a.NextFire, a.SnoozeAt = enabled == 1, fromUnix(next), fromUnix(snooze)
		a.NextOcc, a.FiredOcc, a.SnoozeOcc = dateOrZero(nextOcc), dateOrZero(fired), dateOrZero(snoozeOcc)
		out = append(out, a)
	}
	return out, rows.Err()
}

func queryOverrides(q querier, where string, args ...any) ([]Override, error) {
	rows, err := q.Query(`SELECT event_id, orig_date, cancelled, done_at, moved_date, moved_start, moved_end
	  FROM occurrences `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Override{}
	for rows.Next() {
		var o Override
		var orig, moved string
		var cancelled int
		var done int64
		if err := rows.Scan(&o.EventID, &orig, &cancelled, &done, &moved, &o.MovedStart, &o.MovedEnd); err != nil {
			return nil, err
		}
		o.Orig, o.MovedDate, o.Cancelled, o.DoneAt = dateOrZero(orig), dateOrZero(moved), cancelled == 1, fromUnix(done)
		out = append(out, o)
	}
	return out, rows.Err()
}

func overrideMap(list []Override) map[Date]Override {
	m := make(map[Date]Override, len(list))
	for _, o := range list {
		m[o.Orig] = o
	}
	return m
}

func (s *Store) Event(id int64) (Event, error) { return getEvent(s.db, id) }

func (s *Store) EventByUID(uid string) (Event, error) {
	return scanEvent(s.db.QueryRow(`SELECT `+eventCols+` FROM events WHERE uid=?`, uid))
}

func (s *Store) Alerts(eventID int64) ([]Alert, error) {
	return queryAlerts(s.db, `WHERE event_id=? ORDER BY id`, eventID)
}

func (s *Store) Overrides(eventID int64) ([]Override, error) {
	return queryOverrides(s.db, `WHERE event_id=? ORDER BY orig_date`, eventID)
}

// snapshot is an event with everything hanging off it, as a change keeps it.
// One made for an occurrence action holds only that occurrence's row, named
// by OccOnly, since a daily todo's done marks would fill every change.
type snapshot struct {
	Event       Event      `json:"event"`
	Alerts      []Alert    `json:"alerts"`
	Occurrences []Override `json:"occurrences"`
	OccOnly     *Date      `json:"occ_only,omitempty"`
}

func takeSnapshot(q querier, id int64) (*snapshot, error) {
	return snapshotOf(q, id, nil)
}

// snapshotOf is takeSnapshot holding only occurrence only, when it's set.
func snapshotOf(q querier, id int64, only *Date) (*snapshot, error) {
	ev, err := getEvent(q, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sn := &snapshot{Event: ev}
	if sn.Alerts, err = queryAlerts(q, `WHERE event_id=? ORDER BY id`, id); err != nil {
		return nil, err
	}
	if only != nil {
		sn.OccOnly = only
		sn.Occurrences, err = queryOverrides(q, `WHERE event_id=? AND orig_date=?`, id, only.String())
	} else {
		sn.Occurrences, err = queryOverrides(q, `WHERE event_id=? ORDER BY orig_date`, id)
	}
	if err != nil {
		return nil, err
	}
	return sn, nil
}

func (sn *snapshot) json() string {
	if sn == nil {
		return ""
	}
	b, _ := json.Marshal(sn)
	return string(b)
}

// Change is one write to an event, kept so it can be undone.
type Change struct {
	ID      int64
	Group   string
	At      time.Time
	By      string
	EventID int64
	Action  string
	Before  *snapshot
	After   *snapshot
}

// Title is the event's name on either side of the change.
func (c Change) Title() string {
	if c.After != nil {
		return c.After.Event.Title
	}
	if c.Before != nil {
		return c.Before.Event.Title
	}
	return ""
}

func scanChange(r scanner) (Change, error) {
	var c Change
	var at int64
	var before, after string
	if err := r.Scan(&c.ID, &c.Group, &at, &c.By, &c.EventID, &c.Action, &before, &after); err != nil {
		return c, err
	}
	c.At = fromUnix(at)
	for _, p := range []struct {
		raw string
		to  **snapshot
	}{{before, &c.Before}, {after, &c.After}} {
		if p.raw == "" {
			continue
		}
		sn := &snapshot{}
		if err := json.Unmarshal([]byte(p.raw), sn); err != nil {
			return c, err
		}
		*p.to = sn
	}
	return c, nil
}

const changeCols = `id, group_id, at, by, event_id, action, before_json, after_json`

func queryChanges(q querier, where string, args ...any) ([]Change, error) {
	rows, err := q.Query(`SELECT `+changeCols+` FROM changes `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Change{}
	for rows.Next() {
		c, err := scanChange(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Changes is the newest changes first.
func (s *Store) Changes(limit int) ([]Change, error) {
	return queryChanges(s.db, `ORDER BY id DESC LIMIT ?`, limit)
}

func (s *Store) Change(id int64) (Change, error) {
	return scanChange(s.db.QueryRow(`SELECT `+changeCols+` FROM changes WHERE id=?`, id))
}

// write runs fn in a transaction and records the change it made to event id,
// which fn returns when it made the event. Every write bumps the version
// except a create, which starts at 1, and replans the event's alerts.
func (s *Store) write(w Who, id int64, action string, fn func(tx *sql.Tx) (int64, error)) (int64, error) {
	return s.writeSnap(w, id, action, nil, fn)
}

// writeSnap is write with the change's snapshots holding only occurrence
// only, when it's set.
func (s *Store) writeSnap(w Who, id int64, action string, only *Date, fn func(tx *sql.Tx) (int64, error)) (int64, error) {
	if w.Group == "" {
		w.Group = newUID()
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	before, err := snapshotOf(tx, id, only)
	if err != nil {
		return 0, err
	}
	if id, err = fn(tx); err != nil {
		return 0, err
	}
	now := s.now()
	if action != "create" && action != "delete" {
		if _, err := tx.Exec(`UPDATE events SET version=version+1, updated_by=?, updated_at=? WHERE id=?`, w.By, now.Unix(), id); err != nil {
			return 0, err
		}
	}
	after, err := snapshotOf(tx, id, only)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`INSERT INTO changes(group_id, at, by, event_id, action, before_json, after_json) VALUES(?,?,?,?,?,?,?)`,
		w.Group, now.Unix(), w.By, id, action, before.json(), after.json()); err != nil {
		return 0, err
	}
	if after != nil {
		if err := s.replan(tx, after.Event, now, true); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

func insertEvent(q querier, ev Event, id int64) (int64, error) {
	r, err := q.Exec(`INSERT INTO events(id, uid, title, category, notes, start_date, end_date, all_day, start_time, end_time,
	  tz, rrule, created_by, updated_by, created_at, updated_at, version) VALUES(NULLIF(?,0),?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, ev.UID, ev.Title, ev.Category, ev.Notes, ev.Start.String(), ev.End.String(), b2i(ev.AllDay), ev.StartTime, ev.EndTime,
		ev.TZ, ev.RRule, ev.CreatedBy, ev.UpdatedBy, unix(ev.Created), unix(ev.Updated), ev.Version)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, ErrUIDTaken
		}
		return 0, err
	}
	return r.LastInsertId()
}

func updateEventRow(q querier, ev Event) error {
	_, err := q.Exec(`UPDATE events SET uid=?, title=?, category=?, notes=?, start_date=?, end_date=?, all_day=?, start_time=?,
	  end_time=?, tz=?, rrule=?, updated_by=?, updated_at=? WHERE id=?`,
		ev.UID, ev.Title, ev.Category, ev.Notes, ev.Start.String(), ev.End.String(), b2i(ev.AllDay), ev.StartTime,
		ev.EndTime, ev.TZ, ev.RRule, ev.UpdatedBy, unix(ev.Updated), ev.ID)
	return err
}

// setAlerts makes the event's alerts the list given. One matching an alert it
// already has keeps that alert's row, so an edit never fires an occurrence
// that already fired.
func setAlerts(q querier, eventID int64, alerts []Alert) error {
	have, err := queryAlerts(q, `WHERE event_id=? ORDER BY id`, eventID)
	if err != nil {
		return err
	}
	used := map[int64]bool{}
	for _, a := range alerts {
		i := slices.IndexFunc(have, func(h Alert) bool { return !used[h.ID] && h.same(a) })
		if i >= 0 {
			used[have[i].ID] = true
			if _, err := q.Exec(`UPDATE alerts SET enabled=? WHERE id=?`, b2i(a.Enabled), have[i].ID); err != nil {
				return err
			}
			continue
		}
		if _, err := q.Exec(`INSERT INTO alerts(event_id, days_before, at_time, minutes_before, enabled) VALUES(?,?,?,?,?)`,
			eventID, a.DaysBefore, a.AtTime, a.MinutesBefore, b2i(a.Enabled)); err != nil {
			return err
		}
	}
	for _, h := range have {
		if !used[h.ID] {
			if _, err := q.Exec(`DELETE FROM alerts WHERE id=?`, h.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// CreateEvent adds an event. Nil alerts means the category's defaults and an
// empty list means none. A uid already in use is ErrUIDTaken.
func (s *Store) CreateEvent(ev Event, alerts []Alert, w Who) (Event, error) {
	if err := ev.normalize(); err != nil {
		return Event{}, err
	}
	if alerts == nil {
		alerts = defaultAlerts(ev)
	}
	if ev.Undated() {
		alerts = []Alert{}
	}
	if err := checkAlerts(ev, alerts); err != nil {
		return Event{}, err
	}
	now := s.now()
	ev.ID, ev.CreatedBy, ev.UpdatedBy, ev.Created, ev.Updated, ev.Version = 0, w.By, w.By, now, now, 1
	id, err := s.write(w, 0, "create", func(tx *sql.Tx) (int64, error) {
		id, err := insertEvent(tx, ev, 0)
		if err != nil {
			return 0, err
		}
		return id, setAlerts(tx, id, alerts)
	})
	if err != nil {
		return Event{}, err
	}
	return s.Event(id)
}

// UpsertEvent creates the event or, when its uid is already there, saves over
// that one whatever its version, which is what a retry or an import wants.
// On an update nil alerts keeps the ones it has.
func (s *Store) UpsertEvent(ev Event, alerts []Alert, w Who) (Event, bool, error) {
	if ev.UID != "" {
		if old, err := s.EventByUID(ev.UID); err == nil {
			ev.ID = old.ID
			got, err := s.UpdateEvent(ev, old.Version, alerts, w)
			return got, false, err
		}
	}
	got, err := s.CreateEvent(ev, alerts, w)
	return got, err == nil, err
}

// UpdateEvent saves ev over the event with its id, if that is still at
// version. Nil alerts keeps the ones it has, except an undated todo given a
// date gets the category's defaults.
func (s *Store) UpdateEvent(ev Event, version int, alerts []Alert, w Who) (Event, error) {
	if err := ev.normalize(); err != nil {
		return Event{}, err
	}
	if ev.Undated() {
		alerts = []Alert{}
	}
	if alerts != nil {
		if err := checkAlerts(ev, alerts); err != nil {
			return Event{}, err
		}
	}
	_, err := s.write(w, ev.ID, "update", func(tx *sql.Tx) (int64, error) {
		old, err := getEvent(tx, ev.ID)
		if err != nil {
			return 0, err
		}
		if old.Version != version {
			return 0, ErrVersion
		}
		if alerts == nil && old.Undated() {
			alerts = defaultAlerts(ev)
		}
		if alerts == nil {
			have, err := queryAlerts(tx, `WHERE event_id=?`, ev.ID)
			if err != nil {
				return 0, err
			}
			if err := checkAlerts(ev, have); err != nil {
				return 0, err
			}
		}
		ev.UpdatedBy, ev.Updated = w.By, s.now()
		if err := updateEventRow(tx, ev); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return 0, ErrUIDTaken
			}
			return 0, err
		}
		// An undated todo's done mark is dropped when it gets a date, and a
		// dated one's days when it loses it.
		stale := `orig_date=''`
		if ev.Undated() {
			stale = `orig_date<>''`
		}
		if _, err := tx.Exec(`DELETE FROM occurrences WHERE event_id=? AND `+stale, ev.ID); err != nil {
			return 0, err
		}
		if alerts != nil {
			return ev.ID, setAlerts(tx, ev.ID, alerts)
		}
		return ev.ID, nil
	})
	if err != nil {
		return Event{}, err
	}
	return s.Event(ev.ID)
}

// DeleteEvent removes an event with its alerts and occurrences, and the change
// it writes keeps them all so it can be undone.
func (s *Store) DeleteEvent(id int64, w Who) error {
	_, err := s.write(w, id, "delete", func(tx *sql.Tx) (int64, error) {
		r, err := tx.Exec(`DELETE FROM events WHERE id=?`, id)
		if err != nil {
			return 0, err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return 0, sql.ErrNoRows
		}
		return id, nil
	})
	return err
}

// override changes one occurrence through fn and drops the row when nothing
// is left overridden.
func (s *Store) override(w Who, id int64, orig Date, action string, fn func(o *Override, ev Event) error) error {
	_, err := s.writeSnap(w, id, action, &orig, func(tx *sql.Tx) (int64, error) {
		ev, err := getEvent(tx, id)
		if err != nil {
			return 0, err
		}
		if !ev.Lands(orig) || orig.IsZero() && action != "done" && action != "undone" {
			return 0, ErrNotOcc
		}
		list, err := queryOverrides(tx, `WHERE event_id=? AND orig_date=?`, id, orig.String())
		if err != nil {
			return 0, err
		}
		o := Override{EventID: id, Orig: orig}
		if len(list) == 1 {
			o = list[0]
		}
		if err := fn(&o, ev); err != nil {
			return 0, err
		}
		if o.empty() {
			_, err = tx.Exec(`DELETE FROM occurrences WHERE event_id=? AND orig_date=?`, id, orig.String())
			return id, err
		}
		_, err = tx.Exec(`INSERT INTO occurrences(event_id, orig_date, cancelled, done_at, moved_date, moved_start, moved_end)
		  VALUES(?,?,?,?,?,?,?) ON CONFLICT(event_id, orig_date) DO UPDATE SET cancelled=excluded.cancelled,
		  done_at=excluded.done_at, moved_date=excluded.moved_date, moved_start=excluded.moved_start, moved_end=excluded.moved_end`,
			id, orig.String(), b2i(o.Cancelled), unix(o.DoneAt), o.MovedDate.String(), o.MovedStart, o.MovedEnd)
		return id, err
	})
	return err
}

// Skip cancels one occurrence, an EXDATE, and PutBack undoes that.
func (s *Store) Skip(id int64, orig Date, w Who) error {
	return s.override(w, id, orig, "skip", func(o *Override, _ Event) error { o.Cancelled = true; return nil })
}

func (s *Store) PutBack(id int64, orig Date, w Who) error {
	return s.override(w, id, orig, "put back", func(o *Override, _ Event) error { o.Cancelled = false; return nil })
}

// SetDone ticks or unticks one occurrence of a todo.
func (s *Store) SetDone(id int64, orig Date, done bool, w Who) error {
	action := "undone"
	if done {
		action = "done"
	}
	return s.override(w, id, orig, action, func(o *Override, ev Event) error {
		if ev.Category != "todo" {
			return errors.New("only a todo can be done")
		}
		o.DoneAt = time.Time{}
		if done {
			o.DoneAt = s.now()
		}
		return nil
	})
}

// Move puts one occurrence on another date, and empty times keep the event's,
// except a new start alone moves the end with it. Moving it back to its own
// date with no times clears the move.
func (s *Store) Move(id int64, orig, to Date, startTime, endTime string, w Who) error {
	return s.override(w, id, orig, "move", func(o *Override, ev Event) error {
		if to.IsZero() {
			return errors.New("move it to which date?")
		}
		for _, t := range []string{startTime, endTime} {
			if t == "" {
				continue
			}
			if ev.AllDay {
				return errors.New("an all-day event has no times to move")
			}
			if _, _, err := parseHHMM(t); err != nil {
				return err
			}
		}
		if startTime != "" && endTime == "" && ev.EndTime != "" {
			endTime = shiftEnd(ev.StartTime, ev.EndTime, startTime)
		}
		o.MovedDate, o.MovedStart, o.MovedEnd = to, startTime, endTime
		if to == orig {
			o.MovedDate = Date{}
		}
		return nil
	})
}

// shiftEnd is the end time that keeps start to end as long when the start
// moves to to. An end before the start is the next morning.
func shiftEnd(start, end, to string) string {
	sh, sm, err1 := parseHHMM(start)
	eh, em, err2 := parseHHMM(end)
	th, tm, err3 := parseHHMM(to)
	if err1 != nil || err2 != nil || err3 != nil {
		return ""
	}
	dur := (eh*60 + em) - (sh*60 + sm)
	if dur < 0 {
		dur += 24 * 60
	}
	m := (th*60 + tm + dur) % (24 * 60)
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

// expand is each event's occurrences that touch from to to, with overrides
// applied and cancelled ones left out, in date order.
func (s *Store) expand(events []Event, from, to Date) ([]Occurrence, error) {
	// One day more than the longest span, for a night shift that ends on
	// the morning of from.
	maxSpan := 0
	for _, ev := range events {
		maxSpan = max(maxSpan, ev.span())
	}
	lo := from.AddDays(-maxSpan - 1)
	list, err := queryOverrides(s.db, `WHERE orig_date BETWEEN ? AND ? OR moved_date BETWEEN ? AND ?`,
		lo.String(), to.String(), lo.String(), to.String())
	if err != nil {
		return nil, err
	}
	byEvent := map[int64]map[Date]Override{}
	for _, o := range list {
		if byEvent[o.EventID] == nil {
			byEvent[o.EventID] = map[Date]Override{}
		}
		byEvent[o.EventID][o.Orig] = o
	}
	var out []Occurrence
	for _, ev := range events {
		ov := byEvent[ev.ID]
		seen := map[Date]bool{}
		add := func(orig Date) {
			o := ov[orig]
			if o.Cancelled {
				return
			}
			oc := ev.occurrence(orig, o)
			end := oc.End
			if oc.NextDay {
				end = end.AddDays(1)
			}
			if !oc.Date.After(to) && !end.Before(from) {
				out = append(out, oc)
			}
		}
		for d := range ev.Dates(from.AddDays(-ev.span() - 1)) {
			if d.After(to) {
				break
			}
			seen[d] = true
			add(d)
		}
		for orig, o := range ov {
			if !seen[orig] && !o.MovedDate.IsZero() && ev.Lands(orig) {
				add(orig)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Occurrence) int {
		if c := a.Date.Compare(b.Date); c != 0 {
			return c
		}
		if c := strings.Compare(a.StartTime, b.StartTime); c != 0 {
			return c
		}
		return strings.Compare(a.Event.Title, b.Event.Title)
	})
	return out, nil
}

// Occurrences is everything on the calendar from from to to, both inclusive,
// for the month view.
func (s *Store) Occurrences(from, to Date) ([]Occurrence, error) {
	events, err := queryEvents(s.db, `WHERE start_date<>'' AND start_date<=? ORDER BY id`, to.String())
	if err != nil {
		return nil, err
	}
	return s.expand(events, from, to)
}

// Search is the occurrences from from to to of events whose title or notes
// hold q, in category when it isn't empty.
func (s *Store) Search(q string, from, to Date, category string) ([]Occurrence, error) {
	where := `WHERE start_date<>'' AND start_date<=?`
	args := []any{to.String()}
	if q = strings.TrimSpace(q); q != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q) + "%"
		where += ` AND (title LIKE ? ESCAPE '\' OR notes LIKE ? ESCAPE '\')`
		args = append(args, like, like)
	}
	if category != "" {
		where += ` AND category=?`
		args = append(args, category)
	}
	events, err := queryEvents(s.db, where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	return s.expand(events, from, to)
}

// overdueDays is how far back an open todo still counts as overdue.
const overdueDays = 60

// OpenOverdue is the oldest open occurrence of each todo series that fell
// before today, looking back overdueDays, so a daily todo missed for a week
// shows once.
func (s *Store) OpenOverdue(today Date) ([]Occurrence, error) {
	events, err := queryEvents(s.db, `WHERE category='todo' AND start_date<>'' AND start_date<? ORDER BY id`, today.String())
	if err != nil {
		return nil, err
	}
	occs, err := s.expand(events, today.AddDays(-overdueDays), today.AddDays(-1))
	if err != nil {
		return nil, err
	}
	var out []Occurrence
	seen := map[int64]bool{}
	for _, oc := range occs {
		if oc.Done || seen[oc.Event.ID] || !oc.Date.Before(today) || oc.Orig.Before(today.AddDays(-overdueDays)) {
			continue
		}
		seen[oc.Event.ID] = true
		out = append(out, oc)
	}
	return out, nil
}

// undatedDoneFor is how long a done undated todo stays on the list.
const undatedDoneFor = 7 * 24 * time.Hour

// Undated is the todos with no date, the open ones oldest first and then the
// ones done in the last week, newest first.
func (s *Store) Undated() ([]Occurrence, error) {
	events, err := queryEvents(s.db, `WHERE category='todo' AND start_date='' ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	list, err := queryOverrides(s.db, `WHERE orig_date=''`)
	if err != nil {
		return nil, err
	}
	done := map[int64]Override{}
	for _, o := range list {
		done[o.EventID] = o
	}
	cut := s.now().Add(-undatedDoneFor)
	var open, closed []Occurrence
	for _, ev := range events {
		oc := ev.occurrence(Date{}, done[ev.ID])
		switch {
		case !oc.Done:
			open = append(open, oc)
		case oc.DoneAt.After(cut):
			closed = append(closed, oc)
		}
	}
	slices.SortStableFunc(closed, func(a, b Occurrence) int { return b.DoneAt.Compare(a.DoneAt) })
	return append(open, closed...), nil
}

// Undo puts an event back the way it was before a change, unless the event
// was changed again since.
func (s *Store) Undo(changeID int64, w Who) error {
	c, err := s.Change(changeID)
	if err != nil {
		return err
	}
	return s.undo([]Change{c}, w)
}

// UndoGroup undoes every change in a group, newest first.
func (s *Store) UndoGroup(group string, w Who) error {
	cs, err := queryChanges(s.db, `WHERE group_id=? ORDER BY id DESC`, group)
	if err != nil {
		return err
	}
	if len(cs) == 0 {
		return ErrNoGroup
	}
	return s.undo(cs, w)
}

// ErrMigrated refuses undoing the move of reminders onto the calendar, which
// would leave their jobs paused with nothing in their place.
var ErrMigrated = errors.New("reminders moved over from jobs can't be undone, delete the event instead")

func (s *Store) undo(cs []Change, w Who) error {
	for _, c := range cs {
		if c.Group == migGroup {
			return ErrMigrated
		}
	}
	if w.Group == "" {
		w.Group = newUID()
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.now()
	touched := map[int64]bool{}
	for _, c := range cs {
		var only *Date
		if c.Before != nil {
			only = c.Before.OccOnly
		} else if c.After != nil {
			only = c.After.OccOnly
		}
		cur, err := snapshotOf(tx, c.EventID, only)
		if err != nil {
			return err
		}
		if !touched[c.EventID] {
			switch {
			case c.After == nil && cur != nil:
				return fmt.Errorf("%q is back since it was deleted, so that can't be undone", c.Title())
			case c.After != nil && cur == nil:
				return fmt.Errorf("%q was deleted since, so that can't be undone", c.Title())
			case c.After != nil && cur.Event.Version != c.After.Event.Version:
				return fmt.Errorf("%q was changed since, so that can't be undone: %w", c.Title(), ErrVersion)
			}
		}
		touched[c.EventID] = true
		if err := restore(tx, c.EventID, c.Before, cur, w, now); err != nil {
			return err
		}
		after, err := snapshotOf(tx, c.EventID, only)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO changes(group_id, at, by, event_id, action, before_json, after_json) VALUES(?,?,?,?,?,?,?)`,
			w.Group, now.Unix(), w.By, c.EventID, "undo", cur.json(), after.json()); err != nil {
			return err
		}
		if after != nil {
			if err := s.replan(tx, after.Event, now, true); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// restore makes event id what was says, or removes it when was is nil. An
// alert keeps the furthest occurrence it or its match fired for, and one with
// no match takes the event's furthest, so an undo never fires one again.
func restore(tx *sql.Tx, id int64, was, cur *snapshot, w Who, now time.Time) error {
	if was == nil {
		_, err := tx.Exec(`DELETE FROM events WHERE id=?`, id)
		return err
	}
	ev := was.Event
	ev.ID, ev.UpdatedBy, ev.Updated = id, w.By, now
	if cur == nil {
		ev.Version++
		if _, err := insertEvent(tx, ev, id); err != nil {
			return err
		}
	} else {
		if err := updateEventRow(tx, ev); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE events SET version=? WHERE id=?`, cur.Event.Version+1, id); err != nil {
			return err
		}
	}
	var furthest Date
	if cur != nil {
		for _, a := range cur.Alerts {
			if a.FiredOcc.After(furthest) {
				furthest = a.FiredOcc
			}
		}
	}
	if _, err := tx.Exec(`DELETE FROM alerts WHERE event_id=?`, id); err != nil {
		return err
	}
	for _, a := range was.Alerts {
		f, matched := a.FiredOcc, false
		if cur != nil {
			for _, c := range cur.Alerts {
				if c.ID == a.ID || c.same(a) {
					matched = true
					if c.FiredOcc.After(f) {
						f = c.FiredOcc
					}
				}
			}
		}
		if !matched && furthest.After(f) {
			f = furthest
		}
		if _, err := tx.Exec(`INSERT INTO alerts(id, event_id, days_before, at_time, minutes_before, enabled, fired_occ) VALUES(?,?,?,?,?,?,?)`,
			a.ID, id, a.DaysBefore, a.AtTime, a.MinutesBefore, b2i(a.Enabled), f.String()); err != nil {
			return err
		}
	}
	del := `DELETE FROM occurrences WHERE event_id=?`
	args := []any{id}
	if was.OccOnly != nil {
		del += ` AND orig_date=?`
		args = append(args, was.OccOnly.String())
	}
	if _, err := tx.Exec(del, args...); err != nil {
		return err
	}
	for _, o := range was.Occurrences {
		if _, err := tx.Exec(`INSERT INTO occurrences(event_id, orig_date, cancelled, done_at, moved_date, moved_start, moved_end)
		  VALUES(?,?,?,?,?,?,?)`, id, o.Orig.String(), b2i(o.Cancelled), unix(o.DoneAt), o.MovedDate.String(), o.MovedStart, o.MovedEnd); err != nil {
			return err
		}
	}
	return nil
}
