package triage

import (
	"strings"
	"unicode"
)

// categoryKeywords maps closed categories to synthetic, bilingual keyword
// hints. Multi-word and single-word phrases are matched on word boundaries
// after folding case and common Spanish diacritics.
var categoryKeywords = map[Category][]string{
	CategoryFever:              {"fever", "high temperature", "fiebre", "temperatura alta"},
	CategoryCough:              {"cough", "coughing", "tos", "toser"},
	CategoryDyspnea:            {"short of breath", "shortness of breath", "difficulty breathing", "trouble breathing", "cant breathe", "falta de aire", "dificultad para respirar", "ahogo"},
	CategoryChestPain:          {"chest pain", "chest tightness", "dolor en el pecho", "dolor de pecho"},
	CategoryAbdominalPain:      {"abdominal pain", "stomach pain", "belly pain", "dolor abdominal", "dolor de estomago", "dolor de barriga"},
	CategoryHeadache:           {"headache", "head pain", "migraine", "dolor de cabeza", "jaqueca"},
	CategoryDizziness:          {"dizzy", "dizziness", "vertigo", "mareo", "mareado", "mareada"},
	CategoryNauseaVomiting:     {"nausea", "vomiting", "vomit", "nauseas", "vomito", "vomitar"},
	CategoryDiarrhea:           {"diarrhea", "diarrea"},
	CategoryRash:               {"rash", "hives", "erupcion", "sarpullido", "ronchas"},
	CategoryInjuryTrauma:       {"injury", "trauma", "wound", "cut", "burn", "fracture", "fell", "fall", "herida", "golpe", "quemadura", "fractura", "caida"},
	CategoryMentalStatusChange: {"confusion", "confused", "disoriented", "unresponsive", "fainting", "passed out", "desorientado", "desmayo", "no responde"},
}

// MatchCategories is the only triage function that reads user text. It runs
// in memory at the chat boundary, returns closed enum values only, and never
// logs, stores, or forwards the raw message. Explicitly denied or uncertain
// mentions are not treated as positive symptom evidence.
func MatchCategories(msg string) []Category {
	tokens := strings.Fields(foldText(msg))
	if len(tokens) == 0 {
		return nil
	}
	var out []Category
	for _, c := range closedCategories {
		for _, kw := range categoryKeywords[c] {
			if keywordAffirmed(tokens, strings.Fields(foldText(kw))) {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

var negationWords = map[string]struct{}{
	"no": {}, "not": {}, "never": {}, "without": {}, "denies": {}, "deny": {},
	"denied": {}, "none": {}, "nothing": {}, "cant": {}, "cannot": {}, "dont": {},
	"doesnt": {}, "didnt": {}, "isnt": {}, "arent": {}, "wasnt": {}, "werent": {},
	"sin": {}, "niega": {}, "niegan": {}, "negado": {}, "ningun": {}, "ninguna": {},
	"nunca": {}, "jamas": {}, "tampoco": {},
}

var uncertaintyWords = map[string]struct{}{
	"maybe": {}, "perhaps": {}, "possibly": {}, "probably": {}, "might": {},
	"may": {}, "unsure": {}, "doubt": {}, "doubtful": {}, "quizas": {},
	"probablemente": {}, "dudo": {}, "supuestamente": {}, "podria": {},
}

// A negation or uncertainty marker only applies until the local affirmative
// reset. This keeps "no fever and chest pain" from suppressing chest pain,
// while still dropping "no chest pain" and "no fever, cough, or chest pain".
var negationResetWords = map[string]struct{}{
	"but": {}, "however": {}, "yet": {}, "though": {}, "although": {},
	"still": {}, "except": {}, "and": {}, "with": {}, "plus": {},
	"pero": {}, "sino": {}, "aunque": {}, "embargo": {}, "salvo": {},
	"y": {}, "e": {}, "con": {},
}

func keywordAffirmed(tokens, phrase []string) bool {
	if len(phrase) == 0 || len(phrase) > len(tokens) {
		return false
	}
	for start := 0; start+len(phrase) <= len(tokens); start++ {
		if !tokensMatch(tokens[start:start+len(phrase)], phrase) {
			continue
		}
		if !deniedOrUncertain(tokens, start) {
			return true
		}
	}
	return false
}

func tokensMatch(got, want []string) bool {
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func deniedOrUncertain(tokens []string, phraseStart int) bool {
	windowStart := phraseStart - 6
	if windowStart < 0 {
		windowStart = 0
	}
	for i := phraseStart - 1; i >= windowStart; i-- {
		tok := tokens[i]
		if _, ok := negationResetWords[tok]; ok {
			return false
		}
		if _, ok := negationWords[tok]; ok {
			return true
		}
		if _, ok := uncertaintyWords[tok]; ok {
			return true
		}
		if tok == "vez" && i > 0 && tokens[i-1] == "tal" {
			return true
		}
	}
	return false
}

func foldText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		switch r {
		case 'á', 'à', 'ä', 'â':
			b.WriteRune('a')
		case 'é', 'è', 'ë', 'ê':
			b.WriteRune('e')
		case 'í', 'ì', 'ï', 'î':
			b.WriteRune('i')
		case 'ó', 'ò', 'ö', 'ô':
			b.WriteRune('o')
		case 'ú', 'ù', 'ü', 'û':
			b.WriteRune('u')
		case 'ñ':
			b.WriteRune('n')
		case '\'', '’', '‘', 'ʼ', '`':
			// Drop apostrophes so contractions fold to the keyword form:
			// can't / can’t -> cant, don't / don’t -> dont.
		default:
			if unicode.IsLetter(r) || unicode.IsNumber(r) {
				b.WriteRune(r)
			} else {
				b.WriteRune(' ')
			}
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
