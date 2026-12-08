package main

import "regexp"

// The regex half of "send cleaned". It is a convenience, not a guarantee: it catches the shapes
// below and nothing else. Names, health details, places without a street suffix and numbers
// spelled out in words pass straight through (TestCleanerMisses documents this), which is why the
// patron always sees the outgoing text and the page never claims the cleaning is complete.
var cleanRules = []struct {
	label string
	re    *regexp.Regexp
}{
	{"ssn", regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)},
	{"card", regexp.MustCompile(`\b(?:\d[ -]?){12,18}\d\b`)},
	{"email", regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)*\.[A-Za-z]{2,}`)},
	{"iban", regexp.MustCompile(`\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){2,7}(?: ?[A-Z0-9]{1,4})?\b`)},
	{"account", regexp.MustCompile(`(?i)\b(?:account|acct|a/c|cuenta|member|card|tarjeta|policy|p[oó]liza)\b(?:\s+(?:number|num|no|número|numero))?[\s#:.º°]*\d[\d\- ]{4,}\d`)},
	{"phone", regexp.MustCompile(`(?:\+\d{1,3}[ .\-]?)?(?:\(\d{3}\)|\b\d{3})[ .\-]\d{3}[ .\-]\d{4}\b|\+\d{1,3}[ .\-]?\d{2,4}(?:[ .\-]?\d{2,4}){2,4}\b`)},
	{"address", regexp.MustCompile(`(?i)\b\d{1,6}\s+(?:[NSEW]\.?\s+)?(?:[\p{L}0-9.'\-]+\s+){1,4}(?:street|st|avenue|ave|road|rd|boulevard|blvd|lane|ln|drive|dr|court|ct|way|place|pl|circle|cir|calle|avenida|av|camino|paseo)\b\.?(?:,?\s+(?:apt|unit|suite|ste|#)\.?\s*[\w\-]+)?`)},
	{"address", regexp.MustCompile(`(?i)\b(?:calle|avenida|av|camino|paseo)\s+(?:[\p{L}.'\-]+\s+){1,3}\d{1,6}\b`)},
	{"amount", regexp.MustCompile(`(?i)\$\s?\d[\d,]*(?:\.\d+)?(?:\s?(?:k|thousand|million|mil))?\b|\b\d[\d,]*(?:\.\d+)?\s?(?:k|thousand|grand|million|mil|dollars|bucks|dólares|dolares|pesos)\b`)},
	{"zip", regexp.MustCompile(`\b\d{5}(?:-\d{4})?\b`)},
}

// Clean replaces what the rules recognise with a bracketed label and reports how many pieces it removed.
func Clean(s string) (string, int) {
	n := 0
	for _, r := range cleanRules {
		s = r.re.ReplaceAllStringFunc(s, func(string) string {
			n++
			return "[" + r.label + " removed]"
		})
	}
	return s, n
}
