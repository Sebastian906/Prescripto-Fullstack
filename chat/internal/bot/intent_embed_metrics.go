package bot

import (
	"errors"

	"github.com/prometheus/client_golang/prometheus"
)

type IntentEmbedMetrics struct {
	Requests    *prometheus.CounterVec
	Fallback    *prometheus.CounterVec
	Confidence  prometheus.Histogram
	Latency     prometheus.Histogram
	Tokens      prometheus.Counter
	CapExceeded prometheus.Counter
	Enabled     prometheus.Gauge
}

func RegisterIntentEmbedMetrics(reg prometheus.Registerer) (*IntentEmbedMetrics, error) {
	if reg == nil {
		reg = prometheus.DefaultRegisterer
	}
	m := &IntentEmbedMetrics{
		Requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "chat_intent_embed_requests_total",
			Help: "Intent embedding classifications by outcome (ok|below_threshold|error|cap_exceeded|kill_switch|disabled).",
		}, []string{"outcome"}),
		Fallback: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "chat_intent_fallback_total",
			Help: "Messages that fell back to the keyword rules path by reason.",
		}, []string{"reason"}),
		Confidence: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "chat_intent_confidence",
			Help:    "Best cosine similarity to an intent prototype.",
			Buckets: []float64{0.1, 0.2, 0.3, 0.4, 0.45, 0.5, 0.55, 0.6, 0.7, 0.8, 0.9},
		}),
		Latency: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "chat_intent_embed_latency_ms",
			Help:    "Embeddings provider call latency in milliseconds.",
			Buckets: []float64{25, 50, 100, 150, 250, 400, 600, 800, 1200},
		}),
		Tokens: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "chat_intent_embed_tokens_total",
			Help: "Prompt tokens reported by the embeddings provider.",
		}),
		CapExceeded: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "chat_intent_embed_cap_exceeded_total",
			Help: "Embeddings calls blocked because the monthly cap was reached.",
		}),
		Enabled: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "chat_intent_embed_enabled",
			Help: "1 when the embedding-first intent classifier is active, 0 otherwise.",
		}),
	}

	if err := reg.Register(m.Requests); err != nil {
		var are prometheus.AlreadyRegisteredError
		if !errors.As(err, &are) {
			return nil, err
		}
		cv, ok := are.ExistingCollector.(*prometheus.CounterVec)
		if !ok {
			return nil, err
		}
		m.Requests = cv
	}
	if err := reg.Register(m.Fallback); err != nil {
		var are prometheus.AlreadyRegisteredError
		if !errors.As(err, &are) {
			return nil, err
		}
		cv, ok := are.ExistingCollector.(*prometheus.CounterVec)
		if !ok {
			return nil, err
		}
		m.Fallback = cv
	}
	if err := reg.Register(m.Confidence); err != nil {
		var are prometheus.AlreadyRegisteredError
		if !errors.As(err, &are) {
			return nil, err
		}
		h, ok := are.ExistingCollector.(prometheus.Histogram)
		if !ok {
			return nil, err
		}
		m.Confidence = h
	}
	if err := reg.Register(m.Latency); err != nil {
		var are prometheus.AlreadyRegisteredError
		if !errors.As(err, &are) {
			return nil, err
		}
		h, ok := are.ExistingCollector.(prometheus.Histogram)
		if !ok {
			return nil, err
		}
		m.Latency = h
	}
	if err := reg.Register(m.Tokens); err != nil {
		var are prometheus.AlreadyRegisteredError
		if !errors.As(err, &are) {
			return nil, err
		}
		c, ok := are.ExistingCollector.(prometheus.Counter)
		if !ok {
			return nil, err
		}
		m.Tokens = c
	}
	if err := reg.Register(m.CapExceeded); err != nil {
		var are prometheus.AlreadyRegisteredError
		if !errors.As(err, &are) {
			return nil, err
		}
		c, ok := are.ExistingCollector.(prometheus.Counter)
		if !ok {
			return nil, err
		}
		m.CapExceeded = c
	}
	if err := reg.Register(m.Enabled); err != nil {
		var are prometheus.AlreadyRegisteredError
		if !errors.As(err, &are) {
			return nil, err
		}
		g, ok := are.ExistingCollector.(prometheus.Gauge)
		if !ok {
			return nil, err
		}
		m.Enabled = g
	}
	return m, nil
}
