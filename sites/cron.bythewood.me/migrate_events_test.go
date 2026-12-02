package main

import (
	"slices"
	"testing"
	"time"
)

func migJob(t *testing.T, s *Store, now time.Time, j Job) Job {
	t.Helper()
	if j.Kind == "" {
		j.Kind = "notify"
	}
	if j.Priority == "" {
		j.Priority = "default"
	}
	if j.CreatedBy == "" {
		j.CreatedBy = "claude"
	}
	j.Enabled = true
	if j.Once() {
		j.NextRun = j.At
	} else {
		e, err := ParseCron(j.Cron)
		if err != nil {
			t.Fatal(err)
		}
		j.NextRun, _ = e.Next(now, ny)
	}
	id, err := s.Insert(j)
	if err != nil {
		t.Fatal(err)
	}
	j.ID = id
	return j
}

func migratedTo(t *testing.T, s *Store, id int64) (int64, bool) {
	t.Helper()
	var to int64
	var enabled int
	if err := s.db.QueryRow(`SELECT migrated_to, enabled FROM jobs WHERE id=?`, id).Scan(&to, &enabled); err != nil {
		t.Fatal(err)
	}
	return to, enabled == 1
}

func migRun(t *testing.T, s *Store) migResult {
	t.Helper()
	res, err := s.migrateJobs(ny)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.diffs) > 0 {
		t.Errorf("first fires differ: %v", res.diffs)
	}
	return res
}

func TestMigrateHolidaysMatchCron(t *testing.T) {
	now := at("2026-12-01 10:00")
	s := newTestStore(t, now)
	lines := map[string]string{
		"Christmas":    "0 9 25 12 *",
		"Thanksgiving": "0 9 * 11 thu#4",
		"Memorial Day": "0 9 * 5 mon#l",
		"MLK Day":      "0 9 * 1 mon#3",
		"Labor Day":    "0 9 * 9 mon#1",
		"Leap Day":     "0 9 29 2 *",
	}
	jobs := map[string]Job{}
	for name, line := range lines {
		jobs[name] = migJob(t, s, now, Job{Name: name, Cron: line, Message: name + " is today."})
	}
	easterJob := migJob(t, s, now, Job{Name: "Easter", At: at("2027-03-28 09:00"), Message: "Easter is today."})
	migRun(t, s)

	for name, j := range jobs {
		to, enabled := migratedTo(t, s, j.ID)
		if name == "Leap Day" {
			// A Feb 29 rule falls back to Feb 28, which cron doesn't.
			if to != 0 || !enabled {
				t.Errorf("leap day was migrated")
			}
			continue
		}
		if to == 0 || enabled {
			t.Fatalf("%s wasn't migrated", name)
		}
		ev, err := s.Event(to)
		if err != nil {
			t.Fatal(err)
		}
		if ev.Category != "holiday" || !ev.AllDay {
			t.Errorf("%s is %s all day %v", name, ev.Category, ev.AllDay)
		}
		r, err := ParseRRule(ev.RRule)
		if err != nil {
			t.Fatal(err)
		}
		from, to30 := NewDate(2027, 1, 1), NewDate(2056, 12, 31)
		got := r.Between(ev.Start, from, to30)
		var want []Date
		e, _ := ParseCron(j.Cron)
		for t0 := from.In(ny); ; {
			n, ok := e.Next(t0, ny)
			if !ok || DateOf(n).After(to30) {
				break
			}
			want = append(want, DateOf(n))
			t0 = n
		}
		if !slices.Equal(got, want) || len(want) != 30 {
			t.Errorf("%s %s gives %d dates that differ from its cron line's %d", name, ev.RRule, len(got), len(want))
		}
		alerts, _ := s.Alerts(ev.ID)
		if len(alerts) != 1 || alerts[0].DaysBefore != 0 || alerts[0].AtTime != "09:00" || !alerts[0].NextFire.Equal(j.NextRun) {
			t.Errorf("%s alerts %+v", name, alerts)
		}
	}

	to, _ := migratedTo(t, s, easterJob.ID)
	ev, _ := s.Event(to)
	if ev.RRule != "FREQ=YEARLY;BYEASTER=0" || ev.Category != "holiday" || ev.Start != NewDate(2026, 4, 5) {
		t.Errorf("easter became %+v", ev)
	}
	r, _ := ParseRRule(ev.RRule)
	for y := 2027; y < 2057; y++ {
		if !r.Has(ev.Start, easter(y)) {
			t.Errorf("easter misses %d", y)
		}
	}
}

func TestMigratePairsMerge(t *testing.T) {
	now := at("2026-12-01 10:00")
	s := newTestStore(t, now)
	type pair struct{ wk, day Job }
	var pairs []pair
	for _, p := range []struct{ name, wk, day string }{
		{"Alex's birthday", "0 9 31 12 *", "0 9 7 1 *"},
		{"Sam's birthday", "0 9 9 7 *", "0 9 16 7 *"},
		{"Anniversary", "0 9 10 12 *", "0 9 17 12 *"},
		{"Pat's birthday", "0 9 26 2 *", "0 9 5 3 *"},
	} {
		wk := migJob(t, s, now, Job{Name: p.name + " in a week", Cron: p.wk, Message: p.name + " is a week from today, time to sort out a card."})
		day := migJob(t, s, now, Job{Name: p.name, Cron: p.day, Message: p.name + " is today."})
		pairs = append(pairs, pair{wk, day})
	}
	migRun(t, s)
	for _, p := range pairs {
		a, _ := migratedTo(t, s, p.wk.ID)
		b, _ := migratedTo(t, s, p.day.ID)
		if a == 0 || a != b {
			t.Fatalf("%s didn't merge: %d %d", p.day.Name, a, b)
		}
		ev, _ := s.Event(a)
		want := "birthday"
		if p.day.Name == "Anniversary" {
			want = "event"
		}
		if ev.Title != p.day.Name || ev.Category != want || ev.Notes != "" || ev.RRule == "" {
			t.Errorf("pair became %+v", ev)
		}
		alerts, _ := s.Alerts(a)
		if len(alerts) != 2 || alerts[0].DaysBefore != 7 || alerts[1].DaysBefore != 0 {
			t.Fatalf("alerts %+v", alerts)
		}
		if !alerts[0].NextFire.Equal(p.wk.NextRun) || !alerts[1].NextFire.Equal(p.day.NextRun) {
			t.Errorf("%s fires %s and %s, jobs were %s and %s", p.day.Name, alerts[0].NextFire, alerts[1].NextFire, p.wk.NextRun, p.day.NextRun)
		}
	}
}

