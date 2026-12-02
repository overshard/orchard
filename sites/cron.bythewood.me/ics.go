package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// icsProp is one content line of an ics file, a name, its params and a value.
type icsProp struct {
	Name   string
	Params map[string]string
	Value  string
}

type icsComp []icsProp

func (c icsComp) get(name string) (icsProp, bool) {
	for _, p := range c {
		if p.Name == name {
			return p, true
		}
	}
	return icsProp{}, false
}

func (c icsComp) all(name string) []icsProp {
	var out []icsProp
	for _, p := range c {
		if p.Name == name {
			out = append(out, p)
		}
	}
	return out
}

func (c icsComp) text(name string) string {
	p, _ := c.get(name)
	return strings.TrimSpace(icsText(p.Value))
}

// What one import may hold, so a hostile file can't take the container's
// 128MB.
const (
	icsMaxBytes   = 2 << 20
	icsMaxLines   = 60000
	icsMaxEvents  = 5000
	icsMaxProps   = 200
	icsMaxExdates = 1000
)

var errICSTooBig = fmt.Errorf("that file is too big for one import, which takes up to %d events", icsMaxEvents)

// icsUnfold joins the folded lines back up, where a line starting with a space
// or tab carries on the one before.
func icsUnfold(raw string) ([]string, error) {
	if !strings.Contains(raw, "\n") {
		raw = strings.ReplaceAll(raw, "\r", "\n")
	}
	var out []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for l := range strings.SplitSeq(raw, "\n") {
		l = strings.TrimSuffix(l, "\r")
		if l != "" && (l[0] == ' ' || l[0] == '\t') && b.Len() > 0 {
			b.WriteString(l[1:])
			continue
		}
		flush()
		if strings.TrimSpace(l) != "" {
			if len(out) >= icsMaxLines {
				return nil, errICSTooBig
			}
			b.WriteString(l)
		}
	}
	flush()
	return out, nil
}

func icsSplit(s string, sep byte) []string {
	var out []string
	quoted, from := false, 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '"':
			quoted = !quoted
		case s[i] == sep && !quoted:
			out = append(out, s[from:i])
			from = i + 1
		}
	}
	return append(out, s[from:])
}

func icsLine(l string) (icsProp, bool) {
	quoted, colon := false, -1
	for i := 0; i < len(l) && colon < 0; i++ {
		switch {
		case l[i] == '"':
			quoted = !quoted
		case l[i] == ':' && !quoted:
			colon = i
		}
	}
	if colon < 0 {
		return icsProp{}, false
	}
	head := icsSplit(l[:colon], ';')
	p := icsProp{Name: strings.ToUpper(strings.TrimSpace(head[0])), Value: l[colon+1:]}
	for _, kv := range head[1:] {
		if p.Params == nil {
			p.Params = map[string]string{}
		}
		k, v, _ := strings.Cut(kv, "=")
		p.Params[strings.ToUpper(strings.TrimSpace(k))] = strings.Trim(v, `"`)
	}
	return p, true
}

// icsEvents is every VEVENT in the file, leaving out anything nested in one
// like a VALARM.
func icsEvents(raw string) ([]icsComp, error) {
	lines, err := icsUnfold(raw)
	if err != nil {
		return nil, err
	}
	var out []icsComp
	var cur icsComp
	var stack []string
	for _, l := range lines {
		p, ok := icsLine(l)
		if !ok {
			continue
		}
		switch p.Name {
		case "BEGIN":
			name := strings.ToUpper(strings.TrimSpace(p.Value))
			stack = append(stack, name)
			if name == "VEVENT" {
				cur = icsComp{}
			}
			continue
		case "END":
			if len(stack) > 0 {
				if stack[len(stack)-1] == "VEVENT" {
					if len(out) >= icsMaxEvents {
						return nil, errICSTooBig
					}
					out = append(out, cur)
				}
				stack = stack[:len(stack)-1]
			}
			continue
		}
		if len(stack) > 0 && stack[len(stack)-1] == "VEVENT" {
			if len(cur) >= icsMaxProps {
				return nil, fmt.Errorf("an event has more than %d lines", icsMaxProps)
			}
			cur = append(cur, p)
		}
	}
	return out, nil
}

