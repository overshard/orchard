package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Date is a day on the calendar with no clock or zone, the way an all-day
// event or a birthday is meant.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

func NewDate(y int, m time.Month, d int) Date {
	return DateOf(time.Date(y, m, d, 12, 0, 0, 0, time.UTC))
}

// DateOf is the date t falls on in its own zone.
func DateOf(t time.Time) Date {
	return Date{t.Year(), t.Month(), t.Day()}
}

// ParseDate reads 2006-01-02, and 20060102 as well since that's how ics writes it.
func ParseDate(s string) (Date, error) {
	s = strings.TrimSpace(s)
	layout := time.DateOnly
	if len(s) == 8 && !strings.Contains(s, "-") {
		layout = "20060102"
	}
	t, err := time.Parse(layout, s)
	if err != nil {
		return Date{}, fmt.Errorf("%q isn't a date like 2026-12-25", s)
	}
	return DateOf(t), nil
}

func (d Date) IsZero() bool { return d == Date{} }

func (d Date) String() string {
	if d.IsZero() {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

func (d Date) utc() time.Time { return time.Date(d.Year, d.Month, d.Day, 12, 0, 0, 0, time.UTC) }

func (d Date) AddDays(n int) Date { return DateOf(d.utc().AddDate(0, 0, n)) }

func (d Date) Weekday() time.Weekday { return d.utc().Weekday() }

// Sub is the number of days from o to d.
func (d Date) Sub(o Date) int { return int(d.utc().Sub(o.utc()).Hours() / 24) }

func (d Date) Compare(o Date) int {
	switch {
	case d.Year != o.Year:
		return cmpInt(d.Year, o.Year)
	case d.Month != o.Month:
		return cmpInt(int(d.Month), int(o.Month))
	}
	return cmpInt(d.Day, o.Day)
}

func (d Date) Before(o Date) bool { return d.Compare(o) < 0 }
func (d Date) After(o Date) bool  { return d.Compare(o) > 0 }

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// In is midnight at the start of d in loc.
func (d Date) In(loc *time.Location) time.Time {
	return wallTime(d, 0, 0, loc)
}

// wallTime puts a clock reading on a date. A time the spring change skips
// lands an hour later, the way the wall clock would read it, and a time the
// fall change repeats is the first of the two.
func wallTime(d Date, h, m int, loc *time.Location) time.Time {
	t := time.Date(d.Year, d.Month, d.Day, h, m, 0, 0, loc)
	if t.Hour() != h || t.Minute() != m {
		return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, loc).Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
	}
	if e := t.Add(-time.Hour); e.Hour() == h && e.Minute() == m {
		return e
	}
	return t
}

var errHHMM = errors.New("a time of day is HH:MM on a 24 hour clock, like 07:30 or 19:00")

// parseHHMM reads a stored wall clock time.
func parseHHMM(s string) (h, m int, err error) {
	a, b, ok := strings.Cut(s, ":")
	if !ok || len(a) != 2 || len(b) != 2 {
		return 0, 0, errHHMM
	}
	h, err1 := strconv.Atoi(a)
	m, err2 := strconv.Atoi(b)
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, errHHMM
	}
	return h, m, nil
}

// at is d at a stored HH:MM, which has already been checked.
func (d Date) at(hhmm string, loc *time.Location) time.Time {
	h, m, _ := parseHHMM(hhmm)
	return wallTime(d, h, m, loc)
}

// shortHHMM is 7:00p, the way a push says a time.
func shortHHMM(hhmm string) string {
	h, m, err := parseHHMM(hhmm)
	if err != nil {
		return hhmm
	}
	ap := "a"
	if h >= 12 {
		ap = "p"
	}
	if h = h % 12; h == 0 {
		h = 12
	}
	return fmt.Sprintf("%d:%02d%s", h, m, ap)
}

// easter is Western Easter Sunday, by the anonymous Gregorian algorithm.
func easter(year int) Date {
	a := year % 19
	b, c := year/100, year%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := (h+l-7*m+114)%31 + 1
	return Date{year, time.Month(month), day}
}

func isLeap(y int) bool { return y%4 == 0 && (y%100 != 0 || y%400 == 0) }

func (d Date) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *Date) UnmarshalText(b []byte) error {
	if len(b) == 0 {
		*d = Date{}
		return nil
	}
	v, err := ParseDate(string(b))
	*d = v
	return err
}

// dateOrZero reads a stored date, where empty means none.
func dateOrZero(s string) Date {
	d, _ := ParseDate(s)
	return d
}
