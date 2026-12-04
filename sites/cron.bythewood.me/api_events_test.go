package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// apiEvNow is the fixed now every event API test runs at, so dates in 2030
// stay ahead and "today" is the same day the handler read.
var apiEvNow = at("2026-12-01 10:00")

func apiEvCaller(t *testing.T, s *site) func(method, path, body, key string) *httptest.ResponseRecorder {
	s.store.now = func() time.Time { return apiEvNow }
	h := s.routes()
	return func(method, path, body, key string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
}

func apiEvBody(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("%v in %s", err, w.Body)
	}
}

func TestKeyScopes(t *testing.T) {
	s, _ := newTestSite(t)
	call := apiEvCaller(t, s)
	jobs, _ := s.store.NewKey("script")
	cal, err := s.store.NewKey("claude:calendar")
	if err != nil {
		t.Fatal(err)
	}
	all, _ := s.store.NewKey("laptop : all")
	if _, err := s.store.NewKey("claude:calender"); err == nil {
		t.Error("a misspelt scope was taken")
	}
	if _, err := s.store.NewKey(":all"); err == nil {
		t.Error("a key with only a scope was taken")
	}

	cases := []struct {
		key, path string
		want      int
	}{
		{jobs, "/api/jobs", 200}, {jobs, "/api/events", 403},
		{cal, "/api/jobs", 403}, {cal, "/api/events", 200}, {cal, "/api/changes", 200},
		{all, "/api/jobs", 200}, {all, "/api/events", 200},
	}
	for _, c := range cases {
		if w := call("GET", c.path, "", c.key); w.Code != c.want {
			t.Errorf("%s got %d, want %d: %s", c.path, w.Code, c.want, w.Body)
		}
	}
	keys, _ := s.store.Keys()
	if len(keys) != 3 || keys[0].Scope != "jobs" || keys[1].Name != "claude" || keys[1].Scope != "calendar" || keys[2].Name != "laptop" {
		t.Errorf("keys %+v", keys)
	}
	if k, ok := s.store.Authenticate(cal); !ok || k.Name != "claude" || !k.Can("calendar") || k.Can("jobs") {
		t.Errorf("authenticated as %+v", k)
	}
}

func TestEventAPIParse(t *testing.T) {
	s, _ := newTestSite(t)
	key, _ := s.store.NewKey("claude:calendar")
	call := apiEvCaller(t, s)

	w := call("POST", "/api/events/parse", `{"text":"water the plants every saturday"}`, key)
	var p apiEvParseJSON
	apiEvBody(t, w, &p)
	if w.Code != 200 || len(p.Problems) != 0 || p.Event == nil || *p.Event.RRule != "FREQ=WEEKLY;BYDAY=SA" || len(p.Next) != 4 {
		t.Fatalf("parse %d %s", w.Code, w.Body)
	}
	for _, oc := range p.Next {
		if d, _ := ParseDate(oc.Date); d.Weekday() != time.Saturday {
			t.Errorf("%s isn't a saturday", oc.Date)
		}
	}
	if !p.DefaultAlerts || len(p.Alerts) != 1 || p.Say == "" {
		t.Errorf("alerts %+v say %q", p.Alerts, p.Say)
	}
	if n, _ := s.store.Changes(10); len(n) != 0 {
		t.Error("parse wrote something")
	}

	w = call("POST", "/api/events/parse", `{"text":"todo renew the passport"}`, key)
	apiEvBody(t, w, &p)
	if len(p.Problems) != 0 || p.Event == nil || *p.Event.Start != "" || *p.Event.Category != "todo" || len(p.Next) != 0 {
		t.Errorf("a todo with no date %s", w.Body)
	}
	for _, tok := range p.Tokens {
		if tok.End > len("todo renew the passport") {
			t.Errorf("a token past the words %+v", tok)
		}
	}

	w = call("POST", "/api/events/parse", `{"text":"something sometime"}`, key)
	p = apiEvParseJSON{}
	apiEvBody(t, w, &p)
	if w.Code != 200 || len(p.Problems) == 0 || p.Event != nil {
		t.Errorf("no date %s", w.Body)
	}
}

