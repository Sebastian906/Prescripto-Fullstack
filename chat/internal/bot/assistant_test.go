package bot

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/llm"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/rag"
)

type botTestAdapter struct {
	text string
	err  error
}

func (a botTestAdapter) Complete(context.Context, llm.Request) (llm.Response, error) {
	if a.err != nil {
		return llm.Response{}, a.err
	}
	return llm.Response{Text: a.text}, nil
}

type goldenCase struct {
	Input      string `json:"input"`
	Lang       string `json:"lang"`
	State      string `json:"state"`
	WantIntent string `json:"wantIntent"`
}

func loadGolden(t *testing.T) []goldenCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "intents.fixtures.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var cases []goldenCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("empty golden fixture")
	}
	return cases
}

func ragIndex() *rag.Index {
	doc := "# Booking\nYou can book an appointment from the Doctors page.\n"
	return rag.NewIndex(rag.NewCorpus(rag.Parse("user_manual", doc)))
}

// TestRulesSurviveLLMDegradation is the acceptance test: with the LLM failing
// (upstream error, cap exceeded or uncited answer) every golden intent still
// resolves exactly as Engine.Process does.
func TestRulesSurviveLLMDegradation(t *testing.T) {
	idx := ragIndex()
	modes := map[string]*rag.Answerer{
		"upstream_error": {Index: idx, LLM: botTestAdapter{err: errors.New("upstream 503")}, TopK: 1},
		"cap_exceeded":   {Index: idx, LLM: botTestAdapter{err: llm.ErrCapExceeded}, TopK: 1},
		"uncited":        {Index: idx, LLM: botTestAdapter{text: "Book anytime."}, TopK: 1},
	}

	for name, answerer := range modes {
		t.Run(name, func(t *testing.T) {
			assistant := &Assistant{RAG: answerer}
			for i, c := range loadGolden(t) {
				engine := NewEngine(c.Lang)
				want := engine.Process(c.Input, c.State)
				got := assistant.Answer(context.Background(), engine, c.Input, c.State)
				if got.Metadata.Intent != c.WantIntent {
					t.Errorf("case #%d input=%q lang=%s got=%s want=%s", i, c.Input, c.Lang, got.Metadata.Intent, c.WantIntent)
				}
				if got.Metadata.Intent != want.Metadata.Intent {
					t.Errorf("case #%d deviates from rules: got=%s rules=%s", i, got.Metadata.Intent, want.Metadata.Intent)
				}
			}
		})
	}
}

// TestEscalateFallsBackToRulesThenContactAdmin: ESCALATE only reaches a human
// when the rules engine itself has no answer.
func TestEscalateFallsBackToRulesThenContactAdmin(t *testing.T) {
	assistant := &Assistant{RAG: &rag.Answerer{
		Index: ragIndex(),
		LLM:   botTestAdapter{text: "ESCALATE"},
		TopK:  1,
	}}
	for i, c := range loadGolden(t) {
		engine := NewEngine(c.Lang)
		got := assistant.Answer(context.Background(), engine, c.Input, c.State)
		if c.WantIntent == string(IntentFallback) && got.Metadata.Intent == string(IntentContactAdmin) {
			continue
		}
		if got.Metadata.Intent != c.WantIntent {
			t.Errorf("case #%d input=%q got=%s want=%s", i, c.Input, got.Metadata.Intent, c.WantIntent)
		}
	}
}

func TestAssistantUsesRAGAnswerWhenGrounded(t *testing.T) {
	assistant := &Assistant{RAG: &rag.Answerer{
		Index: ragIndex(),
		LLM:   botTestAdapter{text: "You can book an appointment from the Doctors page. [user_manual §1]"},
		TopK:  1,
	}}
	engine := NewEngine("en")
	got := assistant.Answer(context.Background(), engine, "how do i book an appointment", "awaiting_topic")
	if got.Metadata.Intent != string(IntentRAGAnswer) {
		t.Fatalf("intent = %q, want %q", got.Metadata.Intent, IntentRAGAnswer)
	}
	if got.NextState != "awaiting_topic" {
		t.Fatalf("nextState = %q, want awaiting_topic", got.NextState)
	}
	if strings.Contains(got.Text, "§") || strings.Contains(got.Text, "[user_manual") {
		t.Fatalf("internal citation leaked to user: %q", got.Text)
	}
	if !strings.Contains(got.Text, `Source: User Manual — "Booking"`) {
		t.Fatalf("missing readable source: %q", got.Text)
	}
}

