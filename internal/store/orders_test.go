package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"deliverybot/internal/domain"
)

type orderFixture struct {
	st       *Store
	settings *domain.StoreSettings
	area     *domain.DeliveryArea
	item     *domain.Item
	now      time.Time
}

func newOrderFixture(t *testing.T, stock int64) *orderFixture {
	t.Helper()
	ctx := context.Background()
	st := openTestStore(t, t.TempDir()+"/bot.db")
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	now := time.Date(2026, 12, 5, 19, 0, 0, 0, time.UTC)
	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	in := *settings
	in.OpenOverride = domain.OpenAlways
	in.MinOrderCents = 0
	settings, err = st.UpdateSettings(ctx, in, settings.Version, now)
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	cat, err := st.CreateCategory(ctx, "Pizzas", 1, true, now)
	if err != nil {
		t.Fatalf("CreateCategory: %v", err)
	}
	item, err := st.CreateItem(ctx, ItemInput{
		CategoryID: cat.ID, Name: "Pizza Teste", PriceCents: 4000,
		StockQty: stock, TrackStock: true, Active: true,
	}, now)
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	area, err := st.CreateDeliveryArea(ctx, DeliveryAreaInput{
		Name: "Centro", CEPPrefixes: "01000", FeeCents: 500,
		ETAMinMinutes: 20, ETAMaxMinutes: 40, MinOrderCents: 0, Active: true,
	}, now)
	if err != nil {
		t.Fatalf("CreateDeliveryArea: %v", err)
	}
	return &orderFixture{st: st, settings: settings, area: area, item: item, now: now}
}

// checkoutFor cria cliente, carrinho, endereco e checkout prontos para confirmar.
func (f *orderFixture) checkoutFor(t *testing.T, n int) (int64, *domain.CheckoutSession) {
	t.Helper()
	ctx := context.Background()
	jid := fmt.Sprintf("551199999%04d@s.whatsapp.net", n)
	customer, err := f.st.GetOrCreateCustomer(ctx, jid, fmt.Sprintf("551199999%04d", n), "Cliente", f.now)
	if err != nil {
		t.Fatalf("GetOrCreateCustomer: %v", err)
	}
	if _, err := f.st.AddCartItem(ctx, customer.ID, f.item.ID, 1, "", nil, f.settings, time.UTC, f.now); err != nil {
		t.Fatalf("AddCartItem: %v", err)
	}
	address := domain.Address{Neighborhood: f.area.Name, Street: "Rua Um, 123", CEP: "01000-000"}
	if _, err := f.st.SetCartAddress(ctx, customer.ID, *f.area, address, f.now); err != nil {
		t.Fatalf("SetCartAddress: %v", err)
	}
	checkout, err := f.st.CreateCheckout(ctx, CheckoutInput{
		CustomerID: customer.ID, Settings: *f.settings, Loc: time.UTC, Now: f.now, TTL: 10 * time.Minute,
	})
	if err != nil {
		t.Fatalf("CreateCheckout: %v", err)
	}
	return customer.ID, checkout
}

