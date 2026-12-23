package bot

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"sync/atomic"
	"time"
)

const DefaultIntentEmbedThreshold = 0.695

var (
	ErrEmbedDisabled    = errors.New("intent_embed: disabled")
	ErrEmbedCapExceeded = errors.New("intent_embed: monthly cap exceeded")
	ErrEmbedKillSwitch  = errors.New("intent_embed: kill switch")
)

// EmbedResult is one embeddings call result. PromptTokens is 0 when the
// provider omitted usage; the guard keeps the worst-case reservation then.
type EmbedResult struct {
	Vectors      [][]float32
	PromptTokens int
}

type Embedder interface {
	Embed(ctx context.Context, texts []string) (EmbedResult, error)
}

// CapStore matches llm.Store structurally so bot does not import llm.
type CapStore interface {
	Reserve(ctx context.Context, month string, usd, limit float64) (ok bool, err error)
	Adjust(ctx context.Context, month string, delta float64) error
}

type Anchor struct {
	Lang   string `json:"lang"`
	Intent string `json:"intent"`
	Text   string `json:"text"`
}

//go:embed intent_embed_assets/anchors.json
var anchorsJSON []byte

var embeddableIntents = []Intent{
	IntentGreeting,
	IntentHowToBook,
	IntentPickDoctor,
	IntentSlotSelection,
	IntentPayment,
	IntentCancelAppt,
	IntentViewAppts,
	IntentDoctorProfile,
	IntentContactAdmin,
}

func DefaultAnchors() ([]Anchor, error) {
	var raw []Anchor
	if err := json.Unmarshal(anchorsJSON, &raw); err != nil {
		return nil, fmt.Errorf("intent_embed: parse anchors: %w", err)
	}
	if len(raw) == 0 {
		return nil, errors.New("intent_embed: empty anchors")
	}
	for i := range raw {
		if raw[i].Lang != "en" && raw[i].Lang != "es" {
			return nil, fmt.Errorf("intent_embed: anchor %d invalid lang %q", i, raw[i].Lang)
		}
		if !isEmbeddableIntent(Intent(raw[i].Intent)) {
			return nil, fmt.Errorf("intent_embed: anchor %d unsupported intent %q", i, raw[i].Intent)
		}
		if strings.TrimSpace(raw[i].Text) == "" {
			return nil, fmt.Errorf("intent_embed: anchor %d empty text", i)
		}
	}
	return raw, nil
}

func isEmbeddableIntent(intent Intent) bool {
	for _, candidate := range embeddableIntents {
		if candidate == intent {
			return true
		}
	}
	return false
}

func buildPrototypes(ctx context.Context, emb Embedder, anchors []Anchor) (map[string]map[Intent][]float32, error) {
	if emb == nil {
		return nil, ErrEmbedDisabled
	}
	if len(anchors) == 0 {
		return nil, errors.New("intent_embed: no anchors")
	}
	texts := make([]string, len(anchors))
	for i, a := range anchors {
		texts[i] = a.Text
	}
	res, err := emb.Embed(ctx, texts)
	if err != nil {
		return nil, err
	}
	if len(res.Vectors) != len(anchors) {
		return nil, fmt.Errorf("intent_embed: got %d vectors for %d anchors", len(res.Vectors), len(anchors))
	}

	sums := make(map[string]map[Intent][]float32)
	counts := make(map[string]map[Intent]int)
	for i, a := range anchors {
		v := res.Vectors[i]
		if len(v) == 0 {
			return nil, fmt.Errorf("intent_embed: empty vector for anchor %d", i)
		}
		if sums[a.Lang] == nil {
			sums[a.Lang] = make(map[Intent][]float32)
			counts[a.Lang] = make(map[Intent]int)
		}
		intent := Intent(a.Intent)
		if sums[a.Lang][intent] == nil {
			sums[a.Lang][intent] = make([]float32, len(v))
		}
		if len(sums[a.Lang][intent]) != len(v) {
			return nil, fmt.Errorf("intent_embed: inconsistent vector dim for anchor %d", i)
		}
		for j := range v {
			sums[a.Lang][intent][j] += v[j]
		}
		counts[a.Lang][intent]++
	}

	out := make(map[string]map[Intent][]float32, 3)
	for _, lang := range []string{"en", "es"} {
		if sums[lang] == nil {
			return nil, fmt.Errorf("intent_embed: missing anchors for lang %q", lang)
		}
		out[lang] = make(map[Intent][]float32, len(embeddableIntents))
		for _, intent := range embeddableIntents {
			sum := sums[lang][intent]
			n := counts[lang][intent]
			if n == 0 || len(sum) == 0 {
				return nil, fmt.Errorf("intent_embed: missing anchors for %s/%s", lang, intent)
			}
			proto := make([]float32, len(sum))
			for j := range sum {
				proto[j] = sum[j] / float32(n)
			}
			out[lang][intent] = normalizeVec(proto)
		}
	}

	// "any" merges both language prototypes so a missing/unknown lang hint
	// still has a candidate set.
	any := make(map[Intent][]float32, len(embeddableIntents))
	for _, intent := range embeddableIntents {
		en := out["en"][intent]
		es := out["es"][intent]
		if len(en) != len(es) {
			return nil, errors.New("intent_embed: prototype dimension mismatch across langs")
		}
		merged := make([]float32, len(en))
		for j := range en {
			merged[j] = (en[j] + es[j]) / 2
		}
		any[intent] = normalizeVec(merged)
	}
	out["any"] = any
	return out, nil
}

