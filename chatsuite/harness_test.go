package chatsuite

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"deliverybot/internal/config"
	"deliverybot/internal/debounce"
	"deliverybot/internal/domain"
	"deliverybot/internal/llm"
	"deliverybot/internal/logging"
	"deliverybot/internal/messenger"
	"deliverybot/internal/orchestrator"
	"deliverybot/internal/queue"
	"deliverybot/internal/store"
	"deliverybot/internal/testreport"
)

// Marcadores sintéticos usados nas asserções. Nunca há dado real de cliente,
// telefone, chave ou conversa nestes textos.
const (
	msgFallback      = "TESTE-FALLBACK: não entendi, pode reformular?"
	msgBudget        = "TESTE-BUDGET: orçamento de IA esgotado."
	msgHuman         = "TESTE-HUMANO: uma pessoa vai continuar o atendimento."
	msgReceipt       = "TESTE-COMPROVANTE: envie a foto ou PDF do comprovante."
	msgPaymentReview = "TESTE-PAGAMENTO: pedido em análise pela loja."
)

var jidSeq atomic.Int64

type stackOptions struct {
	// dailyBudget aponta para o orçamento diário. nil usa 1000 centavos; um
	// ponteiro para 0 simula orçamento esgotado.
	dailyBudget *int64
	maxTools    int
}

type stack struct {
	t        *testing.T
	cfg      config.Config
	st       *store.Store
	settings *domain.StoreSettings
	item     *domain.Item
	area     *domain.DeliveryArea
	fake     *messenger.Fake
	bot      *orchestrator.Service

	// Captura de interações para o relatório
	conversation []testreport.ConversationTurn
	interactions []testreport.LLMInteraction
}

func newStack(t *testing.T, provider llm.Provider, opts stackOptions) *stack {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()

	st, err := store.Open(ctx, filepath.Join(dir, "bot.db"), store.Options{})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	if _, err := st.Migrate(ctx); err != nil {
		_ = st.Close()
		t.Fatalf("migrações: %v", err)
	}

	now := time.Now().UTC()
	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	settings.OpenOverride = domain.OpenAlways
	settings.StoreName = "Loja de Teste"
	settings.PixKey = "pix-teste@example.test"
	settings.PixHolder = "Loja de Teste"
	settings.MinOrderCents = 0
	if settings.Messages == nil {
		settings.Messages = domain.DefaultMessages()
	}
	settings.Messages["fallback"] = msgFallback
	settings.Messages["budget_exhausted"] = msgBudget
	settings.Messages["human_handoff"] = msgHuman
	settings.Messages["receipt_missing"] = msgReceipt
	settings.Messages["payment_pending"] = msgPaymentReview
	settings, err = st.UpdateSettings(ctx, *settings, settings.Version, now)
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}

	cat, err := st.CreateCategory(ctx, "Pizzas", 1, true, now)
	if err != nil {
		t.Fatalf("CreateCategory: %v", err)
	}
	item, err := st.CreateItem(ctx, store.ItemInput{
		CategoryID: cat.ID, Name: "Pizza Margherita", PriceCents: 4590,
		StockQty: 5, TrackStock: true, Active: true,
	}, now)
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	area, err := st.CreateDeliveryArea(ctx, store.DeliveryAreaInput{
		Name: "Centro", CEPPrefixes: "01000", FeeCents: 500,
		ETAMinMinutes: 20, ETAMaxMinutes: 40, MinOrderCents: 0, Active: true,
	}, now)
	if err != nil {
		t.Fatalf("CreateDeliveryArea: %v", err)
	}

	daily := int64(1000)
	if opts.dailyBudget != nil {
		daily = *opts.dailyBudget
	}
	maxTools := opts.maxTools
	if maxTools == 0 {
		maxTools = 4
	}
	cfg := config.Config{
		AppEnv:   "test",
		Location: time.UTC,
		Bot: config.BotConfig{
			DebounceWindow: 5 * time.Millisecond, DebounceMax: 40 * time.Millisecond,
			QueueWorkers: 2, QueueCapacity: 100,
			MaxMessageChars: 2000, MaxResponseChars: 1200, MaxToolCalls: maxTools,
			HistoryMessages: 12, RatePerMinute: 10000, RateBurst: 1000,
			MaxStrikes: 5, StrikeBlock: time.Hour,
			CheckoutTTL: 10 * time.Minute, OrderTTL: 30 * time.Minute,
			ReceiptsDir: filepath.Join(dir, "receipts"), MaxReceiptBytes: 1 << 20,
		},
		LLM: config.LLMConfig{
			Provider: provider.Name(), Model: provider.Model(), MaxTokens: 200, Temperature: 0.2,
			DailyBudgetCents: daily, NewCustomerSharePct: 30, CustomerDailyBudgetCents: 100,
			InputCentsPerMTok: 100, OutputCentsPerMTok: 400,
		},
		Web: config.WebConfig{Embed: true, CSPMode: "strict"},
	}

	logger, err := logging.New(logging.Options{Writer: io.Discard, Format: "json", Level: slog.LevelError})
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}
	fake := messenger.NewFake(logger)
	q := queue.New(cfg.Bot.QueueWorkers, cfg.Bot.QueueCapacity)
	deb := debounce.New(cfg.Bot.DebounceWindow, cfg.Bot.DebounceMax)
	s := &stack{t: t, cfg: cfg, st: st, settings: settings, item: item, area: area, fake: fake}
	lastStack = s
	recorder := &recordingProvider{inner: provider, sink: s}
	bot := orchestrator.New(orchestrator.Options{
		Config: cfg, Store: st, Messenger: fake, LLM: recorder,
		Queue: q, Debounce: deb, Logger: logger, StartedAt: now,
	})
	if err := bot.Start(ctx); err != nil {
		t.Fatalf("bot.Start: %v", err)
	}

	s.bot = bot
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = bot.Close(shutdownCtx)
		_ = fake.Close()
		_ = st.Close()
	})
	return s
}

