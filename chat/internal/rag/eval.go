package rag

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
)

const EvalThreshold = 0.85

type EvalCase struct {
	ID          string `json:"id"`
	Lang        string `json:"lang"`
	Question    string `json:"question"`
	WantDoc     string `json:"wantDoc"`
	WantSection string `json:"wantSection"`
}

type Report struct {
	Cases        int      `json:"cases"`
	Threshold    float64  `json:"threshold"`
	Relevance    float64  `json:"relevance"`
	Groundedness float64  `json:"groundedness"`
	Faithfulness float64  `json:"faithfulness"`
	Pass         bool     `json:"pass"`
	Failures     []string `json:"failures,omitempty"`
}

func LoadCases(path string) ([]EvalCase, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("rag: read eval fixture: %w", err)
	}
	var cases []EvalCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		return nil, fmt.Errorf("rag: parse eval fixture: %w", err)
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("rag: empty eval fixture")
	}
	return cases, nil
}

// Evaluate scores retrieval (relevance), source attribution (groundedness) and
// citation discipline (faithfulness). It never calls the network by itself.
func Evaluate(ctx context.Context, cases []EvalCase, idx *Index, gen Generator, k int) (Report, error) {
	if len(cases) == 0 {
		return Report{}, fmt.Errorf("rag: empty eval set")
	}
	if idx == nil || gen == nil {
		return Report{}, fmt.Errorf("rag: eval needs an index and a generator")
	}
	if k <= 0 {
		k = 4
	}

	rep := Report{Cases: len(cases), Threshold: EvalThreshold}
	relevant, grounded, faithful := 0, 0, 0

	for _, c := range cases {
		chunks := idx.TopK(c.Question, k)
		if hits(chunks, c) {
			relevant++
		} else {
			rep.fail(c.ID + " relevance")
		}

		res, err := gen.Generate(ctx, c.Question, c.Lang)
		if err != nil {
			rep.fail(c.ID + " generate: " + err.Error())
			continue
		}
		if !hasContent(StripCitations(res.Text)) {
			rep.fail(c.ID + " groundedness: citation-only or empty answer")
			rep.fail(c.ID + " faithfulness: citation-only or empty answer")
			continue
		}
		evidence := res.Chunks
		if len(evidence) == 0 {
			evidence = chunks
		}
		if citesWanted(res.Text, c, idx) {
			grounded++
		} else {
			rep.fail(c.ID + " groundedness")
		}
		if faithfulAnswer(res.Text, evidence) {
			faithful++
		} else {
			rep.fail(c.ID + " faithfulness")
		}
	}

	rep.Relevance = ratio(relevant, len(cases))
	rep.Groundedness = ratio(grounded, len(cases))
	rep.Faithfulness = ratio(faithful, len(cases))
	rep.Pass = rep.Relevance >= EvalThreshold &&
		rep.Groundedness >= EvalThreshold &&
		rep.Faithfulness >= EvalThreshold
	return rep, nil
}

func (r *Report) fail(msg string) {
	if len(r.Failures) < 20 {
		r.Failures = append(r.Failures, msg)
	}
}

func ratio(ok, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(ok) / float64(total)
}

func hits(chunks []Chunk, c EvalCase) bool {
	for _, ch := range chunks {
		if ch.Doc == c.WantDoc && ch.MatchesSection(c.WantSection) {
			return true
		}
	}
	return false
}

func citesWanted(text string, c EvalCase, idx *Index) bool {
	for _, m := range citeRE.FindAllStringSubmatch(text, -1) {
		ch, ok := idx.corpus.ByID(m[1] + "#" + m[2])
		if ok && ch.Doc == c.WantDoc && ch.MatchesSection(c.WantSection) {
			return true
		}
	}
	return false
}

var numberRE = regexp.MustCompile(`\d+`)

// faithfulAnswer requires valid citations against the retrieved chunks and
// rejects any number that is not present in the cited chunks: that catches
// invented times, prices and doses. ValidateCitations additionally requires
// every factual sentence to have lexical support in its cited source, so an
// answer with no numbers cannot pass on citation shape alone.
func faithfulAnswer(text string, chunks []Chunk) bool {
	if err := ValidateCitations(text, chunks); err != nil {
		return false
	}
	citedByID := make(map[string]Chunk, len(chunks))
	for _, ch := range chunks {
		citedByID[ch.ID()] = ch
	}
	var allowed strings.Builder
	for _, m := range citeRE.FindAllStringSubmatch(text, -1) {
		ch, ok := citedByID[m[1]+"#"+m[2]]
		if !ok {
			return false
		}
		allowed.WriteString(ch.Text)
		allowed.WriteString(" ")
	}
	hay := allowed.String()
	body := citeRE.ReplaceAllString(text, " ")
	if !hasContent(body) {
		return false
	}
	for _, n := range numberRE.FindAllString(body, -1) {
		if !strings.Contains(hay, n) {
			return false
		}
	}
	return true
}
