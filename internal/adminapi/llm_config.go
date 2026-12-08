package adminapi

import (
	"context"
	"net/http"
	"strings"

	"deliverybot/internal/domain"
)

type LLMConfigStatus struct {
	Provider         string `json:"provider"`
	BaseURL          string `json:"base_url"`
	Model            string `json:"model"`
	APIKeyConfigured bool   `json:"api_key_configured"`
	Version          int64  `json:"version"`
}

type LLMConfigUpdate struct {
	Provider        string `json:"provider"`
	BaseURL         string `json:"base_url"`
	Model           string `json:"model"`
	APIKey          string `json:"api_key"`
	ClearAPIKey     bool   `json:"clear_api_key"`
	ExpectedVersion int64  `json:"expected_version"`
}

type LLMConfigController interface {
	Status() LLMConfigStatus
	Update(context.Context, LLMConfigUpdate, int64) (LLMConfigStatus, error)
}

func (s *Server) handleGetLLMConfig(w http.ResponseWriter, r *http.Request) {
	if s.llmConfig == nil {
		writeError(w, http.StatusServiceUnavailable, "llm_unavailable", "configuração dinâmica de IA indisponível", nil)
		return
	}
	status := s.llmConfig.Status()
	etag(w, status.Version)
	writeData(w, http.StatusOK, status)
}

func (s *Server) handleUpdateLLMConfig(w http.ResponseWriter, r *http.Request) {
	if s.llmConfig == nil {
		writeError(w, http.StatusServiceUnavailable, "llm_unavailable", "configuração dinâmica de IA indisponível", nil)
		return
	}
	var req LLMConfigUpdate
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Provider = strings.TrimSpace(req.Provider)
	req.BaseURL = strings.TrimSpace(req.BaseURL)
	req.Model = strings.TrimSpace(req.Model)
	if req.Provider == "" || len(req.Provider) > 40 || len(req.BaseURL) > 2048 || len(req.Model) > 128 || len(req.APIKey) > 4096 {
		s.fail(w, domain.Invalid("llm_config", "provedor, URL, modelo ou chave fora do limite permitido"))
		return
	}
	if req.ClearAPIKey && req.APIKey != "" {
		s.fail(w, domain.Invalid("api_key", "não informe chave e solicitação para apagá-la ao mesmo tempo"))
		return
	}
	if req.ExpectedVersion < 0 {
		s.fail(w, domain.Invalid("expected_version", "versão inválida"))
		return
	}
	before := s.llmConfig.Status()
	if req.ExpectedVersion != before.Version {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "a configuração de IA foi alterada; recarregue", nil)
		return
	}
	principal := principalFrom(r)
	updated, err := s.llmConfig.Update(r.Context(), req, principal.User.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principal, "llm.config_update", "llm_provider_config", 1, before, updated)
	etag(w, updated.Version)
	writeData(w, http.StatusOK, updated)
}
