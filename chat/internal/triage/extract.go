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
// logs, stores, or forwards the raw message.
func MatchCategories(msg string) []Category {
	norm := " " + foldText(msg) + " "
	if strings.TrimSpace(norm) == "" {
		return nil
	}
	var out []Category
	for _, c := range closedCategories {
		for _, kw := range categoryKeywords[c] {
			if strings.Contains(norm, " "+kw+" ") {
				out = append(out, c)
				break
			}
		}
	}
	return out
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