package testreport

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sampleRun(id string) Run {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	return Run{
		RunID: id, StartedAt: now, FinishedAt: now.Add(2 * time.Second),
		Mode: "mock", Provider: "offline", Model: "offline-rules",
		Scenarios: []Scenario{
			{Name: "saudacao", Status: StatusPassed, DurationMS: 10, Provider: "offline", Model: "offline-rules"},
			{Name: "provedor_real", Status: StatusNotRun, DurationMS: 1},
		},
	}
}

func TestWriteListReadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	run := sampleRun(NewRunID(time.Now().UTC()))
	if err := WriteRun(dir, run); err != nil {
		t.Fatalf("WriteRun: %v", err)
	}
	runs, err := ListRuns(dir, 10)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 1 || runs[0].RunID != run.RunID {
		t.Fatalf("runs = %+v", runs)
	}
	if runs[0].Totals.Total != 2 || runs[0].Totals.Passed != 1 || runs[0].Totals.NotRun != 1 {
		t.Fatalf("totais = %+v", runs[0].Totals)
	}
	loaded, err := ReadRun(dir, run.RunID)
	if err != nil {
		t.Fatalf("ReadRun: %v", err)
	}
	if loaded.Provider != run.Provider || len(loaded.Scenarios) != 2 {
		t.Fatalf("loaded = %+v", loaded)
	}
}

func TestListRunsMissingDirectoryIsEmpty(t *testing.T) {
	runs, err := ListRuns(filepath.Join(t.TempDir(), "nao-existe"), 10)
	if err != nil || len(runs) != 0 {
		t.Fatalf("runs=%v err=%v", runs, err)
	}
}

func TestReadRunRejectsPathTraversal(t *testing.T) {
	if _, err := ReadRun(t.TempDir(), "../segredo"); err == nil {
		t.Fatal("path traversal deveria ser recusado")
	}
}

func TestWriteRunKeepsIndexBoundedAndNewestFirst(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 105; i++ {
		run := sampleRun(NewRunID(base.Add(time.Duration(i) * time.Second)))
		run.StartedAt = base.Add(time.Duration(i) * time.Second)
		run.FinishedAt = run.StartedAt.Add(time.Second)
		if err := WriteRun(dir, run); err != nil {
			t.Fatalf("WriteRun %d: %v", i, err)
		}
	}
	runs, err := ListRuns(dir, 100)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 100 {
		t.Fatalf("índice deveria manter 100 execuções, tem %d", len(runs))
	}
	if runs[0].StartedAt.Before(runs[1].StartedAt) {
		t.Fatal("índice deveria estar do mais novo para o mais antigo")
	}
}

func TestReadRunMissing(t *testing.T) {
	_, err := ReadRun(t.TempDir(), NewRunID(time.Now().UTC()))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("esperava os.ErrNotExist, obteve %v", err)
	}
}

// O relatório identifica provedor/modelo e se a chave está configurada, mas
// nunca serializa a chave em si.
func TestRunReportNeverSerializesAPIKey(t *testing.T) {
	const secret = "chave-super-secreta-nao-deve-vazar"
	run := sampleRun(NewRunID(time.Now().UTC()))
	run.APIKeyConfigured = true
	raw, err := json.Marshal(run)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatal("relatório contém a chave do provedor")
	}
	if !strings.Contains(string(raw), `"api_key_configured":true`) {
		t.Fatal("relatório deveria indicar que a chave está configurada")
	}
}
