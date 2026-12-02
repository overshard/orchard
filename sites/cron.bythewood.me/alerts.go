package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"cron.bythewood.me/ntfy"
)

// alertLate is the most an alert fires late after the box was down, and it
// never fires once its occurrence has begun.
const alertLate = 24 * time.Hour

// maxScan bounds how many done or skipped occurrences planning walks past.
const maxScan = 2000

// fireAt is when an alert goes off for an occurrence.
func (a Alert) fireAt(oc Occurrence, loc *time.Location) time.Time {
	if a.ByDay() {
		return oc.Date.AddDays(-a.DaysBefore).at(a.AtTime, loc)
	}
	return oc.startsAt(loc).Add(-time.Duration(a.MinutesBefore) * time.Minute)
}

// deadline is when an occurrence stops being ahead: a timed one when it
// starts, an all-day one when its first day ends.
func (oc Occurrence) deadline(loc *time.Location) time.Time {
	if oc.StartTime == "" {
		return oc.Date.AddDays(1).In(loc)
	}
	return oc.startsAt(loc)
}

// live says whether an occurrence should still be alerted for.
func (oc Occurrence) live(o Override) bool {
	return !o.Cancelled && !(oc.Event.Category == "todo" && oc.Done)
}

// planAlert picks the next occurrence an alert fires for and when, zero when
// none is left. With allowNow, the nearest occurrence still ahead fires now if
// its time passed, so a daily event with a week's warning fires once on save.
func planAlert(ev Event, a Alert, ov map[Date]Override, now time.Time, loc *time.Location, allowNow bool) (time.Time, Date) {
	if !a.Enabled {
		return time.Time{}, Date{}
	}
	today := DateOf(now.In(loc))
	var best time.Time
	var bestOcc Date
	consider := func(orig Date, first bool) bool {
		o := ov[orig]
		oc := ev.occurrence(orig, o)
		if !oc.live(o) || !now.Before(oc.deadline(loc)) {
			return false
		}
		if !a.FiredOcc.IsZero() && !orig.After(a.FiredOcc) {
			return true
		}
		f := a.fireAt(oc, loc)
		if !f.After(now) {
			if !allowNow || !first {
				return true
			}
			f = now
		}
		if best.IsZero() || f.Before(best) {
			best, bestOcc = f, orig
		}
		return true
	}
	first, n := true, 0
	for d := range ev.Dates(today.AddDays(-1 - ev.span())) {
		if n++; n > maxScan {
			break
		}
		if !consider(d, first) {
			continue
		}
		if !best.IsZero() {
			break
		}
		first = false
	}
	for orig, o := range ov {
		if !o.MovedDate.IsZero() && orig.Before(today.AddDays(-1-ev.span())) && ev.Lands(orig) {
			consider(orig, false)
		}
	}
	return best, bestOcc
}

