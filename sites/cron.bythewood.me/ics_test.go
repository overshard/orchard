package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const icsFixture = "BEGIN:VCALENDAR\r\n" +
	"VERSION:2.0\r\n" +
	"BEGIN:VTIMEZONE\r\nTZID:America/Chicago\r\nEND:VTIMEZONE\r\n" +
	// An all-day span with an exclusive end, Fri to Sun.
	"BEGIN:VEVENT\r\nUID:span-1\r\nDTSTART;VALUE=DATE:20270108\r\nDTEND;VALUE=DATE:20270111\r\nSUMMARY:Beach vacation\r\nEND:VEVENT\r\n" +
	// A one day all-day event, folded and escaped.
	"BEGIN:VEVENT\r\nUID:one-1\r\nDTSTART;VALUE=DATE:20270120\r\nDTEND;VALUE=DATE:20270121\r\nSUMMARY:Pick up the\r\n  big order\\, finally\r\nDESCRIPTION:line one\\nline two\\; done\r\n" +
	"BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT15M\r\nDESCRIPTION:ignore me\r\nEND:VALARM\r\nEND:VEVENT\r\n" +
	// A weekly series with a comma separated EXDATE, a moved instance and a
	// cancelled one.
	"BEGIN:VEVENT\r\nUID:weekly-1\r\nDTSTART;TZID=America/New_York:20270105T180000\r\nDTEND;TZID=America/New_York:20270105T230000\r\n" +
	"RRULE:FREQ=WEEKLY;BYDAY=TU;UNTIL=20270302T225959Z\r\nEXDATE;TZID=America/New_York:20270112T180000,20270119T180000\r\nSUMMARY:Climbing\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:weekly-1\r\nRECURRENCE-ID;TZID=America/New_York:20270126T180000\r\nDTSTART;TZID=America/New_York:20270127T200000\r\n" +
	"DTEND;TZID=America/New_York:20270127T210000\r\nSUMMARY:Climbing\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:weekly-1\r\nRECURRENCE-ID;TZID=America/New_York:20270202T180000\r\nSTATUS:CANCELLED\r\nDTSTART;TZID=America/New_York:20270202T180000\r\nSUMMARY:Climbing\r\nEND:VEVENT\r\n" +
	// TZID and Z times, and a midnight to midnight timed one.
	"BEGIN:VEVENT\r\nUID:tz-1\r\nDTSTART;TZID=America/Chicago:20270203T090000\r\nDURATION:PT90M\r\nSUMMARY:Call\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:z-1\r\nDTSTART:20270204T150000Z\r\nDTEND:20270204T160000Z\r\nSUMMARY:Standup\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:mid-1\r\nDTSTART;TZID=America/New_York:20270210T000000\r\nDTEND;TZID=America/New_York:20270212T000000\r\nSUMMARY:Conference\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:shift-1\r\nDTSTART:20270213T230000\r\nDTEND:20270214T070000\r\nSUMMARY:Jo night shift\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:bday-1\r\nDTSTART;VALUE=DATE:20100301\r\nRRULE:FREQ=YEARLY\r\nSUMMARY:Kim bday\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:past-1\r\nDTSTART;VALUE=DATE:20150301\r\nSUMMARY:Old thing\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:gone-1\r\nDTSTART;VALUE=DATE:20270301\r\nSTATUS:CANCELLED\r\nSUMMARY:Called off\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:bad-1\r\nDTSTART;VALUE=DATE:20270301\r\nRRULE:FREQ=MONTHLY;BYSETPOS=-1;BYDAY=FR\r\nSUMMARY:Payday\r\nEND:VEVENT\r\n" +
	"END:VCALENDAR\r\n"

func icsPost(t *testing.T, s *site, key, query, body string) (int, icsReport) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/import"+query, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+key)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	var rep icsReport
	_ = json.Unmarshal(rec.Body.Bytes(), &rep)
	return rec.Code, rep
}