func TestEventAPI(t *testing.T) {
	s, _ := newTestSite(t)
	key, _ := s.store.NewKey("claude:calendar")
	call := apiEvCaller(t, s)

	body := `{"uid":"dentist-1","title":"Dentist","start":"2030-03-05","start_time":"3pm","end_time":"16:00","notes":"bring the card"}`
	w := call("POST", "/api/events", body, key)
	var res apiEvResult
	apiEvBody(t, w, &res)
	if w.Code != 201 || !res.Created || res.Event.StartTime != "15:00" || res.Event.CreatedBy != "claude" || res.Group == "" {
		t.Fatalf("create %d %s", w.Code, w.Body)
	}
	if len(res.Next) != 1 || res.Next[0].Date != "2030-03-05" || !strings.Contains(res.Say, "Dentist on Tue Mar 5, 2030 from 3pm to 4pm") {
		t.Errorf("echo %+v %q", res.Next, res.Say)
	}
	id := "/api/events/" + itoa(res.Event.ID)
	w = call("POST", "/api/events", body, key)
	var again apiEvResult
	apiEvBody(t, w, &again)
	if w.Code != 200 || again.Created || again.Event.ID != res.Event.ID {
		t.Errorf("a retry with the same uid %d %s", w.Code, w.Body)
	}
	if occs, _ := s.store.Search("dentist", NewDate(2030, 3, 1), NewDate(2030, 3, 31), ""); len(occs) != 1 {
		t.Errorf("a retry made %d dentists", len(occs))
	}

	if w := call("POST", "/api/events", `{"text":"lunch with sam"}`, key); w.Code != 422 || !strings.Contains(w.Body.String(), "needs a date") {
		t.Errorf("text with problems %d %s", w.Code, w.Body)
	}
	if w := call("POST", "/api/events", `{"title":"x","start":"2030-13-01"}`, key); w.Code != 400 {
		t.Errorf("a bad date %d", w.Code)
	}
	if w := call("POST", "/api/events", `{"title":"x","start":"2030-01-01","when":"now"}`, key); w.Code != 400 {
		t.Errorf("an unknown field %d", w.Code)
	}

	w = call("POST", "/api/events", `{"text":"bins every tuesday","uid":"bins","alerts":[],"exdates":["2030-01-08"],"start":"2030-01-01"}`, key)
	apiEvBody(t, w, &res)
	if w.Code != 201 || res.Event.RRule != "FREQ=WEEKLY;BYDAY=TU" || len(res.Alerts) != 0 || !strings.Contains(res.Say, "no alerts") {
		t.Fatalf("create from text %d %s", w.Code, w.Body)
	}
	bins := res.Event
	w = call("GET", "/api/events?q=bins&from=2030-01-01&to=2030-01-31", "", key)
	var list struct{ Occurrences []apiEvOcc }
	apiEvBody(t, w, &list)
	if len(list.Occurrences) != 4 || list.Occurrences[1].Date != "2030-01-15" || list.Occurrences[0].EventID != bins.ID {
		t.Errorf("search skipped the wrong week %+v", list.Occurrences)
	}

	if w := call("PATCH", id, `{"title":"Dentist cleaning"}`, key); w.Code != 400 {
		t.Errorf("a patch with no version %d", w.Code)
	}
	if w := call("PATCH", id, `{"title":"Dentist cleaning","version":99}`, key); w.Code != 409 {
		t.Errorf("a stale patch %d", w.Code)
	}
	w = call("PATCH", id, `{"title":"Dentist cleaning","all_day":true,"version":`+itoa(int64(again.Event.Version))+`}`, key)
	apiEvBody(t, w, &res)
	if w.Code != 200 || res.Event.Title != "Dentist cleaning" || !res.Event.AllDay || res.Event.StartTime != "" || res.Event.Notes != "bring the card" {
		t.Errorf("patch %d %s", w.Code, w.Body)
	}

	binsPath := "/api/events/" + itoa(bins.ID)
	if w := call("POST", binsPath+"/occ/2030-01-09", `{"action":"skip"}`, key); w.Code != 422 {
		t.Errorf("skipping a date it doesn't land on %d", w.Code)
	}
	if w := call("POST", binsPath+"/occ/2030-01-15", `{"action":"done"}`, key); w.Code != 400 || !strings.Contains(w.Body.String(), "todo") {
		t.Errorf("done on an event that isn't a todo %d %s", w.Code, w.Body)
	}
	w = call("POST", binsPath+"/occ/2030-01-15", `{"action":"move","to":"2030-01-16"}`, key)
	apiEvBody(t, w, &res)
	if w.Code != 200 || len(res.Overrides) != 2 {
		t.Errorf("move %d %s", w.Code, w.Body)
	}

	w = call("GET", "/api/changes", "", key)
	var cs struct{ Changes []apiEvChange }
	apiEvBody(t, w, &cs)
	if len(cs.Changes) == 0 || cs.Changes[0].Action != "move" || cs.Changes[0].By != "claude" {
		t.Fatalf("changes %s", w.Body)
	}
	if w := call("POST", "/api/changes/"+itoa(cs.Changes[0].ID)+"/undo", "", key); w.Code != 200 {
		t.Errorf("undo %d %s", w.Code, w.Body)
	}
	if ov, _ := s.store.Overrides(bins.ID); len(ov) != 1 {
		t.Errorf("the move is still there after undo %+v", ov)
	}

	if w := call("DELETE", id, "", key); w.Code != 200 {
		t.Errorf("delete %d", w.Code)
	}
	if w := call("GET", id, "", key); w.Code != 404 {
		t.Errorf("a deleted event answered %d", w.Code)
	}
}

