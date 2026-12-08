package securitysuite

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"deliverybot/internal/adminapi"
	"deliverybot/internal/auth"
	"deliverybot/internal/config"
	"deliverybot/internal/debounce"
	"deliverybot/internal/domain"
	"deliverybot/internal/llm"
	"deliverybot/internal/logging"
	"deliverybot/internal/messenger"
	"deliverybot/internal/orchestrator"
	"deliverybot/internal/queue"
	"deliverybot/internal/store"
)

const testPassword = "SenhaSegura!123"

var jidSeq atomic.Int64

func nextJID() string {
	n := jidSeq.Add(1)
	return fmt.Sprintf("5511%09d@s.whatsapp.net", n)
}

type stackOptions struct {
	adminRatePerMinute       int
	adminRateBurst           int
	stepUpTTL                time.Duration
	botRatePerMinute         int
	botRateBurst             int
	maxStrikes               int
	maxToolCalls             int
	maxResponseChars         int
	dailyBudgetCents         *int64
	customerDailyBudgetCents *int64
	newCustomerSharePct      *int
	inputCentsPerMTok        int64
	outputCentsPerMTok       int64
	replies                  []llm.Response
	replyFunc                func(llm.Request) (llm.Response, error)
	logWriter                io.Writer
}

type testStack struct {
	t        *testing.T
	dir      string
	cfg      config.Config
	st       *store.Store
	settings *domain.StoreSettings
	item     *domain.Item
	area     *domain.DeliveryArea
	fake     *messenger.Fake
	hub      *adminapi.Hub
	api      *adminapi.Server
	http     *httptest.Server
	bot      *orchestrator.Service
	llm      *scriptedLLM
}

