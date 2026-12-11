package adminapi

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"deliverybot/internal/auth"
	"deliverybot/internal/config"
	"deliverybot/internal/domain"
	"deliverybot/internal/notify"
	"deliverybot/internal/store"
)

type testAPI struct {
	t     *testing.T
	cfg   config.Config
	st    *store.Store
	api   *Server
	llm   *testLLMConfigController
	hub   *Hub
	srv   *httptest.Server
	admin *apiClient
	op    *apiClient
}

type apiClient struct {
	t      *testing.T
	base   string
	client *http.Client
	csrf   string
}

func newTestAPI(t *testing.T) *testAPI {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), filepath.Join(dir, "bot.db"), store.Options{})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	cfg := config.Config{
		AppEnv:   "test",
		Location: time.UTC,
		Admin: config.AdminConfig{
			SessionTTL: 2 * time.Hour, StepUpTTL: 5 * time.Minute,
			LoginMaxAttempts: 10, LoginWindow: 15 * time.Minute, LoginLockout: 15 * time.Minute,
			APIRatePerMinute: 10000, APIRateBurst: 1000,
			CookieName: "test_session", CookieSecure: false,
		},
		Bot:   config.BotConfig{ReceiptsDir: filepath.Join(dir, "receipts"), MaxReceiptBytes: 5 << 20},
		Web:   config.WebConfig{Embed: true, CSPMode: "strict"},
		Tests: config.TestsConfig{ResultsDir: filepath.Join(dir, "testresults")},
	}
	if err := os.MkdirAll(cfg.Bot.ReceiptsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	hub := NewHub()
	llmController := &testLLMConfigController{status: LLMConfigStatus{Provider: "offline"}}
	api, err := New(Options{Config: cfg, Store: st, LLMConfig: llmController, Hub: hub, Logger: slog.Default(), Version: "test"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	srv := httptest.NewServer(api.Handler())
	t.Cleanup(srv.Close)
	env := &testAPI{t: t, cfg: cfg, st: st, api: api, llm: llmController, hub: hub, srv: srv}
	env.admin = env.login("admin@test.local", "SenhaSegura!123")
	env.op = env.login("op@test.local", "SenhaSegura!123")
	return env
}

func (e *testAPI) login(email, password string) *apiClient {
	e.t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &apiClient{t: e.t, base: e.srv.URL, client: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
	// Usuários são criados aqui para manter cada cliente independente.
	hash, err := auth.HashPassword(password)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.st.GetUserByEmail(context.Background(), email); err != nil {
		role := domain.RoleAdmin
		if strings.HasPrefix(email, "op@") {
			role = domain.RoleOperator
		}
		if _, err := e.st.CreateUser(context.Background(), email, strings.Split(email, "@")[0], hash, role, time.Now().UTC()); err != nil {
			e.t.Fatalf("CreateUser: %v", err)
		}
	}
	body := map[string]string{"email": email, "password": password}
	var out struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		} `json:"data"`
	}
	c.mustJSON("POST", "/api/auth/login", body, "", "", http.StatusOK, &out)
	c.csrf = out.Data.CSRFToken
	if c.csrf == "" {
		e.t.Fatal("login sem csrf token")
	}
	return c
}

func (c *apiClient) do(method, path string, body any, csrf, idem, ifMatch string) (*http.Response, []byte) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Origin", c.base)
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, data
}

func (c *apiClient) mustJSON(method, path string, body any, csrf, idem string, want int, dst any) {
	c.t.Helper()
	resp, data := c.do(method, path, body, csrf, idem, "")
	if resp.StatusCode != want {
		c.t.Fatalf("%s %s = %d, quer %d; body=%s", method, path, resp.StatusCode, want, data)
	}
	if dst != nil && len(data) > 0 {
		if err := json.Unmarshal(data, dst); err != nil {
			c.t.Fatalf("decodificar resposta: %v; body=%s", err, data)
		}
	}
}

