package rag

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/llm"
)

type fakeAdapter struct {
	req  llm.Request
	text string
	err  error
}

func (f *fakeAdapter) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	f.req = req
	if f.err != nil {
		return llm.Response{}, f.err
	}
	return llm.Response{Text: f.text, PromptTokens: 10, CompletionTokens: 5}, nil
}

type sequenceAdapter struct {
	responses []llm.Response
	errs      []error
	calls     int
	last      llm.Request
}

func (s *sequenceAdapter) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	s.last = req
	call := s.calls
	s.calls++
	if call < len(s.errs) && s.errs[call] != nil {
		return llm.Response{}, s.errs[call]
	}
	if call < len(s.responses) {
		return s.responses[call], nil
	}
	return llm.Response{}, errors.New("sequence exhausted")
}

const testDoc = `# Booking
You can book an appointment from the Doctors page.

# Payments
Payments are processed with Stripe at checkout.
`

var errTest = errors.New("boom")

func testIndex(t *testing.T) *Index {
	t.Helper()
	return NewIndex(NewCorpus(Parse("user_manual", testDoc)))
}

func TestParseIsStableAndNumbered(t *testing.T) {
	chunks := Parse("user_manual", testDoc)
	if len(chunks) != 2 {
		t.Fatalf("chunks = %d, want 2", len(chunks))
	}
	if chunks[0].ID() != "user_manual#1" || chunks[0].Section != "Booking" {
		t.Fatalf("chunk0 = %+v", chunks[0])
	}
	if chunks[0].Cite() != "[user_manual §1]" {
		t.Fatalf("cite = %q", chunks[0].Cite())
	}
	if chunks[1].Ordinal != 2 || chunks[1].Section != "Payments" {
		t.Fatalf("chunk1 = %+v", chunks[1])
	}
}

func TestAnswererRedactsQuestionBeforeLLM(t *testing.T) {
	idx := testIndex(t)
	adapter := &fakeAdapter{text: "You can book an appointment from the Doctors page. [user_manual §1]"}
	a := &Answerer{Index: idx, LLM: adapter, TopK: 1, MaxTokens: 64}
	if _, err := a.Generate(context.Background(), "How do I book an appointment? juan@example.com", "en"); err != nil {
		t.Fatalf("generate: %v", err)
	}
	if strings.Contains(adapter.req.User, "juan@example.com") {
		t.Fatalf("user message leaked the email: %q", adapter.req.User)
	}
	if !strings.Contains(adapter.req.User, "[EMAIL]") {
		t.Fatalf("user message missing [EMAIL] marker: %q", adapter.req.User)
	}
	if !strings.Contains(adapter.req.System, "ONLY with facts present in the CONTEXT block") {
		t.Fatalf("system prompt lost the grounding rule")
	}
}

func TestAnswererRejectsUncitedAnswers(t *testing.T) {
	idx := testIndex(t)
	cases := []struct {
		name string
		text string
	}{
		{"no citation", "You can book from the Doctors page."},
		{"unknown chunk", "You can book from the Doctors page. [user_manual §9]"},
		{"missing claim citation", "You can book. You can pay. [user_manual §1]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := &Answerer{Index: idx, LLM: &fakeAdapter{text: tc.text}, TopK: 1}
			if _, err := a.Generate(context.Background(), "book appointment", "en"); !errors.Is(err, ErrUncited) {
				t.Fatalf("err = %v, want ErrUncited", err)
			}
		})
	}
}

func TestAnswererEscalatesWhenModelSaysSo(t *testing.T) {
	a := &Answerer{Index: testIndex(t), LLM: &fakeAdapter{text: "ESCALATE"}, TopK: 1}
	if _, err := a.Generate(context.Background(), "book appointment", "en"); !errors.Is(err, ErrEscalate) {
		t.Fatalf("err = %v, want ErrEscalate", err)
	}
}

func TestCitedChunksAndStripCitations(t *testing.T) {
	idx := testIndex(t)
	text := "One [user_manual §1]. Two [user_manual §2]. Again [user_manual §1]."
	chunks := CitedChunks(text, idx)
	if len(chunks) != 2 || chunks[0].Section != "Booking" || chunks[1].Section != "Payments" {
		t.Fatalf("cited chunks = %+v", chunks)
	}
	if got := StripCitations(text); got != "One. Two. Again." {
		t.Fatalf("stripped = %q", got)
	}
	if got := StripCitations("No markers here."); got != "No markers here." {
		t.Fatalf("stripped without markers = %q", got)
	}
}