func TestICSImport(t *testing.T) {
	t.Setenv("CRON_PARTNER_WORDS", " Jo ,shift")
	s, _ := newTestSite(t)
	s.store.now = func() time.Time { return at("2026-12-01 10:00") }
	key, err := s.store.NewKey("importer:calendar")
	if err != nil {
		t.Fatal(err)
	}
	jobsKey, _ := s.store.NewKey("jobs only")
	if code, _ := icsPost(t, s, jobsKey, "", icsFixture); code != http.StatusForbidden {
		t.Errorf("a jobs key got %d", code)
	}

	code, dry := icsPost(t, s, key, "?dry_run=1", icsFixture)
	if code != http.StatusOK || !dry.DryRun || dry.New != 9 || dry.Updated != 0 || dry.Skipped != 2 {
		t.Fatalf("dry run %d %+v", code, dry)
	}
	if len(dry.Flagged) != 1 || dry.Flagged[0].Title != "Payday" || !strings.Contains(dry.Flagged[0].Why, "BYSETPOS") {
		t.Errorf("flagged %+v", dry.Flagged)
	}
	if dry.Categories["off"] != 1 || dry.Categories["partner"] != 1 || dry.Categories["birthday"] != 1 || dry.Categories["event"] != 6 {
		t.Errorf("categories %v", dry.Categories)
	}
	var n int
	_ = s.store.db.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&n)
	if n != 0 {
		t.Fatalf("the dry run wrote %d events", n)
	}

	code, rep := icsPost(t, s, key, "", icsFixture)
	if code != http.StatusOK || rep.New != 9 || rep.Group == "" {
		t.Fatalf("import %d %+v", code, rep)
	}
	var groups, by int
	_ = s.store.db.QueryRow(`SELECT COUNT(DISTINCT group_id), SUM(by='import') FROM changes`).Scan(&groups, &by)
	if groups != 1 || by != 9 {
		t.Errorf("%d groups, %d changes by import", groups, by)
	}

	get := func(uid string) Event {
		t.Helper()
		ev, err := s.store.EventByUID(uid)
		if err != nil {
			t.Fatalf("%s: %v", uid, err)
		}
		return ev
	}
	type want struct {
		uid, title, start, end, st, et, rrule, cat string
		allDay                                     bool
	}
	for _, w := range []want{
		{"span-1", "Beach vacation", "2027-01-08", "2027-01-10", "", "", "", "off", true},
		{"one-1", "Pick up the big order, finally", "2027-01-20", "", "", "", "", "event", true},
		{"weekly-1", "Climbing", "2027-01-05", "", "18:00", "23:00", "FREQ=WEEKLY;BYDAY=TU;UNTIL=20270302", "event", false},
		{"tz-1", "Call", "2027-02-03", "", "10:00", "11:30", "", "event", false},
		{"z-1", "Standup", "2027-02-04", "", "10:00", "11:00", "", "event", false},
		{"mid-1", "Conference", "2027-02-10", "2027-02-11", "", "", "", "event", true},
		{"shift-1", "Jo night shift", "2027-02-13", "", "23:00", "07:00", "", "partner", false},
		{"bday-1", "Kim bday", "2010-03-01", "", "", "", "FREQ=YEARLY", "birthday", true},
	} {
		ev := get(w.uid)
		if ev.Title != w.title || ev.Start.String() != w.start || ev.End.String() != w.end || ev.StartTime != w.st ||
			ev.EndTime != w.et || ev.RRule != w.rrule || ev.Category != w.cat || ev.AllDay != w.allDay || ev.CreatedBy != "import" {
			t.Errorf("%s became %+v", w.uid, ev)
		}
	}
	if ev := get("one-1"); ev.Notes != "line one\nline two; done" {
		t.Errorf("notes %q", ev.Notes)
	}

	weekly := get("weekly-1")
	occs, _ := s.store.Occurrences(NewDate(2027, 1, 1), NewDate(2027, 3, 31))
	var dates []string
	for _, oc := range occs {
		if oc.Event.ID == weekly.ID {
			dates = append(dates, oc.Date.String()+" "+oc.StartTime)
		}
	}
	if strings.Join(dates, ",") != "2027-01-05 18:00,2027-01-27 20:00,2027-02-09 18:00,2027-02-16 18:00,2027-02-23 18:00,2027-03-02 18:00" {
		t.Errorf("weekly lands on %v", dates)
	}

	if a, _ := s.store.Alerts(get("past-1").ID); len(a) != 0 {
		t.Errorf("a past event got alerts %+v", a)
	}
	if a, _ := s.store.Alerts(get("one-1").ID); len(a) != 1 || a[0].AtTime != "06:00" {
		t.Errorf("a future event got alerts %+v", a)
	}
	if _, err := s.store.EventByUID("gone-1"); err == nil {
		t.Error("a cancelled event was imported")
	}

	code, again := icsPost(t, s, key, "", icsFixture)
	if code != http.StatusOK || again.New != 0 || again.Updated != 0 || again.Skipped != 11 {
		t.Errorf("re-import %+v", again)
	}
	var changes int
	_ = s.store.db.QueryRow(`SELECT COUNT(*) FROM changes`).Scan(&changes)
	if changes != 9 {
		t.Errorf("re-import wrote changes, %d now", changes)
	}

	edited := strings.Replace(icsFixture, "SUMMARY:Call\r\n", "SUMMARY:Call mom\r\n", 1)
	if _, rep := icsPost(t, s, key, "", edited); rep.Updated != 1 || get("tz-1").Title != "Call mom" {
		t.Errorf("an edit gave %+v", rep)
	}
}