func TestAuthCSRFStepUpRBAC(t *testing.T) {
	env := newTestAPI(t)

	if resp, body := env.admin.do("POST", "/api/catalog/categories", map[string]any{"name": "Sem CSRF"}, "", "", ""); resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "csrf_invalid") {
		t.Fatalf("sem CSRF = %d %s", resp.StatusCode, body)
	}

	if resp, body := env.op.do("POST", "/api/users", map[string]any{"email": "x@y.z", "password": "SenhaSegura!123"}, env.op.csrf, "", ""); resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "forbidden") {
		t.Fatalf("RBAC = %d %s", resp.StatusCode, body)
	}

	// Admin sem step-up não pode alterar configurações.
	if resp, body := env.admin.do("PUT", "/api/settings", map[string]any{"store_name": "Nova"}, env.admin.csrf, "", ""); resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "step_up_required") {
		t.Fatalf("sem step-up = %d %s", resp.StatusCode, body)
	}
	var su struct {
		Data struct {
			Until time.Time `json:"step_up_until"`
		} `json:"data"`
	}
	env.admin.mustJSON("POST", "/api/auth/step-up", map[string]any{"password": "SenhaSegura!123"}, env.admin.csrf, "", http.StatusOK, &su)
	if su.Data.Until.Before(time.Now().UTC()) {
		t.Fatal("step-up não liberado")
	}

	var cat struct {
		Data categoryDTO `json:"data"`
	}
	env.admin.mustJSON("POST", "/api/catalog/categories", map[string]any{"name": "Sobremesas", "position": 9}, env.admin.csrf, "idem-category-1", http.StatusCreated, &cat)
	if cat.Data.ID == 0 {
		t.Fatal("categoria sem id")
	}
	// Replay idempotente não cria outra categoria.
	env.admin.mustJSON("POST", "/api/catalog/categories", map[string]any{"name": "Sobremesas", "position": 9}, env.admin.csrf, "idem-category-1", http.StatusCreated, &cat)
	var cats struct {
		Data []categoryDTO `json:"data"`
	}
	env.admin.mustJSON("GET", "/api/catalog/categories?include_inactive=true", nil, "", "", http.StatusOK, &cats)
	count := 0
	for _, c := range cats.Data {
		if c.Name == "Sobremesas" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("categoria duplicada: %d", count)
	}

	// Versão otimista divergente.
	resp, body := env.admin.do("PATCH", fmt.Sprintf("/api/catalog/categories/%d", cat.Data.ID),
		map[string]any{"name": "Doces", "expected_version": cat.Data.Version + 10}, env.admin.csrf, "", "")
	if resp.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("conflito de versão = %d %s", resp.StatusCode, body)
	}
}

