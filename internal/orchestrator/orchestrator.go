// Package orchestrator coordena o atendimento: debounce, fila, regras de
// negócio, ferramentas da IA, envio pelo WhatsApp e publicação de eventos.
// A IA apenas conversa; preços, frete, estoque, estados e pagamento são sempre
// decididos pelo código.
package orchestrator

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"deliverybot/internal/config"
	"deliverybot/internal/debounce"
	"deliverybot/internal/domain"
	"deliverybot/internal/geocoding"
	"deliverybot/internal/llm"
	"deliverybot/internal/messenger"
	"deliverybot/internal/notify"
	"deliverybot/internal/queue"
	"deliverybot/internal/store"
	"deliverybot/internal/text"
)

// Options reúne as dependências do orquestrador.
type Options struct {
	Config    config.Config
	Store     *store.Store
	Messenger messenger.Messenger
	LLM       llm.Provider
	Queue     *queue.Queue
	Debounce  *debounce.Scheduler
	Geocoder  geocoding.Geocoder
	Publisher notify.Publisher
	Logger    *slog.Logger
	StartedAt time.Time
}

// Service é o orquestrador do bot.
type Service struct {
	cfg       config.Config
	st        *store.Store
	msg       messenger.Messenger
	llm       llm.Provider
	queue     *queue.Queue
	debounce  *debounce.Scheduler
	geocoder  geocoding.Geocoder
	pub       notify.Publisher
	log       *slog.Logger
	startedAt time.Time

	rateMu  sync.Mutex
	buckets map[int64]*rateBucket
	canary  string
}

type rateBucket struct {
	tokens     float64
	last       time.Time
	lastNotice time.Time
}

// New cria o serviço.
func New(opts Options) *Service {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	pub := opts.Publisher
	if pub == nil {
		pub = notify.Nop{}
	}
	geocoder := opts.Geocoder
	if geocoder == nil {
		geocoder = geocoding.NewNominatim("")
	}
	return &Service{
		cfg: opts.Config, st: opts.Store, msg: opts.Messenger, llm: opts.LLM,
		queue: opts.Queue, debounce: opts.Debounce, geocoder: geocoder, pub: pub, log: logger,
		startedAt: opts.StartedAt, buckets: map[int64]*rateBucket{},
		canary: "DELIVERYBOT-CANARY-" + randomHex(8),
	}
}

// Start conecta o transporte e começa a receber mensagens.
func (s *Service) Start(ctx context.Context) error {
	return s.msg.Start(ctx, s.HandleInbound)
}

// Close encerra o debounce e drena a fila de processamento.
func (s *Service) Close(ctx context.Context) error {
	if s.debounce != nil {
		s.debounce.Stop()
	}
	if s.queue != nil {
		return s.queue.Close(ctx)
	}
	return nil
}

// HandleInbound processa uma mensagem recebida. É seguro para chamadas
// concorrentes e idempotente pelo ID da mensagem do WhatsApp.
func (s *Service) HandleInbound(ctx context.Context, in messenger.Inbound) {
	if ctx == nil {
		ctx = context.Background()
	}
	now := time.Now().UTC()
	if in.Timestamp.IsZero() {
		in.Timestamp = now
	}
	if in.ID == "" {
		in.ID = "in-" + randomHex(10)
	}
	in.Text = domain.CleanText(in.Text, s.cfg.Bot.MaxMessageChars)
	if in.ChatJID == "" || in.SenderJID == "" {
		s.log.Warn("mensagem sem JID, ignorando")
		return
	}
	phone := phoneFromJID(in.SenderJID)
	customer, err := s.st.GetOrCreateCustomer(ctx, in.ChatJID, phone, in.PushName, now)
	if err != nil {
		s.log.Error("criar cliente", "err", err)
		return
	}
	conv, err := s.st.GetOrCreateConversation(ctx, customer.ID, now)
	if err != nil {
		s.log.Error("criar conversa", "err", err, "customer_id", customer.ID)
		return
	}
	fresh, err := s.st.MarkProcessed(ctx, in.ID, customer.ID, now)
	if err != nil {
		s.log.Error("deduplicar mensagem", "err", err)
		return
	}
	if !fresh {
		return
	}

	mediaKind := ""
	body := in.Text
	if in.Location != nil {
		mediaKind = "location"
		locTag := fmt.Sprintf("[loc:%.6f,%.6f]", in.Location.Latitude, in.Location.Longitude)
		locParts := []string{locTag}
		if nm := domain.CleanLine(in.Location.Name, 120); nm != "" {
			locParts = append(locParts, nm)
		}
		if addr := domain.CleanLine(in.Location.Address, 200); addr != "" {
			locParts = append(locParts, addr)
		}
		if body != "" {
			locParts = append(locParts, body)
		}
		body = strings.Join(locParts, " ")
	}
	if in.Media != nil {
		mediaKind = in.Media.Kind
		if body == "" {
			body = "[" + in.Media.Kind + "]"
		}
	}
	if body == "" && in.Media == nil && in.Location == nil {
		return
	}
	msg, err := s.st.AddMessage(ctx, conv.ID, in.ID, "in", "customer", body, mediaKind, now)
	if err != nil {
		s.log.Error("gravar mensagem recebida", "err", err, "conversation_id", conv.ID)
		return
	}
	s.pub.Publish(notify.Event{Type: "message.inbound", At: now, Data: map[string]any{
		"conversation_id": conv.ID, "message_id": msg.ID, "customer_id": customer.ID,
		"author": "customer", "preview": truncate(body, 120), "media_kind": mediaKind,
	}})
	s.pub.Publish(notify.Event{Type: "conversation.updated", At: now, Data: map[string]any{"conversation_id": conv.ID}})

	if conv.Mode == domain.ModeHuman {
		return
	}
	settings, err := s.st.GetSettings(ctx)
	if err != nil {
		s.log.Error("carregar configuração da loja", "err", err)
		return
	}
	blocked, _ := s.st.IsBlocked(ctx, customer.ID, customer.WAJID, customer.Phone, now)
	if blocked {
		s.sendOnce(ctx, customer, conv, settings.Messages["blocked"], now)
		return
	}

	// Mídia é tratada imediatamente, sem debounce: comprovante precisa de
	// resposta objetiva.
	if in.Media != nil {
		s.handleReceipt(ctx, customer, conv, settings, in.Media, now)
		return
	}
	if !s.allowRate(customer.ID, now) {
		s.handleRateLimited(ctx, customer, conv, settings, now)
		return
	}

	convID := conv.ID
	s.debounce.Trigger(fmt.Sprintf("conv:%d", convID), func() {
		s.queue.Enqueue(queue.Job{
			Key:      fmt.Sprintf("conv:%d", convID),
			Priority: customer.Tier.Priority(),
			Run: func(jobCtx context.Context) {
				s.ProcessConversation(jobCtx, convID)
			},
		})
	})
}

