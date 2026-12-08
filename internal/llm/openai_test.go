package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOpenAICompatibleDeepSeekAndOllama(t *testing.T) {
	t.Run("deepseek envia bearer e parseia tool_calls", func(t *testing.T) {
		var gotAuth, gotPath, gotModel string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			gotPath = r.URL.Path
			var req openAIRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode req: %v", err)
			}
			gotModel = req.Model
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"id":"ds-1",
				"model":"deepseek-chat",
				"choices":[{"index":0,"message":{"role":"assistant","content":"","tool_calls":[{"id":"tc1","type":"function","function":{"name":"buscar_cardapio","arguments":"{\"consulta\":\"pizza\"}"}}]},"finish_reason":"tool_calls"}],
				"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30}
			}`))
		}))
		defer srv.Close()

		p, err := NewOpenAI(OpenAIOptions{
			ProviderName: "deepseek",
			BaseURL:      srv.URL + "/v1",
			APIKey:       "sk-deepseek-test",
			Model:        "deepseek-chat",
			Timeout:      5 * time.Second,
		})
		if err != nil {
			t.Fatalf("NewOpenAI: %v", err)
		}
		if p.Name() != "deepseek" || p.Model() != "deepseek-chat" {
			t.Fatalf("Name/Model = %q / %q", p.Name(), p.Model())
		}
		resp, err := p.Chat(context.Background(), Request{
			System:   "Você é um atendente.",
			Messages: []Message{{Role: "user", Content: "tem pizza?"}},
			Tools:    []Tool{{Type: "function", Function: ToolFunction{Name: "buscar_cardapio"}}},
		})
		if err != nil {
			t.Fatalf("Chat: %v", err)
		}
		if gotAuth != "Bearer sk-deepseek-test" || gotPath != "/v1/chat/completions" || gotModel != "deepseek-chat" {
			t.Fatalf("request inesperado: auth=%q path=%q model=%q", gotAuth, gotPath, gotModel)
		}
		if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Function.Name != "buscar_cardapio" {
			t.Fatalf("tool_calls = %+v", resp.ToolCalls)
		}
	})

	t.Run("ollama local funciona sem api key", func(t *testing.T) {
		var gotAuth string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"id":"ol-1",
				"model":"llama3.2",
				"choices":[{"index":0,"message":{"role":"assistant","content":"Olá! Posso ajudar?"},"finish_reason":"stop"}],
				"usage":{"prompt_tokens":12,"completion_tokens":6,"total_tokens":18}
			}`))
		}))
		defer srv.Close()

		p, err := NewOpenAI(OpenAIOptions{
			ProviderName: "ollama",
			BaseURL:      srv.URL + "/v1",
			APIKey:       "",
			Model:        "llama3.2",
			Timeout:      5 * time.Second,
		})
		if err != nil {
			t.Fatalf("NewOpenAI ollama: %v", err)
		}
		if p.Name() != "ollama" {
			t.Fatalf("Name = %q, quer ollama", p.Name())
		}
		resp, err := p.Chat(context.Background(), Request{
			Messages: []Message{{Role: "user", Content: "oi"}},
		})
		if err != nil {
			t.Fatalf("Chat ollama: %v", err)
		}
		if gotAuth != "" {
			t.Fatalf("não deveria enviar Authorization sem chave, enviou %q", gotAuth)
		}
		if resp.Content != "Olá! Posso ajudar?" || resp.Usage.TotalTokens != 18 {
			t.Fatalf("resp inesperada: %+v", resp)
		}
	})
}
