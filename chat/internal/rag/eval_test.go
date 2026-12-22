package rag

import (
	"context"
	"testing"
)

func TestGoldenFixtureMatchesManual(t *testing.T) {
	corpus, err := LoadCorpus([]string{"../../../docs/USER_MANUAL.md"})
	if err != nil {
		t.Fatalf("load corpus: %v", err)
	}
	cases, err := LoadCases("../../testdata/rag_golden.json")
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}
	if len(cases) != 100 {
		t.Errorf("golden fixture has %d cases, want 100", len(cases))
	}
	have := make(map[string]bool, corpus.Len())
	for _, ch := range corpus.Chunks {
		have[ch.Doc+"|"+ch.Section] = true
	}
	seen := make(map[string]bool, len(cases))
	for _, c := range cases {
		if seen[c.ID] {
			t.Errorf("duplicate case id %s", c.ID)
		}
		seen[c.ID] = true
		if !have[c.WantDoc+"|"+c.WantSection] {
			t.Errorf("%s: section %q has no chunk in %s (empty body or wrong title)", c.ID, c.WantSection, c.WantDoc)
		}
	}
}

func TestEvaluatePassesWithExtractiveGenerator(t *testing.T) {
	idx := testIndex(t)
	cases := []EvalCase{
		{ID: "c1", Lang: "en", Question: "How do I book an appointment?", WantDoc: "user_manual", WantSection: "Booking"},
		{ID: "c2", Lang: "en", Question: "How are payments processed?", WantDoc: "user_manual", WantSection: "Payments"},
	}
	rep, err := Evaluate(context.Background(), cases, idx, &Extractive{Index: idx}, 2)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if !rep.Pass || rep.Relevance != 1 || rep.Groundedness != 1 || rep.Faithfulness != 1 {
		t.Fatalf("report = %+v, want all 1.0", rep)
	}
}

func TestEvaluateAcceptsDescendantCitation(t *testing.T) {
	doc := "# Manual\nintro\n## Getting Started\noverview\n### System Requirements\nbrowser\n"
	idx := NewIndex(NewCorpus(Parse("user_manual", doc)))
	c := EvalCase{ID: "c1", Lang: "en", Question: "What do I need?", WantDoc: "user_manual", WantSection: "Getting Started"}
	if !hits(idx.corpus.Chunks, c) {
		t.Fatal("child chunk should count as relevant for its parent section")
	}
	if !citesWanted("A browser is required. [user_manual §3]", c, idx) {
		t.Fatal("citation to child section should count as grounded")
	}
}

func TestEvaluateFailsHallucinatedNumber(t *testing.T) {
	idx := testIndex(t)
	cases := []EvalCase{
		{ID: "c1", Lang: "en", Question: "How do I book an appointment?", WantDoc: "user_manual", WantSection: "Booking"},
	}
	gen := &Answerer{Index: idx, LLM: &fakeAdapter{text: "Appointments last 15 minutes. [user_manual §1]"}, TopK: 1}
	rep, err := Evaluate(context.Background(), cases, idx, gen, 1)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if rep.Faithfulness != 0 || rep.Pass {
		t.Fatalf("faithfulness = %v pass = %v, want 0 and false", rep.Faithfulness, rep.Pass)
	}
}

func TestEvaluateRejectsGeneratorError(t *testing.T) {
	idx := testIndex(t)
	cases := []EvalCase{{ID: "c1", Question: "book", WantDoc: "user_manual", WantSection: "Booking"}}
	rep, err := Evaluate(context.Background(), cases, idx, &Answerer{Index: idx, LLM: &fakeAdapter{err: errTest}}, 1)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if rep.Pass {
		t.Fatalf("report = %+v, want fail", rep)
	}
}