// ProcessConversation processa o lote de mensagens recebidas desde a última
// resposta.
func (s *Service) ProcessConversation(ctx context.Context, conversationID int64) {
	now := time.Now().UTC()
	conv, err := s.st.GetConversationByID(ctx, conversationID)
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			s.log.Error("carregar conversa", "err", err, "conversation_id", conversationID)
		}
		return
	}
	if conv.Mode != domain.ModeAI || conv.Customer == nil {
		return
	}
	customer := conv.Customer
	settings, err := s.st.GetSettings(ctx)
	if err != nil {
		s.log.Error("carregar configuração", "err", err)
		return
	}
	blocked, _ := s.st.IsBlocked(ctx, customer.ID, customer.WAJID, customer.Phone, now)
	if blocked {
		return
	}

	batch, history, err := s.loadBatch(ctx, conversationID)
	if err != nil {
		s.log.Error("carregar lote", "err", err)
		return
	}
	if len(batch) == 0 {
		return
	}
	batchText := domain.CleanText(joinTexts(batch), s.cfg.Bot.MaxMessageChars*3)
	if batchText == "" {
		return
	}
	norm := text.Normalize(batchText)

	if s.handleConfirmation(ctx, customer, conv, settings, norm, now) {
		return
	}
	if s.handleHumanHandoff(ctx, customer, conv, settings, norm, now) {
		return
	}
	if s.handleCancel(ctx, customer, conv, settings, norm, now) {
		return
	}
	if isStatusRequest(norm) {
		s.replyStatus(ctx, customer, conv, settings, now)
		return
	}
	if s.handlePaymentHold(ctx, customer, conv, settings, norm, now) {
		return
	}
	if isMenuRequest(norm) {
		s.replyMenu(ctx, customer, conv, settings, now)
		return
	}
	if isCartRequest(norm) {
		s.replyCart(ctx, customer, conv, settings, now)
		return
	}
	if isCheckoutRequest(norm) {
		s.replyCheckout(ctx, customer, conv, settings, now)
		return
	}
	if isAddressMessage(norm, batchText) {
		s.replyAddress(ctx, customer, conv, settings, batchText, now)
		return
	}
	if s.handleRemove(ctx, customer, conv, settings, norm, now) {
		return
	}
	if s.handleClearCart(ctx, customer, conv, settings, norm, now) {
		return
	}
	if s.handleAdd(ctx, customer, conv, settings, batchText, now) {
		return
	}
	s.replyLLM(ctx, customer, conv, settings, history, batchText, now)
}

