package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"deliverybot/internal/domain"
)

// RuntimeLLMConfig contém a configuração persistida do provedor. A chave
// permanece cifrada e nunca deve ser retornada diretamente pela Admin API.
type RuntimeLLMConfig struct {
	Provider         string
	BaseURL          string
	Model            string
	APIKeyCiphertext string
	Version          int64
	UpdatedBy        int64
	UpdatedAt        time.Time
}

func (s *Store) GetRuntimeLLMConfig(ctx context.Context) (*RuntimeLLMConfig, error) {
	var out RuntimeLLMConfig
	var updatedAt string
	err := s.db.QueryRowContext(ctx, `
		SELECT provider, base_url, model, api_key_ciphertext, version, updated_by, updated_at
		FROM llm_provider_config WHERE id = 1`,
	).Scan(&out.Provider, &out.BaseURL, &out.Model, &out.APIKeyCiphertext, &out.Version, &out.UpdatedBy, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: ler configuração LLM: %w", err)
	}
	out.UpdatedAt = parseTS(updatedAt)
	return &out, nil
}

func (s *Store) SaveRuntimeLLMConfig(ctx context.Context, in RuntimeLLMConfig, expectedVersion, userID int64, now time.Time) (*RuntimeLLMConfig, error) {
	if userID <= 0 {
		return nil, domain.Invalid("updated_by", "administrador inválido")
	}
	if expectedVersion < 0 {
		return nil, domain.Invalid("expected_version", "versão inválida")
	}
	if expectedVersion == 0 {
		res, err := s.db.ExecContext(ctx, `
			INSERT INTO llm_provider_config (id, provider, base_url, model, api_key_ciphertext, version, updated_by, updated_at)
			VALUES (1, ?, ?, ?, ?, 1, ?, ?)
			ON CONFLICT(id) DO NOTHING`,
			in.Provider, in.BaseURL, in.Model, in.APIKeyCiphertext, userID, ts(now))
		if err != nil {
			return nil, fmt.Errorf("store: salvar configuração LLM: %w", err)
		}
		if err := checkVersion(res); err != nil {
			return nil, err
		}
	} else {
		res, err := s.db.ExecContext(ctx, `
			UPDATE llm_provider_config
			SET provider = ?, base_url = ?, model = ?, api_key_ciphertext = ?,
			    version = version + 1, updated_by = ?, updated_at = ?
			WHERE id = 1 AND version = ?`,
			in.Provider, in.BaseURL, in.Model, in.APIKeyCiphertext, userID, ts(now), expectedVersion)
		if err != nil {
			return nil, fmt.Errorf("store: salvar configuração LLM: %w", err)
		}
		if err := checkVersion(res); err != nil {
			return nil, err
		}
	}
	return s.GetRuntimeLLMConfig(ctx)
}
