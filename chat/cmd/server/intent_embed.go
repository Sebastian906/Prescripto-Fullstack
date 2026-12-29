package main

import (
	"context"
	"log"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/bot"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/config"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/llm"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/repository"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/socket"
)

// wireIntentEmbed enables the embedding-first intent classifier only when the
// feature flag, key, cap and price are configured and prototype loading works.
// Any failure leaves the hub on the keyword-only rules engine.
func wireIntentEmbed(cfg *config.Config, repo *repository.Repo, hub *socket.Hub) bool {
	metrics, err := bot.RegisterIntentEmbedMetrics(prometheus.DefaultRegisterer)
	if err != nil {
		log.Printf("metrics: register intent embed: %v", err)
	}
	if !cfg.IntentEmbedEnabled() {
		if metrics != nil {
			metrics.Enabled.Set(0)
		}
		if cfg.IntentEmbedKillSwitch {
			log.Printf("intent_embed: disabled (kill switch)")
		} else {
			log.Printf("intent_embed: disabled (keyword-only; set CHAT_INTENT_EMBED_ENABLED, key, cap and price)")
		}
		return false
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
		Store:        llm.NewMongoStore(repo.Collection("intent_embed_usage")),
		LimitUSD:     cfg.IntentEmbedMonthlyCapUSD,
		PricePerMTok: cfg.IntentEmbedPricePerMTok,
		KillSwitch:   cfg.IntentEmbedKillSwitch,
		Metrics:      metrics,
	})

	anchors, err := bot.DefaultAnchors()
	if err != nil {
		log.Printf("intent_embed: disabled (%v)", err)
		if metrics != nil {
			metrics.Enabled.Set(0)
		}
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	classifier, err := bot.NewEmbedClassifier(ctx, bot.EmbedClassifierConfig{
		Embedder:   guard,
		Anchors:    anchors,
		Threshold:  cfg.IntentEmbedThreshold,
		KillSwitch: cfg.IntentEmbedKillSwitch,
		Metrics:    metrics,
	})
	if err != nil {
		log.Printf("intent_embed: disabled (prototype build failed: %v)", err)
		if metrics != nil {
			metrics.Enabled.Set(0)
		}
		return false
	}
	hub.SetEmbedClassifier(classifier)
	if metrics != nil {
		metrics.Enabled.Set(1)
	}
	log.Printf("intent_embed: enabled model=%s threshold=%.2f capUSD=%.2f", cfg.IntentEmbedModel, classifier.Threshold(), cfg.IntentEmbedMonthlyCapUSD)
	return true
}