// SendHumanMessage envia uma mensagem de um operador e coloca a conversa em
// modo humano.
func (s *Service) SendHumanMessage(ctx context.Context, conversationID int64, body string) (*domain.Message, error) {
	body = domain.CleanText(body, 2000)
	if body == "" {
		return nil, domain.Invalid("text", "mensagem vazia")
	}
	conv, err := s.st.GetConversationByID(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	if conv.Customer == nil {
		return nil, domain.ErrNotFound
	}
	if conv.Mode != domain.ModeHuman {
		if err := s.st.SetConversationMode(ctx, conversationID, domain.ModeHuman, time.Now().UTC()); err != nil {
			return nil, err
		}
	}
	id, err := s.msg.SendText(ctx, conv.Customer.WAJID, body)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	msg, err := s.st.AddMessage(ctx, conversationID, id, "out", "human", body, "", now)
	if err != nil {
		return nil, err
	}
	s.pub.Publish(notify.Event{Type: "message.outbound", At: now, Data: map[string]any{
		"conversation_id": conversationID, "message_id": msg.ID, "author": "human", "preview": truncate(body, 120),
	}})
	s.pub.Publish(notify.Event{Type: "conversation.updated", At: now, Data: map[string]any{"conversation_id": conversationID}})
	return msg, nil
}

// SetMode alterna entre IA e humano.
func (s *Service) SetMode(ctx context.Context, conversationID int64, mode domain.ConversationMode) error {
	now := time.Now().UTC()
	if err := s.st.SetConversationMode(ctx, conversationID, mode, now); err != nil {
		return err
	}
	s.pub.Publish(notify.Event{Type: "conversation.updated", At: now, Data: map[string]any{
		"conversation_id": conversationID, "mode": string(mode),
	}})
	return nil
}

// QueueLen expõe o tamanho da fila para o painel.
func (s *Service) QueueLen() int {
	if s.queue == nil {
		return 0
	}
	return s.queue.Len()
}

func (s *Service) loadBatch(ctx context.Context, conversationID int64) ([]string, []llm.Message, error) {
	msgs, err := s.st.ListMessages(ctx, conversationID, 0, 50)
	if err != nil {
		return nil, nil, err
	}
	// ListMessages devolve do mais novo para o mais antigo.
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	start := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Direction == "out" {
			start = i + 1
			break
		}
	}
	var batch []string
	var history []llm.Message
	histStart := 0
	if len(msgs) > s.cfg.Bot.HistoryMessages {
		histStart = len(msgs) - s.cfg.Bot.HistoryMessages
	}
	for i, m := range msgs {
		if i >= start && m.Direction == "in" && m.Body != "" {
			batch = append(batch, m.Body)
		}
		if i < histStart || m.Body == "" {
			continue
		}
		switch m.Author {
		case "customer":
			history = append(history, llm.Message{Role: "user", Content: m.Body})
		case "bot", "human":
			history = append(history, llm.Message{Role: "assistant", Content: m.Body})
		}
	}
	return batch, history, nil
}

func (s *Service) replyMenu(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, now time.Time) {
	textOut := s.renderMenu(ctx, settings)
	s.send(ctx, customer, conv, textOut, now)
}

func (s *Service) replyCart(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, now time.Time) {
	view, err := s.st.GetCartView(ctx, customer.ID, settings, s.cfg.Location, now)
	if err != nil {
		s.log.Error("ver carrinho", "err", err)
		s.sendFallback(ctx, customer, conv, settings, now)
		return
	}
	s.send(ctx, customer, conv, s.renderCart(view), now)
}

func (s *Service) replyStatus(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, now time.Time) {
	view, err := s.st.GetLatestOrder(ctx, customer.ID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			s.send(ctx, customer, conv, "Você ainda não tem pedidos por aqui. Posso mostrar o cardápio ou montar seu carrinho.", now)
			return
		}
		s.log.Error("consultar pedido", "err", err)
		s.sendFallback(ctx, customer, conv, settings, now)
		return
	}
	textOut := s.renderOrderStatus(view)
	if view.Order.Status == domain.StatusAwaitingPayment {
		textOut += "\n\n" + s.renderPIX(settings, view.Order)
	}
	s.send(ctx, customer, conv, textOut, now)
}

func (s *Service) replyCheckout(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, now time.Time) {
	active, err := s.st.GetActiveOrderForPayment(ctx, customer.ID)
	if err == nil {
		textOut := fmt.Sprintf("Seu pedido %s está %s.", active.Code, domain.OrderStatusLabel(active.Status))
		if active.Status == domain.StatusAwaitingPayment {
			textOut += "\n\n" + s.renderPIX(settings, *active)
		} else {
			textOut += "\n\n" + settings.Messages["payment_pending"]
		}
		s.send(ctx, customer, conv, textOut, now)
		return
	}
	if !errors.Is(err, domain.ErrNotFound) {
		s.log.Error("consultar pedido ativo", "err", err)
		s.sendFallback(ctx, customer, conv, settings, now)
		return
	}
	pending, err := s.st.GetPendingCheckout(ctx, customer.ID, now)
	if err == nil {
		s.send(ctx, customer, conv, s.renderCheckoutSummary(ctx, customer, pending, settings), now)
		return
	}
	if !errors.Is(err, domain.ErrNotFound) {
		s.log.Error("consultar checkout", "err", err)
		s.sendFallback(ctx, customer, conv, settings, now)
		return
	}
	checkout, err := s.st.CreateCheckout(ctx, store.CheckoutInput{
		CustomerID: customer.ID, Settings: *settings, Loc: s.cfg.Location, Now: now, TTL: s.cfg.Bot.CheckoutTTL,
	})
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			s.send(ctx, customer, conv, "Seu carrinho está vazio. Diga o que você quer pedir que eu adiciono.", now)
			return
		}
		var ve *domain.ValidationError
		if errors.As(err, &ve) {
			s.send(ctx, customer, conv, "Antes de fechar o pedido: "+ve.Message+".\n\n"+s.renderCartIssues(ctx, customer, settings, now), now)
			return
		}
		s.log.Error("criar checkout", "err", err)
		s.sendFallback(ctx, customer, conv, settings, now)
		return
	}
	s.send(ctx, customer, conv, s.renderCheckoutSummary(ctx, customer, checkout, settings), now)
}