func icsText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			if s[i] == 'n' || s[i] == 'N' {
				b.WriteByte('\n')
			} else {
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// icsTime is a DATE or DATE-TIME read onto the local wall clock. hhmm is empty
// for a date, and src is the date in the zone it was written in.
type icsTime struct {
	date Date
	hhmm string
	t    time.Time
	src  Date
}

func icsTimeOf(p icsProp, value string, loc *time.Location) (icsTime, string, error) {
	v := strings.TrimSpace(value)
	if p.Params["VALUE"] == "DATE" || len(v) == 8 {
		d, err := ParseDate(v)
		return icsTime{date: d, src: d}, "", err
	}
	in, note := loc, ""
	if strings.HasSuffix(v, "Z") {
		in, v = time.UTC, strings.TrimSuffix(v, "Z")
	} else if tz := p.Params["TZID"]; tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			in = l
		} else {
			note = fmt.Sprintf("didn't know the zone %q, so read it as local time", tz)
		}
	}
	t, err := time.ParseInLocation("20060102T150405", v, in)
	if err != nil {
		if t, err = time.ParseInLocation("20060102T1504", v, in); err != nil {
			return icsTime{}, "", fmt.Errorf("%q isn't a date or time", value)
		}
	}
	src := DateOf(t)
	t = t.In(loc)
	return icsTime{date: DateOf(t), hhmm: t.Format("15:04"), t: t, src: src}, note, nil
}

// icsDuration reads a DURATION like P1D, PT1H30M or P2W.
func icsDuration(s string) (time.Duration, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimLeft(s, "+-")
	if !strings.HasPrefix(s, "P") {
		return 0, fmt.Errorf("%q isn't a duration", s)
	}
	var d time.Duration
	num, timePart := "", false
	units := map[byte]time.Duration{'W': 7 * 24 * time.Hour, 'D': 24 * time.Hour}
	timeUnits := map[byte]time.Duration{'H': time.Hour, 'M': time.Minute, 'S': time.Second}
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c == 'T':
			timePart = true
		case c >= '0' && c <= '9':
			num += string(c)
		default:
			u, ok := units[c]
			if timePart {
				u, ok = timeUnits[c]
			}
			n, err := strconv.Atoi(num)
			if !ok || err != nil {
				return 0, fmt.Errorf("%q isn't a duration", s)
			}
			d += time.Duration(n) * u
			num = ""
		}
	}
	if neg {
		d = -d
	}
	return d, nil
}

// icsRule takes an RRULE as ics writes it. A timed UNTIL is a UTC instant,
// so it becomes the local date it falls on.
func icsRule(v string, loc *time.Location) (string, error) {
	parts := strings.Split(strings.TrimSpace(v), ";")
	for i, part := range parts {
		k, val, _ := strings.Cut(part, "=")
		if strings.ToUpper(k) != "UNTIL" || !strings.Contains(val, "T") {
			continue
		}
		u, _, err := icsTimeOf(icsProp{Params: map[string]string{}}, val, loc)
		if err != nil {
			return "", fmt.Errorf("UNTIL=%s isn't a time", val)
		}
		parts[i] = "UNTIL=" + strings.ReplaceAll(u.date.String(), "-", "")
	}
	r, err := ParseRRule(strings.Join(parts, ";"))
	if err != nil {
		return "", err
	}
	return r.String(), nil
}

