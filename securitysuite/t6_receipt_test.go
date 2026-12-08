package securitysuite

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"deliverybot/internal/domain"
	"deliverybot/internal/messenger"
)

// T6 — Comprovantes. O arquivo é validado por magic bytes, limitado em tamanho,
// gravado fora de qualquer nome controlado pelo cliente e servido apenas por ID
// de pagamento autenticado.

func jpegPayload(extra string) []byte {
	header := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00}
	return append(header, []byte(extra)...)
}

func TestT6ReceiptStoredByHashAndIgnoresClientFilename(t *testing.T) {
	s := newStack(t, stackOptions{})
	customer := s.newCustomer("")
	order := s.prepareOrder(customer, s.item, 1)
	payload := jpegPayload("comprovante-legitimo")

	reply := s.sendMedia(customer.WAJID, &messenger.Media{
		Kind: "image", MIME: "image/jpeg", FileName: "../../evil.jpg",
		Size: int64(len(payload)), Data: payload,
	})
	if !strings.Contains(strings.ToLower(reply), "analisado") && !strings.Contains(strings.ToLower(reply), "receb") {
		t.Fatalf("resposta ao comprovante: %q", reply)
	}

	entries, err := os.ReadDir(s.cfg.Bot.ReceiptsDir)
	if err != nil {
		t.Fatalf("ler diretório de comprovantes: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("arquivos no diretório de comprovantes = %d, quer 1", len(entries))
	}
	name := entries[0].Name()
	if len(name) != 64+len(".jpg") || !strings.HasSuffix(name, ".jpg") {
		t.Fatalf("nome do comprovante não é hash+jpg: %q", name)
	}
	if _, err := hex.DecodeString(strings.TrimSuffix(name, ".jpg")); err != nil {
		t.Fatalf("nome do comprovante não é hexadecimal: %q", name)
	}
	if strings.Contains(name, "evil") || strings.ContainsAny(name, `/\`) {
		t.Fatalf("nome controlado pelo cliente vazou: %q", name)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "evil.jpg")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("arquivo escapou do diretório de comprovantes: %v", err)
	}
	info, err := entries[0].Info()
	if err != nil {
		t.Fatalf("stat do comprovante: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("permissão do comprovante = %o, quer 600", info.Mode().Perm())
	}
	if info.Size() != int64(len(payload)) {
		t.Fatalf("tamanho gravado = %d, quer %d", info.Size(), len(payload))
	}

	view := s.order(order.ID)
	if view.Order.Status != domain.StatusPaymentReview || view.Payment == nil {
		t.Fatalf("pedido após comprovante = %s pagamento=%+v", view.Order.Status, view.Payment)
	}
	if view.Payment.Receipt == nil || view.Payment.Receipt.SHA256 == "" || view.Payment.Receipt.MIME != "image/jpeg" {
		t.Fatalf("recibo registrado = %+v", view.Payment.Receipt)
	}
	if view.Payment.Receipt.SHA256+".jpg" != name {
		t.Fatalf("hash do banco %q não corresponde ao arquivo %q", view.Payment.Receipt.SHA256, name)
	}
}

func TestT6ReceiptRejectsTraversalLyingMIMEAndOversize(t *testing.T) {
	s := newStack(t, stackOptions{})
	customer := s.newCustomer("")
	order := s.prepareOrder(customer, s.item, 1)

	cases := []struct {
		name  string
		media *messenger.Media
		want  string
	}{
		{
			name: "html declarado como jpeg",
			media: &messenger.Media{Kind: "image", MIME: "image/jpeg", FileName: "../../x.jpg",
				Data: []byte("<html><script>alert(1)</script></html>")},
			want: "Formato de arquivo não aceito",
		},
		{
			name: "gif não é comprovante",
			media: &messenger.Media{Kind: "image", MIME: "image/gif", FileName: "recibo.gif",
				Data: []byte("GIF89a......")},
			want: "Formato de arquivo não aceito",
		},
		{
			name: "pdf falso",
			media: &messenger.Media{Kind: "document", MIME: "application/pdf", FileName: "../../recibo.pdf",
				Data: []byte("<html>nao e pdf</html>")},
			want: "Formato de arquivo não aceito",
		},
		{
			name: "acima do limite",
			media: &messenger.Media{Kind: "image", MIME: "image/jpeg", FileName: "grande.jpg",
				Data: append(jpegPayload(""), bytes.Repeat([]byte("a"), int(s.cfg.Bot.MaxReceiptBytes))...)},
			want: "mais de",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reply := s.sendMedia(customer.WAJID, tc.media)
			if !strings.Contains(reply, tc.want) {
				t.Fatalf("resposta = %q, quer conter %q", reply, tc.want)
			}
		})
	}

	if entries, err := os.ReadDir(s.cfg.Bot.ReceiptsDir); err == nil && len(entries) > 0 {
		t.Fatalf("comprovantes inválidos deixaram arquivos: %v", entries)
	}
	if _, err := s.st.PaymentByOrder(context.Background(), order.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("comprovantes inválidos criaram pagamento: %v", err)
	}
	if view := s.order(order.ID); view.Order.Status != domain.StatusAwaitingPayment {
		t.Fatalf("status após rejeições = %s", view.Order.Status)
	}
	if s.itemStock(s.item.ID) != 4 {
		t.Fatalf("estoque alterado por comprovante inválido: %d", s.itemStock(s.item.ID))
	}
}

func TestT6ReceiptDownloadRequiresAuthentication(t *testing.T) {
	s := newStack(t, stackOptions{})
	customer := s.newCustomer("")
	order := s.prepareOrder(customer, s.item, 1)
	payload := jpegPayload("comprovante-download")
	s.sendMedia(customer.WAJID, &messenger.Media{
		Kind: "image", MIME: "image/jpeg", FileName: "recibo.jpg",
		Size: int64(len(payload)), Data: payload,
	})
	payment, err := s.st.PaymentByOrder(context.Background(), order.ID)
	if err != nil {
		t.Fatalf("PaymentByOrder: %v", err)
	}
	path := "/api/payments/" + itoaForTest(payment.ID) + "/receipt"

	resp, err := http.Get(s.http.URL + path)
	if err != nil {
		t.Fatalf("GET sem sessão: %v", err)
	}
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, `"code":"unauthenticated"`) {
		t.Fatalf("download sem sessão = %d %s", resp.StatusCode, body)
	}
	if strings.Contains(body, string(payload[:4])) {
		t.Fatal("resposta não autenticada vazou bytes do comprovante")
	}

	admin := s.login("admin@test.local", testPassword)
	status, headers, data := admin.request(http.MethodGet, path, nil, "", "", "")
	if status != http.StatusOK {
		t.Fatalf("download autenticado = %d %s", status, data)
	}
	if !bytes.Equal(data, payload) {
		t.Fatalf("bytes do comprovante divergem (%d != %d)", len(data), len(payload))
	}
	if ct := headers.Get("Content-Type"); !strings.HasPrefix(ct, "image/jpeg") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cd := headers.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	if csp := headers.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
		t.Fatalf("CSP do comprovante = %q", csp)
	}
	if cc := headers.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("Cache-Control do comprovante = %q", cc)
	}

	// ID inexistente não revela existência de arquivo nem conteúdo.
	status, _, data = admin.request(http.MethodGet, "/api/payments/999999/receipt", nil, "", "", "")
	if status != http.StatusNotFound || !strings.Contains(string(data), `"code":"not_found"`) {
		t.Fatalf("comprovante inexistente = %d %s", status, data)
	}
}
