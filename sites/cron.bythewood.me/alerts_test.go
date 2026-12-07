package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// alertSite is a test site whose store and scheduler share one fake clock.
func alertSite(t *testing.T, start time.Time) (*site, *fakePush, *time.Time) {
	t.Helper()
	s, push := newTestSite(t)
	clock := start
	s.store.now = func() time.Time { return clock }
	s.sched.now = func() time.Time { return clock }
	return s, push, &clock
}

func fireAll(s *site) {
	s.sched.fireDue(context.Background())
	s.sched.wg.Wait()
}

func alertsOf(t *testing.T, s *site, id int64) []Alert {
	t.Helper()
	alerts, err := s.store.Alerts(id)
	if err != nil {
		t.Fatal(err)
	}
	return alerts
}

func TestBirthdayAlertsFireOncePerOccurrence(t *testing.T) {
	s, push, clock := alertSite(t, at("2026-11-20 12:00"))
	ev := mustCreate(t, s.store, Event{Title: "Mom's birthday", Category: "birthday", Start: dt("1960-12-09"), RRule: "FREQ=YEARLY"}, nil)
	alerts := alertsOf(t, s, ev.ID)
	if !alerts[0].NextFire.Equal(at("2026-12-02 06:00")) || alerts[0].NextOcc != dt("2026-12-09") ||
		!alerts[1].NextFire.Equal(at("2026-12-09 06:00")) {
		t.Fatalf("planned %+v", alerts)
	}
	if got := s.store.Soonest(); !got.Equal(at("2026-12-02 06:00")) {
		t.Errorf("soonest %s", got)
	}

	*clock = at("2026-12-02 06:00")
	fireAll(s)
	fireAll(s)
	if push.count() != 1 || push.sent[0].Title != "Mom's birthday" || push.sent[0].Body != "In a week, Wed Dec 9" {
		t.Fatalf("sent %+v", push.sent)
	}
	if !strings.Contains(push.sent[0].Action(), "/snooze/") {
		t.Error("no snooze button")
	}
	alerts = alertsOf(t, s, ev.ID)
	if alerts[0].FiredOcc != dt("2026-12-09") || !alerts[0].NextFire.Equal(at("2027-12-02 06:00")) {
		t.Errorf("after firing %+v", alerts[0])
	}
	runs, _ := s.store.Runs(0, 10)
	if len(runs) != 1 || runs[0].EventID != ev.ID || runs[0].AlertID != alerts[0].ID || runs[0].JobID != 0 || runs[0].Kind != "alert" {
		t.Errorf("runs %+v", runs)
	}

	// Editing the event after a fire doesn't fire that occurrence again.
	*clock = at("2026-12-02 10:00")
	ev.Notes = "call them"
	if _, err := s.store.UpdateEvent(ev, ev.Version, nil, byClaude); err != nil {
		t.Fatal(err)
	}
	fireAll(s)
	*clock = at("2026-12-09 06:00")
	fireAll(s)
	if push.count() != 2 || push.sent[1].Body != "Today, all day\n\ncall them" {
		t.Errorf("sent %+v", push.sent)
	}
}

