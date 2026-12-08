package orchestrator

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"deliverybot/internal/config"
)

func TestReceiptFormatAcceptsOnlyImagesAndPDF(t *testing.T) {
	cases := []struct {
		name     string
		declared string
		data     []byte
		ok       bool
		mime     string
	}{
		{"jpeg", "image/jpeg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'}, true, "image/jpeg"},
		{"png", "image/png", []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}, true, "image/png"},
		{"pdf", "application/pdf", []byte("%PDF-1.7\n..."), true, "application/pdf"},
		{"gif proibido", "image/gif", []byte("GIF89a......"), false, ""},
		{"html proibido", "text/html", []byte("<!doctype html><script>alert(1)</script>"), false, ""},
		{"heic por declaracao", "image/heic", []byte{0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07}, true, "image/heic"},
		{"declaracao mentirosa", "application/pdf", []byte{0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07}, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mime, ext, ok := receiptFormat(c.declared, c.data)
			if ok != c.ok {
				t.Fatalf("ok = %v, quer %v (mime=%q ext=%q)", ok, c.ok, mime, ext)
			}
			if c.ok && mime != c.mime {
				t.Fatalf("mime = %q, quer %q", mime, c.mime)
			}
			if c.ok && ext == "" {
				t.Fatal("extensao vazia")
			}
			if !c.ok && (mime != "" || ext != "") {
				t.Fatalf("rejeitado devolveu mime/ext: %q %q", mime, ext)
			}
		})
	}
}

func TestStoreReceiptFileIsAtomicAndRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	s := &Service{cfg: config.Config{Bot: config.BotConfig{ReceiptsDir: dir}}}
	data := []byte("comprovante")
	name := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.jpg"
	if err := s.storeReceiptFile(name, data); err != nil {
		t.Fatalf("primeira gravacao: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("conteudo gravado = %q, %v", got, err)
	}
	// Regravar o mesmo conteudo nao falha e nao duplica.
	if err := s.storeReceiptFile(name, data); err != nil {
		t.Fatalf("regravacao idempotente: %v", err)
	}
	for _, bad := range []string{"", "../escapou.jpg", `..\escapou.jpg`, "sub/dir.jpg", ".", ".."} {
		if err := s.storeReceiptFile(bad, data); err == nil {
			t.Fatalf("nome perigoso aceito: %q", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escapou.jpg")); !os.IsNotExist(err) {
		t.Fatalf("arquivo escapou do diretorio: %v", err)
	}
}
