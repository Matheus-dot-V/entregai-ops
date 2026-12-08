// Package llm abstrai o provedor de linguagem. O provedor offline é
// determinístico e não inventa fatos; o provedor openai implementa a API
// Chat Completions com tool calling.
package llm

import (
	"context"
	"encoding/json"
)

// Message é uma mensagem no formato Chat Completions.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	Name       string     `json:"name,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

// ToolCall é uma chamada de ferramenta pedida pelo modelo.
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

// FunctionCall contém nome e argumentos JSON.
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool descreve uma ferramenta disponível.
type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

// ToolFunction é o schema da ferramenta.
type ToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// Request é uma chamada ao modelo.
type Request struct {
	System      string
	Messages    []Message
	Tools       []Tool
	MaxTokens   int
	Temperature float64
	Fallback    string
}

// Usage reporta tokens consumidos.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// Response é a resposta normalizada.
type Response struct {
	Content      string
	ToolCalls    []ToolCall
	Usage        Usage
	Model        string
	FinishReason string
}

// Provider é um cliente de chat.
type Provider interface {
	Name() string
	Model() string
	Chat(ctx context.Context, req Request) (Response, error)
}
