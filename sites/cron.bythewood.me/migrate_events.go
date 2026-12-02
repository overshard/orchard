package main

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
)

// migGroup is the change group every event the job migration makes is in.
const migGroup = "migrate-jobs"

// migYears is how far ahead a cron line and its rule have to agree.
const migYears = 30

// migPlan is one event made from one or two jobs. jobs[i] is the job whose
// next run alerts[i] takes over.
type migPlan struct {
	ev     Event
	alerts []Alert
	jobs   []Job
}

type migResult struct {
	plans []migPlan
	// kept is each notify job left a job, with why.
	kept map[int64]string
	// diffs are alerts whose first fire isn't their job's next run.
	diffs []string
}

// migratable is an enabled reminder a person made. Checks, quotes and
// snooze one-shots stay jobs.
func migratable(j Job) bool {
	return j.Enabled && j.Kind == "notify" && j.SnoozeOf == 0 && j.CreatedBy != "snooze"
}

func migBits(b uint64, lo, hi int) []int {
	var out []int
	for v := lo; v <= hi; v++ {
		if b&(1<<v) != 0 {
			out = append(out, v)
		}
	}
	return out
}

// migCronRule is the RRULE a cron line lands on and its HH:MM, for a line
// that fires once on the days it fires.
func migCronRule(line string) (Expr, RRule, string, error) {
	e, err := ParseCron(line)
	if err != nil {
		return e, RRule{}, "", err
	}
	mins, hours := migBits(e.min, 0, 59), migBits(e.hour, 0, 23)
	if len(mins) != 1 || len(hours) != 1 {
		return e, RRule{}, "", errors.New("it fires more than once a day")
	}
	// The spring change skips 2am, where cron skips the day and an alert
	// fires an hour late.
	if hours[0] == 2 {
		return e, RRule{}, "", errors.New("it fires in the hour a clock change skips")
	}
	at := fmt.Sprintf("%02d:%02d", hours[0], mins[0])
	months := migBits(e.month, 1, 12)
	r := RRule{Interval: 1, Wkst: time.Monday}
	if len(months) < 12 {
		r.ByMonth = months
	}
	var byDay []NthDay
	for _, d := range migBits(e.dow, 0, 6) {
		byDay = append(byDay, NthDay{0, time.Weekday(d)})
	}
	hasNth := false
	for d, bits := range e.nth {
		for _, n := range migBits(uint64(bits), 1, lastBit) {
			if n == lastBit {
				n = -1
			}
			byDay, hasNth = append(byDay, NthDay{n, time.Weekday(d)}), true
		}
	}
	switch {
	case e.domStar && e.dowStar:
		r.Freq = "DAILY"
	case e.domStar:
		r.ByDay = byDay
		switch {
		case !hasNth:
			r.Freq = "WEEKLY"
		case len(months) == 1:
			r.Freq = "YEARLY"
		default:
			r.Freq = "MONTHLY"
		}
	case e.dowStar:
		r.ByMonthDay = migBits(e.dom, 1, 31)
		r.Freq = "MONTHLY"
		if len(months) == 1 {
			r.Freq = "YEARLY"
		}
	default:
		return e, RRule{}, "", errors.New("it names a day of the month and a weekday, which cron reads as either")
	}
	if err := r.check(); err != nil {
		return e, RRule{}, "", err
	}
	return e, r, at, nil
}

// cronDates is every day from from to to that a cron line fires on.
func cronDates(e Expr, from, to Date) []Date {
	var out []Date
	for d := from; !d.After(to); d = d.AddDays(1) {
		if e.month&(1<<int(d.Month)) != 0 && e.dayMatches(d.utc()) {
			out = append(out, d)
		}
	}
	return out
}

// migStart is the first day on or after lb the line fires on, and checks
// the rule gives the same days as the line for migYears from there.
func migStart(e Expr, r RRule, lb Date) (Date, error) {
	first := cronDates(e, lb, lb.AddDays(366*9))
	if len(first) == 0 {
		return Date{}, errors.New("it never fires")
	}
	start := first[0]
	end := NewDate(start.Year+migYears, time.December, 31)
	if !slices.Equal(cronDates(e, start, end), r.Between(start, start, end)) {
		return Date{}, errors.New("no repeat rule lands on the same days")
	}
	return start, nil
}

func migDayAlert(days int, at string) Alert {
	return Alert{DaysBefore: days, AtTime: at, Enabled: true}
}

// migNotes is the job's message unless it only says the day has come, which
// the push already does.
func migNotes(j Job) string {
	msg := strings.TrimSpace(j.Message)
	low := strings.ToLower(msg)
	if strings.HasSuffix(strings.TrimSuffix(low, "."), "is today") || strings.Contains(low, "a week from today") {
		msg = ""
	}
	if j.Link != "" {
		msg = strings.TrimSpace(msg + "\n\n" + j.Link)
	}
	return msg
}

