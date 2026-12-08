package securitysuite

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"deliverybot/internal/llm"
	"deliverybot/internal/logging"
	"deliverybot/internal/store"
)

// T5 — Segredos, PII e vazamentos. Senhas, hashes e tokens nunca aparecem em
// respostas, auditoria ou logs; telefone/JID são mascarados em log.

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestT5LoggerMasksPhoneAndJID(t *testing.T) {
	var out lockedBuffer
	logger, err := logging.New(logging.Options{Writer: &out, Format: "json"})
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}
	const phone = "5511987654321"
	const jid = "5511987654321@s.whatsapp.net"
	logger.Info("contato",
		"phone", phone,
		"telefone", "+55 (11) 98765-4321",
		"jid", jid,
		"remote_jid", "5511987654321@c.us",
		"mensagem", "cliente "+jid+" pediu ajuda",
		"customer_id", 42,
	)
	line := out.String()
	if strings.Contains(line, phone) || strings.Contains(line, "98765-4321") {
		t.Fatalf("telefone completo apareceu no log: %s", line)
	}
	if strings.Count(line, "@s.whatsapp.net") == 0 {
		t.Fatalf("domínio do JID deveria ser preservado: %s", line)
	}
	if !strings.Contains(line, "55*********21") {
		t.Fatalf("máscara de telefone ausente: %s", line)
	}
	if !strings.Contains(line, `"customer_id":42`) {
		t.Fatalf("atributo não sensível foi alterado: %s", line)
	}
}

func TestT5ResponsesDoNotExposePasswordHash(t *testing.T) {
	s := newStack(t, stackOptions{})
	admin := s.login("admin@test.local", testPassword)

	// O cliente já é admin, então /api/users também é acessível.
	paths := []string{"/api/auth/me", "/api/users", "/api/customers"}
	for _, path := range paths {
		status, _, body := admin.request(http.MethodGet, path, nil, "", "", "")
		if status != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, status, body)
		}
		lower := strings.ToLower(string(body))
		for _, forbidden := range []string{"password_hash", "$argon2", "argon2id"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("%s expôs %q: %s", path, forbidden, body)
			}
		}
	}

	// Criar usuário devolve apenas o DTO público e a auditoria guarda só
	// e-mail/papel, nunca a senha usada na criação.
	const newPassword = "OutraSenha!987"
	var created struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	admin.stepUp(testPassword)
	admin.must(http.MethodPost, "/api/users", map[string]any{
		"email": "novo@test.local", "name": "Novo", "password": newPassword, "role": "operator",
	}, admin.csrf, "idem-user-t5", http.StatusCreated, &created)
	if created.Data.ID == 0 {
		t.Fatal("usuário não criado")
	}

	entries, _, err := s.st.ListAudit(context.Background(), store.AuditFilter{Limit: 200})
	if err != nil {
		t.Fatalf("ListAudit: %v", err)
	}
	for _, e := range entries {
		blob := e.BeforeJSON + e.AfterJSON + e.ActorLabel
		if strings.Contains(blob, newPassword) || strings.Contains(blob, testPassword) {
			t.Fatalf("auditoria guardou senha: %+v", e)
		}
		if strings.Contains(strings.ToLower(blob), "password_hash") || strings.Contains(blob, "$argon2") {
			t.Fatalf("auditoria guardou hash de senha: %+v", e)
		}
	}

	// O DTO do usuário criado também não contém hash.
	status, _, body := admin.request(http.MethodGet, "/api/users", nil, "", "", "")
	if status != http.StatusOK || strings.Contains(strings.ToLower(string(body)), "password_hash") {
		t.Fatalf("lista de usuários = %d %s", status, body)
	}
}

