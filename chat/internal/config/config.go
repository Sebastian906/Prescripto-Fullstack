package config

import (
	"log"
	"os"
	"strconv"
	"strings"
	"time"
	"github.com/joho/godotenv"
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
}

func Load() *Config {
	for _, path := range []string{".env", "../.env", "../../.env"} {
		if err := godotenv.Load(path); err == nil {
			log.Printf("config: loaded %s", path)
			break
		}
	}

	cfg := &Config{
		Port:                getEnv("CHAT_PORT", "4000"),
		MongoURI:            getEnv("MONGODB_URI", "mongodb://localhost:27017"),
		MongoDB:             getEnv("CHAT_DB", "prescripto"),
		JWTSecret:           firstNonEmpty(getEnv("JWT_SECRET_CURRENT", ""), getEnv("JWT_SECRET", "")),
		JWTSecretPrevious:   getEnv("JWT_SECRET_PREVIOUS", ""),
		JWTRotationDeadline: getEnv("JWT_ROTATION_DEADLINE", ""),
		AdminEmail:          getEnv("ADMIN_EMAIL", ""),
		AdminPassword:       getEnv("ADMIN_PASSWORD", ""),
		AllowedOrigins:      normalizeOrigins(getEnv("CHAT_ALLOWED_ORIGINS", "")),
		LLMAPIKey:           getEnv("LLM_API_KEY", ""),
		LLMModel:            getEnv("LLM_MODEL", ""),
		LLMBaseURL:          getEnv("LLM_BASE_URL", "https://api.openai.com/v1"),
		LLMMaxTokens:        getInt("LLM_MAX_TOKENS", 300),
		LLMTimeoutMS:        getInt("LLM_TIMEOUT_MS", 2500),
		LLMMonthlyCapUSD:    getFloat("LLM_MONTHLY_CAP_USD", 0),
		LLMPriceInPerMTok:   getFloat("LLM_PRICE_IN_PER_MTOK", 0),
		LLMPriceOutPerMTok:  getFloat("LLM_PRICE_OUT_PER_MTOK", 0),
		RAGCorpusPaths:      splitList(getEnv("RAG_CORPUS_PATHS", "../docs/USER_MANUAL.md")),
		RAGTopK:             getInt("RAG_TOP_K", 4),
	}

	if cfg.JWTSecret == "" {
		log.Fatal("config: JWT_SECRET_CURRENT or JWT_SECRET must be set")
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
	parts := strings.Split(raw, ",");
	out := make([]string, 0, len(parts));
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t);
		}
	}
	return out;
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