func TestMigrateIdempotent(t *testing.T) {
	now := at("2026-12-01 10:00")
	s := newTestStore(t, now)
	migJob(t, s, now, Job{Name: "Christmas", Cron: "0 9 25 12 *", Message: "Christmas is today."})
	migJob(t, s, now, Job{Name: "Pat's birthday in a week", Cron: "0 9 1 3 *", Message: "Pat's birthday is a week from today."})
	migJob(t, s, now, Job{Name: "Pat's birthday", Cron: "0 9 8 3 *", Message: "Pat's birthday is today."})
	if res := migRun(t, s); len(res.plans) != 2 {
		t.Fatalf("made %d events", len(res.plans))
	}
	count := func() (ev, ch int) {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&ev)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM changes WHERE group_id=? AND by='import'`, migGroup).Scan(&ch)
		return
	}
	e1, c1 := count()
	if res := migRun(t, s); len(res.plans) != 0 {
		t.Errorf("second run made %d", len(res.plans))
	}
	if e2, c2 := count(); e1 != 2 || c1 != 2 || e2 != e1 || c2 != c1 {
		t.Errorf("events %d then %d, changes %d then %d", e1, e2, c1, c2)
	}
}

func TestMigrateLeavesOthers(t *testing.T) {
	now := at("2026-12-01 10:00")
	s := newTestStore(t, now)
	stay := []Job{
		migJob(t, s, now, Job{Name: "Price check", Kind: "prompt", Cron: "0 8 * * *", Message: "check it"}),
		migJob(t, s, now, Job{Name: "Ticker", Kind: "quote", Cron: "0 16 * * 1-5", Message: "VT"}),
		migJob(t, s, now, Job{Name: "Snoozed", At: now.Add(time.Hour), Message: "again", CreatedBy: "snooze", SnoozeOf: 1}),
		migJob(t, s, now, Job{Name: "Stretch", Cron: "*/15 * * * *", Message: "stand up"}),
		migJob(t, s, now, Job{Name: "Either", Cron: "0 9 1 * fri", Message: "either"}),
		migJob(t, s, now, Job{Name: "Lonely in a week", Cron: "0 9 1 6 *", Message: "Lonely is a week from today."}),
		migJob(t, s, now, Job{Name: "Loud", Cron: "0 9 * * *", Message: "loud", Priority: "high"}),
	}
	daily := migJob(t, s, now, Job{Name: "Pills", Cron: "30 8 * * *", Message: "take them"})
	once := migJob(t, s, now, Job{Name: "Movie night", At: at("2026-12-18 19:30"), Message: "on the couch", Link: "https://example.com"})
	res := migRun(t, s)
	for _, j := range stay {
		if to, enabled := migratedTo(t, s, j.ID); to != 0 || !enabled {
			t.Errorf("%s was migrated", j.Name)
		}
	}
	for _, j := range stay[3:] {
		if res.kept[j.ID] == "" {
			t.Errorf("%s has no reason it was kept", j.Name)
		}
	}
	to, _ := migratedTo(t, s, daily.ID)
	ev, _ := s.Event(to)
	if ev.RRule != "FREQ=DAILY" || ev.Category != "event" || ev.Notes != "take them" {
		t.Errorf("daily became %+v", ev)
	}
	to, _ = migratedTo(t, s, once.ID)
	ev, _ = s.Event(to)
	alerts, _ := s.Alerts(to)
	if ev.StartTime != "19:30" || ev.AllDay || ev.RRule != "" || ev.Notes != "on the couch\n\nhttps://example.com" ||
		len(alerts) != 1 || alerts[0].MinutesBefore != 0 || !alerts[0].NextFire.Equal(once.NextRun) {
		t.Errorf("one-shot became %+v with %+v", ev, alerts)
	}
}

// One job that can't be moved stays a job and the others still move.
func TestMigrateKeepsABadJob(t *testing.T) {
	now := at("2026-12-01 10:00")
	s := newTestStore(t, now)
	bad := migJob(t, s, now, Job{Name: "   ", Cron: "0 9 * * *", Message: "m"})
	good := migJob(t, s, now, Job{Name: "Water plants", Cron: "0 9 * * 6", Message: "m"})
	res, err := s.migrateJobs(ny)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := res.kept[bad.ID]; !ok || len(res.plans) != 1 {
		t.Errorf("kept %v plans %d", res.kept, len(res.plans))
	}
	if to, on := migratedTo(t, s, bad.ID); to != 0 || !on {
		t.Errorf("the bad job was paused, to %d", to)
	}
	if to, on := migratedTo(t, s, good.ID); to == 0 || on {
		t.Error("the good job didn't move")
	}
}
