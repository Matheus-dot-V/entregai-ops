package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"deliverybot/internal/domain"
)

func TestRuntimeLLMConfigVersionedPersistence(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t, filepath.Join(t.TempDir(), "bot.db"))
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	result, err := st.DB().ExecContext(ctx, `
		INSERT INTO users (email, name, password_hash, role, active, created_at, updated_at)
		VALUES ('admin@test.local', 'Admin', 'hash', 'admin', 1, ?, ?)`,
		ts(now), ts(now))
	if err != nil {
		t.Fatal(err)
	}
	userID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}

	empty, err := st.GetRuntimeLLMConfig(ctx)
	if err != nil || empty != nil {
		t.Fatalf("configuração inicial = %#v, %v", empty, err)
	}
	saved, err := st.SaveRuntimeLLMConfig(ctx, RuntimeLLMConfig{
		Provider: "openai-compatible", BaseURL: "http://localhost:8000/v1",
		Model: "local", APIKeyCiphertext: "ciphertext",
	}, 0, userID, now)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Version != 1 || saved.APIKeyCiphertext != "ciphertext" {
		t.Fatalf("configuração salva = %+v", saved)
	}
	if _, err := st.SaveRuntimeLLMConfig(ctx, RuntimeLLMConfig{Provider: "offline"}, 0, userID, now); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("versão antiga = %v, quer conflito", err)
	}
	updated, err := st.SaveRuntimeLLMConfig(ctx, RuntimeLLMConfig{
		Provider: "ollama", BaseURL: "http://127.0.0.1:11434/v1", Model: "llama3.2",
	}, saved.Version, userID, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 || updated.Provider != "ollama" || updated.APIKeyCiphertext != "" {
		t.Fatalf("configuração atualizada = %+v", updated)
	}
}