func normalizeVec(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 {
		return v
	}
	inv := float32(1 / math.Sqrt(sum))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x * inv
	}
	return out
}

func cosine(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		av, bv := float64(a[i]), float64(b[i])
		dot += av * bv
		na += av * av
		nb += bv * bv
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

type EmbedClassifierConfig struct {
	Embedder   Embedder
	Anchors    []Anchor
	Threshold  float64
	KillSwitch bool
	Metrics    *IntentEmbedMetrics
}

type EmbedClassifier struct {
	embedder   Embedder
	prototypes map[string]map[Intent][]float32
	threshold  float64
	killSwitch bool
	metrics    *IntentEmbedMetrics
}

func NewEmbedClassifier(ctx context.Context, cfg EmbedClassifierConfig) (*EmbedClassifier, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if cfg.Threshold <= 0 {
		cfg.Threshold = DefaultIntentEmbedThreshold
	}
	protos, err := buildPrototypes(ctx, cfg.Embedder, cfg.Anchors)
	if err != nil {
		return nil, err
	}
	return &EmbedClassifier{
		embedder:   cfg.Embedder,
		prototypes: protos,
		threshold:  cfg.Threshold,
		killSwitch: cfg.KillSwitch,
		metrics:    cfg.Metrics,
	}, nil
}

func (c *EmbedClassifier) Enabled() bool {
	return c != nil && c.embedder != nil && len(c.prototypes) > 0 && !c.killSwitch
}

func (c *EmbedClassifier) Threshold() float64 {
	if c == nil || c.threshold <= 0 {
		return DefaultIntentEmbedThreshold
	}
	return c.threshold
}

// Score returns the best prototype intent and its cosine similarity without
// applying the threshold. It is used by Classify and by the offline eval.
func (c *EmbedClassifier) Score(ctx context.Context, text, lang string) (Intent, float64, error) {
	if c == nil || c.embedder == nil || len(c.prototypes) == 0 {
		return "", 0, ErrEmbedDisabled
	}
	if strings.TrimSpace(text) == "" {
		return "", 0, errors.New("intent_embed: empty text")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	res, err := c.embedder.Embed(ctx, []string{text})
	if err != nil {
		return "", 0, err
	}
	if len(res.Vectors) != 1 || len(res.Vectors[0]) == 0 {
		return "", 0, errors.New("intent_embed: invalid embedding response")
	}
	candidates := c.prototypes[lang]
	if candidates == nil {
		candidates = c.prototypes["any"]
	}
	if len(candidates) == 0 {
		return "", 0, ErrEmbedDisabled
	}
	bestIntent := Intent("")
	bestScore := -2.0
	for _, intent := range embeddableIntents {
		proto := candidates[intent]
		if len(proto) == 0 {
			continue
		}
		score := cosine(res.Vectors[0], proto)
		if score > bestScore {
			bestScore = score
			bestIntent = intent
		}
	}
	if bestIntent == "" {
		return "", 0, ErrEmbedDisabled
	}
	return bestIntent, bestScore, nil
}

func (c *EmbedClassifier) Classify(ctx context.Context, text, lang string) (Intent, float64, bool) {
	if !c.Enabled() || strings.TrimSpace(text) == "" {
		return "", 0, false
	}
	start := time.Now()
	intent, score, err := c.Score(ctx, text, lang)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		reason := embedFallbackReason(err)
		c.recordFallback(reason)
		log.Printf("intent_embed: fallback reason=%s lang=%s latency_ms=%d", reason, lang, elapsed)
		return "", 0, false
	}
	if c.metrics != nil {
		c.metrics.Confidence.Observe(score)
	}
	if score < c.Threshold() {
		c.recordFallback("below_threshold")
		log.Printf("intent_embed: fallback reason=below_threshold lang=%s confidence=%.3f latency_ms=%d", lang, score, elapsed)
		return intent, score, false
	}
	if c.metrics != nil {
		c.metrics.Requests.WithLabelValues("ok").Inc()
	}
	return intent, score, true
}

func (c *EmbedClassifier) recordFallback(reason string) {
	if c.metrics == nil {
		return
	}
	c.metrics.Fallback.WithLabelValues(reason).Inc()
	c.metrics.Requests.WithLabelValues(reason).Inc()
}

func embedFallbackReason(err error) string {
	switch {
	case errors.Is(err, ErrEmbedCapExceeded):
		return "cap_exceeded"
	case errors.Is(err, ErrEmbedKillSwitch):
		return "kill_switch"
	case errors.Is(err, ErrEmbedDisabled):
		return "disabled"
	default:
		return "error"
	}
}

type EmbedGuardConfig struct {
	Next         Embedder
	Store        CapStore
	LimitUSD     float64
	PricePerMTok float64
	KillSwitch   bool
	Metrics      *IntentEmbedMetrics
}

type EmbedGuard struct {
	next         Embedder
	store        CapStore
	limitUSD     float64
	pricePerMTok float64
	now          func() time.Time
	kill         atomic.Bool
	metrics      *IntentEmbedMetrics
}

func NewEmbedGuard(cfg EmbedGuardConfig) *EmbedGuard {
	g := &EmbedGuard{
		next:         cfg.Next,
		store:        cfg.Store,
		limitUSD:     cfg.LimitUSD,
		pricePerMTok: cfg.PricePerMTok,
		now:          time.Now,
		metrics:      cfg.Metrics,
	}
	g.kill.Store(cfg.KillSwitch)
	return g
}

func (g *EmbedGuard) SetKillSwitch(v bool) {
	if g != nil {
		g.kill.Store(v)
	}
}

func (g *EmbedGuard) Embed(ctx context.Context, texts []string) (EmbedResult, error) {
	if g == nil || g.next == nil || g.store == nil || g.limitUSD <= 0 || g.pricePerMTok <= 0 {
		return EmbedResult{}, ErrEmbedDisabled
	}
	if g.kill.Load() {
		return EmbedResult{}, ErrEmbedKillSwitch
	}
	if ctx == nil {
		ctx = context.Background()
	}
	month := g.now().UTC().Format("2006-01")
	estTokens := 0
	for _, t := range texts {
		estTokens += len(t)/3 + 2
	}
	reserved := float64(estTokens) * g.pricePerMTok / 1_000_000
	ok, err := g.store.Reserve(ctx, month, reserved, g.limitUSD)
	if err != nil {
		return EmbedResult{}, err
	}
	if !ok {
		if g.metrics != nil {
			g.metrics.CapExceeded.Inc()
		}
		log.Printf("intent_embed: monthly cap reached month=%s limit=%.2f", month, g.limitUSD)
		return EmbedResult{}, ErrEmbedCapExceeded
	}

	start := g.now()
	res, err := g.next.Embed(ctx, texts)
	if g.metrics != nil {
		g.metrics.Latency.Observe(float64(g.now().Sub(start).Milliseconds()))
	}
	if err != nil {
		g.adjust(month, -reserved)
		return EmbedResult{}, err
	}
	if res.PromptTokens > 0 {
		actual := float64(res.PromptTokens) * g.pricePerMTok / 1_000_000
		if delta := actual - reserved; delta != 0 {
			g.adjust(month, delta)
		}
		if g.metrics != nil {
			g.metrics.Tokens.Add(float64(res.PromptTokens))
		}
	}
	return res, nil
}

func (g *EmbedGuard) adjust(month string, delta float64) {
	if delta == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := g.store.Adjust(ctx, month, delta); err != nil {
		log.Printf("intent_embed: ledger adjust failed month=%s delta=%.6f: %v", month, delta, err)
	}
}
