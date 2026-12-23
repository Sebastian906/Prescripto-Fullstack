package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/bot"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/config"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/llm"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/rag"
)

type fixtureCase struct {
	Input        string `json:"input"`
	Lang         string `json:"lang"`
	State        string `json:"state"`
	WantIntent   string `json:"wantIntent"`
	WantContains string `json:"wantContains,omitempty"`
}

type caseResult struct {
	Mode       string `json:"mode,omitempty"`
	Input      string `json:"input"`
	WantIntent string `json:"wantIntent"`
	Intent     string `json:"intent"`
	Text       string `json:"text"`
	Pass       bool   `json:"pass"`
}

func defaultFixturePath() string {
	cwd := filepath.Join("testdata", "intents.fixtures.json")
	if _, err := os.Stat(cwd); err == nil {
		return cwd
	}
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "intents.fixtures.json")
}

func main() {
	langFlag := flag.String("lang", "", "filter cases by language (en|es); empty runs all")
	scriptFlag := flag.String("script", "", "fixture path (default testdata/intents.fixtures.json)")
	jsonFlag := flag.Bool("json", false, "print results as a JSON array of {mode,input,wantIntent,intent,text,pass}")
	llmFlag := flag.String("llm", "off", "off|on; on also asserts every case degrades to the rules engine when the LLM fails")
	paraphraseFlag := flag.Bool("paraphrases", false, "run the synthetic paraphrase accuracy eval (requires CHAT_INTENT_EMBED_ENABLED=true)")
	flag.Parse()

	if *langFlag != "" && *langFlag != "en" && *langFlag != "es" {
		fmt.Fprintf(os.Stderr, "botcheck: invalid --lang %q (want en|es)\n", *langFlag)
		os.Exit(2)
	}
	if *paraphraseFlag {
		os.Exit(runParaphraseEval(*jsonFlag, *langFlag))
	}
	if *llmFlag != "off" && *llmFlag != "on" {
		fmt.Fprintf(os.Stderr, "botcheck: invalid --llm %q (want off|on)\n", *llmFlag)
		os.Exit(2)
	}
	path := *scriptFlag
	if path == "" {
		path = defaultFixturePath()
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "botcheck: read fixture: %v\n", err)
		os.Exit(1)
	}
	var cases []fixtureCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		fmt.Fprintf(os.Stderr, "botcheck: parse fixture: %v\n", err)
		os.Exit(1)
	}
	if len(cases) == 0 {
		fmt.Fprintln(os.Stderr, "botcheck: empty fixture")
		os.Exit(1)
	}
	if err := noContextCheck(); err != nil {
		fmt.Fprintf(os.Stderr, "botcheck: %v\n", err)
		os.Exit(1)
	}

	results := make([]caseResult, 0, len(cases))
	failed := 0
	run := func(mode string, resp bot.Response, c fixtureCase, called, expectCall bool) {
		got := resp.Metadata.Intent
		pass := got == c.WantIntent && (c.WantContains == "" || strings.Contains(resp.Text, c.WantContains))
		if mode == "escalate" && c.WantIntent == string(bot.IntentFallback) && got == string(bot.IntentContactAdmin) {
			pass = true
		}
		if expectCall && !called {
			pass = false
		}
		if !pass {
			failed++
		}
		res := caseResult{
			Input:      c.Input,
			WantIntent: c.WantIntent,
			Intent:     got,
			Text:       resp.Text,
			Pass:       pass,
		}
		if mode != "off" {
			res.Mode = mode
		}
		results = append(results, res)
	}
	var modes []degradationMode
	if *llmFlag == "on" {
		modes = degradationModes()
	}
	for _, c := range cases {
		if *langFlag != "" && c.Lang != *langFlag {
			continue
		}
		engine := bot.NewEngine(c.Lang)
		run("off", engine.Process(c.Input, c.State), c, true, false)
		for _, m := range modes {
			before := *m.calls
			resp := m.assistant.Answer(context.Background(), engine, c.Input, c.State)
			expectCall := c.WantIntent != string(bot.IntentContactAdmin)
			run(m.name, resp, c, *m.calls > before, expectCall)
		}
	}
	if len(results) == 0 {
		fmt.Fprintf(os.Stderr, "botcheck: no cases match --lang %q\n", *langFlag)
		os.Exit(1)
	}

	if *jsonFlag {
		out, err := json.MarshalIndent(results, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "botcheck: encode results: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(string(out))
	} else {
		for i, r := range results {
			status := "PASS"
			if !r.Pass {
				status = "FAIL"
			}
			fmt.Printf("%s #%d input=%q lang-filter=%q got=%s want=%s\n", status, i, r.Input, *langFlag, r.Intent, r.WantIntent)
		}
		fmt.Printf("botcheck: %d cases, %d failed\n", len(results), failed)
	}
	if failed > 0 {
		os.Exit(1)
	}
}

type degradationMode struct {
	name      string
	assistant *bot.Assistant
	calls     *int
}

type countingAdapter struct {
	next  llm.Adapter
	calls int
}

