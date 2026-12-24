package config

import (
	"testing"
	"time"
)

func TestTriageDisabledByDefault(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	t.Setenv("CHAT_TRIAGE_ENABLED", "")
	t.Setenv("CHAT_TRIAGE_DEADLINE", "")
	t.Setenv("ML_FEATURE_STORE_ENABLED", "")
	cfg := Load()
	if cfg.TriageActive() {
		t.Fatal("triage must be disabled by default")
	}
}

func TestTriageRequiresAllGates(t *testing.T) {
	now := time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC)
	base := func() *Config {
		return &Config{
			ChatTriageEnabled:     true,
			MLFeatureStoreEnabled: true,
			ChatTriageDeadline:    "2030-01-01T00:00:00Z",
		}
	}
	cases := []struct {
		name string
		edit func(*Config)
		want bool
	}{
		{"all gates open", func(c *Config) {}, true},
		{"flag off", func(c *Config) { c.ChatTriageEnabled = false }, false},
		{"feature store off", func(c *Config) { c.MLFeatureStoreEnabled = false }, false},
		{"empty deadline", func(c *Config) { c.ChatTriageDeadline = "" }, false},
		{"invalid deadline", func(c *Config) { c.ChatTriageDeadline = "not-a-date" }, false},
		{"expired deadline", func(c *Config) { c.ChatTriageDeadline = "2028-12-31T23:59:59Z" }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base()
			tc.edit(cfg)
			if got := cfg.TriageActiveAt(now); got != tc.want {
				t.Fatalf("TriageActiveAt = %v, want %v", got, tc.want)
			}
		})
	}
	if (&Config{}).TriageActiveAt(now) {
		t.Fatal("zero Config must be closed")
	}
	var nilCfg *Config
	if nilCfg.TriageActiveAt(now) {
		t.Fatal("nil Config must be closed")
	}
}

func TestTriageLoadReadsEnv(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	t.Setenv("CHAT_TRIAGE_ENABLED", "true")
	t.Setenv("ML_FEATURE_STORE_ENABLED", "true")
	t.Setenv("CHAT_TRIAGE_DEADLINE", "2030-01-01T00:00:00Z")
	cfg := Load()
	if !cfg.ChatTriageEnabled || !cfg.MLFeatureStoreEnabled {
		t.Fatal("expected triage and feature-store flags to be loaded")
	}
	if !cfg.TriageActiveAt(time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("expected active when all gates are open before deadline")
	}
}