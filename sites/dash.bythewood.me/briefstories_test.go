package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func st(source, lean, title string, minsAgo int) story {
	base := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	return story{title: title, url: "https://" + strings.ToLower(source) + ".test/" + titleKey(title),
		source: source, lean: lean, at: base.Add(-time.Duration(minsAgo) * time.Minute), words: significant(title)}
}

// The event three outlets carried outranks a newer one only one did, since
// coverage is the ranking and recency only breaks ties.
func TestClusterRanksByOutlets(t *testing.T) {
	all := []story{
		st("FOX", "R", "Senate passes stopgap spending bill to avert shutdown", 60),
		st("NPR", "L", "Senate passes stopgap spending bill, averting a shutdown", 50),
		st("AP", "C", "Senate passes stopgap bill to avert government shutdown", 40),
		st("CBS", "L", "Wildfire forces evacuations in Southern California", 5),
	}
	out := clusterStories(all, 10)
	if len(out) != 2 {
		t.Fatalf("want 2 events, got %d", len(out))
	}
	if len(out[0].outlets()) != 3 {
		t.Errorf("want the shutdown story first with 3 outlets, got %v", out[0].outlets())
	}
	if out[0].lead().source != "AP" {
		t.Errorf("want the center outlet's telling, got %s", out[0].lead().source)
	}
}

// One outlet folds the ICC sanctions into its Nobel headline, and that headline
// mustn't speak for the event.
func TestLeadIsTheTitleTheOthersShare(t *testing.T) {
	c := cluster{stories: []story{
		st("CBS", "L", `Nobel Peace Prize awarded to former ICC judge Navanethem "Navi" Pillay`, 50),
		st("REUTERS", "C", "Former ICC judge Navi Pillay wins 2026 Nobel Peace Prize", 45),
		st("FOX", "R", "Nobel Peace Prize awarded to UN jurist who accused Israel of committing genocide in Gaza", 40),
		st("HILL", "C", "US sanctions global court as judge awarded Nobel Peace Prize", 35),
		st("REUTERS", "C", "EXCLUSIVE US imposes sanctions on International Criminal Court, hours after former judge wins Nobel", 30),
		st("BBC", "C", "Navi Pillay, former UN human rights chief, wins Nobel Peace Prize", 25),
		st("NPR", "L", "South African human rights lawyer Navi Pillay wins the Nobel Peace Prize", 20),
	}}
	if got := c.lead().title; !strings.Contains(got, "Pillay") {
		t.Errorf("want a title naming Pillay, got %q", got)
	}
}

func TestCiteCountsSidesAndPutsCenterFirst(t *testing.T) {
	events := clusterStories([]story{
		st("FOX", "R", "Senate passes stopgap spending bill to avert shutdown", 60),
		st("NPR", "L", "Senate passes stopgap spending bill, averting a shutdown", 50),
		st("AP", "C", "Senate passes stopgap bill to avert government shutdown", 40),
	}, 10)

	pt := cite(events, []int{1, 1, 9, 0})
	if pt.Coverage != "L1 C1 R1" {
		t.Errorf("coverage %q", pt.Coverage)
	}
	if len(pt.Links) != 3 || pt.Links[0].Source != "AP" {
		t.Errorf("links %+v", pt.Links)
	}
	if pt.Note != "" {
		t.Errorf("a story all sides carried was flagged %q", pt.Note)
	}
}

// One side alone covering a story is marked and kept, never dropped.
func TestCiteFlagsOneSidedCoverage(t *testing.T) {
	right := clusterStories([]story{
		st("FOX", "R", "Border crossings fall to lowest level in decades", 30),
		st("EXAMINER", "R", "Border crossings fall to lowest level in decades, data shows", 20),
	}, 10)
	if got := cite(right, []int{1}).Note; got != "RIGHT-LEANING OUTLETS ONLY" {
		t.Errorf("right only: %q", got)
	}

	left := clusterStories([]story{
		st("NPR", "L", "Report finds climate funding cuts hit rural towns hardest", 30),
		st("PBS", "L", "Climate funding cuts hit rural towns hardest, report finds", 20),
	}, 10)
	if got := cite(left, []int{1}).Note; got != "LEFT-LEANING OUTLETS ONLY" {
		t.Errorf("left only: %q", got)
	}

	single := clusterStories([]story{st("FOX", "R", "Border crossings fall to lowest level in decades", 30)}, 10)
	if got := cite(single, []int{1}).Note; got != "" {
		t.Errorf("one outlet is not a blindspot, got %q", got)
	}
}

// The model is handed outlet names and never their lean, since a model told
// which side a story came from starts writing about the sides.
func TestClusterListLeavesLeanOut(t *testing.T) {
	events := clusterStories([]story{st("FOX", "R", "Senate passes stopgap spending bill", 60)}, 10)
	list := clusterList(events, time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC))
	if !strings.HasPrefix(list, "[1] 1 outlet (FOX), 1h ago: Senate passes") {
		t.Errorf("list %q", list)
	}
	for _, word := range []string{"right", "left", "lean", "conservative", "liberal"} {
		if strings.Contains(strings.ToLower(list), word) {
			t.Errorf("list mentions %q: %q", word, list)
		}
	}
}

