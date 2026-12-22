package rag

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"time"
	"unicode"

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
	// Only context-bearing tokens and explicit redaction placeholders leave
	// the process. Names, symptoms and free-text health narratives that do not
	// appear in the manual are dropped before the provider sees the question.
	providerQuestion, ok := buildProviderQuestion(safe, chunks)
	if !ok {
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

	userMessage := buildUserMessage(providerQuestion, chunks)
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
		if err := ValidateCitations(text, chunks); err != nil {
			if errors.Is(err, ErrUncited) && corrective < maxCorrective {
				corrective++
				prev, _ := Redact(text)
				userMessage = buildCorrectiveMessage(providerQuestion, chunks, prev, err)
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

// ValidateCitations rejects an answer that cites nothing, cites a chunk that
// was not retrieved for this request, is citation-only, or has a factual
// sentence without an attached citation or without lexical support in the
// cited chunk. The support check is deliberately conservative: paraphrases
// that drop the source vocabulary fail closed to the rules fallback.
func ValidateCitations(text string, chunks []Chunk) error {
	if len(chunks) == 0 {
		return fmt.Errorf("%w: answer without retrieved chunks", ErrUncited)
	}
	allowed := make(map[string]Chunk, len(chunks))
	for _, ch := range chunks {
		allowed[ch.ID()] = ch
	}

	locs := citeRE.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		return fmt.Errorf("%w: no [doc §n] marker", ErrUncited)
	}
	type placedCite struct {
		start int
		end   int
		id    string
	}
	cites := make([]placedCite, 0, len(locs))
	for _, loc := range locs {
		id := text[loc[2]:loc[3]] + "#" + text[loc[4]:loc[5]]
		if _, ok := allowed[id]; !ok {
			return fmt.Errorf("%w: source %s was not retrieved for this request", ErrUncited, text[loc[0]:loc[1]])
		}
		cites = append(cites, placedCite{start: loc[0], end: loc[1], id: id})
	}
	if !hasContent(citeRE.ReplaceAllString(text, " ")) {
		return fmt.Errorf("%w: citation-only answer", ErrUncited)
	}

	for _, span := range sentenceSpans(text) {
		content := citeRE.ReplaceAllString(text[span.start:span.end], " ")
		if !hasContent(content) {
			continue
		}
		var cited []Chunk
		for _, c := range cites {
			if c.start >= span.start && c.end <= span.end {
				cited = append(cited, allowed[c.id])
			}
		}
		if len(cited) == 0 {
			return fmt.Errorf("%w: factual sentence without an attached citation", ErrUncited)
		}
		if !claimSupported(content, cited) {
			return fmt.Errorf("%w: claim not supported by its cited source", ErrUncited)
		}
	}
	return nil
}

type answerSpan struct {
	start int
	end   int
}

func sentenceSpans(text string) []answerSpan {
	out := make([]answerSpan, 0, 8)
	start := 0
	for i := start; i < len(text); i++ {
		switch text[i] {
		case '.', '!', '?', '\n':
			end := i + 1
			// A citation placed after the sentence terminator still belongs
			// to that sentence.
			j := end
			for {
				for j < len(text) && (text[j] == ' ' || text[j] == '\t') {
					j++
				}
				loc := citeRE.FindStringIndex(text[j:])
				if loc == nil || loc[0] != 0 {
					break
				}
				j += loc[1]
				end = j
			}
			out = append(out, answerSpan{start: start, end: end})
			start = end
			i = end - 1
		}
	}
	if start < len(text) {
		out = append(out, answerSpan{start: start, end: len(text)})
	}
	return out
}

func hasContent(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsNumber(r)
	}) >= 0
}

func claimSupported(content string, cited []Chunk) bool {
	var hay strings.Builder
	for _, ch := range cited {
		hay.WriteString(ch.Section)
		hay.WriteByte(' ')
		hay.WriteString(ch.Text)
		hay.WriteByte(' ')
	}
	allowed := make(map[string]bool)
	for _, tok := range tokenize(hay.String()) {
		allowed[tok] = true
	}
	total, matched := 0, 0
	for _, tok := range tokenize(content) {
		if commonQuestionWords[tok] {
			continue
		}
		total++
		if allowed[tok] {
			matched++
			continue
		}
		if isNumericToken(tok) {
			return false
		}
	}
	if total == 0 {
		return false
	}
	return matched*2 >= total
}

func isNumericToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

var placeholderRE = regexp.MustCompile(`\[[A-Z_]+\]`)

// commonQuestionWords are function words that may remain in a minimized
// provider question and are ignored when checking claim support.
var commonQuestionWords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "but": true,
	"if": true, "then": true, "than": true, "of": true, "to": true, "in": true,
	"on": true, "at": true, "by": true, "for": true, "with": true, "from": true,
	"about": true, "into": true, "is": true, "are": true, "was": true, "were": true,
	"be": true, "been": true, "being": true, "am": true, "do": true, "does": true,
	"did": true, "can": true, "could": true, "will": true, "would": true,
	"should": true, "may": true, "might": true, "must": true, "have": true,
	"has": true, "had": true, "i": true, "me": true, "my": true, "we": true,
	"our": true, "us": true, "you": true, "your": true, "it": true, "its": true,
	"this": true, "that": true, "these": true, "those": true, "there": true,
	"here": true, "how": true, "what": true, "when": true, "where": true,
	"why": true, "who": true, "which": true, "not": true, "no": true, "yes": true,
	"as": true, "so": true, "too": true, "very": true, "just": true,
	"de": true, "del": true, "la": true, "el": true, "los": true, "las": true,
	"un": true, "una": true, "unos": true, "unas": true, "y": true, "o": true,
	"que": true, "como": true, "para": true, "por": true, "con": true, "sin": true,
	"en": true, "es": true, "son": true, "fue": true, "ser": true, "esta": true,
	"este": true, "estos": true, "estas": true, "mi": true, "mis": true,
	"se": true, "lo": true, "le": true, "al": true, "hay": true,
	"puedo": true, "quiero": true, "cuando": true, "donde": true,
}

// buildProviderQuestion keeps only question tokens that occur in the
// retrieved context (plus explicit redaction placeholders). This is the data
// scope boundary before an external provider call: out-of-corpus names,
// symptoms and health narratives are not sent.
func buildProviderQuestion(question string, chunks []Chunk) (string, bool) {
	allowed := make(map[string]bool)
	for _, ch := range chunks {
		for _, tok := range tokenize(ch.Section + " " + ch.Text) {
			allowed[tok] = true
		}
	}
	kept := make([]string, 0, 16)
	hit := false
	for _, tok := range tokenize(question) {
		if allowed[tok] {
			kept = append(kept, tok)
			hit = true
		} else if commonQuestionWords[tok] {
			kept = append(kept, tok)
		}
	}
	if !hit {
		return "", false
	}
	if placeholders := placeholderRE.FindAllString(question, -1); len(placeholders) > 0 {
		kept = append(kept, placeholders...)
	}
	return strings.Join(kept, " "), true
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
