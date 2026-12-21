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
	if a == nil || a.RAG == nil {
		return e.Process(msg, state)
	}

	res, err := a.RAG.Generate(ctx, msg, e.Lang())
	switch {
	case err == nil && res.Text != "":
		return Response{
			Text:      presentRAGAnswer(res.Text, a.RAG.Index, e.Lang()),
			Metadata:  Metadata{Intent: string(IntentRAGAnswer)},
			NextState: state,
		}
	case errors.Is(err, rag.ErrEscalate):
		// Rules first: escalate to a human only when the rules cannot help.
		fallback := e.Process(msg, state)
		if fallback.Metadata.Intent == string(IntentFallback) {
			return e.Process("contact_admin", state)
		}
		return fallback
	default:
		return e.Process(msg, state)
	}
}
