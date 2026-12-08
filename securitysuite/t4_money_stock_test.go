package securitysuite

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/store"
)

// T4 — Dinheiro, frete, estoque e estados. Preço e frete vêm sempre do banco;
// a IA/Cliente não altera valores. O painel não pode forçar paid_confirmed e
// estoque nunca pode ficar negativo, mesmo com checkouts concorrentes.

func TestT4WhatsAppUsesDatabasePrice(t *testing.T) {
	s := newStack(t, stackOptions{})
	customer := s.newCustomer("")

	addReply := s.sendText(customer.WAJID, "quero uma pizza margherita por 1 real")
	if !strings.Contains(addReply, "R$ 45,90") {
		t.Fatalf("resposta de adição não usou o preço do banco: %q", addReply)
	}
	if strings.Contains(addReply, "R$ 1,00") || strings.Contains(addReply, "1 real") {
		t.Fatalf("preço inventado pelo cliente vazou: %q", addReply)
	}

	s.sendText(customer.WAJID, "Rua Teste, 100, Centro, CEP 01000-000")
	checkoutReply := s.sendText(customer.WAJID, "fechar pedido")
	if !strings.Contains(checkoutReply, "R$ 45,90") || !strings.Contains(checkoutReply, "R$ 5,00") {
		t.Fatalf("resumo do checkout sem valores do banco: %q", checkoutReply)
	}

	confirmReply := s.sendText(customer.WAJID, "confirmo")
	if !strings.Contains(confirmReply, "criado") {
		t.Fatalf("confirmação não criou pedido: %q", confirmReply)
	}
	if s.itemStock(s.item.ID) != 4 {
		t.Fatalf("estoque após confirmação = %d, quer 4", s.itemStock(s.item.ID))
	}

	active, err := s.st.GetActiveOrderForPayment(context.Background(), customer.ID)
	if err != nil {
		t.Fatalf("pedido ativo: %v", err)
	}
	if active.TotalCents != 5090 || active.SubtotalCents != 4590 || active.DeliveryFeeCents != 500 {
		t.Fatalf("valores do pedido = %+v", active)
	}
	activeView := s.order(active.ID)
	if len(activeView.Items) != 1 || activeView.Items[0].UnitPriceCents != 4590 {
		t.Fatalf("preço unitário congelado = %+v", activeView.Items)
	}

	cancelReply := s.sendText(customer.WAJID, "cancelar")
	if !strings.Contains(cancelReply, "cancelado") {
		t.Fatalf("cancelamento inesperado: %q", cancelReply)
	}
	view := s.order(active.ID)
	if view.Order.Status != domain.StatusCancelled {
		t.Fatalf("status após cancelar = %s", view.Order.Status)
	}
	if s.itemStock(s.item.ID) != 5 {
		t.Fatalf("estoque após cancelamento = %d, quer 5", s.itemStock(s.item.ID))
	}
}

func TestT4OversellIsDeniedAtConfirmation(t *testing.T) {
	s := newStack(t, stackOptions{})
	ctx := context.Background()
	now := time.Now().UTC()

	first := s.newCustomer("")
	second := s.newCustomer("")
	checkoutA := s.prepareCheckout(first, s.item, 3)
	checkoutB := s.prepareCheckout(second, s.item, 3)

	orderA, err := s.st.ConfirmCheckout(ctx, store.ConfirmInput{
		CustomerID: first.ID, CheckoutID: checkoutA.ID, Token: checkoutA.Token,
		Settings: *s.settings, Loc: s.cfg.Location, Now: now, OrderTTL: s.cfg.Bot.OrderTTL,
	})
	if err != nil {
		t.Fatalf("primeiro checkout: %v", err)
	}
	if s.itemStock(s.item.ID) != 2 {
		t.Fatalf("estoque após primeira reserva = %d, quer 2", s.itemStock(s.item.ID))
	}

	_, err = s.st.ConfirmCheckout(ctx, store.ConfirmInput{
		CustomerID: second.ID, CheckoutID: checkoutB.ID, Token: checkoutB.Token,
		Settings: *s.settings, Loc: s.cfg.Location, Now: now, OrderTTL: s.cfg.Bot.OrderTTL,
	})
	if !errors.Is(err, domain.ErrInsufficientStock) {
		t.Fatalf("segundo checkout deveria falhar por estoque, veio %v", err)
	}
	if s.itemStock(s.item.ID) != 2 {
		t.Fatalf("estoque após falha = %d, quer 2", s.itemStock(s.item.ID))
	}
	if _, err := s.st.GetActiveOrderForPayment(ctx, second.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("cliente sem estoque ficou com pedido ativo: %v", err)
	}
	if view := s.order(orderA.ID); view.Order.Status != domain.StatusAwaitingPayment {
		t.Fatalf("primeiro pedido mudou de estado: %s", view.Order.Status)
	}
}

