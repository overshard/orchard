package main

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Earnings for the hundred largest companies in the S&P 500, as far down the
// index as a name is still a reason the market moved. Nasdaq's free screener
// keeps the top hundred up to date, so there's no list to maintain by hand.
const (
	earningsURL      = "https://api.nasdaq.com/api/calendar/earnings?date="
	earningsCapsURL  = "https://api.nasdaq.com/api/screener/stocks?tableonly=true&limit=500&offset=0"
	earningsEvery    = 6 * time.Hour
	earningsDailyURL = "https://query1.finance.yahoo.com/v7/finance/spark"

	// How far down the index the panel goes, since everything under it reports
	// into a market that isn't watching.
	earningsRank = 100

	// Three either side, since that is what the panel has room for once every
	// row carries a result.
	earningsShown = 3

	// How far each walk goes, counting today in both. Off season the forward
	// walk runs its whole length and finds nothing, which is the right answer
	// and not a failure.
	earningsBackDays = 21
	earningsNextDays = 28

	// A surprise inside this band is the estimate being met, not a beat. Penny
	// estimates make the percentage meaningless either way, which is why the
	// row shows the two figures next to the word.
	earningsMetBand = 2.0

	// A move this size is the market having an opinion. Under it a beat and a
	// red close is noise and not a story about the outlook.
	earningsMoveBand = 1.5

	// Nasdaq's first actual for a print arrives with no surprise figure and is
	// usually revised a few hours later, often from a miss to a beat.
	earningsPrelim = "PRELIM"
	earningsOut    = "OUT"
)

// Earning is one row. A reported row and an upcoming row are the same shape
// with different halves filled in, so the template has one thing to render.
type Earning struct {
	Symbol string `json:"symbol"`
	Name   string `json:"name"`
	Day    string `json:"day"`
	When   string `json:"when"`

	// Upcoming: what the street is looking for, and how many analysts said so.
	Est  string `json:"est"`
	Ests string `json:"ests"`

	// Reported: the call, the two figures behind it, and what the stock did.
	Verdict  string  `json:"verdict"`
	Actual   string  `json:"actual"`
	Forecast string  `json:"forecast"`
	Move     string  `json:"move"`
	MovePct  float64 `json:"move_pct"`
	Dir      string  `json:"dir"`

	// Set when the verdict and the move disagree. No free source publishes
	// guidance, so this is as close as the panel gets to saying why a company
	// that beat still closed down.
	Note string `json:"note"`

	// The New York date it was reported on, which the label stops saying once
	// it is more than a day old.
	date string

	// Nasdaq's own surprise figure, which the verdict is read from and which
	// is logged beside the two figures it should agree with.
	surprise string
}

// Earnings is the panel: what has printed and what is coming.
type Earnings struct {
	Reported []Earning `json:"reported"`
	Upcoming []Earning `json:"upcoming"`

	// Every index name that printed today or on the weekday before, which the
	// panel's rows can leave out on a busy morning, and the caps list the quick
	// check between full polls filters against.
	recent []Earning
	caps   map[string]float64

	// PRE or POST for each print by symbol and date, kept from the polls that
	// saw it, since Nasdaq stops saying once the date is past.
	sessions map[string]string
}

func (e Earnings) empty() bool { return len(e.Reported) == 0 && len(e.Upcoming) == 0 }

type nasdaqEarnings struct {
	Data struct {
		Rows []struct {
			Symbol      string `json:"symbol"`
			Name        string `json:"name"`
			MarketCap   string `json:"marketCap"`
			Time        string `json:"time"`
			EPS         string `json:"eps"`
			EPSForecast string `json:"epsForecast"`
			Surprise    string `json:"surprise"`
			NoOfEsts    string `json:"noOfEsts"`
		} `json:"rows"`
	} `json:"data"`
}

type nasdaqScreener struct {
	Data struct {
		Table struct {
			Rows []struct {
				Symbol    string `json:"symbol"`
				MarketCap string `json:"marketCap"`
			} `json:"rows"`
		} `json:"table"`
	} `json:"data"`
}

