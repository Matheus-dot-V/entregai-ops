package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OpenAIOptions configura o provedor compatível com OpenAI (OpenAI, DeepSeek, Ollama, etc.).
type OpenAIOptions struct {
	ProviderName string
	BaseURL      string
	APIKey       string
	Model        string
	Timeout      time.Duration
	MaxTokens    int
	Temperature  float64
	HTTPClient   *http.Client
}

// OpenAI implementa Provider contra /chat/completions.
type OpenAI struct {
	name    string
	baseURL string
	apiKey  string
	model   string
	maxTok  int
	temp    float64
	client  *http.Client
}

// NewOpenAI cria o provedor. A chave pode ficar vazia apenas para servidores
// locais compatíveis que não exigem autenticação.
func NewOpenAI(opts OpenAIOptions) (*OpenAI, error) {
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		return nil, errors.New("llm: base URL vazia")
	}
	if opts.Model == "" {
		return nil, errors.New("llm: modelo vazio")
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 45 * time.Second
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: opts.Timeout}
	}
	name := strings.TrimSpace(opts.ProviderName)
	if name == "" {
		name = "openai"
	}
	return &OpenAI{
		name:    name,
		baseURL: base,
		apiKey:  opts.APIKey,
		model:   opts.Model,
		maxTok:  opts.MaxTokens,
		temp:    opts.Temperature,
		client:  client,
	}, nil
}

// Name implementa Provider.
func (o *OpenAI) Name() string { return o.name }

// Model implementa Provider.
func (o *OpenAI) Model() string { return o.model }

type openAIRequest struct {
	Model       string       `json:"model"`
	Messages    []apiMessage `json:"messages"`
	Tools       []Tool       `json:"tools,omitempty"`
	ToolChoice  string       `json:"tool_choice,omitempty"`
	MaxTokens   int          `json:"max_tokens,omitempty"`
	Temperature float64      `json:"temperature,omitempty"`
}

type apiMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	Name       string     `json:"name,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

type openAIResponse struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Index   int        `json:"index"`
		Message apiMessage `json:"message"`
		Reason  string     `json:"finish_reason"`
	} `json:"choices"`
	Usage Usage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    any    `json:"code"`
	} `json:"error,omitempty"`
}

// Chat implementa Provider.
func (o *OpenAI) Chat(ctx context.Context, req Request) (Response, error) {
	msgs := make([]apiMessage, 0, len(req.Messages)+1)
	if strings.TrimSpace(req.System) != "" {
		msgs = append(msgs, apiMessage{Role: "system", Content: req.System})
	}
	for _, m := range req.Messages {
		msgs = append(msgs, apiMessage{
			Role: m.Role, Content: m.Content, Name: m.Name,
			ToolCallID: m.ToolCallID, ToolCalls: m.ToolCalls,
		})
	}
	maxTok := req.MaxTokens
	if maxTok <= 0 {
		maxTok = o.maxTok
	}
	temp := req.Temperature
	if temp == 0 {
		temp = o.temp
	}
	body, err := json.Marshal(openAIRequest{
		Model:       o.model,
		Messages:    msgs,
		Tools:       req.Tools,
		ToolChoice:  toolChoice(req.Tools),
		MaxTokens:   maxTok,
		Temperature: temp,
	})
	if err != nil {
		return Response{}, fmt.Errorf("llm: serializar requisição: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Response{}, fmt.Errorf("llm: criar requisição: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if o.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+o.apiKey)
	}
	resp, err := o.client.Do(httpReq)
	if err != nil {
		return Response{}, fmt.Errorf("llm: chamada falhou: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return Response{}, fmt.Errorf("llm: ler resposta: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Não devolve o corpo inteiro: pode conter detalhes internos.
		return Response{}, fmt.Errorf("llm: provedor respondeu HTTP %d", resp.StatusCode)
	}
	var parsed openAIResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Response{}, fmt.Errorf("llm: JSON inválido do provedor: %w", err)
	}
	if parsed.Error != nil {
		return Response{}, fmt.Errorf("llm: erro do provedor: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return Response{}, errors.New("llm: resposta sem escolhas")
	}
	choice := parsed.Choices[0]
	content := strings.TrimSpace(choice.Message.Content)
	var calls []ToolCall
	for _, c := range choice.Message.ToolCalls {
		if c.Type == "" {
			c.Type = "function"
		}
		calls = append(calls, c)
	}
	model := parsed.Model
	if model == "" {
		model = o.model
	}
	return Response{
		Content:      content,
		ToolCalls:    calls,
		Usage:        parsed.Usage,
		Model:        model,
		FinishReason: choice.Reason,
	}, nil
}

func toolChoice(tools []Tool) string {
	if len(tools) == 0 {
		return ""
	}
	return "auto"
}
