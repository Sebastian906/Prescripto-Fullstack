package triage

import (
	"context"
	"testing"
)

func TestMaybeUrgencyNoOpByDefault(t *testing.T) {
	SetGate(nil)
	t.Cleanup(func() { SetGate(nil) })
	res, ok := MaybeUrgency(context.Background(), []Category{CategoryChestPain})
	if ok {
		t.Fatal("MaybeUrgency must be a no-op with no gate configured")
	}
	if !res.HandoffOffered {
		t.Fatal("handoff must be offered even on the no-op path")
	}
}

func TestMaybeUrgencyGateOpen(t *testing.T) {
	SetGate(func() bool { return true })
	t.Cleanup(func() { SetGate(nil) })
	res, ok := MaybeUrgency(context.Background(), []Category{CategoryChestPain})
	if !ok {
		t.Fatal("MaybeUrgency should run when gate is open")
	}
	if !res.HandoffOffered || res.Diagnoses != nil || res.Doses != nil {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestMaybeUrgencyEmptyAndCanceled(t *testing.T) {
	SetGate(func() bool { return true })
	t.Cleanup(func() { SetGate(nil) })
	if _, ok := MaybeUrgency(context.Background(), nil); ok {
		t.Fatal("empty categories must be a no-op")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := MaybeUrgency(ctx, []Category{CategoryFever}); ok {
		t.Fatal("canceled context must be a no-op")
	}
}