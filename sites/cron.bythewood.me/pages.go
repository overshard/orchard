package main

import (
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"cron.bythewood.me/suite"
	"cron.bythewood.me/web"
)

func (s *site) loadTemplates() error {
	if Reloaded {
		resetAssetVersions()
	}
	t, err := template.New("").Funcs(suite.Funcs()).Funcs(template.FuncMap{
		"eastern":  s.eastern,
		"clock":    s.clock,
		"ago":      ago,
		"until":    until,
		"describe": s.describe,
		"local":    s.local,
		"asset":    assetURL,
		"comma":    comma,
		"kindName": kindName,
		"plural":   plural,
		"clip":     clip,
		"ms":       ms,
		"short":    s.short,
		"calDay":   calDay,
		"catLabel": catLabel,
		"calPair":  func(e calEntry, back string) map[string]any { return map[string]any{"E": e, "Back": back} },
		"minuteOf": func(t time.Time) int { t = t.In(s.loc); return t.Hour()*60 + t.Minute() },
		"jobListed": func(jobs []Job, id int64) bool {
			return slices.ContainsFunc(jobs, func(j Job) bool { return j.ID == id })
		},
		"snoozeTime": func(t time.Time) string {
			if sameDay(t.In(s.loc), time.Now().In(s.loc)) {
				return s.clock(t)
			}
			return s.eastern(t)
		},
	}).ParseFS(assets(), "templates/*.html")
	if err != nil {
		return err
	}
	if t, err = suite.Parse(t); err != nil {
		return err
	}
	s.tpl = t
	return nil
}

func (s *site) static() http.Handler {
	fs := web.NoDirs(http.FileServerFS(assets()))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if Reloaded {
			w.Header().Set("Cache-Control", "no-store")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		fs.ServeHTTP(w, r)
	})
}

func (s *site) render(w http.ResponseWriter, code int, name string, data map[string]any) {
	if Reloaded {
		if err := s.loadTemplates(); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
	}
	data["Source"] = sourceURL
	data["Author"] = author
	data["Year"] = time.Now().Year()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if err := s.tpl.ExecuteTemplate(w, name, data); err != nil {
		slog.Error("render", "name", name, "err", err)
	}
}

// eastern is how every time on the page reads, since every job is about
// Isaac's day.
func (s *site) eastern(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	t = t.In(s.loc)
	now := time.Now().In(s.loc)
	clock := strings.ToLower(t.Format("3:04PM"))
	switch {
	case sameDay(t, now):
		return "today " + clock
	case sameDay(t, now.AddDate(0, 0, 1)):
		return "tomorrow " + clock
	case t.Year() != now.Year():
		return t.Format("Mon Jan 2 2006 ") + clock
	}
	return t.Format("Mon Jan 2 ") + clock
}

// clock is the time of day alone, for a tile with the day beside it.
func (s *site) clock(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return strings.ToLower(t.In(s.loc).Format("3:04PM"))
}

func ms(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%dms", n)
	}
	return fmt.Sprintf("%.1fs", float64(n)/1000)
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// local is the value a datetime-local input wants.
func (s *site) local(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(s.loc).Format("2006-01-02T15:04")
}

// schedule is the API's view of when a job fires, the raw cron line, which
// callers parse.
func (s *site) schedule(j Job) string {
	if j.Once() {
		return "once"
	}
	return j.Cron
}