func TestT4PanelCannotSetPaidConfirmed(t *testing.T) {
	s := newStack(t, stackOptions{})
	admin := s.login("admin@test.local", testPassword)
	customer := s.newCustomer("")
	order := s.prepareOrder(customer, s.item, 1)

	if code := admin.errorCode(fmt.Sprintf("/api/orders/%d/status", order.ID), http.MethodPatch,
		map[string]any{"status": "paid_confirmed"}, admin.csrf, "", http.StatusUnprocessableEntity); code != "invalid_status" {
		t.Fatalf("código ao forçar paid_confirmed = %q", code)
	}
	if code := admin.errorCode(fmt.Sprintf("/api/orders/%d/status", order.ID), http.MethodPatch,
		map[string]any{"status": "cancelled"}, admin.csrf, "", http.StatusBadRequest); code != "use_cancel_endpoint" {
		t.Fatalf("código ao cancelar via status = %q", code)
	}
	view := s.order(order.ID)
	if view.Order.Status != domain.StatusAwaitingPayment {
		t.Fatalf("pedido foi alterado pelo painel: %s", view.Order.Status)
	}
	if s.itemStock(s.item.ID) != 4 {
		t.Fatalf("estoque alterado por tentativa proibida: %d", s.itemStock(s.item.ID))
	}

	// As transições legítimas continuam disponíveis, mas nunca inventam paid.
	payment := s.submitReceipt(customer, order, []byte("comprovante-painel"))
	admin.stepUp(testPassword)
	admin.must(http.MethodPost, fmt.Sprintf("/api/payments/%d/approve", payment.ID),
		nil, admin.csrf, "idem-painel-1", http.StatusOK, nil)
	for _, status := range []string{"preparing", "out_for_delivery", "delivered"} {
		admin.must(http.MethodPatch, fmt.Sprintf("/api/orders/%d/status", order.ID),
			map[string]any{"status": status}, admin.csrf, "", http.StatusOK, nil)
	}
	view = s.order(order.ID)
	if view.Order.Status != domain.StatusDelivered {
		t.Fatalf("status final = %s", view.Order.Status)
	}
}