func TestConcurrentCheckoutRespectsStock(t *testing.T) {
	const stock = 5
	const buyers = 12
	f := newOrderFixture(t, stock)

	type pending struct {
		customerID int64
		checkout   *domain.CheckoutSession
	}
	items := make([]pending, 0, buyers)
	for i := 0; i < buyers; i++ {
		customerID, checkout := f.checkoutFor(t, i)
		items = append(items, pending{customerID: customerID, checkout: checkout})
	}

	var wg sync.WaitGroup
	results := make(chan error, buyers)
	for _, p := range items {
		wg.Add(1)
		go func(p pending) {
			defer wg.Done()
			_, err := f.st.ConfirmCheckout(context.Background(), ConfirmInput{
				CustomerID: p.customerID, CheckoutID: p.checkout.ID, Token: p.checkout.Token,
				Settings: *f.settings, Loc: time.UTC, Now: f.now, OrderTTL: 30 * time.Minute,
			})
			results <- err
		}(p)
	}
	wg.Wait()
	close(results)

	success, stockErrors := 0, 0
	for err := range results {
		var verr *domain.ValidationError
		switch {
		case err == nil:
			success++
		case errors.Is(err, domain.ErrInsufficientStock):
			stockErrors++
		case errors.As(err, &verr) && verr.Field == "cart":
			// A validacao do carrinho detecta o estoque antes do UPDATE.
			stockErrors++
		default:
			t.Fatalf("erro inesperado na confirmacao concorrente: %v", err)
		}
	}
	if success != stock {
		t.Fatalf("pedidos confirmados = %d, quer %d", success, stock)
	}
	if stockErrors != buyers-stock {
		t.Fatalf("erros de estoque = %d, quer %d", stockErrors, buyers-stock)
	}

	ctx := context.Background()
	it, err := f.st.GetItem(ctx, f.item.ID)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if it.StockQty != 0 {
		t.Fatalf("estoque final = %d, quer 0", it.StockQty)
	}
	reserved, err := f.st.ReservationTotals(ctx)
	if err != nil {
		t.Fatalf("ReservationTotals: %v", err)
	}
	if reserved[f.item.ID] != stock {
		t.Fatalf("reservas ativas = %d, quer %d", reserved[f.item.ID], stock)
	}
}

func TestDistanceDeliveryQuotePersistsThroughCheckout(t *testing.T) {
	f := newOrderFixture(t, 2)
	ctx := context.Background()
	customer, err := f.st.GetOrCreateCustomer(ctx, "5511999999999@s.whatsapp.net", "5511999999999", "Cliente", f.now)
	if err != nil {
		t.Fatalf("GetOrCreateCustomer: %v", err)
	}
	if _, err := f.st.AddCartItem(ctx, customer.ID, f.item.ID, 1, "", nil, f.settings, time.UTC, f.now); err != nil {
		t.Fatalf("AddCartItem: %v", err)
	}
	quote := domain.CartDeliveryQuote{
		Source: domain.DeliverySourceBand, Label: "Raio 3 km", FeeCents: 590,
		ETAMinMinutes: 20, ETAMaxMinutes: 35,
	}
	address := domain.Address{Neighborhood: "Localização", Street: "Rua Teste, 100"}
	if _, err := f.st.SetCartDistanceQuote(ctx, customer.ID, quote, address, f.now); err != nil {
		t.Fatalf("SetCartDistanceQuote: %v", err)
	}
	view, err := f.st.GetCartView(ctx, customer.ID, f.settings, time.UTC, f.now)
	if err != nil {
		t.Fatalf("GetCartView: %v", err)
	}
	if view.Cart.AreaID != 0 || view.AreaName != quote.Label || view.DeliveryFeeCents != quote.FeeCents {
		t.Fatalf("cotação não foi aplicada ao carrinho: %+v", view)
	}

	checkout, err := f.st.CreateCheckout(ctx, CheckoutInput{
		CustomerID: customer.ID, Settings: *f.settings, Loc: time.UTC, Now: f.now, TTL: 10 * time.Minute,
	})
	if err != nil {
		t.Fatalf("CreateCheckout sem área: %v", err)
	}
	if checkout.AreaID != 0 || checkout.DeliveryFeeCents != quote.FeeCents {
		t.Fatalf("checkout perdeu cotação por distância: %+v", checkout)
	}
	order, err := f.st.ConfirmCheckoutOwned(ctx, ConfirmInput{
		CustomerID: customer.ID, CheckoutID: checkout.ID, Settings: *f.settings,
		Loc: time.UTC, Now: f.now, OrderTTL: 30 * time.Minute,
	})
	if err != nil {
		t.Fatalf("ConfirmCheckoutOwned: %v", err)
	}
	if order.AreaID != 0 || order.DeliveryFeeCents != quote.FeeCents || order.Address.Street != address.Street {
		t.Fatalf("pedido perdeu cotação/endereço por distância: %+v", order)
	}
}