func (a *countingAdapter) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	a.calls++
	return a.next.Complete(ctx, req)
}

type errAdapter struct{ err error }

func (a errAdapter) Complete(context.Context, llm.Request) (llm.Response, error) {
	return llm.Response{}, a.err
}

type textAdapter struct{ text string }

func (a textAdapter) Complete(context.Context, llm.Request) (llm.Response, error) {
	return llm.Response{Text: a.text, PromptTokens: 1, CompletionTokens: 1}, nil
}

// degradationModes are the failure paths the rules engine must survive.
// They reuse a small inline corpus containing each fixture vocabulary token so
// every case actually reaches the adapter; no network or docs are required.
func degradationModes() []degradationMode {
	doc := `# Booking
You can book an appointment. How do i book? Como reservo una cita. Reserva.
# Doctors
Find doctors and medicos. Doctor profile and perfil. Tell me about the doctor experience.
# Slots
Check available slots and horarios.
# Payments
How much does it cost? Cuanto cuesta pagar con tarjeta. Payments with card.
# Appointments
Cancel my appointment. Quiero cancelar mi cita. View my appointments. Mis citas.
# Support
Talk to a human. Hablar con alguien. Contact admin and support.
# General
Hello and hola. Help and ayuda. Is it expensive here? Es muy caro, hay algo barato.
# Errors
There is an error it fails to load. Hay un problema con la pagina.
# Misc
asdfgh qwerty zzz
`
	idx := rag.NewIndex(rag.NewCorpus(rag.Parse("user_manual", doc)))
	mode := func(name string, next llm.Adapter) degradationMode {
		counter := &countingAdapter{next: next}
		return degradationMode{
			name: name,
			assistant: &bot.Assistant{RAG: &rag.Answerer{
				Index:     idx,
				LLM:       counter,
				TopK:      1,
				RetryBase: 1,
			}},
			calls: &counter.calls,
		}
	}
	return []degradationMode{
		mode("upstream_error", errAdapter{err: errors.New("upstream 503")}),
		mode("cap_exceeded", errAdapter{err: llm.ErrCapExceeded}),
		mode("uncited", textAdapter{text: "Book anytime."}),
		mode("escalate", textAdapter{text: "ESCALATE"}),
	}
}

// noContextCheck keeps the retrieval-miss path separate: ErrNoContext must
// happen before any provider call.
func noContextCheck() error {
	idx := rag.NewIndex(rag.NewCorpus(rag.Parse("user_manual", "# Booking\nYou can book an appointment.\n")))
	counter := &countingAdapter{next: errAdapter{err: errors.New("adapter must not be called")}}
	a := &rag.Answerer{Index: idx, LLM: counter, TopK: 1}
	_, err := a.Generate(context.Background(), "zzzqqq", "en")
	if !errors.Is(err, rag.ErrNoContext) {
		return fmt.Errorf("no-context check: err=%v, want ErrNoContext", err)
	}
	if counter.calls != 0 {
		return fmt.Errorf("no-context check: adapter calls=%d, want 0", counter.calls)
	}
	return nil
}

type paraphraseCase struct {
	ID     string `json:"id"`
	Lang   string `json:"lang"`
	Intent string `json:"intent"`
	Text   string `json:"text"`
	Split  string `json:"split"`
}

type paraphraseSummary struct {
	Total         int                `json:"total"`
	Correct       int                `json:"correct"`
	Errors        int                `json:"errors"`
	Accuracy      float64            `json:"accuracy"`
	PerIntent     map[string]float64 `json:"perIntent"`
	WorstIntent   string             `json:"worstIntent"`
	WorstAccuracy float64            `json:"worstAccuracy"`
	P50MS         float64            `json:"p50Ms"`
	P99MS         float64            `json:"p99Ms"`
	Threshold     float64            `json:"threshold"`
	Passed        bool               `json:"passed"`
}

func defaultParaphrasePath() string {
	cwd := filepath.Join("testdata", "intent-paraphrases.json")
	if _, err := os.Stat(cwd); err == nil {
		return cwd
	}
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "intent-paraphrases.json")
}

