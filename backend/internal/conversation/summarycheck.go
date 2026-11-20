package conversation

import (
	"regexp"
	"strings"
)

var (
	numberRe      = regexp.MustCompile(`\d+`)
	relativeDayRe = regexp.MustCompile(`(?i)\b(today|tomorrow|yesterday|tonight)\b`)
	sentenceRe    = regexp.MustCompile(`[^.;]+[.;]?`)
)

// summaryProblem names what is wrong with a new summary, or "" if nothing:
// empty or far too long, a number that is not in its input (an invented time,
// price or age), or "today"/"tomorrow", which are wrong a day later.
func summaryProblem(sum, input string) string {
	switch n := len(strings.Fields(sum)); {
	case n == 0:
		return "empty"
	case n > 160:
		return "too long"
	}
	if inventedNumber(sum, input) {
		return "number not in the messages"
	}
	if relativeDayRe.MatchString(sum) {
		return "today/tomorrow"
	}
	return ""
}

func inventedNumber(text, input string) bool {
	known := map[string]bool{}
	for _, n := range numberRe.FindAllString(input, -1) {
		known[n] = true
	}
	for _, n := range numberRe.FindAllString(text, -1) {
		if !known[n] {
			return true
		}
	}
	return false
}

// dropInvented removes the sentences of sum that hold a number not in input.
func dropInvented(sum, input string) string {
	var keep []string
	for _, s := range sentenceRe.FindAllString(sum, -1) {
		if s = strings.TrimSpace(s); s != "" && !inventedNumber(s, input) {
			keep = append(keep, s)
		}
	}
	return strings.Join(keep, " ")
}
