package main

import (
	"errors"
	"fmt"
	"iter"
	"slices"
	"strconv"
	"strings"
	"time"
)

// RRule is the part of RFC 5545's recurrence rule the calendar takes, on dates
// alone. Times of day live on the event, so the rule never carries one.
type RRule struct {
	Freq       string
	Interval   int
	ByDay      []NthDay
	ByMonthDay []int
	ByMonth    []int
	Count      int
	// Until is the last date the series may land on, inclusive and local.
	Until Date
	Wkst  time.Weekday
	// Easter is BYEASTER, days from Western Easter, set when HasEaster is.
	Easter    int
	HasEaster bool
}

// NthDay is a BYDAY entry, a weekday with an optional place in the month,
// 1 for the first, -1 for the last and 0 for every one.
type NthDay struct {
	N   int
	Day time.Weekday
}

var rruleDays = []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}

var unsupported = map[string]bool{"BYSETPOS": true, "BYWEEKNO": true, "BYYEARDAY": true,
	"BYHOUR": true, "BYMINUTE": true, "BYSECOND": true}

func rruleDay(s string) (time.Weekday, bool) {
	i := slices.Index(rruleDays, s)
	return time.Weekday(i), i >= 0
}

func ParseRRule(s string) (RRule, error) {
	r := RRule{Interval: 1, Wkst: time.Monday}
	s = strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(s)), "RRULE:")
	if s == "" {
		return r, errors.New("a repeat needs a FREQ")
	}
	seen := map[string]bool{}
	for _, part := range strings.Split(s, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok || v == "" {
			return r, fmt.Errorf("%q isn't NAME=value", part)
		}
		if seen[k] {
			return r, fmt.Errorf("%s is given twice", k)
		}
		seen[k] = true
		if unsupported[k] {
			return r, fmt.Errorf("%s isn't supported here, only FREQ, INTERVAL, BYDAY, BYMONTHDAY, BYMONTH, COUNT, UNTIL, WKST and BYEASTER are", k)
		}
		var err error
		switch k {
		case "FREQ":
			if !slices.Contains([]string{"DAILY", "WEEKLY", "MONTHLY", "YEARLY"}, v) {
				return r, fmt.Errorf("FREQ=%s isn't supported, only DAILY, WEEKLY, MONTHLY and YEARLY", v)
			}
			r.Freq = v
		case "INTERVAL":
			if r.Interval, err = strconv.Atoi(v); err != nil || r.Interval < 1 || r.Interval > 1000 {
				return r, fmt.Errorf("INTERVAL=%s isn't a whole number from 1", v)
			}
		case "COUNT":
			if r.Count, err = strconv.Atoi(v); err != nil || r.Count < 1 || r.Count > 10000 {
				return r, fmt.Errorf("COUNT=%s isn't a whole number from 1 to 10000", v)
			}
		case "UNTIL":
			// A timed ics UNTIL is a UTC instant, and its date part is near
			// enough for a rule that only ever lands on dates.
			if len(v) > 8 {
				v = v[:8]
			}
			if r.Until, err = ParseDate(v); err != nil {
				return r, fmt.Errorf("UNTIL=%s isn't a date", v)
			}
		case "WKST":
			d, ok := rruleDay(v)
			if !ok {
				return r, fmt.Errorf("WKST=%s isn't a weekday like MO", v)
			}
			r.Wkst = d
		case "BYMONTH":
			if r.ByMonth, err = intList(v, 1, 12, false); err != nil {
				return r, fmt.Errorf("BYMONTH: %w", err)
			}
		case "BYMONTHDAY":
			if r.ByMonthDay, err = intList(v, 1, 31, true); err != nil {
				return r, fmt.Errorf("BYMONTHDAY: %w", err)
			}
		case "BYDAY":
			for _, d := range strings.Split(v, ",") {
				if len(d) < 2 {
					return r, fmt.Errorf("BYDAY: %q isn't a weekday like MO or 1TU", d)
				}
				wd, ok := rruleDay(d[len(d)-2:])
				n := 0
				if num := d[:len(d)-2]; num != "" {
					var err error
					n, err = strconv.Atoi(strings.TrimPrefix(num, "+"))
					if err != nil || n == 0 || n < -5 || n > 5 {
						ok = false
					}
				}
				if !ok {
					return r, fmt.Errorf("BYDAY: %q isn't a weekday like MO, 1TU or -1FR", d)
				}
				r.ByDay = append(r.ByDay, NthDay{n, wd})
			}
		case "BYEASTER":
			if r.Easter, err = strconv.Atoi(v); err != nil || r.Easter < -300 || r.Easter > 300 {
				return r, fmt.Errorf("BYEASTER=%s isn't a number of days", v)
			}
			r.HasEaster = true
		default:
			return r, fmt.Errorf("%s isn't a rule part this calendar knows", k)
		}
	}
	return r, r.check()
}

