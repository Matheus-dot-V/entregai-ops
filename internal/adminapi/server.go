// Package adminapi implementa a API administrativa JSON e a hospedagem dos
// arquivos estáticos do painel em /admin/. Não há template HTML no servidor.
package adminapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"deliverybot/internal/auth"
	"deliverybot/internal/config"
	"deliverybot/internal/domain"
	"deliverybot/internal/messenger"
	"deliverybot/internal/notify"
	"deliverybot/internal/orchestrator"
	"deliverybot/internal/store"
)

// Options reúne as dependências da Admin API.
type Options struct {
	Config    config.Config
	Store     *store.Store
	Bot       *orchestrator.Service
	Messenger messenger.Messenger
	LLMConfig LLMConfigController
	Hub       *Hub
	Logger    *slog.Logger
	Version   string
	StartedAt time.Time
}

// Server é o handler HTTP completo.
type Server struct {
	cfg       config.Config
	st        *store.Store
	bot       *orchestrator.Service
	msg       messenger.Messenger
	llmConfig LLMConfigController
	hub       *Hub
	log       *slog.Logger
	version   string
	startedAt time.Time

	handler  http.Handler
	trusted  []*net.IPNet
	limiter  *rateLimiter
	idem     *idempotencyCache
	sessions sync.Map // hash -> *domain.User (cache curto de sessão)
}

// New monta as rotas e devolve o servidor.
func New(opts Options) (*Server, error) {
	if opts.Store == nil {
		return nil, errors.New("adminapi: store obrigatório")
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	hub := opts.Hub
	if hub == nil {
		hub = NewHub()
	}
	if opts.StartedAt.IsZero() {
		opts.StartedAt = time.Now().UTC()
	}
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = "dev"
	}
	s := &Server{
		cfg: opts.Config, st: opts.Store, bot: opts.Bot, msg: opts.Messenger, llmConfig: opts.LLMConfig, hub: hub,
		log: logger, version: version, startedAt: opts.StartedAt,
		limiter: newRateLimiter(opts.Config.Admin.APIRatePerMinute, opts.Config.Admin.APIRateBurst),
		idem:    newIdempotencyCache(24 * time.Hour),
	}
	s.trusted = parseTrustedProxies(opts.Config.Admin.TrustedProxies)
	mux := http.NewServeMux()
	s.routes(mux)
	s.handler = s.securityHeaders(s.recoverer(s.cors(s.rateLimit(mux))))
	return s, nil
}

// Handler implementa http.Handler.
func (s *Server) Handler() http.Handler { return s.handler }

// Close libera o hub SSE.
func (s *Server) Close() { s.hub.Close() }

