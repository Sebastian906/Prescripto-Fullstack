package bot

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/config"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/llm"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

type fakeEmbedder struct {
	vectors map[string][]float32
	err     error
	tokens  int
	calls   int
	inputs  [][]string
}

func (f *fakeEmbedder) Embed(_ context.Context, texts []string) (EmbedResult, error) {
	f.calls++
	f.inputs = append(f.inputs, append([]string(nil), texts...))
	if f.err != nil {
		return EmbedResult{}, f.err
	}
	out := make([][]float32, len(texts))
	for i, text := range texts {
		if v, ok := f.vectors[text]; ok {
			out[i] = v
			continue
		}
		out[i] = make([]float32, testDim())
	}
	return EmbedResult{Vectors: out, PromptTokens: f.tokens}, nil
}

func testDim() int { return len(embeddableIntents) + 1 }

func testAnchors() []Anchor {
	anchors := make([]Anchor, 0, len(embeddableIntents)*2)
	for _, lang := range []string{"en", "es"} {
		for _, intent := range embeddableIntents {
			anchors = append(anchors, Anchor{
				Lang:   lang,
				Intent: string(intent),
				Text:   "anchor:" + lang + ":" + string(intent),
			})
		}
	}
	return anchors
}

func testAnchorVectors() map[string][]float32 {
	vectors := make(map[string][]float32)
	for _, lang := range []string{"en", "es"} {
		for i, intent := range embeddableIntents {
			v := make([]float32, testDim())
			v[i] = 1
			vectors["anchor:"+lang+":"+string(intent)] = v
		}
	}
	return vectors
}

func newClassifierForTest(t *testing.T, emb Embedder, threshold float64, metrics *IntentEmbedMetrics) *EmbedClassifier {
	t.Helper()
	c, err := NewEmbedClassifier(context.Background(), EmbedClassifierConfig{
		Embedder:  emb,
		Anchors:   testAnchors(),
		Threshold: threshold,
		Metrics:   metrics,
	})
	if err != nil {
		t.Fatalf("new classifier: %v", err)
	}
	return c
}

func TestEmbedClassifierBelowThresholdFallsBackToKeyword(t *testing.T) {
	vectors := testAnchorVectors()
	vectors["cancel my appointment"] = make([]float32, testDim())
	emb := &fakeEmbedder{vectors: vectors}
	classifier := newClassifierForTest(t, emb, 0.5, nil)
	engine := NewEngineWithEmbed("en", classifier)

	resp := engine.Process("cancel my appointment", "awaiting_topic")
	if resp.Metadata.Intent != string(IntentCancelAppt) {
		t.Fatalf("intent = %q, want keyword cancel_appointment", resp.Metadata.Intent)
	}
	if emb.calls != 2 {
		t.Fatalf("embed calls = %d, want 2", emb.calls)
	}
}

func TestEmbedClassifierHighConfidenceOverridesKeyword(t *testing.T) {
	vectors := testAnchorVectors()
	greeting := make([]float32, testDim())
	greeting[0] = 1
	vectors["I need to move my visit"] = greeting
	emb := &fakeEmbedder{vectors: vectors}
	classifier := newClassifierForTest(t, emb, 0.5, nil)
	engine := NewEngineWithEmbed("en", classifier)

	if got := engine.Process("I need to move my visit", "").Metadata.Intent; got != string(IntentGreeting) {
		t.Fatalf("intent = %q, want greeting from embed path", got)
	}
}

func TestExactCommandSkipsEmbed(t *testing.T) {
	vectors := testAnchorVectors()
	emb := &fakeEmbedder{vectors: vectors}
	classifier := newClassifierForTest(t, emb, 0.5, nil)
	engine := NewEngineWithEmbed("en", classifier)

	before := emb.calls
	if got := engine.Process("main_menu", "").Metadata.Intent; got != string(IntentGreeting) {
		t.Fatalf("intent = %q, want greeting", got)
	}
	if emb.calls != before {
		t.Fatalf("embed calls = %d, want unchanged %d for exact command", emb.calls, before)
	}
}