func (s *Service) renderCartIssues(ctx context.Context, customer *domain.Customer, settings *domain.StoreSettings, now time.Time) string {
	view, err := s.st.GetCartView(ctx, customer.ID, settings, s.cfg.Location, now)
	if err != nil {
		return ""
	}
	if len(view.Issues) == 0 {
		return ""
	}
	return s.renderCart(view)
}

func (s *Service) handleConfirmation(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, norm string, now time.Time) bool {
	if !isConfirmation(norm) {
		return false
	}
	pending, err := s.st.GetPendingCheckout(ctx, customer.ID, now)
	if err != nil {
		s.send(ctx, customer, conv, "Não encontrei um resumo de pedido aguardando confirmação. Diga *fechar pedido* para eu montar o resumo.", now)
		return true
	}
	order, err := s.st.ConfirmCheckoutOwned(ctx, store.ConfirmInput{
		CustomerID: customer.ID, CheckoutID: pending.ID, Settings: *settings,
		Loc: s.cfg.Location, Now: now, OrderTTL: s.cfg.Bot.OrderTTL,
	})
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInsufficientStock):
			s.send(ctx, customer, conv, "Alguém acabou de comprar o último item do seu carrinho. Atualizei o estoque; veja o carrinho e tente novamente.", now)
		case errors.Is(err, domain.ErrConflict):
			s.send(ctx, customer, conv, "Esse resumo expirou ou o carrinho mudou. Diga *fechar pedido* para eu gerar um novo resumo.", now)
		default:
			s.log.Error("confirmar pedido", "err", err, "checkout_id", pending.ID)
			s.sendFallback(ctx, customer, conv, settings, now)
		}
		return true
	}
	textOut := fmt.Sprintf("Pedido *%s* criado!\n\nTotal: *%s*\n\n%s",
		order.Code, domain.FormatBRL(order.TotalCents), s.renderPIX(settings, *order))
	s.send(ctx, customer, conv, textOut, now)
	s.pub.Publish(notify.Event{Type: "order.created", At: now, Data: map[string]any{
		"order_id": order.ID, "code": order.Code, "total_cents": order.TotalCents, "customer_id": customer.ID,
	}})
	return true
}

func (s *Service) handlePaymentHold(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, norm string, now time.Time) bool {
	order, err := s.st.GetActiveOrderForPayment(ctx, customer.ID)
	if err != nil {
		return false
	}
	if order.Status == domain.StatusPaymentReview {
		// Se o cliente mandou um comprovante por texto, reforça o pedido de
		// arquivo; qualquer outra mensagem recebe o aviso de análise.
		s.send(ctx, customer, conv, settings.Messages["payment_pending"], now)
		return true
	}
	// Aguardando pagamento: mensagens comuns são direcionadas ao PIX, mas
	// comandos de status/cancelamento/humano têm prioridade e são tratados
	// depois. Aqui só respondemos a alegações de pagamento.
	if containsAny(norm, "paguei", "pagamento feito", "enviei", "comprovante", "transferi", "fiz o pix", "pix feito") {
		s.send(ctx, customer, conv, settings.Messages["receipt_missing"]+"\n\n"+s.renderPIX(settings, *order), now)
		return true
	}
	if order.ExpiresAt.IsZero() || order.ExpiresAt.After(now) {
		// Não deixa o cliente montar um segundo pedido enquanto o primeiro
		// aguarda pagamento.
		if !isStatusRequest(norm) && !isCancelRequest(norm) && !isHumanRequest(norm) &&
			!isCheckoutRequest(norm) && !isMenuRequest(norm) && !isCartRequest(norm) {
			s.send(ctx, customer, conv, fmt.Sprintf("Seu pedido *%s* está aguardando pagamento.\n\n%s",
				order.Code, s.renderPIX(settings, *order)), now)
			return true
		}
	}
	return false
}

func (s *Service) handleHumanHandoff(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, norm string, now time.Time) bool {
	if !isHumanRequest(norm) {
		return false
	}
	if err := s.st.SetConversationMode(ctx, conv.ID, domain.ModeHuman, now); err != nil {
		s.log.Error("ativar atendimento humano", "err", err)
		s.sendFallback(ctx, customer, conv, settings, now)
		return true
	}
	msg := settings.Messages["human_handoff"]
	if msg == "" {
		msg = "Tudo bem, chamei uma pessoa da loja para continuar o atendimento por aqui."
	}
	s.send(ctx, customer, conv, msg, now)
	s.pub.Publish(notify.Event{Type: "conversation.updated", At: now, Data: map[string]any{
		"conversation_id": conv.ID, "mode": string(domain.ModeHuman),
	}})
	return true
}