func (r RRule) check() error {
	if r.Freq == "" {
		return errors.New("a repeat needs a FREQ")
	}
	if r.Count > 0 && !r.Until.IsZero() {
		return errors.New("a repeat takes COUNT or UNTIL, not both")
	}
	nth := slices.ContainsFunc(r.ByDay, func(d NthDay) bool { return d.N != 0 })
	switch {
	case nth && r.Freq != "MONTHLY" && r.Freq != "YEARLY":
		return errors.New("BYDAY with a number like 1TU needs FREQ=MONTHLY or YEARLY")
	case r.Freq == "YEARLY" && len(r.ByDay) > 0 && len(r.ByMonth) == 0:
		return errors.New("a yearly BYDAY needs a BYMONTH to say which month")
	case r.Freq == "WEEKLY" && len(r.ByMonthDay) > 0:
		return errors.New("BYMONTHDAY doesn't go with FREQ=WEEKLY")
	case r.HasEaster && (r.Freq != "YEARLY" || len(r.ByDay)+len(r.ByMonth)+len(r.ByMonthDay) > 0):
		return errors.New("BYEASTER goes with FREQ=YEARLY and no other BY part")
	}
	return nil
}

func intList(v string, lo, hi int, negative bool) ([]int, error) {
	var out []int
	for _, s := range strings.Split(v, ",") {
		n, err := strconv.Atoi(strings.TrimPrefix(s, "+"))
		a := n
		if negative && a < 0 {
			a = -a
		}
		if err != nil || a < lo || a > hi {
			return nil, fmt.Errorf("%q is outside %d to %d", s, lo, hi)
		}
		out = append(out, n)
	}
	return out, nil
}

// String is the rule in a fixed order, so the same rule always reads the same.
func (r RRule) String() string {
	parts := []string{"FREQ=" + r.Freq}
	if r.Interval > 1 {
		parts = append(parts, "INTERVAL="+strconv.Itoa(r.Interval))
	}
	join := func(name string, v []int) {
		if len(v) == 0 {
			return
		}
		s := make([]string, len(v))
		for i, n := range v {
			s[i] = strconv.Itoa(n)
		}
		parts = append(parts, name+"="+strings.Join(s, ","))
	}
	join("BYMONTH", r.ByMonth)
	join("BYMONTHDAY", r.ByMonthDay)
	if len(r.ByDay) > 0 {
		s := make([]string, len(r.ByDay))
		for i, d := range r.ByDay {
			s[i] = rruleDays[d.Day]
			if d.N != 0 {
				s[i] = strconv.Itoa(d.N) + s[i]
			}
		}
		parts = append(parts, "BYDAY="+strings.Join(s, ","))
	}
	if r.HasEaster {
		parts = append(parts, "BYEASTER="+strconv.Itoa(r.Easter))
	}
	if r.Count > 0 {
		parts = append(parts, "COUNT="+strconv.Itoa(r.Count))
	}
	if !r.Until.IsZero() {
		parts = append(parts, "UNTIL="+fmt.Sprintf("%04d%02d%02d", r.Until.Year, r.Until.Month, r.Until.Day))
	}
	if r.Wkst != time.Monday {
		parts = append(parts, "WKST="+rruleDays[r.Wkst])
	}
	return strings.Join(parts, ";")
}

// quietYears is how long a series may go without landing before it's taken
// as never landing again, which ends a rule asking for February 30th.
const quietYears = 30

// All yields the series that starts on start, in order, from the first date on
// or after from. A series with no COUNT skips straight to from by whole
// periods, so asking 2026 about a 2010 series doesn't walk sixteen years.
func (r RRule) All(start, from Date) iter.Seq[Date] {
	return func(yield func(Date) bool) {
		p := 0
		if r.Count == 0 && from.After(start) {
			p = max(r.periodsTo(start, from)/r.Interval*r.Interval-r.Interval, 0)
		}
		n, last := 0, start
		if from.After(last) {
			last = from
		}
		for ; ; p += r.Interval {
			first, dates := r.period(start, p)
			if first.Year-last.Year > quietYears+r.Interval {
				return
			}
			for _, d := range dates {
				if d.Before(start) {
					continue
				}
				if !r.Until.IsZero() && d.After(r.Until) {
					return
				}
				n++
				if r.Count > 0 && n > r.Count {
					return
				}
				last = d
				if !d.Before(from) && !yield(d) {
					return
				}
			}
			if !r.Until.IsZero() && first.After(r.Until) {
				return
			}
		}
	}
}

// Between is the series' dates from from to to, both inclusive.
func (r RRule) Between(start, from, to Date) []Date {
	var out []Date
	for d := range r.All(start, from) {
		if d.After(to) {
			break
		}
		out = append(out, d)
	}
	return out
}