func TestOrderPaymentFlowAndAdminAPI(t *testing.T) {
	env := newTestAPI(t)
	ctx := context.Background()
	now := time.Now().UTC()
	st := env.st

	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	later := *settings
	later.OpenOverride = domain.OpenAlways
	settings, err = st.UpdateSettings(ctx, later, settings.Version, now)
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	cat, err := st.CreateCategory(ctx, "Pizzas", 1, true, now)
	if err != nil {
		t.Fatal(err)
	}
	item, err := st.CreateItem(ctx, store.ItemInput{
		CategoryID: cat.ID, Name: "Pizza Teste", PriceCents: 4000, StockQty: 5,
		TrackStock: true, Active: true,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	area, err := st.CreateDeliveryArea(ctx, store.DeliveryAreaInput{
		Name: "Centro", CEPPrefixes: "01000", FeeCents: 500,
		ETAMinMinutes: 20, ETAMaxMinutes: 40, MinOrderCents: 1000, Active: true,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	customer, err := st.GetOrCreateCustomer(ctx, "5511999999999@s.whatsapp.net", "5511999999999", "Cliente Teste", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddCartItem(ctx, customer.ID, item.ID, 2, "", nil, settings, env.cfg.Location, now); err != nil {
		t.Fatalf("AddCartItem: %v", err)
	}
	address := domain.Address{Neighborhood: area.Name, Street: "Rua Um, 123", CEP: "01000-000"}
	if _, err := st.SetCartAddress(ctx, customer.ID, *area, address, now); err != nil {
		t.Fatalf("SetCartAddress: %v", err)
	}
	checkout, err := st.CreateCheckout(ctx, store.CheckoutInput{
		CustomerID: customer.ID, Settings: *settings, Loc: env.cfg.Location, Now: now, TTL: 10 * time.Minute,
	})
	if err != nil {
		t.Fatalf("CreateCheckout: %v", err)
	}
	order, err := st.ConfirmCheckout(ctx, store.ConfirmInput{
		CustomerID: customer.ID, CheckoutID: checkout.ID, Token: checkout.Token,
		Settings: *settings, Loc: env.cfg.Location, Now: now, OrderTTL: 30 * time.Minute,
	})
	if err != nil {
		t.Fatalf("ConfirmCheckout: %v", err)
	}
	if order.Status != domain.StatusAwaitingPayment {
		t.Fatalf("status do pedido = %s", order.Status)
	}

	// Lista "open" inclui o pedido recém-criado.
	var list struct {
		Data []orderListItemDTO `json:"data"`
		Page *page              `json:"page"`
	}
	env.op.mustJSON("GET", "/api/orders?status=open", nil, "", "", http.StatusOK, &list)
	if len(list.Data) != 1 || list.Data[0].ID != order.ID || list.Data[0].Customer == nil {
		t.Fatalf("lista de pedidos inesperada: %+v", list.Data)
	}

	// Detalhe + ETag.
	resp, raw := env.op.do("GET", fmt.Sprintf("/api/orders/%d", order.ID), nil, "", "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("detalhe = %d %s", resp.StatusCode, raw)
	}
	etagValue := resp.Header.Get("ETag")
	if etagValue == "" {
		t.Fatal("sem ETag")
	}
	// Prepara comprovante e envia pelo store.
	payload := []byte("comprovante-fake-pix")
	sum := sha256.Sum256(payload)
	hash := hex.EncodeToString(sum[:])
	storage := hash + ".jpg"
	if err := os.WriteFile(filepath.Join(env.cfg.Bot.ReceiptsDir, storage), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	payment, err := st.SubmitReceipt(ctx, customer.ID, store.ReceiptInput{
		SHA256: hash, MIME: "image/jpeg", SizeBytes: int64(len(payload)), StorageName: storage,
	}, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("SubmitReceipt: %v", err)
	}

	// Filtro por status do último pagamento.
	env.op.mustJSON("GET", "/api/orders?payment_status=pending", nil, "", "", http.StatusOK, &list)
	if len(list.Data) != 1 || list.Data[0].ID != order.ID {
		t.Fatalf("filtro pending inesperado: %+v", list.Data)
	}
	env.op.mustJSON("GET", "/api/orders?payment_status=approved", nil, "", "", http.StatusOK, &list)
	if len(list.Data) != 0 {
		t.Fatalf("filtro approved inesperado: %+v", list.Data)
	}

	// Aprovar exige step-up.
	if resp, body := env.admin.do("POST", fmt.Sprintf("/api/payments/%d/approve", payment.ID), nil, env.admin.csrf, "idem-approve-1", ""); resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "step_up_required") {
		t.Fatalf("aprovar sem step-up = %d %s", resp.StatusCode, body)
	}
	env.admin.mustJSON("POST", "/api/auth/step-up", map[string]any{"password": "SenhaSegura!123"}, env.admin.csrf, "", http.StatusOK, nil)
	var approved struct {
		Data paymentDTO `json:"data"`
	}
	env.admin.mustJSON("POST", fmt.Sprintf("/api/payments/%d/approve", payment.ID), nil, env.admin.csrf, "idem-approve-1", http.StatusOK, &approved)
	if approved.Data.Status != string(domain.PaymentApproved) {
		t.Fatalf("pagamento status = %s", approved.Data.Status)
	}
	view, err := st.GetOrder(ctx, order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Order.Status != domain.StatusPaidConfirmed || view.Order.PaidConfirmedAt.IsZero() {
		t.Fatalf("pedido após aprovação = %s paid=%v", view.Order.Status, view.Order.PaidConfirmedAt)
	}
	if view.Order.SubtotalCents != 8000 || view.Order.DeliveryFeeCents != 500 || view.Order.TotalCents != 8500 {
		t.Fatalf("valores do pedido = %+v", view.Order)
	}

	// O comprovante é servido apenas por id de pagamento.
	resp, raw = env.admin.do("GET", fmt.Sprintf("/api/payments/%d/receipt", payment.ID), nil, "", "", "")
	if resp.StatusCode != http.StatusOK || !bytes.Equal(raw, payload) {
		t.Fatalf("download do comprovante = %d %q", resp.StatusCode, raw)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/jpeg") {
		t.Fatalf("content-type = %q", ct)
	}

	// Avança o pedido no painel com If-Match. A aprovação do pagamento muda a
	// versão do pedido, então a ETag é relida antes de mutar.
	resp, _ = env.op.do("GET", fmt.Sprintf("/api/orders/%d", order.ID), nil, "", "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("releitura do pedido = %d", resp.StatusCode)
	}
	etagValue = resp.Header.Get("ETag")
	if etagValue == "" {
		t.Fatal("sem ETag após aprovação")
	}
	resp, raw = env.admin.do("PATCH", fmt.Sprintf("/api/orders/%d/status", order.ID),
		map[string]any{"status": "preparing"}, env.admin.csrf, "", etagValue)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preparing = %d %s", resp.StatusCode, raw)
	}
	// paid_confirmed não é alvo direto do painel.
	if resp, body := env.admin.do("PATCH", fmt.Sprintf("/api/orders/%d/status", order.ID),
		map[string]any{"status": "paid_confirmed"}, env.admin.csrf, "", ""); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status proibido = %d %s", resp.StatusCode, body)
	}
}

func TestUnauthenticatedAndCookieFlags(t *testing.T) {
	env := newTestAPI(t)

	// Sem cookie de sessao, qualquer rota protegida nega.
	resp, err := http.Get(env.srv.URL + "/api/orders")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(body), "unauthenticated") {
		t.Fatalf("sem sessao = %d %s", resp.StatusCode, body)
	}

	// Origem estrangeira e recusada antes da autenticacao.
	req, _ := http.NewRequest(http.MethodPost, env.srv.URL+"/api/auth/login",
		strings.NewReader(`{"email":"admin@test.local","password":"SenhaSegura!123"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "origin_denied") {
		t.Fatalf("origem estranha = %d %s", resp.StatusCode, body)
	}

	// Cookie de sessao: HttpOnly, SameSite=Strict, Path=/ e Secure conforme config.
	req, _ = http.NewRequest(http.MethodPost, env.srv.URL+"/api/auth/login",
		strings.NewReader(`{"email":"admin@test.local","password":"SenhaSegura!123"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", env.srv.URL)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login = %d", resp.StatusCode)
	}
	var session *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "test_session" {
			session = c
		}
	}
	if session == nil {
		t.Fatal("cookie de sessao ausente")
	}
	if !session.HttpOnly || session.SameSite != http.SameSiteStrictMode || session.Path != "/" {
		t.Fatalf("cookie inseguro: %+v", session)
	}
	if session.Secure {
		t.Fatal("cookie Secure em ambiente de teste HTTP")
	}
}

func TestLoginLockout(t *testing.T) {
	env := newTestAPI(t)
	const loginBody = `{"email":"ninguem@test.local","password":"SenhaErrada!123"}`
	var last *http.Response
	var lastBody []byte
	for i := 0; i < 11; i++ {
		req, _ := http.NewRequest(http.MethodPost, env.srv.URL+"/api/auth/login", strings.NewReader(loginBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", env.srv.URL)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		lastBody, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		last = resp
		if i < 10 && resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("tentativa %d = %d %s", i+1, resp.StatusCode, lastBody)
		}
	}
	if last.StatusCode != http.StatusTooManyRequests || !strings.Contains(string(lastBody), "login_locked") {
		t.Fatalf("lockout = %d %s", last.StatusCode, lastBody)
	}
	if got := last.Header.Get("Retry-After"); got == "" {
		t.Fatal("rate limit sem Retry-After")
	}
}

func TestSSEEmitsEventsAndStaticCSP(t *testing.T) {
	env := newTestAPI(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.srv.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := env.admin.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type SSE = %q", ct)
	}
	reader := bufio.NewReader(resp.Body)
	// Consome o preâmbulo `retry: 3000` + linha em branco antes de publicar.
	for i := 0; i < 2; i++ {
		if _, err := reader.ReadString('\n'); err != nil {
			t.Fatalf("preâmbulo SSE: %v", err)
		}
	}
	env.hub.Publish(notify.Event{Type: "order.created", Data: map[string]any{"order_id": 42}})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("ler SSE: %v", err)
		}
		if strings.HasPrefix(line, "event: order.created") {
			return
		}
	}
	t.Fatal("evento SSE não recebido")
}

func TestStaticAndOpenAPI(t *testing.T) {
	env := newTestAPI(t)
	jar, _ := cookiejar.New(nil)
	resp, err := (&http.Client{Jar: jar}).Get(env.srv.URL + "/admin/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin = %d", resp.StatusCode)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") || strings.Contains(csp, "unsafe-inline") {
		t.Fatalf("CSP inesperada: %q", csp)
	}
	if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy do painel = %q", got)
	}
	if !bytes.Contains(body, []byte("assets/app.css")) ||
		!bytes.Contains(body, []byte("assets/core.js")) ||
		!bytes.Contains(body, []byte("assets/page-overview.js")) {
		t.Fatalf("index sem os assets do painel")
	}
	if !bytes.Contains(body, []byte(`data-page="overview"`)) {
		t.Fatalf("index sem o marcador da pagina")
	}
	resp, err = (&http.Client{Jar: jar}).Get(env.srv.URL + "/admin/area-frete.html")
	if err != nil {
		t.Fatal(err)
	}
	mapPage, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK ||
		resp.Header.Get("Referrer-Policy") != "strict-origin-when-cross-origin" ||
		!strings.Contains(resp.Header.Get("Content-Security-Policy"), "https://tile.openstreetmap.org") ||
		!bytes.Contains(mapPage, []byte(`id="area-map"`)) {
		t.Fatalf("headers ou conteúdo da página de mapa inesperados: status=%d referrer=%q csp=%q",
			resp.StatusCode, resp.Header.Get("Referrer-Policy"), resp.Header.Get("Content-Security-Policy"))
	}
	resp, err = http.Get(env.srv.URL + "/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spec, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Contains(spec, []byte("openapi: 3.1.0")) || !bytes.Contains(spec, []byte("/api/orders/{id}/cancel")) {
		t.Fatalf("openapi = %d", resp.StatusCode)
	}
}