func TestSayWhen(t *testing.T) {
	now := at("2026-12-02 09:00")
	ev := Event{Title: "x"}
	timed := Event{Title: "x", StartTime: "19:00"}
	for _, c := range []struct {
		oc   Occurrence
		want string
	}{
		{ev.occurrence(dt("2026-12-02"), Override{}), "Today, all day"},
		{ev.occurrence(dt("2026-12-03"), Override{}), "Tomorrow, all day"},
		{timed.occurrence(dt("2026-12-03"), Override{}), "Tomorrow, 7:00p"},
		{timed.occurrence(dt("2026-12-02"), Override{MovedStart: "08:30"}), "Today, 8:30a"},
		{ev.occurrence(dt("2026-12-09"), Override{}), "In a week, Wed Dec 9"},
		{timed.occurrence(dt("2026-12-05"), Override{}), "In 3 days, Sat Dec 5, 7:00p"},
		{Event{End: dt("2026-12-06"), Start: dt("2026-12-04")}.occurrence(dt("2026-12-04"), Override{}), "In 2 days, Fri Dec 4, through Sun Dec 6"},
	} {
		if got := sayWhen(c.oc, now, ny); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestTimedAlertMinutesBefore(t *testing.T) {
	s, push, clock := alertSite(t, at("2026-12-01 10:00"))
	ev := mustCreate(t, s.store, Event{Title: "Dentist", Start: dt("2026-12-03"), StartTime: "15:00"}, nil)
	a := alertsOf(t, s, ev.ID)[0]
	if !a.NextFire.Equal(at("2026-12-03 14:00")) {
		t.Fatalf("next %s", a.NextFire)
	}
	*clock = at("2026-12-03 14:00")
	fireAll(s)
	if push.count() != 1 || push.sent[0].Body != "Today, 3:00p" {
		t.Fatalf("sent %+v", push.sent)
	}
	if a = alertsOf(t, s, ev.ID)[0]; !a.NextFire.IsZero() {
		t.Errorf("a one-off still has a next fire of %s", a.NextFire)
	}
}

// Wall times go through the clock changes as the wall reads them. A time the
// spring change skips lands an hour later, and a repeated fall hour fires on
// its first pass.
func TestAlertsAcrossClockChanges(t *testing.T) {
	s, _, _ := alertSite(t, at("2027-03-01 10:00"))
	spring := mustCreate(t, s.store, Event{Title: "Spring", Start: dt("2027-03-14")}, []Alert{{AtTime: "02:30", Enabled: true}})
	if a := alertsOf(t, s, spring.ID)[0]; !a.NextFire.Equal(time.Date(2027, 3, 14, 7, 30, 0, 0, time.UTC)) {
		t.Errorf("spring alert at %s, want 3:30 EDT", a.NextFire.In(ny))
	}
	early := mustCreate(t, s.store, Event{Title: "Early", Start: dt("2027-03-14"), StartTime: "03:30"}, []Alert{{MinutesBefore: 90, Enabled: true}})
	if a := alertsOf(t, s, early.ID)[0]; !a.NextFire.Equal(time.Date(2027, 3, 14, 6, 0, 0, 0, time.UTC)) {
		t.Errorf("90 minutes before 3:30 on the spring night is %s, want 1:00 EST", a.NextFire.In(ny))
	}
	fall := mustCreate(t, s.store, Event{Title: "Fall", Start: dt("2027-11-07")}, []Alert{{AtTime: "01:30", Enabled: true}})
	if a := alertsOf(t, s, fall.ID)[0]; !a.NextFire.Equal(time.Date(2027, 11, 7, 5, 30, 0, 0, time.UTC)) {
		t.Errorf("fall alert at %s, want the first 1:30, EDT", a.NextFire.In(ny))
	}
	shift := mustCreate(t, s.store, Event{Title: "Shift", Category: "partner", Start: dt("2027-11-06"), StartTime: "23:00", EndTime: "07:00"},
		[]Alert{{MinutesBefore: 60, Enabled: true}})
	if shift.EndTime != "07:00" || shift.End != (Date{}) {
		t.Errorf("the shift was stored as %+v", shift)
	}
	occs, _ := s.store.Occurrences(dt("2027-11-06"), dt("2027-11-06"))
	if len(occs) != 1 || !occs[0].NextDay || occs[0].EndTime != "07:00" {
		t.Errorf("shift %+v", occs)
	}
	if a := alertsOf(t, s, shift.ID)[0]; !a.NextFire.Equal(at("2027-11-06 22:00")) {
		t.Errorf("shift alert %s", a.NextFire)
	}
}

func TestAlertPastOnSaveFiresOnceNow(t *testing.T) {
	s, push, clock := alertSite(t, at("2026-12-01 10:00"))
	ev := mustCreate(t, s.store, Event{Title: "Party", Category: "holiday", Start: dt("2026-12-04")}, nil)
	if a := alertsOf(t, s, ev.ID)[0]; !a.NextFire.Equal(*clock) {
		t.Fatalf("an alert a week out on a party three days away is at %s", a.NextFire)
	}
	fireAll(s)
	fireAll(s)
	if push.count() != 1 || push.sent[0].Body != "In 3 days, Fri Dec 4" {
		t.Fatalf("sent %+v", push.sent)
	}

	// A daily series with a week's warning fires once on save, not for each
	// day inside the week.
	daily := mustCreate(t, s.store, Event{Title: "Daily", Start: dt("2026-12-02"), RRule: "FREQ=DAILY"}, []Alert{{DaysBefore: 7, AtTime: "09:00", Enabled: true}})
	fireAll(s)
	fireAll(s)
	if push.count() != 2 {
		t.Fatalf("pushed %d", push.count())
	}
	if a := alertsOf(t, s, daily.ID)[0]; !a.NextFire.Equal(at("2026-12-02 09:00")) || a.NextOcc != dt("2026-12-09") {
		t.Errorf("after the first, next is %s for %s", a.NextFire, a.NextOcc)
	}
	// Saving again doesn't fire the next day's alert early either.
	*clock = at("2026-12-01 11:00")
	if _, err := s.store.UpdateEvent(daily, daily.Version, nil, byClaude); err != nil {
		t.Fatal(err)
	}
	fireAll(s)
	if push.count() != 2 {
		t.Errorf("a save fired again, pushed %d", push.count())
	}

	// An occurrence already begun gets nothing.
	past := mustCreate(t, s.store, Event{Title: "Started", Start: dt("2026-12-01"), StartTime: "10:30"}, nil)
	if a := alertsOf(t, s, past.ID)[0]; a.NextFire.Equal(*clock) {
		t.Errorf("an event already begun is set to fire now")
	}
}

func TestAlertMissedWhileDown(t *testing.T) {
	s, push, clock := alertSite(t, at("2026-12-01 10:00"))
	mustCreate(t, s.store, Event{Title: "Late", Start: dt("2026-12-10")}, []Alert{{DaysBefore: 7, AtTime: "09:00", Enabled: true}})
	gone := mustCreate(t, s.store, Event{Title: "Gone", Start: dt("2026-12-20")}, []Alert{{DaysBefore: 18, AtTime: "09:00", Enabled: true}})
	// Down from before Dec 2 9:00 to Dec 3 11:00, so Late is two hours late
	// and fires, and Gone is past a day late and is missed.
	*clock = at("2026-12-03 11:00")
	fireAll(s)
	if push.count() != 1 || push.sent[0].Title != "Late" || !strings.HasSuffix(push.sent[0].Body, "(late by 2h0m)") {
		t.Fatalf("pushed %+v", push.sent)
	}
	runs, _ := s.store.FindRuns(RunFilter{Result: "missed", Limit: 10})
	if len(runs) != 1 || runs[0].EventID != gone.ID || runs[0].Name != "Gone" || !runs[0].At.Equal(at("2026-12-02 09:00")) {
		t.Errorf("missed runs %+v", runs)
	}
	if a := alertsOf(t, s, gone.ID)[0]; a.FiredOcc != dt("2026-12-20") || !a.NextFire.IsZero() {
		t.Errorf("the missed one wasn't put behind it: %+v", a)
	}
	fireAll(s)
	if push.count() != 1 {
		t.Errorf("fired again %+v", push.sent)
	}

	// A timed alert never fires once its event has begun, past the grace.
	vet := mustCreate(t, s.store, Event{Title: "Vet", Start: dt("2026-12-03"), StartTime: "14:00"}, nil)
	*clock = at("2026-12-03 14:16")
	fireAll(s)
	if push.count() != 1 {
		t.Errorf("fired after the start %+v", push.sent)
	}
	if a := alertsOf(t, s, vet.ID)[0]; a.FiredOcc != dt("2026-12-03") {
		t.Errorf("vet %+v", a)
	}
}

func TestCancelledDoneAndDeletedNeverFire(t *testing.T) {
	s, push, clock := alertSite(t, at("2026-12-01 10:00"))
	trash := mustCreate(t, s.store, Event{Title: "Trash", Category: "todo", Start: dt("2026-12-02"), RRule: "FREQ=WEEKLY"}, nil)
	if err := s.store.SetDone(trash.ID, dt("2026-12-02"), true, byClaude); err != nil {
		t.Fatal(err)
	}
	if a := alertsOf(t, s, trash.ID)[0]; a.NextOcc != dt("2026-12-09") {
		t.Errorf("done occurrence still planned: %+v", a)
	}
	party := mustCreate(t, s.store, Event{Title: "Party", Start: dt("2026-12-05"), RRule: "FREQ=WEEKLY"}, nil)
	if err := s.store.Skip(party.ID, dt("2026-12-05"), byClaude); err != nil {
		t.Fatal(err)
	}
	bye := mustCreate(t, s.store, Event{Title: "Bye", Start: dt("2026-12-03")}, nil)
	if err := s.store.DeleteEvent(bye.ID, byClaude); err != nil {
		t.Fatal(err)
	}
	*clock = at("2026-12-06 23:00")
	fireAll(s)
	if push.count() != 0 {
		t.Errorf("sent %+v", push.sent)
	}

	// Marked done after it was planned, but before it fired.
	*clock = at("2026-12-08 12:00")
	if a := alertsOf(t, s, trash.ID)[0]; !a.NextFire.Equal(at("2026-12-09 06:00")) {
		t.Fatalf("next %s", a.NextFire)
	}
	_, _ = s.store.db.Exec(`INSERT INTO occurrences(event_id, orig_date, done_at) VALUES(?,?,?)`, trash.ID, "2026-12-09", clock.Unix())
	*clock = at("2026-12-09 08:00")
	fireAll(s)
	if push.count() != 0 {
		t.Errorf("a done todo fired %+v", push.sent)
	}
}

func snoozeToken(t *testing.T, action string) string {
	t.Helper()
	i := strings.Index(action, "/snooze/")
	if i < 0 {
		t.Fatalf("no snooze in %q", action)
	}
	return action[i+len("/snooze/") : strings.Index(action, ", method")]
}

func TestAlertSnooze(t *testing.T) {
	s, push, clock := alertSite(t, at("2026-12-01 10:00"))
	ev := mustCreate(t, s.store, Event{Title: "Call", Start: dt("2026-12-01"), StartTime: "13:00", RRule: "FREQ=DAILY"}, nil)
	*clock = at("2026-12-01 12:00")
	fireAll(s)
	if push.count() != 1 {
		t.Fatalf("sent %+v", push.sent)
	}
	n, ok := s.store.TakeSnooze(snoozeToken(t, push.sent[0].Action()), *clock)
	if !ok || n.AlertID == 0 || n.Occ != dt("2026-12-01") {
		t.Fatalf("snooze %+v %v", n, ok)
	}
	j, err := s.sched.Snoozed(n)
	if err != nil || !j.NextRun.Equal(at("2026-12-01 13:00")) {
		t.Fatalf("%+v %v", j, err)
	}
	if jobs, _ := s.store.Jobs(); len(jobs) != 0 {
		t.Errorf("an alert's snooze made a job %+v", jobs)
	}
	if got := s.store.Soonest(); !got.Equal(at("2026-12-01 13:00")) {
		t.Errorf("soonest %s", got)
	}
	*clock = at("2026-12-01 13:00")
	fireAll(s)
	if push.count() != 2 || push.sent[1].Title != "Call" || push.sent[1].Body != "Today, 1:00p" {
		t.Fatalf("sent %+v", push.sent)
	}
	runs, _ := s.store.Runs(0, 10)
	if len(runs) != 2 || runs[0].AlertID == 0 {
		t.Errorf("runs %+v", runs)
	}

	// A snooze on something since cancelled stays quiet.
	n, _ = s.store.TakeSnooze(snoozeToken(t, push.sent[1].Action()), *clock)
	_, _ = s.sched.Snoozed(n)
	if err := s.store.Skip(ev.ID, dt("2026-12-01"), byClaude); err != nil {
		t.Fatal(err)
	}
	*clock = at("2026-12-01 14:00")
	fireAll(s)
	if push.count() != 2 {
		t.Errorf("a cancelled occurrence's snooze fired %+v", push.sent[2:])
	}

	// A snooze on a deleted event is refused.
	*clock = at("2026-12-02 12:00")
	fireAll(s)
	n, _ = s.store.TakeSnooze(snoozeToken(t, push.sent[len(push.sent)-1].Action()), *clock)
	_ = s.store.DeleteEvent(ev.ID, byClaude)
	if _, err := s.sched.Snoozed(n); err == nil {
		t.Error("snoozed an alert whose event is gone")
	}
}

func TestAlertRetriesADroppedPush(t *testing.T) {
	s, push, clock := alertSite(t, at("2026-12-01 10:00"))
	ev := mustCreate(t, s.store, Event{Title: "Vet", Start: dt("2026-12-01"), StartTime: "15:00"}, nil)
	push.err = errors.New("ntfy down")
	*clock = at("2026-12-01 14:00")
	fireAll(s)
	a := alertsOf(t, s, ev.ID)[0]
	if a.Failures != 1 || !a.NextFire.Equal(at("2026-12-01 14:05")) || !a.FiredOcc.IsZero() {
		t.Fatalf("after a drop %+v", a)
	}
	push.err = nil
	*clock = at("2026-12-01 14:05")
	fireAll(s)
	fireAll(s)
	a = alertsOf(t, s, ev.ID)[0]
	if push.count() != 1 || a.Failures != 0 || a.FiredOcc != dt("2026-12-01") {
		t.Errorf("pushed %d, alert %+v", push.count(), a)
	}
}

// Jobs and alerts share the loop, and a job's fire is untouched by alerts.
func TestJobsAndAlertsTogether(t *testing.T) {
	s, push, clock := alertSite(t, at("2026-12-01 08:00"))
	if _, err := s.store.Insert(Job{Name: "standup", Kind: "notify", Message: "m", Cron: "0 9 * * *", Enabled: true, NextRun: at("2026-12-01 09:30")}); err != nil {
		t.Fatal(err)
	}
	mustCreate(t, s.store, Event{Title: "Lunch", Start: dt("2026-12-01"), StartTime: "10:00"}, nil)
	if got := s.store.Soonest(); !got.Equal(at("2026-12-01 09:00")) {
		t.Errorf("soonest %s", got)
	}
	*clock = at("2026-12-01 09:30")
	fireAll(s)
	if push.count() != 2 {
		t.Errorf("sent %+v", push.sent)
	}
}

// A "when it starts" alert is due the second the event starts, so the loop
// always reaches it a little after that.
func TestAlertAtStartFires(t *testing.T) {
	s, push, clock := alertSite(t, at("2026-12-01 10:00"))
	ev := mustCreate(t, s.store, Event{Title: "Standup", Start: dt("2026-12-01"), StartTime: "15:00"}, []Alert{{MinutesBefore: 0, Enabled: true}})
	if a := alertsOf(t, s, ev.ID)[0]; !a.NextFire.Equal(at("2026-12-01 15:00")) {
		t.Fatalf("next %s", a.NextFire)
	}
	*clock = at("2026-12-01 15:00").Add(300 * time.Millisecond)
	fireAll(s)
	if push.count() != 1 || push.sent[0].Body != "Today, 3:00p" {
		t.Fatalf("sent %+v", push.sent)
	}
	if runs, _ := s.store.FindRuns(RunFilter{Result: "missed", Limit: 10}); len(runs) != 0 {
		t.Errorf("logged as missed %+v", runs)
	}

	// A dropped one is retried inside the grace, and not past it.
	late := mustCreate(t, s.store, Event{Title: "Call", Start: dt("2026-12-01"), StartTime: "16:00"}, []Alert{{MinutesBefore: 0, Enabled: true}})
	push.err = errors.New("ntfy down")
	*clock = at("2026-12-01 16:00").Add(400 * time.Millisecond)
	fireAll(s)
	if a := alertsOf(t, s, late.ID)[0]; a.Failures != 1 || !a.NextFire.Equal(clock.Add(retryEvery).Truncate(time.Second)) {
		t.Fatalf("after a drop %+v", a)
	}
	push.err = nil
	*clock = at("2026-12-01 16:05").Add(time.Second)
	fireAll(s)
	if push.count() != 2 || push.sent[1].Title != "Call" {
		t.Errorf("the retry didn't land %+v", push.sent)
	}
}

// A day alert later than a timed todo's start fires at the start.
func TestDayAlertClampsToStart(t *testing.T) {
	s, push, clock := alertSite(t, at("2026-12-01 04:00"))
	ev := mustCreate(t, s.store, Event{Title: "Pills", Category: "todo", Start: dt("2026-12-01"), StartTime: "05:30"}, nil)
	if a := alertsOf(t, s, ev.ID)[0]; !a.NextFire.Equal(at("2026-12-01 05:30")) || a.NextOcc != dt("2026-12-01") {
		t.Fatalf("planned %+v", a)
	}
	*clock = at("2026-12-01 05:30")
	fireAll(s)
	if push.count() != 1 {
		t.Errorf("sent %+v", push.sent)
	}
	if runs, _ := s.store.FindRuns(RunFilter{Result: "missed", Limit: 10}); len(runs) != 0 {
		t.Errorf("logged as missed %+v", runs)
	}
}

// An ntfy outage of a few hours delays an all-day alert, and it still lands.
func TestAlertRetriesThroughAnOutage(t *testing.T) {
	s, push, clock := alertSite(t, at("2026-12-01 08:00"))
	ev := mustCreate(t, s.store, Event{Title: "Trash day", Start: dt("2026-12-01")}, nil)
	push.err = errors.New("ntfy down")
	*clock = at("2026-12-01 09:00")
	for range 24 {
		fireAll(s)
		*clock = clock.Add(retryEvery)
	}
	if a := alertsOf(t, s, ev.ID)[0]; a.Failures != 24 || !a.FiredOcc.IsZero() {
		t.Fatalf("after two hours %+v", a)
	}
	push.err = nil
	fireAll(s)
	if push.count() != 1 {
		t.Fatalf("sent %+v", push.sent)
	}
	if a := alertsOf(t, s, ev.ID)[0]; a.Failures != 0 || a.FiredOcc != dt("2026-12-01") {
		t.Errorf("after landing %+v", a)
	}
}

// A retry write never undoes an edit made while the push was out.
func TestAlertRetryKeepsAnEdit(t *testing.T) {
	s, _, clock := alertSite(t, at("2026-12-01 08:00"))
	ev := mustCreate(t, s.store, Event{Title: "Vet", Start: dt("2026-12-03"), StartTime: "15:00"}, nil)
	a := alertsOf(t, s, ev.ID)[0]
	claim := a
	claim.FiredOcc = a.NextOcc
	claim.NextFire, claim.NextOcc = time.Time{}, Date{}
	if err := s.store.setAlertPlan(a.ID, claim.NextFire, claim.NextOcc, claim.FiredOcc, 0); err != nil {
		t.Fatal(err)
	}
	*clock = at("2026-12-01 09:00")
	ev.StartTime = "16:00"
	if _, err := s.store.UpdateEvent(ev, ev.Version, []Alert{{MinutesBefore: 30, Enabled: true}}, byClaude); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.store.retryAlert(claim, at("2026-12-01 09:05"), a.NextOcc, Date{}, 1); err != nil || ok {
		t.Errorf("retry wrote over an edit: %v %v", ok, err)
	}
}

func TestSnoozeRetriesADroppedPush(t *testing.T) {
	s, push, clock := alertSite(t, at("2026-12-01 10:00"))
	ev := mustCreate(t, s.store, Event{Title: "Call", Start: dt("2026-12-01"), StartTime: "13:00"}, []Alert{{MinutesBefore: 10, Enabled: true}})
	a := alertsOf(t, s, ev.ID)[0]
	if err := s.store.SnoozeAlert(a.ID, dt("2026-12-01"), at("2026-12-01 12:30")); err != nil {
		t.Fatal(err)
	}
	push.err = errors.New("ntfy down")
	*clock = at("2026-12-01 12:30")
	fireAll(s)
	if a = alertsOf(t, s, ev.ID)[0]; !a.SnoozeAt.Equal(at("2026-12-01 12:35")) || a.SnoozeOcc != dt("2026-12-01") {
		t.Fatalf("the dropped snooze wasn't put back %+v", a)
	}
	push.err = nil
	*clock = at("2026-12-01 12:35")
	fireAll(s)
	if push.count() != 1 || push.sent[0].Title != "Call" {
		t.Fatalf("sent %+v", push.sent)
	}
	if a = alertsOf(t, s, ev.ID)[0]; !a.SnoozeAt.IsZero() {
		t.Errorf("snooze still set %+v", a)
	}
}

func TestSoonestSkipsDisabledSnooze(t *testing.T) {
	s, _, _ := alertSite(t, at("2026-12-01 10:00"))
	ev := mustCreate(t, s.store, Event{Title: "Call", Start: dt("2026-12-01"), StartTime: "13:00"}, nil)
	a := alertsOf(t, s, ev.ID)[0]
	_ = s.store.SnoozeAlert(a.ID, dt("2026-12-01"), at("2026-12-01 09:00"))
	_, _ = s.store.db.Exec(`UPDATE alerts SET enabled=0, next_fire=0 WHERE id=?`, a.ID)
	if got := s.store.Soonest(); !got.IsZero() {
		t.Errorf("a disabled alert's snooze is soonest at %s", got)
	}
}
