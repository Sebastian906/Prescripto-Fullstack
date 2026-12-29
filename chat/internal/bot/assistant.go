package bot

import (
	"context"
	"errors"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/rag"
)

// IntentRAGAnswer marks a reply produced by the RAG pipeline. It lives here so
// engine.go stays untouched.
const IntentRAGAnswer Intent = "rag_answer"

// Assistant tries the RAG pipeline first and always degrades to the rules
// engine: nil RAG, disabled LLM, monthly cap, timeout, upstream error or an
// answer without valid citations all end up in Engine.Process.
type Assistant struct {
	RAG *rag.Answerer
}

func (a *Assistant) Answer(ctx context.Context, e *Engine, msg, state string) Response {
	if e == nil {
		return Response{}
	}
	rules := e.ProcessContext(ctx, msg, state)
	// Explicit human-support requests are deterministic: a RAG answer must
	// never replace the handoff status transition.
	if rules.Metadata.Intent == string(IntentContactAdmin) {
		return rules
	}
	if a == nil || a.RAG == nil {
		return rules
	}

	res, err := a.RAG.Generate(ctx, msg, e.Lang())
	switch {
	case err == nil && res.Text != "":
		text, sources, links := presentRAGAnswerMeta(res.Text, a.RAG.Index, e.Lang())
		return Response{
			Text: text,
			Metadata: Metadata{
				Intent:  string(IntentRAGAnswer),
				Sources: sources,
				Links:   links,
			},
			NextState: state,
		}
	case errors.Is(err, rag.ErrEscalate):
		// Rules first: escalate to a human only when the rules cannot help.
		if rules.Metadata.Intent == string(IntentFallback) {
			return e.ProcessContext(ctx, "contact_admin", state)
		}
		return rules
	default:
		return rules
	}
}
