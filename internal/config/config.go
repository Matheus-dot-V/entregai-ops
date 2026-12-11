// Package config carrega e valida a configuração do processo a partir de
// variáveis de ambiente, com um arquivo .env opcional como conveniência local.
// Variáveis de ambiente reais sempre têm precedência sobre o .env.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	// Embutir a base IANA garante que LoadLocation("America/Sao_Paulo")
	// funcione em imagens mínimas (Alpine/distroless) sem pacote tzdata.
	_ "time/tzdata"
)

const (
	defaultAppEnv      = "development"
	defaultHTTPAddr    = "127.0.0.1:8080"
	defaultShutdown    = 15 * time.Second
	defaultDBPath      = "./data/bot.db"
	defaultBusyTimeout = 5 * time.Second
	defaultLogLevel    = "info"
	defaultLogFormat   = "text"
	defaultTimezone    = "America/Sao_Paulo"

	minShutdownTimeout = 1 * time.Second
	maxShutdownTimeout = 120 * time.Second
	minBusyTimeout     = 100 * time.Millisecond
	maxBusyTimeout     = 60 * time.Second
)

// Config é a configuração imutável do processo.
type Config struct {
	AppEnv          string
	HTTPAddr        string // vazio desativa o servidor HTTP
	ShutdownTimeout time.Duration
	DB              DBConfig
	Log             LogConfig
	Location        *time.Location
	Admin           AdminConfig
	Bot             BotConfig
	LLM             LLMConfig
	WhatsApp        WhatsAppConfig
	Web             WebConfig
	Tests           TestsConfig
}

// DBConfig agrupa as opções do SQLite.
type DBConfig struct {
	Path        string
	BusyTimeout time.Duration
}

// LogConfig agrupa as opções do logger.
type LogConfig struct {
	Level  slog.Level
	Format string
}

// AdminConfig agrupa autenticação, sessão e limites da Admin API.
type AdminConfig struct {
	SessionTTL       time.Duration
	StepUpTTL        time.Duration
	LoginMaxAttempts int
	LoginWindow      time.Duration
	LoginLockout     time.Duration
	APIRatePerMinute int
	APIRateBurst     int
	CookieName       string
	CookieSecure     bool
	TrustedProxies   []string
	DevCORSOrigin    string
}

// BotConfig agrupa debounce, fila, limites e prazos do atendimento.
type BotConfig struct {
	DebounceWindow   time.Duration
	DebounceMax      time.Duration
	SendJitterMin    time.Duration
	SendJitterMax    time.Duration
	QueueWorkers     int
	QueueCapacity    int
	MaxMessageChars  int
	MaxResponseChars int
	MaxToolCalls     int
	HistoryMessages  int
	RatePerMinute    int
	RateBurst        int
	MaxStrikes       int
	StrikeBlock      time.Duration
	CheckoutTTL      time.Duration
	OrderTTL         time.Duration
	ReceiptsDir      string
	MaxReceiptBytes  int64
}

// LLMConfig agrupa o provedor de LLM e o orçamento diário.
type LLMConfig struct {
	Provider                 string // offline | openai | deepseek | nvidia | ollama | groq | openrouter | lmstudio | openai-compatible
	BaseURL                  string
	APIKey                   string
	Model                    string
	Timeout                  time.Duration
	MaxTokens                int
	Temperature              float64
	DailyBudgetCents         int64
	NewCustomerSharePct      int
	CustomerDailyBudgetCents int64
	InputCentsPerMTok        int64
	OutputCentsPerMTok       int64
}

// WhatsAppConfig agrupa o provedor de mensageria.
type WhatsAppConfig struct {
	Provider      string // disabled | fake | whatsmeow
	SessionDBPath string
	MaxMediaBytes int64
}

// WebConfig agrupa a hospedagem dos arquivos estáticos.
type WebConfig struct {
	Dir     string
	Embed   bool
	CSPMode string // strict | stitch-dev
}

// TestsConfig aponta para os relatórios locais do dashboard de testes do chat.
type TestsConfig struct {
	ResultsDir string
}

