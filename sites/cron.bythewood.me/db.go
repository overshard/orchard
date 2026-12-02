package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
	// loc is the wall clock every event's dates and times are read on.
	loc *time.Location
	now func() time.Time
}

const schema = `
CREATE TABLE IF NOT EXISTS jobs (
  -- AUTOINCREMENT so a deleted one-shot's id is never handed to a new job,
  -- which would file its runs under the wrong job.
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  name       TEXT NOT NULL,
  kind       TEXT NOT NULL DEFAULT 'notify',
  -- Empty cron means a one-shot at at_unix.
  cron       TEXT NOT NULL DEFAULT '',
  at_unix    INTEGER NOT NULL DEFAULT 0,
  title      TEXT NOT NULL DEFAULT '',
  message    TEXT NOT NULL DEFAULT '',
  priority   TEXT NOT NULL DEFAULT 'default',
  link       TEXT NOT NULL DEFAULT '',
  enabled    INTEGER NOT NULL DEFAULT 1,
  next_run   INTEGER NOT NULL DEFAULT 0,
  failures   INTEGER NOT NULL DEFAULT 0,
  last_run   INTEGER NOT NULL DEFAULT 0,
  last_err   TEXT NOT NULL DEFAULT '',
  created_by TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  snooze_of  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS jobs_next ON jobs(enabled, next_run);
CREATE TABLE IF NOT EXISTS runs (
  id       INTEGER PRIMARY KEY,
  job_id   INTEGER NOT NULL,
  name     TEXT NOT NULL,
  kind     TEXT NOT NULL,
  at       INTEGER NOT NULL,
  ms       INTEGER NOT NULL DEFAULT 0,
  ok       INTEGER NOT NULL DEFAULT 0,
  pushed   INTEGER NOT NULL DEFAULT 0,
  title    TEXT NOT NULL DEFAULT '',
  body     TEXT NOT NULL DEFAULT '',
  err      TEXT NOT NULL DEFAULT '',
  missed   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS runs_at ON runs(at DESC);
CREATE INDEX IF NOT EXISTS runs_job ON runs(job_id, at DESC);
CREATE TABLE IF NOT EXISTS keys (
  id         INTEGER PRIMARY KEY,
  name       TEXT NOT NULL,
  hash       TEXT NOT NULL UNIQUE,
  prefix     TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  last_used  INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS snoozes (
  hash       TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  title      TEXT NOT NULL,
  body       TEXT NOT NULL,
  priority   TEXT NOT NULL,
  link       TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  job_id     INTEGER NOT NULL DEFAULT 0,
  alert_id   INTEGER NOT NULL DEFAULT 0,
  occ        TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS events (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  uid        TEXT NOT NULL UNIQUE,
  title      TEXT NOT NULL,
  category   TEXT NOT NULL DEFAULT 'event',
  notes      TEXT NOT NULL DEFAULT '',
  -- Dates are 2006-01-02 and end_date is the inclusive last day of a span,
  -- empty for one day.
  start_date TEXT NOT NULL,
  end_date   TEXT NOT NULL DEFAULT '',
  all_day    INTEGER NOT NULL DEFAULT 1,
  -- Wall clock HH:MM, never an instant, and an end before the start is the
  -- next morning.
  start_time TEXT NOT NULL DEFAULT '',
  end_time   TEXT NOT NULL DEFAULT '',
  tz         TEXT NOT NULL DEFAULT 'America/New_York',
  rrule      TEXT NOT NULL DEFAULT '',
  created_by TEXT NOT NULL DEFAULT '',
  updated_by TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  version    INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS events_start ON events(start_date);
CREATE TABLE IF NOT EXISTS occurrences (
  event_id    INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
  orig_date   TEXT NOT NULL,
  cancelled   INTEGER NOT NULL DEFAULT 0,
  done_at     INTEGER NOT NULL DEFAULT 0,
  moved_date  TEXT NOT NULL DEFAULT '',
  moved_start TEXT NOT NULL DEFAULT '',
  moved_end   TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (event_id, orig_date)
);
CREATE INDEX IF NOT EXISTS occurrences_moved ON occurrences(moved_date);
CREATE TABLE IF NOT EXISTS alerts (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  event_id       INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
  -- A day alert has at_time and fires days_before the date at that time, and
  -- one without fires minutes_before a timed event starts.
  days_before    INTEGER NOT NULL DEFAULT 0,
  at_time        TEXT NOT NULL DEFAULT '',
  minutes_before INTEGER NOT NULL DEFAULT 0,
  enabled        INTEGER NOT NULL DEFAULT 1,
  next_fire      INTEGER NOT NULL DEFAULT 0,
  next_occ       TEXT NOT NULL DEFAULT '',
  fired_occ      TEXT NOT NULL DEFAULT '',
  failures       INTEGER NOT NULL DEFAULT 0,
  snooze_at      INTEGER NOT NULL DEFAULT 0,
  snooze_occ     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS alerts_event ON alerts(event_id);
CREATE INDEX IF NOT EXISTS alerts_next ON alerts(enabled, next_fire);
CREATE TABLE IF NOT EXISTS changes (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  group_id    TEXT NOT NULL,
  at          INTEGER NOT NULL,
  by          TEXT NOT NULL,
  event_id    INTEGER NOT NULL,
  action      TEXT NOT NULL,
  before_json TEXT NOT NULL DEFAULT '',
  after_json  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS changes_group ON changes(group_id);
CREATE INDEX IF NOT EXISTS changes_at ON changes(at DESC);
`