func TestRAGAnswerPresentationLinksManualSections(t *testing.T) {
	doc := "# What You Can Do\nBook a doctor and manage your appointments.\n"
	idx := rag.NewIndex(rag.NewCorpus(rag.Parse("user_manual", doc)))
	assistant := &Assistant{RAG: &rag.Answerer{
		Index: idx,
		LLM:   botTestAdapter{text: "Book a doctor [user_manual §1]. Manage appointments [user_manual §1]."},
		TopK:  1,
	}}

	for _, tc := range []struct {
		lang    string
		source  string
		doctors string
		appts   string
	}{
		{"en", `Source: User Manual — "What You Can Do"`, "[Find a doctor](/doctors)", "[My appointments](/my-appointments)"},
		{"es", "Fuente: Manual de usuario — «What You Can Do»", "[Buscar médicos](/doctors)", "[Mis citas](/my-appointments)"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			got := assistant.Answer(context.Background(), NewEngine(tc.lang), "how do i book an appointment", "awaiting_topic")
			if got.Metadata.Intent != string(IntentRAGAnswer) {
				t.Fatalf("intent = %q, want %q", got.Metadata.Intent, IntentRAGAnswer)
			}
			for _, want := range []string{"Book a doctor. Manage appointments.", tc.source, tc.doctors, tc.appts} {
				if !strings.Contains(got.Text, want) {
					t.Errorf("text missing %q: %q", want, got.Text)
				}
			}
			if strings.Contains(got.Text, "§") {
				t.Errorf("raw citation leaked: %q", got.Text)
			}
			if n := strings.Count(got.Text, "(/doctors)"); n != 1 || strings.Count(got.Text, "(/my-appointments)") != 1 {
				t.Errorf("routes should be deduplicated, got %q", got.Text)
			}
		})
	}
}

func TestAssistantNilRAGFallsBackToRules(t *testing.T) {
	engine := NewEngine("en")
	got := (&Assistant{}).Answer(context.Background(), engine, "hello", "start")
	if got.Metadata.Intent != string(IntentGreeting) {
		t.Fatalf("intent = %q, want greeting", got.Metadata.Intent)
	}
}

func TestAssistantExposesStructuredRAGMetadata(t *testing.T) {
	doc := "# What You Can Do\nBook a doctor and manage your appointments.\n"
	idx := rag.NewIndex(rag.NewCorpus(rag.Parse("user_manual", doc)))
	assistant := &Assistant{RAG: &rag.Answerer{
		Index: idx,
		LLM:   botTestAdapter{text: "Book a doctor [user_manual §1]."},
		TopK:  1,
	}}

	got := assistant.Answer(context.Background(), NewEngine("es"), "how do i book an appointment", "awaiting_topic")
	if got.Metadata.Intent != string(IntentRAGAnswer) {
		t.Fatalf("intent = %q, want %q", got.Metadata.Intent, IntentRAGAnswer)
	}
	if len(got.Metadata.Sources) != 1 {
		t.Fatalf("sources = %+v, want 1", got.Metadata.Sources)
	}
	src := got.Metadata.Sources[0]
	if src.Doc != "user_manual" || src.Section != "What You Can Do" {
		t.Fatalf("source = %+v", src)
	}
	if src.Label != "Manual de usuario — «What You Can Do»" {
		t.Fatalf("source label = %q", src.Label)
	}
	if len(got.Metadata.Links) != 2 {
		t.Fatalf("links = %+v, want 2", got.Metadata.Links)
	}
	if got.Metadata.Links[0].Route != "/doctors" || got.Metadata.Links[0].Label != "Buscar médicos" {
		t.Fatalf("first link = %+v", got.Metadata.Links[0])
	}
	if got.Metadata.Links[1].Route != "/my-appointments" || got.Metadata.Links[1].Label != "Mis citas" {
		t.Fatalf("second link = %+v", got.Metadata.Links[1])
	}
}

func TestAssistantExposesSpanishManualMetadata(t *testing.T) {
	doc := "# Qué Puedes Hacer\nReserva una cita con un doctor y gestiona tus citas.\n"
	idx := rag.NewIndex(rag.NewCorpus(rag.Parse("manual_de_usuario", doc)))
	assistant := &Assistant{RAG: &rag.Answerer{
		Index: idx,
		LLM:   botTestAdapter{text: "Reserva una cita con un doctor [manual_de_usuario §1]."},
		TopK:  1,
	}}

	got := assistant.Answer(context.Background(), NewEngine("es"), "¿cómo reservo una cita?", "awaiting_topic")
	if got.Metadata.Intent != string(IntentRAGAnswer) {
		t.Fatalf("intent = %q, want %q", got.Metadata.Intent, IntentRAGAnswer)
	}
	if len(got.Metadata.Sources) != 1 {
		t.Fatalf("sources = %+v, want 1", got.Metadata.Sources)
	}
	if got.Metadata.Sources[0].Label != "Manual de usuario (español) — «Qué Puedes Hacer»" {
		t.Fatalf("source label = %q", got.Metadata.Sources[0].Label)
	}
	if len(got.Metadata.Links) != 2 {
		t.Fatalf("links = %+v, want 2", got.Metadata.Links)
	}
	if got.Metadata.Links[0].Route != "/doctors" || got.Metadata.Links[1].Route != "/my-appointments" {
		t.Fatalf("links = %+v", got.Metadata.Links)
	}
}
