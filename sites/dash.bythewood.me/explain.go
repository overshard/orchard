package main

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
)

// The explainer works out why a move happened in levels, the free feeds first
// and then the paid searches, and stops at the first clear answer, so a move
// the feeds explain costs a tenth of a cent.

const (
	explainEvery = time.Minute

	// Days are the backfill, spaced out so a year of them doesn't spend the
	// Google News budget the briefs need.
	dayGap = 10 * time.Minute

	// A spike the news hasn't caught up with is looked at again later, since
	// the wire story about a post or a headline lands minutes after the drop.
	spikeTries = 3
	retryGap   = 15 * time.Minute
)

// Reuters, AP, WSJ, MarketWatch, Barron's and the FT block Anthropic's
// crawler, and naming one here fails the whole search.
var newsSites = []string{"cnbc.com", "bloomberg.com", "finance.yahoo.com", "axios.com",
	"foxbusiness.com", "cbsnews.com", "investing.com", "nbcnews.com"}

// The president's posts come through an archive that republishes them as RSS,
// since Truth Social itself sits behind Cloudflare.
var moveFeeds = []briefFeed{
	{"TRUTH SOCIAL", "", "truth", "https://www.trumpstruth.org/feed"},
	{"WHITE HOUSE", "", "whitehouse", "https://www.whitehouse.gov/news/feed/"},
	{"WHITE HOUSE", "", "whitehouse", "https://www.whitehouse.gov/presidential-actions/feed/"},
}

type moveModel interface {
	briefModel
	Search(ctx context.Context, query string, domains []string) ([]Hit, error)
}

// fresh is a spike the news may still be catching up on. Anything older is
// backfill, which goes at the backfill's pace and gets one look.
func fresh(m Move, now time.Time) bool {
	return m.Kind == "spike" && now.Sub(time.Unix(m.End, 0)) < 6*time.Hour
}

type Explainer struct {
	store   *Store
	guard   *Guard
	model   moveModel
	book    *moveBook
	archive briefArchive

	// The free level, which tests swap so they don't reach the feeds.
	free func(ctx context.Context, m Move, now time.Time) []evidence
}

type evidence struct {
	outlet, title, text, url string
	at                       time.Time
}

func (x *Explainer) Run(ctx context.Context) {
	t := time.NewTicker(explainEvery)
	defer t.Stop()
	var lastDay time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			m, ok := x.book.next(now)
			if !ok || !fresh(m, now) && now.Sub(lastDay) < dayGap {
				continue
			}
			if !fresh(m, now) {
				lastDay = now
			}
			x.explain(ctx, m, now)
		}
	}
}

var verdictRank = map[string]int{"unclear": 1, "partial": 2, "clear": 3}

var hostOutlets = map[string]string{"cnbc.com": "CNBC", "bloomberg.com": "BLOOMBERG", "finance.yahoo.com": "YAHOO",
	"axios.com": "AXIOS", "foxbusiness.com": "FOX BUSINESS", "cbsnews.com": "CBS", "investing.com": "INVESTING.COM",
	"nbcnews.com": "NBC", "reuters.com": "REUTERS", "apnews.com": "AP", "wsj.com": "WSJ", "marketwatch.com": "MW",
	"nytimes.com": "NYT", "ft.com": "FT", "barrons.com": "BARRON'S", "cnn.com": "CNN"}

func outletOf(link string) string {
	h := hostOf(link)
	if n, ok := hostOutlets[h]; ok {
		return n
	}
	return strings.ToUpper(h)
}

type moveAnswer struct {
	Basis   string `json:"basis"`
	Cites   []int  `json:"cites"`
	Line    string `json:"line"`
	Verdict string `json:"verdict"`
}

