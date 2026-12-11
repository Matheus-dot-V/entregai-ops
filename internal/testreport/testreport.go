// Package testreport define o formato dos relatórios locais do dashboard de
// testes de integração do chat. Os relatórios são dados gerados, não fixtures:
// ficam fora de testdata/ e são ignorados pelo git.
package testreport

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// SchemaVersion identifica o formato do relatório.
const SchemaVersion = 1

// Status é o resultado de um cenário.
type Status string

const (
	StatusPassed Status = "passed"
	StatusFailed Status = "failed"
	StatusNotRun Status = "not_run"
)

// Usage é o consumo informado pelo provedor. Só deve ser preenchido quando o
// próprio provedor devolve os números; o runner nunca estima valores.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens,omitempty"`
	CompletionTokens int `json:"completion_tokens,omitempty"`
	TotalTokens      int `json:"total_tokens,omitempty"`
}

// LLMInteraction captura uma interação completa com o provedor LLM.
type LLMInteraction struct {
	Request    *LLMRequest  `json:"request,omitempty"`
	Response   *LLMResponse `json:"response,omitempty"`
	Error      string       `json:"error,omitempty"`
	DurationMS int64        `json:"duration_ms,omitempty"`
}

// LLMRequest representa a request enviada ao provedor (sem system prompt longo).
type LLMRequest struct {
	Model       string       `json:"model,omitempty"`
	Messages    []LLMMessage `json:"messages,omitempty"`
	Tools       []LLMTool    `json:"tools,omitempty"`
	MaxTokens   int          `json:"max_tokens,omitempty"`
	Temperature float64      `json:"temperature,omitempty"`
}

// LLMMessage é uma mensagem no histórico.
type LLMMessage struct {
	Role       string        `json:"role"`
	Content    string        `json:"content,omitempty"`
	Name       string        `json:"name,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
	ToolCalls  []LLMToolCall `json:"tool_calls,omitempty"`
}

// LLMToolCall representa uma chamada de ferramenta solicitada pelo modelo.
type LLMToolCall struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Function LLMFunctionCall `json:"function"`
}

// LLMFunctionCall contém nome e argumentos da função.
type LLMFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// LLMTool descreve uma ferramenta disponível.
type LLMTool struct {
	Type     string      `json:"type"`
	Function LLMToolFunc `json:"function"`
}

// LLMToolFunc é o schema da ferramenta.
type LLMToolFunc struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// LLMResponse é a resposta do provedor.
type LLMResponse struct {
	Content      string        `json:"content,omitempty"`
	ToolCalls    []LLMToolCall `json:"tool_calls,omitempty"`
	Usage        *Usage        `json:"usage,omitempty"`
	Model        string        `json:"model,omitempty"`
	FinishReason string        `json:"finish_reason,omitempty"`
}

// Scenario é um cenário executado (ou explicitamente não executado).
type Scenario struct {
	Name         string             `json:"name"`
	Status       Status             `json:"status"`
	DurationMS   int64              `json:"duration_ms"`
	Provider     string             `json:"provider,omitempty"`
	Model        string             `json:"model,omitempty"`
	Error        string             `json:"error,omitempty"`
	Notes        string             `json:"notes,omitempty"`
	Usage        *Usage             `json:"usage,omitempty"`
	CostCents    *int64             `json:"cost_cents,omitempty"`
	Conversation []ConversationTurn `json:"conversation,omitempty"`
	Interactions []LLMInteraction   `json:"interactions,omitempty"`
}

// ConversationTurn é uma troca de mensagens no teste (inbound/outbound).
type ConversationTurn struct {
	Role       string        `json:"role"` // "user" | "assistant" | "system" | "tool"
	Content    string        `json:"content,omitempty"`
	Name       string        `json:"name,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
	ToolCalls  []LLMToolCall `json:"tool_calls,omitempty"`
}

// Totals resume a execução.
type Totals struct {
	Total      int   `json:"total"`
	Passed     int   `json:"passed"`
	Failed     int   `json:"failed"`
	NotRun     int   `json:"not_run"`
	DurationMS int64 `json:"duration_ms"`
}

// Run é uma execução completa.
type Run struct {
	SchemaVersion    int        `json:"schema_version"`
	RunID            string     `json:"run_id"`
	StartedAt        time.Time  `json:"started_at"`
	FinishedAt       time.Time  `json:"finished_at"`
	Mode             string     `json:"mode"`
	Provider         string     `json:"provider,omitempty"`
	Model            string     `json:"model,omitempty"`
	APIKeyConfigured bool       `json:"api_key_configured"`
	Totals           Totals     `json:"totals"`
	Scenarios        []Scenario `json:"scenarios"`
}

