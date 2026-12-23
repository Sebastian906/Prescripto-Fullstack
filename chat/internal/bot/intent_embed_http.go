package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type HTTPEmbedderConfig struct {
	BaseURL    string
	APIKey     string
	Model      string
	Dimensions int
	Timeout    time.Duration
}

type HTTPEmbedder struct {
	baseURL    string
	apiKey     string
	model      string
	dimensions int
	client     *http.Client
}

func NewHTTPEmbedder(cfg HTTPEmbedderConfig) *HTTPEmbedder {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 800 * time.Millisecond
	}
	return &HTTPEmbedder{
		baseURL:    strings.TrimRight(cfg.BaseURL, "/"),
		apiKey:     cfg.APIKey,
		model:      cfg.Model,
		dimensions: cfg.Dimensions,
		client:     &http.Client{Timeout: cfg.Timeout},
	}
}

type embedRequest struct {
	Model      string   `json:"model"`
	Input      []string `json:"input"`
	Dimensions int      `json:"dimensions,omitempty"`
}

type embedResponse struct {
	Data []struct {
		Embedding []float32 `json:"embedding"`
		Index     int       `json:"index"`
	} `json:"data"`
	Usage *struct {
		PromptTokens int `json:"prompt_tokens"`
		TotalTokens  int `json:"total_tokens"`
	} `json:"usage"`
}

func (h *HTTPEmbedder) Embed(ctx context.Context, texts []string) (EmbedResult, error) {
	if h == nil || h.baseURL == "" || h.model == "" {
		return EmbedResult{}, ErrEmbedDisabled
	}
	if len(texts) == 0 {
		return EmbedResult{Vectors: [][]float32{}}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	body, err := json.Marshal(embedRequest{Model: h.model, Input: texts, Dimensions: h.dimensions})
	if err != nil {
		return EmbedResult{}, fmt.Errorf("intent_embed: encode: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.baseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return EmbedResult{}, errors.New("intent_embed: build request")
	}
	req.Header.Set("Content-Type", "application/json")
	if h.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+h.apiKey)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return EmbedResult{}, errors.New("intent_embed: request: " + transportErrorKind(err))
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return EmbedResult{}, fmt.Errorf("intent_embed: read: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// Never echo the provider body: it may contain request text.
		return EmbedResult{}, fmt.Errorf("intent_embed: status %d", resp.StatusCode)
	}
	var out embedResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return EmbedResult{}, fmt.Errorf("intent_embed: decode: %w", err)
	}
	vectors := make([][]float32, len(texts))
	for _, d := range out.Data {
		if d.Index < 0 || d.Index >= len(vectors) {
			return EmbedResult{}, fmt.Errorf("intent_embed: invalid index %d", d.Index)
		}
		if len(d.Embedding) == 0 {
			return EmbedResult{}, errors.New("intent_embed: empty embedding")
		}
		vectors[d.Index] = d.Embedding
	}
	for i, v := range vectors {
		if len(v) == 0 {
			return EmbedResult{}, fmt.Errorf("intent_embed: missing embedding %d", i)
		}
	}
	tokens := 0
	if out.Usage != nil {
		tokens = out.Usage.PromptTokens
		if tokens <= 0 {
			tokens = out.Usage.TotalTokens
		}
	}
	return EmbedResult{Vectors: vectors, PromptTokens: tokens}, nil
}

// transportErrorKind drops url.Error, which includes the full endpoint URL
// (and any query token) in its message.
func transportErrorKind(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "transport error"
	}
}
