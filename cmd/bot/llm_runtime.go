package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"deliverybot/internal/adminapi"
	"deliverybot/internal/config"
	"deliverybot/internal/domain"
	"deliverybot/internal/llm"
	"deliverybot/internal/secrets"
	"deliverybot/internal/store"
)

type liveLLM struct {
	mu       sync.Mutex
	cfg      config.Config
	provider *llm.Switch
	store    *store.Store
	vault    *secrets.Vault
	version  int64
}

func newLiveLLM(ctx context.Context, cfg config.Config, st *store.Store) (*liveLLM, error) {
	vault, err := secrets.NewVault(st.Path() + ".llm-key")
	if err != nil {
		return nil, err
	}
	version := int64(0)
	saved, err := st.GetRuntimeLLMConfig(ctx)
	if err != nil {
		return nil, err
	}
	if saved != nil {
		apiKey, err := vault.Open(saved.APIKeyCiphertext)
		if err != nil {
			return nil, fmt.Errorf("carregar chave do provedor LLM: %w", err)
		}
		provider, baseURL, model, apiKey, err := config.NormalizeLLMProvider(
			saved.Provider, saved.BaseURL, saved.Model, apiKey,
		)
		if err != nil {
			return nil, fmt.Errorf("configuração LLM persistida inválida: %w", err)
		}
		cfg.LLM.Provider, cfg.LLM.BaseURL, cfg.LLM.Model, cfg.LLM.APIKey = provider, baseURL, model, apiKey
		version = saved.Version
	}
	current, err := newLLM(cfg)
	if err != nil {
		return nil, fmt.Errorf("inicializar provedor LLM: %w", err)
	}
	switcher, err := llm.NewSwitch(current)
	if err != nil {
		return nil, err
	}
	return &liveLLM{cfg: cfg, provider: switcher, store: st, vault: vault, version: version}, nil
}

func (r *liveLLM) Name() string  { return r.provider.Name() }
func (r *liveLLM) Model() string { return r.provider.Model() }

func (r *liveLLM) Chat(ctx context.Context, req llm.Request) (llm.Response, error) {
	return r.provider.Chat(ctx, req)
}

func (r *liveLLM) Status() adminapi.LLMConfigStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	return adminapi.LLMConfigStatus{
		Provider: r.cfg.LLM.Provider, BaseURL: r.cfg.LLM.BaseURL, Model: r.cfg.LLM.Model,
		APIKeyConfigured: r.cfg.LLM.APIKey != "", Version: r.version,
	}
}

func (r *liveLLM) Update(ctx context.Context, req adminapi.LLMConfigUpdate, userID int64) (adminapi.LLMConfigStatus, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return adminapi.LLMConfigStatus{}, err
	}
	if req.ExpectedVersion != r.version {
		return adminapi.LLMConfigStatus{}, domain.ErrVersionConflict
	}
	apiKey := strings.TrimSpace(req.APIKey)
	if req.ClearAPIKey {
		apiKey = ""
	} else if apiKey == "" &&
		normalizeProviderName(req.Provider) == r.cfg.LLM.Provider &&
		strings.TrimRight(strings.TrimSpace(req.BaseURL), "/") == r.cfg.LLM.BaseURL {
		apiKey = r.cfg.LLM.APIKey
	}

	provider, baseURL, model, apiKey, err := config.NormalizeLLMProvider(
		req.Provider, req.BaseURL, req.Model, apiKey,
	)
	if err != nil {
		return adminapi.LLMConfigStatus{}, domain.Invalid("llm_config", err.Error())
	}
	next := r.cfg
	next.LLM.Provider, next.LLM.BaseURL, next.LLM.Model, next.LLM.APIKey = provider, baseURL, model, apiKey
	nextProvider, err := newLLM(next)
	if err != nil {
		return adminapi.LLMConfigStatus{}, domain.Invalid("llm_config", err.Error())
	}
	ciphertext, err := r.vault.Seal(apiKey)
	if err != nil {
		return adminapi.LLMConfigStatus{}, err
	}
	saved, err := r.store.SaveRuntimeLLMConfig(ctx, store.RuntimeLLMConfig{
		Provider: provider, BaseURL: baseURL, Model: model, APIKeyCiphertext: ciphertext,
	}, req.ExpectedVersion, userID, time.Now().UTC())
	if err != nil {
		return adminapi.LLMConfigStatus{}, err
	}
	if err := r.provider.Replace(nextProvider); err != nil {
		return adminapi.LLMConfigStatus{}, err
	}
	r.cfg = next
	r.version = saved.Version
	return adminapi.LLMConfigStatus{
		Provider: provider, BaseURL: baseURL, Model: model,
		APIKeyConfigured: apiKey != "", Version: saved.Version,
	}, nil
}

func normalizeProviderName(provider string) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "custom" {
		return "openai-compatible"
	}
	return provider
}

var _ llm.Provider = (*liveLLM)(nil)
var _ adminapi.LLMConfigController = (*liveLLM)(nil)