// icsCategory guesses a category from a title. partner is the words that mark
// the partner's shifts.
func icsCategory(title string, partner []string) string {
	low := strings.ToLower(title)
	words := strings.FieldsFunc(low, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' })
	if strings.Contains(low, "birthday") || strings.Contains(low, "bday") || strings.Contains(low, "b-day") {
		return "birthday"
	}
	for _, w := range partner {
		if w != "" && strings.Contains(low, w) {
			return "partner"
		}
	}
	if strings.Contains(low, "day off") || slices.ContainsFunc(words, func(w string) bool {
		return w == "vacation" || w == "pto" || w == "closed"
	}) || slices.Contains(words[:min(len(words), 3)], "off") {
		return "off"
	}
	return "event"
}

// icsPartnerWords is CRON_PARTNER_WORDS, the comma separated words that mark
// a title as one of the partner's shifts.
func icsPartnerWords() []string {
	var out []string
	for _, w := range strings.Split(os.Getenv("CRON_PARTNER_WORDS"), ",") {
		if w = strings.ToLower(strings.TrimSpace(w)); w != "" {
			out = append(out, w)
		}
	}
	return out
}

type icsFlag struct {
	Title string `json:"title"`
	Date  string `json:"date"`
	Why   string `json:"why"`
}

type icsItem struct {
	ev        Event
	overrides []Override
	past      bool
}

type icsParsed struct {
	items   []icsItem
	flags   []icsFlag
	skipped int
}

// icsUID is the event's UID, or one made from what it says when it has none,
// so importing the same file twice still lands on the same event.
func icsUID(c icsComp) string {
	if uid := c.text("UID"); uid != "" {
		return uid
	}
	start, _ := c.get("DTSTART")
	sum := sha256.Sum256([]byte(c.text("SUMMARY") + "\x00" + start.Value))
	return "ics-" + hex.EncodeToString(sum[:12])
}

// parseICS reads a file into events ready to save, with everything it couldn't
// represent flagged.
func parseICS(raw string, loc *time.Location, today Date, partner []string) (icsParsed, error) {
	var out icsParsed
	comps, err := icsEvents(raw)
	if err != nil {
		return out, err
	}
	index := map[string]int{}
	var instances []icsComp
	for _, c := range comps {
		if _, ok := c.get("RECURRENCE-ID"); ok {
			instances = append(instances, c)
			continue
		}
		title := c.text("SUMMARY")
		ev, ovs, notes, err := icsEvent(c, loc)
		for _, n := range notes {
			out.flags = append(out.flags, icsFlag{title, ev.Start.String(), n})
		}
		if err != nil {
			out.flags = append(out.flags, icsFlag{title, ev.Start.String(), err.Error()})
			out.skipped++
			continue
		}
		if strings.EqualFold(c.text("STATUS"), "CANCELLED") {
			out.skipped++
			continue
		}
		ev.Category = icsCategory(ev.Title, partner)
		it := icsItem{ev: ev, overrides: ovs, past: !icsAhead(ev, today)}
		if i, ok := index[ev.UID]; ok {
			out.flags = append(out.flags, icsFlag{ev.Title, ev.Start.String(), "its UID is in the file twice, so the last one was kept"})
			out.items[i] = it
			out.skipped++
			continue
		}
		index[ev.UID] = len(out.items)
		out.items = append(out.items, it)
	}
	for _, c := range instances {
		title := c.text("SUMMARY")
		i, ok := index[icsUID(c)]
		if !ok {
			out.flags = append(out.flags, icsFlag{title, "", "a changed instance of a series that isn't in the file"})
			continue
		}
		it := &out.items[i]
		o, why := icsInstance(c, it.ev, loc)
		if why != "" {
			out.flags = append(out.flags, icsFlag{title, o.Orig.String(), why})
		}
		if o.Orig.IsZero() {
			continue
		}
		it.overrides = slices.DeleteFunc(it.overrides, func(x Override) bool { return x.Orig == o.Orig })
		if !o.empty() {
			it.overrides = append(it.overrides, o)
		}
	}
	return out, nil
}

// icsAhead says whether any of the event's dates is today or later.
func icsAhead(ev Event, from Date) bool {
	for range ev.Dates(from.AddDays(-ev.span())) {
		return true
	}
	return false
}

// icsEvent builds an event from a VEVENT that isn't one changed instance.
// notes are flags for things it dropped but still imported.
func icsEvent(c icsComp, loc *time.Location) (Event, []Override, []string, error) {
	ev := Event{UID: icsUID(c), Title: c.text("SUMMARY"), Notes: c.text("DESCRIPTION"), TZ: zone}
	var notes []string
	if ev.Title == "" {
		ev.Title = "(no title)"
	}
	if where := c.text("LOCATION"); where != "" {
		ev.Notes = strings.TrimSpace("At " + where + "\n\n" + ev.Notes)
	}
	sp, ok := c.get("DTSTART")
	if !ok {
		return ev, nil, nil, errors.New("it has no DTSTART")
	}
	st, note, err := icsTimeOf(sp, sp.Value, loc)
	if err != nil {
		return ev, nil, nil, err
	}
	if note != "" {
		notes = append(notes, note)
	}
	ev.Start = st.date

	var end time.Time
	var endDate Date
	hasEnd := false
	if ep, ok := c.get("DTEND"); ok {
		en, _, err := icsTimeOf(ep, ep.Value, loc)
		if err != nil {
			return ev, nil, notes, err
		}
		end, endDate, hasEnd = en.t, en.date, true
	} else if dp, ok := c.get("DURATION"); ok {
		d, err := icsDuration(dp.Value)
		if err != nil {
			return ev, nil, notes, err
		}
		if st.hhmm == "" {
			endDate, hasEnd = st.date.AddDays(int(d/(24*time.Hour))), true
		} else {
			end, hasEnd = st.t.Add(d), true
			endDate = DateOf(end)
		}
	}

	if st.hhmm == "" {
		ev.AllDay = true
		if hasEnd {
			if last := endDate.AddDays(-1); last.After(st.date) {
				ev.End = last
			}
		}
	} else {
		ev.StartTime = st.hhmm
		if hasEnd {
			eh := end.Format("15:04")
			switch {
			case st.hhmm == "00:00" && eh == "00:00" && endDate.After(st.date):
				ev.AllDay, ev.StartTime = true, ""
				if last := endDate.AddDays(-1); last.After(st.date) {
					ev.End = last
				}
			case endDate == st.date:
				if eh != st.hhmm {
					ev.EndTime = eh
				}
			case endDate == st.date.AddDays(1) && eh < st.hhmm:
				ev.EndTime = eh
			case endDate.After(st.date):
				ev.End, ev.EndTime = endDate, eh
			}
		}
	}

	rules := c.all("RRULE")
	if len(rules) > 1 {
		return ev, nil, notes, errors.New("it has more than one RRULE")
	}
	if len(rules) == 1 {
		rr, err := icsRule(rules[0].Value, loc)
		if err != nil {
			return ev, nil, notes, fmt.Errorf("its repeat can't be kept: %v", err)
		}
		r, _ := ParseRRule(rr)
		if st.src != st.date && len(r.ByDay)+len(r.ByMonthDay)+len(r.ByMonth) > 0 {
			return ev, nil, notes, errors.New("its repeat names days in another zone, which land on different dates here")
		}
		ev.RRule = rr
		if !r.Has(ev.Start, ev.Start) {
			notes = append(notes, "its first date isn't one the repeat lands on, so that date was left off")
		}
	}
	if len(c.all("RDATE")) > 0 {
		notes = append(notes, "its extra dates (RDATE) were left off")
	}
	if err := ev.normalize(); err != nil {
		return ev, nil, notes, err
	}

	var ovs []Override
	exdates := 0
	for _, p := range c.all("EXDATE") {
		for v := range strings.SplitSeq(p.Value, ",") {
			if exdates++; exdates > icsMaxExdates {
				return ev, nil, notes, fmt.Errorf("it skips more than %d dates", icsMaxExdates)
			}
			x, _, err := icsTimeOf(p, v, loc)
			if err != nil {
				notes = append(notes, "an EXDATE didn't read: "+err.Error())
				continue
			}
			if ev.RRule != "" && ev.Lands(x.date) && !slices.ContainsFunc(ovs, func(o Override) bool { return o.Orig == x.date }) {
				ovs = append(ovs, Override{Orig: x.date, Cancelled: true})
			}
		}
	}
	return ev, ovs, notes, nil
}

// icsInstance turns a VEVENT with a RECURRENCE-ID into a skip or a move of
// one occurrence of ev. why is a flag, and a zero Orig means it was dropped.
func icsInstance(c icsComp, ev Event, loc *time.Location) (Override, string) {
	rp, _ := c.get("RECURRENCE-ID")
	rid, _, err := icsTimeOf(rp, rp.Value, loc)
	if err != nil {
		return Override{}, err.Error()
	}
	if ev.RRule == "" || !ev.Lands(rid.date) {
		return Override{Orig: rid.date}, "a changed instance on a date its series doesn't land on"
	}
	o := Override{Orig: rid.date}
	if strings.EqualFold(c.text("STATUS"), "CANCELLED") {
		o.Cancelled = true
		return o, ""
	}
	moved, _, _, err := icsEvent(c, loc)
	if err != nil {
		return Override{}, "a changed instance didn't read: " + err.Error()
	}
	why := ""
	if moved.Title != ev.Title {
		why = fmt.Sprintf("this one was renamed to %q, which can't be kept on one occurrence", moved.Title)
	}
	if moved.Start != rid.date {
		o.MovedDate = moved.Start
	}
	if !ev.AllDay && !moved.AllDay {
		if moved.StartTime != ev.StartTime {
			o.MovedStart = moved.StartTime
		}
		if moved.EndTime != ev.EndTime {
			o.MovedEnd = moved.EndTime
		}
	}
	return o, why
}

type icsRow struct {
	UID      string `json:"uid"`
	Title    string `json:"title"`
	Date     string `json:"date"`
	Category string `json:"category"`
	Action   string `json:"action"`
}

type icsReport struct {
	DryRun     bool           `json:"dry_run"`
	New        int            `json:"new"`
	Updated    int            `json:"updated"`
	Skipped    int            `json:"skipped"`
	Flagged    []icsFlag      `json:"flagged"`
	Categories map[string]int `json:"categories"`
	Group      string         `json:"group"`
	Rows       []icsRow       `json:"rows"`
}

type icsOpts struct {
	Dry   bool
	Group string
	// From leaves out events with no date on or after it.
	From  Date
	Retag map[string]string
}

func icsSameEvent(a, b Event) bool {
	return a.Title == b.Title && a.Notes == b.Notes && a.Start == b.Start && a.End == b.End && a.AllDay == b.AllDay &&
		a.StartTime == b.StartTime && a.EndTime == b.EndTime && a.RRule == b.RRule && a.TZ == b.TZ
}

func icsSameOverride(a, b Override) bool {
	return a.Cancelled == b.Cancelled && a.MovedDate == b.MovedDate && a.MovedStart == b.MovedStart && a.MovedEnd == b.MovedEnd
}

// icsPutOverrides writes skips and moves, leaving any done tick alone.
func icsPutOverrides(q querier, id int64, ovs []Override) error {
	for _, o := range ovs {
		if _, err := q.Exec(`INSERT INTO occurrences(event_id, orig_date, cancelled, moved_date, moved_start, moved_end)
		  VALUES(?,?,?,?,?,?) ON CONFLICT(event_id, orig_date) DO UPDATE SET cancelled=excluded.cancelled,
		  moved_date=excluded.moved_date, moved_start=excluded.moved_start, moved_end=excluded.moved_end`,
			id, o.Orig.String(), b2i(o.Cancelled), o.MovedDate.String(), o.MovedStart, o.MovedEnd); err != nil {
			return err
		}
	}
	return nil
}

func icsRecord(tx *sql.Tx, w Who, now time.Time, id int64, action string, before *snapshot) error {
	after, err := takeSnapshot(tx, id)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO changes(group_id, at, by, event_id, action, before_json, after_json) VALUES(?,?,?,?,?,?,?)`,
		w.Group, now.Unix(), w.By, id, action, before.json(), after.json())
	return err
}

// icsInsert adds an event inside a transaction someone else commits, with
// its change and its alerts planned. Alerts already past aren't fired now.
func (s *Store) icsInsert(tx *sql.Tx, ev Event, alerts []Alert, ovs []Override, w Who, now time.Time) (int64, error) {
	ev.ID, ev.CreatedBy, ev.UpdatedBy, ev.Created, ev.Updated, ev.Version = 0, w.By, w.By, now, now, 1
	id, err := insertEvent(tx, ev, 0)
	if err != nil {
		return 0, err
	}
	ev.ID = id
	if err := setAlerts(tx, id, alerts); err != nil {
		return 0, err
	}
	if err := icsPutOverrides(tx, id, ovs); err != nil {
		return 0, err
	}
	if err := icsRecord(tx, w, now, id, "create", nil); err != nil {
		return 0, err
	}
	return id, s.replan(tx, ev, now, false)
}

func icsAlertsFor(it icsItem) []Alert {
	if it.past {
		return []Alert{}
	}
	return defaultAlerts(it.ev)
}

// importICS upserts the parsed events by UID in one transaction, which a dry
// run rolls back. An event already here keeps its category and alerts.
func (s *Store) importICS(ctx context.Context, p icsParsed, opt icsOpts) (icsReport, error) {
	rep := icsReport{DryRun: opt.Dry, Group: opt.Group, Skipped: p.skipped, Flagged: p.flags,
		Categories: map[string]int{}, Rows: []icsRow{}}
	if rep.Flagged == nil {
		rep.Flagged = []icsFlag{}
	}
	w := Who{By: "import", Group: opt.Group}
	now := s.now()
	tx, err := s.db.Begin()
	if err != nil {
		return rep, err
	}
	defer tx.Rollback()
	for _, it := range p.items {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		ev := it.ev
		if !opt.From.IsZero() && !icsAhead(ev, opt.From) {
			rep.Skipped++
			continue
		}
		old, err := scanEvent(tx.QueryRow(`SELECT `+eventCols+` FROM events WHERE uid=?`, ev.UID))
		if errors.Is(err, sql.ErrNoRows) {
			if c, ok := opt.Retag[ev.UID]; ok && slices.Contains(Categories, c) {
				ev.Category = c
				it.ev = ev
			}
			rep.New++
			rep.Categories[ev.Category]++
			rep.Rows = append(rep.Rows, icsRow{ev.UID, ev.Title, ev.Start.String(), ev.Category, "new"})
			if !opt.Dry {
				if _, err := s.icsInsert(tx, ev, icsAlertsFor(it), it.overrides, w, now); err != nil {
					return rep, fmt.Errorf("%s: %w", ev.Title, err)
				}
			}
			continue
		}
		if err != nil {
			return rep, err
		}
		ev.ID, ev.Category = old.ID, old.Category
		have, err := queryOverrides(tx, `WHERE event_id=?`, old.ID)
		if err != nil {
			return rep, err
		}
		hm := overrideMap(have)
		same := icsSameEvent(ev, old) && !slices.ContainsFunc(it.overrides, func(o Override) bool {
			h, ok := hm[o.Orig]
			return !ok || !icsSameOverride(h, o)
		})
		if same {
			rep.Skipped++
			continue
		}
		rep.Updated++
		rep.Categories[ev.Category]++
		rep.Rows = append(rep.Rows, icsRow{ev.UID, ev.Title, ev.Start.String(), ev.Category, "updated"})
		if opt.Dry {
			continue
		}
		before, err := takeSnapshot(tx, old.ID)
		if err != nil {
			return rep, err
		}
		ev.UpdatedBy, ev.Updated = w.By, now
		if err := updateEventRow(tx, ev); err != nil {
			return rep, err
		}
		if _, err := tx.Exec(`UPDATE events SET version=version+1 WHERE id=?`, old.ID); err != nil {
			return rep, err
		}
		if checkAlerts(ev, before.Alerts) != nil {
			if err := setAlerts(tx, old.ID, icsAlertsFor(icsItem{ev: ev, past: it.past})); err != nil {
				return rep, err
			}
		}
		if err := icsPutOverrides(tx, old.ID, it.overrides); err != nil {
			return rep, err
		}
		if err := icsRecord(tx, w, now, old.ID, "update", before); err != nil {
			return rep, err
		}
		if err := s.replan(tx, ev, now, false); err != nil {
			return rep, err
		}
	}
	if opt.Dry {
		return rep, nil
	}
	return rep, tx.Commit()
}

// runImport is both import routes once they have the file.
func (s *site) runImport(w http.ResponseWriter, r *http.Request, raw []byte, dry bool, from, retag string) {
	opt := icsOpts{Dry: dry, Group: "import-" + time.Now().In(s.loc).Format("20060102-150405")}
	if from != "" {
		d, err := ParseDate(from)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		opt.From = d
	}
	if retag != "" {
		if err := json.Unmarshal([]byte(retag), &opt.Retag); err != nil {
			fail(w, http.StatusBadRequest, errors.New("retag is a JSON object of uid to category"))
			return
		}
	}
	today := DateOf(s.store.now().In(s.loc))
	p, err := parseICS(string(raw), s.loc, today, icsPartnerWords())
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	if len(p.items) == 0 && p.skipped == 0 {
		fail(w, http.StatusBadRequest, errors.New("there are no events in that file"))
		return
	}
	rep, err := s.store.importICS(r.Context(), p, opt)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if !dry && s.sched != nil {
		s.sched.Wake()
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *site) importUpload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// Room for the multipart framing around a file at the cap, and only a
	// little of it held in memory.
	r.Body = http.MaxBytesReader(w, r.Body, icsMaxBytes+64<<10)
	if err := r.ParseMultipartForm(256 << 10); err != nil {
		fail(w, http.StatusBadRequest, errors.New("send the file as multipart form field ics"))
		return
	}
	f, _, err := r.FormFile("ics")
	if err != nil {
		fail(w, http.StatusBadRequest, errors.New("send the file as multipart form field ics"))
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, icsMaxBytes+1))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if len(raw) > icsMaxBytes {
		fail(w, http.StatusRequestEntityTooLarge, errors.New("that file is over 2MB"))
		return
	}
	s.runImport(w, r, raw, r.FormValue("dry_run") == "1", r.FormValue("from"), r.FormValue("retag"))
}

func (s *site) apiImport(w http.ResponseWriter, r *http.Request, _ string) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, icsMaxBytes))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	q := r.URL.Query()
	s.runImport(w, r, raw, q.Get("dry_run") == "1", q.Get("from"), q.Get("retag"))
}
