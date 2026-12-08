package adminapi

import (
	"net/http"
	"strings"
	"time"

	"deliverybot/internal/domain"
)

func (s *Server) handleListCustomers(w http.ResponseWriter, r *http.Request) {
	cursor, err := cursorFromQuery(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	tier := strings.TrimSpace(r.URL.Query().Get("tier"))
	if tier != "" && !domain.Tier(tier).Valid() {
		writeError(w, http.StatusBadRequest, "invalid_tier", "tier inválido", nil)
		return
	}
	rows, next, err := s.st.ListCustomers(r.Context(), strings.TrimSpace(r.URL.Query().Get("search")), tier, cursor, queryInt(r, "limit", 50))
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]customerDTO, 0, len(rows))
	for i := range rows {
		out = append(out, toCustomerDTO(&rows[i]))
	}
	writePage(w, http.StatusOK, out, next)
}

func (s *Server) handleGetCustomer(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	customer, err := s.st.GetCustomerByID(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	orderCount, err := s.st.CustomerOrderCount(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	orders, err := s.st.ListOrdersByCustomer(r.Context(), id, 20)
	if err != nil {
		s.fail(w, err)
		return
	}
	ordersOut := make([]orderDTO, 0, len(orders))
	for _, o := range orders {
		ordersOut = append(ordersOut, toOrderDTO(o))
	}
	conversation := any(nil)
	if conv, err := s.st.GetConversationByCustomer(r.Context(), id); err == nil {
		conversation = toConversationDTO(conv)
	}
	blocked, blockReason := s.st.IsBlocked(r.Context(), id, customer.WAJID, customer.Phone, time.Now().UTC())
	etag(w, customer.Version)
	writeData(w, http.StatusOK, map[string]any{
		"customer":     toCustomerDTO(customer),
		"order_count":  orderCount,
		"orders":       ordersOut,
		"conversation": conversation,
		"blocked":      blocked,
		"block_reason": blockReason,
	})
}

type tierRequest struct {
	Tier            string `json:"tier"`
	ExpectedVersion int64  `json:"expected_version"`
}

func (s *Server) handleSetTier(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req tierRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	tier := domain.Tier(strings.TrimSpace(req.Tier))
	if !tier.Valid() {
		writeError(w, http.StatusUnprocessableEntity, "invalid_tier", "tier deve ser new, known ou trusted", nil)
		return
	}
	current, err := s.st.GetCustomerByID(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	version := req.ExpectedVersion
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "o cliente foi alterado; recarregue", nil)
		return
	}
	updated, err := s.st.SetCustomerTier(r.Context(), id, tier, version, time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "customer.tier", "customer", id,
		map[string]any{"tier": string(current.Tier)}, map[string]any{"tier": string(updated.Tier)})
	etag(w, updated.Version)
	writeData(w, http.StatusOK, toCustomerDTO(updated))
}

func (s *Server) handleListBlocks(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.ListBlocks(r.Context(), queryBool(r, "active_only", true), queryInt(r, "limit", 100))
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]blockDTO, 0, len(rows))
	for _, b := range rows {
		out = append(out, toBlockDTO(b))
	}
	writeData(w, http.StatusOK, out)
}

type blockRequest struct {
	CustomerID    int64  `json:"customer_id"`
	Reason        string `json:"reason"`
	DurationHours int    `json:"duration_hours"`
}

func (s *Server) handleCreateBlock(w http.ResponseWriter, r *http.Request) {
	var req blockRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason := domain.CleanLine(req.Reason, 300)
	if len([]rune(reason)) < 3 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "informe o motivo do bloqueio", map[string]any{"field": "reason"})
		return
	}
	customer, err := s.st.GetCustomerByID(r.Context(), req.CustomerID)
	if err != nil {
		s.fail(w, err)
		return
	}
	now := time.Now().UTC()
	var expires time.Time
	if req.DurationHours > 0 {
		if req.DurationHours > 24*365 {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "duração máxima de 8760 horas", map[string]any{"field": "duration_hours"})
			return
		}
		expires = now.Add(time.Duration(req.DurationHours) * time.Hour)
	}
	p := principalFrom(r)
	block, err := s.st.CreateBlock(r.Context(), customer.ID, customer.WAJID, customer.Phone, reason, p.User.ID, expires, now)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, p, "customer.block", "customer", customer.ID, nil, map[string]any{
		"block_id": block.ID, "reason": reason, "expires_at": nullableTime(expires),
	})
	s.publish("customer.blocked", map[string]any{"customer_id": customer.ID, "block_id": block.ID})
	writeData(w, http.StatusCreated, toBlockDTO(*block))
}

func (s *Server) handleRevokeBlock(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	block, err := s.st.GetBlockByID(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.st.RevokeBlock(r.Context(), id, time.Now().UTC()); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "customer.unblock", "customer", block.CustomerID, map[string]any{"block_id": id}, nil)
	s.publish("customer.unblocked", map[string]any{"customer_id": block.CustomerID, "block_id": id})
	w.WriteHeader(http.StatusNoContent)
}