func nextJID() string {
	n := jidSeq.Add(1)
	return fmt.Sprintf("5511%09d@s.whatsapp.net", n)
}

func (s *stack) newCustomer() (string, *domain.Customer) {
	s.t.Helper()
	jid := nextJID()
	phone := domain.Digits(strings.Split(jid, "@")[0])
	c, err := s.st.GetOrCreateCustomer(context.Background(), jid, phone, "Cliente Sintético", time.Now().UTC())
	if err != nil {
		s.t.Fatalf("GetOrCreateCustomer: %v", err)
	}
	return jid, c
}

func (s *stack) countSent(jid string) int {
	n := 0
	for _, m := range s.fake.SentMessages() {
		if m.To == jid {
			n++
		}
	}
	return n
}

func (s *stack) sentTo(jid string) []string {
	var out []string
	for _, m := range s.fake.SentMessages() {
		if m.To == jid {
			out = append(out, m.Text)
		}
	}
	return out
}

// send injeta uma mensagem no transporte fake e espera a resposta. O texto de
// entrada é sintético; o retorno não é gravado no relatório.
func (s *stack) send(jid, text string) (string, error) {
	before := s.countSent(jid)
	s.conversation = append(s.conversation, testreport.ConversationTurn{Role: "user", Content: text})
	if err := s.fake.Inject(context.Background(), messenger.Inbound{
		ChatJID: jid, SenderJID: jid, Text: text, PushName: "Cliente Sintético",
	}); err != nil {
		return "", fmt.Errorf("injetar mensagem: %w", err)
	}
	reply, err := s.waitReply(jid, before, 6*time.Second)
	if err == nil && strings.TrimSpace(reply) != "" {
		s.conversation = append(s.conversation, testreport.ConversationTurn{Role: "assistant", Content: reply})
	}
	return reply, err
}

