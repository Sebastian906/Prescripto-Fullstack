package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type stubAdapter struct {
	resp  Response
	err   error
	calls int
}

func (s *stubAdapter) Complete(context.Context, Request) (Response, error) {
	s.calls++
	return s.resp, s.err
}

func TestOpenAIReturnsTypedHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "2")
		http.Error(w, "prompt echo: secret", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	o := NewOpenAI(OpenAIConfig{BaseURL: srv.URL, APIKey: "k", Model: "m", Timeout: time.Second})
	_, err := o.Complete(context.Background(), Request{User: "hola"})
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) {
		t.Fatalf("err = %v, want *HTTPError", err)
	}
	if httpErr.StatusCode != http.StatusTooManyRequests || httpErr.RetryAfter != 2*time.Second {
		t.Fatalf("httpErr = %+v", httpErr)
	}
	if !IsRetryable(err) {
		t.Fatal("429 must be retryable")
	}
	if RetryAfter(err) != 2*time.Second {
		t.Fatalf("RetryAfter = %v", RetryAfter(err))
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("error leaked body: %v", err)
	}
}

func TestIsRetryableOnlyForTransientStatuses(t *testing.T) {
	cases := []struct {
		status int
		want   bool
	}{
		{http.StatusUnauthorized, false},
		{http.StatusBadRequest, false},
		{http.StatusTooManyRequests, true},
		{http.StatusInternalServerError, true},
		{http.StatusBadGateway, true},
	}
	for _, c := range cases {
		if got := IsRetryable(&HTTPError{StatusCode: c.status}); got != c.want {
			t.Errorf("status %d retryable = %v, want %v", c.status, got, c.want)
		}
	}
	if IsRetryable(errors.New("network")) {
		t.Fatal("plain errors are not retryable")
	}
}

func TestGuardBlocksOverCapWithoutCallingAdapter(t *testing.T) {
	adapter := &stubAdapter{resp: Response{Text: "ok", PromptTokens: 10, CompletionTokens: 5}}
	guard := NewGuard(adapter, NewMemoryStore(), 0.000001, 1, 1, nil)
	if _, err := guard.Complete(context.Background(), Request{System: "s", User: "u", MaxTokens: 100}); !errors.Is(err, ErrCapExceeded) {
		t.Fatalf("err = %v, want ErrCapExceeded", err)
	}
	if adapter.calls != 0 {
		t.Fatalf("adapter called %d times, want 0", adapter.calls)
	}
}

func TestGuardStopsAtCapAfterRepeatedCalls(t *testing.T) {
	// estIn for "hi" is len("hi")/3 + len("hi")/3 + 2 = 2; reserved = 2+5 tokens.
	perCall := float64(2+5) / 1_000_000
	adapter := &stubAdapter{resp: Response{Text: "ok", PromptTokens: 2, CompletionTokens: 5}}
	guard := NewGuard(adapter, NewMemoryStore(), perCall*2+perCall/2, 1, 1, nil)
	for i := 0; i < 2; i++ {
		if _, err := guard.Complete(context.Background(), Request{User: "hi", MaxTokens: 5}); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if _, err := guard.Complete(context.Background(), Request{User: "hi", MaxTokens: 5}); !errors.Is(err, ErrCapExceeded) {
		t.Fatalf("third call err = %v, want ErrCapExceeded", err)
	}
	if adapter.calls != 2 {
		t.Fatalf("adapter calls = %d, want 2", adapter.calls)
	}
}

func TestGuardReleasesReservationOnError(t *testing.T) {
	store := NewMemoryStore()
	adapter := &stubAdapter{err: errors.New("boom")}
	guard := NewGuard(adapter, store, 1.0, 1, 1, nil)
	if _, err := guard.Complete(context.Background(), Request{User: "hi", MaxTokens: 50}); err == nil {
		t.Fatal("want error")
	}
	month := time.Now().UTC().Format("2006-01")
	store.mu.Lock()
	spent := store.used[month]
	store.mu.Unlock()
	if spent != 0 {
		t.Fatalf("spent = %v after failed call, want 0", spent)
	}
}

func TestGuardDisabledWithoutCap(t *testing.T) {
	guard := NewGuard(&stubAdapter{}, NewMemoryStore(), 0, 1, 1, nil)
	if _, err := guard.Complete(context.Background(), Request{User: "hi"}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("err = %v, want ErrDisabled", err)
	}
}

func TestOpenAICompleteParsesUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("auth header missing")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":" Responde [user_manual §1] "}}],"usage":{"prompt_tokens":120,"completion_tokens":8}}`))
	}))
	defer srv.Close()

	o := NewOpenAI(OpenAIConfig{BaseURL: srv.URL + "/v1", APIKey: "test-key", Model: "m", Timeout: time.Second, MaxTokens: 64})
	resp, err := o.Complete(context.Background(), Request{System: "s", User: "u", MaxTokens: 999})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if resp.Text != "Responde [user_manual §1]" {
		t.Fatalf("text = %q", resp.Text)
	}
	if resp.PromptTokens != 120 || resp.CompletionTokens != 8 {
		t.Fatalf("usage = %d/%d", resp.PromptTokens, resp.CompletionTokens)
	}
}

func TestOpenAICapsMaxTokensAtConfig(t *testing.T) {
	var got openAIRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()
	o := NewOpenAI(OpenAIConfig{BaseURL: srv.URL, APIKey: "k", Model: "m", Timeout: time.Second, MaxTokens: 32})
	if _, err := o.Complete(context.Background(), Request{User: "u", MaxTokens: 9999}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if got.MaxTokens != 32 {
		t.Fatalf("max_tokens = %d, want 32", got.MaxTokens)
	}
}

func TestOpenAIErrorsNeverLeakBody(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer slow.Close()
	o := NewOpenAI(OpenAIConfig{BaseURL: slow.URL, APIKey: "k", Model: "m", Timeout: 20 * time.Millisecond})
	if _, err := o.Complete(context.Background(), Request{User: "u"}); err == nil {
		t.Fatal("want timeout error")
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "secret prompt echo", http.StatusInternalServerError)
	}))
	defer failing.Close()
	o = NewOpenAI(OpenAIConfig{BaseURL: failing.URL, APIKey: "k", Model: "m", Timeout: time.Second})
	_, err := o.Complete(context.Background(), Request{User: "u"})
	if err == nil {
		t.Fatal("want status error")
	}
	if strings.Contains(err.Error(), "secret prompt echo") {
		t.Fatalf("error leaked response body: %v", err)
	}
}

func TestOpenAIDisabledWithoutKey(t *testing.T) {
	o := NewOpenAI(OpenAIConfig{BaseURL: "http://127.0.0.1:1", Model: "m"})
	if _, err := o.Complete(context.Background(), Request{User: "u"}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("err = %v, want ErrDisabled", err)
	}
}

func TestRegisterMetricsIsIdempotent(t *testing.T) {
	reg := prometheus.NewRegistry()
	a, err := RegisterMetrics(reg)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	b, err := RegisterMetrics(reg)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if a.Requests != b.Requests || a.Tokens != b.Tokens || a.Latency != b.Latency || a.CapExceeded != b.CapExceeded {
		t.Fatal("second registration must return the existing collectors")
	}
}