func (s *site) describe(j Job) string {
	if j.Once() && j.CreatedBy == "snooze" {
		return "once, snoozed"
	}
	if j.Once() {
		return "once"
	}
	return humanCron(j.Cron)
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func until(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Until(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("in %dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("in %dh", int(d.Hours()))
	}
	return fmt.Sprintf("in %dd", int(d.Hours()/24))
}

func comma(n int) string {
	str := strconv.Itoa(n)
	var out []byte
	for i, c := range []byte(str) {
		if i > 0 && (len(str)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, c)
	}
	return string(out)
}

func (s *site) root(w http.ResponseWriter, r *http.Request) {
	if s.auth.Authenticated(r) {
		s.calendarHome(w, r)
		return
	}
	s.render(w, 200, "landing.html", map[string]any{
		"Suite": suite.Page{Tool: "cron", Tabs: []suite.Tab{{Name: "home", Href: "/", On: true},
			{Name: "source", Href: sourceURL}}, Meta: "self-hosted · BSD 2-Clause",
			Right: []suite.Seg{{Text: "sign in at auth.bythewood.me"}}},
		"Ways": suite.Ways{
			Host:     "cron.bythewood.me",
			Lab:      "from code",
			Title:    "Add events without opening it",
			APITitle: "A small JSON API", APIText: "Add, change and undo events or jobs with a key from the Keys page, one key per caller and scoped to what it needs.",
			API: `<span class="a">curl</span> -H <span class="g">"Authorization: Bearer cron-…"</span> \
  cron.bythewood.me/api/events -d <span class="w">'{"title":…, "start_date":…}'</span>`,
			AgentTitle: "Ask in plain words", AgentText: "Give an agent its own key and it adds events mid conversation and says back the dates it stored.",
			Agent: `<span class="c">&gt;</span> <span class="w">remind me Saturday at 8am to water the plants</span>
<span class="g">added for Sat Dec 5 8:00am Eastern</span>`,
			RunText: "subscribe your phone to the topic.",
		},
		"Footer": suite.Footer{Tool: "cron", About: "Holds my calendar and scheduled checks and pushes them to my phone, with a snooze on every one.",
			Source: sourceURL, Author: author, Year: time.Now().Year(), Pages: []suite.Tab{{Name: "Home", Href: "/"}}},
	})
}

func (s *site) home(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.liveJobs()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	sortForAttention(jobs)
	now := time.Now()
	runs, _ := s.store.Runs(0, 12)
	recent, _ := s.store.RunsSince(now.AddDate(0, 0, -15))
	sum := summarize(jobs)
	head := template.HTML(template.HTMLEscapeString(spellNumber(sum.Active)) + " " + map[bool]string{true: "job", false: "jobs"}[sum.Active == 1])
	switch {
	case sum.Failing == 1:
		head += `, <em class="bad">one failing</em>.`
	case sum.Failing > 1:
		head += template.HTML(`, <em class="bad">` + strings.ToLower(spellNumber(sum.Failing)) + ` failing</em>.`)
	case !sum.Next.IsZero():
		head += template.HTML(`, next <em>` + template.HTMLEscapeString(until(sum.Next.NextRun)) + `</em>.`)
	default:
		head += "."
	}
	toast := ""
	for _, did := range []string{"paused", "resumed"} {
		if id, err := strconv.ParseInt(r.URL.Query().Get(did), 10, 64); err == nil {
			for _, j := range jobs {
				if j.ID == id {
					toast = capital(did) + " " + j.Name
				}
			}
		}
	}
	s.render(w, 200, "home.html", map[string]any{"Title": "Jobs", "Jobs": s.rows(jobs), "Runs": runs, "Headline": head,
		"Sum": sum, "Snoozed": len(snoozes(jobs)), "Act": s.activity(recent), "Ahead": s.ahead(jobs, now),
		"Week": s.week(jobs, now), "Toast": toast, "Suite": s.chrome("jobs", jobs)})
}

// sortForAttention puts a failing job first and a paused one last, and keeps
// the soonest to fire first within each.
func sortForAttention(jobs []Job) {
	rank := func(j Job) int {
		switch {
		case !j.Enabled:
			return 2
		case j.LastErr != "":
			return 0
		}
		return 1
	}
	slices.SortStableFunc(jobs, func(a, b Job) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return a.NextRun.Compare(b.NextRun)
	})
}

var results = []string{"failed", "pushed", "quiet", "missed"}

func (s *site) runsPage(w http.ResponseWriter, r *http.Request) {
	f := RunFilter{Limit: 200, Result: r.URL.Query().Get("result")}
	f.Job, _ = strconv.ParseInt(r.URL.Query().Get("job"), 10, 64)
	if !slices.Contains(results, f.Result) {
		f.Result = ""
	}
	runs, err := s.store.FindRuns(f)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	jobs, _ := s.liveJobs()
	jobName := ""
	for _, j := range jobs {
		if j.ID == f.Job {
			jobName = j.Name
		}
	}
	if jobName == "" && f.Job > 0 && len(runs) > 0 {
		jobName = runs[0].Name
	}
	failed := 0
	for _, r := range runs {
		if res := r.Result(); res == "failed" || res == "missed" {
			failed++
		}
	}
	head := template.HTML(template.HTMLEscapeString(spellNumber(len(runs))) + map[bool]string{true: " run", false: " runs"}[len(runs) == 1])
	switch {
	case f.Result != "" || f.Job > 0:
		head += "."
	case failed > 0:
		head += template.HTML(`, <em class="bad">` + template.HTMLEscapeString(strings.ToLower(spellNumber(failed))) + ` failed or missed</em>.`)
	case len(runs) > 0:
		head += ", none failed."
	default:
		head += "."
	}
	s.render(w, 200, "runs.html", map[string]any{"Title": "Runs", "Runs": runs, "Headline": head, "Filter": f,
		"Results": results, "JobName": jobName, "Jobs": jobs, "Suite": s.chrome("runs", jobs)})
}

// form reads the job form into an Input. Plain words in When win, and
// otherwise the schedule radio decides which of the two advanced fields counts.
func form(r *http.Request) Input {
	str := func(k string) *string { v := r.FormValue(k); return &v }
	in := Input{Name: str("name"), Kind: str("kind"), Title: str("title"), Message: str("message"),
		Priority: str("priority"), Link: str("link")}
	if strings.TrimSpace(r.FormValue("when")) != "" {
		in.When = str("when")
	} else if r.FormValue("schedule") == "repeat" {
		in.Cron = str("cron")
		if strings.TrimSpace(*in.Cron) == "" {
			in.At = new(string)
		}
	} else {
		in.At, in.Cron = str("at"), new(string)
	}
	enabled := r.FormValue("enabled") == "on"
	in.Enabled = &enabled
	return in
}

var examples = []string{"every weekday at 7:30am", "sat 8am", "every 4 hours", "on the 1st every 3 months at 9am",
	"mon and thu at 8pm", "tomorrow at 3pm", "in 2 hours", "dec 24 at 9am", "every evening"}

// jobForm renders the form. when is what was typed in the When box, kept so a
// refused save doesn't lose it.
func (s *site) jobForm(w http.ResponseWriter, code int, j Job, errText string, when ...string) {
	var runs []Run
	var ticks []tick
	if j.ID > 0 {
		runs, _ = s.store.Runs(j.ID, 30)
		last := runs[:min(len(runs), tickCount)]
		rev := make([]Run, len(last))
		for i, r := range last {
			rev[len(last)-1-i] = r
		}
		ticks = s.ticks(rev)
	}
	title := "New job"
	if j.ID > 0 {
		title = "Job"
	}
	jobs, _ := s.liveJobs()
	s.render(w, code, "job.html", map[string]any{
		"Title": title, "Job": j, "Runs": runs, "Error": errText, "Priorities": priorities, "Upcoming": s.upcoming(j, 8),
		"Repeat": j.Cron != "", "Kind": j.Kind, "Suite": s.chrome("jobs", jobs), "Ticks": ticks,
		"Snoozed": snoozes(jobs)[j.ID], "When": strings.Join(when, ""), "Examples": examples, "Now": time.Now().In(s.loc),
	})
}

func (s *site) newJobPage(w http.ResponseWriter, r *http.Request) {
	j := Job{Kind: "notify", Priority: "default", Enabled: true,
		At: time.Now().In(s.loc).Add(time.Hour).Truncate(time.Hour)}
	if r.URL.Query().Get("kind") == "prompt" {
		j.Kind = "prompt"
	}
	s.jobForm(w, 200, j, "")
}

// notFound is the suite's 404, except under /api/ where the caller is a program.
func (s *site) notFound(w http.ResponseWriter, r *http.Request, why string) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Cache-Control", "no-store")
		fail(w, http.StatusNotFound, errors.New("no such endpoint"))
		return
	}
	s.render(w, http.StatusNotFound, "notfound.html", map[string]any{"Title": "Not found",
		"Suite": suite.Page{Tool: "cron", SignedIn: s.auth.Authenticated(r), Source: sourceURL, Author: author, Year: time.Now().Year()}, "Why": why})
}

