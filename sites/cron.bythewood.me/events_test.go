package main

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func newTestStore(t *testing.T, now time.Time) *Store {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	store.now = func() time.Time { return now }
	return store
}

var byClaude = Who{By: "claude"}

func mustCreate(t *testing.T, s *Store, ev Event, alerts []Alert) Event {
	t.Helper()
	got, err := s.CreateEvent(ev, alerts, byClaude)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestEventDefaultAlerts(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	type spec struct {
		days int
		at   string
		mins int
	}
	cases := []struct {
		ev   Event
		want []spec
	}{
		{Event{Title: "Christmas", Category: "holiday", Start: dt("2026-12-25"), RRule: "FREQ=YEARLY"}, []spec{{7, "09:00", 0}}},
		{Event{Title: "Mom", Category: "birthday", Start: dt("1960-03-03"), RRule: "FREQ=YEARLY"}, []spec{{7, "09:00", 0}, {0, "09:00", 0}}},
		{Event{Title: "Taxes", Category: "todo", Start: dt("2027-04-15")}, []spec{{0, "08:00", 0}}},
		{Event{Title: "Off", Category: "off", Start: dt("2026-12-24")}, []spec{{1, "18:00", 0}}},
		{Event{Title: "Shift", Category: "partner", Start: dt("2026-12-05"), StartTime: "23:00", EndTime: "07:00"}, nil},
		{Event{Title: "Dentist", Start: dt("2026-12-09"), StartTime: "15:00"}, []spec{{0, "", 60}}},
		{Event{Title: "Fair", Start: dt("2026-12-09"), End: dt("2026-12-11")}, []spec{{0, "09:00", 0}}},
	}
	for _, c := range cases {
		ev := mustCreate(t, s, c.ev, nil)
		alerts, _ := s.Alerts(ev.ID)
		var got []spec
		for _, a := range alerts {
			got = append(got, spec{a.DaysBefore, a.AtTime, a.MinutesBefore})
		}
		if len(got) != len(c.want) {
			t.Errorf("%s got alerts %v, want %v", ev.Title, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s got alerts %v, want %v", ev.Title, got, c.want)
			}
		}
	}
	ev := mustCreate(t, s, Event{Title: "Quiet", Category: "holiday", Start: dt("2026-12-31")}, []Alert{})
	if alerts, _ := s.Alerts(ev.ID); len(alerts) != 0 {
		t.Errorf("an empty list still got %v", alerts)
	}
}

func TestEventRejects(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	for _, c := range []struct {
		ev     Event
		alerts []Alert
	}{
		{Event{Start: dt("2026-12-01")}, nil},
		{Event{Title: "x"}, nil},
		{Event{Title: "x", Start: dt("2026-12-01"), Category: "chore"}, nil},
		{Event{Title: "x", Start: dt("2026-12-02"), End: dt("2026-12-01")}, nil},
		{Event{Title: "x", Start: dt("2026-12-01"), StartTime: "25:00"}, nil},
		{Event{Title: "x", Start: dt("2026-12-01"), AllDay: true, StartTime: "09:00"}, nil},
		{Event{Title: "x", Start: dt("2026-12-01"), RRule: "FREQ=MONTHLY;BYSETPOS=1"}, nil},
		{Event{Title: "x", Start: dt("2026-12-01")}, []Alert{{MinutesBefore: 30, Enabled: true}}},
		{Event{Title: "x", Start: dt("2026-12-01")}, []Alert{{DaysBefore: 1, AtTime: "9am", Enabled: true}}},
	} {
		if _, err := s.CreateEvent(c.ev, c.alerts, byClaude); err == nil {
			t.Errorf("%+v %+v saved", c.ev, c.alerts)
		}
	}
}

func TestEventUpsertAndVersion(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	ev := Event{UID: "abc", Title: "Dentist", Start: dt("2026-12-09"), StartTime: "15:00"}
	first, created, err := s.UpsertEvent(ev, nil, byClaude)
	if err != nil || !created || first.Version != 1 {
		t.Fatalf("%+v %v %v", first, created, err)
	}
	ev.Title = "Dentist, Dr Lee"
	second, created, err := s.UpsertEvent(ev, nil, Who{By: "import"})
	if err != nil || created || second.ID != first.ID || second.Version != 2 || second.UpdatedBy != "import" {
		t.Fatalf("%+v %v %v", second, created, err)
	}
	if _, err := s.CreateEvent(ev, nil, byClaude); !errors.Is(err, ErrUIDTaken) {
		t.Errorf("a second create with the uid gave %v", err)
	}
	if alerts, _ := s.Alerts(first.ID); len(alerts) != 1 {
		t.Errorf("an upsert with nil alerts left %v", alerts)
	}

	second.Title = "stale"
	if _, err := s.UpdateEvent(second, 1, nil, byClaude); !errors.Is(err, ErrVersion) {
		t.Errorf("an update at an old version gave %v", err)
	}
	second.Title = "fresh"
	got, err := s.UpdateEvent(second, 2, []Alert{{MinutesBefore: 15, Enabled: true}}, byClaude)
	if err != nil || got.Title != "fresh" || got.Version != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	if alerts, _ := s.Alerts(got.ID); len(alerts) != 1 || alerts[0].MinutesBefore != 15 {
		t.Errorf("alerts %+v", alerts)
	}
}

func TestEventDeleteAndUndo(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	ev := mustCreate(t, s, Event{Title: "Trash", Start: dt("2026-12-01"), RRule: "FREQ=WEEKLY", Category: "todo"}, nil)
	if err := s.Skip(ev.ID, dt("2026-12-08"), byClaude); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteEvent(ev.ID, Who{By: "you"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Event(ev.ID); err == nil {
		t.Fatal("still there after delete")
	}
	changes, _ := s.Changes(10)
	if len(changes) != 3 || changes[0].Action != "delete" || changes[0].By != "you" || changes[0].Before == nil ||
		len(changes[0].Before.Alerts) != 1 || len(changes[0].Before.Occurrences) != 1 {
		t.Fatalf("changes %+v", changes)
	}
	if err := s.Undo(changes[0].ID, byClaude); err != nil {
		t.Fatal(err)
	}
	back, err := s.Event(ev.ID)
	if err != nil || back.Title != "Trash" {
		t.Fatalf("%+v %v", back, err)
	}
	alerts, _ := s.Alerts(ev.ID)
	ov, _ := s.Overrides(ev.ID)
	if len(alerts) != 1 || len(ov) != 1 || !ov[0].Cancelled || alerts[0].NextFire.IsZero() {
		t.Errorf("alerts %+v overrides %+v", alerts, ov)
	}
	// Undoing the delete again can't work, it's already back.
	if err := s.Undo(changes[0].ID, byClaude); err == nil {
		t.Error("undid a delete twice")
	}

	// An undo refuses once the event moved on since.
	upd, _ := s.UpdateEvent(Event{ID: ev.ID, Title: "Bins", Start: back.Start, RRule: back.RRule, Category: "todo"}, back.Version, nil, byClaude)
	changes, _ = s.Changes(1)
	if _, err := s.UpdateEvent(Event{ID: ev.ID, Title: "Bins out", Start: back.Start, RRule: back.RRule, Category: "todo"}, upd.Version, nil, byClaude); err != nil {
		t.Fatal(err)
	}
	if err := s.Undo(changes[0].ID, byClaude); !errors.Is(err, ErrVersion) {
		t.Errorf("an undo under a newer edit gave %v", err)
	}
	latest, _ := s.Changes(1)
	if err := s.Undo(latest[0].ID, byClaude); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Event(ev.ID); got.Title != "Bins" {
		t.Errorf("undo left %q", got.Title)
	}
}

func TestUndoGroup(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	w := Who{By: "import", Group: "batch-1"}
	a, _ := s.CreateEvent(Event{Title: "Shift", Category: "partner", Start: dt("2026-12-05"), StartTime: "23:00", EndTime: "07:00"}, nil, w)
	b, _ := s.CreateEvent(Event{Title: "Shift", Category: "partner", Start: dt("2026-12-06"), StartTime: "23:00", EndTime: "07:00"}, nil, w)
	if _, err := s.UpdateEvent(Event{ID: a.ID, Title: "Long shift", Category: "partner", Start: a.Start, StartTime: "18:00", EndTime: "07:00"}, 1, nil, w); err != nil {
		t.Fatal(err)
	}
	other := mustCreate(t, s, Event{Title: "Keep", Start: dt("2026-12-07")}, nil)
	if err := s.UndoGroup("batch-1", Who{By: "you"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{a.ID, b.ID} {
		if _, err := s.Event(id); err == nil {
			t.Errorf("event %d survived its group's undo", id)
		}
	}
	if _, err := s.Event(other.ID); err != nil {
		t.Error("an event outside the group went too")
	}
}

func TestOccurrenceOverrides(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	ev := mustCreate(t, s, Event{Title: "Pills", Category: "todo", Start: dt("2026-12-01"), RRule: "FREQ=DAILY"}, nil)
	if err := s.Skip(ev.ID, dt("2026-12-02"), byClaude); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDone(ev.ID, dt("2026-12-03"), true, byClaude); err != nil {
		t.Fatal(err)
	}
	if err := s.Move(ev.ID, dt("2026-12-04"), dt("2026-12-20"), "", "", byClaude); err != nil {
		t.Fatal(err)
	}
	if err := s.Skip(ev.ID, dt("2026-11-30"), byClaude); !errors.Is(err, ErrNotOcc) {
		t.Errorf("skipping a day before the start gave %v", err)
	}
	occs, err := s.Occurrences(dt("2026-12-01"), dt("2026-12-05"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, oc := range occs {
		got = append(got, oc.Date.String())
		if oc.Date == dt("2026-12-03") && !oc.Done {
			t.Error("the 3rd isn't done")
		}
	}
	if want := []string{"2026-12-01", "2026-12-03", "2026-12-05"}; len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("got %v, want %v", got, want)
	}
	// A move far off the window still shows on the day it went to.
	occs, _ = s.Occurrences(dt("2026-12-20"), dt("2026-12-20"))
	moved := 0
	for _, oc := range occs {
		if oc.Moved && oc.Orig == dt("2026-12-04") {
			moved++
		}
	}
	if len(occs) != 2 || moved != 1 {
		t.Errorf("the 20th holds %+v", occs)
	}
	if err := s.PutBack(ev.ID, dt("2026-12-02"), byClaude); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDone(ev.ID, dt("2026-12-03"), false, byClaude); err != nil {
		t.Fatal(err)
	}
	if err := s.Move(ev.ID, dt("2026-12-04"), dt("2026-12-04"), "", "", byClaude); err != nil {
		t.Fatal(err)
	}
	if ov, _ := s.Overrides(ev.ID); len(ov) != 0 {
		t.Errorf("overrides left after putting everything back: %+v", ov)
	}
	got2, _ := s.Event(ev.ID)
	if got2.Version != 7 {
		t.Errorf("version %d after six occurrence writes", got2.Version)
	}

	other := mustCreate(t, s, Event{Title: "Party", Start: dt("2026-12-12")}, nil)
	if err := s.SetDone(other.ID, dt("2026-12-12"), true, byClaude); err == nil {
		t.Error("marked a plain event done")
	}
}

func TestOccurrencesSpansAndTimes(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	mustCreate(t, s, Event{Title: "Trip", Start: dt("2026-11-29"), End: dt("2026-12-02")}, nil)
	mustCreate(t, s, Event{Title: "Shift", Category: "partner", Start: dt("2026-12-01"), StartTime: "23:00", EndTime: "07:00",
		RRule: "FREQ=WEEKLY;BYDAY=TU,FR"}, nil)
	mustCreate(t, s, Event{Title: "Old", Start: dt("2010-12-03"), RRule: "FREQ=YEARLY"}, nil)
	occs, err := s.Occurrences(dt("2026-12-01"), dt("2026-12-04"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"2026-11-29 Trip", "2026-12-01 Shift", "2026-12-03 Old", "2026-12-04 Shift"}
	if len(occs) != len(want) {
		t.Fatalf("got %d occurrences: %+v", len(occs), occs)
	}
	for i, oc := range occs {
		if got := oc.Date.String() + " " + oc.Event.Title; got != want[i] {
			t.Errorf("%d: %s, want %s", i, got, want[i])
		}
	}
	if occs[0].End != dt("2026-12-02") || !occs[1].NextDay || occs[1].EndTime != "07:00" {
		t.Errorf("trip %+v shift %+v", occs[0], occs[1])
	}
}

func TestSearch(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	mustCreate(t, s, Event{Title: "Mom", Category: "birthday", Start: dt("1960-12-10"), RRule: "FREQ=YEARLY"}, nil)
	mustCreate(t, s, Event{Title: "Dinner", Notes: "for mom's birthday", Start: dt("2026-12-10"), StartTime: "18:30"}, nil)
	mustCreate(t, s, Event{Title: "100% done", Start: dt("2026-12-11")}, nil)
	got, _ := s.Search("mom", dt("2026-12-01"), dt("2026-12-31"), "")
	if len(got) != 2 {
		t.Errorf("mom found %+v", got)
	}
	got, _ = s.Search("mom", dt("2026-12-01"), dt("2026-12-31"), "birthday")
	if len(got) != 1 || got[0].Date != dt("2026-12-10") {
		t.Errorf("mom's birthday found %+v", got)
	}
	got, _ = s.Search("0%", dt("2026-12-01"), dt("2026-12-31"), "")
	if len(got) != 1 {
		t.Errorf("a percent sign matched %+v", got)
	}
}

func TestOpenOverdue(t *testing.T) {
	today := dt("2026-12-10")
	s := newTestStore(t, at("2026-12-10 10:00"))
	daily := mustCreate(t, s, Event{Title: "Stretch", Category: "todo", Start: dt("2026-12-01"), RRule: "FREQ=DAILY"}, nil)
	for _, day := range []string{"2026-12-01", "2026-12-02"} {
		if err := s.SetDone(daily.ID, dt(day), true, byClaude); err != nil {
			t.Fatal(err)
		}
	}
	done := mustCreate(t, s, Event{Title: "Call bank", Category: "todo", Start: dt("2026-12-05")}, nil)
	_ = s.SetDone(done.ID, dt("2026-12-05"), true, byClaude)
	mustCreate(t, s, Event{Title: "Ancient", Category: "todo", Start: dt("2026-09-01")}, nil)
	mustCreate(t, s, Event{Title: "Today", Category: "todo", Start: today}, nil)
	moved := mustCreate(t, s, Event{Title: "Moved up", Category: "todo", Start: dt("2026-12-03")}, nil)
	_ = s.Move(moved.ID, dt("2026-12-03"), today, "", "", byClaude)
	open := mustCreate(t, s, Event{Title: "Renew tags", Category: "todo", Start: dt("2026-11-20")}, nil)

	got, err := s.OpenOverdue(today)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Event.ID != open.ID || got[1].Event.ID != daily.ID || got[1].Date != dt("2026-12-03") {
		t.Errorf("overdue %+v", got)
	}
}

func TestUndatedTodo(t *testing.T) {
	now := at("2026-12-01 10:00")
	s := newTestStore(t, now)
	if _, err := s.CreateEvent(Event{Title: "Lunch"}, nil, byClaude); err == nil {
		t.Error("an event with no date was taken")
	}
	if _, err := s.CreateEvent(Event{Title: "Water", Category: "todo", RRule: "FREQ=DAILY"}, nil, byClaude); err == nil {
		t.Error("an undated todo that repeats was taken")
	}
	milk := mustCreate(t, s, Event{Title: "Buy milk", Category: "todo"}, nil)
	bread := mustCreate(t, s, Event{Title: "Buy bread", Category: "todo"}, []Alert{{DaysBefore: 1, AtTime: "09:00", Enabled: true}})
	for _, ev := range []Event{milk, bread} {
		if a, _ := s.Alerts(ev.ID); len(a) != 0 || !ev.Undated() {
			t.Errorf("%s alerts %+v", ev.Title, a)
		}
	}
	if occs, _ := s.Occurrences(dt("2000-01-01"), dt("2040-01-01")); len(occs) != 0 {
		t.Errorf("undated todos on the calendar %+v", occs)
	}
	if due, _ := s.dueAlerts(now.Add(400 * 24 * time.Hour)); len(due) != 0 {
		t.Errorf("an undated todo would fire %+v", due)
	}
	if err := s.Skip(milk.ID, Date{}, byClaude); !errors.Is(err, ErrNotOcc) {
		t.Errorf("skip on an undated todo %v", err)
	}

	u, _ := s.Undated()
	if len(u) != 2 || u[0].Event.Title != "Buy milk" || u[1].Event.Title != "Buy bread" {
		t.Fatalf("undated %+v", u)
	}
	if err := s.SetDone(milk.ID, Date{}, true, byClaude); err != nil {
		t.Fatal(err)
	}
	u, _ = s.Undated()
	if len(u) != 2 || u[0].Event.Title != "Buy bread" || !u[1].Done || !u[1].DoneAt.Equal(now) {
		t.Fatalf("after done %+v", u)
	}
	cs, _ := s.Changes(1)
	if cs[0].Action != "done" {
		t.Errorf("change %+v", cs[0])
	}
	if err := s.Undo(cs[0].ID, byClaude); err != nil {
		t.Fatal(err)
	}
	if u, _ = s.Undated(); u[0].Done || u[1].Done {
		t.Errorf("undo left it done %+v", u)
	}
	_ = s.SetDone(milk.ID, Date{}, true, byClaude)
	s.now = func() time.Time { return now.Add(8 * 24 * time.Hour) }
	if u, _ = s.Undated(); len(u) != 1 || u[0].Event.Title != "Buy bread" {
		t.Errorf("a week later %+v", u)
	}

	bread.Start = dt("2026-12-20")
	got, err := s.UpdateEvent(bread, bread.Version, nil, byClaude)
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Alerts(got.ID); len(a) != 1 || a[0].AtTime != "08:00" || a[0].NextFire.IsZero() {
		t.Errorf("a dated todo's alerts %+v", a)
	}
	if occs, _ := s.Occurrences(dt("2026-12-01"), dt("2026-12-31")); len(occs) != 1 || occs[0].Event.ID != bread.ID {
		t.Errorf("dated todo occurrences %+v", occs)
	}
	if u, _ = s.Undated(); len(u) != 0 {
		t.Errorf("still undated %+v", u)
	}
	got.Start = Date{}
	if got, err = s.UpdateEvent(got, got.Version, nil, byClaude); err != nil || !got.Undated() {
		t.Fatal(err)
	}
	if a, _ := s.Alerts(got.ID); len(a) != 0 {
		t.Errorf("taking its date left alerts %+v", a)
	}
}

// An occurrence action keeps only the row it touched, and undoing it puts that
// row back without touching the others.
func TestOccurrenceChangeIsSmall(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	ev := mustCreate(t, s, Event{Title: "Pills", Category: "todo", Start: dt("2026-11-01"), RRule: "FREQ=DAILY"}, nil)
	for d := dt("2026-11-01"); d.Before(dt("2026-11-30")); d = d.AddDays(1) {
		if err := s.SetDone(ev.ID, d, true, byClaude); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetDone(ev.ID, dt("2026-11-30"), true, byClaude); err != nil {
		t.Fatal(err)
	}
	c, _ := s.Changes(1)
	if len(c[0].Before.Occurrences) != 0 || len(c[0].After.Occurrences) != 1 || c[0].After.OccOnly == nil {
		t.Fatalf("the change kept %d and %d rows", len(c[0].Before.Occurrences), len(c[0].After.Occurrences))
	}
	if err := s.Undo(c[0].ID, byClaude); err != nil {
		t.Fatal(err)
	}
	ov, _ := s.Overrides(ev.ID)
	if len(ov) != 29 || ov[len(ov)-1].Orig != dt("2026-11-29") {
		t.Errorf("after the undo %d rows are left", len(ov))
	}
	// Undoing the undo puts the one row back.
	c, _ = s.Changes(1)
	if err := s.Undo(c[0].ID, byClaude); err != nil {
		t.Fatal(err)
	}
	if ov, _ = s.Overrides(ev.ID); len(ov) != 30 {
		t.Errorf("after redoing %d rows", len(ov))
	}
}

func TestPruneDropsOldChanges(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	mustCreate(t, s, Event{Title: "Old", Start: dt("2026-12-05")}, nil)
	s.Prune(at("2027-03-15 10:00"))
	if c, _ := s.Changes(10); len(c) != 0 {
		t.Errorf("a change past 90 days survived %+v", c)
	}
}

// Undoing an alert edit never fires an occurrence the edited alerts already
// pushed for.
func TestUndoAlertEditKeepsFired(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	ev := mustCreate(t, s, Event{Title: "Gym", Start: dt("2026-12-01"), RRule: "FREQ=DAILY"}, []Alert{{AtTime: "08:00", Enabled: true}})
	ev, err := s.UpdateEvent(ev, ev.Version, []Alert{{AtTime: "11:00", Enabled: true}}, byClaude)
	if err != nil {
		t.Fatal(err)
	}
	edit, _ := s.Changes(1)
	a := mustAlerts(t, s, ev.ID)[0]
	_ = s.setAlertPlan(a.ID, at("2026-12-02 11:00"), dt("2026-12-02"), dt("2026-12-01"), 0)
	if err := s.Undo(edit[0].ID, byClaude); err != nil {
		t.Fatal(err)
	}
	got := mustAlerts(t, s, ev.ID)
	if len(got) != 1 || got[0].AtTime != "08:00" || got[0].FiredOcc != dt("2026-12-01") || got[0].NextOcc != dt("2026-12-02") {
		t.Errorf("restored %+v", got)
	}
}

func mustAlerts(t *testing.T, s *Store, id int64) []Alert {
	t.Helper()
	a, err := s.Alerts(id)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestMigrationCantBeUndone(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	ev, err := s.CreateEvent(Event{Title: "Library fines", Start: dt("2026-12-08")}, nil, Who{By: "import", Group: migGroup})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UndoGroup(migGroup, byClaude); !errors.Is(err, ErrMigrated) {
		t.Errorf("undoing the migration gave %v", err)
	}
	c, _ := s.Changes(1)
	if err := s.Undo(c[0].ID, byClaude); !errors.Is(err, ErrMigrated) {
		t.Errorf("undoing a migrated create gave %v", err)
	}
	if _, err := s.Event(ev.ID); err != nil {
		t.Error("the event went")
	}
}

// A night shift the day before a range still shows its morning in it.
func TestOccurrencesKeepNightShiftMorning(t *testing.T) {
	s := newTestStore(t, at("2026-12-01 10:00"))
	mustCreate(t, s, Event{Title: "Shift", Category: "partner", Start: dt("2026-11-30"), StartTime: "23:00", EndTime: "07:00"}, nil)
	occs, err := s.Occurrences(dt("2026-12-01"), dt("2026-12-07"))
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) != 1 || occs[0].Date != dt("2026-11-30") || !occs[0].NextDay {
		t.Errorf("occurrences %+v", occs)
	}
	if occs, _ = s.Occurrences(dt("2026-12-02"), dt("2026-12-07")); len(occs) != 0 {
		t.Errorf("a shift two days back showed %+v", occs)
	}
}
