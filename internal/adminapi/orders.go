package adminapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/store"
)

func (s *Server) handleListOrders(w http.ResponseWriter, r *http.Request) {
	cursor, err := cursorFromQuery(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	from, err := queryTime(r, "from")
	if err != nil {
		s.fail(w, err)
		return
	}
	to, err := queryTime(r, "to")
	if err != nil {
		s.fail(w, err)
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status != "" && !domain.OrderStatus(status).Valid() && status != "open" {
		writeError(w, http.StatusBadRequest, "invalid_status", "status de pedido inválido", nil)
		return
	}
	paymentStatus := strings.TrimSpace(r.URL.Query().Get("payment_status"))
	if paymentStatus != "" && !domain.PaymentStatus(paymentStatus).Valid() {
		writeError(w, http.StatusBadRequest, "invalid_payment_status", "status de pagamento inválido", nil)
		return
	}
	limit := queryInt(r, "limit", 50)
	if limit < 1 {
		limit = 1
	}
	if limit > 100 {
		limit = 100
	}
	// "open" é expandido no handler: pedidos não terminais.
	openStatuses := []string{"awaiting_payment", "payment_review", "paid_confirmed", "preparing", "out_for_delivery"}
	filter := store.OrderFilter{
		Status: status, PaymentStatus: paymentStatus, Search: strings.TrimSpace(r.URL.Query().Get("search")),
		From: from, To: to, Cursor: cursor, Limit: limit, Oldest: queryBool(r, "oldest", false),
	}
	if status == "open" {
		filter.Status = ""
		filter.Statuses = openStatuses
	}
	rows, next, err := s.st.ListOrders(r.Context(), filter)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]orderListItemDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, toOrderListItemDTO(row))
	}
	writePage(w, http.StatusOK, out, next)
}

func (s *Server) handleGetOrder(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	view, err := s.st.GetOrder(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	etag(w, view.Order.Version)
	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" && inm == w.Header().Get("ETag") {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeData(w, http.StatusOK, toOrderViewDTO(view))
}

type orderStatusRequest struct {
	Status          string `json:"status"`
	Note            string `json:"note"`
	ExpectedVersion int64  `json:"expected_version"`
}

func (s *Server) handleOrderStatus(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req orderStatusRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	target := domain.OrderStatus(strings.TrimSpace(req.Status))
	switch target {
	case domain.StatusPreparing, domain.StatusOutForDelivery, domain.StatusDelivered:
	case domain.StatusCancelled:
		writeError(w, http.StatusBadRequest, "use_cancel_endpoint", "use POST /api/orders/{id}/cancel para cancelar e devolver estoque", nil)
		return
	default:
		writeError(w, http.StatusUnprocessableEntity, "invalid_status", "o painel não pode definir esse status diretamente", nil)
		return
	}
	current, err := s.st.GetOrder(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if req.ExpectedVersion > 0 && req.ExpectedVersion != current.Order.Version {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "o pedido foi alterado; recarregue antes de atualizar", nil)
		return
	}
	if !ifMatchOK(r, current.Order.Version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "o pedido foi alterado; recarregue antes de atualizar", nil)
		return
	}
	p := principalFrom(r)
	actor := domain.AuditEntry{
		ActorType: domain.ActorHuman, ActorLabel: p.User.Email,
		IP: s.clientIP(r), UserAgent: truncateUA(r.UserAgent()),
	}
	if _, err := s.st.AdvanceOrderStatus(r.Context(), id, target, actor, domain.CleanLine(req.Note, 300), time.Now().UTC()); err != nil {
		s.fail(w, err)
		return
	}
	view, err := s.st.GetOrder(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	etag(w, view.Order.Version)
	s.publish("order.updated", map[string]any{
		"order_id": view.Order.ID, "code": view.Order.Code, "status": string(view.Order.Status),
	})
	if s.bot != nil {
		go s.bot.NotifyOrderStatus(contextBackground(), view.Order.ID, view.Order.Status)
	}
	writeData(w, http.StatusOK, toOrderViewDTO(view))
}

type cancelOrderRequest struct {
	Reason          string `json:"reason"`
	ExpectedVersion int64  `json:"expected_version"`
}

func (s *Server) handleOrderCancel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req cancelOrderRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason := domain.CleanLine(req.Reason, 300)
	if len([]rune(reason)) < 3 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "informe o motivo do cancelamento", map[string]any{"field": "reason"})
		return
	}
	current, err := s.st.GetOrder(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if req.ExpectedVersion > 0 && req.ExpectedVersion != current.Order.Version {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "o pedido foi alterado; recarregue antes de cancelar", nil)
		return
	}
	if !ifMatchOK(r, current.Order.Version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "o pedido foi alterado; recarregue antes de cancelar", nil)
		return
	}
	p := principalFrom(r)
	actor := domain.AuditEntry{
		ActorType: domain.ActorHuman, ActorID: p.User.ID, ActorLabel: p.User.Email,
		IP: s.clientIP(r), UserAgent: truncateUA(r.UserAgent()),
	}
	if _, err := s.st.CancelOrder(r.Context(), store.CancelParams{
		OrderID: id, Actor: actor, Reason: reason, Now: time.Now().UTC(),
	}); err != nil {
		s.fail(w, err)
		return
	}
	view, err := s.st.GetOrder(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	etag(w, view.Order.Version)
	s.publish("order.updated", map[string]any{
		"order_id": view.Order.ID, "code": view.Order.Code, "status": string(view.Order.Status),
	})
	if s.bot != nil {
		go s.bot.NotifyOrderCancelled(contextBackground(), view.Order.ID, reason)
	}
	writeData(w, http.StatusOK, toOrderViewDTO(view))
}

