package config

import (
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
)

func lookupMap(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

func TestDefaults(t *testing.T) {
	cfg, err := fromLookup(lookupMap(nil))
	if err != nil {
		t.Fatalf("fromLookup: %v", err)
	}

	if cfg.AppEnv != "development" {
		t.Errorf("AppEnv = %q, quer development", cfg.AppEnv)
	}
	if cfg.HTTPAddr != "127.0.0.1:8080" {
		t.Errorf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.ShutdownTimeout != 15*time.Second {
		t.Errorf("ShutdownTimeout = %v", cfg.ShutdownTimeout)
	}
	if cfg.DB.Path != "./data/bot.db" {
		t.Errorf("DB.Path = %q", cfg.DB.Path)
	}
	if cfg.DB.BusyTimeout != 5*time.Second {
		t.Errorf("DB.BusyTimeout = %v", cfg.DB.BusyTimeout)
	}
	if cfg.Log.Level != slog.LevelInfo {
		t.Errorf("Log.Level = %v", cfg.Log.Level)
	}
	if cfg.Log.Format != "text" {
		t.Errorf("Log.Format = %q", cfg.Log.Format)
	}
	if cfg.Location.String() != "America/Sao_Paulo" {
		t.Errorf("Location = %q", cfg.Location.String())
	}
	if cfg.IsProduction() {
		t.Error("IsProduction() = true no padrão development")
	}
	if cfg.Tests.ResultsDir != "./testresults" {
		t.Errorf("Tests.ResultsDir = %q", cfg.Tests.ResultsDir)
	}
}

func TestOverrides(t *testing.T) {
	cfg, err := fromLookup(lookupMap(map[string]string{
		"APP_ENV":          "production",
		"HTTP_ADDR":        "[::1]:9090",
		"SHUTDOWN_TIMEOUT": "30s",
		"DB_PATH":          "/tmp/meu.db",
		"DB_BUSY_TIMEOUT":  "2s",
		"LOG_LEVEL":        "DEBUG",
		"LOG_FORMAT":       "JSON",
		"APP_TIMEZONE":     "UTC",
	}))
	if err != nil {
		t.Fatalf("fromLookup: %v", err)
	}

	if cfg.AppEnv != "production" || !cfg.IsProduction() {
		t.Errorf("AppEnv = %q", cfg.AppEnv)
	}
	if cfg.HTTPAddr != "[::1]:9090" {
		t.Errorf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.ShutdownTimeout != 30*time.Second {
		t.Errorf("ShutdownTimeout = %v", cfg.ShutdownTimeout)
	}
	if cfg.DB.Path != "/tmp/meu.db" {
		t.Errorf("DB.Path = %q", cfg.DB.Path)
	}
	if cfg.DB.BusyTimeout != 2*time.Second {
		t.Errorf("DB.BusyTimeout = %v", cfg.DB.BusyTimeout)
	}
	if cfg.Log.Level != slog.LevelDebug {
		t.Errorf("Log.Level = %v", cfg.Log.Level)
	}
	if cfg.Log.Format != "json" {
		t.Errorf("Log.Format = %q", cfg.Log.Format)
	}
	if cfg.Location.String() != "UTC" {
		t.Errorf("Location = %q", cfg.Location.String())
	}
}

func TestHTTPDisabledWithEmptyValue(t *testing.T) {
	cfg, err := fromLookup(lookupMap(map[string]string{"HTTP_ADDR": ""}))
	if err != nil {
		t.Fatalf("fromLookup: %v", err)
	}
	if cfg.HTTPAddr != "" {
		t.Fatalf("HTTPAddr = %q, quer vazio", cfg.HTTPAddr)
	}
}

func TestEmptyDurationsUseDefaults(t *testing.T) {
	cfg, err := fromLookup(lookupMap(map[string]string{
		"SHUTDOWN_TIMEOUT": "",
		"DB_BUSY_TIMEOUT":  "",
	}))
	if err != nil {
		t.Fatalf("fromLookup: %v", err)
	}
	if cfg.ShutdownTimeout != 15*time.Second || cfg.DB.BusyTimeout != 5*time.Second {
		t.Fatalf("defaults de duração não aplicados: %v / %v", cfg.ShutdownTimeout, cfg.DB.BusyTimeout)
	}
}

func TestValidationErrors(t *testing.T) {
	cases := []struct {
		name   string
		values map[string]string
		want   string
	}{
		{"app env", map[string]string{"APP_ENV": "staging"}, "APP_ENV"},
		{"http sem porta", map[string]string{"HTTP_ADDR": "127.0.0.1"}, "HTTP_ADDR"},
		{"http porta zero", map[string]string{"HTTP_ADDR": "127.0.0.1:0"}, "porta"},
		{"http porta alta", map[string]string{"HTTP_ADDR": "127.0.0.1:70000"}, "porta"},
		{"http com esquema", map[string]string{"HTTP_ADDR": "http://127.0.0.1:8080"}, "HTTP_ADDR"},
		{"shutdown zero", map[string]string{"SHUTDOWN_TIMEOUT": "0s"}, "maior que zero"},
		{"shutdown curto", map[string]string{"SHUTDOWN_TIMEOUT": "500ms"}, "SHUTDOWN_TIMEOUT"},
		{"shutdown longo", map[string]string{"SHUTDOWN_TIMEOUT": "10m"}, "SHUTDOWN_TIMEOUT"},
		{"shutdown inválido", map[string]string{"SHUTDOWN_TIMEOUT": "abc"}, "SHUTDOWN_TIMEOUT"},
		{"db vazio", map[string]string{"DB_PATH": "   "}, "DB_PATH"},
		{"busy curto", map[string]string{"DB_BUSY_TIMEOUT": "10ms"}, "DB_BUSY_TIMEOUT"},
		{"busy longo", map[string]string{"DB_BUSY_TIMEOUT": "2m"}, "DB_BUSY_TIMEOUT"},
		{"log level", map[string]string{"LOG_LEVEL": "verbose"}, "LOG_LEVEL"},
		{"log format", map[string]string{"LOG_FORMAT": "xml"}, "LOG_FORMAT"},
		{"timezone", map[string]string{"APP_TIMEZONE": "Marte/Base"}, "APP_TIMEZONE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := fromLookup(lookupMap(tc.values))
			if err == nil {
				t.Fatal("esperava erro, obteve nil")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("erro = %q, devia conter %q", err, tc.want)
			}
		})
	}
}

func TestDotEnvBytes(t *testing.T) {
	data := []byte("\xEF\xBB\xBF# comentário\r\n" +
		"APP_ENV=production\r\n" +
		"export DB_PATH = \"./data/meu banco.db\"\r\n" +
		"LOG_LEVEL='debug'\n" +
		"EMPTY=\n" +
		"HASH=abc#def\n" +
		"\n")
	vars, err := parseDotEnvBytes(data)
	if err != nil {
		t.Fatalf("parseDotEnvBytes: %v", err)
	}
	want := map[string]string{
		"APP_ENV":   "production",
		"DB_PATH":   "./data/meu banco.db",
		"LOG_LEVEL": "debug",
		"EMPTY":     "",
		"HASH":      "abc#def",
	}
	for k, v := range want {
		if vars[k] != v {
			t.Errorf("%s = %q, quer %q", k, vars[k], v)
		}
	}
}

func TestDotEnvInvalid(t *testing.T) {
	cases := []struct {
		name string
		data string
	}{
		{"sem igual", "APP_ENV\n"},
		{"chave inválida", "APP-ENV=x\n"},
		{"chave vazia", "=x\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseDotEnvBytes([]byte(tc.data)); err == nil {
				t.Fatal("esperava erro")
			}
		})
	}
}

