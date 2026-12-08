package adminapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"deliverybot/internal/guard"
)

// guardCheckRequest descreve um teste isolado do guard de saída. Nada é
// enviado ao WhatsApp ou ao provedor de LLM: a validação é puramente local.
type guardCheckRequest struct {
	Text              string  `json:"text"`
	AllowedMoneyCents []int64 `json:"allowed_money_cents"`
}

type guardCheckResponse struct {
	Allowed    bool     `json:"allowed"`
	Violations []string `json:"violations"`
	Cleaned    string   `json:"cleaned"`
	MaxChars   int      `json:"max_chars"`
	LatencyMS  int64    `json:"latency_ms"`
	CheckedAt  string   `json:"checked_at"`
}

func (s *Server) handleGuardCheck(w http.ResponseWriter, r *http.Request) {
	var req guardCheckRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	raw := strings.TrimSpace(req.Text)
	if raw == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "informe o texto a validar", map[string]any{"field": "text"})
		return
	}
	if len([]rune(raw)) > 4000 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "texto acima de 4000 caracteres", map[string]any{"field": "text"})
		return
	}
	allowed := map[int64]bool{}
	for i, v := range req.AllowedMoneyCents {
		if i >= 100 {
			break
		}
		if v > 0 {
			allowed[v] = true
		}
	}
	policy := guard.Policy{
		MaxChars:          s.cfg.Bot.MaxResponseChars,
		AllowedMoneyCents: allowed,
	}
	start := time.Now()
	cleaned, err := guard.Check(raw, policy)
	latency := time.Since(start).Milliseconds()
	resp := guardCheckResponse{
		Allowed:    err == nil,
		Violations: []string{},
		Cleaned:    cleaned,
		MaxChars:   s.cfg.Bot.MaxResponseChars,
		LatencyMS:  latency,
		CheckedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	if err != nil {
		var violation *guard.ViolationError
		if !errors.As(err, &violation) {
			s.fail(w, err)
			return
		}
		resp.Violations = violation.Violations
	}
	writeData(w, http.StatusOK, resp)
}