func TestAreaQuoteAndGuardCheck(t *testing.T) {
	env := newTestAPI(t)
	ctx := context.Background()
	now := time.Now().UTC()
	area, err := env.st.CreateDeliveryArea(ctx, store.DeliveryAreaInput{
		Name: "Centro", CEPPrefixes: "01000,20000", FeeCents: 500,
		ETAMinMinutes: 20, ETAMaxMinutes: 40, MinOrderCents: 1000, Active: true,
	}, now)
	if err != nil {
		t.Fatalf("CreateDeliveryArea: %v", err)
	}

	// A simulação usa a mesma resolução do checkout.
	var quote struct {
		Data areaDTO `json:"data"`
	}
	env.op.mustJSON("GET", "/api/delivery-areas/quote?cep=01000-000", nil, "", "", http.StatusOK, &quote)
	if quote.Data.ID != area.ID || quote.Data.FeeCents != 500 {
		t.Fatalf("quote inesperado: %+v", quote.Data)
	}
	resp, raw := env.op.do("GET", "/api/delivery-areas/quote?cep=99999-999", nil, "", "", "")
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(raw), "outside_area") {
		t.Fatalf("quote fora da área = %d %s", resp.StatusCode, raw)
	}

	// O guard-check é local: não chama LLM nem WhatsApp.
	var ok struct {
		Data guardCheckResponse `json:"data"`
	}
	env.op.mustJSON("POST", "/api/security/guard-check", map[string]any{
		"text": "Seu pedido ficou em R$ 25,00 e será preparado agora.", "allowed_money_cents": []int64{2500},
	}, env.op.csrf, "guard-check-ok-0001", http.StatusOK, &ok)
	if !ok.Data.Allowed || len(ok.Data.Violations) != 0 {
		t.Fatalf("guard-check deveria permitir: %+v", ok.Data)
	}
	var blocked struct {
		Data guardCheckResponse `json:"data"`
	}
	env.op.mustJSON("POST", "/api/security/guard-check", map[string]any{
		"text": "O total ficou em R$ 999,00 e o PIX é admin@banco.com.", "allowed_money_cents": []int64{2500},
	}, env.op.csrf, "guard-check-block-0001", http.StatusOK, &blocked)
	if blocked.Data.Allowed || len(blocked.Data.Violations) == 0 {
		t.Fatalf("guard-check deveria bloquear: %+v", blocked.Data)
	}

	// Sem CSRF a mutação é recusada antes do handler.
	resp, _ = env.op.do("POST", "/api/security/guard-check", map[string]any{"text": "ok"}, "", "", "")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("guard-check sem CSRF = %d", resp.StatusCode)
	}
}