func migIsWeek(j Job) (string, bool) {
	low := strings.ToLower(strings.TrimSpace(j.Name))
	if base, ok := strings.CutSuffix(low, " in a week"); ok {
		return base, true
	}
	return low, strings.Contains(strings.ToLower(j.Message), "a week from today")
}

func migUID(j Job) string { return fmt.Sprintf("job-%d", j.ID) }

// planJobMigration works out which reminders become events without touching
// the database.
func planJobMigration(jobs []Job, now time.Time, loc *time.Location) migResult {
	res := migResult{kept: map[int64]string{}}
	today := DateOf(now.In(loc))
	yearStart := Date{today.Year, time.January, 1}
	var cands []Job
	for _, j := range jobs {
		if !migratable(j) {
			continue
		}
		if j.Priority != "" && j.Priority != "default" {
			res.kept[j.ID] = "its priority is " + j.Priority + ", which an alert doesn't send"
			continue
		}
		cands = append(cands, j)
	}
	used := map[int64]bool{}

	for _, wk := range cands {
		base, ok := migIsWeek(wk)
		if !ok || wk.Once() {
			continue
		}
		used[wk.ID] = true
		i := slices.IndexFunc(cands, func(d Job) bool {
			_, week := migIsWeek(d)
			return !week && !d.Once() && !used[d.ID] && strings.ToLower(strings.TrimSpace(d.Name)) == base
		})
		if i < 0 {
			res.kept[wk.ID] = "a week ahead reminder with no day-of one to pair with"
			continue
		}
		day := cands[i]
		p, err := migPair(wk, day, yearStart)
		if err != nil {
			res.kept[wk.ID] = err.Error()
			continue
		}
		used[day.ID] = true
		res.plans = append(res.plans, p)
	}

	for _, j := range cands {
		if used[j.ID] {
			continue
		}
		p, err := migSingle(j, now, today, yearStart, loc)
		if err != nil {
			res.kept[j.ID] = err.Error()
			continue
		}
		res.plans = append(res.plans, p)
	}
	return res
}

// migPair makes a week ahead job and its day-of job one yearly event, with
// the week alert counted back from the occurrence so Dec 31 for Jan 7 works.
func migPair(wk, day Job, yearStart Date) (migPlan, error) {
	de, dr, dayAt, err := migCronRule(day.Cron)
	if err == nil && dr.Freq != "YEARLY" {
		err = errors.New("its day-of reminder isn't once a year")
	}
	if err != nil {
		return migPlan{}, fmt.Errorf("pair with %q: %w", day.Name, err)
	}
	start, err := migStart(de, dr, yearStart)
	if err != nil {
		return migPlan{}, fmt.Errorf("pair with %q: %w", day.Name, err)
	}
	we, _, wkAt, err := migCronRule(wk.Cron)
	if err != nil {
		return migPlan{}, err
	}
	end := NewDate(start.Year+migYears, time.December, 31)
	// A line a week before one in early March is a day off in a leap year,
	// which the alert counting back from the occurrence puts right.
	days, weeks := cronDates(de, start, end), cronDates(we, start.AddDays(-8), end.AddDays(-6))
	apart := len(days) == len(weeks)
	for i := 0; apart && i < len(days); i++ {
		apart = days[i].Sub(weeks[i]) >= 6 && days[i].Sub(weeks[i]) <= 8
	}
	if !apart {
		return migPlan{}, fmt.Errorf("it isn't a week before %q every year", day.Name)
	}
	ev := Event{UID: migUID(day), Title: day.Name, Category: icsCategory(day.Name, nil), Notes: migNotes(day),
		Start: start, AllDay: true, TZ: zone, RRule: dr.String()}
	return migPlan{ev: ev, alerts: []Alert{migDayAlert(7, wkAt), migDayAlert(0, dayAt)}, jobs: []Job{wk, day}}, nil
}