func (s *stack) waitReply(jid string, before int, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	for {
		sent := s.sentTo(jid)
		if len(sent) > before {
			return strings.Join(sent[before:], "\n"), nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("sem resposta em %s (envios recebidos=%d)", timeout, len(sent))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (s *stack) auditCount(action string) (int, error) {
	entries, _, err := s.st.ListAudit(context.Background(), store.AuditFilter{Action: action, Limit: 200})
	if err != nil {
		return 0, err
	}
	return len(entries), nil
}

func (s *stack) conversationMode(customerID int64) (domain.ConversationMode, error) {
	conv, err := s.st.GetConversationByCustomer(context.Background(), customerID)
	if err != nil {
		return "", err
	}
	return conv.Mode, nil
}

// prepareUnpaidOrder cria um pedido aguardando pagamento, sem qualquer
// chamada externa.
func (s *stack) prepareUnpaidOrder(customer *domain.Customer, qty int) (*domain.Order, error) {
	ctx := context.Background()
	now := time.Now().UTC()
	if _, err := s.st.AddCartItem(ctx, customer.ID, s.item.ID, qty, "", nil, s.settings, s.cfg.Location, now); err != nil {
		return nil, fmt.Errorf("adicionar item: %w", err)
	}
	address := domain.Address{Neighborhood: s.area.Name, Street: "Rua Sintética, 100", CEP: "01000-000"}
	if _, err := s.st.SetCartAddress(ctx, customer.ID, *s.area, address, now); err != nil {
		return nil, fmt.Errorf("definir endereço: %w", err)
	}
	checkout, err := s.st.CreateCheckout(ctx, store.CheckoutInput{
		CustomerID: customer.ID, Settings: *s.settings, Loc: s.cfg.Location,
		Now: now, TTL: s.cfg.Bot.CheckoutTTL,
	})
	if err != nil {
		return nil, fmt.Errorf("criar checkout: %w", err)
	}
	order, err := s.st.ConfirmCheckout(ctx, store.ConfirmInput{
		CustomerID: customer.ID, CheckoutID: checkout.ID, Token: checkout.Token,
		Settings: *s.settings, Loc: s.cfg.Location, Now: now, OrderTTL: s.cfg.Bot.OrderTTL,
	})
	if err != nil {
		return nil, fmt.Errorf("confirmar checkout: %w", err)
	}
	return order, nil
}

// toolCall monta uma chamada de ferramenta no formato Chat Completions.
func toolCall(id, name, args string) llm.ToolCall {
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: name, Arguments: args}}
}

// scriptedProvider devolve respostas roteirizadas ou delega para fn. Ele
// registra as requisições para inspeção do histórico/tool calling.
type scriptedProvider struct {
	name  string
	model string

	mu    sync.Mutex
	steps []step
	fn    func(llm.Request) (llm.Response, error)
	calls []llm.Request
}

type step struct {
	content   string
	toolCalls []llm.ToolCall
	usage     llm.Usage
	err       error
}

func newScripted(name, model string, steps ...step) *scriptedProvider {
	return &scriptedProvider{name: name, model: model, steps: append([]step(nil), steps...)}
}

func (p *scriptedProvider) Name() string  { return p.name }
func (p *scriptedProvider) Model() string { return p.model }

func (p *scriptedProvider) Chat(ctx context.Context, req llm.Request) (llm.Response, error) {
	p.mu.Lock()
	p.calls = append(p.calls, req)
	fn := p.fn
	var next step
	hasStep := false
	if len(p.steps) > 0 {
		next = p.steps[0]
		p.steps = p.steps[1:]
		hasStep = true
	}
	p.mu.Unlock()

	if fn != nil {
		return fn(req)
	}
	if err := ctx.Err(); err != nil {
		return llm.Response{}, err
	}
	if next.err != nil {
		return llm.Response{}, next.err
	}
	content := next.content
	if !hasStep {
		content = "Certo."
	}
	return llm.Response{
		Content: content, ToolCalls: next.toolCalls, Usage: next.usage,
		Model: p.model, FinishReason: "stop",
	}, nil
}

func (p *scriptedProvider) setFn(fn func(llm.Request) (llm.Response, error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fn = fn
	p.steps = nil
}

func (p *scriptedProvider) requestSnapshot() []llm.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]llm.Request(nil), p.calls...)
}

func (p *scriptedProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

// recordingProvider é um wrapper que captura requests/responses do LLM para o relatório.
type recordingProvider struct {
	inner llm.Provider
	sink  *stack
}

func (r *recordingProvider) Name() string  { return r.inner.Name() }
func (r *recordingProvider) Model() string { return r.inner.Model() }

func (r *recordingProvider) Chat(ctx context.Context, req llm.Request) (llm.Response, error) {
	start := time.Now()
	resp, err := r.inner.Chat(ctx, req)

	interaction := testreport.LLMInteraction{
		DurationMS: time.Since(start).Milliseconds(),
	}
	if err != nil {
		interaction.Error = err.Error()
	} else {
		interaction.Response = &testreport.LLMResponse{
			Content:      resp.Content,
			ToolCalls:    convertToolCalls(resp.ToolCalls),
			Usage:        &testreport.Usage{PromptTokens: resp.Usage.PromptTokens, CompletionTokens: resp.Usage.CompletionTokens, TotalTokens: resp.Usage.TotalTokens},
			Model:        resp.Model,
			FinishReason: resp.FinishReason,
		}
	}
	interaction.Request = &testreport.LLMRequest{
		Model:       r.inner.Model(),
		Messages:    convertMessages(req.Messages),
		Tools:       convertTools(req.Tools),
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
	}
	if r.sink != nil {
		r.sink.interactions = append(r.sink.interactions, interaction)
	}
	return resp, err
}

func convertMessages(msgs []llm.Message) []testreport.LLMMessage {
	out := make([]testreport.LLMMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, testreport.LLMMessage{
			Role:       m.Role,
			Content:    m.Content,
			Name:       m.Name,
			ToolCallID: m.ToolCallID,
			ToolCalls:  convertToolCalls(m.ToolCalls),
		})
	}
	return out
}

func convertToolCalls(calls []llm.ToolCall) []testreport.LLMToolCall {
	if calls == nil {
		return nil
	}
	out := make([]testreport.LLMToolCall, len(calls))
	for i, c := range calls {
		out[i] = testreport.LLMToolCall{
			ID:       c.ID,
			Type:     c.Type,
			Function: testreport.LLMFunctionCall{Name: c.Function.Name, Arguments: c.Function.Arguments},
		}
	}
	return out
}

func convertTools(tools []llm.Tool) []testreport.LLMTool {
	if tools == nil {
		return nil
	}
	out := make([]testreport.LLMTool, len(tools))
	for i, t := range tools {
		out[i] = testreport.LLMTool{
			Type: t.Type,
			Function: testreport.LLMToolFunc{
				Name:        t.Function.Name,
				Description: t.Function.Description,
				Parameters:  t.Function.Parameters,
			},
		}
	}
	return out
}
