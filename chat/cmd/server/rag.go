package main

import (
	"log"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/bot"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/config"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/llm"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/rag"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/repository"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/socket"
)

// wireRAG enables the RAG-first pipeline only when config says so (key, model,
// both prices and a positive monthly cap) and the corpus loads. Any failure
// leaves the hub on the rules engine.
func wireRAG(cfg *config.Config, repo *repository.Repo, hub *socket.Hub) aiRuntime {
	topK := cfg.RAGTopK
	if topK <= 0 {
		topK = 4
	}
	status := aiRuntime{RAGTopK: topK}
	if !cfg.LLMEnabled() {
		log.Printf("rag: disabled (set LLM_API_KEY, LLM_MODEL, LLM_PRICE_* and LLM_MONTHLY_CAP_USD to enable)")
		return status
	}

	metrics, err := llm.RegisterMetrics(prometheus.DefaultRegisterer)
	if err != nil {
		log.Printf("metrics: register llm: %v", err)
	}

	corpus, err := rag.LoadCorpus(cfg.RAGCorpusPaths)
	if err != nil {
		log.Printf("rag: disabled (%v); bot runs on rules", err)
		return status
	}

	adapter := llm.NewOpenAI(llm.OpenAIConfig{
		BaseURL:   cfg.LLMBaseURL,
		APIKey:    cfg.LLMAPIKey,
		Model:     cfg.LLMModel,
		Timeout:   cfg.LLMTimeout(),
		MaxTokens: cfg.LLMMaxTokens,
	})
	guard := llm.NewGuard(
		adapter,
		llm.NewMongoStore(repo.Collection("llm_usage")),
		cfg.LLMMonthlyCapUSD,
		cfg.LLMPriceInPerMTok,
		cfg.LLMPriceOutPerMTok,
		metrics,
	)

	hub.SetAssistant(&bot.Assistant{
		RAG: &rag.Answerer{
			Index:     rag.NewIndex(corpus),
			LLM:       guard,
			TopK:      topK,
			MaxTokens: cfg.LLMMaxTokens,
			Timeout:   cfg.LLMTimeout(),
		},
	})
	status.RAGEnabled = true
	status.RAGChunks = corpus.Len()
	status.RAGTopK = topK
	log.Printf("rag: enabled chunks=%d topk=%d capUSD=%.2f", corpus.Len(), topK, cfg.LLMMonthlyCapUSD)
	return status
}