func TestICSFrom(t *testing.T) {
	s, _ := newTestSite(t)
	s.store.now = func() time.Time { return at("2026-12-01 10:00") }
	key, _ := s.store.NewKey("importer:calendar")
	_, rep := icsPost(t, s, key, "?dry_run=1&from=2026-01-01", icsFixture)
	if rep.New != 8 || rep.Skipped != 3 {
		t.Errorf("from 2026 gave %+v", rep)
	}
}

func TestICSUpload(t *testing.T) {
	s, _ := newTestSite(t)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("ics", "cal.ics")
	_, _ = fw.Write([]byte(icsFixture))
	_ = mw.WriteField("dry_run", "1")
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Errorf("signed out upload got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.importUpload(rec, httptest.NewRequest(http.MethodPost, "/import", strings.NewReader("")))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("no file got %d", rec.Code)
	}
}

func TestICSCategory(t *testing.T) {
	partner := []string{"shift"}
	for title, want := range map[string]string{
		"Off": "off", "PTO": "off", "Office party": "event", "Store closed": "off", "Day off": "off",
		"Sam's Birthday": "birthday", "Night shift": "partner", "Kick off the project": "off", "Lunch": "event",
	} {
		if got := icsCategory(title, partner); got != want {
			t.Errorf("%q is %s, want %s", title, got, want)
		}
	}
}

func TestICSParts(t *testing.T) {
	if d, err := icsDuration("P1W2DT3H4M"); err != nil || d != 9*24*time.Hour+3*time.Hour+4*time.Minute {
		t.Errorf("duration %v %v", d, err)
	}
	if got := icsText(`a\,b\;c\nd\\e`); got != "a,b;c\nd\\e" {
		t.Errorf("unescape %q", got)
	}
}

func TestICSCaps(t *testing.T) {
	s, _ := newTestSite(t)
	key, _ := s.store.NewKey("importer:calendar")
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\n")
	for i := range icsMaxEvents + 1 {
		fmt.Fprintf(&b, "BEGIN:VEVENT\r\nUID:e%d\r\nDTSTART;VALUE=DATE:20270101\r\nSUMMARY:x\r\nEND:VEVENT\r\n", i)
	}
	b.WriteString("END:VCALENDAR\r\n")
	if code, _ := icsPost(t, s, key, "?dry_run=1", b.String()); code != http.StatusRequestEntityTooLarge {
		t.Errorf("too many events got %d", code)
	}
	huge := "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nSUMMARY:" + strings.Repeat("x", icsMaxBytes) + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	if code, _ := icsPost(t, s, key, "?dry_run=1", huge); code == http.StatusOK {
		t.Error("a file over the cap was taken")
	}
	ex := "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:ex\r\nDTSTART;VALUE=DATE:20270101\r\nRRULE:FREQ=DAILY\r\nSUMMARY:x\r\nEXDATE;VALUE=DATE:" +
		strings.TrimSuffix(strings.Repeat("20270102,", icsMaxExdates+1), ",") + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	if _, rep := icsPost(t, s, key, "?dry_run=1", ex); rep.New != 0 || rep.Skipped != 1 {
		t.Errorf("too many exdates gave %+v", rep)
	}

	// A long folded line unfolds whole.
	lines, err := icsUnfold("SUMMARY:a\r\n" + strings.Repeat(" b\r\n", 5000) + "UID:1")
	if err != nil || len(lines) != 2 || len(lines[0]) != len("SUMMARY:a")+5000 || lines[1] != "UID:1" {
		t.Errorf("unfolded %d lines, %v", len(lines), err)
	}
}