func TestEmbedReceivesRedactedText(t *testing.T) {
	vectors := testAnchorVectors()
	greeting := make([]float32, testDim())
	greeting[0] = 1
	vectors["contact me at [EMAIL]"] = greeting
	emb := &fakeEmbedder{vectors: vectors}
	classifier := newClassifierForTest(t, emb, 0.5, nil)
	engine := NewEngineWithEmbed("en", classifier)

	msg := "contact me at patient@example.com"
	if got := engine.Process(msg, "").Metadata.Intent; got != string(IntentGreeting) {
		t.Fatalf("intent = %q, want greeting from redacted embed text", got)
	}
	if len(emb.inputs) != 2 {
		t.Fatalf("embed calls = %d, want build + query", len(emb.inputs))
	}
	query := emb.inputs[1]
	if len(query) != 1 || query[0] != "contact me at [EMAIL]" {
		t.Fatalf("embed input = %q, want redacted email", query)
	}
	if strings.Contains(query[0], "patient@example.com") {
		t.Fatalf("embed input leaked email: %q", query[0])
	}
}

func TestEmbeddingDoesNotOverrideContactAdmin(t *testing.T) {
	vectors := testAnchorVectors()
	greeting := make([]float32, testDim())
	greeting[0] = 1
	msg := "I need to talk to a person"
	vectors[msg] = greeting
	emb := &fakeEmbedder{vectors: vectors}
	classifier := newClassifierForTest(t, emb, 0.5, nil)
	engine := NewEngineWithEmbed("en", classifier)

	resp := engine.Process(msg, "awaiting_topic")
	if resp.Metadata.Intent != string(IntentContactAdmin) || resp.NextState != "waiting_admin" {
		t.Fatalf("response = intent %q next state %q, want deterministic admin handoff", resp.Metadata.Intent, resp.NextState)
	}
	if emb.calls != 1 {
		t.Fatalf("embed calls = %d, want 1 (prototype build only)", emb.calls)
	}
}

func TestFlagOffIsKeywordOnly(t *testing.T) {
	vectors := testAnchorVectors()
	greeting := make([]float32, testDim())
	greeting[0] = 1
	vectors["I need to move my visit"] = greeting
	emb := &fakeEmbedder{vectors: vectors}
	classifier := newClassifierForTest(t, emb, 0.5, nil)

	if got := NewEngine("en").Process("I need to move my visit", "").Metadata.Intent; got != string(IntentFallback) {
		t.Fatalf("keyword-only intent = %q, want fallback", got)
	}
	if got := NewEngineWithEmbed("en", classifier).Process("I need to move my visit", "").Metadata.Intent; got != string(IntentGreeting) {
		t.Fatalf("embed intent = %q, want greeting", got)
	}
}

func TestLangHintSelectsPrototypes(t *testing.T) {
	vectors := testAnchorVectors()
	esGreeting := make([]float32, testDim())
	esGreeting[testDim()-1] = 1
	vectors["anchor:es:greeting"] = esGreeting
	vectors["q"] = esGreeting
	emb := &fakeEmbedder{vectors: vectors}
	classifier := newClassifierForTest(t, emb, 0.5, nil)

	intent, score, err := classifier.Score(context.Background(), "q", "es")
	if err != nil {
		t.Fatalf("score es: %v", err)
	}
	if intent != IntentGreeting || score < 0.99 {
		t.Fatalf("es score = (%s, %.3f), want greeting ~1", intent, score)
	}
	_, scoreEn, err := classifier.Score(context.Background(), "q", "en")
	if err != nil {
		t.Fatalf("score en: %v", err)
	}
	if scoreEn > 0.1 {
		t.Fatalf("en score = %.3f, want low (lang hint must select es prototypes)", scoreEn)
	}
}