// Has says whether d is one of the series' dates.
func (r RRule) Has(start, d Date) bool {
	for x := range r.All(start, d) {
		return x == d
	}
	return false
}

// periodsTo is how many whole periods lie between start's and d's.
func (r RRule) periodsTo(start, d Date) int {
	switch r.Freq {
	case "DAILY":
		return d.Sub(start)
	case "WEEKLY":
		return weekStart(d, r.Wkst).Sub(weekStart(start, r.Wkst)) / 7
	case "MONTHLY":
		return (d.Year-start.Year)*12 + int(d.Month) - int(start.Month)
	}
	return d.Year - start.Year
}

func weekStart(d Date, wkst time.Weekday) Date {
	return d.AddDays(-((int(d.Weekday()) - int(wkst) + 7) % 7))
}

// period is the pth period's first day and its dates in order, before any
// COUNT, UNTIL or start is applied.
func (r RRule) period(start Date, p int) (Date, []Date) {
	switch r.Freq {
	case "DAILY":
		d := start.AddDays(p)
		if r.monthOK(d.Month) && r.monthDayOK(d) && r.weekdayOK(d) {
			return d, []Date{d}
		}
		return d, nil
	case "WEEKLY":
		first := weekStart(start, r.Wkst).AddDays(7 * p)
		var out []Date
		for i := range 7 {
			d := first.AddDays(i)
			ok := d.Weekday() == start.Weekday()
			if len(r.ByDay) > 0 {
				ok = r.weekdayOK(d)
			}
			if ok && r.monthOK(d.Month) {
				out = append(out, d)
			}
		}
		return first, out
	case "MONTHLY":
		first := NewDate(start.Year, start.Month+time.Month(p), 1)
		if !r.monthOK(first.Month) {
			return first, nil
		}
		return first, r.inMonth(start, first.Year, first.Month)
	}
	y := start.Year + p
	first := Date{y, time.January, 1}
	if r.HasEaster {
		return first, []Date{easter(y).AddDays(r.Easter)}
	}
	months := r.ByMonth
	if len(months) == 0 {
		months = []int{int(start.Month)}
		if len(r.ByMonthDay) > 0 {
			months = []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
		}
	}
	months = slices.Sorted(slices.Values(months))
	var out []Date
	for _, m := range months {
		out = append(out, r.inMonth(start, y, time.Month(m))...)
	}
	return first, out
}

// inMonth is the days a MONTHLY or YEARLY rule lands on in one month.
func (r RRule) inMonth(start Date, y int, m time.Month) []Date {
	n := daysIn(m, y)
	var out []Date
	if len(r.ByMonthDay) == 0 && len(r.ByDay) == 0 {
		day := start.Day
		// A Feb 29 start lands on Feb 28 in a common year, where RFC 5545
		// would skip the year, since a leap day birthday is still kept.
		if r.Freq == "YEARLY" && m == time.February && day == 29 && start.Month == time.February && !isLeap(y) {
			day = 28
		}
		if day <= n {
			out = append(out, Date{y, m, day})
		}
		return out
	}
	for day := 1; day <= n; day++ {
		d := Date{y, m, day}
		if len(r.ByMonthDay) > 0 && !r.monthDayOK(d) {
			continue
		}
		if len(r.ByDay) > 0 && !r.nthOK(d, n) {
			continue
		}
		out = append(out, d)
	}
	if r.Freq == "YEARLY" && m == time.February && !isLeap(y) && start.Month == time.February && start.Day == 29 &&
		slices.Contains(r.ByMonthDay, 29) && !slices.Contains(out, Date{y, m, 28}) {
		out = append(out, Date{y, m, 28})
	}
	return out
}

func (r RRule) monthOK(m time.Month) bool {
	return len(r.ByMonth) == 0 || slices.Contains(r.ByMonth, int(m))
}

func (r RRule) monthDayOK(d Date) bool {
	if len(r.ByMonthDay) == 0 {
		return true
	}
	n := daysIn(d.Month, d.Year)
	for _, md := range r.ByMonthDay {
		if md == d.Day || md < 0 && n+md+1 == d.Day {
			return true
		}
	}
	return false
}

func (r RRule) weekdayOK(d Date) bool {
	if len(r.ByDay) == 0 {
		return true
	}
	return slices.ContainsFunc(r.ByDay, func(b NthDay) bool { return b.Day == d.Weekday() })
}

// nthOK matches BYDAY inside a month of n days, so 2TU is the second Tuesday
// and -1FR the last Friday.
func (r RRule) nthOK(d Date, n int) bool {
	for _, b := range r.ByDay {
		if b.Day != d.Weekday() {
			continue
		}
		switch {
		case b.N == 0:
			return true
		case b.N > 0 && (d.Day-1)/7+1 == b.N:
			return true
		case b.N < 0 && (n-d.Day)/7+1 == -b.N:
			return true
		}
	}
	return false
}
