package securitysuite

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/store"
)

// T3 — Autenticação, CSRF, sessão, RBAC, step-up, IDOR e idempotência.
// Nenhuma rota administrativa pode ser usada sem sessão, CSRF e papel corretos;
// operações destrutivas exigem confirmação de senha recente.

func TestT3SessionCSRFRBACAndStepUp(t *testing.T) {
	s := newStack(t, stackOptions{})
	admin, loginHeaders := s.loginDetailed("admin@test.local", testPassword)

	cookies := strings.Join(loginHeaders.Values("Set-Cookie"), " | ")
	for _, flag := range []string{"HttpOnly", "SameSite=Strict", "Path=/"} {
		if !strings.Contains(cookies, flag) {
			t.Fatalf("cookie de sessão sem %s: %s", flag, cookies)
		}
	}
	if s.cfg.Admin.CookieSecure != strings.Contains(cookies, "Secure") {
		t.Fatalf("flag Secure do cookie diverge da configuração: %s", cookies)
	}

	// CSRF é obrigatório em métodos inseguros e o token precisa ser exato.
	if code := admin.errorCode("/api/catalog/categories", http.MethodPost,
		map[string]any{"name": "Sem CSRF"}, "", "", http.StatusForbidden); code != "csrf_invalid" {
		t.Fatalf("código sem CSRF = %q", code)
	}
	if code := admin.errorCode("/api/catalog/categories", http.MethodPost,
		map[string]any{"name": "CSRF errado"}, "token-errado", "", http.StatusForbidden); code != "csrf_invalid" {
		t.Fatalf("código com CSRF errado = %q", code)
	}

	// Origem diferente da API é negada mesmo com CSRF válido.
	req, _ := http.NewRequest(http.MethodPost, s.http.URL+"/api/catalog/categories",
		strings.NewReader(`{"name":"Origem errada"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", admin.csrf)
	req.Header.Set("Origin", "http://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST origem errada: %v", err)
	}
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, `"code":"origin_denied"`) {
		t.Fatalf("origem errada = %d %s", resp.StatusCode, body)
	}

	// RBAC: operador lê pedidos, mas não cria catálogo nem audita.
	op := s.login("op@test.local", testPassword)
	op.must(http.MethodGet, "/api/orders", nil, "", "", http.StatusOK, nil)
	if code := op.errorCode("/api/catalog/categories", http.MethodPost,
		map[string]any{"name": "Operador"}, op.csrf, "", http.StatusForbidden); code != "forbidden" {
		t.Fatalf("código de operador criando catálogo = %q", code)
	}
	if code := op.errorCode("/api/audit", http.MethodGet, nil, "", "", http.StatusForbidden); code != "forbidden" {
		t.Fatalf("código de operador lendo auditoria = %q", code)
	}
	admin.must(http.MethodGet, "/api/audit", nil, "", "", http.StatusOK, nil)

	// Step-up: PUT /api/settings exige senha recente.
	update := map[string]any{
		"store_name": s.settings.StoreName, "pix_key": s.settings.PixKey,
		"pix_holder": s.settings.PixHolder, "min_order_cents": s.settings.MinOrderCents,
		"prep_time_min": s.settings.PrepTimeMin, "open_override": string(s.settings.OpenOverride),
		"hours": s.settings.Hours, "messages": s.settings.Messages,
		"expected_version": s.settings.Version,
	}
	if code := admin.errorCode("/api/settings", http.MethodPut, update, admin.csrf, "", http.StatusForbidden); code != "step_up_required" {
		t.Fatalf("código sem step-up = %q", code)
	}
	admin.stepUp(testPassword)
	var updated struct {
		Data struct {
			Version   int64  `json:"version"`
			StoreName string `json:"store_name"`
		} `json:"data"`
	}
	admin.must(http.MethodPut, "/api/settings", update, admin.csrf, "", http.StatusOK, &updated)
	if updated.Data.Version <= s.settings.Version || updated.Data.StoreName != s.settings.StoreName {
		t.Fatalf("settings atualizado inesperado: %+v", updated.Data)
	}

	// O step-up não eleva o operador: papel continua obrigatório.
	op.stepUp(testPassword)
	if code := op.errorCode("/api/settings", http.MethodPut, update, op.csrf, "", http.StatusForbidden); code != "forbidden" {
		t.Fatalf("operador com step-up deveria continuar sem permissão, código %q", code)
	}
}

func TestT3IdempotencyReplayAndConflict(t *testing.T) {
	s := newStack(t, stackOptions{})
	admin := s.login("admin@test.local", testPassword)

	const key = "idem-cat-0001"
	firstBody := map[string]any{"name": "Bebidas T3", "position": 9, "active": true}
	status, headers, body := admin.request(http.MethodPost, "/api/catalog/categories", firstBody, admin.csrf, key, "")
	if status != http.StatusCreated {
		t.Fatalf("criação idempotente = %d %s", status, body)
	}
	var created struct {
		Data struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("decodificar criação: %v (%s)", err, body)
	}
	if created.Data.ID == 0 {
		t.Fatalf("categoria sem ID: %s", body)
	}

	status, headers, replay := admin.request(http.MethodPost, "/api/catalog/categories", firstBody, admin.csrf, key, "")
	if status != http.StatusCreated {
		t.Fatalf("replay = %d %s", status, replay)
	}
	if headers.Get("Idempotency-Replayed") != "true" {
		t.Fatalf("replay sem Idempotency-Replayed: %v", headers)
	}
	var replayed struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(replay, &replayed); err != nil {
		t.Fatalf("decodificar replay: %v", err)
	}
	if replayed.Data.ID != created.Data.ID {
		t.Fatalf("replay devolveu outro ID: %d != %d", replayed.Data.ID, created.Data.ID)
	}

	cats, err := s.st.ListCategories(context.Background(), true)
	if err != nil {
		t.Fatalf("ListCategories: %v", err)
	}
	count := 0
	for _, c := range cats {
		if c.Name == "Bebidas T3" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("idempotência criou %d categorias, quer 1", count)
	}

	conflictBody := map[string]any{"name": "Bebidas T3 alterada", "position": 9, "active": true}
	if code := admin.errorCode("/api/catalog/categories", http.MethodPost, conflictBody,
		admin.csrf, key, http.StatusConflict); code != "idempotency_conflict" {
		t.Fatalf("código de conflito de idempotência = %q", code)
	}
}

func TestT3LoginLockoutAndOrigin(t *testing.T) {
	s := newStack(t, stackOptions{})
	jar, _ := cookiejar.New(nil)
	c := &apiClient{t: t, base: s.http.URL, http: &http.Client{Jar: jar, Timeout: 5 * time.Second}}

	for i := 0; i < 10; i++ {
		status, _, body := c.request(http.MethodPost, "/api/auth/login",
			map[string]string{"email": "admin@test.local", "password": "senha-errada"}, "", "", "")
		if status != http.StatusUnauthorized {
			t.Fatalf("tentativa %d = %d %s", i+1, status, body)
		}
	}
	status, headers, body := c.request(http.MethodPost, "/api/auth/login",
		map[string]string{"email": "admin@test.local", "password": testPassword}, "", "", "")
	if status != http.StatusTooManyRequests {
		t.Fatalf("após 10 falhas = %d %s", status, body)
	}
	if headers.Get("Retry-After") == "" {
		t.Fatal("lockout sem Retry-After")
	}

	// Login de outra origem é negado antes de qualquer verificação de senha.
	req, _ := http.NewRequest(http.MethodPost, s.http.URL+"/api/auth/login",
		strings.NewReader(`{"email":"admin@test.local","password":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("login origem errada: %v", err)
	}
	bodyStr := readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(bodyStr, `"code":"origin_denied"`) {
		t.Fatalf("login origem errada = %d %s", resp.StatusCode, bodyStr)
	}
}

func TestT3CheckoutOwnershipAndToken(t *testing.T) {
	s := newStack(t, stackOptions{})
	ctx := context.Background()
	now := time.Now().UTC()

	owner := s.newCustomer("")
	intruder := s.newCustomer("")
	checkout := s.prepareCheckout(owner, s.item, 1)

	// Checkout de outro cliente não é revelado nem confirmável (404, não 403).
	_, err := s.st.ConfirmCheckout(ctx, store.ConfirmInput{
		CustomerID: intruder.ID, CheckoutID: checkout.ID, Token: checkout.Token,
		Settings: *s.settings, Loc: s.cfg.Location, Now: now, OrderTTL: s.cfg.Bot.OrderTTL,
	})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("checkout de outro cliente = %v, quer ErrNotFound", err)
	}

	// Token errado do próprio dono é rejeitado sem consumir o checkout.
	_, err = s.st.ConfirmCheckout(ctx, store.ConfirmInput{
		CustomerID: owner.ID, CheckoutID: checkout.ID, Token: "token-errado",
		Settings: *s.settings, Loc: s.cfg.Location, Now: now, OrderTTL: s.cfg.Bot.OrderTTL,
	})
	if !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("token errado = %v, quer ErrUnauthorized", err)
	}

	// O dono com o token correto confirma uma única vez.
	order, err := s.st.ConfirmCheckout(ctx, store.ConfirmInput{
		CustomerID: owner.ID, CheckoutID: checkout.ID, Token: checkout.Token,
		Settings: *s.settings, Loc: s.cfg.Location, Now: now, OrderTTL: s.cfg.Bot.OrderTTL,
	})
	if err != nil {
		t.Fatalf("dono deveria confirmar: %v", err)
	}
	again, err := s.st.ConfirmCheckout(ctx, store.ConfirmInput{
		CustomerID: owner.ID, CheckoutID: checkout.ID, Token: checkout.Token,
		Settings: *s.settings, Loc: s.cfg.Location, Now: now, OrderTTL: s.cfg.Bot.OrderTTL,
	})
	if err != nil || again.ID != order.ID {
		t.Fatalf("replay do checkout = %v, order %v (quer %d)", err, again, order.ID)
	}
}
