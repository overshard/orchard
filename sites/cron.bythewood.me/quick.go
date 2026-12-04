package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// QuickAlert is one alert read from the quick add box. A day-based alert
// fires DaysBefore days ahead at At, a timed one MinutesBefore the start.
type QuickAlert struct {
	DaysBefore    int
	At            string
	MinutesBefore int
	Timed         bool
}

// QuickToken marks the bytes of the input that were read as one part, so the
// box can highlight them. Kind is date, time, repeat, category, alert or skip.
type QuickToken struct {
	Start, End int
	Kind       string
}

// Parsed is what the quick add box understood from one line of words.
type Parsed struct {
	Title     string
	Category  string
	Start     string
	End       string
	StartTime string
	EndTime   string
	RRule     string
	ExDates   []string
	Alerts    []QuickAlert
	Tokens    []QuickToken
	Problems  []string
	Say       string
}

const (
	qDayW  = `(?:(?:sunday|monday|tuesday|wednesday|thursday|friday|saturday)s?|tues|tue|weds|wed|thurs|thur|thu|fri|sat|sun|mon)`
	qMonW  = `(?:january|february|march|april|may|june|july|august|september|october|november|december|jan|feb|mar|apr|jun|jul|aug|sept|sep|oct|nov|dec)\.?`
	qMonFW = `(?:january|february|march|april|may|june|july|august|september|october|november|december|jan|feb|mar|apr|jun|jul|aug|sept|sep|oct|nov|dec)`
	qOrd   = `(?:st|nd|rd|th)?`
	qTimeW = `(?:\d{1,2}(?::\d{2})? ?(?:am|pm|a|p)|\d{1,2}:\d{2}|noon|midnight)`
	qTimeB = `(?:\d{1,2}(?::\d{2})?(?: ?(?:am|pm|a|p))?|noon|midnight)`
	qNumW  = `(?:\d+|a|an|one|two|three|four|five|six|seven|eight|nine|ten|a couple of|couple of)`
	qDateW = `(?:\d{4}-\d{1,2}-\d{1,2}|` + qMonW + ` ?\d{1,2}` + qOrd + `(?:,? \d{4})?|(?:the )?\d{1,2}` + qOrd + ` (?:of )?` + qMonW + `(?:,? \d{4})?|\d{1,2}/\d{1,2}(?:/\d{2,4})?)`
	qPre   = `(?:(on|by|from|starting|beginning|until|till|thru|through|ending|due) )?`
	qConn  = `(?:-|\x{2013}|to|through|thru|until|till)`
	qNthW  = `(?:first|1st|second|2nd|third|3rd|fourth|4th|fifth|5th|last)`

	qAlertSpec = `(?:\b(?:(\d+) ?|(a|an|one|two|three|four|five|six|seven|eight|nine|ten|a couple of|couple of) )(minutes|minute|mins|min|m|hours|hour|hrs|hr|h|days|day|d|weeks|week|wks|wk|w)\b(?: before| early| ahead| prior)?|\b(?:the |a )?(week|day|night|evening|morning|afternoon) (before|of)(?: at (` + qTimeW + `)\b)?|\bat (` + qTimeW + `)\b|\bon the day)`
)

