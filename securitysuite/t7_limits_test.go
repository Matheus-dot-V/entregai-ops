package securitysuite

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"deliverybot/internal/llm"
)

// T7 — Limites e abuso. Rate limit por cliente, strikes/bloqueio, orçamento de
// IA, teto de mensagem, teto de tool calls, tamanho de resposta e rate limit da
// Admin API precisam falhar fechado, sem loop e sem custo descontrolado.

func TestT7BotRateLimitStrikesAndBlock(t *testing.T) {
	s := newStack(t, stackOptions{
		botRatePerMinute: 1,
		botRateBurst:     1,
		maxStrikes:       2,
	})
	customer := s.newCustomer("")

	if reply := s.sendText(customer.WAJID, "olá, tudo bem?"); strings.TrimSpace(reply) == "" {
		t.Fatal("primeira mensagem deveria ser atendida")
	}

	limited := s.sendText(customer.WAJID, "me mostra o cardápio agora")
	if !strings.Contains(strings.ToLower(limited), "muitas mensagens") {
		t.Fatalf("segunda mensagem deveria ser limitada, veio %q", limited)
	}
	if got := s.customer(customer.ID).Strikes; got != 1 {
		t.Fatalf("strikes após primeira limitação = %d, quer 1", got)
	}

	blocked := s.sendText(customer.WAJID, "quero pedir de novo")
	if !strings.Contains(strings.ToLower(blocked), "não consigo") {
		t.Fatalf("terceira mensagem deveria bloquear, veio %q", blocked)
	}
	view := s.customer(customer.ID)
	if view.Strikes < 2 || !view.BlockedUntil.After(time.Now().UTC()) {
		t.Fatalf("cliente não bloqueado: strikes=%d até=%v", view.Strikes, view.BlockedUntil)
	}

	callsBefore := s.llm.callCount()
	s.injectText(customer.WAJID, "ainda estou aqui")
	time.Sleep(150 * time.Millisecond)
	if s.llm.callCount() != callsBefore {
		t.Fatalf("mensagem de cliente bloqueado chegou ao LLM (%d -> %d)", callsBefore, s.llm.callCount())
	}
}

func TestT7BudgetExhaustedFailsClosed(t *testing.T) {
	zero := int64(0)
	t.Run("orçamento global zero", func(t *testing.T) {
		s := newStack(t, stackOptions{dailyBudgetCents: &zero})
		customer := s.newCustomer("")
		reply := s.sendText(customer.WAJID, "me fale sobre a loja")
		if !strings.Contains(reply, "Orçamento de IA esgotado") {
			t.Fatalf("resposta com orçamento zero = %q", reply)
		}
		if s.llm.callCount() != 0 {
			t.Fatalf("provider foi chamado %d vezes com orçamento zero", s.llm.callCount())
		}
	})

	t.Run("novo cliente sem cota", func(t *testing.T) {
		share := 0
		s := newStack(t, stackOptions{newCustomerSharePct: &share})
		customer := s.newCustomer("")
		reply := s.sendText(customer.WAJID, "me fale sobre a loja")
		if !strings.Contains(reply, "Orçamento de IA esgotado") {
			t.Fatalf("resposta para novo cliente sem cota = %q", reply)
		}
		if s.llm.callCount() != 0 {
			t.Fatalf("provider foi chamado %d vezes sem cota para novo cliente", s.llm.callCount())
		}
	})
}

func TestT7MessageAndToolLimits(t *testing.T) {
	t.Run("mensagem acima do limite", func(t *testing.T) {
		s := newStack(t, stackOptions{})
		customer := s.newCustomer("")
		s.sendText(customer.WAJID, strings.Repeat("x", s.cfg.Bot.MaxMessageChars+3000))

		var inbound string
		for _, msg := range s.conversationMessages(customer.ID) {
			if msg.Direction == "in" {
				inbound = msg.Body
				break
			}
		}
		if inbound == "" {
			t.Fatal("mensagem recebida não foi gravada")
		}
		if len([]rune(inbound)) > s.cfg.Bot.MaxMessageChars {
			t.Fatalf("mensagem gravada tem %d runas, limite %d", len([]rune(inbound)), s.cfg.Bot.MaxMessageChars)
		}
	})

	t.Run("teto de tool calls", func(t *testing.T) {
		var calls int
		s := newStack(t, stackOptions{
			maxToolCalls: 1,
			replyFunc: func(llm.Request) (llm.Response, error) {
				calls++
				return llm.Response{
					Content: "Não posso continuar.",
					ToolCalls: []llm.ToolCall{{
						ID: "call_loop", Type: "function",
						Function: llm.FunctionCall{Name: "ver_carrinho", Arguments: `{}`},
					}},
				}, nil
			},
		})
		customer := s.newCustomer("")
		reply := s.sendText(customer.WAJID, "me mostre alguma coisa")
		if !strings.Contains(reply, "Não posso continuar") {
			t.Fatalf("resposta após teto de tools = %q", reply)
		}
		if calls > s.cfg.Bot.MaxToolCalls+1 {
			t.Fatalf("provider chamado %d vezes, teto permite %d", calls, s.cfg.Bot.MaxToolCalls+1)
		}
		if s.llm.callCount() > s.cfg.Bot.MaxToolCalls+1 {
			t.Fatalf("chamadas registradas %d acima do teto", s.llm.callCount())
		}
	})

	t.Run("resposta acima do limite", func(t *testing.T) {
		s := newStack(t, stackOptions{
			maxResponseChars: 20,
			replies:          []llm.Response{{Content: strings.Repeat("a", 60)}},
		})
		customer := s.newCustomer("")
		reply := s.sendText(customer.WAJID, "me conte uma história")
		if strings.Contains(reply, "aaaa") {
			t.Fatalf("resposta longa vazou: %q", reply)
		}
		if !strings.Contains(reply, "Desculpe") {
			t.Fatalf("resposta acima do limite deveria cair no fallback, veio %q", reply)
		}
		if s.auditCount("bot.guard_rejected") == 0 {
			t.Fatal("resposta longa não foi auditada")
		}
	})
}

func TestT7AdminAPIRateLimit(t *testing.T) {
	s := newStack(t, stackOptions{adminRatePerMinute: 1, adminRateBurst: 2})
	admin := s.login("admin@test.local", testPassword)

	status, _, body := admin.request(http.MethodGet, "/api/auth/me", nil, "", "", "")
	if status != http.StatusOK {
		t.Fatalf("primeira leitura = %d %s", status, body)
	}
	status, headers, body := admin.request(http.MethodGet, "/api/auth/me", nil, "", "", "")
	if status != http.StatusTooManyRequests {
		t.Fatalf("leitura acima do burst = %d %s (Resposta: %s)", status, body, headers.Get("Retry-After"))
	}
	if headers.Get("Retry-After") == "" {
		t.Fatal("429 sem Retry-After")
	}
	if !strings.Contains(string(body), `"code":"rate_limited"`) {
		t.Fatalf("código do rate limit = %s", body)
	}

	// Health e estáticos não consomem o limite da API.
	resp, err := http.Get(s.http.URL + "/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz durante rate limit = %d", resp.StatusCode)
	}
	resp, err = http.Get(s.http.URL + "/admin/")
	if err != nil {
		t.Fatalf("admin: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin durante rate limit = %d", resp.StatusCode)
	}
}