func (s *Service) handleCancel(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, norm string, now time.Time) bool {
	if !isCancelRequest(norm) {
		return false
	}
	order, err := s.st.GetActiveOrderForPayment(ctx, customer.ID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			s.send(ctx, customer, conv, "Não há pedido aguardando pagamento para cancelar.", now)
			return true
		}
		s.sendFallback(ctx, customer, conv, settings, now)
		return true
	}
	if order.Status != domain.StatusAwaitingPayment {
		s.send(ctx, customer, conv, "Seu pedido já está em análise e não pode ser cancelado automaticamente. Vou chamar uma pessoa da loja.", now)
		_ = s.st.SetConversationMode(ctx, conv.ID, domain.ModeHuman, now)
		return true
	}
	actor := domain.AuditEntry{
		ActorType: domain.ActorCustomer, ActorID: customer.ID, ActorLabel: "cliente",
		Action: "order.cancel", EntityType: "order", EntityID: order.ID, CreatedAt: now,
	}
	if _, err := s.st.CancelOrder(ctx, store.CancelParams{
		OrderID: order.ID, CustomerID: customer.ID, Actor: actor, Reason: "cancelado pelo cliente", Now: now,
	}); err != nil {
		s.log.Error("cancelar pedido", "err", err, "order_id", order.ID)
		s.sendFallback(ctx, customer, conv, settings, now)
		return true
	}
	s.send(ctx, customer, conv, fmt.Sprintf("Pedido *%s* cancelado. O estoque foi devolvido. Se quiser, posso montar outro pedido.", order.Code), now)
	s.pub.Publish(notify.Event{Type: "order.updated", At: now, Data: map[string]any{"order_id": order.ID, "status": string(domain.StatusCancelled)}})
	return true
}

func (s *Service) handleClearCart(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, norm string, now time.Time) bool {
	if !containsAny(norm, "limpar carrinho", "esvaziar carrinho", "limpa o carrinho", "zerar carrinho") {
		return false
	}
	if err := s.st.ClearCart(ctx, customer.ID, now); err != nil {
		s.log.Error("limpar carrinho", "err", err)
		s.sendFallback(ctx, customer, conv, settings, now)
		return true
	}
	s.send(ctx, customer, conv, "Carrinho limpo. O que você gostaria de pedir?", now)
	return true
}

func (s *Service) handleRemove(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, norm string, now time.Time) bool {
	if !containsAny(norm, "remover", "remove", "tirar", "retirar", "tira ") {
		return false
	}
	view, err := s.st.GetCartView(ctx, customer.ID, settings, s.cfg.Location, now)
	if err != nil {
		s.sendFallback(ctx, customer, conv, settings, now)
		return true
	}
	if len(view.Items) == 0 {
		s.send(ctx, customer, conv, "Seu carrinho está vazio.", now)
		return true
	}
	query := stripWords(norm, "remover", "remove", "tirar", "retirar", "tira", "do", "da", "de", "carrinho", "item", "o", "a")
	candidates := make([]text.Candidate, 0, len(view.Items))
	for _, it := range view.Items {
		candidates = append(candidates, text.Candidate{ID: it.ID, Terms: []string{it.Name}})
	}
	matches := text.Search(query, candidates)
	if len(matches) == 0 {
		s.send(ctx, customer, conv, "Não encontrei esse item no carrinho. Veja o carrinho e me diga o nome exato.", now)
		return true
	}
	if _, err := s.st.RemoveCartItem(ctx, customer.ID, matches[0].ID, settings, s.cfg.Location, now); err != nil {
		s.log.Error("remover item", "err", err)
		s.sendFallback(ctx, customer, conv, settings, now)
		return true
	}
	updated, err := s.st.GetCartView(ctx, customer.ID, settings, s.cfg.Location, now)
	if err != nil {
		s.send(ctx, customer, conv, "Item removido do carrinho.", now)
		return true
	}
	s.send(ctx, customer, conv, "Item removido.\n\n"+s.renderCart(updated), now)
	return true
}

