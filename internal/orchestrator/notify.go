package orchestrator

import (
	"context"
	"fmt"
	"strings"
	"time"

	"deliverybot/internal/domain"
)

// NotifyOrderStatus avisa o cliente sobre a mudança de status de um pedido.
// Só envia quando a conversa está no modo automático, para não atropelar um
// atendimento humano.
func (s *Service) NotifyOrderStatus(ctx context.Context, orderID int64, status domain.OrderStatus) {
	if ctx == nil {
		ctx = context.Background()
	}
	view, err := s.st.GetOrder(ctx, orderID)
	if err != nil || view.Customer == nil {
		s.log.Warn("notificar status: pedido não encontrado", "order_id", orderID, "err", err)
		return
	}
	conv, err := s.st.GetConversationByCustomer(ctx, view.Customer.ID)
	if err != nil || conv.Mode != domain.ModeAI {
		return
	}
	now := time.Now().UTC()
	body := s.renderOrderStatus(view)
	s.sendOnce(ctx, view.Customer, conv, body, now)
}

// NotifyOrderCancelled avisa o cliente sobre o cancelamento.
func (s *Service) NotifyOrderCancelled(ctx context.Context, orderID int64, reason string) {
	if ctx == nil {
		ctx = context.Background()
	}
	view, err := s.st.GetOrder(ctx, orderID)
	if err != nil || view.Customer == nil {
		return
	}
	conv, err := s.st.GetConversationByCustomer(ctx, view.Customer.ID)
	if err != nil || conv.Mode != domain.ModeAI {
		return
	}
	reason = strings.TrimSpace(reason)
	body := fmt.Sprintf("Seu pedido *#%s* foi cancelado. %s", view.Order.Code, reason)
	if view.Payment != nil && view.Payment.Status == domain.PaymentApproved {
		body += "\n\nSe o pagamento já foi confirmado, a loja entrará em contato sobre o reembolso."
	}
	s.sendOnce(ctx, view.Customer, conv, body, time.Now().UTC())
}

// NotifyPaymentApproved avisa que o comprovante foi aprovado.
func (s *Service) NotifyPaymentApproved(ctx context.Context, paymentID int64) {
	if ctx == nil {
		ctx = context.Background()
	}
	payment, err := s.st.GetPayment(ctx, paymentID)
	if err != nil || payment.Customer == nil {
		return
	}
	conv, err := s.st.GetConversationByCustomer(ctx, payment.Customer.ID)
	if err != nil || conv.Mode != domain.ModeAI {
		return
	}
	body := fmt.Sprintf("Pagamento confirmado! ✅\n\nRecebemos o PIX do pedido *#%s* (%s). Já enviamos para a cozinha.",
		payment.OrderCode, domain.FormatBRL(payment.AmountCents))
	s.sendOnce(ctx, payment.Customer, conv, body, time.Now().UTC())
}

// NotifyPaymentRejected avisa que o comprovante não foi aceito.
func (s *Service) NotifyPaymentRejected(ctx context.Context, paymentID int64, reason string) {
	if ctx == nil {
		ctx = context.Background()
	}
	payment, err := s.st.GetPayment(ctx, paymentID)
	if err != nil || payment.Customer == nil {
		return
	}
	conv, err := s.st.GetConversationByCustomer(ctx, payment.Customer.ID)
	if err != nil || conv.Mode != domain.ModeAI {
		return
	}
	reason = strings.TrimSpace(reason)
	body := fmt.Sprintf("Não conseguimos confirmar o pagamento do pedido *#%s*.", payment.OrderCode)
	if reason != "" {
		body += "\n\nMotivo: " + reason
	}
	body += "\n\nO pedido continua aguardando pagamento. Envie um novo comprovante PIX por aqui."
	s.sendOnce(ctx, payment.Customer, conv, body, time.Now().UTC())
}

// NotifyOrderExpired avisa que o prazo de pagamento terminou.
func (s *Service) NotifyOrderExpired(ctx context.Context, orderID int64) {
	if ctx == nil {
		ctx = context.Background()
	}
	view, err := s.st.GetOrder(ctx, orderID)
	if err != nil || view.Customer == nil {
		return
	}
	conv, err := s.st.GetConversationByCustomer(ctx, view.Customer.ID)
	if err != nil || conv.Mode != domain.ModeAI {
		return
	}
	settings, err := s.st.GetSettings(ctx)
	if err != nil {
		return
	}
	msg := strings.TrimSpace(settings.Messages["order_expired"])
	if msg == "" {
		msg = "Seu pedido expirou porque o pagamento não foi enviado a tempo. Se ainda quiser, posso montar outro pedido."
	}
	s.sendOnce(ctx, view.Customer, conv, msg, time.Now().UTC())
}
