package triage

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInferDeterministic(t *testing.T) {
	obs := []Category{CategoryFever, CategoryCough}
	a, err := Infer(obs)
	if err != nil {
		t.Fatalf("Infer: %v", err)
	}
	// Reversed order and duplicate must produce the same result.
	b, err := Infer([]Category{CategoryCough, CategoryFever, CategoryCough})
	if err != nil {
		t.Fatalf("Infer reversed: %v", err)
	}
	if a.Band != b.Band || a.Confidence != b.Confidence {
		t.Fatalf("non-deterministic result: %+v vs %+v", a, b)
	}
	if a.Confidence < 0 || a.Confidence > 1 {
		t.Fatalf("confidence out of range: %f", a.Confidence)
	}
}

func TestInferRedFlagsRankHigher(t *testing.T) {
	low, err := Infer([]Category{CategoryRash})
	if err != nil {
		t.Fatalf("Infer rash: %v", err)
	}
	high, err := Infer([]Category{CategoryChestPain, CategoryDyspnea})
	if err != nil {
		t.Fatalf("Infer red flags: %v", err)
	}
	if high.Band != BandEmergency {
		t.Fatalf("red flags band = %q, want %q", high.Band, BandEmergency)
	}
	if low.Band == BandEmergency || high.Band == low.Band {
		t.Fatalf("expected red flags (%q) above low-risk (%q)", high.Band, low.Band)
	}
}

func TestInferRejectsUnknownCategory(t *testing.T) {
	if _, err := Infer([]Category{"headache and fever"}); err == nil {
		t.Fatal("Infer accepted a free-text category")
	}
}

func TestResultNeverDiagnosesOrDoses(t *testing.T) {
	res, err := Infer([]Category{CategoryChestPain})
	if err != nil {
		t.Fatalf("Infer: %v", err)
	}
	if res.Diagnoses != nil || res.Doses != nil {
		t.Fatal("Diagnoses/Doses must always be nil")
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"diagnoses", "doses"} {
		v, ok := m[key]
		if !ok || v != nil {
			t.Fatalf("json %q = %v (present=%v), want null", key, v, ok)
		}
	}
	if !strings.Contains(string(raw), `"handoff_offered":true`) {
		t.Fatalf("handoff_offered must always be true: %s", raw)
	}
	if res.ModelVersion != ModelVersion {
		t.Fatalf("ModelVersion = %q, want %q", res.ModelVersion, ModelVersion)
	}
}