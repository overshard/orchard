package main

import (
	"net/http"
	"strconv"
	"time"

	"cron.bythewood.me/suite"
)

// suiteState is cron's entry in the merged index, the calendar's pages, every
// job and whether its last run failed.
func (s *site) suiteState(r *http.Request) suite.State {
	jobs, err := s.store.Jobs()
	if err != nil {
		return suite.State{Tool: "cron", Note: "couldn't read the jobs"}
	}
	sortForAttention(jobs)
	base := "https://cron.bythewood.me"
	st := suite.State{Tool: "cron", Level: "ok", Items: []suite.Item{
		{Kind: "page", Name: "calendar", Href: base + "/", Note: "the month, with events, todos, birthdays, time off and shifts"},
		{Kind: "page", Name: "todos", Href: base + "/#todos", Note: "todos with no date yet"},
		{Kind: "page", Name: "new event", Href: base + "/events/new", Note: "an event, todo, birthday or shift with its alerts"},
		{Kind: "page", Name: "jobs", Href: base + "/jobs", Note: "scheduled checks, quotes and fixed pushes"},
		{Kind: "page", Name: "runs", Href: base + "/runs", Note: "every push and run, newest first"},
		{Kind: "page", Name: "new reminder", Href: base + "/jobs/new", Note: "a job that pushes fixed text, off the calendar"},
		{Kind: "page", Name: "new check", Href: base + "/jobs/new?kind=prompt", Note: "the model looks something up"},
		{Kind: "page", Name: "keys", Href: base + "/keys", Note: "tokens for the api and calendar import"},
		{Kind: "action", Name: "new event", Href: base + "/events/new", Note: "an event, todo, birthday or shift with its alerts"},
		{Kind: "action", Name: "new reminder", Href: base + "/jobs/new", Note: "a job that pushes fixed text, off the calendar"},
		{Kind: "action", Name: "new check", Href: base + "/jobs/new?kind=prompt", Note: "the model looks something up"},
	}}
	for _, j := range jobs {
		id := strconv.FormatInt(j.ID, 10)
		page := base + "/jobs/" + id
		if j.Enabled {
			st.Items = append(st.Items, suite.Item{Kind: "action", Name: "pause " + j.Name, Href: page, Post: "/jobs/" + id + "/pause", Note: s.describe(j)})
		} else {
			st.Items = append(st.Items, suite.Item{Kind: "action", Name: "resume " + j.Name, Href: page, Post: "/jobs/" + id + "/resume", Note: "paused"})
		}
		if j.Kind == "prompt" {
			st.Items = append(st.Items, suite.Item{Kind: "action", Name: "try " + j.Name + " without sending", Href: page + "#try", Note: "shows the push it would send"})
		}
	}
	for _, j := range jobs {
		it := suite.Item{Kind: kindName(j.Kind), Name: j.Name, Href: base + "/jobs/" + strconv.FormatInt(j.ID, 10)}
		switch {
		case !j.Enabled:
			it.Note = "paused"
		case j.LastErr != "":
			it.Level, it.Note = "bad", "failed · "+clip(j.LastErr, 80)
			st.Count++
		default:
			it.Note = s.describe(j) + " · next " + until(j.NextRun)
		}
		st.Items = append(st.Items, it)
	}
	sum := summarize(jobs)
	st.Note = plural(sum.Active, "job", "jobs") + " on"
	if st.Count > 0 {
		st.Level = "bad"
		st.Note = plural(st.Count, "job", "jobs") + " failing"
	}
	if od, err := s.store.OpenOverdue(DateOf(time.Now().In(s.loc))); err == nil && len(od) > 0 {
		st.Note = plural(len(od), "todo", "todos") + " overdue · " + st.Note
	}
	return st
}