func newStack(t *testing.T, opts stackOptions) *testStack {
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
	settings.StoreName = "Loja Segura"
	settings.PixKey = "pix@loja.test"
	settings.PixHolder = "Loja Segura"
	settings.MinOrderCents = 0
	if settings.Messages == nil {
		settings.Messages = domain.DefaultMessages()
	}
	settings.Messages["budget_exhausted"] = "Orçamento de IA esgotado."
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

	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if _, err := st.CreateUser(ctx, "admin@test.local", "Admin", hash, domain.RoleAdmin, now); err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}
	if _, err := st.CreateUser(ctx, "op@test.local", "Operador", hash, domain.RoleOperator, now); err != nil {
		t.Fatalf("CreateUser operator: %v", err)
	}

	adminRate := opts.adminRatePerMinute
	if adminRate == 0 {
		adminRate = 10000
	}
	adminBurst := opts.adminRateBurst
	if adminBurst == 0 {
		adminBurst = 1000
	}
	stepUp := opts.stepUpTTL
	if stepUp == 0 {
		stepUp = 5 * time.Minute
	}
	botRate := opts.botRatePerMinute
	if botRate == 0 {
		botRate = 1000
	}
	botBurst := opts.botRateBurst
	if botBurst == 0 {
		botBurst = 1000
	}
	strikes := opts.maxStrikes
	if strikes == 0 {
		strikes = 5
	}
	maxTools := opts.maxToolCalls
	if maxTools == 0 {
		maxTools = 3
	}
	maxResp := opts.maxResponseChars
	if maxResp == 0 {
		maxResp = 1200
	}
	daily := int64(1000)
	if opts.dailyBudgetCents != nil {
		daily = *opts.dailyBudgetCents
	}
	customerDaily := int64(100)
	if opts.customerDailyBudgetCents != nil {
		customerDaily = *opts.customerDailyBudgetCents
	}
	inPrice, outPrice := opts.inputCentsPerMTok, opts.outputCentsPerMTok
	if inPrice == 0 {
		inPrice = 100
	}
	if outPrice == 0 {
		outPrice = 400
	}
	share := 30
	if opts.newCustomerSharePct != nil {
		share = *opts.newCustomerSharePct
	}

	cfg := config.Config{
		AppEnv:   "test",
		Location: time.UTC,
		Admin: config.AdminConfig{
			SessionTTL: 2 * time.Hour, StepUpTTL: stepUp,
			LoginMaxAttempts: 10, LoginWindow: 15 * time.Minute, LoginLockout: 15 * time.Minute,
			APIRatePerMinute: adminRate, APIRateBurst: adminBurst,
			CookieName: "test_session", CookieSecure: false,
		},
		Bot: config.BotConfig{
			DebounceWindow: 10 * time.Millisecond, DebounceMax: 60 * time.Millisecond,
			QueueWorkers: 2, QueueCapacity: 100,
			MaxMessageChars: 2000, MaxResponseChars: maxResp, MaxToolCalls: maxTools,
			HistoryMessages: 12, RatePerMinute: botRate, RateBurst: botBurst,
			MaxStrikes: strikes, StrikeBlock: time.Hour,
			CheckoutTTL: 10 * time.Minute, OrderTTL: 30 * time.Minute,
			ReceiptsDir: filepath.Join(dir, "receipts"), MaxReceiptBytes: 1 << 20,
		},
		LLM: config.LLMConfig{
			Provider: "offline", MaxTokens: 200, Temperature: 0.2,
			DailyBudgetCents: daily, NewCustomerSharePct: share,
			CustomerDailyBudgetCents: customerDaily,
			InputCentsPerMTok:        inPrice, OutputCentsPerMTok: outPrice,
		},
		Web: config.WebConfig{Embed: true, CSPMode: "strict"},
	}

	logOut := opts.logWriter
	if logOut == nil {
		logOut = io.Discard
	}
	logger, err := logging.New(logging.Options{Writer: logOut, Format: "json", Level: slog.LevelInfo})
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}
	fake := messenger.NewFake(logger)
	q := queue.New(cfg.Bot.QueueWorkers, cfg.Bot.QueueCapacity)
	deb := debounce.New(cfg.Bot.DebounceWindow, cfg.Bot.DebounceMax)
	script := &scriptedLLM{name: "scripted"}
	script.setReplies(opts.replies...)
	if opts.replyFunc != nil {
		script.setFn(opts.replyFunc)
	}
	bot := orchestrator.New(orchestrator.Options{
		Config: cfg, Store: st, Messenger: fake, LLM: script,
		Queue: q, Debounce: deb, Logger: logger, StartedAt: now,
	})
	if err := bot.Start(ctx); err != nil {
		t.Fatalf("bot.Start: %v", err)
	}
	hub := adminapi.NewHub()
	api, err := adminapi.New(adminapi.Options{
		Config: cfg, Store: st, Bot: bot, Messenger: fake, Hub: hub,
		Logger: logger, Version: "security-test", StartedAt: now,
	})
	if err != nil {
		t.Fatalf("adminapi.New: %v", err)
	}
	srv := httptest.NewServer(api.Handler())

	s := &testStack{
		t: t, dir: dir, cfg: cfg, st: st, settings: settings,
		item: item, area: area, fake: fake, hub: hub, api: api,
		http: srv, bot: bot, llm: script,
	}
	t.Cleanup(func() {
		srv.Close()
		api.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = bot.Close(shutdownCtx)
		_ = fake.Close()
		_ = st.Close()
	})
	return s
}

func (s *testStack) newCustomer(jid string) *domain.Customer {
	s.t.Helper()
	if jid == "" {
		jid = nextJID()
	}
	phone := domain.Digits(strings.Split(jid, "@")[0])
	c, err := s.st.GetOrCreateCustomer(context.Background(), jid, phone, "Cliente Teste", time.Now().UTC())
	if err != nil {
		s.t.Fatalf("GetOrCreateCustomer: %v", err)
	}
	return c
}

func (s *testStack) prepareCheckout(customer *domain.Customer, item *domain.Item, qty int) *domain.CheckoutSession {
	s.t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	if _, err := s.st.AddCartItem(ctx, customer.ID, item.ID, qty, "", nil, s.settings, s.cfg.Location, now); err != nil {
		s.t.Fatalf("AddCartItem: %v", err)
	}
	address := domain.Address{Neighborhood: s.area.Name, Street: "Rua Teste, 100", CEP: "01000-000"}
	if _, err := s.st.SetCartAddress(ctx, customer.ID, *s.area, address, now); err != nil {
		s.t.Fatalf("SetCartAddress: %v", err)
	}
	checkout, err := s.st.CreateCheckout(ctx, store.CheckoutInput{
		CustomerID: customer.ID, Settings: *s.settings, Loc: s.cfg.Location,
		Now: now, TTL: s.cfg.Bot.CheckoutTTL,
	})
	if err != nil {
		s.t.Fatalf("CreateCheckout: %v", err)
	}
	return checkout
}