func (s *Server) routes(mux *http.ServeMux) {
	// Saúde pública, sem detalhes internos.
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.HandleFunc("GET /version", s.handleVersion)

	// Autenticação.
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.authed(s.handleLogout))
	mux.HandleFunc("GET /api/auth/me", s.authed(s.handleMe))
	mux.HandleFunc("POST /api/auth/step-up", s.authed(s.handleStepUp))
	mux.HandleFunc("POST /api/auth/password", s.authed(s.handlePassword))

	// Sistema e WhatsApp.
	mux.HandleFunc("GET /api/system/status", s.authed(s.handleSystemStatus))
	mux.HandleFunc("GET /api/system/llm-config", s.authed(s.adminOnly(s.handleGetLLMConfig)))
	mux.HandleFunc("PUT /api/system/llm-config", s.authed(s.adminOnly(s.stepUp(s.handleUpdateLLMConfig))))
	mux.HandleFunc("GET /api/system/whatsapp", s.authed(s.handleWhatsAppStatus))
	mux.HandleFunc("GET /api/system/whatsapp/qr", s.authed(s.handleWhatsAppQR))
	mux.HandleFunc("POST /api/system/whatsapp/reconnect", s.authed(s.adminOnly(s.stepUp(s.handleWhatsAppReconnect))))
	mux.HandleFunc("POST /api/system/whatsapp/logout", s.authed(s.adminOnly(s.stepUp(s.handleWhatsAppLogout))))

	// Eventos SSE.
	mux.HandleFunc("GET /api/events", s.authed(s.handleEvents))
	mux.HandleFunc("GET /api/openapi.yaml", s.handleOpenAPI)

	// Segurança: teste isolado do guard de saída (não chama LLM nem WhatsApp).
	mux.HandleFunc("POST /api/security/guard-check", s.authed(s.idempotent(s.handleGuardCheck)))

	// Pedidos.
	mux.HandleFunc("GET /api/orders", s.authed(s.handleListOrders))
	mux.HandleFunc("GET /api/orders/{id}", s.authed(s.handleGetOrder))
	mux.HandleFunc("PATCH /api/orders/{id}/status", s.authed(s.idempotent(s.handleOrderStatus)))
	mux.HandleFunc("POST /api/orders/{id}/cancel", s.authed(s.idempotent(s.handleOrderCancel)))

	// Pagamentos.
	mux.HandleFunc("GET /api/payments", s.authed(s.handleListPayments))
	mux.HandleFunc("GET /api/payments/{id}", s.authed(s.handleGetPayment))
	mux.HandleFunc("GET /api/payments/{id}/receipt", s.authed(s.handlePaymentReceipt))
	mux.HandleFunc("POST /api/payments/{id}/approve", s.authed(s.idempotent(s.stepUp(s.handleApprovePayment))))
	mux.HandleFunc("POST /api/payments/{id}/reject", s.authed(s.idempotent(s.stepUp(s.handleRejectPayment))))

	// Conversas.
	mux.HandleFunc("GET /api/conversations", s.authed(s.handleListConversations))
	mux.HandleFunc("GET /api/conversations/{id}", s.authed(s.handleGetConversation))
	mux.HandleFunc("GET /api/conversations/{id}/messages", s.authed(s.handleListMessages))
	mux.HandleFunc("POST /api/conversations/{id}/messages", s.authed(s.idempotent(s.handleSendMessage)))
	mux.HandleFunc("PATCH /api/conversations/{id}/mode", s.authed(s.idempotent(s.handleConversationMode)))
	mux.HandleFunc("POST /api/conversations/{id}/read", s.authed(s.idempotent(s.handleConversationRead)))

	// Catálogo.
	mux.HandleFunc("GET /api/catalog/categories", s.authed(s.handleListCategories))
	mux.HandleFunc("POST /api/catalog/categories", s.authed(s.idempotent(s.adminOnly(s.handleCreateCategory))))
	mux.HandleFunc("PATCH /api/catalog/categories/{id}", s.authed(s.idempotent(s.adminOnly(s.handleUpdateCategory))))
	mux.HandleFunc("DELETE /api/catalog/categories/{id}", s.authed(s.adminOnly(s.handleDeleteCategory)))
	mux.HandleFunc("GET /api/catalog/items", s.authed(s.handleListItems))
	mux.HandleFunc("GET /api/catalog/items/{id}", s.authed(s.handleGetItem))
	mux.HandleFunc("POST /api/catalog/items", s.authed(s.idempotent(s.adminOnly(s.handleCreateItem))))
	mux.HandleFunc("PATCH /api/catalog/items/{id}", s.authed(s.idempotent(s.adminOnly(s.handleUpdateItem))))
	mux.HandleFunc("DELETE /api/catalog/items/{id}", s.authed(s.adminOnly(s.handleDeleteItem)))
	mux.HandleFunc("POST /api/catalog/items/{id}/aliases", s.authed(s.idempotent(s.adminOnly(s.handleCreateAlias))))
	mux.HandleFunc("DELETE /api/catalog/aliases/{id}", s.authed(s.adminOnly(s.handleDeleteAlias)))
	mux.HandleFunc("POST /api/catalog/items/{id}/extras", s.authed(s.idempotent(s.adminOnly(s.handleCreateExtra))))
	mux.HandleFunc("PATCH /api/catalog/extras/{id}", s.authed(s.idempotent(s.adminOnly(s.handleUpdateExtra))))
	mux.HandleFunc("DELETE /api/catalog/extras/{id}", s.authed(s.adminOnly(s.handleDeleteExtra)))
	mux.HandleFunc("GET /api/catalog/stock", s.authed(s.handleListStock))
	mux.HandleFunc("POST /api/catalog/items/{id}/stock", s.authed(s.idempotent(s.adminOnly(s.stepUp(s.handleAdjustStock)))))

	// Áreas de entrega.
	mux.HandleFunc("GET /api/delivery-areas", s.authed(s.handleListAreas))
	mux.HandleFunc("GET /api/delivery-areas/quote", s.authed(s.handleQuoteArea))
	mux.HandleFunc("GET /api/delivery-areas/{id}", s.authed(s.handleGetArea))
	mux.HandleFunc("POST /api/delivery-areas", s.authed(s.idempotent(s.adminOnly(s.handleCreateArea))))
	mux.HandleFunc("PATCH /api/delivery-areas/{id}", s.authed(s.idempotent(s.adminOnly(s.handleUpdateArea))))
	mux.HandleFunc("DELETE /api/delivery-areas/{id}", s.authed(s.adminOnly(s.handleDeleteArea)))
	mux.HandleFunc("GET /api/delivery-areas/{id}/versions", s.authed(s.handleAreaVersions))
	mux.HandleFunc("POST /api/delivery-areas/{id}/versions/{version}/restore", s.authed(s.idempotent(s.adminOnly(s.handleRestoreArea))))

	// Regras por distância (mapa esquemático).
	mux.HandleFunc("POST /api/delivery/quote", s.authed(s.handleDeliveryQuote))
	mux.HandleFunc("GET /api/delivery-config", s.authed(s.handleGetDeliveryConfig))
	mux.HandleFunc("PUT /api/delivery-config", s.authed(s.idempotent(s.adminOnly(s.handleUpdateDeliveryConfig))))
	mux.HandleFunc("GET /api/delivery-bands", s.authed(s.handleListBands))
	mux.HandleFunc("GET /api/delivery-bands/{id}", s.authed(s.handleGetBand))
	mux.HandleFunc("POST /api/delivery-bands", s.authed(s.idempotent(s.adminOnly(s.handleCreateBand))))
	mux.HandleFunc("PATCH /api/delivery-bands/{id}", s.authed(s.idempotent(s.adminOnly(s.handleUpdateBand))))
	mux.HandleFunc("DELETE /api/delivery-bands/{id}", s.authed(s.adminOnly(s.handleDeleteBand)))
	mux.HandleFunc("GET /api/delivery-polygons", s.authed(s.handleListPolygons))
	mux.HandleFunc("GET /api/delivery-polygons/{id}", s.authed(s.handleGetPolygon))
	mux.HandleFunc("POST /api/delivery-polygons", s.authed(s.idempotent(s.adminOnly(s.handleCreatePolygon))))
	mux.HandleFunc("PATCH /api/delivery-polygons/{id}", s.authed(s.idempotent(s.adminOnly(s.handleUpdatePolygon))))
	mux.HandleFunc("DELETE /api/delivery-polygons/{id}", s.authed(s.adminOnly(s.handleDeletePolygon)))

	// Configurações.
	mux.HandleFunc("GET /api/settings", s.authed(s.handleGetSettings))
	mux.HandleFunc("PUT /api/settings", s.authed(s.idempotent(s.adminOnly(s.stepUp(s.handleUpdateSettings)))))

	// Clientes, tiers e bloqueios.
	mux.HandleFunc("GET /api/customers", s.authed(s.handleListCustomers))
	mux.HandleFunc("GET /api/customers/{id}", s.authed(s.handleGetCustomer))
	mux.HandleFunc("PATCH /api/customers/{id}/tier", s.authed(s.idempotent(s.adminOnly(s.stepUp(s.handleSetTier)))))
	mux.HandleFunc("GET /api/blocks", s.authed(s.handleListBlocks))
	mux.HandleFunc("POST /api/blocks", s.authed(s.idempotent(s.adminOnly(s.stepUp(s.handleCreateBlock)))))
	mux.HandleFunc("DELETE /api/blocks/{id}", s.authed(s.adminOnly(s.stepUp(s.handleRevokeBlock))))

	// Testes locais do chat (somente leitura, isolados das métricas).
	mux.HandleFunc("GET /api/tests/runs", s.authed(s.handleTestRuns))
	mux.HandleFunc("GET /api/tests/runs/{id}", s.authed(s.handleTestRun))

	// Métricas.
	mux.HandleFunc("GET /api/metrics/overview", s.authed(s.handleMetricsOverview))
	mux.HandleFunc("GET /api/metrics/daily", s.authed(s.handleMetricsDaily))
	mux.HandleFunc("GET /api/metrics/attendance", s.authed(s.handleMetricsAttendance))
	mux.HandleFunc("GET /api/metrics/top-items", s.authed(s.handleMetricsTopItems))
	mux.HandleFunc("GET /api/metrics/llm", s.authed(s.handleMetricsLLM))

	// Auditoria.
	mux.HandleFunc("GET /api/audit", s.authed(s.adminOnly(s.handleAudit)))

	// Usuários.
	mux.HandleFunc("GET /api/users", s.authed(s.adminOnly(s.handleListUsers)))
	mux.HandleFunc("POST /api/users", s.authed(s.idempotent(s.adminOnly(s.stepUp(s.handleCreateUser)))))
	mux.HandleFunc("PATCH /api/users/{id}", s.authed(s.idempotent(s.adminOnly(s.stepUp(s.handleUpdateUser)))))
	mux.HandleFunc("DELETE /api/users/{id}", s.authed(s.idempotent(s.adminOnly(s.stepUp(s.handleDeactivateUser)))))

	// Painel estático.
	mux.HandleFunc("GET /admin", s.redirectAdmin)
	mux.HandleFunc("GET /admin/", s.handleStatic)
}