func fetchEarnings(ctx context.Context, g *Guard, now time.Time, known map[string]string) (Earnings, error) {
	caps, err := fetchIndexCaps(ctx, g)
	if err != nil {
		return Earnings{}, err
	}

	out := Earnings{caps: caps}
	today := now.In(easternTime())

	// Both walks start on today. Nasdaq only fills in the actual EPS once a
	// date is past, so that figure sorts a row into one half or the other, and
	// a company reporting tonight is upcoming until its number lands.
	fetched := map[string][]Earning{}
	day := func(d time.Time) ([]Earning, bool) {
		k := d.Format("2006-01-02")
		if rows, ok := fetched[k]; ok {
			return rows, true
		}
		rows, ok := earningsDay(ctx, g, d, today, caps)
		if ok {
			fetched[k] = rows
		}
		return rows, ok
	}
	out.Reported = walkEarnings(day, today, -1, earningsBackDays, reportedRow)
	out.Upcoming = walkEarnings(day, today, 1, earningsNextDays, upcomingRow)
	out.recent = recentReports(day, today)
	out.sessions = rememberSessions(known, fetched, today)
	for i := range out.Reported {
		if r := &out.Reported[i]; r.When == "" {
			r.When = out.sessions[r.Symbol+r.date]
		}
	}

	// Today's pre-market names land in Reported ahead of yesterday's, and the
	// walk visits days newest first, so the halves are already in the order they
	// read in. The reactions are the one thing that needs a second upstream.
	addReactions(ctx, g, out.Reported, today)

	if out.empty() {
		return Earnings{}, fmt.Errorf("nasdaq: no top %d name reports in the window", earningsRank)
	}
	return out, nil
}

func rememberSessions(known map[string]string, fetched map[string][]Earning, today time.Time) map[string]string {
	oldest := today.AddDate(0, 0, -earningsBackDays).Format("2006-01-02")
	out := map[string]string{}
	for k, when := range known {
		if k[len(k)-len(oldest):] >= oldest {
			out[k] = when
		}
	}
	for _, rows := range fetched {
		for _, r := range rows {
			if r.When != "" {
				out[r.Symbol+r.date] = r.When
			}
		}
	}
	return out
}

func reportedRow(e Earning) bool { return e.Verdict != "" }
func upcomingRow(e Earning) bool { return e.Verdict == "" }

// walkEarnings takes rows a day at a time until it has earningsShown of them,
// stepping forward or back from today. A day that will not fetch costs its own
// rows and the walk carries on.
func walkEarnings(day func(time.Time) ([]Earning, bool), today time.Time, step, days int, want func(Earning) bool) []Earning {
	var out []Earning
	for i := 0; i < days && len(out) < earningsShown; i++ {
		rows, ok := day(today.AddDate(0, 0, i*step))
		if !ok {
			continue
		}
		for _, r := range rows {
			if !want(r) {
				continue
			}
			out = append(out, r)
			if len(out) == earningsShown {
				break
			}
		}
	}
	return out
}

// recentReports is every index name that printed today or on the weekday
// before. Nasdaq only fills in an evening report once its date is past, so last
// night's are still arriving this morning.
func recentReports(day func(time.Time) ([]Earning, bool), today time.Time) []Earning {
	var out []Earning
	for _, d := range []time.Time{today, lastWeekday(today)} {
		rows, _ := day(d)
		for _, r := range rows {
			if reportedRow(r) && r.Verdict != earningsOut {
				out = append(out, r)
			}
		}
	}
	return out
}

