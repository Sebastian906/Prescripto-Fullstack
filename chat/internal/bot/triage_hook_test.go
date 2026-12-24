package bot

import (
	"strings"
	"testing"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/triage"
)

func TestTriageHookNoOpWhenGatedOff(t *testing.T) {
	triage.SetGate(nil)
	t.Cleanup(func() { triage.SetGate(nil) })
	msg := "I have chest pain and fever"
	resp := NewEngine("en").Process(msg, "awaiting_topic")
	if resp.Metadata.Intent != string(IntentFallback) {
		t.Fatalf("intent = %q, want fallback", resp.Metadata.Intent)
	}
	if strings.Contains(resp.Text, "priority suggestion") || strings.Contains(resp.Text, "administrator") {
		t.Fatalf("gated-off response must stay identical to fallback: %q", resp.Text)
	}
}

func TestTriageHookActiveAppendsHandoff(t *testing.T) {
	triage.SetGate(func() bool { return true })
	t.Cleanup(func() { triage.SetGate(nil) })
	resp := NewEngine("en").Process("I have chest pain and fever", "awaiting_topic")
	if resp.Metadata.Intent != string(IntentFallback) {
		t.Fatalf("intent = %q, want fallback", resp.Metadata.Intent)
	}
	if !strings.Contains(resp.Text, "priority suggestion") {
		t.Fatalf("active triage text missing: %q", resp.Text)
	}
	if !strings.Contains(resp.Text, "administrator") {
		t.Fatalf("active triage text missing handoff offer: %q", resp.Text)
	}
	lower := strings.ToLower(resp.Text)
	if strings.Contains(lower, "dose") || strings.Contains(lower, "mg") {
		t.Fatalf("triage text must never include doses: %q", resp.Text)
	}
}

func TestTriageHookActiveSkipsDeniedSymptom(t *testing.T) {
	triage.SetGate(func() bool { return true })
	t.Cleanup(func() { triage.SetGate(nil) })
	for _, msg := range []string{"No chest pain", "No tengo dolor de pecho"} {
		resp := NewEngine("en").Process(msg, "awaiting_topic")
		lower := strings.ToLower(resp.Text)
		if strings.Contains(lower, "priority suggestion") || strings.Contains(lower, "administrator") {
			t.Fatalf("denied symptom must not trigger triage advice for %q: %q", msg, resp.Text)
		}
	}
}
