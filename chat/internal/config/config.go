package config

import (
	"github.com/joho/godotenv"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port                string
	MongoURI            string
	MongoDB             string
	JWTSecret           string
	JWTSecretPrevious   string
	JWTRotationDeadline string
	AdminEmail          string
	AdminPassword       string
	AllowedOrigins      []string
	// LLM / RAG. Fail-closed: see LLMEnabled.
	LLMAPIKey          string
	LLMModel           string
	LLMBaseURL         string
	LLMMaxTokens       int
	LLMTimeoutMS       int
	LLMMonthlyCapUSD   float64
	LLMPriceInPerMTok  float64
	LLMPriceOutPerMTok float64
	RAGCorpusPaths     []string
	RAGTopK            int
	// Intent embeddings (API route). Fail-closed: see IntentEmbedEnabled.
	IntentEmbedOn            bool
	IntentEmbedKillSwitch    bool
	IntentEmbedAPIKey        string
	IntentEmbedBaseURL       string
	IntentEmbedModel         string
	IntentEmbedDimensions    int
	IntentEmbedTimeoutMS     int
	IntentEmbedMonthlyCapUSD float64
	IntentEmbedPricePerMTok  float64
	IntentEmbedThreshold     float64
	// Bayesian urgency triage (gated, deferred). Fail-closed: see TriageActive.
	ChatTriageEnabled     bool
	ChatTriageDeadline    string
	MLFeatureStoreEnabled bool
}

func Load() *Config {
	return load(true)
}

// LoadOptional is for CLI tools (botcheck/embedproto) that do not need JWT.
func LoadOptional() *Config {
	return load(false)
}