func lastWeekday(t time.Time) time.Time {
	d := t.AddDate(0, 0, -1)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// reportChange is a print the last full poll did not have, or had with
// different figures, since Nasdaq can revise a row on the day it lands.
type reportChange struct {
	was *Earning
	now Earning
}

func changedReports(fresh, known []Earning) []reportChange {
	seen := map[string]Earning{}
	for _, r := range known {
		seen[r.Symbol+r.date] = r
	}
	var out []reportChange
	for _, r := range fresh {
		was, ok := seen[r.Symbol+r.date]
		switch {
		case !ok:
			out = append(out, reportChange{now: r})
		case was.Actual != r.Actual || was.Forecast != r.Forecast || was.Verdict != r.Verdict:
			out = append(out, reportChange{was: &was, now: r})
		}
	}
	return out
}

// logReports records what Nasdaq said about each print as it was heard, since
// the panel only ever holds the latest version.
func logReports(changes []reportChange) {
	for _, c := range changes {
		attrs := []any{
			slog.String("component", "earnings"),
			slog.String("symbol", c.now.Symbol),
			slog.String("date", c.now.date),
			slog.String("verdict", c.now.Verdict),
			slog.String("actual", c.now.Actual),
			slog.String("forecast", c.now.Forecast),
			slog.String("surprise", c.now.surprise),
		}
		if c.was == nil {
			slog.Info("earnings reported", attrs...)
			continue
		}
		slog.Warn("earnings revised", append(attrs,
			slog.String("was_verdict", c.was.Verdict),
			slog.String("was_actual", c.was.Actual),
			slog.String("was_forecast", c.was.Forecast),
			slog.String("was_surprise", c.was.surprise),
		)...)
	}
}

// earningsDay is one calendar day filtered to the index names, largest first.
// The false return is a day that couldn't be fetched, which costs its own rows
// and not the panel.
func earningsDay(ctx context.Context, g *Guard, day, today time.Time, caps map[string]float64) ([]Earning, bool) {
	if wd := day.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return nil, false
	}

	var payload nasdaqEarnings
	if err := getJSONWith(ctx, g, "nasdaq", earningsURL+day.Format("2006-01-02"), &payload); err != nil {
		return nil, false
	}

	label := dayLabel(day, today)
	var out []Earning
	for _, r := range payload.Data.Rows {
		symbol := strings.ToUpper(strings.TrimSpace(r.Symbol))
		if _, ok := caps[symbol]; !ok {
			continue
		}

		e := Earning{
			Symbol: symbol,
			Name:   trimCompany(r.Name),
			Day:    label,
			When:   whenLabel(r.Time),
			date:   day.Format("2006-01-02"),
		}

		actual, hasActual := parseEPS(r.EPS)
		forecast, hasForecast := parseEPS(r.EPSForecast)
		switch {
		case hasActual && hasForecast:
			e.Verdict = epsVerdict(actual, forecast, r.Surprise)
			if provisional(r.Surprise, day, today) {
				e.Verdict = earningsPrelim
			}
			e.Actual = money(actual)
			e.Forecast = money(forecast)
			e.surprise = strings.TrimSpace(r.Surprise)
		case hasForecast:
			e.Est = money(forecast)
			e.Ests = strings.TrimSpace(r.NoOfEsts)
		}
		if e.Verdict == "" && printed(e.When, day, today) {
			e.Verdict = earningsOut
		}

		out = append(out, e)
	}

	sort.SliceStable(out, func(i, j int) bool { return caps[out[i].Symbol] > caps[out[j].Symbol] })
	return out, true
}

// fetchIndexCaps is the top earningsRank of the S&P 500 by market cap. The
// screener answers every US listing sorted by cap in one call, so the index
// membership list is the only part of this that is written down.
func fetchIndexCaps(ctx context.Context, g *Guard) (map[string]float64, error) {
	var payload nasdaqScreener
	if err := getJSONWith(ctx, g, "nasdaq", earningsCapsURL, &payload); err != nil {
		return nil, err
	}

	caps := make(map[string]float64, earningsRank)
	for _, r := range payload.Data.Table.Rows {
		symbol := strings.ToUpper(strings.TrimSpace(r.Symbol))
		if !inIndex(symbol) {
			continue
		}
		if cap := parseMoney(r.MarketCap); cap > 0 {
			caps[symbol] = cap
		}
		if len(caps) == earningsRank {
			break
		}
	}

	if len(caps) < earningsRank/2 {
		return nil, fmt.Errorf("nasdaq screener: %d index names, expected %d", len(caps), earningsRank)
	}
	return caps, nil
}

// addReactions fills in what each stock did around its print, in place. One
// batched request covers every reported row, and a failure leaves the rows
// without a move instead of dropping them.
func addReactions(ctx context.Context, g *Guard, rows []Earning, today time.Time) {
	if len(rows) == 0 {
		return
	}

	symbols := make([]string, 0, len(rows))
	for _, r := range rows {
		symbols = append(symbols, r.Symbol)
	}

	series, err := fetchDailyCloses(ctx, g, symbols)
	if err != nil {
		return
	}

	for i := range rows {
		day, err := time.ParseInLocation("2006-01-02", reportDate(rows[i].Day, today), easternTime())
		if err != nil {
			continue
		}
		pct, ok := reaction(series[rows[i].Symbol], day, today, rows[i].When)
		if !ok {
			continue
		}
		rows[i].MovePct = pct
		rows[i].Move = signedPercent(pct)
		// Rounded first, so a move that prints as +0.0% is not painted green
		// for a rounding error.
		rows[i].Dir = direction(math.Round(pct*10) / 10)
		rows[i].Note = earningsNote(rows[i].Verdict, pct)
	}
}

