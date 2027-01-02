package config

import (
	"bufio"
	"cmp"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config holds runtime configuration for the Vera API server.
type Config struct {
	AppAddr       string
	AppEnv        string
	AutoMigrate   bool
	SeedDemoData  bool
	UploadDir     string
	VisitorAppURL string
	DeskAppURL    string

	DBHost     string
	DBPort     int
	DBUser     string
	DBPassword string
	DBName     string
	DBSSLMode  string

	RedisAddr     string
	RedisPassword string
	RedisDB       int

	JWTSecret          string
	MasterKey          string
	VisitorTokenSecret string
	DeskSSOSecret      string
	DeskFrameAncestors string

	BootstrapAdminEmail    string
	BootstrapAdminPassword string
	EnableDemoQuickLogin   bool

	SandboxEnabled       bool
	SandboxInviteCode    string
	SandboxTTLHours      int
	SandboxMaxActive     int
	SandboxMaxAITurns    int
	SandboxRateLimitHour int
	SandboxRateLimitDay  int

	VisitorMsgRateLimitMin     int
	VisitorMsgRateLimitDay     int
	VisitorUploadRateLimitHour int

	LLMProvider        string
	LLMBaseURL         string
	LLMAPIKey          string
	LLMPrimaryModel    string
	LLMFastModel       string
	LLMFallbackModel   string
	LLMVisionModel     string
	LLMEmbedModel      string
	LLMEmbedBaseURL    string
	LLMEmbedAPIKey     string
	LLMRerankModel     string
	LLMRerankBaseURL   string
	LLMRerankAPIKey    string
	LLMDisableThinking bool

	OTelServiceName    string
	OTelEndpoint       string
	OTelHeaders        string
	LangfuseBaseURL    string
	LangfusePublicKey  string
	LangfuseSecretKey  string
	CommerceAPIURL     string
	CommerceHMACSecret string
	WeComKFURL         string
	DisableIMChannels  bool
}

// Load reads configuration from the environment, loading a local .env file first unless VERA_SKIP_DOTENV is true.
func Load() (Config, error) {
	if !envBool("VERA_SKIP_DOTENV", false) {
		loadDotEnv(".env")
	}

	dbPort, err := envInt("DB_PORT", 5433)
	if err != nil {
		return Config{}, fmt.Errorf("parse DB_PORT: %w", err)
	}
	redisDB, err := envInt("REDIS_DB", 0)
	if err != nil {
		return Config{}, fmt.Errorf("parse REDIS_DB: %w", err)
	}
	sandboxTTLHours, err := envInt("SANDBOX_TTL_HOURS", 24)
	if err != nil {
		return Config{}, fmt.Errorf("parse SANDBOX_TTL_HOURS: %w", err)
	}
	sandboxMaxActive, err := envInt("SANDBOX_MAX_ACTIVE", 50)
	if err != nil {
		return Config{}, fmt.Errorf("parse SANDBOX_MAX_ACTIVE: %w", err)
	}
	sandboxMaxAITurns, err := envInt("SANDBOX_MAX_AI_TURNS", 30)
	if err != nil {
		return Config{}, fmt.Errorf("parse SANDBOX_MAX_AI_TURNS: %w", err)
	}
	sandboxRateHour, err := envInt("SANDBOX_RATE_LIMIT_HOUR", 3)
	if err != nil {
		return Config{}, fmt.Errorf("parse SANDBOX_RATE_LIMIT_HOUR: %w", err)
	}
	sandboxRateDay, err := envInt("SANDBOX_RATE_LIMIT_DAY", 8)
	if err != nil {
		return Config{}, fmt.Errorf("parse SANDBOX_RATE_LIMIT_DAY: %w", err)
	}
	visitorMsgMin, err := envInt("VISITOR_MSG_RATE_LIMIT_MIN", 30)
	if err != nil {
		return Config{}, fmt.Errorf("parse VISITOR_MSG_RATE_LIMIT_MIN: %w", err)
	}
	visitorMsgDay, err := envInt("VISITOR_MSG_RATE_LIMIT_DAY", 200)
	if err != nil {
		return Config{}, fmt.Errorf("parse VISITOR_MSG_RATE_LIMIT_DAY: %w", err)
	}
	visitorUploadHour, err := envInt("VISITOR_UPLOAD_RATE_LIMIT_HOUR", 20)
	if err != nil {
		return Config{}, fmt.Errorf("parse VISITOR_UPLOAD_RATE_LIMIT_HOUR: %w", err)
	}

	llmProvider := strings.ToLower(strings.TrimSpace(cmp.Or(os.Getenv("LLM_PROVIDER"), "openai_completions")))
	llmBaseURL := strings.TrimSpace(cmp.Or(os.Getenv("LLM_BASE_URL"), os.Getenv("OPENAI_BASE_URL")))
	if llmBaseURL == "" && (llmProvider == "" || llmProvider == "openai_completions" || llmProvider == "openai_responses") {
		llmBaseURL = "https://api.openai.com/v1"
	}

	cfg := Config{
		AppAddr:                    cmp.Or(os.Getenv("APP_ADDR"), ":8088"),
		AppEnv:                     cmp.Or(os.Getenv("APP_ENV"), "development"),
		AutoMigrate:                envBool("AUTO_MIGRATE", true),
		SeedDemoData:               envBool("SEED_DEMO_DATA", false),
		UploadDir:                  cmp.Or(os.Getenv("UPLOAD_DIR"), "data/uploads"),
		VisitorAppURL:              cmp.Or(os.Getenv("VISITOR_APP_URL"), "http://127.0.0.1:5173"),
		DeskAppURL:                 cmp.Or(os.Getenv("DESK_APP_URL"), "http://127.0.0.1:5174"),
		DBHost:                     cmp.Or(os.Getenv("DB_HOST"), "127.0.0.1"),
		DBPort:                     dbPort,
		DBUser:                     cmp.Or(os.Getenv("DB_USER"), "vera"),
		DBPassword:                 cmp.Or(os.Getenv("DB_PASSWORD"), "vera"),
		DBName:                     cmp.Or(os.Getenv("DB_NAME"), "vera"),
		DBSSLMode:                  cmp.Or(os.Getenv("DB_SSLMODE"), "disable"),
		RedisAddr:                  cmp.Or(os.Getenv("REDIS_ADDR"), "127.0.0.1:6380"),
		RedisPassword:              os.Getenv("REDIS_PASSWORD"),
		RedisDB:                    redisDB,
		JWTSecret:                  cmp.Or(os.Getenv("JWT_SECRET"), "dev-change-me-in-production-32-bytes-min"),
		MasterKey:                  strings.TrimSpace(os.Getenv("VERA_MASTER_KEY")),
		VisitorTokenSecret:         cmp.Or(os.Getenv("VISITOR_TOKEN_SECRET"), "dev-visitor-secret-change-me-32-bytes"),
		DeskSSOSecret:              strings.TrimSpace(os.Getenv("DESK_SSO_SECRET")),
		DeskFrameAncestors:         cmp.Or(strings.TrimSpace(os.Getenv("DESK_FRAME_ANCESTORS")), "'self'"),
		BootstrapAdminEmail:        cmp.Or(strings.TrimSpace(os.Getenv("BOOTSTRAP_ADMIN_EMAIL")), "admin@vera.local"),
		BootstrapAdminPassword:     cmp.Or(os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"), "vera-admin-123"),
		EnableDemoQuickLogin:       envBool("ENABLE_DEMO_QUICK_LOGIN", false),
		SandboxEnabled:             envBool("SANDBOX_ENABLED", true),
		SandboxInviteCode:          strings.TrimSpace(os.Getenv("SANDBOX_INVITE_CODE")),
		SandboxTTLHours:            sandboxTTLHours,
		SandboxMaxActive:           sandboxMaxActive,
		SandboxMaxAITurns:          sandboxMaxAITurns,
		SandboxRateLimitHour:       sandboxRateHour,
		SandboxRateLimitDay:        sandboxRateDay,
		VisitorMsgRateLimitMin:     visitorMsgMin,
		VisitorMsgRateLimitDay:     visitorMsgDay,
		VisitorUploadRateLimitHour: visitorUploadHour,
		LLMProvider:                llmProvider,
		LLMBaseURL:                 llmBaseURL,
		LLMAPIKey:                  cmp.Or(os.Getenv("LLM_API_KEY"), os.Getenv("OPENAI_API_KEY")),
		LLMPrimaryModel:            cmp.Or(os.Getenv("LLM_PRIMARY_MODEL"), os.Getenv("OPENAI_CHAT_MODEL_NAME"), "gpt-4o-mini"),
		LLMFastModel:               cmp.Or(os.Getenv("LLM_FAST_MODEL"), os.Getenv("LLM_PRIMARY_MODEL"), os.Getenv("OPENAI_CHAT_MODEL_NAME"), "gpt-4o-mini"),
		LLMFallbackModel:           os.Getenv("LLM_FALLBACK_MODEL"),
		LLMVisionModel:             cmp.Or(os.Getenv("LLM_VISION_MODEL"), os.Getenv("LLM_PRIMARY_MODEL")),
		LLMEmbedModel:              cmp.Or(os.Getenv("LLM_EMBEDDING_MODEL"), os.Getenv("LLM_EMBED_MODEL")),
		LLMEmbedBaseURL:            cmp.Or(os.Getenv("LLM_EMBED_BASE_URL"), os.Getenv("LLM_BASE_URL")),
		LLMEmbedAPIKey:             cmp.Or(os.Getenv("LLM_EMBED_API_KEY"), os.Getenv("LLM_API_KEY")),
		LLMRerankModel:             strings.TrimSpace(os.Getenv("LLM_RERANK_MODEL")),
		LLMRerankBaseURL:           cmp.Or(os.Getenv("LLM_RERANK_BASE_URL"), os.Getenv("LLM_EMBED_BASE_URL"), os.Getenv("LLM_BASE_URL")),
		LLMRerankAPIKey:            cmp.Or(os.Getenv("LLM_RERANK_API_KEY"), os.Getenv("LLM_EMBED_API_KEY"), os.Getenv("LLM_API_KEY")),
		LLMDisableThinking:         envBool("LLM_DISABLE_THINKING", false),
		OTelServiceName:            cmp.Or(os.Getenv("OTEL_SERVICE_NAME"), "vera"),
		OTelEndpoint:               os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
		OTelHeaders:                os.Getenv("OTEL_EXPORTER_OTLP_HEADERS"),
		LangfuseBaseURL:            os.Getenv("LANGFUSE_BASE_URL"),
		LangfusePublicKey:          os.Getenv("LANGFUSE_PUBLIC_KEY"),
		LangfuseSecretKey:          os.Getenv("LANGFUSE_SECRET_KEY"),
		CommerceAPIURL:             strings.TrimSpace(os.Getenv("COMMERCE_API_URL")),
		CommerceHMACSecret:         strings.TrimSpace(os.Getenv("COMMERCE_HMAC_SECRET")),
		WeComKFURL:                 strings.TrimSpace(os.Getenv("WECOM_KF_URL")),
		DisableIMChannels:          envBool("DISABLE_IM_CHANNELS", false),
	}
	return cfg, nil
}

// DatabaseURL builds a PostgreSQL connection URI for pgx and migrations.
func (c Config) DatabaseURL() string {
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.DBUser, c.DBPassword),
		Host:   fmt.Sprintf("%s:%d", c.DBHost, c.DBPort),
		Path:   c.DBName,
	}
	q := u.Query()
	q.Set("sslmode", c.DBSSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}

func envInt(key string, fallback int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	return strconv.Atoi(v)
}

func envBool(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return parsed
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}