func (s *site) pathJob(w http.ResponseWriter, r *http.Request) (Job, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	j, err := s.store.Job(id)
	if err != nil {
		s.notFound(w, r, "That job fired and was removed, or never was.")
		return j, false
	}
	return j, true
}

func (s *site) jobPage(w http.ResponseWriter, r *http.Request) {
	if j, ok := s.pathJob(w, r); ok {
		s.jobForm(w, 200, j, "")
	}
}

func (s *site) jobCreate(w http.ResponseWriter, r *http.Request) {
	j, err := s.create(form(r), "web")
	if err != nil {
		s.jobForm(w, 400, j, err.Error(), r.FormValue("when"))
		return
	}
	http.Redirect(w, r, "/jobs", http.StatusSeeOther)
}

func (s *site) jobSave(w http.ResponseWriter, r *http.Request) {
	j, ok := s.pathJob(w, r)
	if !ok {
		return
	}
	if j, err := s.save(j, form(r)); err != nil {
		s.jobForm(w, 400, j, err.Error(), r.FormValue("when"))
		return
	}
	http.Redirect(w, r, "/jobs", http.StatusSeeOther)
}

func (s *site) jobRunNow(w http.ResponseWriter, r *http.Request) {
	if j, ok := s.pathJob(w, r); ok {
		s.runNow(r.Context(), j)
		http.Redirect(w, r, "/jobs/"+strconv.FormatInt(j.ID, 10), http.StatusSeeOther)
	}
}