func TestCancelRestocksOnceAndIsIdempotent(t *testing.T) {
	f := newOrderFixture(t, 2)
	customerID, checkout := f.checkoutFor(t, 1)
	ctx := context.Background()
	order, err := f.st.ConfirmCheckout(ctx, ConfirmInput{
		CustomerID: customerID, CheckoutID: checkout.ID, Token: checkout.Token,
		Settings: *f.settings, Loc: time.UTC, Now: f.now, OrderTTL: 30 * time.Minute,
	})
	if err != nil {
		t.Fatalf("ConfirmCheckout: %v", err)
	}
	if it, _ := f.st.GetItem(ctx, f.item.ID); it.StockQty != 1 {
		t.Fatalf("estoque apos reserva = %d, quer 1", it.StockQty)
	}
	params := CancelParams{
		OrderID: order.ID, CustomerID: customerID,
		Actor:  domain.AuditEntry{ActorType: domain.ActorCustomer, ActorID: customerID, ActorLabel: "cliente"},
		Reason: "desisti", Now: f.now.Add(time.Minute),
	}
	cancelled, err := f.st.CancelOrder(ctx, params)
	if err != nil {
		t.Fatalf("CancelOrder: %v", err)
	}
	if cancelled.Status != domain.StatusCancelled {
		t.Fatalf("status = %s", cancelled.Status)
	}
	if it, _ := f.st.GetItem(ctx, f.item.ID); it.StockQty != 2 {
		t.Fatalf("estoque apos cancelamento = %d, quer 2", it.StockQty)
	}
	// Repetir nao devolve estoque de novo.
	if _, err := f.st.CancelOrder(ctx, params); err != nil {
		t.Fatalf("cancelamento idempotente: %v", err)
	}
	if it, _ := f.st.GetItem(ctx, f.item.ID); it.StockQty != 2 {
		t.Fatalf("estoque apos cancelamento repetido = %d, quer 2", it.StockQty)
	}
}

