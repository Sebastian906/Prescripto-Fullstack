package llm

import (
	"context"
	"log"
	"sync"
	"time"
)

// Store keeps the monthly spend. Reserve must be atomic and must refuse the
// reservation when it would exceed limit.
type Store interface {
	Reserve(ctx context.Context, month string, usd, limit float64) (ok bool, err error)
	Adjust(ctx context.Context, month string, delta float64) error
}

// MemoryStore is for CLI tools and tests. It is NOT the service store.
type MemoryStore struct {
	mu   sync.Mutex
	used map[string]float64
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{used: make(map[string]float64)}
}

func (m *MemoryStore) Reserve(_ context.Context, month string, usd, limit float64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.used[month]+usd > limit {
		return false, nil
	}
	m.used[month] += usd
	return true, nil
}

func (m *MemoryStore) Adjust(_ context.Context, month string, delta float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.used[month] += delta
	if m.used[month] < 0 {
		m.used[month] = 0
	}
	return nil
}

// Guard reserves worst-case cost before every call, reconciles with the real
// usage afterwards and releases the reservation when the call fails.
type Guard struct {
	adapter  Adapter
	store    Store
	limitUSD float64
	priceIn  float64 // USD per 1M prompt tokens
	priceOut float64 // USD per 1M completion tokens
	now      func() time.Time
	metrics  *Metrics
}

func NewGuard(a Adapter, s Store, limitUSD, priceIn, priceOut float64, m *Metrics) *Guard {
	return &Guard{
		adapter:  a,
		store:    s,
		limitUSD: limitUSD,
		priceIn:  priceIn,
		priceOut: priceOut,
		now:      time.Now,
		metrics:  m,
	}
}

func (g *Guard) Complete(ctx context.Context, req Request) (Response, error) {
	if g == nil || g.adapter == nil || g.store == nil || g.limitUSD <= 0 {
		return Response{}, ErrDisabled
	}

	month := g.now().UTC().Format("2006-01")
	maxTok := req.MaxTokens
	if maxTok <= 0 {
		maxTok = 256
	}

	// ponytail: bytes/3 over-estimates tokens on purpose. The reservation is
	// reconciled with the real usage after the call, so the cap holds even if
	// the estimate is off.
	estIn := len(req.System)/3 + len(req.User)/3 + 2
	reserved := g.cost(estIn, maxTok)

	ok, err := g.store.Reserve(ctx, month, reserved, g.limitUSD)
	if err != nil {
		return Response{}, err
	}
	if !ok {
		if g.metrics != nil {
			g.metrics.CapExceeded.Inc()
			g.metrics.Requests.WithLabelValues("cap_exceeded").Inc()
		}
		// No content in logs: this is the alertable signal when the cap blocks.
		log.Printf("llm: monthly cap reached month=%s limit=%.2f", month, g.limitUSD)
		return Response{}, ErrCapExceeded
	}

	start := g.now()
	resp, err := g.adapter.Complete(ctx, req)
	if g.metrics != nil {
		g.metrics.Latency.Observe(float64(g.now().Sub(start).Milliseconds()))
	}
	if err != nil {
		// Never paid for a failed call: release the reservation.
		g.adjust(month, -reserved)
		if g.metrics != nil {
			g.metrics.Requests.WithLabelValues("error").Inc()
		}
		return Response{}, err
	}

	if resp.PromptTokens == usageUnavailable || resp.CompletionTokens == usageUnavailable ||
		resp.PromptTokens < 0 || resp.CompletionTokens < 0 {
		// Provider omitted usage: keep the worst-case reservation rather than
		// pretending the call was free.
		log.Printf("llm: provider omitted usage month=%s; reservation kept", month)
	} else {
		actual := g.cost(resp.PromptTokens, resp.CompletionTokens)
		if delta := actual - reserved; delta != 0 {
			g.adjust(month, delta)
		}
		if g.metrics != nil {
			g.metrics.Tokens.WithLabelValues("prompt").Add(float64(resp.PromptTokens))
			g.metrics.Tokens.WithLabelValues("completion").Add(float64(resp.CompletionTokens))
		}
	}
	if g.metrics != nil {
		g.metrics.Requests.WithLabelValues("ok").Inc()
	}
	return resp, nil
}

// adjust settles a ledger change on a bounded context independent from the
// generation context, which may already be expired when the provider returns.
func (g *Guard) adjust(month string, delta float64) {
	if delta == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := g.store.Adjust(ctx, month, delta); err != nil {
		log.Printf("llm: ledger adjust failed month=%s delta=%.6f: %v", month, delta, err)
	}
}

func (g *Guard) cost(in, out int) float64 {
	return (float64(in)*g.priceIn + float64(out)*g.priceOut) / 1_000_000
}