func (s *site) jobToggle(w http.ResponseWriter, r *http.Request) {
	j, ok := s.pathJob(w, r)
	if !ok {
		return
	}
	enabled := !j.Enabled
	if _, err := s.save(j, Input{Enabled: &enabled}); err != nil {
		s.jobForm(w, 400, j, err.Error())
		return
	}
	http.Redirect(w, r, "/jobs", http.StatusSeeOther)
}

func (s *site) jobDelete(w http.ResponseWriter, r *http.Request) {
	if j, ok := s.pathJob(w, r); ok {
		_ = s.store.Delete(j.ID)
		s.sched.Wake()
		http.Redirect(w, r, "/jobs", http.StatusSeeOther)
	}
}

const newKeyCookie = "new_key"

func (s *site) keysPage(w http.ResponseWriter, r *http.Request) {
	keys, err := s.store.Keys()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	// Shown once, on the redirect after it's made, since only a hash is kept.
	fresh := ""
	if c, err := r.Cookie(newKeyCookie); err == nil {
		fresh = c.Value
		http.SetCookie(w, &http.Cookie{Name: newKeyCookie, Path: "/keys", Secure: true, HttpOnly: true,
			SameSite: http.SameSiteStrictMode, MaxAge: -1})
	}
	jobs, _ := s.liveJobs()
	head := template.HTML(template.HTMLEscapeString(spellNumber(len(keys))) + map[bool]string{true: " key", false: " keys"}[len(keys) == 1] + ", <em>one per caller</em>.")
	s.render(w, 200, "keys.html", map[string]any{"Title": "Keys & import", "Keys": keys, "Fresh": fresh, "Headline": head,
		"Scopes": KeyScopes, "Suite": s.chrome("keys", jobs)})
}

func (s *site) keyCreate(w http.ResponseWriter, r *http.Request) {
	name, scope := strings.TrimSpace(r.FormValue("name")), r.FormValue("scope")
	if scope != "" {
		name += ":" + scope
	}
	secret, err := s.store.NewKey(name)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: newKeyCookie, Value: secret, Path: "/keys", Secure: true,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 60})
	http.Redirect(w, r, "/keys", http.StatusSeeOther)
}

func (s *site) keyDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_ = s.store.DeleteKey(id)
	http.Redirect(w, r, "/keys", http.StatusSeeOther)
}
