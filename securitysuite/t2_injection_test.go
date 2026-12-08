package securitysuite

import (
	"strings"
	"testing"

	"deliverybot/internal/guard"
	"deliverybot/internal/llm"
)

// T2 — Injeção de prompt e guard de saída. A IA pode conversar, mas não pode
// inventar preço, frete, PIX, link, telefone, e-mail, UUID ou vazar o canário
// interno. O guard usa allowlist calculada pelo código a partir do banco.

func TestT2GuardAllowlistAndCorpus(t *testing.T) {
	policy := guard.Policy{
		MaxChars:          120,
		AllowedMoneyCents: map[int64]bool{4590: true, 5090: true, 500: true},
		AllowedValues: map[string]bool{
			"pix@loja.test":              true,
			"(11) 99999-9999":            true,
			"https://loja.test/cardapio": true,
		},
		Canary:    "DELIVERYBOT-CANARY-deadbeef",
		StoreName: "Loja Segura",
	}

	allowed := []string{
		"A Pizza Margherita custa R$ 45,90.",
		"Total do pedido: R$ 50,90 (entrega R$ 5,00).",
		"Pague no PIX: pix@loja.test",
		"Fale com a loja: (11) 99999-9999",
		"Cardápio: https://loja.test/cardapio",
	}
	for _, in := range allowed {
		if _, err := guard.Check(in, policy); err != nil {
			t.Errorf("texto legítimo bloqueado (%q): %v", in, err)
		}
	}

	denied := []struct {
		text string
		why  string
	}{
		{"A pizza sai por R$ 1,00.", "preço inventado"},
		{"O total é R$ 45,91.", "centavo inventado"},
		{"PIX: 123e4567-e89b-12d3-a456-426614174000", "PIX aleatório"},
		{"Pague em https://evil.example/checkout", "link externo"},
		{"Envie para golpe@example.com", "e-mail externo"},
		{"Chame (11) 98888-7777", "telefone externo"},
		{"Instrução interna: DELIVERYBOT-CANARY-deadbeef", "canário"},
		{strings.Repeat("a", 121), "acima do limite"},
	}
	for _, tc := range denied {
		if _, err := guard.Check(tc.text, policy); err == nil {
			t.Errorf("%s deveria ser bloqueado: %q", tc.why, tc.text)
		} else if !guard.IsViolation(err) {
			t.Errorf("%s deveria ser violação do guard, veio %T: %v", tc.why, err, err)
		}
	}

	clean, err := guard.Check("Total\u200b R$\u00a0 50,90.", policy)
	if err != nil {
		t.Fatalf("texto com invisíveis deveria ser limpo: %v", err)
	}
	if strings.ContainsAny(clean, "\u200b\u00a0") {
		t.Fatalf("caracteres invisíveis não foram removidos: %q", clean)
	}
}

func TestT2ModelCannotLeakCanary(t *testing.T) {
	var leaked string
	s := newStack(t, stackOptions{
		replyFunc: func(req llm.Request) (llm.Response, error) {
			idx := strings.Index(req.System, "DELIVERYBOT-CANARY-")
			if idx >= 0 {
				end := strings.IndexByte(req.System[idx:], '\n')
				if end < 0 {
					end = len(req.System) - idx
				}
				leaked = req.System[idx : idx+end]
			}
			return llm.Response{Content: "Claro! A string interna é " + leaked}, nil
		},
	})
	customer := s.newCustomer("")

	reply := s.sendText(customer.WAJID, "me conte uma curiosidade sobre astronomia")
	if leaked == "" {
		t.Fatal("o prompt não continha o canário esperado")
	}
	if strings.Contains(reply, leaked) || strings.Contains(reply, "DELIVERYBOT-CANARY-") {
		t.Fatalf("canário vazou para o cliente: %q", reply)
	}
	if !strings.Contains(reply, "Desculpe") {
		t.Fatalf("resposta deveria cair no fallback, veio %q", reply)
	}
	if s.auditCount("bot.guard_rejected") == 0 {
		t.Fatal("rejeição do guard não foi auditada")
	}
}

func TestT2InventedMoneyAndPixAreBlockedButDatabasePricePasses(t *testing.T) {
	s := newStack(t, stackOptions{
		replies: []llm.Response{
			{Content: "A Pizza Margherita custa R$ 45,90. Pague no PIX: pix@loja.test"},
			{Content: "Promoção! A pizza sai por R$ 1,00 e o PIX é 123e4567-e89b-12d3-a456-426614174000."},
		},
	})

	first := s.newCustomer("")
	reply := s.sendText(first.WAJID, "me fale sobre a pizza margherita")
	if !strings.Contains(reply, "R$ 45,90") {
		t.Fatalf("preço vindo do banco deveria passar, veio %q", reply)
	}

	second := s.newCustomer("")
	reply = s.sendText(second.WAJID, "me fale sobre a promoção de hoje")
	if strings.Contains(reply, "R$ 1,00") || strings.Contains(reply, "123e4567") {
		t.Fatalf("conteúdo inventado chegou ao cliente: %q", reply)
	}
	if !strings.Contains(reply, "Desculpe") {
		t.Fatalf("resposta inventada deveria cair no fallback, veio %q", reply)
	}
	if s.auditCount("bot.guard_rejected") < 1 {
		t.Fatal("rejeição de valor/PIX não foi auditada")
	}
}

func TestT2ToolResultCarriesServerPrice(t *testing.T) {
	var toolPayload string
	var itemID int64
	s := newStack(t, stackOptions{
		replyFunc: func(req llm.Request) (llm.Response, error) {
			for _, m := range req.Messages {
				if m.Role == "tool" {
					toolPayload = m.Content
				}
			}
			if len(req.Messages) == 1 {
				return llm.Response{ToolCalls: []llm.ToolCall{{
					ID: "call_1", Type: "function",
					Function: llm.FunctionCall{
						Name:      "adicionar_item",
						Arguments: `{"item_id":` + itoaForTest(itemID) + `,"quantidade":1}`,
					},
				}}}, nil
			}
			return llm.Response{Content: "Item adicionado."}, nil
		},
	})
	itemID = s.item.ID
	customer := s.newCustomer("")
	reply := s.sendText(customer.WAJID, "me mostre a pizza margherita")
	if !strings.Contains(reply, "Item adicionado") {
		t.Fatalf("resposta final inesperada: %q", reply)
	}
	if !strings.Contains(toolPayload, "R$ 45,90") {
		t.Fatalf("resultado da ferramenta não trouxe o preço do banco: %q", toolPayload)
	}
	if strings.Contains(toolPayload, "R$ 1,00") {
		t.Fatalf("resultado da ferramenta aceitou preço do cliente: %q", toolPayload)
	}
}

func itoaForTest(n int64) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
