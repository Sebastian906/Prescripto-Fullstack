package rag

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

const (
	// titleWeight lets a heading match outweigh incidental body mentions:
	// questions usually name the section they want.
	titleWeight = 5
	// idfCap stops rare filler words ("manual", "according") from dominating a
	// short question over the section's own terms.
	idfCap = 2.0
)

type Index struct {
	corpus *Corpus
	terms  []map[string]int
	lens   []int
	df     map[string]int
	avgLen float64
}

func NewIndex(c *Corpus) *Index {
	if c == nil {
		return &Index{corpus: NewCorpus(nil), df: map[string]int{}, avgLen: 1}
	}
	idx := &Index{
		corpus: c,
		terms:  make([]map[string]int, len(c.Chunks)),
		lens:   make([]int, len(c.Chunks)),
		df:     make(map[string]int),
	}
	total := 0
	for i, ch := range c.Chunks {
		title := tokenize(ch.Section)
		body := tokenize(ch.Text)
		tf := make(map[string]int, len(body)+len(title)*titleWeight)
		for _, t := range title {
			tf[t] += titleWeight
		}
		for _, t := range body {
			tf[t]++
		}
		idx.terms[i] = tf
		idx.lens[i] = len(body) + len(title)*titleWeight
		total += idx.lens[i]
		for t := range tf {
			idx.df[t]++
		}
	}
	if n := len(c.Chunks); n > 0 {
		idx.avgLen = float64(total) / float64(n)
	}
	if idx.avgLen == 0 {
		idx.avgLen = 1
	}
	return idx
}

// TopK returns the best BM25 chunks. Deterministic: ties break on chunk ID.
func (i *Index) TopK(query string, k int) []Chunk {
	if i == nil || i.corpus == nil || k <= 0 {
		return nil
	}
	qt := tokenize(query)
	if len(qt) == 0 {
		return nil
	}

	const k1, b = 1.2, 0.75
	n := float64(len(i.corpus.Chunks))

	type scored struct {
		idx   int
		score float64
	}
	scores := make([]scored, 0, len(i.corpus.Chunks))

	for d, tf := range i.terms {
		var s float64
		dl := float64(i.lens[d])
		for _, t := range qt {
			f := float64(tf[t])
			if f == 0 {
				continue
			}
			df := float64(i.df[t])
			idf := math.Log(1 + (n-df+0.5)/(df+0.5))
			if idf > idfCap {
				idf = idfCap
			}
			s += idf * (f * (k1 + 1)) / (f + k1*(1-b+b*dl/i.avgLen))
		}
		if s > 0 {
			scores = append(scores, scored{idx: d, score: s})
		}
	}

	sort.SliceStable(scores, func(a, c int) bool {
		if scores[a].score != scores[c].score {
			return scores[a].score > scores[c].score
		}
		return i.corpus.Chunks[scores[a].idx].ID() < i.corpus.Chunks[scores[c].idx].ID()
	})
	if len(scores) > k {
		scores = scores[:k]
	}

	out := make([]Chunk, len(scores))
	for j, s := range scores {
		out[j] = i.corpus.Chunks[s.idx]
	}
	return out
}

func tokenize(s string) []string {
	out := make([]string, 0, 24)
	var b strings.Builder

	flush := func() {
		if b.Len() == 0 {
			return
		}
		t := b.String()
		b.Reset()
		if len(t) < 2 {
			return
		}
		out = append(out, t)
	}

	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

func tokenSet(tokens []string) map[string]struct{} {
	set := make(map[string]struct{}, len(tokens))
	for _, t := range tokens {
		set[t] = struct{}{}
	}
	return set
}