func load(requireJWT bool) *Config {
	for _, path := range []string{".env", "../.env", "../../.env"} {
		if err := godotenv.Load(path); err == nil {
			log.Printf("config: loaded %s", path)
			break
		}
	}

	cfg := &Config{
		Port:                     getEnv("CHAT_PORT", "4000"),
		MongoURI:                 getEnv("MONGODB_URI", "mongodb://localhost:27017"),
		MongoDB:                  getEnv("CHAT_DB", "prescripto"),
		JWTSecret:                firstNonEmpty(getEnv("JWT_SECRET_CURRENT", ""), getEnv("JWT_SECRET", "")),
		JWTSecretPrevious:        getEnv("JWT_SECRET_PREVIOUS", ""),
		JWTRotationDeadline:      getEnv("JWT_ROTATION_DEADLINE", ""),
		AdminEmail:               getEnv("ADMIN_EMAIL", ""),
		AdminPassword:            getEnv("ADMIN_PASSWORD", ""),
		AllowedOrigins:           normalizeOrigins(getEnv("CHAT_ALLOWED_ORIGINS", "")),
		LLMAPIKey:                getEnv("LLM_API_KEY", ""),
		LLMModel:                 getEnv("LLM_MODEL", ""),
		LLMBaseURL:               getEnv("LLM_BASE_URL", "https://api.openai.com/v1"),
		LLMMaxTokens:             getInt("LLM_MAX_TOKENS", 300),
		LLMTimeoutMS:             getInt("LLM_TIMEOUT_MS", 2500),
		LLMMonthlyCapUSD:         getFloat("LLM_MONTHLY_CAP_USD", 0),
		LLMPriceInPerMTok:        getFloat("LLM_PRICE_IN_PER_MTOK", 0),
		LLMPriceOutPerMTok:       getFloat("LLM_PRICE_OUT_PER_MTOK", 0),
		RAGCorpusPaths:           splitList(getEnv("RAG_CORPUS_PATHS", "../docs/USER_MANUAL.md,../docs/MANUAL_DE_USUARIO.md")),
		RAGTopK:                  getInt("RAG_TOP_K", 4),
		IntentEmbedOn:            getBool("CHAT_INTENT_EMBED_ENABLED", false),
		IntentEmbedKillSwitch:    getBool("CHAT_INTENT_KILL_SWITCH", false),
		IntentEmbedAPIKey:        getEnv("CHAT_INTENT_EMBED_API_KEY", ""),
		IntentEmbedBaseURL:       getEnv("CHAT_INTENT_EMBED_BASE_URL", "https://api.openai.com/v1"),
		IntentEmbedModel:         getEnv("CHAT_INTENT_EMBED_MODEL", "text-embedding-3-small"),
		IntentEmbedDimensions:    getInt("CHAT_INTENT_EMBED_DIMENSIONS", 0),
		IntentEmbedTimeoutMS:     getInt("CHAT_INTENT_EMBED_TIMEOUT_MS", 800),
		IntentEmbedMonthlyCapUSD: getFloat("CHAT_INTENT_EMBED_MONTHLY_CAP_USD", 0),
		IntentEmbedPricePerMTok:  getFloat("CHAT_INTENT_EMBED_PRICE_PER_MTOK", 0),
		IntentEmbedThreshold:     getFloat("CHAT_INTENT_EMBED_THRESHOLD", 0.695),
		ChatTriageEnabled:        getBool("CHAT_TRIAGE_ENABLED", false),
		ChatTriageDeadline:       getEnv("CHAT_TRIAGE_DEADLINE", ""),
		MLFeatureStoreEnabled:    getBool("ML_FEATURE_STORE_ENABLED", false),
	}

	if requireJWT {
		legacy := strings.TrimSpace(os.Getenv("JWT_SECRET"))
		current := strings.TrimSpace(os.Getenv("JWT_SECRET_CURRENT"))
		if legacy == "" {
			log.Fatal("config: JWT parity check failed: JWT_SECRET must be set (same value as JWT_SECRET_CURRENT used by backend)")
		}
		if current != "" && current != legacy {
			log.Fatal("config: JWT parity check failed: JWT_SECRET and JWT_SECRET_CURRENT differ; backend signs with JWT_SECRET while chat verifies JWT_SECRET_CURRENT")
		}
		if cfg.JWTSecret == "" {
			log.Fatal("config: JWT_SECRET_CURRENT or JWT_SECRET must be set")
		}
	}

	return cfg
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// normalizeOrigins trims, drops empties (trailing commas), keeps exact-match semantics.
func normalizeOrigins(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// LLMEnabled is fail-closed: the LLM runs only with a key, a model, both
// prices and a positive monthly cap. Anything missing means rules only.
func (c *Config) LLMEnabled() bool {
	if c == nil {
		return false
	}
	return c.LLMAPIKey != "" && c.LLMModel != "" && c.LLMBaseURL != "" &&
		c.LLMMonthlyCapUSD > 0 && c.LLMPriceInPerMTok > 0 && c.LLMPriceOutPerMTok > 0
}

func (c *Config) LLMTimeout() time.Duration {
	if c == nil || c.LLMTimeoutMS <= 0 {
		return 2500 * time.Millisecond
	}
	return time.Duration(c.LLMTimeoutMS) * time.Millisecond
}

// IntentEmbedEnabled is fail-closed: the embeddings path runs only when the
// feature flag is on, the kill switch is off, and key/model/base URL/cap/price
// are all configured. Anything missing means keyword-only.
func (c *Config) IntentEmbedEnabled() bool {
	if c == nil {
		return false
	}
	return c.IntentEmbedOn && !c.IntentEmbedKillSwitch &&
		c.IntentEmbedAPIKey != "" && c.IntentEmbedModel != "" && c.IntentEmbedBaseURL != "" &&
		c.IntentEmbedMonthlyCapUSD > 0 && c.IntentEmbedPricePerMTok > 0
}

func (c *Config) IntentEmbedTimeout() time.Duration {
	if c == nil || c.IntentEmbedTimeoutMS <= 0 {
		return 800 * time.Millisecond
	}
	return time.Duration(c.IntentEmbedTimeoutMS) * time.Millisecond
}

// TriageActive is fail-closed: the probabilistic urgency module stays inert
// unless CHAT_TRIAGE_ENABLED=true, ML_FEATURE_STORE_ENABLED=true and
// CHAT_TRIAGE_DEADLINE is a valid RFC3339 timestamp not yet passed.
func (c *Config) TriageActive() bool {
	return c.TriageActiveAt(time.Now())
}

// TriageActiveAt is the deterministic form used by tests and gates.
func (c *Config) TriageActiveAt(now time.Time) bool {
	if c == nil || !c.ChatTriageEnabled || !c.MLFeatureStoreEnabled {
		return false
	}
	deadline, err := time.Parse(time.RFC3339, c.ChatTriageDeadline)
	if err != nil {
		return false
	}
	return !now.After(deadline)
}

func splitList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func getInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func getFloat(key string, fallback float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return fallback
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getBool(key string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