// IsProduction informa se o processo roda em produção.
func (c Config) IsProduction() bool { return c.AppEnv == "production" }

// Load lê o .env opcional do diretório atual, sobrepõe as variáveis reais do
// processo e devolve a configuração validada.
func Load() (Config, error) {
	fileVars, err := parseDotEnv(".env")
	if err != nil {
		return Config{}, fmt.Errorf("configuração: %w", err)
	}
	return fromLookup(func(key string) (string, bool) {
		if v, ok := os.LookupEnv(key); ok {
			return v, true
		}
		v, ok := fileVars[key]
		return v, ok
	})
}

// fromLookup é o núcleo testável de Load: recebe uma função de consulta e não
// toca em estado global.
func fromLookup(lookup func(string) (string, bool)) (Config, error) {
	get := func(key, def string) string {
		if v, ok := lookup(key); ok {
			return v
		}
		return def
	}

	appEnv := strings.ToLower(strings.TrimSpace(get("APP_ENV", defaultAppEnv)))
	switch appEnv {
	case "development", "test", "production":
	default:
		return Config{}, fmt.Errorf("APP_ENV inválido: %q (use development, test ou production)", appEnv)
	}

	httpAddr := strings.TrimSpace(get("HTTP_ADDR", defaultHTTPAddr))
	if httpAddr != "" {
		if err := validateListenAddr(httpAddr); err != nil {
			return Config{}, fmt.Errorf("HTTP_ADDR inválido (%q): %w", httpAddr, err)
		}
	}

	shutdown, err := durationValue(lookup, "SHUTDOWN_TIMEOUT", defaultShutdown)
	if err != nil {
		return Config{}, err
	}
	if shutdown < minShutdownTimeout || shutdown > maxShutdownTimeout {
		return Config{}, fmt.Errorf("SHUTDOWN_TIMEOUT deve estar entre %s e %s", minShutdownTimeout, maxShutdownTimeout)
	}

	dbPath := strings.TrimSpace(get("DB_PATH", defaultDBPath))
	if dbPath == "" {
		return Config{}, errors.New("DB_PATH não pode ser vazio")
	}
	if strings.ContainsRune(dbPath, 0) {
		return Config{}, errors.New("DB_PATH contém byte NUL")
	}

	busyTimeout, err := durationValue(lookup, "DB_BUSY_TIMEOUT", defaultBusyTimeout)
	if err != nil {
		return Config{}, err
	}
	if busyTimeout < minBusyTimeout || busyTimeout > maxBusyTimeout {
		return Config{}, fmt.Errorf("DB_BUSY_TIMEOUT deve estar entre %s e %s", minBusyTimeout, maxBusyTimeout)
	}

	level, err := parseLogLevel(strings.TrimSpace(get("LOG_LEVEL", defaultLogLevel)))
	if err != nil {
		return Config{}, err
	}

	format := strings.ToLower(strings.TrimSpace(get("LOG_FORMAT", defaultLogFormat)))
	switch format {
	case "text", "json":
	default:
		return Config{}, fmt.Errorf("LOG_FORMAT inválido: %q (use text ou json)", format)
	}

	tzName := strings.TrimSpace(get("APP_TIMEZONE", defaultTimezone))
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		return Config{}, fmt.Errorf("APP_TIMEZONE inválido (%q): %w", tzName, err)
	}

	admin, err := loadAdmin(lookup, appEnv)
	if err != nil {
		return Config{}, err
	}
	bot, err := loadBot(lookup)
	if err != nil {
		return Config{}, err
	}
	llm, err := loadLLM(lookup)
	if err != nil {
		return Config{}, err
	}
	wa, err := loadWhatsApp(lookup)
	if err != nil {
		return Config{}, err
	}
	web, err := loadWeb(lookup)
	if err != nil {
		return Config{}, err
	}
	tests, err := loadTests(lookup)
	if err != nil {
		return Config{}, err
	}

	return Config{
		AppEnv:          appEnv,
		HTTPAddr:        httpAddr,
		ShutdownTimeout: shutdown,
		DB: DBConfig{
			Path:        dbPath,
			BusyTimeout: busyTimeout,
		},
		Log: LogConfig{
			Level:  level,
			Format: format,
		},
		Location: loc,
		Admin:    admin,
		Bot:      bot,
		LLM:      llm,
		WhatsApp: wa,
		Web:      web,
		Tests:    tests,
	}, nil
}