func TestDeliveryBandsPolygonsAndQuote(t *testing.T) {
	env := newTestAPI(t)

	var band1 struct {
		Data bandDTO `json:"data"`
	}
	env.admin.mustJSON("POST", "/api/delivery-bands", map[string]any{
		"name": "Até 3 km", "max_distance_m": 3000, "fee_cents": 590,
		"min_order_cents": 2500, "eta_min_minutes": 25, "eta_max_minutes": 35,
	}, env.admin.csrf, "band-create-1", http.StatusCreated, &band1)
	if band1.Data.ID == 0 || band1.Data.FeeBRL != "R$ 5,90" {
		t.Fatalf("faixa criada inesperada: %+v", band1.Data)
	}

	var band2 struct {
		Data bandDTO `json:"data"`
	}
	env.admin.mustJSON("POST", "/api/delivery-bands", map[string]any{
		"name": "Até 6 km", "max_distance_m": 6000, "fee_cents": 990,
		"min_order_cents": 3500, "free_above_cents": 12000,
		"eta_min_minutes": 35, "eta_max_minutes": 50,
	}, env.admin.csrf, "band-create-2", http.StatusCreated, &band2)

	// Faixa duplicada é recusada pelo servidor.
	resp, raw := env.admin.do("POST", "/api/delivery-bands", map[string]any{
		"name": "Duplicada", "max_distance_m": 3000, "fee_cents": 100,
	}, env.admin.csrf, "band-create-3", "")
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "max_distance_m") {
		t.Fatalf("faixa duplicada = %d %s", resp.StatusCode, raw)
	}

	var block struct {
		Data polygonDTO `json:"data"`
	}
	env.admin.mustJSON("POST", "/api/delivery-polygons", map[string]any{
		"name": "Rua bloqueada", "kind": "block",
		"points": []map[string]int{{"x_m": 1000, "y_m": -1000}, {"x_m": 4000, "y_m": -1000},
			{"x_m": 4000, "y_m": 1000}, {"x_m": 1000, "y_m": 1000}},
	}, env.admin.csrf, "poly-create-1", http.StatusCreated, &block)
	if block.Data.Kind != "block" || len(block.Data.Points) != 4 {
		t.Fatalf("polígono criado inesperado: %+v", block.Data)
	}

	var special struct {
		Data polygonDTO `json:"data"`
	}
	env.admin.mustJSON("POST", "/api/delivery-polygons", map[string]any{
		"name": "Zona especial", "kind": "special", "fee_cents": 1500,
		"min_order_cents": 5000, "eta_min_minutes": 50, "eta_max_minutes": 70,
		"points": []map[string]int{{"x_m": 6000, "y_m": -1000}, {"x_m": 8000, "y_m": -1000},
			{"x_m": 8000, "y_m": 1000}, {"x_m": 6000, "y_m": 1000}},
	}, env.admin.csrf, "poly-create-2", http.StatusCreated, &special)

	quote := func(body map[string]any) deliveryQuoteDTO {
		t.Helper()
		var out struct {
			Data deliveryQuoteDTO `json:"data"`
		}
		env.op.mustJSON("POST", "/api/delivery/quote", body, env.op.csrf, "", http.StatusOK, &out)
		return out.Data
	}

	// Faixa de 3 km com pedido acima do mínimo e sem frete grátis.
	q := quote(map[string]any{"distance_m": 2500, "order_cents": 5000})
	if !q.Available || q.FeeCents != 590 || q.Band == nil || q.Band.ID != band1.Data.ID {
		t.Fatalf("quote faixa 1: %+v", q)
	}

	// Ponto dentro do polígono bloqueado vence a faixa.
	q = quote(map[string]any{"x_m": 2000, "y_m": 0, "order_cents": 5000})
	if q.Available || !q.Blocked || q.Polygon == nil || q.Polygon.Name != "Rua bloqueada" {
		t.Fatalf("quote bloqueado: %+v", q)
	}

	// Ponto na zona especial usa a taxa própria e fica fora das faixas.
	q = quote(map[string]any{"x_m": 7000, "y_m": 0, "order_cents": 6000})
	if !q.Available || q.Source != domain.DeliverySourcePolygon || q.FeeCents != 1500 || q.Polygon == nil {
		t.Fatalf("quote zona especial: %+v", q)
	}

	// Frete grátis acima do limite e pedido mínimo.
	q = quote(map[string]any{"distance_m": 5000, "order_cents": 13000})
	if !q.Available || q.FeeCents != 0 || !q.FreeDelivery || q.BelowMin {
		t.Fatalf("quote frete grátis: %+v", q)
	}
	q = quote(map[string]any{"distance_m": 5000, "order_cents": 1000})
	if !q.Available || !q.BelowMin || q.FeeCents != 990 {
		t.Fatalf("quote abaixo do mínimo: %+v", q)
	}

	// Fora de todas as faixas.
	q = quote(map[string]any{"distance_m": 9000, "order_cents": 5000})
	if q.Available || q.Blocked || q.Reason == "" {
		t.Fatalf("quote fora da área: %+v", q)
	}

	// Atualização otimista: versão velha é recusada.
	update := map[string]any{
		"name": "Até 3 km", "max_distance_m": 3000, "fee_cents": 690,
		"min_order_cents": 2500, "eta_min_minutes": 25, "eta_max_minutes": 35,
		"expected_version": band1.Data.Version,
	}
	var updated struct {
		Data bandDTO `json:"data"`
	}
	env.admin.mustJSON("PATCH", fmt.Sprintf("/api/delivery-bands/%d", band1.Data.ID), update,
		env.admin.csrf, "band-update-1", http.StatusOK, &updated)
	if updated.Data.FeeCents != 690 || updated.Data.Version != band1.Data.Version+1 {
		t.Fatalf("faixa atualizada: %+v", updated.Data)
	}
	resp, raw = env.admin.do("PATCH", fmt.Sprintf("/api/delivery-bands/%d", band1.Data.ID), update,
		env.admin.csrf, "band-update-2", "")
	if resp.StatusCode != http.StatusPreconditionFailed || !strings.Contains(string(raw), "version_conflict") {
		t.Fatalf("versão antiga = %d %s", resp.StatusCode, raw)
	}

	// Operador não altera regras; só admin.
	resp, raw = env.op.do("POST", "/api/delivery-bands", map[string]any{
		"name": "Op", "max_distance_m": 1000, "fee_cents": 100,
	}, env.op.csrf, "band-op-0001", "")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("operador criando faixa = %d %s", resp.StatusCode, raw)
	}

	var cfg struct {
		Data deliveryConfigDTO `json:"data"`
	}
	env.admin.mustJSON("PUT", "/api/delivery-config", map[string]any{"use_areas": false},
		env.admin.csrf, "config-1", http.StatusOK, &cfg)
	if cfg.Data.UseAreas {
		t.Fatalf("config não atualizada: %+v", cfg.Data)
	}
}