// RunSummary é a entrada curta do índice usado pelo dashboard.
type RunSummary struct {
	RunID      string    `json:"run_id"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	Mode       string    `json:"mode"`
	Provider   string    `json:"provider,omitempty"`
	Model      string    `json:"model,omitempty"`
	Totals     Totals    `json:"totals"`
}

type index struct {
	SchemaVersion int          `json:"schema_version"`
	UpdatedAt     time.Time    `json:"updated_at"`
	Runs          []RunSummary `json:"runs"`
}

var runIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,119}$`)

// NewRunID gera um identificador seguro para nome de arquivo.
func NewRunID(now time.Time) string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return now.UTC().Format("20060102T150405Z")
	}
	return now.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(b)
}

// ValidateRunID recusa IDs que possam escapar do diretório de relatórios.
func ValidateRunID(id string) error {
	if !runIDPattern.MatchString(strings.TrimSpace(id)) {
		return errors.New("testreport: identificador de execução inválido")
	}
	return nil
}

// Summarize preenche Totals a partir dos cenários.
func Summarize(scenarios []Scenario) Totals {
	var t Totals
	t.Total = len(scenarios)
	for _, s := range scenarios {
		switch s.Status {
		case StatusPassed:
			t.Passed++
		case StatusFailed:
			t.Failed++
		case StatusNotRun:
			t.NotRun++
		}
		t.DurationMS += s.DurationMS
	}
	return t
}

// WriteRun grava o relatório e atualiza o índice, mantendo no máximo 100
// execuções. A escrita usa arquivo temporário + rename para evitar JSON
// parcialmente gravado.
func WriteRun(dir string, run Run) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("testreport: diretório vazio")
	}
	if err := ValidateRunID(run.RunID); err != nil {
		return err
	}
	if run.SchemaVersion == 0 {
		run.SchemaVersion = SchemaVersion
	}
	if run.Totals.Total == 0 && len(run.Scenarios) > 0 {
		run.Totals = Summarize(run.Scenarios)
	}
	if run.FinishedAt.IsZero() {
		run.FinishedAt = time.Now().UTC()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("testreport: criar diretório: %w", err)
	}
	if err := writeJSON(filepath.Join(dir, run.RunID+".json"), run); err != nil {
		return err
	}
	idx, _ := readIndex(dir)
	summary := RunSummary{
		RunID: run.RunID, StartedAt: run.StartedAt, FinishedAt: run.FinishedAt,
		Mode: run.Mode, Provider: run.Provider, Model: run.Model, Totals: run.Totals,
	}
	replaced := false
	for i := range idx.Runs {
		if idx.Runs[i].RunID == summary.RunID {
			idx.Runs[i] = summary
			replaced = true
			break
		}
	}
	if !replaced {
		idx.Runs = append(idx.Runs, summary)
	}
	sort.SliceStable(idx.Runs, func(i, j int) bool {
		return idx.Runs[i].StartedAt.After(idx.Runs[j].StartedAt)
	})
	if len(idx.Runs) > 100 {
		idx.Runs = idx.Runs[:100]
	}
	idx.SchemaVersion = SchemaVersion
	idx.UpdatedAt = time.Now().UTC()
	return writeJSON(filepath.Join(dir, "index.json"), idx)
}

// ListRuns devolve as execuções mais recentes. Diretório inexistente é tratado
// como “nenhuma execução ainda”.
func ListRuns(dir string, limit int) ([]RunSummary, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	if strings.TrimSpace(dir) == "" {
		return nil, nil
	}
	idx, err := readIndex(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if len(idx.Runs) > limit {
		idx.Runs = idx.Runs[:limit]
	}
	return idx.Runs, nil
}

// ReadRun carrega um relatório específico.
func ReadRun(dir, id string) (Run, error) {
	if err := ValidateRunID(id); err != nil {
		return Run{}, err
	}
	var run Run
	raw, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil {
		return Run{}, err
	}
	if err := json.Unmarshal(raw, &run); err != nil {
		return Run{}, fmt.Errorf("testreport: relatório inválido: %w", err)
	}
	return run, nil
}

func readIndex(dir string) (index, error) {
	var idx index
	raw, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		return idx, err
	}
	if err := json.Unmarshal(raw, &idx); err != nil {
		return index{}, fmt.Errorf("testreport: índice inválido: %w", err)
	}
	return idx, nil
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("testreport: serializar: %w", err)
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".report-*.tmp")
	if err != nil {
		return fmt.Errorf("testreport: criar temporário: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("testreport: permissões: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("testreport: gravar: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("testreport: fechar: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("testreport: publicar: %w", err)
	}
	return nil
}