// dailyClose is one session, keyed by its New York date.
type dailyClose struct {
	date  string
	close float64
}

func fetchDailyCloses(ctx context.Context, g *Guard, symbols []string) (map[string][]dailyClose, error) {
	q := url.Values{}
	q.Set("symbols", strings.Join(symbols, ","))
	// A month of daily bars, which always spans the walk back plus the session
	// on either side of the oldest report in it.
	q.Set("range", "1mo")
	q.Set("interval", "1d")

	var payload sparkPayload
	if err := getJSON(ctx, g, "yahoo", earningsDailyURL+"?"+q.Encode(), &payload); err != nil {
		return nil, err
	}

	out := make(map[string][]dailyClose, len(symbols))
	for _, r := range payload.Spark.Result {
		if len(r.Response) == 0 || len(r.Response[0].Indicators.Quote) == 0 {
			continue
		}
		s := r.Response[0]
		var days []dailyClose
		for i, c := range s.Indicators.Quote[0].Close {
			if c == nil || math.IsNaN(*c) || i >= len(s.Timestamp) {
				continue
			}
			at := time.Unix(s.Timestamp[i], 0).In(easternTime())
			days = append(days, dailyClose{date: at.Format("2006-01-02"), close: *c})
		}
		// Yahoo's daily bars can lag a session behind its own last price.
		if m := s.Meta; m.RegularMarketTime > 0 && m.RegularMarketPrice > 0 {
			d := time.Unix(m.RegularMarketTime, 0).In(easternTime()).Format("2006-01-02")
			if len(days) == 0 || days[len(days)-1].date < d {
				days = append(days, dailyClose{date: d, close: m.RegularMarketPrice})
			}
		}
		out[strings.ToUpper(r.Symbol)] = days
	}
	return out, nil
}

// reaction is what the stock did on the announcement, as a percent. With no
// PRE or POST flag remembered for it, the session that moved is taken as the
// one that heard the news.
func reaction(days []dailyClose, report, today time.Time, when string) (float64, bool) {
	stamp := report.Format("2006-01-02")

	var before, on, after float64
	for _, d := range days {
		switch {
		case d.date < stamp:
			before = d.close
		case d.date == stamp:
			on = d.close
		case after == 0:
			after = d.close
		}
	}

	if before == 0 || on == 0 {
		return 0, false
	}
	pre := (on/before - 1) * 100

	// With no session after the report day, an unflagged report from an
	// earlier day is taken as after hours, which hasn't traded on the news yet.
	if after == 0 {
		if when == "PRE" || when == "" && stamp == today.Format("2006-01-02") {
			return pre, true
		}
		return 0, false
	}

	post := (after/on - 1) * 100
	switch {
	case when == "PRE":
		return pre, true
	case when == "POST":
		return post, true
	case math.Abs(pre) > math.Abs(post):
		return pre, true
	}
	return post, true
}

// earningsNote names the disagreement between the result and the reaction, which is the
// only honest thing this panel can say about guidance without a paid feed.
func earningsNote(verdict string, move float64) string {
	switch {
	case verdict == "BEAT" && move <= -earningsMoveBand:
		return "SOLD THE BEAT"
	case verdict == "MISS" && move >= earningsMoveBand:
		return "BOUGHT THE MISS"
	}
	return ""
}

// printed is a report that has happened before Nasdaq has its figures, which
// it fills in around 2am the next day: a before the bell one once the session
// opens, and any from the weekday before.
func printed(when string, day, today time.Time) bool {
	d, t := day.Format("2006-01-02"), today.Format("2006-01-02")
	open := time.Date(today.Year(), today.Month(), today.Day(), 9, 30, 0, 0, today.Location())
	return d == lastWeekday(today).Format("2006-01-02") || d == t && when == "PRE" && !today.Before(open)
}

// provisional is a recent print Nasdaq hasn't put a surprise figure on yet.
// Past the weekday before today a missing surprise is a quarter that had no
// estimate a year ago, and the two figures are all there will ever be.
func provisional(surprise string, day, today time.Time) bool {
	if _, err := strconv.ParseFloat(strings.TrimSpace(surprise), 64); err == nil {
		return false
	}
	return day.Format("2006-01-02") >= lastWeekday(today).Format("2006-01-02")
}