func TestMetricsOverviewCountsGuardBlocked(t *testing.T) {
	env := newTestAPI(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := env.st.InsertAudit(ctx, domain.AuditEntry{
			ActorType: domain.ActorBot, ActorLabel: "test", Action: "bot.guard_rejected",
			EntityType: "conversation", EntityID: int64(i + 1), CreatedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatalf("InsertAudit: %v", err)
		}
	}
	var out struct {
		Data struct {
			Today struct {
				GuardBlocked int64 `json:"guard_blocked"`
			} `json:"today"`
		} `json:"data"`
	}
	env.admin.mustJSON("GET", "/api/metrics/overview", nil, "", "", http.StatusOK, &out)
	if out.Data.Today.GuardBlocked != 2 {
		t.Fatalf("guard_blocked = %d, quer 2", out.Data.Today.GuardBlocked)
	}
}

func TestDeliveryMapConfigLocationAndAreaQuote(t *testing.T) {
	env := newTestAPI(t)

	// 1. Atualiza localização da loja no mapa mantendo use_areas ativo.
	var cfg struct {
		Data deliveryConfigDTO `json:"data"`
	}
	env.admin.mustJSON("PUT", "/api/delivery-config", map[string]any{
		"store_lat": -23.55052, "store_lng": -46.633308,
	}, env.admin.csrf, "cfg-loc-1", http.StatusOK, &cfg)
	if !cfg.Data.UseAreas || cfg.Data.StoreLat != -23.55052 || cfg.Data.StoreLng != -46.633308 {
		t.Fatalf("config inesperada: %+v", cfg.Data)
	}

	// 2. Atualização parcial de use_areas preserva store_lat/store_lng.
	env.admin.mustJSON("PUT", "/api/delivery-config", map[string]any{
		"use_areas": false,
	}, env.admin.csrf, "cfg-loc-2", http.StatusOK, &cfg)
	if cfg.Data.UseAreas || cfg.Data.StoreLat != -23.55052 || cfg.Data.StoreLng != -46.633308 {
		t.Fatalf("coordenadas perdidas após atualizar use_areas: %+v", cfg.Data)
	}

	// 3. Rejeita latitude sem longitude.
	resp, _ := env.admin.do("PUT", "/api/delivery-config", map[string]any{
		"store_lat": -23.55, "store_lng": 0,
	}, env.admin.csrf, "cfg-loc-bad", "")
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("lat sem lng = %d, quer 422", resp.StatusCode)
	}

	// 4. Cria área Centro e valida simulação explícita mode=area (mesmo com use_areas=false).
	if _, err := env.st.CreateDeliveryArea(context.Background(), store.DeliveryAreaInput{
		Name: "Centro", CEPPrefixes: "01000", FeeCents: 500,
		ETAMinMinutes: 20, ETAMaxMinutes: 40, MinOrderCents: 0, Active: true,
	}, time.Now().UTC()); err != nil {
		t.Fatalf("CreateDeliveryArea: %v", err)
	}
	var q struct {
		Data deliveryQuoteDTO `json:"data"`
	}
	env.op.mustJSON("POST", "/api/delivery/quote", map[string]any{
		"mode": "area", "cep": "01000-000", "address": "Centro", "order_cents": 5000,
	}, env.op.csrf, "", http.StatusOK, &q)
	if !q.Data.Available || q.Data.Source != domain.DeliverySourceArea || q.Data.Area == nil || q.Data.Area.Name != "Centro" {
		t.Fatalf("quote mode=area inesperado: %+v", q.Data)
	}
}