func TestCancelAfterOutForDeliveryIsDenied(t *testing.T) {
	f := newOrderFixture(t, 3)
	customerID, checkout := f.checkoutFor(t, 2)
	ctx := context.Background()
	order, err := f.st.ConfirmCheckout(ctx, ConfirmInput{
		CustomerID: customerID, CheckoutID: checkout.ID, Token: checkout.Token,
		Settings: *f.settings, Loc: time.UTC, Now: f.now, OrderTTL: 30 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Aprova o pagamento diretamente no armazenamento para chegar a preparando.
	admin, err := f.st.CreateUser(ctx, "admin@test.local", "Admin", "$argon2id$v=19$m=64,t=1,p=1$c2FsdA$aGFzaA", domain.RoleAdmin, f.now)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	payment, err := f.st.SubmitReceipt(ctx, customerID, ReceiptInput{
		SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		MIME:   "image/jpeg", SizeBytes: 10, StorageName: "a.jpg",
	}, f.now.Add(time.Minute))
	if err != nil {
		t.Fatalf("SubmitReceipt: %v", err)
	}
	if _, err := f.st.ApprovePayment(ctx, payment.ID, admin.ID, "admin", "", "", f.now.Add(2*time.Minute)); err != nil {
		t.Fatalf("ApprovePayment: %v", err)
	}
	for _, target := range []domain.OrderStatus{domain.StatusPreparing, domain.StatusOutForDelivery} {
		if _, err := f.st.AdvanceOrderStatus(ctx, order.ID, target, domain.AuditEntry{
			ActorType: domain.ActorHuman, ActorID: 1, ActorLabel: "admin",
		}, "", f.now.Add(3*time.Minute)); err != nil {
			t.Fatalf("AdvanceOrderStatus %s: %v", target, err)
		}
	}
	_, err = f.st.CancelOrder(ctx, CancelParams{
		OrderID: order.ID, Actor: domain.AuditEntry{ActorType: domain.ActorHuman, ActorID: 1},
		Reason: "atraso", Now: f.now.Add(4 * time.Minute),
	})
	if !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("cancelar em rota = %v, quer ErrInvalidTransition", err)
	}
}

func TestExpireOrderReleasesStock(t *testing.T) {
	f := newOrderFixture(t, 1)
	customerID, checkout := f.checkoutFor(t, 3)
	ctx := context.Background()
	order, err := f.st.ConfirmCheckout(ctx, ConfirmInput{
		CustomerID: customerID, CheckoutID: checkout.ID, Token: checkout.Token,
		Settings: *f.settings, Loc: time.UTC, Now: f.now, OrderTTL: 30 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	expired, err := f.st.ExpireOrders(ctx, f.now.Add(31*time.Minute))
	if err != nil {
		t.Fatalf("ExpireOrders: %v", err)
	}
	if len(expired) != 1 || expired[0].ID != order.ID || expired[0].Status != domain.StatusExpired {
		t.Fatalf("expirados = %+v", expired)
	}
	if it, _ := f.st.GetItem(ctx, f.item.ID); it.StockQty != 1 {
		t.Fatalf("estoque apos expiracao = %d, quer 1", it.StockQty)
	}
	// Rodar de novo nao encontra mais nada nem duplica liberacao.
	again, err := f.st.ExpireOrders(ctx, f.now.Add(32*time.Minute))
	if err != nil || len(again) != 0 {
		t.Fatalf("segunda expiracao = %v, %v", again, err)
	}
	if it, _ := f.st.GetItem(ctx, f.item.ID); it.StockQty != 1 {
		t.Fatalf("estoque apos segunda expiracao = %d, quer 1", it.StockQty)
	}
}

func TestCheckoutTokenRequiredAndSingleUse(t *testing.T) {
	f := newOrderFixture(t, 2)
	customerID, checkout := f.checkoutFor(t, 4)
	ctx := context.Background()
	in := ConfirmInput{
		CustomerID: customerID, CheckoutID: checkout.ID, Token: "token-errado",
		Settings: *f.settings, Loc: time.UTC, Now: f.now, OrderTTL: 30 * time.Minute,
	}
	if _, err := f.st.ConfirmCheckout(ctx, in); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("token errado = %v, quer ErrUnauthorized", err)
	}
	in.Token = checkout.Token
	first, err := f.st.ConfirmCheckout(ctx, in)
	if err != nil {
		t.Fatalf("primeira confirmacao: %v", err)
	}
	second, err := f.st.ConfirmCheckout(ctx, in)
	if err != nil {
		t.Fatalf("replay deveria devolver o mesmo pedido: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("replay criou pedido %d, quer %d", second.ID, first.ID)
	}
	if it, _ := f.st.GetItem(ctx, f.item.ID); it.StockQty != 1 {
		t.Fatalf("estoque = %d, quer 1 (uma unica reserva)", it.StockQty)
	}
}

func TestPaidConfirmedRequiresReviewer(t *testing.T) {
	f := newOrderFixture(t, 1)
	customerID, checkout := f.checkoutFor(t, 5)
	ctx := context.Background()
	order, err := f.st.ConfirmCheckout(ctx, ConfirmInput{
		CustomerID: customerID, CheckoutID: checkout.ID, Token: checkout.Token,
		Settings: *f.settings, Loc: time.UTC, Now: f.now, OrderTTL: 30 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	// O painel nunca define paid_confirmed diretamente.
	_, err = f.st.AdvanceOrderStatus(ctx, order.ID, domain.StatusPaidConfirmed, domain.AuditEntry{
		ActorType: domain.ActorHuman, ActorID: 1,
	}, "", f.now.Add(time.Minute))
	if !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("paid_confirmed direto = %v, quer ErrInvalidTransition", err)
	}
}

func TestPaymentApproveIsIdempotentAndKeepsStock(t *testing.T) {
	f := newOrderFixture(t, 2)
	customerID, checkout := f.checkoutFor(t, 6)
	ctx := context.Background()
	admin, err := f.st.CreateUser(ctx, "admin2@test.local", "Admin", "hash", domain.RoleAdmin, f.now)
	if err != nil {
		t.Fatal(err)
	}
	order, err := f.st.ConfirmCheckout(ctx, ConfirmInput{
		CustomerID: customerID, CheckoutID: checkout.ID, Token: checkout.Token,
		Settings: *f.settings, Loc: time.UTC, Now: f.now, OrderTTL: 30 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	payment, err := f.st.SubmitReceipt(ctx, customerID, ReceiptInput{
		SHA256: strings.Repeat("b", 64),
		MIME:   "image/png", SizeBytes: 20, StorageName: "b.png",
	}, f.now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	approved, err := f.st.ApprovePayment(ctx, payment.ID, admin.ID, "admin", "127.0.0.1", "teste", f.now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ApprovePayment: %v", err)
	}
	if approved.Status != domain.PaymentApproved || approved.ReviewedBy != admin.ID {
		t.Fatalf("pagamento aprovado = %+v", approved)
	}
	// Repetir a aprovacao nao altera estoque nem cria outro pagamento.
	if _, err := f.st.ApprovePayment(ctx, payment.ID, admin.ID, "admin", "", "", f.now.Add(3*time.Minute)); err != nil {
		t.Fatalf("aprovacao repetida: %v", err)
	}
	if it, _ := f.st.GetItem(ctx, f.item.ID); it.StockQty != 1 {
		t.Fatalf("estoque apos aprovacao = %d, quer 1", it.StockQty)
	}
	view, err := f.st.GetOrder(ctx, order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Order.Status != domain.StatusPaidConfirmed || view.Customer == nil || view.Customer.OrdersPaid != 1 {
		t.Fatalf("pedido/cliente apos aprovacao = %s, %+v", view.Order.Status, view.Customer)
	}
}

func TestPaymentRejectReturnsOrderToAwaitingPayment(t *testing.T) {
	f := newOrderFixture(t, 2)
	customerID, checkout := f.checkoutFor(t, 7)
	ctx := context.Background()
	admin, err := f.st.CreateUser(ctx, "admin3@test.local", "Admin", "hash", domain.RoleAdmin, f.now)
	if err != nil {
		t.Fatal(err)
	}
	order, err := f.st.ConfirmCheckout(ctx, ConfirmInput{
		CustomerID: customerID, CheckoutID: checkout.ID, Token: checkout.Token,
		Settings: *f.settings, Loc: time.UTC, Now: f.now, OrderTTL: 30 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := f.st.SubmitReceipt(ctx, customerID, ReceiptInput{
		SHA256: strings.Repeat("c", 64),
		MIME:   "application/pdf", SizeBytes: 30, StorageName: "c.pdf",
	}, f.now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := f.st.RejectPayment(ctx, first.ID, admin.ID, "admin", "valor divergente", "", "", f.now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("RejectPayment: %v", err)
	}
	if rejected.Status != domain.PaymentRejected || rejected.RejectReason != "valor divergente" {
		t.Fatalf("pagamento recusado = %+v", rejected)
	}
	view, err := f.st.GetOrder(ctx, order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Order.Status != domain.StatusAwaitingPayment {
		t.Fatalf("pedido apos recusa = %s, quer awaiting_payment", view.Order.Status)
	}
	// Estoque continua reservado durante a nova tentativa.
	if it, _ := f.st.GetItem(ctx, f.item.ID); it.StockQty != 1 {
		t.Fatalf("estoque apos recusa = %d, quer 1", it.StockQty)
	}
	second, err := f.st.SubmitReceipt(ctx, customerID, ReceiptInput{
		SHA256: strings.Repeat("d", 64),
		MIME:   "image/jpeg", SizeBytes: 40, StorageName: "d.jpg",
	}, f.now.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("novo comprovante: %v", err)
	}
	if second.ID == first.ID || second.Status != domain.PaymentPending {
		t.Fatalf("novo pagamento inesperado: %+v", second)
	}
	view, _ = f.st.GetOrder(ctx, order.ID)
	if view.Order.Status != domain.StatusPaymentReview {
		t.Fatalf("pedido apos novo comprovante = %s", view.Order.Status)
	}
}