func (s *testStack) prepareOrder(customer *domain.Customer, item *domain.Item, qty int) *domain.Order {
	s.t.Helper()
	now := time.Now().UTC()
	checkout := s.prepareCheckout(customer, item, qty)
	order, err := s.st.ConfirmCheckout(context.Background(), store.ConfirmInput{
		CustomerID: customer.ID, CheckoutID: checkout.ID, Token: checkout.Token,
		Settings: *s.settings, Loc: s.cfg.Location, Now: now, OrderTTL: s.cfg.Bot.OrderTTL,
	})
	if err != nil {
		s.t.Fatalf("ConfirmCheckout: %v", err)
	}
	return order
}

func (s *testStack) countSent(jid string) int {
	n := 0
	for _, m := range s.fake.SentMessages() {
		if m.To == jid {
			n++
		}
	}
	return n
}

func (s *testStack) sentTo(jid string) []string {
	var out []string
	for _, m := range s.fake.SentMessages() {
		if m.To == jid {
			out = append(out, m.Text)
		}
	}
	return out
}

func (s *testStack) waitReply(jid string, before int, what string) string {
	s.t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		sent := s.sentTo(jid)
		if len(sent) > before {
			return strings.Join(sent[before:], "\n")
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("sem resposta para %q (jid %s, mensagens=%d)", what, jid, len(sent))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (s *testStack) sendText(jid, text string) string {
	s.t.Helper()
	before := s.countSent(jid)
	if err := s.fake.Inject(context.Background(), messenger.Inbound{
		ChatJID: jid, SenderJID: jid, Text: text, PushName: "Cliente Teste",
	}); err != nil {
		s.t.Fatalf("Inject: %v", err)
	}
	return s.waitReply(jid, before, text)
}

func (s *testStack) sendMedia(jid string, media *messenger.Media) string {
	s.t.Helper()
	before := s.countSent(jid)
	if err := s.fake.Inject(context.Background(), messenger.Inbound{
		ChatJID: jid, SenderJID: jid, Media: media, PushName: "Cliente Teste",
	}); err != nil {
		s.t.Fatalf("Inject media: %v", err)
	}
	return s.waitReply(jid, before, "mídia")
}

func (s *testStack) auditCount(action string) int {
	s.t.Helper()
	entries, _, err := s.st.ListAudit(context.Background(), store.AuditFilter{Action: action, Limit: 200})
	if err != nil {
		s.t.Fatalf("ListAudit: %v", err)
	}
	return len(entries)
}

type scriptedLLM struct {
	mu       sync.Mutex
	name     string
	replies  []llm.Response
	fn       func(llm.Request) (llm.Response, error)
	requests []llm.Request
}

func (l *scriptedLLM) Name() string  { return l.name }
func (l *scriptedLLM) Model() string { return "scripted-model" }

func (l *scriptedLLM) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	l.mu.Lock()
	l.requests = append(l.requests, req)
	fn := l.fn
	var resp llm.Response
	if fn == nil {
		if len(l.replies) > 0 {
			resp = l.replies[0]
			l.replies = l.replies[1:]
		} else {
			resp = llm.Response{Content: "Certo."}
		}
	}
	l.mu.Unlock()
	if fn != nil {
		return fn(req)
	}
	return resp, nil
}

func (l *scriptedLLM) setReplies(replies ...llm.Response) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.replies = append([]llm.Response(nil), replies...)
	l.fn = nil
}

func (l *scriptedLLM) setFn(fn func(llm.Request) (llm.Response, error)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fn = fn
	l.replies = nil
}

func (l *scriptedLLM) requestSnapshot() []llm.Request {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]llm.Request(nil), l.requests...)
}

func (l *scriptedLLM) callCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.requests)
}

type apiClient struct {
	t    *testing.T
	base string
	http *http.Client
	csrf string
}

func (s *testStack) login(email, password string) *apiClient {
	s.t.Helper()
	c, _ := s.loginDetailed(email, password)
	return c
}

