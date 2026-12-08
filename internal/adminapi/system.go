package adminapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/messenger"
	"deliverybot/internal/notify"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Cache-Control", "no-store")
	if err := s.st.Ping(ctx); err != nil {
		http.Error(w, "unhealthy", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	s.handleHealth(w, r)
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, map[string]any{
		"version":    s.version,
		"app_env":    s.cfg.AppEnv,
		"started_at": s.startedAt.UTC(),
		"uptime_sec": int64(time.Since(s.startedAt).Seconds()),
	})
}

func (s *Server) handleSystemStatus(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	local := now.In(s.cfg.Location)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, s.cfg.Location).UTC()
	summary, err := s.st.SummarySince(r.Context(), dayStart)
	if err != nil {
		s.fail(w, err)
		return
	}
	counts, err := s.st.OrderCounts(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	payments, err := s.st.PaymentCounts(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	settings, err := s.st.GetSettings(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	open, reason := domain.IsStoreOpen(*settings, now, s.cfg.Location)
	wa := s.whatsappStatus()
	llmProvider, llmModel := s.cfg.LLM.Provider, s.cfg.LLM.Model
	if s.llmConfig != nil {
		current := s.llmConfig.Status()
		llmProvider, llmModel = current.Provider, current.Model
	}
	queueLen := 0
	if s.bot != nil {
		queueLen = s.bot.QueueLen()
	}
	writeData(w, http.StatusOK, map[string]any{
		"version":    s.version,
		"app_env":    s.cfg.AppEnv,
		"time":       now,
		"uptime_sec": int64(time.Since(s.startedAt).Seconds()),
		"store": map[string]any{
			"name": settings.StoreName, "open": open, "closed_reason": reason,
			"today": map[string]any{
				"orders":         summary.Orders,
				"revenue_cents":  summary.RevenueCents,
				"revenue_brl":    domain.FormatBRL(summary.RevenueCents),
				"new_customers":  summary.NewCustomers,
				"messages_in":    summary.MessagesIn,
				"messages_out":   summary.MessagesOut,
				"pending_review": summary.PendingReview,
				"human_chats":    summary.HumanChats,
				"expired_orders": summary.Expired,
			},
		},
		"orders_by_status":   toStatusCounts(counts, true),
		"payments_by_status": toStatusCounts(payments, false),
		"whatsapp":           wa,
		"queue_len":          queueLen,
		"limits": map[string]any{
			"bot_rate_per_minute":             s.cfg.Bot.RatePerMinute,
			"bot_rate_burst":                  s.cfg.Bot.RateBurst,
			"bot_max_strikes":                 s.cfg.Bot.MaxStrikes,
			"bot_strike_block_sec":            int64(s.cfg.Bot.StrikeBlock.Seconds()),
			"api_rate_per_minute":             s.cfg.Admin.APIRatePerMinute,
			"api_rate_burst":                  s.cfg.Admin.APIRateBurst,
			"login_max_attempts":              s.cfg.Admin.LoginMaxAttempts,
			"login_window_sec":                int64(s.cfg.Admin.LoginWindow.Seconds()),
			"llm_daily_budget_cents":          s.cfg.LLM.DailyBudgetCents,
			"llm_customer_daily_budget_cents": s.cfg.LLM.CustomerDailyBudgetCents,
			"max_message_chars":               s.cfg.Bot.MaxMessageChars,
			"max_response_chars":              s.cfg.Bot.MaxResponseChars,
		},
		"llm": map[string]any{
			"provider": llmProvider,
			"model":    llmModel,
			"offline":  llmProvider == "offline",
		},
	})
}

func (s *Server) whatsappStatus() messenger.Status {
	if s.msg == nil {
		return messenger.Status{Provider: "none", UpdatedAt: time.Now().UTC()}
	}
	return s.msg.Status()
}

func (s *Server) handleWhatsAppStatus(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.whatsappStatus())
}

func (s *Server) handleWhatsAppQR(w http.ResponseWriter, r *http.Request) {
	if s.msg == nil {
		writeData(w, http.StatusOK, messenger.QRState{})
		return
	}
	writeData(w, http.StatusOK, s.msg.QR())
}

func (s *Server) handleWhatsAppReconnect(w http.ResponseWriter, r *http.Request) {
	if s.msg == nil {
		writeError(w, http.StatusConflict, "whatsapp_unavailable", "mensageria não configurada", nil)
		return
	}
	type reconnector interface {
		Reconnect(context.Context) error
	}
	reco, ok := s.msg.(reconnector)
	if !ok {
		writeError(w, http.StatusConflict, "whatsapp_unsupported", "este transporte não suporta reconexão manual", nil)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if err := reco.Reconnect(ctx); err != nil {
		s.log.Warn("reconectar whatsapp", "err", err)
		writeError(w, http.StatusBadGateway, "whatsapp_reconnect_failed", "não foi possível reconectar o WhatsApp", nil)
		return
	}
	s.audit(r, principalFrom(r), "whatsapp.reconnect", "system", 0, nil, nil)
	writeData(w, http.StatusOK, s.whatsappStatus())
}

func (s *Server) handleWhatsAppLogout(w http.ResponseWriter, r *http.Request) {
	if s.msg == nil {
		writeError(w, http.StatusConflict, "whatsapp_unavailable", "mensageria não configurada", nil)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := s.msg.Logout(ctx); err != nil {
		s.log.Warn("desconectar whatsapp", "err", err)
		writeError(w, http.StatusBadGateway, "whatsapp_logout_failed", "não foi possível desconectar o WhatsApp", nil)
		return
	}
	s.audit(r, principalFrom(r), "whatsapp.logout", "system", 0, nil, nil)
	writeData(w, http.StatusOK, s.whatsappStatus())
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "sse_unsupported", "streaming indisponível", nil)
		return
	}
	lastID := uint64(0)
	raw := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("last_event_id"))
	}
	if raw != "" {
		if n, err := strconv.ParseUint(raw, 10, 64); err == nil {
			lastID = n
		}
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, "retry: 3000\n\n")
	flusher.Flush()

	ch, cancel := s.hub.Subscribe(lastID)
	defer cancel()
	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			payload, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.ID, strings.ReplaceAll(ev.Type, "\n", ""), payload); err != nil {
				return
			}
			flusher.Flush()
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

var _ notify.Publisher = (*Hub)(nil)