func (s *Service) handleAdd(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, batch string, now time.Time) bool {
	norm := text.Normalize(batch)
	if !containsAny(norm, "quero", "queria", "adiciona", "adicionar", "me ve", "manda", "pedir", "pede", "coloca", "vou querer") {
		return false
	}
	query := stripWords(norm, "quero", "queria", "adiciona", "adicionar", "me", "ve", "manda", "pedir", "pede", "coloca", "vou", "querer", "por", "favor", "um", "uma", "dois", "duas", "de", "da", "do", "com", "e")
	if query == "" {
		return false
	}
	matches, err := s.st.SearchItems(ctx, query, 5)
	if err != nil {
		s.log.Error("buscar itens", "err", err)
		s.sendFallback(ctx, customer, conv, settings, now)
		return true
	}
	if len(matches) == 0 {
		s.send(ctx, customer, conv, "Não encontrei esse item no cardápio. Diga *cardápio* para ver as opções.", now)
		return true
	}
	if len(matches) > 1 && matches[1].Score >= matches[0].Score-0.03 {
		var names []string
		for i, m := range matches {
			if i >= 3 {
				break
			}
			names = append(names, "• "+m.Item.Name+" — "+domain.FormatBRL(m.Item.PriceCents))
		}
		s.send(ctx, customer, conv, "Encontrei mais de uma opção:\n\n"+joinLines(names)+"\n\nQual delas você quer?", now)
		return true
	}
	item := matches[0].Item
	qty := text.ParseQuantity(batch)
	if qty < 1 {
		qty = 1
	}
	view, err := s.st.AddCartItem(ctx, customer.ID, item.ID, qty, "", nil, settings, s.cfg.Location, now)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInsufficientStock):
			s.send(ctx, customer, conv, fmt.Sprintf("O item *%s* não tem estoque suficiente agora.", item.Name), now)
		default:
			var ve *domain.ValidationError
			if errors.As(err, &ve) {
				s.send(ctx, customer, conv, "Não consegui adicionar: "+ve.Message, now)
			} else {
				s.log.Error("adicionar item", "err", err)
				s.sendFallback(ctx, customer, conv, settings, now)
			}
		}
		return true
	}
	s.send(ctx, customer, conv, fmt.Sprintf("Adicionei *%dx %s* (%s).\n\n%s",
		qty, item.Name, domain.FormatBRL(item.PriceCents*int64(qty)), s.renderCart(view)), now)
	return true
}

func (s *Service) replyAddress(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, batch string, now time.Time) {
	raw, cep := parseAddressText(batch)
	if raw == "" && !locCoordPattern.MatchString(batch) {
		s.send(ctx, customer, conv, "Me envie o endereço completo, por favor: rua, número, bairro e CEP.", now)
		return
	}
	area, view, rejectMsg, geocoded, err := s.resolveAddressForBot(ctx, customer.ID, batch, raw, cep, settings, now)
	if err != nil {
		s.log.Error("salvar endereço", "err", err)
		s.sendFallback(ctx, customer, conv, settings, now)
		return
	}
	disclosure := ""
	if geocoded {
		disclosure = "O endereço foi consultado no OpenStreetMap/Nominatim para calcular a entrega.\n\n"
	}
	if rejectMsg != "" {
		s.send(ctx, customer, conv, disclosure+rejectMsg, now)
		return
	}
	if view == nil {
		s.send(ctx, customer, conv, disclosure+fmt.Sprintf("Endereço salvo na área *%s*. Taxa de entrega: %s.", area.Name, domain.FormatBRL(area.FeeCents)), now)
		return
	}
	if area == nil {
		quote := view.Cart.DeliveryQuote
		s.send(ctx, customer, conv, disclosure+fmt.Sprintf("Endereço salvo para entrega por *%s* (taxa %s, estimativa %d–%d min).\n\n%s",
			view.AreaName, domain.FormatBRL(view.DeliveryFeeCents), quote.ETAMinMinutes, quote.ETAMaxMinutes, s.renderCart(view)), now)
		return
	}
	s.send(ctx, customer, conv, disclosure+fmt.Sprintf("Endereço salvo na área *%s* (taxa %s, estimativa %d–%d min).\n\n%s",
		area.Name, domain.FormatBRL(area.FeeCents), area.ETAMinMinutes, area.ETAMaxMinutes, s.renderCart(view)), now)
}