// indexes go on columns migrate adds, so they run after it.
const indexes = `
CREATE INDEX IF NOT EXISTS runs_event ON runs(event_id, at DESC);
CREATE INDEX IF NOT EXISTS runs_missed ON runs(at DESC) WHERE missed!='';
CREATE INDEX IF NOT EXISTS occurrences_orig ON occurrences(orig_date);
`

func OpenStore(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)")
	if err != nil {
		return nil, err
	}
	// One writer, so the scheduler and a request saving a job never meet as
	// SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	if err := migrate(db); err != nil {
		return nil, err
	}
	if _, err := db.Exec(indexes); err != nil {
		return nil, err
	}
	_, _ = db.Exec("PRAGMA optimize=0x10002")
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	return &Store{db: db, loc: loc, now: time.Now}, nil
}

// columns are added to tables made before them. Only ever added, since the
// database is the live one.
var columns = []struct{ table, name, def string }{
	// missed is down for a fire skipped while the container was down and
	// dropped for a push given up on, empty for a run that happened.
	{"runs", "missed", "TEXT NOT NULL DEFAULT ''"},
	{"jobs", "snooze_of", "INTEGER NOT NULL DEFAULT 0"},
	{"snoozes", "job_id", "INTEGER NOT NULL DEFAULT 0"},
	{"runs", "event_id", "INTEGER NOT NULL DEFAULT 0"},
	{"runs", "alert_id", "INTEGER NOT NULL DEFAULT 0"},
	{"snoozes", "alert_id", "INTEGER NOT NULL DEFAULT 0"},
	{"snoozes", "occ", "TEXT NOT NULL DEFAULT ''"},
	{"jobs", "migrated_to", "INTEGER NOT NULL DEFAULT 0"},
	// Keys made before scopes reach jobs only.
	{"keys", "scope", "TEXT NOT NULL DEFAULT 'jobs'"},
}

func migrate(db *sql.DB) error {
	for _, c := range columns {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?`, c.table, c.name).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE ` + c.table + ` ADD COLUMN ` + c.name + ` ` + c.def); err != nil {
				return err
			}
			slog.Info("added a column", "table", c.table, "column", c.name)
		}
	}
	return nil
}

func (s *Store) Close() error {
	if _, err := s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		slog.Warn("wal checkpoint", "err", err)
	}
	return s.db.Close()
}

type Job struct {
	ID        int64
	Name      string
	Kind      string
	Cron      string
	At        time.Time
	Title     string
	Message   string
	Priority  string
	Link      string
	Enabled   bool
	NextRun   time.Time
	Failures  int
	LastRun   time.Time
	LastErr   string
	CreatedBy string
	Created   time.Time
	Updated   time.Time
	// SnoozeOf is the job a pressed snooze button was on, zero for one made
	// before that was kept.
	SnoozeOf int64
	// MigratedTo is the event a reminder became, and such a job stays paused.
	MigratedTo int64
}

func (j Job) Once() bool { return j.Cron == "" }

const jobCols = `id, name, kind, cron, at_unix, title, message, priority, link, enabled,
  next_run, failures, last_run, last_err, created_by, created_at, updated_at, snooze_of, migrated_to`

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

type scanner interface{ Scan(...any) error }

