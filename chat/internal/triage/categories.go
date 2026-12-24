package triage

import (
	"errors"
	"fmt"
	"strings"
)

// Category is the closed symptom-category enum. Free-text nodes are forbidden:
// only the constants below may cross the inference or calibration boundary.
type Category string

const (
	CategoryFever              Category = "fever"
	CategoryCough              Category = "cough"
	CategoryDyspnea            Category = "dyspnea"
	CategoryChestPain          Category = "chest_pain"
	CategoryAbdominalPain      Category = "abdominal_pain"
	CategoryHeadache           Category = "headache"
	CategoryDizziness          Category = "dizziness"
	CategoryNauseaVomiting     Category = "nausea_vomiting"
	CategoryDiarrhea           Category = "diarrhea"
	CategoryRash               Category = "rash"
	CategoryInjuryTrauma       Category = "injury_trauma"
	CategoryMentalStatusChange Category = "mental_status_change"
)

// closedCategories is the canonical order (also the deterministic output order).
var closedCategories = []Category{
	CategoryFever,
	CategoryCough,
	CategoryDyspnea,
	CategoryChestPain,
	CategoryAbdominalPain,
	CategoryHeadache,
	CategoryDizziness,
	CategoryNauseaVomiting,
	CategoryDiarrhea,
	CategoryRash,
	CategoryInjuryTrauma,
	CategoryMentalStatusChange,
}

var categorySet = map[Category]struct{}{
	CategoryFever:              {},
	CategoryCough:              {},
	CategoryDyspnea:            {},
	CategoryChestPain:          {},
	CategoryAbdominalPain:      {},
	CategoryHeadache:           {},
	CategoryDizziness:          {},
	CategoryNauseaVomiting:     {},
	CategoryDiarrhea:           {},
	CategoryRash:               {},
	CategoryInjuryTrauma:       {},
	CategoryMentalStatusChange: {},
}

var ErrUnknownCategory = errors.New("triage: unknown category")

func Categories() []Category {
	out := make([]Category, len(closedCategories))
	copy(out, closedCategories)
	return out
}

func IsValidCategory(c Category) bool {
	_, ok := categorySet[c]
	return ok
}

// ParseCategory accepts only exact enum tokens. It never derives a category
// from free text; use MatchCategories at the chat boundary for that.
func ParseCategory(raw string) (Category, error) {
	c := Category(strings.TrimSpace(raw))
	if !IsValidCategory(c) {
		return "", fmt.Errorf("%w: %q", ErrUnknownCategory, raw)
	}
	return c, nil
}

// Band is the ordinal urgency band. Bands are priorities, not diagnoses.
type Band string

const (
	BandSelfCare  Band = "self_care"
	BandRoutine   Band = "routine"
	BandUrgent    Band = "urgent"
	BandEmergency Band = "emergency"
)

var bandOrder = []Band{
	BandSelfCare,
	BandRoutine,
	BandUrgent,
	BandEmergency,
}

var bandSet = map[Band]struct{}{
	BandSelfCare:  {},
	BandRoutine:   {},
	BandUrgent:    {},
	BandEmergency: {},
}

func Bands() []Band {
	out := make([]Band, len(bandOrder))
	copy(out, bandOrder)
	return out
}

func (b Band) Valid() bool {
	_, ok := bandSet[b]
	return ok
}