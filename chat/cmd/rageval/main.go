// Command rageval scores the RAG pipeline against a golden Q/A fixture.
//
//	--judge=deterministic (default) extractive, offline, no API key, CI-safe
//	--judge=llm                    real model; needs LLM_* env vars, may incur
//	                               provider charges. Use --delay on free tiers.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/llm"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/rag"
	"github.com/joho/godotenv"
)

func repoPath(parts ...string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(append([]string{filepath.Dir(file), "..", ".."}, parts...)...)
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	for _, p := range []string{".env", "../.env", "../../.env"} {
		_ = godotenv.Load(p) // best-effort: shell env vars still win
	}

	fixture := flag.String("fixture", "", "golden Q/A fixture (default testdata/rag_golden.json)")
	corpus := flag.String("corpus", "", "comma-separated corpus paths (default ../docs/USER_MANUAL.md)")
	judge := flag.String("judge", "deterministic", "deterministic|llm")
	topK := flag.Int("topk", 4, "retrieval depth")
	delay := flag.Duration("delay", 0, "pause between LLM cases to avoid rate limits (e.g. 6s on free tiers)")
	asJSON := flag.Bool("json", false, "machine-readable report")
	flag.Parse()

	if *judge != "deterministic" && *judge != "llm" {
		fmt.Fprintf(os.Stderr, "rageval: invalid --judge %q (want deterministic|llm)\n", *judge)
		os.Exit(2)
	}

	fixturePath := *fixture
	if fixturePath == "" {
		fixturePath = repoPath("testdata", "rag_golden.json")
	}
	corpusPath := *corpus
	if corpusPath == "" {
		corpusPath = repoPath("..", "docs", "USER_MANUAL.md")
	}

	paths := make([]string, 0, 4)
	for _, p := range strings.Split(corpusPath, ",") {
		if t := strings.TrimSpace(p); t != "" {
			paths = append(paths, t)
		}
	}

	c, err := rag.LoadCorpus(paths)
	if err != nil {
		fmt.Fprintf(os.Stderr, "rageval: corpus: %v\n", err)
		os.Exit(1)
	}
	cases, err := rag.LoadCases(fixturePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "rageval: fixture: %v\n", err)
		os.Exit(1)
	}

	idx := rag.NewIndex(c)
	var gen rag.Generator
	if *judge == "llm" {
		adapter := llm.NewOpenAI(llm.OpenAIConfig{
			BaseURL: env("LLM_BASE_URL", "https://api.openai.com/v1"),
			APIKey:  env("LLM_API_KEY", ""),
			Model:   env("LLM_MODEL", ""),
			Timeout: 20 * time.Second,
		})
		if env("LLM_API_KEY", "") == "" || env("LLM_MODEL", "") == "" {
			fmt.Fprintln(os.Stderr, "rageval: --judge=llm needs LLM_API_KEY and LLM_MODEL")
			os.Exit(2)
		}
		gen = &rag.Answerer{Index: idx, LLM: adapter, TopK: *topK}
	} else {
		gen = &rag.Extractive{Index: idx, TopK: *topK}
	}
	if *delay > 0 {
		gen = pacedGenerator{next: gen, delay: *delay}
	}

	rep, err := rag.Evaluate(context.Background(), cases, idx, gen, *topK)
	if err != nil {
		fmt.Fprintf(os.Stderr, "rageval: eval: %v\n", err)
		os.Exit(1)
	}

	if *asJSON {
		out, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "rageval: encode: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(string(out))
	} else {
		fmt.Printf("rageval: cases=%d relevance=%.3f groundedness=%.3f faithfulness=%.3f threshold=%.2f pass=%v\n",
			rep.Cases, rep.Relevance, rep.Groundedness, rep.Faithfulness, rep.Threshold, rep.Pass)
		for _, f := range rep.Failures {
			fmt.Printf("  FAIL %s\n", f)
		}
	}
	if !rep.Pass {
		os.Exit(1)
	}
}

type pacedGenerator struct {
	next  rag.Generator
	delay time.Duration
}

func (p pacedGenerator) Generate(ctx context.Context, question, lang string) (rag.Result, error) {
	timer := time.NewTimer(p.delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return rag.Result{}, ctx.Err()
	case <-timer.C:
	}
	return p.next.Generate(ctx, question, lang)
}
