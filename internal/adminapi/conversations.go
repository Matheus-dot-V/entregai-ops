package adminapi

import (
	"net/http"
	"strings"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/messenger"
)

func (s *Server) handleListConversations(w http.ResponseWriter, r *http.Request) {
	cursor, err := cursorFromQuery(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	switch domain.ConversationMode(mode) {
	case "", domain.ModeAI, domain.ModeHuman:
	default:
		writeError(w, http.StatusBadRequest, "invalid_mode", "modo de conversa inválido", nil)
		return
	}
	rows, next, err := s.st.ListConversations(r.Context(), mode, cursor, queryInt(r, "limit", 50))
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]conversationDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, toConversationListItemDTO(row))
	}
	writePage(w, http.StatusOK, out, next)
}

func (s *Server) handleGetConversation(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	conv, err := s.st.GetConversationByID(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	messages, err := s.st.ListMessages(r.Context(), id, 0, 50)
	if err != nil {
		s.fail(w, err)
		return
	}
	msgs := make([]messageDTO, 0, len(messages))
	for _, m := range messages {
		msgs = append(msgs, toMessageDTO(m))
	}
	orders, err := s.st.ListOrdersByCustomer(r.Context(), conv.CustomerID, 20)
	if err != nil {
		s.fail(w, err)
		return
	}
	ordersOut := make([]orderDTO, 0, len(orders))
	for _, o := range orders {
		ordersOut = append(ordersOut, toOrderDTO(o))
	}
	etag(w, conv.Version)
	writeData(w, http.StatusOK, map[string]any{
		"conversation": toConversationDTO(conv),
		"messages":     msgs,
		"orders":       ordersOut,
	})
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, err := s.st.GetConversationByID(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	beforeID := queryInt64(r, "before_id", 0)
	limit := queryInt(r, "limit", 50)
	if limit < 1 {
		limit = 1
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.st.ListMessages(r.Context(), id, beforeID, limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]messageDTO, 0, len(rows))
	for _, m := range rows {
		out = append(out, toMessageDTO(m))
	}
	next := ""
	if len(rows) == limit && len(rows) > 0 {
		next = itoa(rows[0].ID)
	}
	writePage(w, http.StatusOK, out, next)
}

type sendMessageRequest struct {
	Body string `json:"body"`
}

func (s *Server) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req sendMessageRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" {
		s.fail(w, domain.Invalid("body", "mensagem vazia"))
		return
	}
	if len([]rune(body)) > 4000 {
		s.fail(w, domain.Invalid("body", "mensagem muito longa (máx. 4000 caracteres)"))
		return
	}
	conv, err := s.st.GetConversationByID(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if conv.Mode != domain.ModeHuman {
		writeError(w, http.StatusConflict, "human_mode_required", "assuma a conversa antes de enviar mensagens", nil)
		return
	}
	if s.msg == nil {
		writeError(w, http.StatusConflict, "whatsapp_unavailable", "mensageria não configurada", nil)
		return
	}
	to := conv.Customer.WAJID
	if to == "" {
		s.fail(w, domain.ErrNotFound)
		return
	}
	waID, err := s.msg.SendText(r.Context(), to, body)
	if err != nil {
		s.log.Warn("enviar mensagem humana", "conversation_id", id, "err", err)
		if strings.Contains(strings.ToLower(err.Error()), "conectar") || err == messenger.ErrNotConnected {
			writeError(w, http.StatusConflict, "whatsapp_disconnected", "WhatsApp desconectado; reconecte antes de enviar", nil)
			return
		}
		writeError(w, http.StatusBadGateway, "send_failed", "não foi possível enviar a mensagem", nil)
		return
	}
	now := time.Now().UTC()
	p := principalFrom(r)
	msg, err := s.st.AddMessage(r.Context(), id, waID, "out", "human", body, "", now)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, p, "conversation.message_send", "conversation", id, nil, map[string]any{"message_id": msg.ID})
	s.publish("message.outbound", map[string]any{
		"conversation_id": id, "message_id": msg.ID, "author": "human",
	})
	writeData(w, http.StatusCreated, toMessageDTO(*msg))
}

type conversationModeRequest struct {
	Mode domain.ConversationMode `json:"mode"`
	Note string                  `json:"note"`
}

func (s *Server) handleConversationMode(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req conversationModeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Mode != domain.ModeAI && req.Mode != domain.ModeHuman {
		writeError(w, http.StatusUnprocessableEntity, "invalid_mode", "modo deve ser ai ou human", nil)
		return
	}
	conv, err := s.st.GetConversationByID(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if conv.Mode == req.Mode {
		writeData(w, http.StatusOK, toConversationDTO(conv))
		return
	}
	if err := s.st.SetConversationMode(r.Context(), id, req.Mode, time.Now().UTC()); err != nil {
		s.fail(w, err)
		return
	}
	p := principalFrom(r)
	s.audit(r, p, "conversation.mode", "conversation", id,
		map[string]any{"mode": string(conv.Mode)}, map[string]any{"mode": string(req.Mode), "note": req.Note})
	s.publish("conversation.updated", map[string]any{"conversation_id": id, "mode": string(req.Mode)})
	updated, err := s.st.GetConversationByID(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeData(w, http.StatusOK, toConversationDTO(updated))
}

func (s *Server) handleConversationRead(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, err := s.st.GetConversationByID(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.st.MarkConversationRead(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	s.publish("conversation.updated", map[string]any{"conversation_id": id, "unread_count": 0})
	w.WriteHeader(http.StatusNoContent)
}