func scanJob(r scanner) (Job, error) {
	var j Job
	var at, next, last, created, updated int64
	var enabled int
	err := r.Scan(&j.ID, &j.Name, &j.Kind, &j.Cron, &at, &j.Title, &j.Message, &j.Priority, &j.Link,
		&enabled, &next, &j.Failures, &last, &j.LastErr, &j.CreatedBy, &created, &updated, &j.SnoozeOf, &j.MigratedTo)
	j.At, j.NextRun, j.LastRun = fromUnix(at), fromUnix(next), fromUnix(last)
	j.Created, j.Updated, j.Enabled = fromUnix(created), fromUnix(updated), enabled == 1
	return j, err
}

func (s *Store) Job(id int64) (Job, error) {
	return scanJob(s.db.QueryRow(`SELECT `+jobCols+` FROM jobs WHERE id=?`, id))
}

// Jobs lists enabled jobs soonest first, then paused ones.
func (s *Store) Jobs() ([]Job, error) {
	return s.jobs(`SELECT ` + jobCols + ` FROM jobs ORDER BY enabled DESC, next_run, id`)
}

func (s *Store) Due(now time.Time) ([]Job, error) {
	return s.jobs(`SELECT `+jobCols+` FROM jobs WHERE enabled=1 AND next_run>0 AND next_run<=? ORDER BY next_run`, now.Unix())
}

// Soonest is the next time anything is due, a job, an alert or an alert's
// snooze, zero when nothing is.
func (s *Store) Soonest() time.Time {
	var n sql.NullInt64
	_ = s.db.QueryRow(`SELECT MIN(t) FROM (
	  SELECT MIN(next_run) AS t FROM jobs WHERE enabled=1 AND next_run>0
	  UNION ALL SELECT MIN(next_fire) FROM alerts WHERE enabled=1 AND next_fire>0
	  UNION ALL SELECT MIN(snooze_at) FROM alerts WHERE enabled=1 AND snooze_at>0)`).Scan(&n)
	return fromUnix(n.Int64)
}