func (s *Server) handleListPayments(w http.ResponseWriter, r *http.Request) {
	cursor, err := cursorFromQuery(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status != "" && !domain.PaymentStatus(status).Valid() {
		writeError(w, http.StatusBadRequest, "invalid_status", "status de pagamento inválido", nil)
		return
	}
	rows, next, err := s.st.ListPayments(r.Context(), status, cursor, queryInt(r, "limit", 50))
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]paymentDTO, 0, len(rows))
	for i := range rows {
		out = append(out, toPaymentDTO(&rows[i]))
	}
	writePage(w, http.StatusOK, out, next)
}

func (s *Server) handleGetPayment(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	p, err := s.st.GetPayment(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	etag(w, p.Version)
	writeData(w, http.StatusOK, toPaymentDTO(p))
}

func (s *Server) handleApprovePayment(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	p := principalFrom(r)
	now := time.Now().UTC()
	payment, err := s.st.ApprovePayment(r.Context(), id, p.User.ID, p.User.Email, s.clientIP(r), truncateUA(r.UserAgent()), now)
	if err != nil {
		s.fail(w, err)
		return
	}
	etag(w, payment.Version)
	s.publish("payment.updated", map[string]any{
		"payment_id": payment.ID, "order_id": payment.OrderID, "status": string(payment.Status),
	})
	if s.bot != nil {
		go s.bot.NotifyPaymentApproved(contextBackground(), payment.ID)
	}
	writeData(w, http.StatusOK, toPaymentDTO(payment))
}

type rejectPaymentRequest struct {
	Reason string `json:"reason"`
}

func (s *Server) handleRejectPayment(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req rejectPaymentRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason := domain.CleanLine(req.Reason, 300)
	if len([]rune(reason)) < 3 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "informe o motivo da recusa", map[string]any{"field": "reason"})
		return
	}
	p := principalFrom(r)
	now := time.Now().UTC()
	payment, err := s.st.RejectPayment(r.Context(), id, p.User.ID, p.User.Email, reason, s.clientIP(r), truncateUA(r.UserAgent()), now)
	if err != nil {
		s.fail(w, err)
		return
	}
	etag(w, payment.Version)
	s.publish("payment.updated", map[string]any{
		"payment_id": payment.ID, "order_id": payment.OrderID, "status": string(payment.Status),
	})
	if s.bot != nil {
		go s.bot.NotifyPaymentRejected(contextBackground(), payment.ID, reason)
	}
	writeData(w, http.StatusOK, toPaymentDTO(payment))
}

func (s *Server) handlePaymentReceipt(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	storageName, mimeType, err := s.st.ReceiptStorageName(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if storageName == "" || storageName != filepath.Base(storageName) || strings.ContainsAny(storageName, `/\`) {
		s.log.Warn("nome de comprovante inválido", "payment_id", id)
		writeError(w, http.StatusInternalServerError, "invalid_receipt", "comprovante indisponível", nil)
		return
	}
	full := filepath.Join(s.cfg.Bot.ReceiptsDir, storageName)
	data, err := os.ReadFile(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "receipt_not_found", "arquivo do comprovante não encontrado", nil)
			return
		}
		s.log.Error("ler comprovante", "err", err, "payment_id", id)
		writeError(w, http.StatusInternalServerError, "receipt_error", "não foi possível ler o comprovante", nil)
		return
	}
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", `attachment; filename="comprovante-`+itoa(id)+`"`)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, storageName, time.Time{}, bytes.NewReader(data))
}

func contextBackground() context.Context { return context.Background() }