func TestBlurbStripsMarkupAndCuts(t *testing.T) {
	got := blurb(`<p>The <b>Senate</b> voted 52&amp;48.</p>`)
	if got != "The Senate voted 52&48." {
		t.Errorf("got %q", got)
	}
	long := blurb(strings.Repeat("word ", 100))
	if len(long) > 250 || !strings.HasSuffix(long, "...") {
		t.Errorf("not cut: %d %q", len(long), long[len(long)-10:])
	}
}

// Every brief feed has a budget and a row on the UPLINK panel, or a call to it
// is refused by the guard and nobody can see why.
func TestBriefFeedsAreGuarded(t *testing.T) {
	for _, f := range append(append([]briefFeed{}, newsFeeds...), marketFeeds...) {
		if _, ok := budgets[f.endpoint]; !ok {
			t.Errorf("%s has no budget", f.endpoint)
		}
		found := false
		for _, o := range feedOrder {
			found = found || o.key == f.endpoint
		}
		if !found {
			t.Errorf("%s is not on the uplink panel", f.endpoint)
		}
		if f.lean != "L" && f.lean != "C" && f.lean != "R" {
			t.Errorf("%s has lean %q", f.name, f.lean)
		}
	}
}

// A watchdog report and a lawsuit about different money, on a day the same
// four words lead half the headlines, are two events.
func TestClusterIgnoresTheDaysCommonWords(t *testing.T) {
	all := []story{
		st("HILL", "C", "Watchdog: Trump administration illegally withheld federal research funds", 30),
		st("FOX", "R", "DNC lawsuit accuses Trump administration of diverting $20M in federal funds for propaganda ads", 20),
	}
	for i := range 30 {
		all = append(all, st("AP", "C", fmt.Sprintf("Trump administration federal funds story number %d", i), 40+i))
	}
	for _, c := range clusterStories(all, 100) {
		if len(c.outlets()) > 1 {
			t.Errorf("merged %v", c.outlets())
		}
	}
}

// Naming the same institution isn't the same event, and neither is a headline's
// worth of ordinary words.
func TestClusterKeepsInstitutionsApart(t *testing.T) {
	pairs := [][2]string{
		{"Thousands of South Korean students protest ruling party push to oust Supreme Court chief justice",
			"Dem senator unveils Supreme Court overhaul that could force 3 conservative justices off the bench"},
		{"Trump confirms deal to sell historic property near White House to his library foundation",
			"Alleged ‘conman’ tapped as ‘useful channel’ in US-Iran deal talks, White House confirms"},
		{"Tonight is the last supermoon of the year. Here's how to see it",
			"Your last-minute gifts and year-end donations cost more here than in Europe"},
	}
	for _, p := range pairs {
		if got := clusterStories([]story{st("AP", "C", p[0], 20), st("FOX", "R", p[1], 10)}, 10); len(got) != 2 {
			t.Errorf("merged %q and %q", p[0], p[1])
		}
	}
}

// Two stories that did end up in one event still give a line only its own links.
func TestAboutKeepsTheLinesOwnStories(t *testing.T) {
	c := cluster{stories: []story{
		st("AP", "C", "Thousands of South Korean students protest ruling party push to oust Supreme Court chief justice", 30),
		st("REUTERS", "C", "South Korean students march on parliament for democracy over judge impeachment", 20),
		st("HILL", "C", "Supreme Court justices throw a calendar curveball", 10),
	}}
	got := c.about("Thousands of South Korean students protested a push to oust the chief justice.")
	if len(got.stories) != 2 || got.stories[0].source != "AP" || got.stories[1].source != "REUTERS" {
		t.Errorf("got %v", got.outlets())
	}
	if got := c.about("Something in no words of theirs"); len(got.stories) != 3 {
		t.Errorf("a line matching nothing lost links: %v", got.outlets())
	}
}

// A refused search is stood in for by the last good read until that's too old.
func TestFeedCacheCarriesTheLastRead(t *testing.T) {
	refuse := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refuse {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		fmt.Fprint(w, `<rss><channel><item><title>Fed holds rates</title><link>https://a.test/1</link></item></channel></rss>`)
	}))
	defer srv.Close()

	var c feedCache
	feed := briefFeed{"AP", "C", "pbs", srv.URL}
	now := time.Now()
	if _, err := c.fetch(t.Context(), NewGuard(t.TempDir()), feed, now); err != nil {
		t.Fatal(err)
	}
	refuse = true
	got, err := c.fetch(t.Context(), NewGuard(t.TempDir()), feed, now.Add(time.Hour))
	if err != nil || len(got.Channel.Items) != 1 {
		t.Errorf("want the last read, got %v, %v", got, err)
	}
	if _, err := c.fetch(t.Context(), NewGuard(t.TempDir()), feed, now.Add(carryFor+time.Minute)); err == nil {
		t.Error("carried a read past carryFor")
	}
}