func TestDotEnvMissingFile(t *testing.T) {
	vars, err := parseDotEnv("caminho/que/nao/existe/.env")
	if err != nil {
		t.Fatalf("arquivo ausente devia ser ignorado: %v", err)
	}
	if vars != nil {
		t.Fatalf("vars = %#v, quer nil", vars)
	}
}

func TestDotEnvRealFile(t *testing.T) {
	dir := t.TempDir()
	path := dir + string(os.PathSeparator) + ".env"
	if err := os.WriteFile(path, []byte("APP_ENV=test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	vars, err := parseDotEnv(path)
	if err != nil {
		t.Fatal(err)
	}
	if vars["APP_ENV"] != "test" {
		t.Fatalf("APP_ENV = %q", vars["APP_ENV"])
	}
}

func TestLLMProvidersAndPresets(t *testing.T) {
	t.Run("deepseek aplica URL e modelo padrao", func(t *testing.T) {
		cfg, err := fromLookup(lookupMap(map[string]string{
			"LLM_PROVIDER": "deepseek",
			"LLM_API_KEY":  "sk-ds",
		}))
		if err != nil {
			t.Fatalf("fromLookup deepseek: %v", err)
		}
		if cfg.LLM.Provider != "deepseek" || cfg.LLM.BaseURL != "https://api.deepseek.com/v1" || cfg.LLM.Model != "deepseek-chat" {
			t.Fatalf("LLMConfig = %+v", cfg.LLM)
		}
	})

	t.Run("nvidia aplica URL e modelo padrao", func(t *testing.T) {
		cfg, err := fromLookup(lookupMap(map[string]string{
			"LLM_PROVIDER": "nvidia",
			"LLM_API_KEY":  "nvapi-test",
		}))
		if err != nil {
			t.Fatalf("fromLookup nvidia: %v", err)
		}
		if cfg.LLM.Provider != "nvidia" || cfg.LLM.BaseURL != "https://integrate.api.nvidia.com/v1" || cfg.LLM.Model != "nvidia/nemotron-3.5-lightning-30b-a3b" {
			t.Fatalf("LLMConfig = %+v", cfg.LLM)
		}
	})

	t.Run("ollama local funciona sem api key", func(t *testing.T) {
		cfg, err := fromLookup(lookupMap(map[string]string{
			"LLM_PROVIDER": "ollama",
		}))
		if err != nil {
			t.Fatalf("fromLookup ollama: %v", err)
		}
		if cfg.LLM.Provider != "ollama" || cfg.LLM.BaseURL != "http://127.0.0.1:11434/v1" || cfg.LLM.Model != "llama3.2" {
			t.Fatalf("LLMConfig = %+v", cfg.LLM)
		}
	})

	t.Run("openai-compatible e custom aceitam servidor local", func(t *testing.T) {
		cfg, err := fromLookup(lookupMap(map[string]string{
			"LLM_PROVIDER": "custom",
			"LLM_BASE_URL": "http://127.0.0.1:8000/v1/",
			"LLM_MODEL":    "qwen2.5-7b",
		}))
		if err != nil {
			t.Fatalf("fromLookup custom: %v", err)
		}
		if cfg.LLM.Provider != "openai-compatible" || cfg.LLM.BaseURL != "http://127.0.0.1:8000/v1" || cfg.LLM.Model != "qwen2.5-7b" {
			t.Fatalf("LLMConfig = %+v", cfg.LLM)
		}
	})

	t.Run("deepseek sem api key falha", func(t *testing.T) {
		if _, err := fromLookup(lookupMap(map[string]string{"LLM_PROVIDER": "deepseek"})); err == nil {
			t.Fatal("esperava erro sem LLM_API_KEY")
		}
	})

	t.Run("nvidia sem api key falha", func(t *testing.T) {
		if _, err := fromLookup(lookupMap(map[string]string{"LLM_PROVIDER": "nvidia"})); err == nil {
			t.Fatal("esperava erro sem LLM_API_KEY")
		}
	})

	t.Run("provider desconhecido falha", func(t *testing.T) {
		if _, err := fromLookup(lookupMap(map[string]string{"LLM_PROVIDER": "desconhecido"})); err == nil {
			t.Fatal("esperava erro de provedor")
		}
	})
}

func TestNormalizeLLMProviderForAdminConfig(t *testing.T) {
	provider, baseURL, model, key, err := NormalizeLLMProvider("deepseek", "", "", " api-key ")
	if err != nil {
		t.Fatal(err)
	}
	if provider != "deepseek" || baseURL != "https://api.deepseek.com/v1" || model != "deepseek-chat" || key != "api-key" {
		t.Fatalf("configuração normalizada = %q %q %q %q", provider, baseURL, model, key)
	}
	if _, _, _, _, err := NormalizeLLMProvider("deepseek", "", "", ""); err == nil {
		t.Fatal("provedor que exige chave foi aceito sem chave")
	}
	for _, rawURL := range []string{
		"http://user:password@example.com/v1",
		"https://api.example.com/v1?token=secret",
		"https://api.example.com/v1#fragment",
	} {
		if _, _, _, _, err := NormalizeLLMProvider("openai-compatible", rawURL, "custom-model", ""); err == nil {
			t.Errorf("URL com dado sensível ou fragmento aceita: %q", rawURL)
		}
	}
}