func TestParseTracksAncestorsAndMatchesDescendants(t *testing.T) {
	doc := "# Manual\nintro\n## Getting Started\noverview\n### System Requirements\nbrowser\n"
	chunks := Parse("user_manual", doc)
	if len(chunks) != 3 {
		t.Fatalf("chunks = %d, want 3", len(chunks))
	}
	if chunks[1].Section != "Getting Started" || len(chunks[1].Ancestors) != 1 || chunks[1].Ancestors[0] != "Manual" {
		t.Fatalf("h2 = %+v", chunks[1])
	}
	if chunks[2].Section != "System Requirements" {
		t.Fatalf("h3 = %+v", chunks[2])
	}
	if !chunks[2].MatchesSection("Getting Started") {
		t.Fatal("child section should match its parent")
	}
	if chunks[1].MatchesSection("System Requirements") {
		t.Fatal("parent section must not match its child")
	}
}

func TestAnswererRetriesTransientErrors(t *testing.T) {
	adapter := &sequenceAdapter{
		errs: []error{&llm.HTTPError{StatusCode: 429}, nil},
		responses: []llm.Response{
			{},
			{Text: "You can book. [user_manual §1]"},
		},
	}
	a := &Answerer{Index: testIndex(t), LLM: adapter, TopK: 1, MaxRetries: 1, RetryBase: time.Millisecond}
	res, err := a.Generate(context.Background(), "book", "en")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if adapter.calls != 2 {
		t.Fatalf("calls = %d, want 2", adapter.calls)
	}
	if !strings.Contains(res.Text, "[user_manual §1]") {
		t.Fatalf("text = %q", res.Text)
	}
}

func TestAnswererDoesNotRetryAuthErrors(t *testing.T) {
	adapter := &sequenceAdapter{errs: []error{&llm.HTTPError{StatusCode: 401}}}
	a := &Answerer{Index: testIndex(t), LLM: adapter, TopK: 1, MaxRetries: 2, RetryBase: time.Millisecond}
	if _, err := a.Generate(context.Background(), "book", "en"); err == nil {
		t.Fatal("want error")
	}
	if adapter.calls != 1 {
		t.Fatalf("calls = %d, want 1", adapter.calls)
	}
}

func TestAnswererCorrectsUncitedAnswer(t *testing.T) {
	adapter := &sequenceAdapter{responses: []llm.Response{
		{Text: "Book anytime."},
		{Text: "You can book. [user_manual §1]"},
	}}
	a := &Answerer{Index: testIndex(t), LLM: adapter, TopK: 1}
	if _, err := a.Generate(context.Background(), "book", "en"); err != nil {
		t.Fatalf("generate: %v", err)
	}
	if adapter.calls != 2 {
		t.Fatalf("calls = %d, want 2", adapter.calls)
	}
	if !strings.Contains(adapter.last.User, "PREVIOUS ANSWER WAS REJECTED") {
		t.Fatalf("corrective prompt missing: %q", adapter.last.User)
	}
}

func TestAnswererFailsAfterCorrectiveRetry(t *testing.T) {
	adapter := &sequenceAdapter{responses: []llm.Response{
		{Text: "Book anytime."},
		{Text: "Still no source."},
	}}
	a := &Answerer{Index: testIndex(t), LLM: adapter, TopK: 1}
	if _, err := a.Generate(context.Background(), "book", "en"); !errors.Is(err, ErrUncited) {
		t.Fatalf("err = %v, want ErrUncited", err)
	}
	if adapter.calls != 2 {
		t.Fatalf("calls = %d, want 2", adapter.calls)
	}
}

func TestAnswererFailsClosedWithoutLLM(t *testing.T) {
	a := &Answerer{Index: testIndex(t)}
	if _, err := a.Generate(context.Background(), "book", "en"); !errors.Is(err, llm.ErrDisabled) {
		t.Fatalf("err = %v, want ErrDisabled", err)
	}
}

func TestAnswererReturnsUpstreamError(t *testing.T) {
	boom := errors.New("upstream 503")
	a := &Answerer{Index: testIndex(t), LLM: &fakeAdapter{err: boom}, TopK: 1}
	if _, err := a.Generate(context.Background(), "book appointment", "en"); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want upstream error", err)
	}
}