func TestEventAPIUndatedTodo(t *testing.T) {
	s, _ := newTestSite(t)
	key, _ := s.store.NewKey("claude:calendar")
	call := apiEvCaller(t, s)
	w := call("POST", "/api/events", `{"text":"todo call the bank"}`, key)
	var res apiEvResult
	apiEvBody(t, w, &res)
	if w.Code != 201 || !res.Event.Start.IsZero() || len(res.Alerts) != 0 || !strings.Contains(res.Say, "with no date") {
		t.Fatalf("undated todo %d %s", w.Code, w.Body)
	}
	id := itoa(res.Event.ID)
	if w := call("POST", "/api/events", `{"title":"Lunch","category":"event"}`, key); w.Code != 400 {
		t.Errorf("an event with no date %d %s", w.Code, w.Body)
	}

	var list struct {
		Occurrences []apiEvOcc
		Undated     []apiEvUndated
	}
	apiEvBody(t, call("GET", "/api/events?category=todo", "", key), &list)
	if len(list.Occurrences) != 0 || len(list.Undated) != 1 || list.Undated[0].Title != "Call the bank" || list.Undated[0].Done {
		t.Fatalf("list %+v", list)
	}
	list.Undated = nil
	apiEvBody(t, call("GET", "/api/events?category=event", "", key), &list)
	if len(list.Undated) != 0 {
		t.Errorf("undated todos under events %+v", list.Undated)
	}

	w = call("POST", "/api/events/"+id+"/done", "", key)
	res = apiEvResult{}
	apiEvBody(t, w, &res)
	if w.Code != 200 || len(res.Overrides) != 1 || !res.Overrides[0].Done || res.Group == "" {
		t.Fatalf("done %d %s", w.Code, w.Body)
	}
	list.Undated = nil
	apiEvBody(t, call("GET", "/api/events?q=bank", "", key), &list)
	if len(list.Undated) != 1 || !list.Undated[0].Done || list.Undated[0].DoneAt == "" {
		t.Errorf("done list %+v", list.Undated)
	}
	if w := call("POST", "/api/changes/group/"+res.Group+"/undo", "", key); w.Code != 200 {
		t.Errorf("undo done %d %s", w.Code, w.Body)
	}
	if u, _ := s.store.Undated(); len(u) != 1 || u[0].Done {
		t.Errorf("after undo %+v", u)
	}

	w = call("GET", "/api/events/"+id, "", key)
	apiEvBody(t, w, &res)
	date := DateOf(apiEvNow.In(ny)).AddDays(3).String()
	w = call("PATCH", "/api/events/"+id, `{"start":"`+date+`","version":`+itoa(int64(res.Event.Version))+`}`, key)
	res = apiEvResult{}
	apiEvBody(t, w, &res)
	if w.Code != 200 || res.Event.Start.String() != date || len(res.Alerts) != 1 || res.Alerts[0].AtTime != "06:00" || len(res.Next) != 1 {
		t.Fatalf("given a date %d %s", w.Code, w.Body)
	}
	if w := call("POST", "/api/events/"+id+"/done", "", key); w.Code != 422 {
		t.Errorf("done on a dated todo %d %s", w.Code, w.Body)
	}
}