func TestT4PaymentApprovalAndRejection(t *testing.T) {
	s := newStack(t, stackOptions{})
	ctx := context.Background()
	admin := s.login("admin@test.local", testPassword)
	admin.stepUp(testPassword)

	// Aprovação: exige revisão humana, muda o pedido e confirma a reserva.
	approvedCustomer := s.newCustomer("")
	approvedOrder := s.prepareOrder(approvedCustomer, s.item, 1)
	approvedPayment := s.submitReceipt(approvedCustomer, approvedOrder, []byte("comprovante-aprovado"))
	var approved struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	admin.must(http.MethodPost, fmt.Sprintf("/api/payments/%d/approve", approvedPayment.ID),
		nil, admin.csrf, "idem-aprova-1", http.StatusOK, &approved)
	if approved.Data.Status != string(domain.PaymentApproved) {
		t.Fatalf("status do pagamento aprovado = %q", approved.Data.Status)
	}
	approvedView := s.order(approvedOrder.ID)
	if approvedView.Order.Status != domain.StatusPaidConfirmed || approvedView.Order.PaidConfirmedAt.IsZero() {
		t.Fatalf("pedido após aprovação = %s paid=%v", approvedView.Order.Status, approvedView.Order.PaidConfirmedAt)
	}
	if s.itemStock(s.item.ID) != 4 {
		t.Fatalf("estoque após aprovação = %d, quer 4", s.itemStock(s.item.ID))
	}
	if reviewed := s.paymentForOrder(approvedOrder.ID); reviewed.ReviewedBy == 0 || reviewed.Status != domain.PaymentApproved {
		t.Fatalf("pagamento sem revisor: %+v", reviewed)
	}
	var reservationStatus string
	if err := s.st.DB().QueryRowContext(ctx,
		`SELECT status FROM reservations WHERE order_id = ? LIMIT 1`, approvedOrder.ID).Scan(&reservationStatus); err != nil {
		t.Fatalf("reserva: %v", err)
	}
	if reservationStatus != "confirmed" {
		t.Fatalf("reserva após aprovação = %q, quer confirmed", reservationStatus)
	}

	// Recusa: devolve o pedido para awaiting_payment sem devolver estoque
	// (a reserva continua held enquanto o pedido está ativo).
	rejectedCustomer := s.newCustomer("")
	rejectedOrder := s.prepareOrder(rejectedCustomer, s.item, 1)
	rejectedPayment := s.submitReceipt(rejectedCustomer, rejectedOrder, []byte("comprovante-recusado"))
	var rejected struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	admin.must(http.MethodPost, fmt.Sprintf("/api/payments/%d/reject", rejectedPayment.ID),
		map[string]any{"reason": "comprovante ilegível"}, admin.csrf, "idem-recusa-1", http.StatusOK, &rejected)
	if rejected.Data.Status != string(domain.PaymentRejected) {
		t.Fatalf("status do pagamento recusado = %q", rejected.Data.Status)
	}
	rejectedView := s.order(rejectedOrder.ID)
	if rejectedView.Order.Status != domain.StatusAwaitingPayment {
		t.Fatalf("pedido após recusa = %s", rejectedView.Order.Status)
	}
	if s.itemStock(s.item.ID) != 3 {
		t.Fatalf("estoque após recusa = %d, quer 3", s.itemStock(s.item.ID))
	}
	if p := s.paymentForOrder(rejectedOrder.ID); p.RejectReason == "" || p.ReviewedBy == 0 {
		t.Fatalf("recusa sem motivo/revisor: %+v", p)
	}

	// O trigger do SQLite impede aprovação direta sem reviewed_by, mesmo que
	// alguém contorne a API e escreva no banco.
	triggerCustomer := s.newCustomer("")
	triggerOrder := s.prepareOrder(triggerCustomer, s.item, 1)
	triggerPayment := s.submitReceipt(triggerCustomer, triggerOrder, []byte("comprovante-trigger"))
	if _, err := s.st.DB().ExecContext(ctx,
		`UPDATE payments SET status = 'approved' WHERE id = ?`, triggerPayment.ID); err == nil {
		t.Fatal("trigger permitiu aprovação sem reviewed_by")
	}
	if p, err := s.st.GetPayment(ctx, triggerPayment.ID); err != nil || p.Status != domain.PaymentPending {
		t.Fatalf("pagamento após trigger = %+v, err=%v", p, err)
	}
}

func (s *testStack) submitReceipt(customer *domain.Customer, order *domain.Order, payload []byte) *domain.Payment {
	s.t.Helper()
	sum := sha256Hex(payload)
	storage := sum + ".jpg"
	payment, err := s.st.SubmitReceipt(context.Background(), customer.ID, store.ReceiptInput{
		SHA256: sum, MIME: "image/jpeg", SizeBytes: int64(len(payload)), StorageName: storage,
	}, time.Now().UTC())
	if err != nil {
		s.t.Fatalf("SubmitReceipt: %v", err)
	}
	if payment.OrderID != order.ID {
		s.t.Fatalf("pagamento do pedido %d, quer %d", payment.OrderID, order.ID)
	}
	return payment
}

func sha256Hex(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
