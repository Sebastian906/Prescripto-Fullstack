package config

import (
	"testing"
	"time"
)

func TestIntentEmbedDisabledByDefault(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	for _, k := range []string{
		"CHAT_INTENT_EMBED_ENABLED", "CHAT_INTENT_KILL_SWITCH", "CHAT_INTENT_EMBED_API_KEY",
		"CHAT_INTENT_EMBED_BASE_URL", "CHAT_INTENT_EMBED_MODEL", "CHAT_INTENT_EMBED_TIMEOUT_MS",
		"CHAT_INTENT_EMBED_MONTHLY_CAP_USD", "CHAT_INTENT_EMBED_PRICE_PER_MTOK", "CHAT_INTENT_EMBED_THRESHOLD",
	} {
		t.Setenv(k, "")
	}
	cfg := Load()
	if cfg.IntentEmbedEnabled() {
		t.Fatal("intent embeddings must be disabled by default")
	}
	if cfg.IntentEmbedTimeout() != 800*time.Millisecond {
		t.Fatalf("IntentEmbedTimeout = %s, want 800ms", cfg.IntentEmbedTimeout())
	}
	if cfg.IntentEmbedThreshold != 0.695 {
		t.Fatalf("IntentEmbedThreshold = %v, want 0.695", cfg.IntentEmbedThreshold)
	}
}

func TestIntentEmbedEnabledRequiresAllInputs(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	t.Setenv("CHAT_INTENT_EMBED_ENABLED", "true")
	t.Setenv("CHAT_INTENT_KILL_SWITCH", "false")
	t.Setenv("CHAT_INTENT_EMBED_API_KEY", "k")
	t.Setenv("CHAT_INTENT_EMBED_MONTHLY_CAP_USD", "0.50")
	t.Setenv("CHAT_INTENT_EMBED_PRICE_PER_MTOK", "0.02")
	cfg := Load()
	if !cfg.IntentEmbedEnabled() {
		t.Fatal("intent embeddings should be enabled with flag, key, cap and price")
	}
}

func TestIntentEmbedKillSwitchDisables(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	t.Setenv("CHAT_INTENT_EMBED_ENABLED", "true")
	t.Setenv("CHAT_INTENT_KILL_SWITCH", "true")
	t.Setenv("CHAT_INTENT_EMBED_API_KEY", "k")
	t.Setenv("CHAT_INTENT_EMBED_MONTHLY_CAP_USD", "0.50")
	t.Setenv("CHAT_INTENT_EMBED_PRICE_PER_MTOK", "0.02")
	if Load().IntentEmbedEnabled() {
		t.Fatal("kill switch must disable intent embeddings")
	}
}

func TestLoadOptionalDoesNotRequireJWT(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	t.Setenv("JWT_SECRET_CURRENT", "")
	if cfg := LoadOptional(); cfg == nil {
		t.Fatal("LoadOptional returned nil")
	}
}
