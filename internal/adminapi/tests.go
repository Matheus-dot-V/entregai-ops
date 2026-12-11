package adminapi

import (
	"errors"
	"net/http"
	"os"
	"strings"

	"deliverybot/internal/testreport"
)

// handleTestRuns lista as execuções do suíte de chat. A leitura é somente
// leitura e não afeta métricas operacionais: os relatórios vivem em um
// diretório próprio (TEST_RESULTS_DIR).
func (s *Server) handleTestRuns(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 20)
	if limit < 1 {
		limit = 1
	}
	if limit > 100 {
		limit = 100
	}
	dir := strings.TrimSpace(s.cfg.Tests.ResultsDir)
	runs, err := testreport.ListRuns(dir, limit)
	if err != nil {
		s.log.Warn("ler índice de testes", "err", err)
		writeError(w, http.StatusInternalServerError, "tests_index_unavailable", "não foi possível ler o índice de testes", nil)
		return
	}
	if runs == nil {
		runs = []testreport.RunSummary{}
	}
	writeData(w, http.StatusOK, map[string]any{
		"results_configured": dir != "",
		"runs":               runs,
	})
}

// handleTestRun devolve um relatório completo pelo ID.
func (s *Server) handleTestRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := testreport.ValidateRunID(id); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_run_id", "identificador de execução inválido", nil)
		return
	}
	run, err := testreport.ReadRun(strings.TrimSpace(s.cfg.Tests.ResultsDir), id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "test_run_not_found", "execução não encontrada", nil)
			return
		}
		s.log.Warn("ler relatório de testes", "err", err, "run_id", id)
		writeError(w, http.StatusBadRequest, "test_run_invalid", "relatório de testes inválido", nil)
		return
	}
	writeData(w, http.StatusOK, run)
}
