package rag

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"time"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/llm"
)

var (
	ErrEscalate  = errors.New("rag: model escalated")
	ErrNoContext = errors.New("rag: no context retrieved")
	ErrUncited   = errors.New("rag: answer without valid citations")
)

type Result struct {
	Text   string
	Chunks []Chunk
}

type Generator interface {
	Generate(ctx context.Context, question, lang string) (Result, error)
}

// Answerer is the only place where the LLM sees text. The question is
// redacted before it leaves the process and the answer must cite real chunks.
type Answerer struct {
	Index     *Index
	LLM       llm.Adapter
	TopK      int
	MaxTokens int

	// Timeout bounds the whole call (retries included). Zero leaves it to the
	// caller/adapter; the server wires LLM_TIMEOUT_MS here.
	Timeout time.Duration
	// MaxRetries is the number of transient-error retries (default 2).
	MaxRetries int
	// RetryBase is the first exponential-backoff step (default 500ms).
	RetryBase time.Duration
	// CorrectiveRetries is the number of citation-correction retries (default 1).
	CorrectiveRetries int
}

const (
	defaultMaxRetries        = 2
	defaultRetryBase         = 500 * time.Millisecond
	defaultCorrectiveRetries = 1
	maxRetryDelay            = 5 * time.Second
)

func (a *Answerer) Generate(ctx context.Context, question, lang string) (Result, error) {
	if a == nil || a.LLM == nil || a.Index == nil {
		return Result{}, llm.ErrDisabled
	}

	if a.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, a.Timeout)
		defer cancel()
	}

	k := a.TopK
	if k <= 0 {
		k = 4
	}
	safe, _ := Redact(question) // spans are test-only: never logged

	chunks := a.Index.TopK(safe, k)
	if len(chunks) == 0 {
		return Result{}, ErrNoContext
	}

	maxRetries := a.MaxRetries
	if maxRetries <= 0 {
		maxRetries = defaultMaxRetries
	}
	maxCorrective := a.CorrectiveRetries
	if maxCorrective <= 0 {
		maxCorrective = defaultCorrectiveRetries
	}

	userMessage := buildUserMessage(safe, chunks)
	retries, corrective := 0, 0
	for {
		resp, err := a.LLM.Complete(ctx, llm.Request{
			System:    SystemPrompt(lang),
			User:      userMessage,
			MaxTokens: a.MaxTokens,
		})
		if err != nil {
			if llm.IsRetryable(err) && retries < maxRetries {
				retries++
				if waitErr := wait(ctx, retryDelay(err, retries, a.RetryBase)); waitErr != nil {
					return Result{}, waitErr
				}
				continue
			}
			return Result{}, err
		}

		text := strings.TrimSpace(resp.Text)
		if isEscalation(text) {
			return Result{}, ErrEscalate
		}
		if err := ValidateCitations(text, a.Index); err != nil {
			if errors.Is(err, ErrUncited) && corrective < maxCorrective {
				corrective++
				userMessage = buildCorrectiveMessage(safe, chunks, text, err)
				continue
			}
			return Result{}, err
		}
		return Result{Text: text, Chunks: chunks}, nil
	}
}

func retryDelay(err error, attempt int, base time.Duration) time.Duration {
	if hinted := llm.RetryAfter(err); hinted > 0 {
		if hinted > maxRetryDelay {
			return maxRetryDelay
		}
		return hinted
	}
	if base <= 0 {
		base = defaultRetryBase
	}
	delay := base << (attempt - 1)
	if delay > maxRetryDelay {
		delay = maxRetryDelay
	}
	if half := delay / 2; half > 0 {
		// Full jitter in [delay/2, delay): avoids synchronized retries.
		delay = half + time.Duration(rand.Int63n(int64(half)))
	}
	return delay
}