// --- Middlewares ------------------------------------------------------------

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		if r.URL.Path == "/admin/area-frete.html" {
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		} else {
			h.Set("Referrer-Policy", "no-referrer")
		}
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/admin") {
			h.Set("Content-Security-Policy", s.csp())
		} else {
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
			h.Set("Pragma", "no-cache")
		}
		if s.cfg.IsProduction() && s.cfg.Admin.CookieSecure {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic na admin api", "panic", rec, "path", r.URL.Path, "stack", string(debug.Stack()))
				writeError(w, http.StatusInternalServerError, "internal_error", "erro interno", nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) cors(next http.Handler) http.Handler {
	allowed := strings.TrimSpace(s.cfg.Admin.DevCORSOrigin)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if allowed != "" && origin != "" && origin == allowed {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", allowed)
			h.Set("Access-Control-Allow-Credentials", "true")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type, X-CSRF-Token, Idempotency-Key, If-Match, Last-Event-ID")
			h.Set("Access-Control-Expose-Headers", "ETag, Idempotency-Replayed")
			h.Set("Access-Control-Max-Age", "600")
			h.Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions && strings.HasPrefix(r.URL.Path, "/api/") {
			if allowed == "" || origin != allowed {
				writeError(w, http.StatusForbidden, "cors_denied", "origem não permitida", nil)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) rateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		ip := s.clientIP(r)
		ok, retry := s.limiter.Allow(ip, time.Now())
		if !ok {
			w.Header().Set("Retry-After", fmt.Sprintf("%d", int(retry.Seconds())+1))
			writeError(w, http.StatusTooManyRequests, "rate_limited", "muitas requisições; tente novamente em instantes", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type principalKey struct{}

func principalFrom(r *http.Request) *principal {
	p, _ := r.Context().Value(principalKey{}).(*principal)
	return p
}

type principal struct {
	Session *domain.Session
	User    *domain.User
}

func (s *Server) authed(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.validOrigin(r) {
			writeError(w, http.StatusForbidden, "origin_denied", "origem da requisição não permitida", nil)
			return
		}
		cookie, err := r.Cookie(s.cfg.Admin.CookieName)
		if err != nil || strings.TrimSpace(cookie.Value) == "" {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "autenticação necessária", nil)
			return
		}
		now := time.Now().UTC()
		sess, err := s.st.GetSession(r.Context(), auth.TokenHash(cookie.Value), now)
		if err != nil {
			if !errors.Is(err, domain.ErrNotFound) && !errors.Is(err, domain.ErrUnauthorized) {
				s.log.Error("ler sessão", "err", err)
			}
			clearCookie(w, s.cfg)
			writeError(w, http.StatusUnauthorized, "unauthenticated", "sessão inválida ou expirada", nil)
			return
		}
		if isUnsafe(r.Method) {
			if !s.validCSRF(r, sess) {
				writeError(w, http.StatusForbidden, "csrf_invalid", "token CSRF ausente ou inválido", nil)
				return
			}
		}
		s.st.TouchSession(r.Context(), sess.TokenHash, now)
		p := &principal{Session: sess, User: &sess.User}
		ctx := context.WithValue(r.Context(), principalKey{}, p)
		r = r.WithContext(ctx)
		next(w, r)
	}
}

func (s *Server) adminOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := principalFrom(r)
		if p == nil || p.User == nil {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "autenticação necessária", nil)
			return
		}
		if p.User.Role != domain.RoleAdmin {
			writeError(w, http.StatusForbidden, "forbidden", "permissão de administrador necessária", nil)
			return
		}
		next(w, r)
	}
}

func (s *Server) stepUp(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := principalFrom(r)
		if p == nil || p.Session == nil {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "autenticação necessária", nil)
			return
		}
		if !p.Session.StepUpUntil.After(time.Now().UTC()) {
			writeError(w, http.StatusForbidden, "step_up_required", "confirme sua senha para continuar", nil)
			return
		}
		next(w, r)
	}
}

