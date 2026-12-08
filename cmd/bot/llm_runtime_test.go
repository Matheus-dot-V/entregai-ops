package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"deliverybot/internal/adminapi"
	"deliverybot/internal/config"
	"deliverybot/internal/store"
)

func TestLLMRuntimeAppliesAndPersistsPanelConfig(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "bot.db"), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	result, err := st.DB().ExecContext(ctx, `
		INSERT INTO users (email, name, password_hash, role, active, created_at, updated_at)
		VALUES ('admin@test.local', 'Admin', 'hash', 'admin', 1, ?, ?)`,
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	userID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{LLM: config.LLMConfig{
		Provider: "offline", Timeout: 45 * time.Second, MaxTokens: 700, Temperature: 0.3,
	}}
	runtime, err := newLiveLLM(ctx, cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Name() != "offline" {
		t.Fatalf("provedor inicial = %q", runtime.Name())
	}

	request := adminapi.LLMConfigUpdate{
		Provider: "openai-compatible", BaseURL: "http://127.0.0.1:8000/v1",
		Model: "qwen-test", APIKey: "private-test-key", ExpectedVersion: 0,
	}
	status, err := runtime.Update(ctx, request, userID)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if status.Provider != request.Provider || status.Model != request.Model || !status.APIKeyConfigured || status.Version != 1 {
		t.Fatalf("status = %+v", status)
	}
	if runtime.Name() != request.Provider || runtime.Model() != request.Model {
		t.Fatalf("provedor ativo = %q/%q", runtime.Name(), runtime.Model())
	}

	stored, err := st.GetRuntimeLLMConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stored == nil || stored.APIKeyCiphertext == "" || strings.Contains(stored.APIKeyCiphertext, request.APIKey) {
		t.Fatal("a chave da API não foi cifrada antes de ser persistida")
	}

	request.APIKey = ""
	request.ExpectedVersion = status.Version
	status, err = runtime.Update(ctx, request, userID)
	if err != nil {
		t.Fatalf("Update sem reenviar chave: %v", err)
	}
	if !status.APIKeyConfigured || status.Version != 2 {
		t.Fatalf("a chave atual não foi preservada: %+v", status)
	}

	restarted, err := newLiveLLM(ctx, cfg, st)
	if err != nil {
		t.Fatalf("recarregar configuração persistida: %v", err)
	}
	if restarted.Name() != request.Provider || restarted.Model() != request.Model || !restarted.Status().APIKeyConfigured {
		t.Fatalf("configuração após reinício = %+v", restarted.Status())
	}
}