func wait(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func buildCorrectiveMessage(question string, chunks []Chunk, previous string, reason error) string {
	var b strings.Builder
	b.WriteString(buildUserMessage(question, chunks))
	b.WriteString("\n\nYOUR PREVIOUS ANSWER WAS REJECTED: ")
	b.WriteString(reason.Error())
	b.WriteString("\nRewrite it. Every sentence that states a fact must end with exactly one source marker copied from the CONTEXT headers. Do not add facts that are not in the CONTEXT.\nPREVIOUS ANSWER:\n")
	b.WriteString(previous)
	return b.String()
}

var citeRE = regexp.MustCompile(`\[([a-z0-9_]+)\s§(\d+)\]`)
var stripCiteRE = regexp.MustCompile(`[ \t]*\[[a-z0-9_]+\s§\d+\]`)

// CitedChunks resolves the unique chunks cited by text, in order of appearance.
// Internal markers stay in LLM/eval text; presentation layers use this to show
// readable section names instead of [doc §n].
func CitedChunks(text string, idx *Index) []Chunk {
	if idx == nil || idx.corpus == nil {
		return nil
	}
	matches := citeRE.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	out := make([]Chunk, 0, len(matches))
	for _, m := range matches {
		id := m[1] + "#" + m[2]
		if seen[id] {
			continue
		}
		seen[id] = true
		if ch, ok := idx.corpus.ByID(id); ok {
			out = append(out, ch)
		}
	}
	return out
}

// StripCitations removes internal [doc §n] markers from display text.
func StripCitations(text string) string {
	return strings.TrimSpace(stripCiteRE.ReplaceAllString(text, ""))
}

// ValidateCitations rejects an answer that cites nothing, cites an unknown
// chunk, or has more claims than citations.
func ValidateCitations(text string, idx *Index) error {
	matches := citeRE.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return fmt.Errorf("%w: no [doc §n] marker", ErrUncited)
	}
	for _, m := range matches {
		if _, ok := idx.corpus.ByID(m[1] + "#" + m[2]); !ok {
			return fmt.Errorf("%w: unknown source %s", ErrUncited, m[0])
		}
	}
	claims := splitSentences(citeRE.ReplaceAllString(text, " "))
	if len(claims) > len(matches) {
		return fmt.Errorf("%w: %d claims, %d citations", ErrUncited, len(claims), len(matches))
	}
	return nil
}

func isEscalation(text string) bool {
	return strings.EqualFold(strings.TrimSpace(text), "ESCALATE")
}

func splitSentences(text string) []string {
	out := make([]string, 0, 8)
	var b strings.Builder
	for _, r := range text {
		b.WriteRune(r)
		switch r {
		case '.', '!', '?', '\n':
			if s := strings.TrimSpace(b.String()); s != "" {
				out = append(out, s)
			}
			b.Reset()
		}
	}
	if s := strings.TrimSpace(b.String()); s != "" {
		out = append(out, s)
	}
	return out
}

// Extractive is the deterministic, offline generator used by CI. It answers
// with the most relevant sentence of the top chunk plus its citation, so the
// pipeline contract (retrieval, citation, redaction) is gated without a key.
type Extractive struct {
	Index *Index
	TopK  int
}

func (e *Extractive) Generate(_ context.Context, question, _ string) (Result, error) {
	if e == nil || e.Index == nil {
		return Result{}, ErrNoContext
	}
	k := e.TopK
	if k <= 0 {
		k = 1
	}
	chunks := e.Index.TopK(question, k)
	if len(chunks) == 0 {
		return Result{}, ErrNoContext
	}
	sentence := bestSentence(question, chunks[0])
	if sentence == "" {
		return Result{}, ErrNoContext
	}
	return Result{Text: sentence + " " + chunks[0].Cite(), Chunks: chunks[:1]}, nil
}

func bestSentence(question string, c Chunk) string {
	qt := tokenSet(tokenize(question))
	best := ""
	bestScore := -1
	for _, s := range splitSentences(c.Text) {
		s = strings.TrimSpace(strings.TrimLeft(s, "-*#> "))
		if len(s) < 20 {
			continue
		}
		score := 0
		for _, t := range tokenize(s) {
			if _, ok := qt[t]; ok {
				score++
			}
		}
		if score > bestScore {
			best, bestScore = s, score
		}
	}
	return best
}