func (x *Explainer) explain(ctx context.Context, m Move, now time.Time) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()

	var ev []evidence
	ev = append(ev, x.archived(m)...)
	free := x.feeds
	if x.free != nil {
		free = x.free
	}
	ev = append(ev, free(ctx, m, now)...)

	// A wider search can bury what a narrower one found, so the best answer
	// across the levels is the one kept.
	var ans moveAnswer
	var err error
	levels := 0
	keep := func(a moveAnswer, e error) {
		levels++
		if e != nil {
			if levels == 1 || err != nil {
				err = e
			}
			return
		}
		if err != nil || verdictRank[a.Verdict] > verdictRank[ans.Verdict] {
			ans, err = a, nil
		}
	}
	if len(ev) > 0 {
		keep(x.ask(ctx, m, ev))
	}
	for _, q := range searchesFor(m) {
		if levels > 0 && err == nil && ans.Verdict == "clear" {
			break
		}
		hits, serr := x.search(ctx, q.query, q.domains)
		if serr != nil {
			slog.Warn("move search failed", slog.String("component", "moves"), slog.String("id", m.ID), slog.Any("err", serr))
			continue
		}
		for _, h := range hits {
			ev = append(ev, evidence{outlet: outletOf(h.URL), title: h.Title, text: h.Snippet, url: h.URL})
		}
		keep(x.ask(ctx, m, ev))
	}
	if levels == 0 {
		err = fmt.Errorf("no sources")
	}

	x.book.settle(m.ID, func(e *Move) {
		e.Tries++
		if err != nil {
			slog.Warn("move not explained", slog.String("component", "moves"), slog.String("id", m.ID), slog.Any("err", err))
			e.Next = now.Add(retryGap).Unix()
			if e.Tries > spikeTries {
				e.State = "unclear"
			}
			return
		}
		e.Text, e.Links = ans.Line, links(ans.Cites, ev)
		if ans.Verdict == "unclear" {
			e.Text, e.Links = "", []Link{}
		}
		if ans.Verdict != "clear" && fresh(*e, now) && e.Tries < spikeTries {
			e.Next = now.Add(time.Duration(e.Tries) * retryGap).Unix()
			return
		}
		e.State, e.Explained = ans.Verdict, e.Pct
		slog.Info("move explained", slog.String("component", "moves"), slog.String("id", m.ID),
			slog.String("verdict", ans.Verdict), slog.Int("levels", levels))
	})
}

// archived is what the close brief said about a big day, when the archive
// reaches back that far.
func (x *Explainer) archived(m Move) []evidence {
	if m.Kind != "day" || x.archive.dir == "" {
		return nil
	}
	at := time.Unix(m.End, 0)
	var out []evidence
	for _, b := range x.archive.since("markets", at) {
		if b.Kind != "close" || nyDay(b.Slot) != m.Day {
			continue
		}
		for _, p := range b.Points {
			if p.Label != "TODAY" {
				continue
			}
			for _, l := range p.Links {
				out = append(out, evidence{outlet: l.Source, title: l.Title, url: l.URL, at: at})
			}
		}
	}
	return out
}

// feeds is the free level. A spike while it's fresh reads the market feeds,
// the president's posts and the White House, and anything older reads a
// Google News search fenced to its day.
func (x *Explainer) feeds(ctx context.Context, m Move, now time.Time) []evidence {
	start, end := time.Unix(m.Start, 0), time.Unix(m.End, 0)
	var out []evidence
	if fresh(m, now) {
		for _, s := range gather(ctx, x.guard, marketFeeds, start.Add(-3*time.Hour), now) {
			if s.at.Before(end.Add(30 * time.Minute)) {
				out = append(out, evidence{outlet: s.source, title: s.title, text: s.desc, url: s.url, at: s.at})
			}
		}
		for _, s := range gather(ctx, x.guard, moveFeeds, start.Add(-24*time.Hour), now) {
			reach := 24 * time.Hour
			if s.source == "TRUTH SOCIAL" {
				reach = 6 * time.Hour
			}
			if s.at.After(start.Add(-reach)) && s.at.Before(end.Add(10*time.Minute)) && (s.desc != "" || !postStub(s.title)) {
				out = append(out, evidence{outlet: s.source, title: s.title, text: s.desc, url: s.url, at: s.at})
			}
		}
	}
	out = append(out, x.datedNews(ctx, m)...)
	slices.SortStableFunc(out, func(a, b evidence) int {
		return int(absDur(a.at.Sub(end)) - absDur(b.at.Sub(end)))
	})
	return out[:min(len(out), 40)]
}