func (s *Store) jobs(q string, args ...any) ([]Job, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) Insert(j Job) (int64, error) {
	now := time.Now().Unix()
	r, err := s.db.Exec(`INSERT INTO jobs(name, kind, cron, at_unix, title, message, priority, link, enabled,
	  next_run, created_by, created_at, updated_at, snooze_of) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		j.Name, j.Kind, j.Cron, unix(j.At), j.Title, j.Message, j.Priority, j.Link, b2i(j.Enabled),
		unix(j.NextRun), j.CreatedBy, now, now, j.SnoozeOf)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// Update saves what a person can edit and clears the failure count, since an
// edit is somebody looking at it. updated_at always moves, even twice in a
// second, since the scheduler checks it to see an edit made during a run.
func (s *Store) Update(j Job) error {
	_, err := s.db.Exec(`UPDATE jobs SET name=?, kind=?, cron=?, at_unix=?, title=?, message=?, priority=?,
	  link=?, enabled=?, next_run=?, failures=0, updated_at=MAX(?, updated_at+1) WHERE id=?`,
		j.Name, j.Kind, j.Cron, unix(j.At), j.Title, j.Message, j.Priority, j.Link, b2i(j.Enabled),
		unix(j.NextRun), time.Now().Unix(), j.ID)
	return err
}

// Reschedule sets a job's next run and how its last one went, whatever was
// changed since it was read. The scheduler uses rescheduleIf instead.
func (s *Store) Reschedule(id int64, next time.Time, failures int, ran time.Time, errText string) error {
	_, err := s.db.Exec(`UPDATE jobs SET next_run=?, failures=?, last_run=?, last_err=? WHERE id=?`,
		unix(next), failures, unix(ran), errText, id)
	return err
}

// rescheduleIf is Reschedule for a job still as it was when read, so an edit
// made while it ran is never written over.
func (s *Store) rescheduleIf(j Job, next time.Time, failures int, ran time.Time, errText string) error {
	_, err := s.db.Exec(`UPDATE jobs SET next_run=?, failures=?, last_run=?, last_err=? WHERE id=? AND updated_at=?`,
		unix(next), failures, unix(ran), errText, j.ID, unix(j.Updated))
	return err
}

// deleteIf deletes a one-shot that landed, unless it was edited meanwhile.
func (s *Store) deleteIf(j Job) error {
	_, err := s.db.Exec(`DELETE FROM jobs WHERE id=? AND updated_at=?`, j.ID, unix(j.Updated))
	return err
}

func (s *Store) Delete(id int64) error {
	_, err := s.db.Exec(`DELETE FROM jobs WHERE id=?`, id)
	return err
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

type Run struct {
	ID     int64
	JobID  int64
	Name   string
	Kind   string
	At     time.Time
	MS     int64
	OK     bool
	Pushed bool
	Title  string
	Body   string
	Err    string
	Missed string
	// EventID and AlertID are set on a run an event's alert made, which has
	// no job.
	EventID int64
	AlertID int64

	// dropped is set by Execute when the push itself never landed.
	dropped bool
}

// Result is the one word a run is filed under: pushed, quiet, failed or
// missed, which also covers a push that was dropped.
func (r Run) Result() string {
	switch {
	case r.Missed != "":
		return "missed"
	case r.Err != "":
		return "failed"
	case r.Pushed:
		return "pushed"
	}
	return "quiet"
}

func (s *Store) AddRun(r Run) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO runs(job_id, name, kind, at, ms, ok, pushed, title, body, err, missed, event_id, alert_id)
	  VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.JobID, r.Name, r.Kind, r.At.Unix(), r.MS, b2i(r.OK), b2i(r.Pushed), r.Title, r.Body, r.Err, r.Missed, r.EventID, r.AlertID)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// RunFilter narrows a list of runs. Result is one of Run.Result's words.
type RunFilter struct {
	Job    int64
	Result string
	Limit  int
}

var resultWhere = map[string]string{
	"pushed": `missed='' AND err='' AND pushed=1`,
	"quiet":  `missed='' AND err='' AND pushed=0`,
	"failed": `missed='' AND err!=''`,
	"missed": `missed!=''`,
}

const runCols = `id, job_id, name, kind, at, ms, ok, pushed, title, body, err, missed, event_id, alert_id`

func scanRun(r scanner) (Run, error) {
	var run Run
	var at int64
	var ok, pushed int
	err := r.Scan(&run.ID, &run.JobID, &run.Name, &run.Kind, &at, &run.MS, &ok, &pushed, &run.Title, &run.Body, &run.Err, &run.Missed, &run.EventID, &run.AlertID)
	run.At, run.OK, run.Pushed = time.Unix(at, 0), ok == 1, pushed == 1
	return run, err
}

// Runs is the newest first, for one job when job is above zero.
func (s *Store) Runs(job int64, limit int) ([]Run, error) {
	return s.FindRuns(RunFilter{Job: job, Limit: limit})
}

func (s *Store) FindRuns(f RunFilter) ([]Run, error) {
	q := `SELECT ` + runCols + ` FROM runs WHERE 1=1`
	args := []any{}
	if f.Job > 0 {
		q += ` AND job_id=?`
		args = append(args, f.Job)
	}
	if w, ok := resultWhere[f.Result]; ok {
		q += ` AND ` + w
	}
	q += ` ORDER BY at DESC, id DESC LIMIT ?`
	return s.runs(q, append(args, f.Limit)...)
}

func (s *Store) runs(q string, args ...any) ([]Run, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RunsSince is every run from t on, oldest first, for the activity tiles.
func (s *Store) RunsSince(t time.Time) ([]Run, error) {
	return s.runs(`SELECT `+runCols+` FROM runs WHERE at>=? ORDER BY at`, t.Unix())
}

// LastRuns is each job's newest n runs, oldest first, for its tick strip.
func (s *Store) LastRuns(n int) (map[int64][]Run, error) {
	var ids []int64
	rows, err := s.db.Query(`SELECT id FROM jobs`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[int64][]Run{}
	for _, id := range ids {
		runs, err := s.runs(`SELECT `+runCols+` FROM runs WHERE job_id=? ORDER BY at DESC, id DESC LIMIT ?`, id, n)
		if err != nil {
			return nil, err
		}
		if len(runs) > 0 {
			slices.Reverse(runs)
			out[id] = runs
		}
	}
	return out, nil
}

// MarkRun files a run that already has a row as missed or dropped.
func (s *Store) MarkRun(id int64, missed, errText string) error {
	_, err := s.db.Exec(`UPDATE runs SET missed=?, err=? WHERE id=?`, missed, errText, id)
	return err
}

// changesFor is how long a change stays undoable.
const changesFor = 90 * 24 * time.Hour

// Prune keeps two years of runs and 90 days of changes, and drops snooze
// buttons nobody pressed.
func (s *Store) Prune(now time.Time) {
	_, _ = s.db.Exec(`DELETE FROM runs WHERE at<?`, now.AddDate(-2, 0, 0).Unix())
	_, _ = s.db.Exec(`DELETE FROM changes WHERE at<?`, now.Add(-changesFor).Unix())
	_, _ = s.db.Exec(`DELETE FROM snoozes WHERE expires_at<?`, now.Unix())
}

const keyPrefix = "cron-"

func newSecret(prefix string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// KeyScopes is what a key may reach. jobs is the job routes, calendar the
// event routes and all is both.
var KeyScopes = []string{"jobs", "calendar", "all"}

// NewKey returns the plaintext once. Only the SHA-256 is kept, which is enough
// for 32 random bytes nobody chose. A name ending in :calendar or :all gets
// that scope, since -newkey only takes a name, and anything else gets jobs.
func (s *Store) NewKey(name string) (string, error) {
	name = strings.TrimSpace(name)
	scope := "jobs"
	if i := strings.LastIndex(name, ":"); i >= 0 {
		scope = strings.ToLower(strings.TrimSpace(name[i+1:]))
		name = strings.TrimSpace(name[:i])
		if !slices.Contains(KeyScopes, scope) {
			return "", fmt.Errorf("a key's scope is one of %s", strings.Join(KeyScopes, ", "))
		}
	}
	if name == "" {
		return "", errors.New("a key needs a name saying what will use it")
	}
	secret, err := newSecret(keyPrefix)
	if err != nil {
		return "", err
	}
	_, err = s.db.Exec(`INSERT INTO keys(name, hash, prefix, created_at, scope) VALUES(?,?,?,?,?)`,
		name, hashSecret(secret), secret[:len(keyPrefix)+6], time.Now().Unix(), scope)
	return secret, err
}

// Authenticate returns the key the secret belongs to.
func (s *Store) Authenticate(secret string) (Key, bool) {
	if !strings.HasPrefix(secret, keyPrefix) {
		return Key{}, false
	}
	sum := hashSecret(secret)
	var k Key
	var stored string
	var c, u int64
	if err := s.db.QueryRow(`SELECT id, name, prefix, created_at, last_used, scope, hash FROM keys WHERE hash=?`, sum).
		Scan(&k.ID, &k.Name, &k.Prefix, &c, &u, &k.Scope, &stored); err != nil {
		return Key{}, false
	}
	if subtle.ConstantTimeCompare([]byte(stored), []byte(sum)) != 1 {
		return Key{}, false
	}
	k.Created, k.Used = fromUnix(c), fromUnix(u)
	_, _ = s.db.Exec(`UPDATE keys SET last_used=? WHERE id=?`, time.Now().Unix(), k.ID)
	return k, true
}

type Key struct {
	ID      int64
	Name    string
	Prefix  string
	Scope   string
	Created time.Time
	Used    time.Time
}

// Can says whether the key reaches routes needing scope.
func (k Key) Can(scope string) bool { return k.Scope == "all" || k.Scope == scope }

func (s *Store) Keys() ([]Key, error) {
	rows, err := s.db.Query(`SELECT id, name, prefix, scope, created_at, last_used FROM keys ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Key{}
	for rows.Next() {
		var k Key
		var c, u int64
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.Scope, &c, &u); err != nil {
			return nil, err
		}
		k.Created, k.Used = fromUnix(c), fromUnix(u)
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) DeleteKey(id int64) error {
	_, err := s.db.Exec(`DELETE FROM keys WHERE id=?`, id)
	return err
}

// Snooze is what a pressed snooze button sends again.
type Snooze struct {
	Name, Title, Body, Priority, Link string
	JobID                             int64
	// AlertID and Occ are set on an alert's button, which snoozes that
	// alert for that occurrence instead of making a job.
	AlertID int64
	Occ     Date
}

// AddSnooze returns the token that goes in the button's url. The url is the
// whole credential, so it is single use and expires in a week.
func (s *Store) AddSnooze(n Snooze, now time.Time) (string, error) {
	tok, err := newSecret("")
	if err != nil {
		return "", err
	}
	_, err = s.db.Exec(`INSERT INTO snoozes(hash, name, title, body, priority, link, expires_at, job_id, alert_id, occ) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		hashSecret(tok), n.Name, n.Title, n.Body, n.Priority, n.Link, now.Add(7*24*time.Hour).Unix(), n.JobID, n.AlertID, n.Occ.String())
	return tok, err
}

// TakeSnooze spends a token.
func (s *Store) TakeSnooze(tok string, now time.Time) (Snooze, bool) {
	var n Snooze
	var occ string
	h := hashSecret(tok)
	err := s.db.QueryRow(`DELETE FROM snoozes WHERE hash=? AND expires_at>=? RETURNING name, title, body, priority, link, job_id, alert_id, occ`,
		h, now.Unix()).Scan(&n.Name, &n.Title, &n.Body, &n.Priority, &n.Link, &n.JobID, &n.AlertID, &occ)
	n.Occ = dateOrZero(occ)
	return n, err == nil
}