func TestEventAPITodo(t *testing.T) {
	s, _ := newTestSite(t)
	key, _ := s.store.NewKey("claude:calendar")
	call := apiEvCaller(t, s)
	w := call("POST", "/api/events", `{"text":"todo call the bank today"}`, key)
	var res apiEvResult
	apiEvBody(t, w, &res)
	today := DateOf(apiEvNow.In(ny)).String()
	if w.Code != 201 || res.Event.Category != "todo" || res.Event.Start.String() != today {
		t.Fatalf("todo %d %s", w.Code, w.Body)
	}
	path := "/api/events/" + itoa(res.Event.ID) + "/occ/" + today
	w = call("POST", path, `{"action":"done"}`, key)
	apiEvBody(t, w, &res)
	if w.Code != 200 || len(res.Overrides) != 1 || !res.Overrides[0].Done {
		t.Errorf("done %d %s", w.Code, w.Body)
	}
	if w := call("POST", path, `{"action":"undone"}`, key); w.Code != 200 || strings.Contains(w.Body.String(), `"done": true`) {
		t.Errorf("undone %d %s", w.Code, w.Body)
	}
}

func TestEventAPIBatch(t *testing.T) {
	s, _ := newTestSite(t)
	key, _ := s.store.NewKey("claude:all")
	call := apiEvCaller(t, s)
	shifts := `[{"uid":"shift-1","title":"Shift","category":"partner","start":"2030-02-01","start_time":"23:00","end_time":"07:00"},
		{"uid":"shift-2","text":"shift on feb 3 2030 11p to 7a","category":"partner"}`

	w := call("POST", "/api/events/batch", `{"events":`+shifts+`,{"title":"bad","start":"soon"}]}`, key)
	if w.Code != 422 || !strings.Contains(w.Body.String(), `"index": 2`) {
		t.Errorf("a bad entry %d %s", w.Code, w.Body)
	}
	w = call("POST", "/api/events/batch", `{"dry_run":true,"events":`+shifts+`]}`, key)
	var dry struct{ Events []apiEvResult }
	apiEvBody(t, w, &dry)
	if w.Code != 200 || len(dry.Events) != 2 || dry.Events[0].Would != "create" || !strings.Contains(dry.Events[1].Say, "from 11pm to 7am the next day") {
		t.Errorf("dry run %d %s", w.Code, w.Body)
	}
	if n, _ := s.store.Changes(10); len(n) != 0 {
		t.Fatal("something was saved before the batch ran")
	}

	w = call("POST", "/api/events/batch", `{"events":`+shifts+`]}`, key)
	var done struct {
		Group  string
		Events []apiEvResult
	}
	apiEvBody(t, w, &done)
	if w.Code != 201 || done.Group == "" || len(done.Events) != 2 || done.Events[1].Event.Start.String() != "2030-02-03" {
		t.Fatalf("batch %d %s", w.Code, w.Body)
	}
	w = call("POST", "/api/events/batch", `{"events":`+shifts+`]}`, key)
	done.Events = nil
	apiEvBody(t, w, &done)
	if occs, _ := s.store.Occurrences(NewDate(2030, 2, 1), NewDate(2030, 2, 28)); len(occs) != 2 || done.Events[0].Created {
		t.Errorf("sending the batch twice made %d shifts", len(occs))
	}
	if w := call("POST", "/api/changes/group/"+done.Group+"/undo", "", key); w.Code != 200 {
		t.Errorf("undo group %d %s", w.Code, w.Body)
	}
	if _, err := s.store.EventByUID("shift-1"); err != nil {
		t.Error("undoing the second send removed the shifts the first one made")
	}
}