var (
	qTodoRe      = regexp.MustCompile(`^\s*(?:todo|to-do|to do|task|remind me to)\b:?`)
	qAlertSpecRe = regexp.MustCompile(qAlertSpec)
	qAlertRe     = regexp.MustCompile(`(?:\band )?\b(?:remind(?:er)?|alert|notify|ping)(?: me)?:? ` + qAlertSpec + `(?:,? (?:and )?` + qAlertSpec + `)*`)
	qSkipRe      = regexp.MustCompile(`\b(?:skip|skipping|except|not on|but not|excluding) (?:on )?(` + qDateW + `(?:(?:, ?|,? and | ?& ?)(?:` + qDateW + `|\d{1,2}` + qOrd + `\b))*)\b`)
	qNthRe       = regexp.MustCompile(`\b(?:on )?(the |every |each )?(` + qNthW + `(?:(?:,? and |, ?| ?& ?)(?:the )?` + qNthW + `)*) (` + qDayW + `)(?: (?:of|in) (?:(?:every|each|the|a) )?(month|` + qMonFW + `)(?: every year| each year| yearly| annually)?)?\b`)
	qNthWordRe   = regexp.MustCompile(qNthW)
	qLastDayRe   = regexp.MustCompile(`\b(?:on )?(?:the )?last day (?:of )?(?:every|each|the) month\b|\b(?:every month|monthly|each month) on the last day(?: of the month)?\b`)
	qMonthDayRe  = regexp.MustCompile(`\b(?:on )?(?:the )?(\d{1,2})(?:st|nd|rd|th) (?:day )?(?:of )?(?:every|each|the) month\b|\b(?:every month|monthly|each month) on the (\d{1,2})` + qOrd + `\b`)
	qTheNthRe    = regexp.MustCompile(`\b(?:on )?the (\d{1,2})(?:st|nd|rd|th)\b`)
	qRangeRe     = regexp.MustCompile(`\b` + qPre + `(?:from )?(` + qDateW + `) ?(` + qConn + `) ?(` + qDateW + `|\d{1,2}` + qOrd + `)\b`)
	qListRe      = regexp.MustCompile(`\b` + qPre + `(` + qMonW + ` ?\d{1,2}` + qOrd + `)((?:(?:, ?|,? and |,? & )\d{1,2}` + qOrd + `\b)+)`)
	qDateRe      = regexp.MustCompile(`\b` + qPre + `(` + qDateW + `)\b`)
	qRelDayRe    = regexp.MustCompile(`\b` + qPre + `(today|tonight|tonite|tomorrow|tmrw|tmr)\b`)
	qInRe        = regexp.MustCompile(`\b` + qPre + `in (` + qNumW + `) (minutes|minute|mins|min|hours|hour|hrs|hr|days|day|weeks|week|wks|wk|months|month|years|year)\b`)
	qNextRe      = regexp.MustCompile(`\b` + qPre + `(next|this|coming) (week|month|year|weekend)\b`)
	qTimeRangeRe = regexp.MustCompile(`\b(from )?(` + qTimeB + `) ?(?:-|\x{2013}|to|until|till|thru) ?(` + qTimeB + `)\b`)
	qTimeRe      = regexp.MustCompile(`(?:(?:\bat|\baround|@) ?)?\b(` + qTimeW + `)\b|(?:\bat|\baround|@) ?\b(\d{1,2})\b`)
	qBareHourRe  = regexp.MustCompile(`\b(\d{1,2})\b`)
	qEveryNRe    = regexp.MustCompile(`\bevery (other|second|\d+|two|three|four|five|six) (day|week|month|year)s?\b`)
	qEveryOther  = regexp.MustCompile(`\bevery other\b`)
	qBiweeklyRe  = regexp.MustCompile(`\b(?:biweekly|bi-weekly|fortnightly|every fortnight)\b`)
	qWeekdaysRe  = regexp.MustCompile(`\b(?:(?:every|each|on) (weekday|weekend)s?|(weekday|weekend)s)\b`)
	qDailyRe     = regexp.MustCompile(`\b(?:daily|everyday|every day|each day|nightly)\b`)
	qEveryPartRe = regexp.MustCompile(`\b(?:every|each) (morning|afternoon|evening|night)\b`)
	qWeeklyRe    = regexp.MustCompile(`\b(?:weekly|every week|each week)\b`)
	qMonthlyRe   = regexp.MustCompile(`\b(?:monthly|every month|each month)\b`)
	qYearlyRe    = regexp.MustCompile(`\b(?:yearly|annually|every year|each year)\b`)
	qCountRe     = regexp.MustCompile(`\b(?:for )?(\d+) times\b`)
	qDayRangeRe  = regexp.MustCompile(`\b(?:(every|each|on|from) )?(` + qDayW + `) ?(?:-|\x{2013}|to|thru|through) ?(` + qDayW + `)\b`)
	qDayRunRe    = regexp.MustCompile(`\b(?:(every|each|on|next|this|coming|by|until|till|starting|from|due) )?(` + qDayW + `(?:(?: ?, ?(?:and )?| and | ?& ?| ?/ ?| )` + qDayW + `)*)\b`)
	qDayWordRe   = regexp.MustCompile(qDayW)
	qPartRe      = regexp.MustCompile(`\b(?:(this|in the|at|during the) )?(morning|afternoon|evening|night)\b`)
	qMonthRe     = regexp.MustCompile(`\b(?:(in|by|until|till|through|thru|ending|starting|from|after|next|this|due) )?(` + qMonFW + `)\.?(?: (\d{4}))?\b`)
	partnerRe      = regexp.MustCompile(`\bpartner\b`)
	qBdayRe      = regexp.MustCompile(`\b(?:b-?day|birthday)s?\b`)
	qOffRe       = regexp.MustCompile(`\b(?:time off|days? off|vacation|pto|off)\b`)
	qShiftRe     = regexp.MustCompile(`^' *s? +(?:night |day )?(?:shifts?|works?)\b`)
	qAfterWorkRe = regexp.MustCompile(`\b(?:after work|eod|end of (?:the )?day)\b`)
	qRepeatWord  = regexp.MustCompile(`\b(?:every|everyday|daily|nightly|weekly|biweekly|fortnightly|monthly|yearly|annually|repeats?|repeating)\b`)

	qISORe   = regexp.MustCompile(`^(\d{4})-(\d{1,2})-(\d{1,2})$`)
	qMDRe    = regexp.MustCompile(`^([a-z]+)\.? ?(\d{1,2})(?:st|nd|rd|th)?(?:,? (\d{4}))?$`)
	qDMRe    = regexp.MustCompile(`^(?:the )?(\d{1,2})(?:st|nd|rd|th)? (?:of )?([a-z]+)\.?(?:,? (\d{4}))?$`)
	qSlashRe = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})(?:/(\d{2,4}))?$`)

	qYearRe      = regexp.MustCompile(`\d{4}|/\d{2,4}$`)
	qDigitsRe    = regexp.MustCompile(`\d{1,2}`)
	qSkipSplitRe = regexp.MustCompile(`, ?(?:and )?| and | ?& ?`)
)

var qNums = map[string]int{"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6,
	"seven": 7, "eight": 8, "nine": 9, "ten": 10, "a couple of": 2, "couple of": 2, "other": 2, "second": 2}

var qNth = map[string]int{"first": 1, "1st": 1, "second": 2, "2nd": 2, "third": 3, "3rd": 3,
	"fourth": 4, "4th": 4, "fifth": 5, "5th": 5, "last": -1}

var qParts = map[string]clock{"morning": {9, 0}, "afternoon": {14, 0}, "evening": {18, 0}, "night": {21, 0}}

var qCodes = []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}

// qFiller are the small words that hang off a parsed part and go with it.
var qFiller = []string{"at", "on", "from", "starting", "by", "@", "and", "due"}

type qDated struct {
	start, end time.Time
	list       []time.Time
	dow        int  // a weekday to resolve once the time is known, or -1
	next       bool // "next fri" never means today
	weak       bool // a lone weekday, dropped when something firmer is found
	offSpan    bool // a span that only holds for time off, otherwise just its start
	tok        [2]int
}

type qAlert struct {
	n       int
	unit    byte // m, h, d or w for "2 hours before", 0 for the day phrases
	days    int
	at      clock
	hasAt   bool
	dayPart string
}

type quickParser struct {
	in, low string
	mask    []byte
	now     time.Time
	today   time.Time
	cut     int
	toks    []QuickToken

	todo   bool
	dates  []qDated
	until  time.Time
	ranges [][2]int

	times   []clock
	part    clock
	hasPart bool
	exact   bool

	freq     string
	interval int
	byDays   []int
	monthDay int // -1 is the last day of the month
	nths     []int
	nthDay   int
	byMonth  int
	count    int

	exdates  []time.Time
	alerts   []qAlert
	problems []string
}

// ParseQuick reads one line typed or dictated into the quick add box, on loc's
// wall clock and counted from now. It never fails, what it couldn't place goes
// in the title and anything doubtful in Problems.
func ParseQuick(input string, now time.Time, loc *time.Location) Parsed {
	if loc == nil {
		loc = time.Local
	}
	now = now.In(loc)
	low := []byte(input)
	for i, c := range low {
		if c >= 'A' && c <= 'Z' {
			low[i] = c + 'a' - 'A'
		}
	}
	// Same length replacements keep every byte offset pointing into the input.
	s := strings.NewReplacer("a.m.", "am  ", "p.m.", "pm  ", "\t", " ", "’", "'  ").Replace(string(low))
	q := &quickParser{
		in:    input,
		low:   s,
		mask:  []byte(s),
		now:   now,
		today: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC),
	}
	q.read()
	return q.result()
}

func qGroups(s string, m []int) []string {
	g := make([]string, len(m)/2)
	for i := range g {
		if m[2*i] >= 0 {
			g[i] = s[m[2*i]:m[2*i+1]]
		}
	}
	return g
}

// take claims each match of re that fn accepts, searching again after every
// claim so later matches see the earlier ones masked out.
func (q *quickParser) take(re *regexp.Regexp, kind string, fn func(g []string, m []int) bool) {
	for {
		s := string(q.mask)
		found := false
		for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
			if strings.TrimSpace(s[m[0]:m[1]]) == "" {
				continue
			}
			q.cut = -1
			if fn != nil && !fn(qGroups(s, m), m) {
				continue
			}
			end := m[1]
			if q.cut >= 0 {
				end = q.cut
			}
			q.claim(m[0], end, kind)
			found = true
			break
		}
		if !found {
			return
		}
	}
}

func (q *quickParser) claim(a, b int, kind string) {
	for a < b && q.low[a] == ' ' {
		a++
	}
	for b > a && strings.ContainsRune(" ,", rune(q.low[b-1])) {
		b--
	}
	for i := a; i < b; i++ {
		q.mask[i] = 0
	}
	q.toks = append(q.toks, QuickToken{a, b, kind})
}

// mark finds re without claiming, for words that also stay in the title.
func (q *quickParser) mark(re *regexp.Regexp, kind string) [][]int {
	var out [][]int
	for _, m := range re.FindAllStringIndex(string(q.mask), -1) {
		if q.hyphened(m[0], m[1]) {
			continue
		}
		out = append(out, m)
		q.toks = append(q.toks, QuickToken{m[0], m[1], kind})
	}
	return out
}

// hyphened is true for a word inside off-site or kick-off or sun-dried.
func (q *quickParser) hyphened(a, b int) bool {
	return b+1 < len(q.low) && q.low[b] == '-' && q.low[b+1] >= 'a' && q.low[b+1] <= 'z' ||
		a > 1 && q.low[a-1] == '-' && q.low[a-2] >= 'a' && q.low[a-2] <= 'z'
}

// followsTime is true when what comes after b makes the number before it an
// hour, like the 2 in "dec 10, 2:30" or "dec 10 to 2pm".
func (q *quickParser) followsTime(b int) bool {
	rest := q.low[b:]
	if strings.HasPrefix(rest, ":") {
		return true
	}
	rest = strings.TrimPrefix(rest, " ")
	for _, s := range []string{"am", "pm", "a", "p"} {
		if strings.HasPrefix(rest, s) && (len(rest) == len(s) || !qWordByte(rest[len(s)])) {
			return true
		}
	}
	return false
}

func qWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

// touches is true when a claimed part sits right before or after a:b, with
// only spaces, commas or a filler word between.
func (q *quickParser) touches(a, b int) bool {
	left := strings.TrimRight(string(q.mask[:a]), " ,")
	for _, f := range qFiller {
		if strings.HasSuffix(left, " "+f) || left == f {
			left = strings.TrimRight(strings.TrimSuffix(left, f), " ,")
		}
	}
	if left != "" && left[len(left)-1] == 0 {
		return true
	}
	right := strings.TrimLeft(string(q.mask[b:]), " ,")
	for _, f := range qFiller {
		if strings.HasPrefix(right, f+" ") {
			right = strings.TrimLeft(strings.TrimPrefix(right, f), " ,")
		}
	}
	return right != "" && right[0] == 0
}

func (q *quickParser) tokenAt(i int) string {
	for _, t := range q.toks {
		if i >= t.Start && i < t.End {
			return t.Kind
		}
	}
	return ""
}

func (q *quickParser) addDate(pre string, d qDated) {
	switch pre {
	case "until", "till", "thru", "through", "ending":
		q.until = d.start
		if d.dow >= 0 {
			q.until = q.nextDow(d.dow, false)
		}
		if !d.end.IsZero() {
			q.until = d.end
		}
		return
	}
	q.dates = append(q.dates, d)
}

func (q *quickParser) read() {
	q.take(qTodoRe, "category", func(g []string, m []int) bool {
		q.todo = true
		return true
	})
	q.take(qAlertRe, "alert", func(g []string, m []int) bool {
		q.alerts = append(q.alerts, q.readAlerts(string(q.mask[m[0]:m[1]]))...)
		return true
	})
	q.take(qSkipRe, "skip", func(g []string, m []int) bool {
		var out []time.Time
		var prev time.Time
		for _, part := range qSkipSplitRe.Split(g[1], -1) {
			t, ok := q.resolve(part)
			if !ok && !prev.IsZero() {
				if n, err := strconv.Atoi(strings.TrimRight(part, "stndrh")); err == nil && n >= 1 && n <= daysIn(prev.Month(), prev.Year()) {
					t, ok = time.Date(prev.Year(), prev.Month(), n, 0, 0, 0, 0, time.UTC), true
				}
			}
			if !ok {
				return false
			}
			out, prev = append(out, t), t
		}
		q.exdates = append(q.exdates, out...)
		return true
	})
	q.take(qNthRe, "repeat", func(g []string, m []int) bool {
		if g[4] == "" && g[1] != "every " && g[1] != "each " {
			return false
		}
		q.nths = nil
		for _, w := range qNthWordRe.FindAllString(g[2], -1) {
			if n := qNth[w]; !slices.Contains(q.nths, n) {
				q.nths = append(q.nths, n)
			}
		}
		q.nthDay = dayIndex(g[3])
		q.freq = "MONTHLY"
		if g[4] != "" && g[4] != "month" {
			q.freq, q.byMonth = "YEARLY", monthIndex(g[4])+1
		}
		return true
	})
	q.take(qLastDayRe, "repeat", func(g []string, m []int) bool {
		q.freq, q.monthDay = "MONTHLY", -1
		return true
	})
	q.take(qMonthDayRe, "repeat", func(g []string, m []int) bool {
		n, _ := strconv.Atoi(g[1] + g[2])
		if n < 1 || n > 31 {
			return false
		}
		q.freq, q.monthDay = "MONTHLY", n
		return true
	})
	q.take(qRangeRe, "date", func(g []string, m []int) bool {
		if q.followsTime(m[1]) {
			return false
		}
		a, ok := q.resolve(g[2])
		if !ok {
			return false
		}
		b, ok := q.resolve(g[4])
		if !ok {
			n, err := strconv.Atoi(strings.TrimRight(g[4], "stndrh"))
			if err != nil || n < 1 || n > 31 {
				return false
			}
			y, mo := a.Year(), a.Month()
			if n < a.Day() {
				mo++
			}
			b = time.Date(y, mo, n, 0, 0, 0, 0, time.UTC)
		} else if b.Before(a) && !qHasYear(g[4]) {
			b = b.AddDate(1, 0, 0)
		}
		tok := [2]int{m[0], m[1]}
		if g[3] == "until" || g[3] == "till" {
			q.addDate(g[1], qDated{start: a, dow: -1, tok: tok})
			q.until = b
			q.ranges = append(q.ranges, tok)
			return true
		}
		q.addDate(g[1], qDated{start: a, end: b, dow: -1, tok: tok})
		q.ranges = append(q.ranges, tok)
		return true
	})
	q.take(qListRe, "date", func(g []string, m []int) bool {
		first, ok := q.resolve(g[2])
		if !ok {
			return false
		}
		list := []time.Time{first}
		end := m[4]
		for _, sm := range qDigitsRe.FindAllStringIndex(g[3], -1) {
			at := m[6] + sm[0]
			stop := m[6] + sm[1]
			for stop < len(q.low) && q.low[stop] >= 'a' && q.low[stop] <= 'z' {
				stop++
			}
			if q.followsTime(stop) {
				break
			}
			n, _ := strconv.Atoi(q.low[at : m[6]+sm[1]])
			last := list[len(list)-1]
			d := time.Date(last.Year(), last.Month(), n, 0, 0, 0, 0, time.UTC)
			if n < last.Day() {
				d = time.Date(last.Year(), last.Month()+1, n, 0, 0, 0, 0, time.UTC)
			}
			if n < 1 || n > 31 || d.Day() != n {
				return false
			}
			list = append(list, d)
			end = stop
		}
		if len(list) < 2 {
			return false
		}
		q.cut = end
		q.addDate(g[1], qDated{start: first, list: list, dow: -1, tok: [2]int{m[0], end}})
		return true
	})
	q.take(qDateRe, "date", func(g []string, m []int) bool {
		if q.followsTime(m[1]) {
			return false
		}
		t, ok := q.resolve(g[2])
		if !ok {
			return false
		}
		q.addDate(g[1], qDated{start: t, dow: -1, tok: [2]int{m[0], m[1]}})
		return true
	})
	q.take(qRelDayRe, "date", func(g []string, m []int) bool {
		t := q.today
		switch g[2] {
		case "tomorrow", "tmrw", "tmr":
			t = t.AddDate(0, 0, 1)
		case "tonight", "tonite":
			q.part, q.hasPart = clock{21, 0}, true
		}
		q.addDate(g[1], qDated{start: t, dow: -1, tok: [2]int{m[0], m[1]}})
		return true
	})
	q.take(qInRe, "date", func(g []string, m []int) bool {
		n, ok := qNums[g[2]]
		if !ok {
			n, _ = strconv.Atoi(g[2])
		}
		if n < 1 || n > 3650 {
			return false
		}
		tok := [2]int{m[0], m[1]}
		switch g[3][0] {
		case 'm':
			if strings.HasPrefix(g[3], "mo") {
				q.addDate(g[1], qDated{start: q.today.AddDate(0, n, 0), dow: -1, tok: tok})
				return true
			}
			q.inExact(time.Duration(n)*time.Minute, g[1], tok)
		case 'h':
			q.inExact(time.Duration(n)*time.Hour, g[1], tok)
		case 'd':
			q.addDate(g[1], qDated{start: q.today.AddDate(0, 0, n), dow: -1, tok: tok})
		case 'w':
			q.addDate(g[1], qDated{start: q.today.AddDate(0, 0, 7*n), dow: -1, tok: tok})
		case 'y':
			q.addDate(g[1], qDated{start: q.today.AddDate(n, 0, 0), dow: -1, tok: tok})
		}
		return true
	})
	q.take(qNextRe, "date", func(g []string, m []int) bool {
		tok := [2]int{m[0], m[1]}
		wd := int(q.today.Weekday())
		var d qDated
		switch g[3] {
		case "week":
			mon := q.today.AddDate(0, 0, (8-wd)%7)
			if wd == 1 {
				mon = q.today.AddDate(0, 0, 7)
			}
			if g[2] == "this" {
				mon = q.today.AddDate(0, 0, -((wd + 6) % 7))
			}
			d = qDated{start: mon, end: mon.AddDate(0, 0, 4), offSpan: true}
		case "weekend":
			sat := q.today.AddDate(0, 0, (6-wd+7)%7)
			if wd == 0 {
				sat = q.today.AddDate(0, 0, -1)
			}
			if g[2] == "next" && wd != 6 && wd != 0 {
				sat = sat.AddDate(0, 0, 7)
			}
			d = qDated{start: sat, end: sat.AddDate(0, 0, 1), offSpan: true}
		case "month":
			d = qDated{start: time.Date(q.today.Year(), q.today.Month()+1, 1, 0, 0, 0, 0, time.UTC)}
			if g[2] == "this" {
				d.start = q.today
			}
		case "year":
			d = qDated{start: time.Date(q.today.Year()+1, 1, 1, 0, 0, 0, 0, time.UTC)}
			if g[2] == "this" {
				d.start = q.today
			}
		}
		d.dow, d.tok = -1, tok
		q.addDate(g[1], d)
		if d.offSpan {
			q.ranges = append(q.ranges, tok)
		}
		return true
	})
	q.take(qTimeRangeRe, "time", func(g []string, m []int) bool {
		if len(q.times) > 0 {
			return false
		}
		a, aMark, ok1 := qReadClock(g[2])
		b, bMark, ok2 := qReadClock(g[3])
		if !ok1 || !ok2 || !aMark && !bMark && g[1] == "" {
			return false
		}
		switch {
		case !aMark && bMark && a.h <= 12 && b.h >= 12 && a.h+12 < b.h:
			a.h += 12
		case !aMark:
			a = qGuess(a)
		}
		switch {
		case bMark || b.h >= 12:
		case !aMark:
			b = qGuess(b)
		case a.h >= 12 && b.h+12 > a.h, a.h < 12 && b.h <= a.h:
			b.h += 12
		}
		q.times = []clock{a, b}
		return true
	})
	q.take(qTimeRe, "time", func(g []string, m []int) bool {
		if len(q.times) > 0 {
			q.problems = append(q.problems, "found more than one time, used the first")
			return false
		}
		tok := g[1]
		if tok == "" {
			tok = g[2]
			if strings.HasPrefix(q.low[m[1]:], ":") || strings.HasPrefix(q.low[m[1]:], "/") {
				return false
			}
		}
		c, marked, ok := qReadClock(tok)
		if !ok {
			return false
		}
		if !marked {
			c = qGuess(c)
		}
		q.times = []clock{c}
		return true
	})
	q.problems = slices.Compact(q.problems)

	q.take(qEveryNRe, "repeat", func(g []string, m []int) bool {
		n, ok := qNums[g[1]]
		if !ok {
			n, _ = strconv.Atoi(g[1])
		}
		if n < 1 || n > 99 {
			return false
		}
		q.freq = map[string]string{"day": "DAILY", "week": "WEEKLY", "month": "MONTHLY", "year": "YEARLY"}[g[2]]
		q.interval = n
		return true
	})
	q.take(qEveryOther, "repeat", func(g []string, m []int) bool {
		q.interval = 2
		return true
	})
	q.take(qBiweeklyRe, "repeat", func(g []string, m []int) bool {
		q.freq, q.interval = "WEEKLY", 2
		return true
	})
	q.take(qWeekdaysRe, "repeat", func(g []string, m []int) bool {
		q.freq = "WEEKLY"
		if g[1]+g[2] == "weekday" {
			q.byDays = append(q.byDays, 1, 2, 3, 4, 5)
		} else {
			q.byDays = append(q.byDays, 6, 0)
		}
		return true
	})
	q.take(qEveryPartRe, "repeat", func(g []string, m []int) bool {
		q.freq = "DAILY"
		q.part, q.hasPart = qParts[g[1]], true
		return true
	})
	q.take(qDailyRe, "repeat", func(g []string, m []int) bool {
		q.freq = "DAILY"
		if g[0] == "nightly" {
			q.part, q.hasPart = qParts["night"], true
		}
		return true
	})
	q.take(qWeeklyRe, "repeat", func(g []string, m []int) bool {
		if q.freq == "" {
			q.freq = "WEEKLY"
		}
		return true
	})
	q.take(qMonthlyRe, "repeat", func(g []string, m []int) bool {
		q.freq = "MONTHLY"
		return true
	})
	q.take(qYearlyRe, "repeat", func(g []string, m []int) bool {
		if q.freq == "" || q.byMonth == 0 {
			q.freq = "YEARLY"
		}
		return true
	})
	q.take(qCountRe, "repeat", func(g []string, m []int) bool {
		q.count, _ = strconv.Atoi(g[1])
		return q.count > 0
	})

	q.weekdays()

	q.take(qAfterWorkRe, "time", func(g []string, m []int) bool {
		if !q.hasPart {
			q.part, q.hasPart = clock{17, 30}, true
		}
		return true
	})
	q.take(qBareHourRe, "time", func(g []string, m []int) bool {
		if len(q.times) > 0 {
			return false
		}
		left := strings.TrimRight(string(q.mask[:m[0]]), " ")
		if left == "" || left[len(left)-1] != 0 {
			return false
		}
		i := len(left) - 1
		if k := q.tokenAt(i); k != "date" && k != "repeat" || !(q.low[i] >= 'a' && q.low[i] <= 'z') {
			return false
		}
		if strings.HasPrefix(q.low[m[1]:], ":") || strings.HasPrefix(q.low[m[1]:], "/") {
			return false
		}
		n, _ := strconv.Atoi(g[1])
		if n < 1 || n > 12 {
			return false
		}
		q.times = []clock{qGuess(clock{n, 0})}
		return true
	})
	q.take(qPartRe, "time", func(g []string, m []int) bool {
		if g[1] == "" {
			left := strings.TrimRight(string(q.mask[:m[0]]), " ")
			if left == "" || left[len(left)-1] != 0 {
				return false
			}
			if k := q.tokenAt(len(left) - 1); k != "date" && k != "repeat" {
				return false
			}
		}
		q.part, q.hasPart = qParts[g[2]], true
		return true
	})
	q.take(qMonthRe, "date", func(g []string, m []int) bool {
		mon := monthIndex(g[2]) + 1
		full := slices.Contains(fullMonths, g[2]) && g[2] != "may"
		if g[1] == "" && g[3] == "" && (!full || q.hasDate()) {
			return false
		}
		y := q.today.Year()
		if g[3] != "" {
			y, _ = strconv.Atoi(g[3])
		} else if time.Month(mon) < q.today.Month() || g[1] == "next" && time.Month(mon) == q.today.Month() {
			y++
		}
		first := time.Date(y, time.Month(mon), 1, 0, 0, 0, 0, time.UTC)
		if first.Before(q.today) && g[1] != "this" {
			first = q.today
		}
		tok := [2]int{m[0], m[1]}
		switch g[1] {
		case "until", "till", "through", "thru", "ending":
			q.until = first.AddDate(0, 1, -first.Day())
		default:
			q.dates = append(q.dates, qDated{start: first, dow: -1, tok: tok})
		}
		return true
	})
	q.take(qTheNthRe, "date", func(g []string, m []int) bool {
		n, _ := strconv.Atoi(g[1])
		if n < 1 || n > 31 || q.monthDay != 0 {
			return false
		}
		q.monthDay = n
		return true
	})
}

func (q *quickParser) inExact(d time.Duration, pre string, tok [2]int) {
	t := q.now.Add(d).Truncate(time.Minute)
	q.addDate(pre, qDated{start: time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), dow: -1, tok: tok})
	if len(q.times) == 0 {
		q.times = []clock{{t.Hour(), t.Minute()}}
		q.exact = true
	}
}

func (q *quickParser) hasDate() bool {
	return len(q.dates) > 0 || q.freq != "" || q.interval > 0 || len(q.byDays) > 0 || q.monthDay != 0
}

// weekdays reads day names. A list, a plural or a day next to a repeat is a
// weekly repeat. A lone day is the next such day, unless it sits apart from
// everything date-like while some other date exists, then it's a title word.
func (q *quickParser) weekdays() {
	weekly := q.interval > 0 || q.freq == "WEEKLY"
	q.take(qDayRangeRe, "repeat", func(g []string, m []int) bool {
		a, b := dayIndex(g[2]), dayIndex(g[3])
		if a < 0 || b < 0 || a == b {
			return false
		}
		var ds []int
		for d := a; ; d = (d + 1) % 7 {
			ds = append(ds, d)
			if d == b {
				break
			}
		}
		if !weekly && g[1] != "every" && g[1] != "each" && q.offNear(m[0], m[1]) {
			start := q.nextDow(a, false)
			tok := [2]int{m[0], m[1]}
			q.dates = append(q.dates, qDated{start: start, end: start.AddDate(0, 0, len(ds)-1), dow: -1, tok: tok})
			q.ranges = append(q.ranges, tok)
			return true
		}
		q.byDays = append(q.byDays, ds...)
		return true
	})

	type run struct {
		m     []int
		pre   string
		days  []int
		score int
	}
	s := string(q.mask)
	var singles []run
	other := q.hasDate()
	for _, m := range qDayRunRe.FindAllStringSubmatchIndex(s, -1) {
		g := qGroups(s, m)
		if q.hyphened(m[4], m[5]) {
			continue
		}
		words := qDayWordRe.FindAllString(g[2], -1)
		var ds []int
		plural := false
		for _, w := range words {
			if d := dayIndex(w); d >= 0 && !slices.Contains(ds, d) {
				ds = append(ds, d)
			}
			plural = plural || len(w) > 6 && strings.HasSuffix(w, "s") && w != "tues" && w != "thurs"
		}
		if len(ds) == 0 {
			continue
		}
		r := run{m: m, pre: g[1], days: ds}
		switch {
		case len(ds) > 1 || plural || r.pre == "every" || r.pre == "each" || weekly && r.pre != "until" && r.pre != "till":
			q.byDays = append(q.byDays, ds...)
			q.claim(m[0], m[1], "repeat")
		case r.pre == "until" || r.pre == "till":
			q.until = q.nextDow(ds[0], false)
			q.claim(m[0], m[1], "date")
		case r.pre != "":
			q.dates = append(q.dates, qDated{dow: ds[0], next: r.pre == "next", tok: [2]int{m[0], m[1]}})
			q.claim(m[0], m[1], "date")
		default:
			if q.touches(m[0], m[1]) {
				r.score += 4
			}
			if strings.Trim(strings.ReplaceAll(s[m[1]:], "\x00", ""), " ,.!") == "" {
				r.score += 2
			}
			if len(g[2]) > 5 {
				r.score++
			}
			singles = append(singles, r)
		}
	}
	best := -1
	for i, r := range singles {
		if other && r.score >= 4 {
			q.dates = append(q.dates, qDated{dow: r.days[0], weak: true, tok: [2]int{r.m[0], r.m[1]}})
			q.claim(r.m[0], r.m[1], "date")
		}
		if best < 0 || r.score >= singles[best].score {
			best = i
		}
	}
	if !other && best >= 0 {
		r := singles[best]
		q.dates = append(q.dates, qDated{dow: r.days[0], tok: [2]int{r.m[0], r.m[1]}})
		q.claim(r.m[0], r.m[1], "date")
	}
}

// offNear is true when an off word leads the phrase or sits right by a:b.
func (q *quickParser) offNear(a, b int) bool {
	for _, m := range qOffRe.FindAllStringIndex(q.low, -1) {
		if q.hyphened(m[0], m[1]) {
			continue
		}
		if q.leads(m[0]) || q.gapOK(m[1], a) || q.gapOK(b, m[0]) {
			return true
		}
	}
	return false
}

func (q *quickParser) leads(i int) bool {
	lead := strings.TrimLeft(string(q.mask), " \x00:")
	return len(q.mask)-len(lead) == i
}

// gapOK is true when the input between a and b is only spaces, commas and
// filler words.
func (q *quickParser) gapOK(a, b int) bool {
	if a > b {
		return false
	}
	for _, w := range strings.FieldsFunc(q.low[a:b], func(r rune) bool { return r == ' ' || r == ',' }) {
		if !slices.Contains(qFiller, w) {
			return false
		}
	}
	return true
}

func (q *quickParser) nextDow(d int, todayOK bool) time.Time {
	ahead := (d - int(q.today.Weekday()) + 7) % 7
	if ahead == 0 && !todayOK {
		ahead = 7
	}
	return q.today.AddDate(0, 0, ahead)
}

// readAlerts turns the words after remind or alert into alerts.
func (q *quickParser) readAlerts(s string) []qAlert {
	var out []qAlert
	for _, g := range qAlertSpecRe.FindAllStringSubmatch(s, -1) {
		a := qAlert{}
		switch {
		case g[1]+g[2] != "":
			n, ok := qNums[g[2]]
			if !ok {
				n, _ = strconv.Atoi(g[1])
			}
			a.n, a.unit = n, g[3][0]
			if strings.HasPrefix(g[3], "mi") {
				a.unit = 'm'
			}
		case g[4] != "":
			a.dayPart = g[4]
			if g[5] == "before" {
				a.days = 1
				if g[4] == "week" {
					a.days = 7
				}
			}
			if g[6] != "" {
				if c, marked, ok := qReadClock(g[6]); ok {
					if !marked {
						c = qGuess(c)
					}
					a.at, a.hasAt = c, true
				}
			}
		case g[7] != "":
			c, marked, ok := qReadClock(g[7])
			if !ok {
				continue
			}
			if !marked {
				c = qGuess(c)
			}
			a.at, a.hasAt = c, true
		}
		out = append(out, a)
	}
	return out
}

func qReadClock(s string) (clock, bool, bool) {
	s = strings.ReplaceAll(s, " ", "")
	marked := s == "noon" || s == "midnight" || strings.ContainsAny(s, "ap")
	c, ok := parseClock(s)
	if ok && !marked && c.h > 12 {
		marked = true
	}
	return c, marked, ok
}

// qGuess reads an hour said without am or pm the way people mean it, 7 to 11
// in the morning and 12 to 6 in the afternoon.
func qGuess(c clock) clock {
	if c.h >= 1 && c.h <= 6 {
		c.h += 12
	}
	return c
}

func qHasYear(s string) bool {
	return qYearRe.MatchString(s)
}

// resolve reads one written date. A date without a year that has passed is
// next year's.
func (q *quickParser) resolve(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	var y, mo, d int
	if g := qISORe.FindStringSubmatch(s); g != nil {
		y, _ = strconv.Atoi(g[1])
		mo, _ = strconv.Atoi(g[2])
		d, _ = strconv.Atoi(g[3])
	} else if g := qMDRe.FindStringSubmatch(s); g != nil {
		mo = monthIndex(g[1]) + 1
		d, _ = strconv.Atoi(g[2])
		y, _ = strconv.Atoi(g[3])
	} else if g := qDMRe.FindStringSubmatch(s); g != nil {
		mo = monthIndex(g[2]) + 1
		d, _ = strconv.Atoi(g[1])
		y, _ = strconv.Atoi(g[3])
	} else if g := qSlashRe.FindStringSubmatch(s); g != nil {
		mo, _ = strconv.Atoi(g[1])
		d, _ = strconv.Atoi(g[2])
		y, _ = strconv.Atoi(g[3])
		if y > 0 && y < 100 {
			y += 2000
		}
	} else {
		return time.Time{}, false
	}
	if mo < 1 || mo > 12 || d < 1 || d > 31 {
		return time.Time{}, false
	}
	if y == 0 {
		y = q.today.Year()
		if time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC).Before(q.today) {
			y++
		}
		for d > daysIn(time.Month(mo), y) && y < q.today.Year()+8 {
			y++
		}
	}
	if d > daysIn(time.Month(mo), y) {
		return time.Time{}, false
	}
	return time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC), true
}

// nthIn is the nth weekday of a month, counting back from the end when n is -1.
func qNthIn(y int, m time.Month, n, dow int) (time.Time, bool) {
	if n < 0 {
		last := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC)
		return last.AddDate(0, 0, -((int(last.Weekday()) - dow + 7) % 7)), true
	}
	first := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
	t := first.AddDate(0, 0, (dow-int(first.Weekday())+7)%7+7*(n-1))
	return t, t.Month() == m
}

// firstMatch is the first day from today that a repeat lands on.
func (q *quickParser) firstMatch(freq string, ds []int) time.Time {
	switch {
	case freq == "WEEKLY" && len(ds) > 0:
		for i := 0; i < 7; i++ {
			t := q.today.AddDate(0, 0, i)
			if slices.Contains(ds, int(t.Weekday())) {
				return t
			}
		}
	case len(q.nths) > 0:
		for k := 0; k < 30; k++ {
			y, m := q.today.Year(), q.today.Month()+time.Month(k)
			if q.byMonth > 0 {
				y, m = q.today.Year()+k, time.Month(q.byMonth)
			}
			var best time.Time
			for _, n := range q.nths {
				if t, ok := qNthIn(y, m, n, q.nthDay); ok && !t.Before(q.today) && (best.IsZero() || t.Before(best)) {
					best = t
				}
			}
			if !best.IsZero() {
				return best
			}
		}
	case q.monthDay != 0:
		return q.nextMonthDay(q.monthDay)
	}
	return q.today
}

func (q *quickParser) nextMonthDay(n int) time.Time {
	if n < 0 {
		return time.Date(q.today.Year(), q.today.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	}
	for k := 0; k < 24; k++ {
		first := time.Date(q.today.Year(), q.today.Month()+time.Month(k), 1, 0, 0, 0, 0, time.UTC)
		if n > daysIn(first.Month(), first.Year()) {
			continue
		}
		if t := first.AddDate(0, 0, n-1); !t.Before(q.today) {
			return t
		}
	}
	return q.today
}

func (q *quickParser) category(marks map[string][][]int) string {
	switch {
	case q.todo:
		return "todo"
	case len(marks["birthday"]) > 0:
		return "birthday"
	case q.partnerLeads(marks["partner"]):
		if q.partnerOff(marks["partner"], marks["off"]) {
			return "off"
		}
		return "partner"
	}
	for _, m := range marks["off"] {
		if q.leads(m[0]) || q.offRange(m) {
			return "off"
		}
	}
	return "event"
}

func (q *quickParser) offRange(off []int) bool {
	for _, r := range q.ranges {
		if q.gapOK(off[1], r[0]) || q.gapOK(r[1], off[0]) {
			return true
		}
	}
	return false
}

// partnerOff is "partner off mar 2-4", her name and an off word together by a
// date range, which is her time off and not a shift.
func (q *quickParser) partnerOff(names, offs [][]int) bool {
	for _, n := range names {
		for _, o := range offs {
			if q.gapOK(n[1], o[0]) && q.offRange(o) {
				return true
			}
		}
	}
	return false
}

// partnerLeads is her name opening the phrase as the one working, so "partner's
// dad over sunday" is an ordinary event but "partner's shift" is hers.
func (q *quickParser) partnerLeads(marks [][]int) bool {
	for _, m := range marks {
		rest := string(q.mask[m[1]:])
		if !q.leads(m[0]) {
			continue
		}
		if !strings.HasPrefix(rest, "'") || qShiftRe.MatchString(rest) {
			return true
		}
	}
	return false
}

func (q *quickParser) result() Parsed {
	marks := map[string][][]int{
		"partner":  q.mark(partnerRe, "category"),
		"birthday": q.mark(qBdayRe, "category"),
	}
	for _, m := range qOffRe.FindAllStringIndex(string(q.mask), -1) {
		if !q.hyphened(m[0], m[1]) {
			marks["off"] = append(marks["off"], m)
		}
	}
	p := Parsed{Category: q.category(marks)}
	if p.Category == "off" {
		for _, m := range marks["off"] {
			q.toks = append(q.toks, QuickToken{m[0], m[1], "category"})
		}
	}

	var st, et clock
	hasT, hasE := false, false
	if len(q.times) > 0 {
		st, hasT = q.times[0], true
		if len(q.times) > 1 {
			et, hasE = q.times[1], true
		}
	} else if q.hasPart {
		st, hasT = q.part, true
	}
	later := hasT && st.h*60+st.m > q.now.Hour()*60+q.now.Minute()

	var start, end time.Time
	var list []time.Time
	pick := -1
	for i, d := range q.dates {
		if !d.weak && pick >= 0 && !q.dates[pick].weak {
			q.problems = append(q.problems, "found more than one date, used the first")
			break
		}
		if pick < 0 || q.dates[pick].weak && !d.weak {
			pick = i
		}
	}
	if pick >= 0 {
		d := q.dates[pick]
		start, end, list = d.start, d.end, d.list
		if d.dow >= 0 {
			start = q.nextDow(d.dow, later && !d.next)
		}
		if d.offSpan && p.Category != "off" {
			end = time.Time{}
		}
	}

	freq, ds := q.freq, q.byDays
	if freq == "" && (len(ds) > 0 || q.interval > 0) {
		freq = "WEEKLY"
	}
	if freq == "" && len(list) > 1 {
		last := list[len(list)-1]
		if last.Sub(list[0]) > 62*24*time.Hour {
			q.problems = append(q.problems, "those dates are too far apart for one entry, only the first was used")
		} else {
			freq, end = "DAILY", time.Time{}
			for t := list[0]; t.Before(last); t = t.AddDate(0, 0, 1) {
				if !slices.ContainsFunc(list, t.Equal) {
					q.exdates = append(q.exdates, t)
				}
			}
			if q.until.IsZero() {
				q.until = last
			}
		}
	}
	if freq == "" && p.Category == "birthday" && !start.IsZero() {
		freq = "YEARLY"
	}
	if freq == "" && start.IsZero() && q.monthDay > 0 {
		start = q.nextMonthDay(q.monthDay)
	}
	if start.IsZero() && freq != "" {
		start = q.firstMatch(freq, ds)
	}
	if start.IsZero() && hasT && !q.exact {
		start = q.today
		if !later {
			start = start.AddDate(0, 0, 1)
		}
	}
	if start.IsZero() && !q.until.IsZero() && freq == "" {
		start = q.today
	}
	if freq == "WEEKLY" && len(ds) == 0 && !start.IsZero() {
		ds = []int{int(start.Weekday())}
	}

	if !q.until.IsZero() {
		switch {
		case !start.IsZero() && q.until.Before(start):
			q.problems = append(q.problems, "the until date "+qSayDay(q.until, q.today)+" is before the start "+qSayDay(start, q.today))
		case freq == "":
			end = q.until
		}
	}
	if !end.IsZero() && end.Before(start) {
		q.problems = append(q.problems, "it ends before it starts")
	}

	if freq != "" {
		r := "FREQ=" + freq
		if q.interval > 1 {
			r += ";INTERVAL=" + strconv.Itoa(q.interval)
		}
		switch {
		case len(q.nths) > 0:
			if q.byMonth > 0 {
				r += ";BYMONTH=" + strconv.Itoa(q.byMonth)
			}
			var codes []string
			for _, n := range q.nths {
				codes = append(codes, strconv.Itoa(n)+qCodes[q.nthDay])
			}
			r += ";BYDAY=" + strings.Join(codes, ",")
		case freq == "WEEKLY":
			r += ";BYDAY=" + qByDay(ds)
		case freq == "MONTHLY" && q.monthDay != 0:
			r += ";BYMONTHDAY=" + strconv.Itoa(q.monthDay)
		}
		if q.count > 0 {
			r += ";COUNT=" + strconv.Itoa(q.count)
		}
		if !q.until.IsZero() {
			r += ";UNTIL=" + q.until.Format("20060102")
		}
		p.RRule = r
	}

	if !start.IsZero() {
		p.Start = start.Format("2006-01-02")
	}
	if !end.IsZero() && !end.Equal(start) {
		p.End = end.Format("2006-01-02")
	}
	if hasT {
		p.StartTime = fmt.Sprintf("%02d:%02d", st.h, st.m)
	}
	if hasE {
		p.EndTime = fmt.Sprintf("%02d:%02d", et.h, et.m)
	}
	slices.SortFunc(q.exdates, func(a, b time.Time) int { return a.Compare(b) })
	for _, t := range slices.Compact(q.exdates) {
		p.ExDates = append(p.ExDates, t.Format("2006-01-02"))
	}

	for _, a := range q.alerts {
		at := "06:00"
		if a.hasAt {
			at = fmt.Sprintf("%02d:%02d", a.at.h, a.at.m)
		} else if c, ok := qParts[a.dayPart]; ok && a.dayPart != "morning" {
			at = fmt.Sprintf("%02d:%02d", c.h, c.m)
		}
		switch a.unit {
		case 'm', 'h':
			mins := a.n
			if a.unit == 'h' {
				mins *= 60
			}
			p.Alerts = append(p.Alerts, QuickAlert{MinutesBefore: mins, Timed: true})
		case 'd', 'w':
			days := a.n
			if a.unit == 'w' {
				days *= 7
			}
			if hasT {
				p.Alerts = append(p.Alerts, QuickAlert{MinutesBefore: days * 1440, Timed: true})
			} else {
				p.Alerts = append(p.Alerts, QuickAlert{DaysBefore: days, At: at})
			}
		default:
			p.Alerts = append(p.Alerts, QuickAlert{DaysBefore: a.days, At: at})
		}
	}

	p.Title = q.title(p.Category)
	for _, m := range qRepeatWord.FindAllStringIndex(string(q.mask), -1) {
		if !q.hyphened(m[0], m[1]) {
			q.problems = append(q.problems, "couldn't read the repeat after \""+q.low[m[0]:m[1]]+"\"")
			break
		}
	}
	if p.Start == "" && (p.Category != "todo" || p.RRule != "" || p.End != "") {
		q.problems = append(q.problems, "needs a date")
	}
	p.Problems = q.problems
	slices.SortStableFunc(q.toks, func(a, b QuickToken) int { return a.Start - b.Start })
	p.Tokens = q.toks
	p.Say = q.say(p, start, end, st, et, hasT, hasE, freq, ds)
	return p
}

func qByDay(ds []int) string {
	ds = slices.Clone(ds)
	slices.SortFunc(ds, func(a, b int) int { return (a+6)%7 - (b+6)%7 })
	ds = slices.Compact(ds)
	codes := make([]string, len(ds))
	for i, d := range ds {
		codes[i] = qCodes[d]
	}
	return strings.Join(codes, ",")
}

// title is what's left of the input once the parsed parts are taken out,
// minus the filler words that went with them.
func (q *quickParser) title(cat string) string {
	var segs []string
	cur := []byte{}
	flush := func(beforeClaim bool) {
		words := strings.Fields(string(cur))
		for beforeClaim && len(words) > 0 && slices.Contains(qFiller, strings.ToLower(words[len(words)-1])) {
			words = words[:len(words)-1]
		}
		if len(words) > 0 {
			segs = append(segs, strings.Join(words, " "))
		}
		cur = cur[:0]
	}
	for i := 0; i < len(q.in); i++ {
		switch {
		case q.mask[i] == 0:
			if len(cur) > 0 {
				flush(true)
			}
		case q.low[i] == ' ':
			cur = append(cur, ' ')
		default:
			_, n := utf8.DecodeRuneInString(q.in[i:])
			cur = append(cur, q.in[i:i+n]...)
			i += n - 1
		}
	}
	flush(false)
	t := strings.Join(segs, " ")
	t = strings.Trim(t, " ,;:-&")
	for _, f := range []string{"and ", "And "} {
		t = strings.TrimPrefix(t, f)
	}
	t = strings.TrimSuffix(t, " and")
	t = strings.ReplaceAll(t, " ,", ",")
	if cat == "off" {
		switch strings.ToLower(t) {
		case "off":
			t = "Time off"
		case "pto":
			t = "PTO"
		}
	}
	if t != "" && t[0] >= 'a' && t[0] <= 'z' {
		t = string(t[0]-'a'+'A') + t[1:]
	}
	return t
}

func qSayDay(t, today time.Time) string {
	if t.Year() != today.Year() {
		return t.Format("Mon Jan 2, 2006")
	}
	return t.Format("Mon Jan 2")
}

func qList(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

func (q *quickParser) say(p Parsed, start, end time.Time, st, et clock, hasT, hasE bool, freq string, ds []int) string {
	what := p.Title
	if what == "" {
		what = "Something"
	}
	switch p.Category {
	case "todo":
		what += " as a todo"
	case "off":
		if what != "Time off" {
			what += " as time off"
		}
	case "birthday":
		what += " as a birthday"
	case "partner":
		what += " on Partner's calendar"
	}
	if start.IsZero() {
		return what + ", with no date yet."
	}
	s := what
	if freq == "" {
		s += " on " + qSayDay(start, q.today)
		if !end.IsZero() && !end.Equal(start) {
			s = what + " from " + qSayDay(start, q.today) + " to " + qSayDay(end, q.today)
		}
	}
	if hasT && hasE {
		s += " from " + st.String() + " to " + et.String()
		if et.h*60+et.m <= st.h*60+st.m {
			s += " the next day"
		}
	} else if hasT {
		s += " at " + st.String()
	} else if freq == "" {
		s += ", all day"
	}
	if freq != "" {
		s += ", " + q.sayRepeat(freq, ds) + " from " + qSayDay(start, q.today)
		if !q.until.IsZero() {
			s += " until " + qSayDay(q.until, q.today)
		}
		if q.count > 0 {
			s += ", " + strconv.Itoa(q.count) + " times"
		}
	}
	if len(p.ExDates) > 0 {
		var skip []string
		for _, d := range p.ExDates {
			t, _ := time.Parse("2006-01-02", d)
			skip = append(skip, t.Format("Jan 2"))
		}
		s += ", skipping " + qList(skip)
	}
	if len(p.Alerts) > 0 {
		var as []string
		for _, a := range p.Alerts {
			as = append(as, qSayAlert(a))
		}
		s += ", alert " + qList(as)
	}
	return s + "."
}

func (q *quickParser) sayRepeat(freq string, ds []int) string {
	n := q.interval
	every := func(unit string) string {
		switch n {
		case 0, 1:
			return "every " + unit
		case 2:
			return "every other " + unit
		}
		return "every " + strconv.Itoa(n) + " " + unit + "s"
	}
	switch freq {
	case "DAILY":
		return every("day")
	case "WEEKLY":
		code := qByDay(ds)
		on := ""
		switch code {
		case "MO,TU,WE,TH,FR":
			on = "weekdays"
		case "SA,SU":
			on = "weekends"
		default:
			var names []string
			for _, c := range strings.Split(code, ",") {
				names = append(names, capital(fullDays[slices.Index(qCodes, c)][:3]))
			}
			on = qList(names)
		}
		return every("week") + " on " + on
	case "MONTHLY":
		switch {
		case len(q.nths) > 0:
			return "on the " + q.sayNths() + " of " + every("month")
		case q.monthDay < 0:
			return every("month") + " on the last day"
		case q.monthDay > 0:
			return every("month") + " on the " + ordinal(q.monthDay)
		}
		return every("month")
	case "YEARLY":
		if len(q.nths) > 0 && q.byMonth > 0 {
			return every("year") + " on the " + q.sayNths() + " of " + time.Month(q.byMonth).String()
		}
		return every("year")
	}
	return ""
}

func (q *quickParser) sayNths() string {
	var ns []string
	for _, n := range q.nths {
		ns = append(ns, qSayNth(n))
	}
	return qList(ns) + " " + capital(fullDays[q.nthDay])
}

func qSayNth(n int) string {
	if n < 0 {
		return "last"
	}
	return []string{"", "first", "second", "third", "fourth", "fifth"}[n]
}

func qSayAlert(a QuickAlert) string {
	if a.Timed {
		m := a.MinutesBefore
		switch {
		case m%1440 == 0:
			return plural(m/1440, "day", "days") + " before"
		case m%60 == 0:
			return plural(m/60, "hour", "hours") + " before"
		}
		return plural(m, "minute", "minutes") + " before"
	}
	h, _ := strconv.Atoi(a.At[:2])
	mi, _ := strconv.Atoi(a.At[3:])
	at := " at " + clock{h, mi}.String()
	switch a.DaysBefore {
	case 0:
		return "the day of" + at
	case 1:
		return "the day before" + at
	case 7:
		return "a week before" + at
	}
	return strconv.Itoa(a.DaysBefore) + " days before" + at
}