func TestHTTPEmbedder(t *testing.T) {
	var gotAuth, gotPath string
	var gotReq embedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotReq)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"embedding":[0,1],"index":1},{"embedding":[1,0],"index":0}],"usage":{"prompt_tokens":7}}`)
	}))
	defer srv.Close()

	h := NewHTTPEmbedder(HTTPEmbedderConfig{BaseURL: srv.URL, APIKey: "k", Model: "m", Timeout: time.Second})
	res, err := h.Embed(context.Background(), []string{"a", "b"})
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if gotPath != "/embeddings" {
		t.Fatalf("path = %q, want /embeddings", gotPath)
	}
	if gotAuth != "Bearer k" {
		t.Fatalf("auth = %q, want Bearer k", gotAuth)
	}
	if gotReq.Model != "m" || len(gotReq.Input) != 2 {
		t.Fatalf("request = %+v", gotReq)
	}
	if len(res.Vectors) != 2 || res.Vectors[0][0] != 1 || res.Vectors[1][1] != 1 {
		t.Fatalf("vectors = %+v, want index-ordered", res.Vectors)
	}
	if res.PromptTokens != 7 {
		t.Fatalf("prompt tokens = %d, want 7", res.PromptTokens)
	}
}

func TestHTTPEmbedderErrorDoesNotLeakURL(t *testing.T) {
	secret := "secret-token-123"
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	baseURL := srv.URL + "/v1?token=" + secret
	srv.Close()

	h := NewHTTPEmbedder(HTTPEmbedderConfig{BaseURL: baseURL, APIKey: "k", Model: "m", Timeout: time.Second})
	_, err := h.Embed(context.Background(), []string{"x"})
	if err == nil {
		t.Fatal("want transport error")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "127.0.0.1") || strings.Contains(err.Error(), "http://") {
		t.Fatalf("error leaks endpoint URL: %v", err)
	}
}

func TestEmbedGuardCapAndKillSwitch(t *testing.T) {
	store := llm.NewMemoryStore()
	emb := &fakeEmbedder{vectors: testAnchorVectors(), tokens: 100}
	guard := NewEmbedGuard(EmbedGuardConfig{
		Next:         emb,
		Store:        store,
		LimitUSD:     0.00005,
		PricePerMTok: 1,
	})

	if _, err := guard.Embed(context.Background(), []string{"x"}); err != nil {
		t.Fatalf("first embed: %v", err)
	}
	if _, err := guard.Embed(context.Background(), []string{"x"}); !errors.Is(err, ErrEmbedCapExceeded) {
		t.Fatalf("second embed err = %v, want ErrEmbedCapExceeded", err)
	}
	guard.SetKillSwitch(true)
	if _, err := guard.Embed(context.Background(), []string{"x"}); !errors.Is(err, ErrEmbedKillSwitch) {
		t.Fatalf("kill switch err = %v, want ErrEmbedKillSwitch", err)
	}
}

func TestMetricsFallback(t *testing.T) {
	reg := prometheus.NewRegistry()
	m, err := RegisterIntentEmbedMetrics(reg)
	if err != nil {
		t.Fatalf("register metrics: %v", err)
	}
	vectors := testAnchorVectors()
	vectors["unknown"] = make([]float32, testDim())
	emb := &fakeEmbedder{vectors: vectors}
	classifier := newClassifierForTest(t, emb, 0.5, m)

	if _, _, ok := classifier.Classify(context.Background(), "unknown", "en"); ok {
		t.Fatal("Classify = ok, want below-threshold fallback")
	}
	if got := testutil.ToFloat64(m.Fallback.WithLabelValues("below_threshold")); got != 1 {
		t.Fatalf("fallback counter = %v, want 1", got)
	}
	if got := testutil.ToFloat64(m.Requests.WithLabelValues("below_threshold")); got != 1 {
		t.Fatalf("requests counter = %v, want 1", got)
	}
}

type paraphraseFixtureCase struct {
	ID     string `json:"id"`
	Lang   string `json:"lang"`
	Intent string `json:"intent"`
	Text   string `json:"text"`
	Split  string `json:"split"`
}

func loadParaphraseFixture(t *testing.T) []paraphraseFixtureCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "intent-paraphrases.json"))
	if err != nil {
		t.Fatalf("read paraphrase fixture: %v", err)
	}
	var cases []paraphraseFixtureCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse paraphrase fixture: %v", err)
	}
	return cases
}

func TestParaphraseFixtureShape(t *testing.T) {
	cases := loadParaphraseFixture(t)
	if len(cases) != 100 {
		t.Fatalf("paraphrase cases = %d, want 100", len(cases))
	}
	valid := map[string]bool{string(IntentFallback): true}
	for _, intent := range embeddableIntents {
		valid[string(intent)] = true
	}
	ids := make(map[string]bool)
	langs := make(map[string]int)
	perIntent := make(map[string]int)
	perLangIntent := make(map[string]int)
	for i, c := range cases {
		if c.ID == "" || ids[c.ID] {
			t.Fatalf("case %d invalid/duplicate id %q", i, c.ID)
		}
		ids[c.ID] = true
		if c.Lang != "en" && c.Lang != "es" {
			t.Fatalf("case %d invalid lang %q", i, c.Lang)
		}
		if !valid[c.Intent] {
			t.Fatalf("case %d invalid intent %q", i, c.Intent)
		}
		if c.Split != "test" {
			t.Fatalf("case %d split = %q, want test", i, c.Split)
		}
		if strings.TrimSpace(c.Text) == "" {
			t.Fatalf("case %d empty text", i)
		}
		if strings.Contains(c.Text, "@") {
			t.Fatalf("case %d text looks like it contains PII/email", i)
		}
		langs[c.Lang]++
		perIntent[c.Intent]++
		perLangIntent[c.Lang+":"+c.Intent]++
	}
	if langs["en"] != 50 || langs["es"] != 50 {
		t.Fatalf("lang split = %v, want 50/50", langs)
	}
	for intent := range valid {
		if perIntent[intent] != 10 {
			t.Fatalf("intent %s count = %d, want 10", intent, perIntent[intent])
		}
		for _, lang := range []string{"en", "es"} {
			if perLangIntent[lang+":"+intent] != 5 {
				t.Fatalf("%s/%s count = %d, want 5", lang, intent, perLangIntent[lang+":"+intent])
			}
		}
	}
}

func TestParaphraseAccuracyLive(t *testing.T) {
	if os.Getenv("CHAT_INTENT_EMBED_LIVE") != "1" {
		t.Skip("set CHAT_INTENT_EMBED_LIVE=1 and CHAT_INTENT_EMBED_* to run the live paraphrase eval")
	}
	cfg := config.LoadOptional()
	if !cfg.IntentEmbedEnabled() {
		t.Fatal("CHAT_INTENT_EMBED_ENABLED + key + cap + price required")
	}
	embedder := NewHTTPEmbedder(HTTPEmbedderConfig{
		BaseURL:    cfg.IntentEmbedBaseURL,
		APIKey:     cfg.IntentEmbedAPIKey,
		Model:      cfg.IntentEmbedModel,
		Dimensions: cfg.IntentEmbedDimensions,
		Timeout:    cfg.IntentEmbedTimeout(),
	})
	guard := NewEmbedGuard(EmbedGuardConfig{
		Next:         embedder,
		Store:        llm.NewMemoryStore(),
		LimitUSD:     cfg.IntentEmbedMonthlyCapUSD,
		PricePerMTok: cfg.IntentEmbedPricePerMTok,
		KillSwitch:   cfg.IntentEmbedKillSwitch,
	})
	anchors, err := DefaultAnchors()
	if err != nil {
		t.Fatalf("anchors: %v", err)
	}
	buildCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	classifier, err := NewEmbedClassifier(buildCtx, EmbedClassifierConfig{
		Embedder:   guard,
		Anchors:    anchors,
		Threshold:  cfg.IntentEmbedThreshold,
		KillSwitch: cfg.IntentEmbedKillSwitch,
	})
	cancel()
	if err != nil {
		t.Fatalf("classifier: %v", err)
	}
	if wait := liveEnvDuration("CHAT_INTENT_EMBED_LIVE_BUILD_WAIT_S", time.Second); wait > 0 {
		t.Logf("waiting %s after prototype build (provider rate limit)", wait)
		time.Sleep(wait)
	}

	cases := loadParaphraseFixture(t)
	total, correct, embedErrors := 0, 0, 0
	perTotal := make(map[string]int)
	perCorrect := make(map[string]int)
	latencies := make([]float64, 0, len(cases))
	for _, c := range cases {
		total++
		start := time.Now()
		intent, score, err := classifier.Score(context.Background(), c.Text, c.Lang)
		if err != nil {
			embedErrors++
		}
		predicted := ""
		if err == nil && score >= classifier.Threshold() {
			predicted = string(intent)
		} else {
			predicted = NewEngine(c.Lang).Process(c.Text, "").Metadata.Intent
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
	sort.Float64s(latencies)
	accuracy := float64(correct) / float64(total)
	worst := 1.0
	worstIntent := ""
	for intent, n := range perTotal {
		acc := float64(perCorrect[intent]) / float64(n)
		if acc < worst {
			worst = acc
			worstIntent = intent
		}
	}
	p99 := testPercentile(latencies, 0.99)
	t.Logf("accuracy=%.3f worst=%s:%.3f p99=%.0fms errors=%d", accuracy, worstIntent, worst, p99, embedErrors)
	if accuracy < 0.85 {
		t.Errorf("accuracy = %.3f, want >= 0.85", accuracy)
	}
	if worst < 0.70 {
		t.Errorf("worst intent %s = %.3f, want >= 0.70", worstIntent, worst)
	}
	if p99 >= 800 {
		t.Errorf("p99 = %.0fms, want < 800ms", p99)
	}
	if embedErrors > 0 {
		t.Errorf("embed errors = %d, want 0 (rate limited? wait 60s and rerun, or raise CHAT_INTENT_EMBED_LIVE_PACE_MS)", embedErrors)
	}
}

func testPercentile(sorted []float64, p float64) float64 {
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