func epsVerdict(actual, forecast float64, surprise string) string {
	pct, err := strconv.ParseFloat(strings.TrimSpace(surprise), 64)
	if err != nil {
		// No surprise figure, which happens when last year had no estimate. The
		// two numbers are still there to compare.
		if forecast == 0 {
			return "MET"
		}
		pct = (actual - forecast) / math.Abs(forecast) * 100
	}
	switch {
	case pct > earningsMetBand:
		return "BEAT"
	case pct < -earningsMetBand:
		return "MISS"
	}
	return "MET"
}

// reportDate turns a row's display label back into the day it happened, since
// the label is what the walk kept. Anything it cannot read is a day too far back
// for a reaction to be interesting anyway.
func reportDate(label string, today time.Time) string {
	switch label {
	case "TODAY":
		return today.Format("2006-01-02")
	case "YESTERDAY":
		return today.AddDate(0, 0, -1).Format("2006-01-02")
	case "TOMORROW":
		return today.AddDate(0, 0, 1).Format("2006-01-02")
	}
	for i := -earningsBackDays; i <= earningsNextDays; i++ {
		day := today.AddDate(0, 0, i)
		if dayLabel(day, today) == label {
			return day.Format("2006-01-02")
		}
	}
	return ""
}

// getJSONWith is getJSON with the headers Nasdaq's API insists on. Without an
// Accept of application/json it answers with an HTML challenge page, and without
// the rest it resets the stream before sending anything.
func getJSONWith(ctx context.Context, g *Guard, endpoint, url string, out any) error {
	return getJSONHeaders(ctx, g, endpoint, url, map[string]string{
		"Accept":          "application/json",
		"Accept-Language": "en-US,en;q=0.9",
		"Sec-Fetch-Dest":  "empty",
		"Sec-Fetch-Mode":  "cors",
		"Sec-Fetch-Site":  "same-site",
	}, out)
}

// parseEPS reads Nasdaq's EPS strings, which wrap a loss in parentheses the way
// an accountant would. An empty value is a quarter that has not been reported.
func parseEPS(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" || s == "N/A" {
		return 0, false
	}
	negative := strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")")
	if negative {
		s = strings.TrimSuffix(strings.TrimPrefix(s, "("), ")")
	}
	v, err := strconv.ParseFloat(strings.NewReplacer("$", "", ",", "", " ", "").Replace(s), 64)
	if err != nil {
		return 0, false
	}
	if negative {
		v = -v
	}
	return v, true
}

func money(v float64) string {
	if v < 0 {
		return fmt.Sprintf("-$%.2f", -v)
	}
	return fmt.Sprintf("$%.2f", v)
}

func signedPercent(v float64) string {
	if v > 0 {
		return fmt.Sprintf("+%.1f%%", v)
	}
	return fmt.Sprintf("%.1f%%", v)
}

func parseMoney(s string) float64 {
	s = strings.NewReplacer("$", "", ",", "", " ", "").Replace(strings.TrimSpace(s))
	if s == "" || s == "N/A" {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v
}

// trimCompany drops the suffixes that make every row the same width and say
// nothing, since the ticker is already there.
func trimCompany(name string) string {
	name = strings.TrimSpace(name)
	for _, suffix := range []string{
		", Inc.", " Inc.", " Inc", ", Ltd.", " Ltd.", " Ltd",
		" Corporation", " Corp.", " Corp", " Company", " Co.",
		" Holdings", " plc", " PLC", " S.A.", " N.V.",
	} {
		name = strings.TrimSuffix(name, suffix)
	}
	return strings.TrimSpace(strings.TrimSuffix(name, ","))
}

func whenLabel(t string) string {
	switch {
	case strings.Contains(t, "pre-market"):
		return "PRE"
	case strings.Contains(t, "after-hours"):
		return "POST"
	default:
		return ""
	}
}

func dayLabel(day, today time.Time) string {
	switch days := int(day.Truncate(24*time.Hour).Sub(today.Truncate(24*time.Hour)).Hours() / 24); days {
	case 0:
		return "TODAY"
	case -1:
		return "YESTERDAY"
	case 1:
		return "TOMORROW"
	default:
		return strings.ToUpper(day.Format("Mon 2 Jan"))
	}
}