func runParaphraseEval(jsonOut bool, langFilter string) int {
	cfg := config.LoadOptional()
	if !cfg.IntentEmbedEnabled() {
		fmt.Fprintln(os.Stderr, "botcheck: --paraphrases requires CHAT_INTENT_EMBED_ENABLED=true with key, monthly cap and price (and kill switch off)")
		return 2
	}
	raw, err := os.ReadFile(defaultParaphrasePath())
	if err != nil {
		fmt.Fprintf(os.Stderr, "botcheck: read paraphrase fixture: %v\n", err)
		return 1
	}
	var cases []paraphraseCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		fmt.Fprintf(os.Stderr, "botcheck: parse paraphrase fixture: %v\n", err)
		return 1
	}
	if len(cases) == 0 {
		fmt.Fprintln(os.Stderr, "botcheck: empty paraphrase fixture")
		return 1
	}

	embedder := bot.NewHTTPEmbedder(bot.HTTPEmbedderConfig{
		BaseURL:    cfg.IntentEmbedBaseURL,
		APIKey:     cfg.IntentEmbedAPIKey,
		Model:      cfg.IntentEmbedModel,
		Dimensions: cfg.IntentEmbedDimensions,
		Timeout:    cfg.IntentEmbedTimeout(),
	})
	guard := bot.NewEmbedGuard(bot.EmbedGuardConfig{
		Next:         embedder,
		Store:        llm.NewMemoryStore(),
		LimitUSD:     cfg.IntentEmbedMonthlyCapUSD,
		PricePerMTok: cfg.IntentEmbedPricePerMTok,
		KillSwitch:   cfg.IntentEmbedKillSwitch,
	})
	anchors, err := bot.DefaultAnchors()
	if err != nil {
		fmt.Fprintf(os.Stderr, "botcheck: anchors: %v\n", err)
		return 1
	}
	buildCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	classifier, err := bot.NewEmbedClassifier(buildCtx, bot.EmbedClassifierConfig{
		Embedder:   guard,
		Anchors:    anchors,
		Threshold:  cfg.IntentEmbedThreshold,
		KillSwitch: cfg.IntentEmbedKillSwitch,
	})
	cancel()
	if err != nil {
		fmt.Fprintf(os.Stderr, "botcheck: build classifier: %v\n", err)
		return 1
	}
	if wait := liveEnvDuration("CHAT_INTENT_EMBED_LIVE_BUILD_WAIT_S", time.Second); wait > 0 {
		fmt.Fprintf(os.Stderr, "botcheck: waiting %s after prototype build (provider rate limit)\n", wait)
		time.Sleep(wait)
	}

	total := 0
	correct := 0
	embedErrors := 0
	perTotal := make(map[string]int)
	perCorrect := make(map[string]int)
	latencies := make([]float64, 0, len(cases))
	for _, c := range cases {
		if langFilter != "" && c.Lang != langFilter {
			continue
		}
		total++
		start := time.Now()
		intent, score, err := classifier.Score(context.Background(), c.Text, c.Lang)
		predicted := ""
		if err == nil && score >= classifier.Threshold() {
			predicted = string(intent)
		} else {
			if err != nil {
				embedErrors++
			}
			predicted = bot.NewEngine(c.Lang).Process(c.Text, "").Metadata.Intent
		}
		latencies = append(latencies, float64(time.Since(start).Milliseconds()))
		if pace := liveEnvDuration("CHAT_INTENT_EMBED_LIVE_PACE_MS", time.Millisecond); pace > 0 {
			time.Sleep(pace)
		}
		perTotal[c.Intent]++
		if predicted == c.Intent {
			correct++
			perCorrect[c.Intent]++
		}
	}
	if total == 0 {
		fmt.Fprintf(os.Stderr, "botcheck: no paraphrase cases match --lang %q\n", langFilter)
		return 1
	}
	sort.Float64s(latencies)
	perIntent := make(map[string]float64, len(perTotal))
	worstIntent := ""
	worst := 1.0
	for intent, n := range perTotal {
		acc := float64(perCorrect[intent]) / float64(n)
		perIntent[intent] = acc
		if acc < worst {
			worst = acc
			worstIntent = intent
		}
	}
	accuracy := float64(correct) / float64(total)
	summary := paraphraseSummary{
		Total:         total,
		Correct:       correct,
		Errors:        embedErrors,
		Accuracy:      accuracy,
		PerIntent:     perIntent,
		WorstIntent:   worstIntent,
		WorstAccuracy: worst,
		P50MS:         percentile(latencies, 0.50),
		P99MS:         percentile(latencies, 0.99),
		Threshold:     classifier.Threshold(),
		Passed:        embedErrors == 0 && accuracy >= 0.85 && worst >= 0.70 && percentile(latencies, 0.99) < 800,
	}
	if jsonOut {
		out, err := json.MarshalIndent(summary, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "botcheck: encode paraphrase summary: %v\n", err)
			return 1
		}
		fmt.Println(string(out))
	} else {
		fmt.Printf("botcheck: paraphrases total=%d correct=%d errors=%d accuracy=%.3f worst=%s:%.3f p50=%.0fms p99=%.0fms threshold=%.2f passed=%v\n",
			summary.Total, summary.Correct, summary.Errors, summary.Accuracy, summary.WorstIntent, summary.WorstAccuracy,
			summary.P50MS, summary.P99MS, summary.Threshold, summary.Passed)
		intents := make([]string, 0, len(perIntent))
		for intent := range perIntent {
			intents = append(intents, intent)
		}
		sort.Strings(intents)
		for _, intent := range intents {
			fmt.Printf("  %s: %.3f\n", intent, perIntent[intent])
		}
	}
	if summary.Passed {
		return 0
	}
	return 1
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func liveEnvDuration(name string, unit time.Duration) time.Duration {
	n, err := strconv.Atoi(os.Getenv(name))
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(n) * unit
}