// The archive titles a post with no words in it "Video post from ...".
func postStub(title string) bool {
	return strings.Contains(title, " post from ")
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// datedNews asks Google News for the stories around one day. Its after and
// before are whole days, so the window is cut again on the items' own dates.
func (x *Explainer) datedNews(ctx context.Context, m Move) []evidence {
	day, err := time.ParseInLocation("2006-01-02", m.Day, easternTime())
	if err != nil {
		return nil
	}
	q := fmt.Sprintf(`("stock market" OR stocks OR "S&P 500") after:%s before:%s`,
		day.AddDate(0, 0, -1).Format("2006-01-02"), day.AddDate(0, 0, 2).Format("2006-01-02"))
	items, err := fetchRSS(ctx, x.guard, "googlenews",
		"https://news.google.com/rss/search?q="+url.QueryEscape(q)+"&hl=en-US&gl=US&ceid=US:en")
	if err != nil {
		slog.Warn("move news search failed", slog.String("component", "moves"), slog.Any("err", err))
		return nil
	}
	var out []evidence
	for _, it := range items.Channel.Items {
		at, err := parseRSSTime(it.PubDate)
		if err != nil || at.Before(day) || at.After(day.Add(42*time.Hour)) {
			continue
		}
		// Its titles end in the outlet's name.
		title, outlet := strings.TrimSpace(html.UnescapeString(it.Title)), "GOOGLE NEWS"
		if i := strings.LastIndex(title, " - "); i > 0 {
			title, outlet = title[:i], title[i+3:]
		}
		out = append(out, evidence{outlet: outlet, title: title, url: it.Link, at: at})
		if len(out) == 30 {
			break
		}
	}
	return out
}

func (x *Explainer) search(ctx context.Context, query string, domains []string) ([]Hit, error) {
	if err := x.guard.Reserve(ctx, "search"); err != nil {
		return nil, err
	}
	hits, err := x.model.Search(ctx, query, domains)
	if err != nil {
		x.guard.Fail("search", 0, 0)
		return nil, err
	}
	x.guard.Succeed("search")
	return hits, nil
}

type moveSearch struct {
	query   string
	domains []string
}

// searchesFor is the paid levels, news sites first and then anywhere.
func searchesFor(m Move) []moveSearch {
	et := easternTime()
	date := time.Unix(m.End, 0).In(et).Format("January 2, 2006")
	if m.Kind == "day" {
		verb := "fall"
		if m.up() {
			verb = "rise"
		}
		return []moveSearch{
			{fmt.Sprintf("why did the stock market %s on %s", verb, date), newsSites},
			{fmt.Sprintf("stock market news %s S&P 500 %s %.1f%%", date, verb, math.Abs(m.Pct)), nil},
		}
	}
	verb := "drop"
	if m.up() {
		verb = "jump"
	}
	clock := time.Unix(m.Start, 0).In(et).Format("3:04 PM")
	return []moveSearch{
		{fmt.Sprintf("why stocks %s suddenly %s %s ET", verb, date, clock), newsSites},
		{fmt.Sprintf("market moving news %s around %s ET", date, clock), nil},
	}
}

const moveSystem = "You explain why the US stock market moved, using only the numbered sources you're given. " +
	"Timing matters: a source only explains a move if what it reports was public before or during the move, " +
	"and a source about a different day or a different market doesn't count. " +
	"A post by the president or a White House release counts as the event when the move followed it closely and wire stories tie the two, " +
	"or when nothing else in the sources happened in that window. " +
	"In basis, say in a sentence or two which sources point at a cause and why the timing fits. " +
	"In cites, list the numbers of the sources the line rests on, three at most. " +
	"In line, write one or two plain sentences, under 40 words, saying what moved the market, in neutral words and with no advice. " +
	"Don't name a person, company or number the cited sources don't have. " +
	"In verdict, say clear when the sources plainly name the cause, partial when they suggest one without tying it to the move, " +
	"and unclear when none of them explain it. When it's unclear, leave line empty and cite nothing."

var moveSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"basis":   map[string]any{"type": "string"},
		"cites":   map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
		"line":    map[string]any{"type": "string"},
		"verdict": map[string]any{"type": "string", "enum": []string{"clear", "partial", "unclear"}},
	},
	"required":             []string{"basis", "cites", "line", "verdict"},
	"additionalProperties": false,
}

