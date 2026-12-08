package adminapi

import (
	"net/http"
	"strings"

	"deliverybot/internal/store"
)

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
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
	filter := store.AuditFilter{
		ActorType:  strings.TrimSpace(r.URL.Query().Get("actor_type")),
		Action:     strings.TrimSpace(r.URL.Query().Get("action")),
		EntityType: strings.TrimSpace(r.URL.Query().Get("entity_type")),
		EntityID:   queryInt64(r, "entity_id", 0),
		From:       from, To: to, Cursor: cursor, Limit: queryInt(r, "limit", 50),
	}
	rows, next, err := s.st.ListAudit(r.Context(), filter)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]auditDTO, 0, len(rows))
	for _, e := range rows {
		out = append(out, toAuditDTO(e))
	}
	writePage(w, http.StatusOK, out, next)
}