func (s *Service) resolveAddressForBot(ctx context.Context, customerID int64, rawSource, rawAddr, cep string, settings *domain.StoreSettings, now time.Time) (*domain.DeliveryArea, *domain.CartView, string, bool, error) {
	cfg, err := s.st.GetDeliveryConfig(ctx)
	if err != nil {
		return nil, nil, "", false, err
	}
	curView, err := s.st.GetCartView(ctx, customerID, settings, s.cfg.Location, now)
	if err != nil {
		return nil, nil, "", false, err
	}
	subtotal := curView.SubtotalCents

	area, areaErr := s.st.FindDeliveryArea(ctx, rawAddr, cep)
	if areaErr != nil && !errors.Is(areaErr, domain.ErrNotFound) {
		return nil, nil, "", false, areaErr
	}
	lat, lng, hasCoords := parseLocationCoords(rawSource)
	geocoded := false
	geocodedNeighborhood := ""
	if !hasCoords && rawAddr != "" && (areaErr != nil || !cfg.UseAreas) {
		geocoded = true
		result, found, err := s.geocoder.Geocode(ctx, rawAddr)
		if err != nil {
			s.log.Warn("geocodificar endereço", "err", err)
			return nil, nil, "Não consegui localizar esse endereço agora. Confira rua e número ou compartilhe sua localização pelo WhatsApp.", true, nil
		}
		if found {
			lat, lng, hasCoords = result.Latitude, result.Longitude, true
			geocodedNeighborhood = geocodedAreaText(result.Address)
			if cep == "" {
				cep = domain.Digits(result.Address["postcode"])
			}
			areaText := strings.TrimSpace(rawAddr + " " + geocodedAreaText(result.Address))
			area, areaErr = s.st.FindDeliveryArea(ctx, areaText, cep)
			if areaErr != nil && !errors.Is(areaErr, domain.ErrNotFound) {
				return nil, nil, "", true, areaErr
			}
		}
	}

	var distQuote *domain.DeliveryQuote
	if hasCoords && cfg != nil && cfg.StoreLat != 0 && cfg.StoreLng != 0 {
		xm, ym := domain.LatLngToMeters(cfg.StoreLat, cfg.StoreLng, lat, lng)
		q, err := s.st.QuoteDelivery(ctx, store.DeliveryQuoteInput{
			Mode:       "distance",
			XM:         xm,
			YM:         ym,
			HasPoint:   true,
			OrderCents: subtotal,
		})
		if err != nil {
			return nil, nil, "", geocoded, err
		}
		if q.Blocked {
			return nil, nil, fmt.Sprintf("Não entregamos nesse ponto: %s. Envie outro endereço, por favor.", q.Reason), geocoded, nil
		}
		if !q.Available {
			return nil, nil, "Esse ponto está fora da nossa área de entrega ativa no momento.", geocoded, nil
		}
		distQuote = q
	}

	if !cfg.UseAreas && (distQuote == nil || !distQuote.Available) {
		return nil, nil, "Não consegui calcular a entrega por distância. Envie sua localização pelo WhatsApp ou fale com a loja.", geocoded, nil
	}

	useDistanceQuote := distQuote != nil && (areaErr != nil || !cfg.UseAreas)
	street := rawAddr
	if street == "" && hasCoords {
		street = fmt.Sprintf("Localização (%.5f, %.5f)", lat, lng)
	}
	neighborhood := geocodedNeighborhood
	if area != nil {
		neighborhood = area.Name
	}
	if neighborhood == "" && street == "" {
		neighborhood = "Localização"
	}
	address := domain.Address{
		Neighborhood: neighborhood,
		Street:       street,
		CEP:          cep,
	}
	if useDistanceQuote {
		label := "Por distância"
		if distQuote.Polygon != nil {
			label = distQuote.Polygon.Name
		} else if distQuote.Band != nil {
			label = distQuote.Band.Name
		}
		cartQuote := domain.CartDeliveryQuote{
			Source: distQuote.Source, Label: label, FeeCents: distQuote.FeeCents,
			MinOrderCents: distQuote.MinOrderCents, FreeAboveCents: distQuote.FreeAboveCents,
			ETAMinMinutes: distQuote.ETAMinMinutes, ETAMaxMinutes: distQuote.ETAMaxMinutes,
		}
		if _, err := s.st.SetCartDistanceQuote(ctx, customerID, cartQuote, address, now); err != nil {
			return nil, nil, "", geocoded, err
		}
		view, err := s.st.GetCartView(ctx, customerID, settings, s.cfg.Location, now)
		if err != nil {
			return nil, nil, "", geocoded, err
		}
		return nil, view, "", geocoded, nil
	}

	if areaErr != nil {
		areas, _ := s.st.ListDeliveryAreas(ctx, false)
		var lines []string
		for _, a := range areas {
			lines = append(lines, fmt.Sprintf("• %s — taxa %s", a.Name, domain.FormatBRL(a.FeeCents)))
		}
		msg := "Não encontrei uma área de entrega para esse endereço."
		if cfg != nil && !cfg.UseAreas && cfg.StoreLat != 0 && !hasCoords {
			msg = "Não consegui validar esse endereço só pelo texto. Envie sua *localização* aqui no WhatsApp (clipe → Localização) ou informe um bairro/CEP cadastrado."
		}
		if len(lines) > 0 {
			msg += "\n\nÁreas atendidas:\n" + joinLines(lines)
		}
		return nil, nil, msg, geocoded, nil
	}

	address.Neighborhood = area.Name
	if _, err := s.st.SetCartAddress(ctx, customerID, *area, address, now); err != nil {
		return nil, nil, "", geocoded, err
	}
	view, err := s.st.GetCartView(ctx, customerID, settings, s.cfg.Location, now)
	if err != nil {
		return nil, nil, "", geocoded, err
	}
	return area, view, "", geocoded, nil
}

func geocodedAreaText(address map[string]string) string {
	keys := []string{"neighbourhood", "suburb", "city_district", "quarter", "borough", "village", "town", "municipality", "city"}
	seen := make(map[string]struct{}, len(keys))
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		value := strings.TrimSpace(address[key])
		if value == "" {
			continue
		}
		normalized := strings.ToLower(value)
		if _, ok := seen[normalized]; ok {
			continue
		}
		seen[normalized] = struct{}{}
		values = append(values, value)
	}
	return strings.Join(values, " ")
}

