package main

import (
	"context"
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

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "bot.db"), store.Options{})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("store.Close: %v", err)
		}
	})
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatalf("store.Migrate: %v", err)
	}
	return st
}

func newTestHandler(t *testing.T, st *store.Store) http.Handler {
	t.Helper()
	api, err := adminapi.New(adminapi.Options{
		Config: config.Config{
			AppEnv:   "test",
			Location: time.UTC,
			Admin: config.AdminConfig{
				CookieName: "test_session", SessionTTL: time.Hour,
				StepUpTTL: 5 * time.Minute, LoginMaxAttempts: 5, LoginWindow: 15 * time.Minute,
				APIRatePerMinute: 1000, APIRateBurst: 100,
			},
			Bot: config.BotConfig{ReceiptsDir: t.TempDir()},
		},
		Store:  st,
		Logger: slog.Default(),
	})
	if err != nil {
		t.Fatalf("adminapi.New: %v", err)
	}
	t.Cleanup(api.Close)
	return api.Handler()
}

func TestHealthz(t *testing.T) {
	st := newTestStore(t)
	handler := newTestHandler(t, st)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer 200; body=%q", rec.Code, rec.Body.String())
	}
	if strings.TrimSpace(rec.Body.String()) != "ok" {
		t.Fatalf("body = %q, quer ok", rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
}

func TestHealthzMethodAndNotFound(t *testing.T) {
	st := newTestStore(t)
	handler := newTestHandler(t, st)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/healthz", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz = %d, quer 405", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nao-existe", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /nao-existe = %d, quer 404", rec.Code)
	}
}

func TestHealthzUnhealthyWhenDatabaseClosed(t *testing.T) {
	st := newTestStore(t)
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	handler := newTestHandler(t, st)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, quer 503; body=%q", rec.Code, rec.Body.String())
	}
}

func TestNewLLMProviders(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		baseURL  string
		apiKey   string
		model    string
		wantName string
	}{
		{"offline", "offline", "", "", "", "offline"},
		{"deepseek", "deepseek", "https://api.deepseek.com/v1", "sk-test", "deepseek-chat", "deepseek"},
		{"nvidia", "nvidia", "https://integrate.api.nvidia.com/v1", "nvapi-test", "nvidia/nemotron-3.5-lightning-30b-a3b", "nvidia"},
		{"ollama", "ollama", "http://127.0.0.1:11434/v1", "", "llama3.2", "ollama"},
		{"lmstudio", "lmstudio", "http://127.0.0.1:1234/v1", "", "local-model", "lmstudio"},
		{"groq", "groq", "https://api.groq.com/openai/v1", "gsk-test", "llama-3.3-70b-versatile", "groq"},
		{"openrouter", "openrouter", "https://openrouter.ai/api/v1", "or-test", "openai/gpt-4o-mini", "openrouter"},
		{"openai-compatible", "openai-compatible", "http://127.0.0.1:8000/v1", "", "qwen2.5", "openai-compatible"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := newLLM(config.Config{
				LLM: config.LLMConfig{
					Provider: tc.provider, BaseURL: tc.baseURL,
					APIKey: tc.apiKey, Model: tc.model, Timeout: 5 * time.Second,
				},
			})
			if err != nil {
				t.Fatalf("newLLM(%s): %v", tc.provider, err)
			}
			if p.Name() != tc.wantName {
				t.Fatalf("Name() = %q, quer %q", p.Name(), tc.wantName)
			}
		})
	}
	if _, err := newLLM(config.Config{LLM: config.LLMConfig{Provider: "invalido"}}); err == nil {
		t.Fatal("esperava erro para provider invalido")
	}
}
