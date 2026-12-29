// Package rag turns curated documentation into retrieval chunks and guards the
// LLM output: PII redaction, source citations and a deterministic evaluator.
package rag

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Chunk struct {
	Doc       string   // slug, e.g. "user_manual"
	Section   string   // heading text
	Ordinal   int      // heading ordinal inside the doc, stable across body edits
	Text      string   // body without the heading
	Ancestors []string // heading path above Section, outermost first
}

func (c Chunk) ID() string   { return fmt.Sprintf("%s#%d", c.Doc, c.Ordinal) }
func (c Chunk) Cite() string { return fmt.Sprintf("[%s §%d]", c.Doc, c.Ordinal) }

// MatchesSection accepts the section itself and any descendant. A model that
// cites "Step 1" is grounded when the expected section is "Booking an
// Appointment".
func (c Chunk) MatchesSection(section string) bool {
	if c.Section == section {
		return true
	}
	for _, ancestor := range c.Ancestors {
		if ancestor == section {
			return true
		}
	}
	return false
}

type Corpus struct {
	Chunks []Chunk
	byID   map[string]Chunk
}

func NewCorpus(chunks []Chunk) *Corpus {
	c := &Corpus{Chunks: chunks, byID: make(map[string]Chunk, len(chunks))}
	for _, ch := range chunks {
		c.byID[ch.ID()] = ch
	}
	return c
}

func (c *Corpus) ByID(id string) (Chunk, bool) {
	if c == nil {
		return Chunk{}, false
	}
	ch, ok := c.byID[id]
	return ch, ok
}

func (c *Corpus) Len() int {
	if c == nil {
		return 0
	}
	return len(c.Chunks)
}

var headingRE = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
var slugRE = regexp.MustCompile(`[^a-z0-9]+`)

type headingFrame struct {
	level int
	text  string
}

// Parse splits one markdown document into chunks. Every heading increments the
// ordinal, so IDs survive body edits. Inserting or deleting a heading above
// another one renumbers it: the corpus is versioned in the same PR.
func Parse(slug, text string) []Chunk {
	chunks := make([]Chunk, 0, 32)
	var section string
	var body []string
	var ancestors []string
	var stack []headingFrame
	ordinal := 0
	var fenceChar byte
	var fenceLen int
	fenced := false

	flush := func() {
		if section == "" {
			return
		}
		joined := strings.TrimSpace(strings.Join(body, "\n"))
		if joined == "" {
			return
		}
		chunks = append(chunks, Chunk{
			Doc:       slug,
			Section:   section,
			Ordinal:   ordinal,
			Text:      joined,
			Ancestors: append([]string(nil), ancestors...),
		})
	}

	for _, line := range strings.Split(text, "\n") {
		if fenced {
			if marker, n, rest, ok := fenceInfo(line); ok && marker == fenceChar && n >= fenceLen && strings.TrimSpace(rest) == "" {
				fenced = false
			}
			if section != "" {
				body = append(body, line)
			}
			continue
		}
		if marker, n, _, ok := fenceInfo(line); ok {
			fenced = true
			fenceChar = marker
			fenceLen = n
			if section != "" {
				body = append(body, line)
			}
			continue
		}
		if m := headingRE.FindStringSubmatch(line); m != nil {
			flush()
			ordinal++
			level := len(m[1])
			for len(stack) > 0 && stack[len(stack)-1].level >= level {
				stack = stack[:len(stack)-1]
			}
			ancestors = make([]string, len(stack))
			for i, frame := range stack {
				ancestors[i] = frame.text
			}
			section = strings.TrimSpace(m[2])
			stack = append(stack, headingFrame{level: level, text: section})
			body = body[:0]
			continue
		}
		if section != "" {
			body = append(body, line)
		}
	}
	flush()
	return chunks
}

func fenceInfo(line string) (marker byte, n int, rest string, ok bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 3 {
		return 0, 0, "", false
	}
	c := trimmed[0]
	if c != '`' && c != '~' {
		return 0, 0, "", false
	}
	i := 0
	for i < len(trimmed) && trimmed[i] == c {
		i++
	}
	if i < 3 {
		return 0, 0, "", false
	}
	return c, i, trimmed[i:], true
}

func Slug(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return strings.Trim(slugRE.ReplaceAllString(strings.ToLower(base), "_"), "_")
}

// LoadCorpus reads every path (file, or directory of *.md) and builds an
// immutable corpus. Relative paths resolve against the working directory and
// its two parents, which covers `go run ./cmd/x` from chat/ and `go test` from
// a package directory.
func LoadCorpus(paths []string) (*Corpus, error) {
	var all []Chunk
	seen := make(map[string]string, 256)

	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		resolved, err := resolve(p)
		if err != nil {
			return nil, err
		}
		files := []string{resolved}
		if info, statErr := os.Stat(resolved); statErr == nil && info.IsDir() {
			entries, readDirErr := os.ReadDir(resolved)
			if readDirErr != nil {
				return nil, fmt.Errorf("rag: read directory %s: %w", resolved, readDirErr)
			}
			md := make([]string, 0, len(entries))
			for _, entry := range entries {
				if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".md") {
					continue
				}
				md = append(md, filepath.Join(resolved, entry.Name()))
			}
			sort.Strings(md)
			files = md
		}
		for _, f := range files {
			raw, readErr := os.ReadFile(f)
			if readErr != nil {
				return nil, fmt.Errorf("rag: read %s: %w", f, readErr)
			}
			for _, ch := range Parse(Slug(f), string(raw)) {
				if strings.EqualFold(ch.Section, "Table of Contents") ||
					strings.EqualFold(ch.Section, "Tabla de Contenidos") {
					continue // navigation list: repeats every heading and pollutes BM25
				}
				if prev, dup := seen[ch.ID()]; dup {
					return nil, fmt.Errorf("rag: duplicate chunk id %s (%s and %s)", ch.ID(), prev, f)
				}
				seen[ch.ID()] = f
				all = append(all, ch)
			}
		}
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("rag: empty corpus")
	}
	return NewCorpus(all), nil
}

func resolve(p string) (string, error) {
	if filepath.IsAbs(p) {
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("rag: %w", err)
		}
		return p, nil
	}
	for _, root := range []string{".", "..", filepath.Join("..", "..")} {
		cand := filepath.Join(root, p)
		if _, err := os.Stat(cand); err == nil {
			abs, absErr := filepath.Abs(cand)
			if absErr != nil {
				return "", absErr
			}
			return abs, nil
		}
	}
	return "", fmt.Errorf("rag: corpus path not found: %s", p)
}