func migSingle(j Job, now time.Time, today, yearStart Date, loc *time.Location) (migPlan, error) {
	ev := Event{UID: migUID(j), Title: j.Name, Category: icsCategory(j.Name, nil), Notes: migNotes(j), TZ: zone}
	if j.Once() {
		if !j.At.After(now) {
			return migPlan{}, errors.New("its time has already passed")
		}
		at := j.At.In(loc)
		d, hhmm := DateOf(at), at.Format("15:04")
		if d == easter(d.Year) && strings.Contains(strings.ToLower(j.Name), "easter") {
			ev.Category, ev.AllDay, ev.RRule, ev.Start = "holiday", true, "FREQ=YEARLY;BYEASTER=0", d
			// This year's Easter goes on the calendar when it's behind us and
			// the next one is the job's, so no push is added or lost.
			this, next := easter(today.Year), easter(today.Year+1)
			if this.Before(today) && next == d {
				ev.Start = this
			}
			return migPlan{ev: ev, alerts: []Alert{migDayAlert(0, hhmm)}, jobs: []Job{j}}, nil
		}
		ev.Start, ev.StartTime = d, hhmm
		return migPlan{ev: ev, alerts: []Alert{{MinutesBefore: 0, Enabled: true}}, jobs: []Job{j}}, nil
	}
	if _, week := migIsWeek(j); week {
		return migPlan{}, errors.New("a week ahead reminder with no day-of one to pair with")
	}
	e, r, hhmm, err := migCronRule(j.Cron)
	if err != nil {
		return migPlan{}, err
	}
	lb := yearStart
	if r.Freq != "YEARLY" {
		lb = today
		if c := DateOf(j.Created.In(loc)); !j.Created.IsZero() && c.Before(today) {
			lb = c
		}
	}
	start, err := migStart(e, r, lb)
	if err != nil {
		return migPlan{}, err
	}
	if r.Freq == "YEARLY" && ev.Category == "event" && strings.HasSuffix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(j.Message)), "."), "is today") {
		ev.Category = "holiday"
	}
	ev.Start, ev.AllDay, ev.RRule = start, true, r.String()
	return migPlan{ev: ev, alerts: []Alert{migDayAlert(0, hhmm)}, jobs: []Job{j}}, nil
}

// migrateJobsToEvents moves plain reminders onto the calendar, once, at
// startup. Their jobs are paused with migrated_to set and never deleted.
func migrateJobsToEvents(store *Store, loc *time.Location) error {
	res, err := store.migrateJobs(loc)
	if err != nil {
		return err
	}
	for _, p := range res.plans {
		for _, j := range p.jobs {
			slog.Info("moved a reminder onto the calendar", "job", j.ID, "name", j.Name, "event", p.ev.ID, "rrule", p.ev.RRule)
		}
	}
	for id, why := range res.kept {
		slog.Info("kept a reminder as a job", "job", id, "why", why)
	}
	for _, d := range res.diffs {
		slog.Warn("an alert's first fire isn't its job's next run", "detail", d)
	}
	return nil
}

func (s *Store) migrateJobs(loc *time.Location) (migResult, error) {
	jobs, err := s.Jobs()
	if err != nil {
		return migResult{}, err
	}
	now := s.now()
	res := planJobMigration(jobs, now, loc)
	if len(res.plans) == 0 {
		return res, nil
	}
	w := Who{By: "import", Group: migGroup}
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	var done []migPlan
	for _, p := range res.plans {
		// Each plan gets a savepoint, so one that fails stays a job and the
		// rest still move instead of startup failing.
		if _, err := tx.Exec(`SAVEPOINT mig`); err != nil {
			return res, err
		}
		diffs, err := s.migrateOne(tx, &p, w, now, loc)
		if err != nil {
			if _, rerr := tx.Exec(`ROLLBACK TO mig`); rerr != nil {
				return res, rerr
			}
			for _, j := range p.jobs {
				res.kept[j.ID] = "it failed to move: " + err.Error()
			}
		} else {
			done = append(done, p)
			res.diffs = append(res.diffs, diffs...)
		}
		if _, err := tx.Exec(`RELEASE mig`); err != nil {
			return res, err
		}
	}
	res.plans = done
	return res, tx.Commit()
}

// migrateOne makes one plan's event, or finds it made by an earlier start,
// and pauses its jobs.
func (s *Store) migrateOne(tx *sql.Tx, p *migPlan, w Who, now time.Time, loc *time.Location) ([]string, error) {
	if err := p.ev.normalize(); err != nil {
		return nil, err
	}
	var id int64
	err := tx.QueryRow(`SELECT id FROM events WHERE uid=?`, p.ev.UID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if err = checkAlerts(p.ev, p.alerts); err == nil {
			id, err = s.icsInsert(tx, p.ev, p.alerts, nil, w, now)
		}
	}
	if err != nil {
		return nil, err
	}
	p.ev.ID = id
	alerts, err := queryAlerts(tx, `WHERE event_id=? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	var diffs []string
	for k, j := range p.jobs {
		if k < len(alerts) && !alerts[k].NextFire.Equal(j.NextRun) {
			diffs = append(diffs, fmt.Sprintf("%s: job %d was due %s, its alert %s", p.ev.Title, j.ID,
				j.NextRun.In(loc).Format(time.RFC3339), alerts[k].NextFire.In(loc).Format(time.RFC3339)))
		}
		if _, err := tx.Exec(`UPDATE jobs SET enabled=0, migrated_to=?, updated_at=? WHERE id=?`, id, now.Unix(), j.ID); err != nil {
			return nil, err
		}
	}
	return diffs, nil
}

// importRoutes take an .ics file, and the API one needs a calendar key.
func (s *site) importRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /import", s.auth.RequireAuth(s.importUpload))
	mux.HandleFunc("POST /api/import", s.apiScoped("calendar", s.apiImport))
}