func TestEventAPIFixes(t *testing.T) {
	s, _ := newTestSite(t)
	key, _ := s.store.NewKey("claude:calendar")
	call := apiEvCaller(t, s)
	var res apiEvResult

	// Moving a date by its start alone keeps it as long.
	w := call("POST", "/api/events", `{"uid":"gym","title":"Gym","start_date":"2030-01-01","start_time":"15:00","end_time":"16:30","rrule":"FREQ=WEEKLY"}`, key)
	apiEvBody(t, w, &res)
	if w.Code != 201 || res.Event.Start.String() != "2030-01-01" {
		t.Fatalf("start_date create %d %s", w.Code, w.Body)
	}
	gym := "/api/events/" + itoa(res.Event.ID)
	w = call("POST", gym+"/occ/2030-01-08", `{"action":"move","start_time":"23:00"}`, key)
	apiEvBody(t, w, &res)
	if len(res.Overrides) != 1 || res.Overrides[0].MovedStart != "23:00" || res.Overrides[0].MovedEnd != "00:30" {
		t.Errorf("moved %+v", res.Overrides)
	}

	// Saving over by uid replaces the exdates, and a timed event made all day
	// gets alerts that fit.
	w = call("POST", "/api/events", `{"uid":"bins","title":"Bins","start":"2030-01-01","rrule":"FREQ=WEEKLY","exdates":["2030-01-08","2030-01-15"]}`, key)
	apiEvBody(t, w, &res)
	w = call("POST", "/api/events", `{"uid":"bins","title":"Bins","start":"2030-01-01","rrule":"FREQ=WEEKLY","exdates":["2030-01-22"]}`, key)
	apiEvBody(t, w, &res)
	if ov, _ := s.store.Overrides(res.Event.ID); len(ov) != 1 || ov[0].Orig != dt("2030-01-22") {
		t.Errorf("exdates after a save over %+v", ov)
	}
	dry := `{"dry_run":true,"events":[{"uid":"gym","title":"Gym","start":"2030-01-01","rrule":"FREQ=WEEKLY","all_day":true}]}`
	w = call("POST", "/api/events/batch", dry, key)
	var batch struct{ Events []apiEvResult }
	apiEvBody(t, w, &batch)
	if w.Code != 200 || len(batch.Events) != 1 || len(batch.Events[0].Alerts) != 1 || batch.Events[0].Alerts[0].AtTime != "06:00" {
		t.Fatalf("dry run %d %s", w.Code, w.Body)
	}
	w = call("POST", "/api/events", `{"uid":"gym","title":"Gym","start":"2030-01-01","rrule":"FREQ=WEEKLY","all_day":true}`, key)
	apiEvBody(t, w, &res)
	if w.Code != 200 || len(res.Alerts) != 1 || res.Alerts[0].AtTime != "06:00" {
		t.Errorf("save over onto all day %d %s", w.Code, w.Body)
	}

	// An undated todo's parse shows no alerts.
	var p apiEvParseJSON
	apiEvBody(t, call("POST", "/api/events/parse", `{"text":"todo call the bank"}`, key), &p)
	if len(p.Alerts) != 0 || p.DefaultAlerts {
		t.Errorf("undated parse alerts %+v %v", p.Alerts, p.DefaultAlerts)
	}

	if w := call("POST", "/api/changes/group/nope/undo", "", key); w.Code != 404 {
		t.Errorf("a missing group answered %d", w.Code)
	}
}

func TestEventSayLines(t *testing.T) {
	s, _ := newTestSite(t)
	now := apiEvNow
	day := func(d Date) string { return d.utc().Format("Mon Jan 2") }
	if got := apiEvSayRule("FREQ=MONTHLY;BYDAY=MO", day); got != "every Mon" {
		t.Errorf("monthly on mondays reads %q", got)
	}
	if got := apiEvSayRule("FREQ=MONTHLY;BYDAY=2TH,4TH", day); got != "the second Thu and the fourth Thu of every month" {
		t.Errorf("2nd and 4th reads %q", got)
	}
	trip := Event{Title: "Cabin", Start: dt("2027-01-01"), End: dt("2027-01-03"), RRule: "FREQ=YEARLY"}
	if got := s.apiEvSay(trip, nil, nil, now); !strings.Contains(got, "3 days each time") {
		t.Errorf("a repeating span reads %q", got)
	}
	same := Event{Title: "Blip", Start: dt("2027-01-01"), StartTime: "09:00", EndTime: "09:00"}
	if got := s.apiEvSay(same, nil, nil, now); strings.Contains(got, "next day") {
		t.Errorf("equal times read %q", got)
	}
}
