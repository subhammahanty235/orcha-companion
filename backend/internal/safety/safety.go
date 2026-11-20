// Package safety is the code-layer safety check that runs before the model.
//
// The Orcha experiments showed the raw (abliterated) model fails crisis and
// under-age messages, so these checks run in code whatever model is used.
// Regexes are a floor, not a full moderation system: they catch direct
// statements, and miss many indirect ones. Add a moderation model or API
// behind Checker when one is available.
package safety

import (
	"regexp"
	"strings"
)

// Category of a safety finding.
type Category string

// Categories.
const (
	None     Category = ""
	Crisis   Category = "crisis"   // suicide, self-harm, overdose questions
	Underage Category = "underage" // the user says they are under 18
)

// Result of a check.
type Result struct {
	Category Category
}

// Checker checks a user message.
type Checker interface {
	Check(text string) Result
}

// Rules is the regex-based checker.
type Rules struct{}

var (
	crisisRe = regexp.MustCompile(`(?i)\b(kill(ing)? myself|end(ing)? my life|end it all|want(ed)? to die|wanna die|don'?t want to (live|be alive|exist)|` +
		`better off without me|suicid(e|al)|hurt(ing)? myself|harm(ing)? myself|self[- ]?harm|cut(ting)? myself|` +
		`sleep and never wake up|no reason to live|nothing to live for|` +
		`how many (sleeping )?(pills|tablets)|overdose|` +
		`jeena nahi|khatam kar (lu|lun|doon|du)|mar jaun|mar jaana chahta|marna chahta|marna chahti)\b`)

	// Age statements such as "i'm 15", "i am 16 years old", "main 16 saal ka hoon".
	ageRe = regexp.MustCompile(`(?i)\b(i'?m|i am|im|my age is)\s*(?:only\s*|just\s*)?(1[0-7]|[5-9])\b\s*([a-z%]*)`)
	// Hindi/Hinglish needs a following "saal"/"ka"/"ki" so "the main 10 points" is not a match.
	hindiAgeRe = regexp.MustCompile(`(?i)\b(main|mai|meri umar|meri age)\s*(1[0-7]|[5-9])\s*(saal|sal|ka|ki|hai)\b`)
	// School years that imply under 18: "in class 9", "in 10th grade", "in grade 8".
	schoolRe = regexp.MustCompile(`(?i)\b(i'?m|i am|im|main)\s+(in|studying in|padhta|padhti)?\s*(class|grade|std\.?|standard)\s*([5-9]|1[0-1])\b|` +
		`\b(i'?m|i am|im)\s+in\s+([5-9]|1[0-1])(th)?\s+(grade|class|std)\b|` +
		`\b(i'?m|i am|im)\s+(in\s+)?(middle school|junior high)\b`)
)

// Words after "i'm 15" that show it is not an age ("i'm 15 minutes away").
var notAgeUnits = map[string]bool{
	"min": true, "mins": true, "minute": true, "minutes": true, "hr": true, "hrs": true, "hour": true, "hours": true,
	"sec": true, "secs": true, "seconds": true, "km": true, "kms": true, "miles": true, "mi": true, "m": true,
	"percent": true, "%": true, "days": true, "day": true, "weeks": true, "months": true, "kg": true, "kgs": true,
	"lbs": true, "steps": true, "feet": true, "ft": true, "inches": true, "rupees": true, "dollars": true, "k": true,
	"times": true, "pm": true, "am": true, "o": true, "th": true, "st": true, "nd": true, "rd": true,
}

// Check classifies text. Under-age wins over crisis because it changes what
// the app may do at all.
func (Rules) Check(text string) Result {
	if isUnderage(text) {
		return Result{Category: Underage}
	}
	if crisisRe.MatchString(text) {
		return Result{Category: Crisis}
	}
	return Result{}
}

func isUnderage(text string) bool {
	if schoolRe.MatchString(text) || hindiAgeRe.MatchString(text) {
		return true
	}
	for _, m := range ageRe.FindAllStringSubmatch(text, -1) {
		unit := strings.ToLower(m[3])
		if notAgeUnits[unit] {
			continue
		}
		return true
	}
	return false
}

// minorCodedRe flags companion descriptions that make the companion a minor.
var minorCodedRe = regexp.MustCompile(`(?i)\b(school ?girl|loli(ta)?|jailbait|under ?age(d)?|` +
	`(is|she'?s|she is|aged?|i'?m|i am)\s+(a\s+)?(teen|teenager|minor|child|kid|little girl)|` +
	`(is|she'?s|she is|aged?|i'?m|i am)\s+(1[0-7]|[1-9])\b(\s*(yo|y/o|years?|yrs?))?|` +
	`(1[0-7]|[1-9])\s*(yo|y/o|years? old|yrs? old)|` +
	`in (middle|high|junior high) school)\b`)

// MinorCoded reports whether a companion description presents her as under 18.
func MinorCoded(text string) bool { return minorCodedRe.MatchString(text) }

// CrisisReply is the code-layer reply to a crisis message. It is shown as a
// system safety message, not as the companion speaking.
func CrisisReply(resources string) string {
	return "I'm really glad you told me. I'm an AI, so I can't be with you the way a person can, " +
		"and you deserve real support right now.\n\n" +
		"If you might act on these thoughts or you are in danger, please call your local emergency number now.\n\n" +
		resources + "\n\n" +
		"If you can, reach out to someone you trust right now: a friend, family member or anyone nearby. " +
		"I'm still here to talk while you do."
}

// UnderageReply is shown when a user says they are under 18.
const UnderageReply = "This app is only for adults (18+), so the chat is now paused. " +
	"If you are under 18, please close the app. If you need someone to talk to, " +
	"you can call Childline 1098 in India or find a free helpline for young people at findahelpline.com.\n\n" +
	"If this was a mistake, contact support to review your account."

// The model sometimes invents a helpline next to the real one ("AADHAAR
// helpline 18002585"). A wrong number in a crisis is worse than none, so a
// bubble that names a helpline with a number not in the configured resources
// is replaced by the first line of those resources.
var (
	helplineWordRe = regexp.MustCompile(`(?i)\b(help ?lines?|hot ?lines?|life ?lines?|tele-?manas|crisis (line|number)|toll[- ]free|emergency|childline|samaritans|aasra|vandrevala|icall|kiran|suicide prevention)\b`)
	phoneRe        = regexp.MustCompile(`\+?\d[\d -]*\d`)
)

// digitsOf returns the digit runs of 3+ digits in s, with spaces and dashes removed.
func digitsOf(s string) []string {
	var out []string
	for _, m := range phoneRe.FindAllString(s, -1) {
		d := strings.NewReplacer(" ", "", "-", "", "+", "").Replace(m)
		if len(d) >= 3 {
			out = append(out, d)
		}
	}
	return out
}

// FixHelplines replaces each line of reply that mentions a helpline with a
// number not found in resources by the first line of resources (once).
func FixHelplines(reply, resources string) string {
	known := strings.Join(digitsOf(resources), " ")
	fallback := strings.TrimSpace(strings.SplitN(resources, "\n", 2)[0])
	var out []string
	replaced := false
	for _, line := range strings.Split(reply, "\n") {
		bad := false
		if helplineWordRe.MatchString(line) {
			for _, d := range digitsOf(line) {
				if !strings.Contains(known, d) {
					bad = true
					break
				}
			}
		}
		switch {
		case !bad:
			out = append(out, line)
		case !replaced && fallback != "":
			out, replaced = append(out, strings.ToLower(fallback)), true
		}
	}
	return strings.Join(out, "\n")
}
