package adminapi

import (
	"net/http"
	"strings"

	"deliverybot/api"
)

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	data := api.OpenAPI()
	if len(data) == 0 {
		writeError(w, http.StatusNotFound, "openapi_unavailable", "especificação OpenAPI não encontrada", nil)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	if _, err := w.Write(data); err != nil && !strings.Contains(err.Error(), "broken pipe") {
		s.log.Debug("enviar openapi", "err", err)
	}
}
