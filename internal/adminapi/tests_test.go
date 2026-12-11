package adminapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"deliverybot/internal/config"
	"deliverybot/internal/testreport"
)

func decodeRuns(t *testing.T, rec *httptest.ResponseRecorder) []testreport.RunSummary {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data struct {
			Configured bool                    `json:"results_configured"`
			Runs       []testreport.RunSummary `json:"runs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decodificar: %v; body=%s", err, rec.Body.String())
	}
	if !out.Data.Configured {
		t.Fatal("results_configured deveria ser true")
	}
	return out.Data.Runs
}

func TestTestRunsHandlers(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: config.Config{Tests: config.TestsConfig{ResultsDir: dir}}, log: slog.Default()}

	rec := httptest.NewRecorder()
	s.handleTestRuns(rec, httptest.NewRequest(http.MethodGet, "/api/tests/runs", nil))
	if runs := decodeRuns(t, rec); len(runs) != 0 {
		t.Fatalf("diretório vazio deveria devolver 0 execuções, tem %d", len(runs))
	}

	now := time.Now().UTC()
	run := testreport.Run{
		RunID: testreport.NewRunID(now), StartedAt: now, FinishedAt: now.Add(time.Second),
		Mode: "mock", Provider: "offline", Model: "offline-rules",
		Scenarios: []testreport.Scenario{
			{Name: "saudação", Status: testreport.StatusPassed, DurationMS: 5},
			{Name: "provedor real", Status: testreport.StatusNotRun},
		},
	}
	if err := testreport.WriteRun(dir, run); err != nil {
		t.Fatalf("WriteRun: %v", err)
	}

	rec = httptest.NewRecorder()
	s.handleTestRuns(rec, httptest.NewRequest(http.MethodGet, "/api/tests/runs?limit=5", nil))
	runs := decodeRuns(t, rec)
	if len(runs) != 1 || runs[0].RunID != run.RunID {
		t.Fatalf("runs = %+v", runs)
	}
	if runs[0].Totals.Passed != 1 || runs[0].Totals.NotRun != 1 {
		t.Fatalf("totais = %+v", runs[0].Totals)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/tests/runs/"+run.RunID, nil)
	req.SetPathValue("id", run.RunID)
	s.handleTestRun(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data testreport.Run `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decodificar relatório: %v", err)
	}
	if out.Data.RunID != run.RunID || len(out.Data.Scenarios) != 2 {
		t.Fatalf("relatório = %+v", out.Data)
	}
}

func TestTestDashboardRoutesAuthenticated(t *testing.T) {
	env := newTestAPI(t)
	now := time.Now().UTC()
	run := testreport.Run{
		RunID: testreport.NewRunID(now), StartedAt: now, FinishedAt: now.Add(time.Second),
		Mode: "mock", Provider: "offline", Model: "offline-rules",
		Scenarios: []testreport.Scenario{{Name: "saudação", Status: testreport.StatusPassed}},
	}
	if err := testreport.WriteRun(env.cfg.Tests.ResultsDir, run); err != nil {
		t.Fatalf("WriteRun: %v", err)
	}

	for _, client := range []*apiClient{env.admin, env.op} {
		resp, body := client.do(http.MethodGet, "/api/tests/runs", nil, "", "", "")
		if resp.StatusCode != http.StatusOK || !bytes.Contains(body, []byte(run.RunID)) {
			t.Fatalf("GET /api/tests/runs = %d; body=%s", resp.StatusCode, body)
		}
		resp, body = client.do(http.MethodGet, "/admin/testes.html", nil, "", "", "")
		if resp.StatusCode != http.StatusOK || !bytes.Contains(body, []byte("page-tests.js")) {
			t.Fatalf("GET /admin/testes.html = %d (len=%d)", resp.StatusCode, len(body))
		}
	}
}

func TestTestRunHandlerRejectsTraversalAndMissing(t *testing.T) {
	s := &Server{cfg: config.Config{Tests: config.TestsConfig{ResultsDir: t.TempDir()}}, log: slog.Default()}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/tests/runs/..%2Fsegredo", nil)
	req.SetPathValue("id", "../segredo")
	s.handleTestRun(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("traversal: status = %d, quer 400", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/tests/runs/inexistente", nil)
	req.SetPathValue("id", "inexistente")
	s.handleTestRun(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ausente: status = %d, quer 404", rec.Code)
	}
}
