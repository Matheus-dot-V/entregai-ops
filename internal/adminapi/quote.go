package adminapi

import (
	"errors"
	"net/http"
	"strings"

	"deliverybot/internal/domain"
)

// handleQuoteArea usa exatamente a mesma resolução de área do checkout e do
// bot (prefixo de CEP mais específico e/ou nome do bairro). O painel usa este
// endpoint para simular a cobertura sem reimplementar a regra no JavaScript.
func (s *Server) handleQuoteArea(w http.ResponseWriter, r *http.Request) {
	address := strings.TrimSpace(r.URL.Query().Get("address"))
	cep := strings.TrimSpace(r.URL.Query().Get("cep"))
	if address == "" && cep == "" {
		s.fail(w, domain.Invalid("cep", "informe o CEP ou o endereço"))
		return
	}
	if len([]rune(address)) > 300 {
		s.fail(w, domain.Invalid("address", "endereço muito longo"))
		return
	}
	if len([]rune(cep)) > 20 {
		s.fail(w, domain.Invalid("cep", "CEP inválido"))
		return
	}
	area, err := s.st.FindDeliveryArea(r.Context(), address, cep)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeError(w, http.StatusNotFound, "outside_area", "nenhuma área de entrega atende este CEP/endereço", nil)
			return
		}
		s.fail(w, err)
		return
	}
	writeData(w, http.StatusOK, toAreaDTO(*area))
}