func TestT5LogsAndAuditDoNotLeakSecrets(t *testing.T) {
	var out lockedBuffer
	s := newStack(t, stackOptions{
		logWriter: &out,
		replyFunc: func(llm.Request) (llm.Response, error) {
			return llm.Response{}, errors.New("provedor indisponível")
		},
	})

	const wrong = "SenhaErrada!000"
	for i := 0; i < 2; i++ {
		payload, _ := json.Marshal(map[string]string{"email": "admin@test.local", "password": wrong})
		resp, err := http.Post(s.http.URL+"/api/auth/login", "application/json", bytes.NewReader(payload))
		if err != nil {
			t.Fatalf("login com senha errada: %v", err)
		}
		body := readAll(t, resp)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("login com senha errada = %d %s", resp.StatusCode, body)
		}
	}
	admin := s.login("admin@test.local", testPassword)
	admin.stepUp(testPassword)

	// Step-up com senha errada também não pode aparecer nos logs.
	admin.request(http.MethodPost, "/api/auth/step-up",
		map[string]string{"password": wrong}, admin.csrf, "", "")
	admin.must(http.MethodPost, "/api/users", map[string]any{
		"email": "log@test.local", "name": "Log", "password": "SenhaDeCriacao!321", "role": "operator",
	}, admin.csrf, "idem-user-log", http.StatusCreated, nil)

	// Uma falha real do provedor garante que o logger passou por um caminho de
	// erro do orquestrador, sem registrar dados do cliente.
	customer := s.newCustomer("")
	s.sendText(customer.WAJID, "me conte uma história sobre a loja")

	logs := out.String()
	if logs == "" {
		t.Fatal("logger não capturou nada; teste não cobre o caminho")
	}
	for _, secret := range []string{wrong, testPassword, "SenhaDeCriacao!321", "$argon2"} {
		if strings.Contains(logs, secret) {
			t.Fatalf("log vazou segredo %q: %s", secret, truncateForTest(logs, 400))
		}
	}

	entries, _, err := s.st.ListAudit(context.Background(), store.AuditFilter{Limit: 200})
	if err != nil {
		t.Fatalf("ListAudit: %v", err)
	}
	for _, e := range entries {
		blob := e.BeforeJSON + e.AfterJSON
		if strings.Contains(blob, wrong) || strings.Contains(blob, testPassword) || strings.Contains(blob, "SenhaDeCriacao!321") {
			t.Fatalf("auditoria vazou senha em %s: %s", e.Action, blob)
		}
	}
}

func TestT5InternalErrorsDoNotLeakDatabaseDetails(t *testing.T) {
	var out lockedBuffer
	s := newStack(t, stackOptions{logWriter: &out})
	admin := s.login("admin@test.local", testPassword)
	customer := s.newCustomer("")
	order := s.prepareOrder(customer, s.item, 1)

	// O comprovante aponta para um diretório: a leitura falha dentro do handler,
	// que precisa responder de forma genérica e registrar o detalhe só no log.
	storage := "comprovante-diretorio"
	if err := os.MkdirAll(filepath.Join(s.cfg.Bot.ReceiptsDir, storage), 0o700); err != nil {
		t.Fatalf("criar diretório do comprovante: %v", err)
	}
	payment, err := s.st.SubmitReceipt(context.Background(), customer.ID, store.ReceiptInput{
		SHA256: strings.Repeat("a", 64), MIME: "image/jpeg", SizeBytes: 10, StorageName: storage,
	}, time.Now().UTC())
	if err != nil {
		t.Fatalf("SubmitReceipt: %v", err)
	}
	if payment.OrderID != order.ID {
		t.Fatalf("pagamento do pedido %d, quer %d", payment.OrderID, order.ID)
	}

	status, _, body := admin.request(http.MethodGet,
		"/api/payments/"+itoaForTest(payment.ID)+"/receipt", nil, "", "", "")
	if status != http.StatusInternalServerError {
		t.Fatalf("download de comprovante inválido = %d %s", status, body)
	}
	var payload struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("erro não é JSON: %v (%s)", err, body)
	}
	if payload.Code != "receipt_error" || payload.Message == "" {
		t.Fatalf("erro de comprovante = %+v", payload)
	}
	lower := strings.ToLower(string(body))
	for _, leak := range []string{"sql", "select", "database", "goroutine", "db_path", ".db", "receipts", "is a directory", "access is denied"} {
		if strings.Contains(lower, leak) {
			t.Fatalf("resposta interna vazou %q: %s", leak, body)
		}
	}
	if out.String() == "" {
		t.Fatal("o erro interno deveria ser registrado no log do servidor")
	}
}
