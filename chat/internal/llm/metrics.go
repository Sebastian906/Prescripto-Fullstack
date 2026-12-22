package llm

import (
	"errors"

	"github.com/prometheus/client_golang/prometheus"
)

type Metrics struct {
	Requests    *prometheus.CounterVec
	Tokens      *prometheus.CounterVec
	Latency     prometheus.Histogram
	CapExceeded prometheus.Counter
}

// RegisterMetrics registers on reg, tolerating a second call (returns the
// already-registered collectors instead of failing).
func RegisterMetrics(reg prometheus.Registerer) (*Metrics, error) {
	if reg == nil {
		reg = prometheus.DefaultRegisterer
	}
	m := &Metrics{
		Requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "chat_llm_requests_total",
			Help: "LLM calls by outcome (ok|error|cap_exceeded).",
		}, []string{"outcome"}),
		Tokens: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "chat_llm_tokens_total",
			Help: "LLM tokens by type (prompt|completion).",
		}, []string{"type"}),
		Latency: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "chat_llm_latency_ms",
			Help:    "LLM call latency in milliseconds.",
			Buckets: []float64{100, 250, 500, 1000, 2000, 3000, 5000},
		}),
		CapExceeded: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "chat_llm_cap_exceeded_total",
			Help: "Requests blocked because the monthly cap was reached.",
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
	if err := reg.Register(m.Tokens); err != nil {
		var are prometheus.AlreadyRegisteredError
		if !errors.As(err, &are) {
			return nil, err
		}
		cv, ok := are.ExistingCollector.(*prometheus.CounterVec)
		if !ok {
			return nil, err
		}
		m.Tokens = cv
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
	return m, nil
}