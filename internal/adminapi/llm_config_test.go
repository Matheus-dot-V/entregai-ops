package adminapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type testLLMConfigController struct {
	status LLMConfigStatus
	apiKey string
}

func (c *testLLMConfigController) Status() LLMConfigStatus {
	return c.status
}

func (c *testLLMConfigController) Update(_ context.Context, req LLMConfigUpdate, _ int64) (LLMConfigStatus, error) {
	c.status.Provider = req.Provider
	c.status.BaseURL = req.BaseURL
	c.status.Model = req.Model
	if req.ClearAPIKey {
		c.apiKey = ""
	} else if req.APIKey != "" {
		c.apiKey = req.APIKey
	}
	c.status.APIKeyConfigured = c.apiKey != ""
	c.status.Version++
	return c.status, nil
}

func TestLLMConfigAdminStepUpAndSecretRedaction(t *testing.T) {
	env := newTestAPI(t)
	var initial struct {
		Data LLMConfigStatus `json:"data"`
	}
	env.admin.mustJSON("GET", "/api/system/llm-config", nil, "", "", http.StatusOK, &initial)
	if initial.Data.Provider != "offline" {
		t.Fatalf("provedor inicial = %q", initial.Data.Provider)
	}
	if resp, body := env.op.do("GET", "/api/system/llm-config", nil, "", "", ""); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("operador leu configuração de IA: %d %s", resp.StatusCode, body)
	}

	request := LLMConfigUpdate{
		Provider: "deepseek", BaseURL: "https://api.deepseek.com/v1",
		Model: "deepseek-chat", APIKey: "never-return-this-key", ExpectedVersion: initial.Data.Version,
	}
	if resp, body := env.admin.do("PUT", "/api/system/llm-config", request, env.admin.csrf, "", ""); resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "step_up_required") {
		t.Fatalf("alteração sem step-up = %d %s", resp.StatusCode, body)
	}
	env.admin.mustJSON("POST", "/api/auth/step-up", map[string]string{"password": "SenhaSegura!123"}, env.admin.csrf, "", http.StatusOK, nil)

	var updated struct {
		Data LLMConfigStatus `json:"data"`
	}
	response, body := env.admin.do("PUT", "/api/system/llm-config", request, env.admin.csrf, "", "")
	if response.StatusCode != http.StatusOK {
		t.Fatalf("salvar configuração = %d %s", response.StatusCode, body)
	}
	if err := json.Unmarshal(body, &updated); err != nil {
		t.Fatal(err)
	}
	if !updated.Data.APIKeyConfigured || updated.Data.Version != 1 {
		t.Fatalf("status atualizado = %+v", updated.Data)
	}
	if strings.Contains(string(body), request.APIKey) || env.llm.apiKey != request.APIKey {
		t.Fatal("resposta expôs a chave ou o controlador não recebeu a atualização")
	}
	var auditJSON string
	if err := env.st.DB().QueryRowContext(context.Background(), `
		SELECT after_json FROM audit_log WHERE action = 'llm.config_update' ORDER BY id DESC LIMIT 1`,
	).Scan(&auditJSON); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(auditJSON, request.APIKey) {
		t.Fatal("auditoria gravou a chave da API")
	}
}