func loadAdmin(lookup func(string) (string, bool), appEnv string) (AdminConfig, error) {
	sessionTTL, err := durationValue(lookup, "ADMIN_SESSION_TTL", 12*time.Hour)
	if err != nil {
		return AdminConfig{}, err
	}
	if sessionTTL < time.Hour || sessionTTL > 30*24*time.Hour {
		return AdminConfig{}, errors.New("ADMIN_SESSION_TTL deve estar entre 1h e 720h")
	}
	stepUp, err := durationValue(lookup, "ADMIN_STEPUP_TTL", 5*time.Minute)
	if err != nil {
		return AdminConfig{}, err
	}
	if stepUp < time.Minute || stepUp > 30*time.Minute {
		return AdminConfig{}, errors.New("ADMIN_STEPUP_TTL deve estar entre 1m e 30m")
	}
	attempts, err := intValue(lookup, "ADMIN_LOGIN_MAX_ATTEMPTS", 5)
	if err != nil {
		return AdminConfig{}, err
	}
	if attempts < 3 || attempts > 20 {
		return AdminConfig{}, errors.New("ADMIN_LOGIN_MAX_ATTEMPTS deve estar entre 3 e 20")
	}
	window, err := durationValue(lookup, "ADMIN_LOGIN_WINDOW", 15*time.Minute)
	if err != nil {
		return AdminConfig{}, err
	}
	if window < time.Minute || window > 24*time.Hour {
		return AdminConfig{}, errors.New("ADMIN_LOGIN_WINDOW deve estar entre 1m e 24h")
	}
	lockout, err := durationValue(lookup, "ADMIN_LOGIN_LOCKOUT", 15*time.Minute)
	if err != nil {
		return AdminConfig{}, err
	}
	if lockout < time.Minute || lockout > 24*time.Hour {
		return AdminConfig{}, errors.New("ADMIN_LOGIN_LOCKOUT deve estar entre 1m e 24h")
	}
	rate, err := intValue(lookup, "ADMIN_API_RATE_PER_MIN", 240)
	if err != nil {
		return AdminConfig{}, err
	}
	if rate < 10 || rate > 10000 {
		return AdminConfig{}, errors.New("ADMIN_API_RATE_PER_MIN deve estar entre 10 e 10000")
	}
	burst, err := intValue(lookup, "ADMIN_API_BURST", 60)
	if err != nil {
		return AdminConfig{}, err
	}
	if burst < 5 || burst > 1000 {
		return AdminConfig{}, errors.New("ADMIN_API_BURST deve estar entre 5 e 1000")
	}
	cookieName := strings.TrimSpace(getDefault(lookup, "ADMIN_COOKIE_NAME", "entregai_session"))
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`).MatchString(cookieName) {
		return AdminConfig{}, errors.New("ADMIN_COOKIE_NAME inválido")
	}
	secureDefault := appEnv == "production"
	secure, err := boolValue(lookup, "COOKIE_SECURE", secureDefault)
	if err != nil {
		return AdminConfig{}, err
	}
	trusted, err := trustedProxies(getDefault(lookup, "TRUSTED_PROXIES", ""))
	if err != nil {
		return AdminConfig{}, err
	}
	cors := strings.TrimSpace(getDefault(lookup, "DEV_CORS_ORIGIN", ""))
	if cors != "" {
		if appEnv == "production" {
			return AdminConfig{}, errors.New("DEV_CORS_ORIGIN não pode ser usado em produção")
		}
		u, err := url.Parse(cors)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return AdminConfig{}, errors.New("DEV_CORS_ORIGIN deve ser uma origem exata, ex.: http://localhost:5173")
		}
	}
	return AdminConfig{
		SessionTTL:       sessionTTL,
		StepUpTTL:        stepUp,
		LoginMaxAttempts: attempts,
		LoginWindow:      window,
		LoginLockout:     lockout,
		APIRatePerMinute: rate,
		APIRateBurst:     burst,
		CookieName:       cookieName,
		CookieSecure:     secure,
		TrustedProxies:   trusted,
		DevCORSOrigin:    cors,
	}, nil
}

func loadBot(lookup func(string) (string, bool)) (BotConfig, error) {
	debounce, err := durationValue(lookup, "BOT_DEBOUNCE_WINDOW", 1500*time.Millisecond)
	if err != nil {
		return BotConfig{}, err
	}
	if debounce < 200*time.Millisecond || debounce > 10*time.Second {
		return BotConfig{}, errors.New("BOT_DEBOUNCE_WINDOW deve estar entre 200ms e 10s")
	}
	debounceMax, err := durationValue(lookup, "BOT_DEBOUNCE_MAX", 6*time.Second)
	if err != nil {
		return BotConfig{}, err
	}
	if debounceMax < debounce || debounceMax > 30*time.Second {
		return BotConfig{}, errors.New("BOT_DEBOUNCE_MAX deve ser >= BOT_DEBOUNCE_WINDOW e <= 30s")
	}
	jitterMin, err := durationValueAllowZero(lookup, "BOT_SEND_JITTER_MIN", 300*time.Millisecond)
	if err != nil {
		return BotConfig{}, err
	}
	jitterMax, err := durationValueAllowZero(lookup, "BOT_SEND_JITTER_MAX", 1200*time.Millisecond)
	if err != nil {
		return BotConfig{}, err
	}
	if jitterMax < jitterMin || jitterMax > 10*time.Second {
		return BotConfig{}, errors.New("BOT_SEND_JITTER_MAX deve ser >= MIN e <= 10s")
	}
	workers, err := intValue(lookup, "BOT_QUEUE_WORKERS", 2)
	if err != nil {
		return BotConfig{}, err
	}
	if workers < 1 || workers > 32 {
		return BotConfig{}, errors.New("BOT_QUEUE_WORKERS deve estar entre 1 e 32")
	}
	capacity, err := intValue(lookup, "BOT_QUEUE_CAPACITY", 500)
	if err != nil {
		return BotConfig{}, err
	}
	if capacity < 10 || capacity > 100000 {
		return BotConfig{}, errors.New("BOT_QUEUE_CAPACITY deve estar entre 10 e 100000")
	}
	maxMsg, err := intValue(lookup, "BOT_MAX_MESSAGE_CHARS", 2000)
	if err != nil {
		return BotConfig{}, err
	}
	if maxMsg < 100 || maxMsg > 4096 {
		return BotConfig{}, errors.New("BOT_MAX_MESSAGE_CHARS deve estar entre 100 e 4096")
	}
	maxResp, err := intValue(lookup, "BOT_MAX_RESPONSE_CHARS", 1200)
	if err != nil {
		return BotConfig{}, err
	}
	if maxResp < 100 || maxResp > 4096 {
		return BotConfig{}, errors.New("BOT_MAX_RESPONSE_CHARS deve estar entre 100 e 4096")
	}
	maxTools, err := intValue(lookup, "BOT_MAX_TOOL_CALLS", 6)
	if err != nil {
		return BotConfig{}, err
	}
	if maxTools < 1 || maxTools > 20 {
		return BotConfig{}, errors.New("BOT_MAX_TOOL_CALLS deve estar entre 1 e 20")
	}
	history, err := intValue(lookup, "BOT_HISTORY_MESSAGES", 12)
	if err != nil {
		return BotConfig{}, err
	}
	if history < 0 || history > 50 {
		return BotConfig{}, errors.New("BOT_HISTORY_MESSAGES deve estar entre 0 e 50")
	}
	rate, err := intValue(lookup, "BOT_RATE_PER_MIN", 20)
	if err != nil {
		return BotConfig{}, err
	}
	if rate < 1 || rate > 120 {
		return BotConfig{}, errors.New("BOT_RATE_PER_MIN deve estar entre 1 e 120")
	}
	burst, err := intValue(lookup, "BOT_RATE_BURST", 5)
	if err != nil {
		return BotConfig{}, err
	}
	if burst < 1 || burst > 100 {
		return BotConfig{}, errors.New("BOT_RATE_BURST deve estar entre 1 e 100")
	}
	strikes, err := intValue(lookup, "BOT_MAX_STRIKES", 5)
	if err != nil {
		return BotConfig{}, err
	}
	if strikes < 1 || strikes > 20 {
		return BotConfig{}, errors.New("BOT_MAX_STRIKES deve estar entre 1 e 20")
	}
	strikeBlock, err := durationValue(lookup, "BOT_STRIKE_BLOCK", time.Hour)
	if err != nil {
		return BotConfig{}, err
	}
	if strikeBlock < time.Minute || strikeBlock > 7*24*time.Hour {
		return BotConfig{}, errors.New("BOT_STRIKE_BLOCK deve estar entre 1m e 168h")
	}
	checkoutTTL, err := durationValue(lookup, "CHECKOUT_TTL", 10*time.Minute)
	if err != nil {
		return BotConfig{}, err
	}
	if checkoutTTL < time.Minute || checkoutTTL > 60*time.Minute {
		return BotConfig{}, errors.New("CHECKOUT_TTL deve estar entre 1m e 60m")
	}
	orderTTL, err := durationValue(lookup, "ORDER_TTL", 30*time.Minute)
	if err != nil {
		return BotConfig{}, err
	}
	if orderTTL < 5*time.Minute || orderTTL > 24*time.Hour {
		return BotConfig{}, errors.New("ORDER_TTL deve estar entre 5m e 24h")
	}
	receiptsDir := strings.TrimSpace(getDefault(lookup, "RECEIPTS_DIR", "./data/receipts"))
	if receiptsDir == "" || strings.ContainsRune(receiptsDir, 0) {
		return BotConfig{}, errors.New("RECEIPTS_DIR inválido")
	}
	maxReceipt, err := int64Value(lookup, "MAX_RECEIPT_BYTES", 5<<20)
	if err != nil {
		return BotConfig{}, err
	}
	if maxReceipt < 64<<10 || maxReceipt > 20<<20 {
		return BotConfig{}, errors.New("MAX_RECEIPT_BYTES deve estar entre 64KiB e 20MiB")
	}
	return BotConfig{
		DebounceWindow:   debounce,
		DebounceMax:      debounceMax,
		SendJitterMin:    jitterMin,
		SendJitterMax:    jitterMax,
		QueueWorkers:     workers,
		QueueCapacity:    capacity,
		MaxMessageChars:  maxMsg,
		MaxResponseChars: maxResp,
		MaxToolCalls:     maxTools,
		HistoryMessages:  history,
		RatePerMinute:    rate,
		RateBurst:        burst,
		MaxStrikes:       strikes,
		StrikeBlock:      strikeBlock,
		CheckoutTTL:      checkoutTTL,
		OrderTTL:         orderTTL,
		ReceiptsDir:      receiptsDir,
		MaxReceiptBytes:  maxReceipt,
	}, nil
}

type llmPreset struct {
	defaultBaseURL string
	defaultModel   string
	requireAPIKey  bool
}

var llmPresets = map[string]llmPreset{
	"openai":            {defaultBaseURL: "https://api.openai.com/v1", defaultModel: "gpt-4o-mini", requireAPIKey: true},
	"deepseek":          {defaultBaseURL: "https://api.deepseek.com/v1", defaultModel: "deepseek-chat", requireAPIKey: true},
	"nvidia":            {defaultBaseURL: "https://integrate.api.nvidia.com/v1", defaultModel: "nvidia/nemotron-3.5-lightning-30b-a3b", requireAPIKey: true},
	"ollama":            {defaultBaseURL: "http://127.0.0.1:11434/v1", defaultModel: "llama3.2", requireAPIKey: false},
	"lmstudio":          {defaultBaseURL: "http://127.0.0.1:1234/v1", defaultModel: "local-model", requireAPIKey: false},
	"groq":              {defaultBaseURL: "https://api.groq.com/openai/v1", defaultModel: "llama-3.3-70b-versatile", requireAPIKey: true},
	"openrouter":        {defaultBaseURL: "https://openrouter.ai/api/v1", defaultModel: "openai/gpt-4o-mini", requireAPIKey: true},
	"openai-compatible": {defaultBaseURL: "", defaultModel: "", requireAPIKey: false},
	"custom":            {defaultBaseURL: "", defaultModel: "", requireAPIKey: false},
}

func loadLLM(lookup func(string) (string, bool)) (LLMConfig, error) {
	provider, baseURL, model, apiKey, err := NormalizeLLMProvider(
		getDefault(lookup, "LLM_PROVIDER", "offline"),
		getDefault(lookup, "LLM_BASE_URL", ""),
		getDefault(lookup, "LLM_MODEL", ""),
		getDefault(lookup, "LLM_API_KEY", ""),
	)
	if err != nil {
		return LLMConfig{}, err
	}
	timeout, err := durationValue(lookup, "LLM_TIMEOUT", 45*time.Second)
	if err != nil {
		return LLMConfig{}, err
	}
	if timeout < 5*time.Second || timeout > 2*time.Minute {
		return LLMConfig{}, errors.New("LLM_TIMEOUT deve estar entre 5s e 2m")
	}
	maxTokens, err := intValue(lookup, "LLM_MAX_TOKENS", 700)
	if err != nil {
		return LLMConfig{}, err
	}
	if maxTokens < 100 || maxTokens > 4096 {
		return LLMConfig{}, errors.New("LLM_MAX_TOKENS deve estar entre 100 e 4096")
	}
	temp, err := floatValue(lookup, "LLM_TEMPERATURE", 0.3)
	if err != nil {
		return LLMConfig{}, err
	}
	if temp < 0 || temp > 2 {
		return LLMConfig{}, errors.New("LLM_TEMPERATURE deve estar entre 0 e 2")
	}
	daily, err := moneyCentsValue(lookup, "LLM_DAILY_BUDGET_BRL", 2000)
	if err != nil {
		return LLMConfig{}, err
	}
	if daily < 0 || daily > 1000000 {
		return LLMConfig{}, errors.New("LLM_DAILY_BUDGET_BRL deve estar entre R$ 0,00 e R$ 10.000,00")
	}
	share, err := intValue(lookup, "LLM_NEW_CUSTOMER_SHARE_PCT", 30)
	if err != nil {
		return LLMConfig{}, err
	}
	if share < 0 || share > 100 {
		return LLMConfig{}, errors.New("LLM_NEW_CUSTOMER_SHARE_PCT deve estar entre 0 e 100")
	}
	customerDaily, err := moneyCentsValue(lookup, "LLM_CUSTOMER_DAILY_BUDGET_BRL", 100)
	if err != nil {
		return LLMConfig{}, err
	}
	if customerDaily < 0 || customerDaily > 100000 {
		return LLMConfig{}, errors.New("LLM_CUSTOMER_DAILY_BUDGET_BRL inválido")
	}
	inPrice, err := int64Value(lookup, "LLM_INPUT_CENTS_PER_MTOK", 100)
	if err != nil {
		return LLMConfig{}, err
	}
	outPrice, err := int64Value(lookup, "LLM_OUTPUT_CENTS_PER_MTOK", 400)
	if err != nil {
		return LLMConfig{}, err
	}
	if inPrice < 0 || outPrice < 0 {
		return LLMConfig{}, errors.New("preços de LLM não podem ser negativos")
	}
	return LLMConfig{
		Provider:                 provider,
		BaseURL:                  strings.TrimRight(baseURL, "/"),
		APIKey:                   apiKey,
		Model:                    model,
		Timeout:                  timeout,
		MaxTokens:                maxTokens,
		Temperature:              temp,
		DailyBudgetCents:         daily,
		NewCustomerSharePct:      share,
		CustomerDailyBudgetCents: customerDaily,
		InputCentsPerMTok:        inPrice,
		OutputCentsPerMTok:       outPrice,
	}, nil
}

// NormalizeLLMProvider aplica os defaults e valida os campos de conexão do
// provedor, tanto no carregamento do ambiente quanto na configuração pelo painel.
func NormalizeLLMProvider(provider, baseURL, model, apiKey string) (string, string, string, string, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		provider = "offline"
	}
	if provider == "custom" {
		provider = "openai-compatible"
	}
	if provider == "offline" {
		return provider, "", "", "", nil
	}
	preset, ok := llmPresets[provider]
	if !ok {
		return "", "", "", "", errors.New("LLM_PROVIDER inválido (use offline, openai, deepseek, nvidia, ollama, lmstudio, groq, openrouter ou openai-compatible)")
	}
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		baseURL = preset.defaultBaseURL
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", "", "", "", errors.New("LLM_BASE_URL inválido")
	}
	model = strings.TrimSpace(model)
	if model == "" {
		model = preset.defaultModel
	}
	if model == "" {
		return "", "", "", "", fmt.Errorf("LLM_MODEL é obrigatório com LLM_PROVIDER=%s", provider)
	}
	apiKey = strings.TrimSpace(apiKey)
	if preset.requireAPIKey && apiKey == "" {
		return "", "", "", "", fmt.Errorf("LLM_API_KEY é obrigatória com LLM_PROVIDER=%s", provider)
	}
	return provider, strings.TrimRight(baseURL, "/"), model, apiKey, nil
}

func loadWhatsApp(lookup func(string) (string, bool)) (WhatsAppConfig, error) {
	provider := strings.ToLower(strings.TrimSpace(getDefault(lookup, "WHATSAPP_PROVIDER", "disabled")))
	switch provider {
	case "disabled", "fake", "whatsmeow":
	default:
		return WhatsAppConfig{}, errors.New("WHATSAPP_PROVIDER inválido (use disabled, fake ou whatsmeow)")
	}
	session := strings.TrimSpace(getDefault(lookup, "WHATSAPP_SESSION_DB", "./data/whatsapp.db"))
	if provider != "disabled" && (session == "" || strings.ContainsRune(session, 0)) {
		return WhatsAppConfig{}, errors.New("WHATSAPP_SESSION_DB inválido")
	}
	maxMedia, err := int64Value(lookup, "WHATSAPP_MAX_MEDIA_BYTES", 10<<20)
	if err != nil {
		return WhatsAppConfig{}, err
	}
	if maxMedia < 1<<20 || maxMedia > 50<<20 {
		return WhatsAppConfig{}, errors.New("WHATSAPP_MAX_MEDIA_BYTES deve estar entre 1MiB e 50MiB")
	}
	return WhatsAppConfig{Provider: provider, SessionDBPath: session, MaxMediaBytes: maxMedia}, nil
}

func loadTests(lookup func(string) (string, bool)) (TestsConfig, error) {
	dir := strings.TrimSpace(getDefault(lookup, "TEST_RESULTS_DIR", "./testresults"))
	if dir == "" || strings.ContainsRune(dir, 0) {
		return TestsConfig{}, errors.New("TEST_RESULTS_DIR inválido")
	}
	return TestsConfig{ResultsDir: dir}, nil
}

func loadWeb(lookup func(string) (string, bool)) (WebConfig, error) {
	dir := strings.TrimSpace(getDefault(lookup, "WEB_DIR", "./web"))
	if dir == "" || strings.ContainsRune(dir, 0) {
		return WebConfig{}, errors.New("WEB_DIR inválido")
	}
	embed, err := boolValue(lookup, "WEB_EMBED", false)
	if err != nil {
		return WebConfig{}, err
	}
	mode := strings.ToLower(strings.TrimSpace(getDefault(lookup, "FRONT_CSP_MODE", "strict")))
	if mode != "strict" && mode != "stitch-dev" {
		return WebConfig{}, errors.New("FRONT_CSP_MODE inválido (use strict ou stitch-dev)")
	}
	return WebConfig{Dir: dir, Embed: embed, CSPMode: mode}, nil
}

func getDefault(lookup func(string) (string, bool), key, def string) string {
	if v, ok := lookup(key); ok {
		return v
	}
	return def
}

func durationValue(lookup func(string) (string, bool), key string, def time.Duration) (time.Duration, error) {
	raw, ok := lookup(key)
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s inválido (%q): use formatos como 5s, 500ms ou 2m", key, raw)
	}
	if d <= 0 {
		return 0, fmt.Errorf("%s deve ser maior que zero", key)
	}
	return d, nil
}

func durationValueAllowZero(lookup func(string) (string, bool), key string, def time.Duration) (time.Duration, error) {
	raw, ok := lookup(key)
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s inválido (%q)", key, raw)
	}
	if d < 0 {
		return 0, fmt.Errorf("%s não pode ser negativo", key)
	}
	return d, nil
}

func intValue(lookup func(string) (string, bool), key string, def int) (int, error) {
	raw, ok := lookup(key)
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s inválido: %q", key, raw)
	}
	return n, nil
}

func int64Value(lookup func(string) (string, bool), key string, def int64) (int64, error) {
	raw, ok := lookup(key)
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s inválido: %q", key, raw)
	}
	return n, nil
}

func floatValue(lookup func(string) (string, bool), key string, def float64) (float64, error) {
	raw, ok := lookup(key)
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" {
		return def, nil
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("%s inválido: %q", key, raw)
	}
	return f, nil
}

// moneyCentsValue aceita "20", "20,00" ou "20.00" e devolve centavos.
func moneyCentsValue(lookup func(string) (string, bool), key string, def int64) (int64, error) {
	raw, ok := lookup(key)
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" {
		return def, nil
	}
	raw = strings.ReplaceAll(raw, "R$", "")
	raw = strings.TrimSpace(raw)
	raw = strings.ReplaceAll(raw, ",", ".")
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0, fmt.Errorf("%s inválido: %q", key, raw)
	}
	return int64(math.Round(f * 100)), nil
}

func boolValue(lookup func(string) (string, bool), key string, def bool) (bool, error) {
	raw, ok := lookup(key)
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" {
		return def, nil
	}
	switch strings.ToLower(raw) {
	case "true", "1", "yes", "sim", "on":
		return true, nil
	case "false", "0", "no", "nao", "não", "off":
		return false, nil
	default:
		return false, fmt.Errorf("%s inválido: %q (use true ou false)", key, raw)
	}
}

func trustedProxies(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.Contains(p, "/") {
			if _, _, err := net.ParseCIDR(p); err != nil {
				return nil, fmt.Errorf("TRUSTED_PROXIES inválido (%q): %w", p, err)
			}
			out = append(out, p)
			continue
		}
		ip := net.ParseIP(p)
		if ip == nil {
			return nil, fmt.Errorf("TRUSTED_PROXIES inválido: %q", p)
		}
		if ip.To4() != nil {
			out = append(out, p+"/32")
		} else {
			out = append(out, p+"/128")
		}
	}
	return out, nil
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("LOG_LEVEL inválido: %q (use debug, info, warn ou error)", raw)
	}
}

func validateListenAddr(addr string) error {
	if strings.ContainsAny(addr, " \t\r\n/") {
		return errors.New("deve ser host:porta, sem espaços ou barras")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if port == "" {
		return errors.New("porta ausente")
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return fmt.Errorf("porta não numérica: %q", port)
	}
	if n < 1 || n > 65535 {
		return fmt.Errorf("porta fora da faixa 1-65535: %d", n)
	}
	_ = host
	return nil
}
