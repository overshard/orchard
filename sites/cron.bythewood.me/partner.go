package main

import (
	"os"
	"regexp"
	"strings"
)

// CRON_PARTNER is a comma separated list of what the partner is called, the
// first being the name shown, so the name lives in .env and not in the repo.
var partnerName, partnerRe = partnerFrom(os.Getenv("CRON_PARTNER"))

func partnerFrom(v string) (string, *regexp.Regexp) {
	name, words := "Partner", []string{"partner"}
	for _, w := range strings.Split(v, ",") {
		if w = strings.TrimSpace(w); w == "" {
			continue
		}
		if len(words) == 1 {
			name = w
		}
		words = append(words, regexp.QuoteMeta(strings.ToLower(w)))
	}
	return name, regexp.MustCompile(`\b(?:` + strings.Join(words, "|") + `)\b`)
}

// partnerMark is the short tag the partner's events carry on the calendar.
func partnerMark() string {
	r := []rune(strings.ToLower(partnerName))
	return string(r[:min(len(r), 4)])
}