// replan works out every alert of ev again, after a save or a fire.
func (s *Store) replan(q querier, ev Event, now time.Time, allowNow bool) error {
	alerts, err := queryAlerts(q, `WHERE event_id=?`, ev.ID)
	if err != nil {
		return err
	}
	list, err := queryOverrides(q, `WHERE event_id=?`, ev.ID)
	if err != nil {
		return err
	}
	ov := overrideMap(list)
	for _, a := range alerts {
		next, occ := planAlert(ev, a, ov, now, s.loc, allowNow)
		if _, err := q.Exec(`UPDATE alerts SET next_fire=?, next_occ=? WHERE id=?`, unix(next), occ.String(), a.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) dueAlerts(now time.Time) ([]Alert, error) {
	return queryAlerts(s.db, `WHERE enabled=1 AND (next_fire>0 AND next_fire<=? OR snooze_at>0 AND snooze_at<=?) ORDER BY next_fire`,
		now.Unix(), now.Unix())
}

// eventWithOverrides is an event and its overrides, for planning a fire.
func (s *Store) eventWithOverrides(id int64) (Event, map[Date]Override, error) {
	ev, err := getEvent(s.db, id)
	if err != nil {
		return ev, nil, err
	}
	list, err := queryOverrides(s.db, `WHERE event_id=?`, id)
	return ev, overrideMap(list), err
}

// setAlertPlan is the scheduler's write for an alert it fired or claimed.
func (s *Store) setAlertPlan(id int64, next time.Time, nextOcc, fired Date, failures int) error {
	_, err := s.db.Exec(`UPDATE alerts SET next_fire=?, next_occ=?, fired_occ=?, failures=? WHERE id=?`,
		unix(next), nextOcc.String(), fired.String(), failures, id)
	return err
}

// SnoozeAlert sets an alert to push again at at for occ. It holds one snooze,
// so pressing a second one moves it.
func (s *Store) SnoozeAlert(id int64, occ Date, at time.Time) error {
	r, err := s.db.Exec(`UPDATE alerts SET snooze_at=?, snooze_occ=? WHERE id=?`, unix(at), occ.String(), id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return errors.New("that event is gone")
	}
	return nil
}

func (s *Store) clearSnooze(id int64) error {
	_, err := s.db.Exec(`UPDATE alerts SET snooze_at=0, snooze_occ='' WHERE id=?`, id)
	return err
}

// fireAlerts is fireDue's half for events. Each alert is claimed before its
// push goes out, by moving fired_occ on, so no (alert, occurrence) fires twice.
func (s *Scheduler) fireAlerts(ctx context.Context, now time.Time) {
	alerts, err := s.store.dueAlerts(now)
	if err != nil {
		slog.Error("reading due alerts", "err", err)
		return
	}
	for _, a := range alerts {
		ev, ov, err := s.store.eventWithOverrides(a.EventID)
		if err != nil {
			slog.Error("reading an alert's event", "alert", a.ID, "err", err)
			continue
		}
		if !a.SnoozeAt.IsZero() && !a.SnoozeAt.After(now) {
			s.fireSnooze(ctx, ev, ov, a, now)
		}
		if a.NextFire.IsZero() || a.NextFire.After(now) {
			continue
		}
		occ := a.NextOcc
		claimed := a
		claimed.FiredOcc = occ
		next, nextOcc := planAlert(ev, claimed, ov, now, s.loc, false)
		if err := s.store.setAlertPlan(a.ID, next, nextOcc, occ, a.Failures); err != nil {
			slog.Error("claiming an alert", "event", ev.Title, "err", err)
			continue
		}
		o := ov[occ]
		oc := ev.occurrence(occ, o)
		if !ev.Lands(occ) || !oc.live(o) {
			continue
		}
		if now.After(oc.deadline(s.loc)) || now.After(a.NextFire.Add(alertLate)) {
			if _, err := s.store.AddRun(Run{Name: ev.Title, Kind: "alert", At: a.NextFire, Err: "missed while down",
				Missed: "down", EventID: ev.ID, AlertID: a.ID}); err != nil {
				slog.Error("writing a missed run", "event", ev.Title, "err", err)
			}
			slog.Warn("skipped a missed alert", "event", ev.Title, "occ", occ.String())
			continue
		}
		s.sem <- struct{}{}
		s.wg.Go(func() {
			defer func() { <-s.sem }()
			run := s.pushAlert(ctx, ev, a, oc, now.Sub(a.NextFire))
			s.settleAlert(ev, a, oc, run)
		})
	}
}

// settleAlert retries a push that never landed while its occurrence is still
// ahead, putting fired_occ back so the retry isn't taken as a second fire.
func (s *Scheduler) settleAlert(ev Event, a Alert, oc Occurrence, run Run) {
	defer s.Wake()
	if !run.dropped {
		if a.Failures > 0 {
			_, _ = s.store.db.Exec(`UPDATE alerts SET failures=0 WHERE id=?`, a.ID)
		}
		return
	}
	retry := s.now().Add(retryEvery)
	if a.Failures+1 < maxRetries && retry.Before(oc.deadline(s.loc)) {
		_ = s.store.setAlertPlan(a.ID, retry, oc.Orig, a.FiredOcc, a.Failures+1)
		return
	}
	slog.Error("gave up on an alert", "event", ev.Title, "err", run.Err)
	_ = s.store.MarkRun(run.ID, "dropped", fmt.Sprintf("dropped after %d tries: %s", a.Failures+1, run.Err))
}

// fireSnooze sends a snoozed alert again, unless its occurrence was since
// done, skipped or taken off the calendar.
func (s *Scheduler) fireSnooze(ctx context.Context, ev Event, ov map[Date]Override, a Alert, now time.Time) {
	if err := s.store.clearSnooze(a.ID); err != nil {
		slog.Error("claiming a snooze", "event", ev.Title, "err", err)
		return
	}
	o := ov[a.SnoozeOcc]
	oc := ev.occurrence(a.SnoozeOcc, o)
	if !ev.Lands(a.SnoozeOcc) || !oc.live(o) {
		return
	}
	s.sem <- struct{}{}
	s.wg.Go(func() {
		defer func() { <-s.sem }()
		s.pushAlert(ctx, ev, a, oc, now.Sub(a.SnoozeAt))
	})
}

// pushAlert sends one alert's push and writes its run.
func (s *Scheduler) pushAlert(ctx context.Context, ev Event, a Alert, oc Occurrence, late time.Duration) Run {
	start := s.now()
	body := sayWhen(oc, start, s.loc)
	if ev.Notes != "" {
		body += "\n\n" + ev.Notes
	}
	if late > lateAfter {
		body += fmt.Sprintf("\n\n(late by %s)", roundLate(late))
	}
	run := Run{Name: ev.Title, Kind: "alert", At: start, Title: ev.Title, Body: body, EventID: ev.ID, AlertID: a.ID}
	m := ntfy.Message{Title: ev.Title, Body: body, Priority: "default", Tags: "date"}
	if tok, err := s.store.AddSnooze(Snooze{Name: ev.Title, Title: ev.Title, Body: body, Priority: "default",
		AlertID: a.ID, Occ: oc.Orig}, start); err == nil {
		m.Buttons = []string{"http, Snooze 1h, " + s.base + "/snooze/" + tok + ", method=POST, clear=true"}
	}
	if err := s.publish(ctx, m); err != nil {
		run.Err, run.dropped = err.Error(), true
	} else {
		run.OK, run.Pushed = true, true
	}
	return s.record(run, start)
}

// sayWhen is the push's body line, like "Tomorrow, 7:00p", "In a week, Wed
// Dec 9" or "Today, all day".
func sayWhen(oc Occurrence, now time.Time, loc *time.Location) string {
	days := oc.Date.Sub(DateOf(now.In(loc)))
	date := oc.Date.utc().Format("Mon Jan 2")
	var lead string
	switch {
	case days == 0:
		lead = "Today"
	case days == 1:
		lead = "Tomorrow"
	case days == -1:
		lead = "Yesterday, " + date
	case days < 0:
		lead = fmt.Sprintf("%d days ago, %s", -days, date)
	case days == 7:
		lead = "In a week, " + date
	case days == 14:
		lead = "In two weeks, " + date
	default:
		lead = fmt.Sprintf("In %d days, %s", days, date)
	}
	if oc.StartTime == "" {
		if oc.End.After(oc.Date) {
			return lead + ", through " + oc.End.utc().Format("Mon Jan 2")
		}
		if days >= 2 {
			return lead
		}
		return lead + ", all day"
	}
	return lead + ", " + shortHHMM(oc.StartTime)
}

// snoozeAlert is Snoozed for an alert's button. It sets the alert itself to
// fire again, so the snooze never shows up as a job.
func (s *Scheduler) snoozeAlert(n Snooze) (Job, error) {
	at := s.now().Add(snoozeFor).Truncate(time.Minute)
	if err := s.store.SnoozeAlert(n.AlertID, n.Occ, at); err != nil {
		return Job{}, err
	}
	s.Wake()
	return Job{Name: n.Name, Title: n.Title, NextRun: at, At: at}, nil
}
