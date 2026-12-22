package config

import "testing"

func TestLLMDisabledByDefault(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	for _, k := range []string{
		"LLM_API_KEY", "LLM_MODEL", "LLM_MONTHLY_CAP_USD",
		"LLM_PRICE_IN_PER_MTOK", "LLM_PRICE_OUT_PER_MTOK",
	} {
		t.Setenv(k, "")
	}
	cfg := Load()
	if cfg.LLMEnabled() {
		t.Fatal("LLM must be disabled without key, model, prices and cap")
	}
	if cfg.LLMTimeout() <= 0 {
		t.Fatal("LLMTimeout must have a safe default")
	}
	if len(cfg.RAGCorpusPaths) == 0 {
		t.Fatal("RAGCorpusPaths must default to the user manual")
	}
}

func TestLLMEnabledRequiresAllInputs(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	t.Setenv("LLM_API_KEY", "k")
	t.Setenv("LLM_MODEL", "m")
	t.Setenv("LLM_MONTHLY_CAP_USD", "5")
	t.Setenv("LLM_PRICE_IN_PER_MTOK", "0.15")
	t.Setenv("LLM_PRICE_OUT_PER_MTOK", "0.60")
	if cfg := Load(); !cfg.LLMEnabled() {
		t.Fatal("LLM should be enabled with key, model, prices and cap")
	}
}