// loginDetailed devolve também os cabeçalhos do login para inspecionar o
// cookie de sessão (HttpOnly, SameSite, Secure).
func (s *testStack) loginDetailed(email, password string) (*apiClient, http.Header) {
	s.t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &apiClient{
		t: s.t, base: s.http.URL,
		http: &http.Client{Jar: jar, Timeout: 10 * time.Second},
	}
	status, headers, data := c.request(http.MethodPost, "/api/auth/login",
		map[string]string{"email": email, "password": password}, "", "", "")
	if status != http.StatusOK {
		s.t.Fatalf("login %s = %d %s", email, status, data)
	}
	var out struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		s.t.Fatalf("login decode: %v (%s)", err, data)
	}
	c.csrf = out.Data.CSRFToken
	if c.csrf == "" {
		s.t.Fatal("login sem csrf_token")
	}
	return c, headers
}

// stepUp confirma a senha da sessão para operações sensíveis.
func (c *apiClient) stepUp(password string) {
	c.t.Helper()
	status, _, data := c.request(http.MethodPost, "/api/auth/step-up",
		map[string]string{"password": password}, c.csrf, "", "")
	if status != http.StatusOK {
		c.t.Fatalf("step-up = %d %s", status, data)
	}
}

func (c *apiClient) get(path string, dst any) {
	c.t.Helper()
	c.must(http.MethodGet, path, nil, "", "", http.StatusOK, dst)
}

func (c *apiClient) errorCode(path string, method string, body any, csrf, idem string, wantStatus int) string {
	c.t.Helper()
	status, _, data := c.request(method, path, body, csrf, idem, "")
	if status != wantStatus {
		c.t.Fatalf("%s %s = %d, quer %d; body=%s", method, path, status, wantStatus, data)
	}
	var out struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		c.t.Fatalf("decodificar erro: %v (%s)", err, data)
	}
	return out.Code
}

// injectText entrega uma mensagem sem esperar resposta.
func (s *testStack) injectText(jid, text string) {
	s.t.Helper()
	if err := s.fake.Inject(context.Background(), messenger.Inbound{
		ChatJID: jid, SenderJID: jid, Text: text, PushName: "Cliente Teste",
	}); err != nil {
		s.t.Fatalf("Inject: %v", err)
	}
}

func (s *testStack) itemStock(itemID int64) int64 {
	s.t.Helper()
	item, err := s.st.GetItem(context.Background(), itemID)
	if err != nil {
		s.t.Fatalf("GetItem: %v", err)
	}
	return item.StockQty
}

func (s *testStack) customer(id int64) *domain.Customer {
	s.t.Helper()
	c, err := s.st.GetCustomerByID(context.Background(), id)
	if err != nil {
		s.t.Fatalf("GetCustomerByID: %v", err)
	}
	return c
}

func (s *testStack) order(id int64) *domain.OrderView {
	s.t.Helper()
	v, err := s.st.GetOrder(context.Background(), id)
	if err != nil {
		s.t.Fatalf("GetOrder: %v", err)
	}
	return v
}

func (s *testStack) paymentForOrder(orderID int64) *domain.Payment {
	s.t.Helper()
	p, err := s.st.PaymentByOrder(context.Background(), orderID)
	if err != nil {
		s.t.Fatalf("PaymentByOrder: %v", err)
	}
	return p
}

func (s *testStack) conversationMessages(customerID int64) []domain.Message {
	s.t.Helper()
	conv, err := s.st.GetConversationByCustomer(context.Background(), customerID)
	if err != nil {
		s.t.Fatalf("GetConversationByCustomer: %v", err)
	}
	msgs, err := s.st.ListMessages(context.Background(), conv.ID, 0, 100)
	if err != nil {
		s.t.Fatalf("ListMessages: %v", err)
	}
	return msgs
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ler resposta: %v", err)
	}
	return string(b)
}

func waitFor(t *testing.T, timeout time.Duration, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if fn() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("tempo esgotado esperando %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (c *apiClient) request(method, path string, body any, csrf, idem, ifMatch string) (int, http.Header, []byte) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		c.t.Fatalf("request: %v", err)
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
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp.StatusCode, resp.Header, data
}

func (c *apiClient) must(method, path string, body any, csrf, idem string, want int, dst any) {
	c.t.Helper()
	status, _, data := c.request(method, path, body, csrf, idem, "")
	if status != want {
		c.t.Fatalf("%s %s = %d, quer %d; body=%s", method, path, status, want, data)
	}
	if dst != nil {
		if err := json.Unmarshal(data, dst); err != nil {
			c.t.Fatalf("decodificar %s %s: %v; body=%s", method, path, err, data)
		}
	}
}
