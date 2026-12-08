package llm

import (
	"context"
	"strings"
	"unicode/utf8"

	"deliverybot/internal/text"
)

// Offline é um provedor determinístico para desenvolvimento e testes. Ele não
// conhece preços nem estados: apenas conversa e devolve o fallback quando não
// entende, deixando toda decisão de negócio para o código.
type Offline struct{}

// Name implementa Provider.
func (Offline) Name() string { return "offline" }

// Model implementa Provider.
func (Offline) Model() string { return "offline-rules" }

// Chat implementa Provider.
func (Offline) Chat(_ context.Context, req Request) (Response, error) {
	last := ""
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "user" {
			last = req.Messages[i].Content
			break
		}
	}
	norm := text.Normalize(last)
	reply := ""
	switch {
	case norm == "":
		reply = req.Fallback
	case containsAny(norm, "oi", "ola", "bom dia", "boa tarde", "boa noite", "e ai"):
		reply = "Olá! Posso te mostrar o cardápio, montar seu carrinho, calcular a entrega e acompanhar seu pedido. O que você gostaria de fazer?"
	case containsAny(norm, "obrigad", "valeu", "agradeco"):
		reply = "De nada! Se precisar de mais alguma coisa, é só chamar."
	case containsAny(norm, "tudo bem", "como vai", "como voce esta"):
		reply = "Tudo ótimo, obrigado! Como posso ajudar com seu pedido hoje?"
	default:
		reply = req.Fallback
	}
	if reply == "" {
		reply = "Posso te ajudar com o cardápio, seu carrinho ou a entrega. O que você gostaria de fazer?"
	}
	reply = strings.TrimSpace(reply)
	return Response{
		Content: reply,
		Usage: Usage{
			PromptTokens:     estimateTokens(req.System) + estimateTokens(last),
			CompletionTokens: estimateTokens(reply),
			TotalTokens:      estimateTokens(req.System) + estimateTokens(last) + estimateTokens(reply),
		},
		Model:        "offline-rules",
		FinishReason: "stop",
	}, nil
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func estimateTokens(s string) int {
	n := utf8.RuneCountInString(s)
	if n == 0 {
		return 0
	}
	return n/4 + 1
}