func moveFacts(m Move) string {
	et := easternTime()
	dir := "fell"
	if m.up() {
		dir = "rose"
	}
	when := time.Unix(m.End, 0).In(et)
	if m.Kind == "day" {
		return fmt.Sprintf("The S&P 500 %s %.2f%% on %s, closing at %.2f against %.2f the session before.",
			dir, math.Abs(m.Pct), when.Format("Monday, January 2, 2006"), m.To, m.From)
	}
	name := "The S&P 500"
	if m.Symbol == "ES=F" {
		name = "S&P 500 futures"
	}
	return fmt.Sprintf("%s %s %.2f%%, from %.2f to %.2f, between %s and %s ET on %s.",
		name, dir, math.Abs(m.Pct), m.From, m.To, time.Unix(m.Start, 0).In(et).Format("3:04 PM"),
		when.Format("3:04 PM"), when.Format("Monday, January 2, 2006"))
}

func sourceList(ev []evidence) string {
	var b strings.Builder
	et := easternTime()
	for i, e := range ev {
		fmt.Fprintf(&b, "[%d] %s", i+1, e.outlet)
		if !e.at.IsZero() {
			fmt.Fprintf(&b, ", %s ET", e.at.In(et).Format("Mon Jan 2 3:04 PM"))
		}
		fmt.Fprintf(&b, ": %s", html.UnescapeString(e.title))
		if e.text != "" {
			t := []rune(e.text)
			fmt.Fprintf(&b, " | %s", string(t[:min(len(t), 400)]))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// ask gets one answer and holds its line to what the cited sources and the
// move itself say, with one retry naming anything that isn't there.
func (x *Explainer) ask(ctx context.Context, m Move, ev []evidence) (moveAnswer, error) {
	facts := moveFacts(m)
	user := "The move:\n" + facts + "\n\nSources:\n" + sourceList(ev)
	var ans moveAnswer
	for try := range 2 {
		if err := x.model.Structured(ctx, moveSystem, user, moveSchema, 1200, &ans); err != nil {
			return moveAnswer{}, err
		}
		ans.Cites = slices.DeleteFunc(ans.Cites, func(n int) bool { return n < 1 || n > len(ev) })
		ans.Cites = ans.Cites[:min(len(ans.Cites), 3)]
		if ans.Verdict == "unclear" {
			return ans, nil
		}
		if ans.Line == "" || len(ans.Cites) == 0 {
			ans.Verdict = "unclear"
			return ans, nil
		}
		src := facts
		for _, n := range ans.Cites {
			src += " " + ev[n-1].outlet + " " + ev[n-1].title + " " + ev[n-1].text
		}
		missing := unsupported(ans.Line, src)
		if len(missing) == 0 {
			return ans, nil
		}
		if try == 0 {
			user += "\n\nYour last line named " + strings.Join(missing, ", ") +
				", which the sources you cited don't have. Write it again from the sources alone."
		}
	}
	return moveAnswer{Verdict: "unclear"}, nil
}

func links(cites []int, ev []evidence) []Link {
	out := []Link{}
	seen := map[string]bool{}
	for _, n := range cites {
		if n < 1 || n > len(ev) || seen[ev[n-1].url] {
			continue
		}
		e := ev[n-1]
		seen[e.url] = true
		out = append(out, Link{Source: e.outlet, URL: e.url, Title: html.UnescapeString(e.title)})
	}
	return out
}
