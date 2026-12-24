package triage

import (
	"math"
	"strings"
	"testing"
)

func TestCalibrationHarness(t *testing.T) {
	pred, err := Infer([]Category{CategoryFever, CategoryCough})
	if err != nil {
		t.Fatalf("Infer: %v", err)
	}
	samples := []Sample{
		{Categories: []Category{CategoryFever, CategoryCough}, Label: pred.Band},
	}
	rep, err := Calibrate(samples, "DEMO-ONLY")
	if err != nil {
		t.Fatalf("Calibrate: %v", err)
	}
	if rep.N != 1 || rep.DatasetVersion != "DEMO-ONLY" || rep.ModelVersion != ModelVersion {
		t.Fatalf("unexpected report header: %+v", rep)
	}
	if len(rep.Bins) != 10 || len(rep.Confusion) != len(Bands()) {
		t.Fatalf("unexpected report shape: bins=%d confusion=%d", len(rep.Bins), len(rep.Confusion))
	}
	wantECE := math.Abs(1 - pred.Confidence)
	if math.Abs(rep.ECE-wantECE) > 1e-9 {
		t.Fatalf("ECE = %f, want %f", rep.ECE, wantECE)
	}
	wantBrier := (pred.Confidence - 1) * (pred.Confidence - 1)
	if math.Abs(rep.Brier-wantBrier) > 1e-9 {
		t.Fatalf("Brier = %f, want %f", rep.Brier, wantBrier)
	}
	if rep.Confusion[string(pred.Band)][string(pred.Band)] != 1 {
		t.Fatalf("confusion matrix missing prediction: %+v", rep.Confusion)
	}
	if rep.Kappa != nil {
		t.Fatalf("Kappa = %v, want undefined when denominator is zero", *rep.Kappa)
	}
	md := rep.Markdown()
	for _, want := range []string{"DEMO-ONLY", "Reliability bins", "Confusion matrix", "ECE", "Brier", "Cohen's kappa (predicted vs label): N/A"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q", want)
		}
	}
}

func TestCalibrationKappaDefinedWhenDenominatorNonZero(t *testing.T) {
	samples := []Sample{
		{Categories: []Category{CategoryFever, CategoryCough}, Label: BandRoutine},
		{Categories: []Category{CategoryChestPain}, Label: BandSelfCare},
	}
	rep, err := Calibrate(samples, "DEMO-ONLY")
	if err != nil {
		t.Fatalf("Calibrate: %v", err)
	}
	if rep.Kappa == nil {
		t.Fatal("Kappa should be defined when pe != 1")
	}
	if math.IsNaN(*rep.Kappa) || math.IsInf(*rep.Kappa, 0) {
		t.Fatalf("Kappa = %v, want finite value", *rep.Kappa)
	}
	if strings.Contains(rep.Markdown(), "predicted vs label): N/A") {
		t.Fatal("defined kappa must not render as N/A")
	}
}

func TestCalibrationRejectsEmptyAndInvalid(t *testing.T) {
	if _, err := Calibrate(nil, "DEMO-ONLY"); err == nil {
		t.Fatal("empty samples must fail")
	}
	if _, err := Calibrate([]Sample{{Categories: []Category{CategoryFever}, Label: Band("diagnosis")}}, "DEMO-ONLY"); err == nil {
		t.Fatal("invalid label must fail")
	}
	if _, err := Calibrate([]Sample{{Categories: []Category{"free text"}, Label: BandRoutine}}, "DEMO-ONLY"); err == nil {
		t.Fatal("free-text category must fail")
	}
}
