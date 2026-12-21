// Package llm wraps an OpenAI-compatible chat-completions endpoint behind a
// cost-capped adapter. The adapter is optional: when it is disabled,
// unavailable or over budget, callers must fall back to the rules engine.
package llm

import (
	"context"
	"errors"
)

var (
	ErrDisabled    = errors.New("llm: disabled")
	ErrCapExceeded = errors.New("llm: monthly cap exceeded")
)

type Request struct {
	System    string
	User      string
	MaxTokens int
}

type Response struct {
	Text             string
	PromptTokens     int
	CompletionTokens int
}

// Adapter is the only surface the RAG pipeline depends on.
type Adapter interface {
	Complete(ctx context.Context, req Request) (Response, error)
}