func (s *Service) send(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, body string, now time.Time) {
	body = domain.CleanText(body, 6000)
	if body == "" {
		return
	}
	chunks := splitMessage(body, 3500)
	for _, chunk := range chunks {
		if err := s.sleepJitter(ctx); err != nil {
			return
		}
		id, err := s.msg.SendText(ctx, customer.WAJID, chunk)
		if err != nil {
			s.log.Error("enviar mensagem", "err", err, "conversation_id", conv.ID)
			return
		}
		sentAt := time.Now().UTC()
		msg, err := s.st.AddMessage(ctx, conv.ID, id, "out", "bot", chunk, "", sentAt)
		if err != nil {
			s.log.Error("gravar mensagem enviada", "err", err, "conversation_id", conv.ID)
			continue
		}
		s.pub.Publish(notify.Event{Type: "message.outbound", At: sentAt, Data: map[string]any{
			"conversation_id": conv.ID, "message_id": msg.ID, "author": "bot", "preview": truncate(chunk, 120),
		}})
	}
	s.pub.Publish(notify.Event{Type: "conversation.updated", At: now, Data: map[string]any{"conversation_id": conv.ID}})
}

func (s *Service) sendFallback(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, now time.Time) {
	msg := settings.Messages["fallback"]
	if msg == "" {
		msg = "Desculpe, não entendi. Posso mostrar o cardápio, montar seu pedido e calcular a entrega."
	}
	s.send(ctx, customer, conv, msg, now)
}

func (s *Service) sendOnce(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, body string, now time.Time) {
	if body == "" {
		return
	}
	// Evita repetir a mesma notificação em menos de 2 minutos.
	key := fmt.Sprintf("notice:%d:%s", customer.ID, hashShort(body))
	if last, err := s.st.GetMeta(ctx, key); err == nil {
		if t := parseDBTime(last); t.After(now.Add(-2 * time.Minute)) {
			return
		}
	}
	s.send(ctx, customer, conv, body, now)
	_ = s.st.SetMeta(ctx, key, now.Format(time.RFC3339Nano))
}

func (s *Service) sleepJitter(ctx context.Context) error {
	lo, hi := s.cfg.Bot.SendJitterMin, s.cfg.Bot.SendJitterMax
	if hi <= 0 {
		return nil
	}
	if lo < 0 {
		lo = 0
	}
	d := lo
	if hi > lo {
		d = lo + time.Duration(randInt63n(int64(hi-lo)))
	}
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Service) allowRate(customerID int64, now time.Time) bool {
	rate := s.cfg.Bot.RatePerMinute
	burst := s.cfg.Bot.RateBurst
	if rate <= 0 {
		return true
	}
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	b, ok := s.buckets[customerID]
	if !ok {
		b = &rateBucket{tokens: float64(burst), last: now}
		s.buckets[customerID] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(float64(burst), b.tokens+elapsed*float64(rate)/60)
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true
	}
	return false
}

func (s *Service) handleRateLimited(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, now time.Time) {
	s.rateMu.Lock()
	b := s.buckets[customer.ID]
	notifyNow := b == nil || now.Sub(b.lastNotice) > time.Minute
	if b != nil && notifyNow {
		b.lastNotice = now
	}
	s.rateMu.Unlock()
	strikes, err := s.st.AddStrikes(ctx, customer.ID, s.cfg.Bot.MaxStrikes, now.Add(s.cfg.Bot.StrikeBlock), now)
	if err == nil && strikes >= s.cfg.Bot.MaxStrikes {
		s.sendOnce(ctx, customer, conv, settings.Messages["blocked"], now)
		s.pub.Publish(notify.Event{Type: "customer.blocked", At: now, Data: map[string]any{"customer_id": customer.ID, "strikes": strikes}})
		return
	}
	if notifyNow {
		s.sendOnce(ctx, customer, conv, settings.Messages["rate_limited"], now)
	}
}

func (s *Service) publishGuardRejection(ctx context.Context, customer *domain.Customer, violations []string, model string) {
	_ = s.st.InsertAudit(ctx, domain.AuditEntry{
		ActorType: domain.ActorBot, ActorLabel: model, Action: "bot.guard_rejected",
		EntityType: "customer", EntityID: customer.ID,
		AfterJSON: fmt.Sprintf(`{"violations":%q}`, joinTexts(violations)),
		CreatedAt: time.Now().UTC(),
	})
}

func phoneFromJID(jid string) string {
	user, _, _ := strings.Cut(jid, "@")
	return domain.Digits(user)
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func hashShort(s string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return fmt.Sprintf("%08x", h.Sum32())
}

func randInt63n(n int64) int64 {
	if n <= 0 {
		return 0
	}
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return time.Now().UnixNano() % n
	}
	var v int64
	for _, c := range b {
		v = v<<8 | int64(c)
	}
	if v < 0 {
		v = -v
	}
	return v % n
}
