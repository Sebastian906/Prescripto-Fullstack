package triage

import (
	"fmt"
	"math"
)

// ModelVersion identifies the expert-curated CPT set. Bump it whenever the
// priors or likelihoods change; calibration reports must reference it.
const ModelVersion = "triage.cpt.v0.1.0"

// Result is the only output contract of the triage module. Diagnoses and Doses
// are pointer fields that are always nil; tests enforce the JSON null contract.
type Result struct {
	Band           Band     `json:"band"`
	Confidence     float64  `json:"confidence"`
	Categories     []string `json:"categories"`
	HandoffOffered bool     `json:"handoff_offered"`
	Diagnoses      *string  `json:"diagnoses"`
	Doses          *string  `json:"doses"`
	ModelVersion   string   `json:"model_version"`
}

// Expert-curated priors over the four bands. These are NOT learned from data;
// they remain unvalidated until a clinician-signed calibration report exists.
var bandPriors = [4]float64{0.35, 0.30, 0.20, 0.15}

// Presence-only likelihoods P(category present | band), indexed by bandOrder:
// {self_care, routine, urgent, emergency}. Absence is not asserted by the
// closed category list, so only observed categories multiply the likelihood.
var likelihoods = map[Category][4]float64{
	CategoryFever:              {0.05, 0.15, 0.35, 0.45},
	CategoryCough:              {0.10, 0.25, 0.30, 0.25},
	CategoryDyspnea:            {0.01, 0.05, 0.35, 0.70},
	CategoryChestPain:          {0.005, 0.02, 0.25, 0.65},
	CategoryAbdominalPain:      {0.04, 0.12, 0.30, 0.35},
	CategoryHeadache:           {0.10, 0.18, 0.25, 0.30},
	CategoryDizziness:          {0.03, 0.08, 0.22, 0.30},
	CategoryNauseaVomiting:     {0.04, 0.12, 0.28, 0.35},
	CategoryDiarrhea:           {0.05, 0.12, 0.15, 0.15},
	CategoryRash:               {0.08, 0.12, 0.12, 0.10},
	CategoryInjuryTrauma:       {0.02, 0.08, 0.25, 0.45},
	CategoryMentalStatusChange: {0.002, 0.005, 0.08, 0.45},
}

// Infer runs deterministic naive-Bayes inference over the closed category set.
// It is pure: no I/O, no persistence, no logging, no raw text input.
func Infer(observed []Category) (Result, error) {
	seen := make(map[Category]struct{}, len(observed))
	for _, c := range observed {
		if !IsValidCategory(c) {
			return Result{}, fmt.Errorf("%w: %q", ErrUnknownCategory, string(c))
		}
		seen[c] = struct{}{}
	}
	cats := make([]Category, 0, len(seen))
	for _, c := range closedCategories {
		if _, ok := seen[c]; ok {
			cats = append(cats, c)
		}
	}

	logScores := make([]float64, len(bandOrder))
	maxLog := math.Inf(-1)
	for i := range bandOrder {
		lp := math.Log(bandPriors[i])
		for _, c := range cats {
			lp += math.Log(likelihoods[c][i])
		}
		logScores[i] = lp
		if lp > maxLog {
			maxLog = lp
		}
	}

	posteriors := make([]float64, len(bandOrder))
	var sum float64
	for i, lp := range logScores {
		p := math.Exp(lp - maxLog)
		posteriors[i] = p
		sum += p
	}
	best := 0
	for i := range posteriors {
		posteriors[i] /= sum
		if posteriors[i] > posteriors[best] {
			best = i
		}
	}
	confidence := posteriors[best]
	if confidence > 1 {
		confidence = 1
	} else if confidence < 0 {
		confidence = 0
	}

	outCats := make([]string, len(cats))
	for i, c := range cats {
		outCats[i] = string(c)
	}
	return Result{
		Band:           bandOrder[best],
		Confidence:     confidence,
		Categories:     outCats,
		HandoffOffered: true,
		Diagnoses:      nil,
		Doses:          nil,
		ModelVersion:   ModelVersion,
	}, nil
}