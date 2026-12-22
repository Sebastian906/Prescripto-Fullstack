package rag

import (
	"regexp"
	"sort"
	"strings"
)

type Span struct {
	Start int
	End   int
	Kind  string
}

type redactPattern struct {
	kind     string
	re       *regexp.Regexp
	validate func(string) bool
}

var redactPatterns = []redactPattern{
	{"EMAIL", regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`), nil},
	{"CURP", regexp.MustCompile(`\b[A-Z][AEIOUX][A-Z]{2}\d{6}[HM][A-Z]{5}[A-Z0-9]\d\b`), nil},
	{"RFC", regexp.MustCompile(`\b[A-ZÑ&]{3,4}\d{6}[A-Z0-9]{3}\b`), nil},
	{"NSS", regexp.MustCompile(`\b\d{11}\b`), nil},
	{"APPT_ID", regexp.MustCompile(`\b[a-f0-9]{24}\b`), nil},
	{"CARD", regexp.MustCompile(`\b\d(?:[ \-]?\d){12,18}\b`), luhn},
	{"PHONE", regexp.MustCompile(`(?:\+\d{1,3}[ .-]?)?(?:\(\d{2,4}\)|\d{2,4})[ .-]?\d{3,4}[ .-]?\d{4}|\b\d{10,15}\b|\+\d{8,15}\b`), validPhone},
	{"DOB", regexp.MustCompile(`(?i)\b(?:dob|date of birth|fecha de nacimiento|nacimiento)\b\s*[:=]?\s*[\d/\-.]{6,10}`), nil},
}

// Redact replaces identifiers with [KIND] placeholders. Spans reference the
// ORIGINAL text offsets and are meant for tests only: never log them.
//
// Ceiling: free-text names and street addresses are not reliably regex-able.
// The guardrail there is the system prompt ("answer only from context, never
// repeat health data"), not this function.
func Redact(text string) (string, []Span) {
	type match struct {
		start int
		end   int
		kind  string
	}

	var matches []match
	for _, p := range redactPatterns {
		for _, loc := range p.re.FindAllStringIndex(text, -1) {
			raw := text[loc[0]:loc[1]]
			if p.validate != nil && !p.validate(raw) {
				continue
			}
			matches = append(matches, match{start: loc[0], end: loc[1], kind: p.kind})
		}
	}
	// Earlier start wins; on a tie the longer match wins, so a card number is
	// not split into phone fragments.
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].start != matches[j].start {
			return matches[i].start < matches[j].start
		}
		return matches[i].end > matches[j].end
	})

	var b strings.Builder
	var spans []Span
	cursor := 0
	for _, m := range matches {
		if m.start < cursor {
			continue
		}
		b.WriteString(text[cursor:m.start])
		b.WriteString("[" + m.kind + "]")
		spans = append(spans, Span{Start: m.start, End: m.end, Kind: m.kind})
		cursor = m.end
	}
	b.WriteString(text[cursor:])
	return b.String(), spans
}

func luhn(s string) bool {
	digits := make([]int, 0, len(s))
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits = append(digits, int(r-'0'))
		}
	}
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := digits[i]
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

func validPhone(s string) bool {
	n := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	return n >= 10 && n <= 15
}