func isUnsafe(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

func (s *Server) validCSRF(r *http.Request, sess *domain.Session) bool {
	token := strings.TrimSpace(r.Header.Get("X-CSRF-Token"))
	if token == "" || sess.CSRFToken == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(sess.CSRFToken)) == 1
}

func (s *Server) validOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		// Navegadores enviam Origin em POST; ausência é aceitável para clientes
		// não-browser (curl/tests), protegidos por CSRF.
		return true
	}
	if allowed := strings.TrimSpace(s.cfg.Admin.DevCORSOrigin); allowed != "" && origin == allowed {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if s.isTrustedPeer(r.RemoteAddr) {
		if proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); proto == "https" || proto == "http" {
			scheme = proto
		}
	}
	return strings.EqualFold(u.Scheme, scheme) && strings.EqualFold(u.Host, r.Host)
}

func (s *Server) csp() string {
	base := "default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; " +
		"object-src 'none'; img-src 'self' data: https://tile.openstreetmap.org; style-src 'self'; script-src 'self'; " +
		"font-src 'self'; connect-src 'self' https://nominatim.openstreetmap.org; manifest-src 'self'; worker-src 'self'"
	if s.cfg.Web.CSPMode == "stitch-dev" {
		base = "default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; " +
			"object-src 'none'; img-src 'self' data: https:; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; " +
			"script-src 'self' https://cdn.tailwindcss.com; font-src 'self' https://fonts.gstatic.com data:; " +
			"connect-src 'self' https://nominatim.openstreetmap.org; manifest-src 'self'; worker-src 'self'"
	}
	return base
}

