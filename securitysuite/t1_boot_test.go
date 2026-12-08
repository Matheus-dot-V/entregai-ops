package securitysuite

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"deliverybot/internal/adminapi"
	"deliverybot/internal/config"
	"deliverybot/internal/store"
)

// T1 — Boot, configuração e borda HTTP. O processo não pode subir com
// configuração insegura e as respostas públicas não podem expor detalhes
// internos. CSP é estrita por padrão e CORS fica desligado.

func TestT1ConfigFailClosed(t *testing.T) {
	t.Run("openai sem api key", func(t *testing.T) {
		t.Setenv("APP_ENV", "development")
		t.Setenv("LLM_PROVIDER", "openai")
		t.Setenv("LLM_MODEL", "gpt-test")
		t.Setenv("LLM_API_KEY", "")
		if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "LLM_API_KEY") {
			t.Fatalf("configuração openai sem chave deveria falhar, veio: %v", err)
		}
	})

	t.Run("cors curinga rejeitado", func(t *testing.T) {
		t.Setenv("APP_ENV", "development")
		t.Setenv("LLM_PROVIDER", "offline")
		t.Setenv("DEV_CORS_ORIGIN", "*")
		if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "origem exata") {
			t.Fatalf("DEV_CORS_ORIGIN=* deveria falhar, veio: %v", err)
		}
	})

	t.Run("cors rejeitado em producao", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("LLM_PROVIDER", "offline")
		t.Setenv("COOKIE_SECURE", "true")
		t.Setenv("DEV_CORS_ORIGIN", "http://localhost:5173")
		if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "produção") {
			t.Fatalf("CORS de dev em produção deveria falhar, veio: %v", err)
		}
	})

	t.Run("csp invalido", func(t *testing.T) {
		t.Setenv("APP_ENV", "development")
		t.Setenv("LLM_PROVIDER", "offline")
		t.Setenv("FRONT_CSP_MODE", "unsafe")
		if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "FRONT_CSP_MODE") {
			t.Fatalf("FRONT_CSP_MODE inválido deveria falhar, veio: %v", err)
		}
	})

	t.Run("provider whatsapp invalido", func(t *testing.T) {
		t.Setenv("APP_ENV", "development")
		t.Setenv("LLM_PROVIDER", "offline")
		t.Setenv("WHATSAPP_PROVIDER", "telegram")
		if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "WHATSAPP_PROVIDER") {
			t.Fatalf("provider inválido deveria falhar, veio: %v", err)
		}
	})

	t.Run("producao exige cookie seguro por padrao", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("LLM_PROVIDER", "offline")
		t.Setenv("COOKIE_SECURE", "true")
		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("configuração de produção: %v", err)
		}
		if !cfg.Admin.CookieSecure {
			t.Fatal("produção deveria manter cookie Secure")
		}
		if cfg.LLM.Provider != "offline" {
			t.Fatalf("provider inesperado: %s", cfg.LLM.Provider)
		}
	})
}

func TestT1HealthHeadersAndCSP(t *testing.T) {
	s := newStack(t, stackOptions{})
	client := &http.Client{Timeout: 5 * time.Second}

	get := func(path string) (*http.Response, string) {
		t.Helper()
		resp, err := client.Get(s.http.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, string(body)
	}

	resp, body := get("/healthz")
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(body) != "ok" {
		t.Fatalf("/healthz = %d %q", resp.StatusCode, body)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q", got)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("CSP de health = %q", csp)
	}

	resp, _ = get("/readyz")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/readyz = %d", resp.StatusCode)
	}
	resp, body = get("/version")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"version":"security-test"`) {
		t.Fatalf("/version = %d %s", resp.StatusCode, body)
	}
	if strings.Contains(strings.ToLower(body), "password") || strings.Contains(strings.ToLower(body), "secret") {
		t.Fatalf("/version expôs detalhe interno: %s", body)
	}

	resp, _ = get("/api/openapi.yaml")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/api/openapi.yaml = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Fatalf("CSP do OpenAPI = %q", got)
	}

	resp, body = get("/admin/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/admin/ = %d", resp.StatusCode)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("CSP do painel não é estrita: %q", csp)
	}
	if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "cdn.tailwindcss.com") {
		t.Fatalf("CSP estrita liberou CDN/unsafe-inline: %q", csp)
	}
	if strings.Contains(body, "{{") || strings.Contains(body, "template") {
		t.Fatalf("painel parece renderizado no servidor: %s", truncateForTest(body, 120))
	}
}

func TestT1CORSDisabledAndUnauthenticated(t *testing.T) {
	s := newStack(t, stackOptions{})
	client := &http.Client{Timeout: 5 * time.Second}

	req, _ := http.NewRequest(http.MethodOptions, s.http.URL+"/api/orders", nil)
	req.Header.Set("Origin", "http://evil.example")
	req.Header.Set("Access-Control-Request-Method", "GET")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("OPTIONS: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("preflight com CORS desligado = %d %s", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("CORS deveria estar desligado, veio ACAO=%q", got)
	}
	if !strings.Contains(string(body), `"code":"cors_denied"`) {
		t.Fatalf("código de erro inesperado: %s", body)
	}

	resp, err = client.Get(s.http.URL + "/api/orders")
	if err != nil {
		t.Fatalf("GET /api/orders: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(body), `"code":"unauthenticated"`) {
		t.Fatalf("GET sem sessão = %d %s", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("API deveria ser no-store, veio %q", got)
	}
}

func TestT1ReadinessDetectsClosedDatabase(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "closed.db"), store.Options{})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("fechar store: %v", err)
	}
	api, err := adminapi.New(adminapi.Options{
		Config:  config.Config{AppEnv: "test", Location: time.UTC, Web: config.WebConfig{Embed: true, CSPMode: "strict"}},
		Store:   st,
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Version: "closed-db",
	})
	if err != nil {
		t.Fatalf("adminapi.New: %v", err)
	}
	defer api.Close()
	srv := httptest.NewServer(api.Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), "unhealthy") {
		t.Fatalf("healthz com banco fechado = %d %s", resp.StatusCode, body)
	}
}

func truncateForTest(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
