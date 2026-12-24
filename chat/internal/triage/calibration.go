package triage

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// Sample is one calibration row. Categories are closed enums only; raw text
// must never be stored in a calibration dataset.
type Sample struct {
	Categories []Category `json:"categories"`
	Label      Band       `json:"label"`
}

type Bin struct {
	Lower          float64
	Upper          float64
	Count          int
	MeanConfidence float64
	Accuracy       float64
}

type Report struct {
	DatasetVersion string
	ModelVersion   string
	N              int
	ECE            float64
	Brier          float64
	// Kappa is nil when the denominator is zero (undefined agreement).
	Kappa *float64
	Bins  []Bin
	// Confusion is label -> predicted band -> count.
	Confusion map[string]map[string]int
}

// Calibrate runs the deterministic triage model over labeled samples and
// computes a reliability curve (10 bins), ECE, confidence Brier score,
// per-band confusion matrix and Cohen's kappa against the labels.
func Calibrate(samples []Sample, datasetVersion string) (Report, error) {
	if len(samples) == 0 {
		return Report{}, errors.New("triage: calibration requires at least one sample")
	}
	const numBins = 10
	var sumConf, sumCorrect [numBins]float64
	var binCount [numBins]int

	confusion := make(map[string]map[string]int, len(bandOrder))
	for _, label := range bandOrder {
		confusion[string(label)] = make(map[string]int, len(bandOrder))
		for _, pred := range bandOrder {
			confusion[string(label)][string(pred)] = 0
		}
	}
	labelCount := make(map[Band]int, len(bandOrder))
	predCount := make(map[Band]int, len(bandOrder))

	var brierSum float64
	correctCount := 0
	for i, s := range samples {
		if !s.Label.Valid() {
			return Report{}, fmt.Errorf("triage: sample %d has unknown label %q", i, string(s.Label))
		}
		res, err := Infer(s.Categories)
		if err != nil {
			return Report{}, fmt.Errorf("triage: sample %d: %w", i, err)
		}
		bin := int(res.Confidence * numBins)
		if bin >= numBins {
			bin = numBins - 1
		}
		if bin < 0 {
			bin = 0
		}
		correct := 0.0
		if res.Band == s.Label {
			correct = 1.0
			correctCount++
		}
		binCount[bin]++
		sumConf[bin] += res.Confidence
		sumCorrect[bin] += correct
		brierSum += (res.Confidence - correct) * (res.Confidence - correct)
		confusion[string(s.Label)][string(res.Band)]++
		labelCount[s.Label]++
		predCount[res.Band]++
	}

	n := float64(len(samples))
	bins := make([]Bin, numBins)
	var ece float64
	for i := range bins {
		lower := float64(i) / numBins
		upper := float64(i+1) / numBins
		b := Bin{Lower: lower, Upper: upper, Count: binCount[i]}
		if b.Count > 0 {
			b.MeanConfidence = sumConf[i] / float64(b.Count)
			b.Accuracy = sumCorrect[i] / float64(b.Count)
			ece += (float64(b.Count) / n) * math.Abs(b.Accuracy-b.MeanConfidence)
		}
		bins[i] = b
	}

	po := float64(correctCount) / n
	var pe float64
	for _, b := range bandOrder {
		pe += (float64(predCount[b]) / n) * (float64(labelCount[b]) / n)
	}
	var kappa *float64
	if denom := 1 - pe; denom != 0 {
		v := (po - pe) / denom
		kappa = &v
	}

	return Report{
		DatasetVersion: datasetVersion,
		ModelVersion:   ModelVersion,
		N:              len(samples),
		ECE:            ece,
		Brier:          brierSum / n,
		Kappa:          kappa,
		Bins:           bins,
		Confusion:      confusion,
	}, nil
}

// Markdown renders a calibration report. The caller supplies the dataset
// version (for example DEMO-ONLY) and must not treat this as clinical evidence.
func (r Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Triage calibration report\n\n")
	fmt.Fprintf(&b, "- Dataset version: `%s`\n", r.DatasetVersion)
	fmt.Fprintf(&b, "- Model version: `%s`\n", r.ModelVersion)
	fmt.Fprintf(&b, "- N: %d\n", r.N)
	fmt.Fprintf(&b, "- ECE: %.4f\n", r.ECE)
	fmt.Fprintf(&b, "- Brier (confidence vs correctness): %.4f\n", r.Brier)
	if r.Kappa == nil {
		fmt.Fprintf(&b, "- Cohen's kappa (predicted vs label): N/A\n\n")
	} else {
		fmt.Fprintf(&b, "- Cohen's kappa (predicted vs label): %.4f\n\n", *r.Kappa)
	}

	fmt.Fprintf(&b, "## Reliability bins\n\n")
	fmt.Fprintf(&b, "| Bin | Count | Mean confidence | Accuracy |\n|---|---:|---:|---:|\n")
	for _, bin := range r.Bins {
		fmt.Fprintf(&b, "| [%.1f, %.1f) | %d | %.4f | %.4f |\n", bin.Lower, bin.Upper, bin.Count, bin.MeanConfidence, bin.Accuracy)
	}

	fmt.Fprintf(&b, "\n## Confusion matrix (label rows, predicted columns)\n\n")
	fmt.Fprintf(&b, "| Label |")
	for _, pred := range bandOrder {
		fmt.Fprintf(&b, " %s |", pred)
	}
	fmt.Fprintf(&b, "\n|---|")
	for range bandOrder {
		fmt.Fprintf(&b, "---:|")
	}
	fmt.Fprintf(&b, "\n")
	for _, label := range bandOrder {
		fmt.Fprintf(&b, "| %s |", label)
		for _, pred := range bandOrder {
			fmt.Fprintf(&b, " %d |", r.Confusion[string(label)][string(pred)])
		}
		fmt.Fprintf(&b, "\n")
	}
	return b.String()
}