func (s *Server) clientIP(r *http.Request) string {
	peer := remoteIP(r.RemoteAddr)
	if peer == "" {
		return "unknown"
	}
	if !s.isTrustedPeer(r.RemoteAddr) {
		return peer
	}
	parts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	for i := len(parts) - 1; i >= 0; i-- {
		ip := strings.TrimSpace(parts[i])
		if net.ParseIP(ip) == nil {
			continue
		}
		if !s.ipTrusted(net.ParseIP(ip)) {
			return ip
		}
	}
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); net.ParseIP(ip) != nil {
		return ip
	}
	return peer
}

func (s *Server) isTrustedPeer(remoteAddr string) bool {
	return s.ipTrusted(net.ParseIP(remoteIP(remoteAddr)))
}

func (s *Server) ipTrusted(ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, n := range s.trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func remoteIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		return remoteAddr
	}
	return host
}

func parseTrustedProxies(raw []string) []*net.IPNet {
	var out []*net.IPNet
	for _, v := range raw {
		_, n, err := net.ParseCIDR(v)
		if err == nil {
			out = append(out, n)
		}
	}
	return out
}

func clearCookie(w http.ResponseWriter, cfg config.Config) {
	http.SetCookie(w, &http.Cookie{
		Name:     cfg.Admin.CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(1, 0).UTC(),
		HttpOnly: true,
		Secure:   cfg.Admin.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func setSessionCookie(w http.ResponseWriter, cfg config.Config, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     cfg.Admin.CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(cfg.Admin.SessionTTL.Seconds()),
		Expires:  time.Now().UTC().Add(cfg.Admin.SessionTTL),
		HttpOnly: true,
		Secure:   cfg.Admin.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

// Publica um evento no hub e nunca falha.
func (s *Server) publish(kind string, data any) {
	s.hub.Publish(notify.Event{Type: kind, At: time.Now().UTC(), Data: data})
}
