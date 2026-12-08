package adminapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"deliverybot/internal/domain"
)

const maxJSONBody = 1 << 20

// page descreve a paginação por cursor.
type page struct {
	NextCursor string `json:"next_cursor,omitempty"`
	HasMore    bool   `json:"has_more"`
}

type envelope struct {
	Data any   `json:"data"`
	Page *page `json:"page,omitempty"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	if err := enc.Encode(v); err != nil {
		// A resposta já começou; apenas registra.
		slog.Default().Warn("serializar resposta JSON", "err", err)
	}
}

func writeData(w http.ResponseWriter, status int, data any) {
	writeJSON(w, status, envelope{Data: data})
}

func writePage(w http.ResponseWriter, status int, data any, next string) {
	writeJSON(w, status, envelope{Data: data, Page: &page{NextCursor: next, HasMore: next != ""}})
}

func writeError(w http.ResponseWriter, status int, code, message string, details any) {
	writeJSON(w, status, errorBody{Code: code, Message: message, Details: details})
}

// apiError permite que handlers devolvam erros tipados sem repetir o mapeamento.
type apiError struct {
	Status  int
	Code    string
	Message string
	Details any
}

func (e *apiError) Error() string { return e.Message }

func badRequest(code, message string) *apiError {
	return &apiError{Status: http.StatusBadRequest, Code: code, Message: message}
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	var ae *apiError
	if errors.As(err, &ae) {
		writeError(w, ae.Status, ae.Code, ae.Message, ae.Details)
		return
	}
	var ve *domain.ValidationError
	if errors.As(err, &ve) {
		details := map[string]any{"field": ve.Field}
		code := "validation_error"
		switch ve.Field {
		case "email":
			code = "invalid_email"
		case "password":
			code = "invalid_password"
		}
		writeError(w, http.StatusUnprocessableEntity, code, ve.Message, details)
		return
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "registro não encontrado", nil)
	case errors.Is(err, domain.ErrVersionConflict):
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "a versão informada está desatualizada", nil)
	case errors.Is(err, domain.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", "conflito de estado; recarregue e tente novamente", nil)
	case errors.Is(err, domain.ErrInvalidTransition):
		writeError(w, http.StatusConflict, "invalid_transition", "transição de estado não permitida", nil)
	case errors.Is(err, domain.ErrInsufficientStock):
		writeError(w, http.StatusConflict, "insufficient_stock", "estoque insuficiente", nil)
	case errors.Is(err, domain.ErrDuplicate):
		writeError(w, http.StatusConflict, "duplicate", "registro já existe", nil)
	case errors.Is(err, domain.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthenticated", "autenticação necessária", nil)
	case errors.Is(err, domain.ErrBudgetExceeded):
		writeError(w, http.StatusTooManyRequests, "budget_exceeded", "orçamento diário de IA esgotado", nil)
	default:
		s.log.Error("erro interno na admin api", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "erro interno", nil)
	}
}

// decodeJSON lê um único objeto JSON estrito, com limite de tamanho.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	ct := r.Header.Get("Content-Type")
	if ct != "" {
		media, _, err := mime.ParseMediaType(ct)
		if err != nil || media != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "use Content-Type: application/json", nil)
			return false
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		msg := "JSON inválido"
		var syntax *json.SyntaxError
		var typ *json.UnmarshalTypeError
		var max *http.MaxBytesError
		switch {
		case errors.As(err, &max):
			writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "corpo da requisição muito grande", nil)
			return false
		case errors.As(err, &syntax):
			msg = fmt.Sprintf("JSON inválido na posição %d", syntax.Offset)
		case errors.As(err, &typ):
			msg = fmt.Sprintf("campo %q com tipo inválido", typ.Field)
		case errors.Is(err, io.EOF):
			msg = "corpo JSON vazio"
		default:
			msg = err.Error()
		}
		writeError(w, http.StatusBadRequest, "invalid_json", msg, nil)
		return false
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_json", "envie apenas um objeto JSON", nil)
		return false
	}
	return true
}

func pathID(r *http.Request, name string) (int64, error) {
	raw := strings.TrimSpace(r.PathValue(name))
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return 0, domain.Invalid(name, "identificador inválido")
	}
	return n, nil
}

func queryInt(r *http.Request, name string, def int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

func queryInt64(r *http.Request, name string, def int64) int64 {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return def
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return def
	}
	return n
}

func queryBool(r *http.Request, name string, def bool) bool {
	raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get(name)))
	switch raw {
	case "1", "true", "yes", "sim":
		return true
	case "0", "false", "no", "nao", "não":
		return false
	case "":
		return def
	default:
		return def
	}
}

func queryTime(r *http.Request, name string) (time.Time, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, domain.Invalid(name, "data inválida; use ISO 8601")
}

func cursorFromQuery(r *http.Request) (int64, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("cursor"))
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, domain.Invalid("cursor", "cursor inválido")
	}
	return n, nil
}

func etag(w http.ResponseWriter, version int64) {
	w.Header().Set("ETag", fmt.Sprintf(`"v%d"`, version))
}

func ifMatchOK(r *http.Request, version int64) bool {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" || raw == "*" {
		return true
	}
	raw = strings.TrimPrefix(raw, "W/")
	raw = strings.Trim(raw, `"`)
	raw = strings.TrimPrefix(raw, "v")
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return false
	}
	return n == version
}

func nullableTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func utc(t time.Time) time.Time { return t.UTC() }
