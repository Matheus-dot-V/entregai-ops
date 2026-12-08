package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestMaskPhone(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"5511912345678", "55*********78"},
		{"+55 (11) 91234-5678", "55*********78"},
		{"11912345678", "11*******78"},
		{"1234567", "12***67"},
		{"123456", "******"},
		{"", "***"},
		{"abc", "***"},
	}
	for _, tc := range cases {
		if got := MaskPhone(tc.in); got != tc.want {
			t.Errorf("MaskPhone(%q) = %q, quer %q", tc.in, got, tc.want)
		}
	}
}

func TestMaskJID(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"5511912345678@s.whatsapp.net", "55*********78@s.whatsapp.net"},
		{"5511912345678:12@s.whatsapp.net", "55***********12@s.whatsapp.net"},
		{"120363029876543210@g.us", "12**************10@g.us"},
		{"@s.whatsapp.net", "***@s.whatsapp.net"},
		{"sem-arroba", "***"},
	}
	for _, tc := range cases {
		if got := MaskJID(tc.in); got != tc.want {
			t.Errorf("MaskJID(%q) = %q, quer %q", tc.in, got, tc.want)
		}
	}
}

func TestJSONLoggerRedactsSensitiveAttributes(t *testing.T) {
	var buf bytes.Buffer
	logger, err := New(Options{Level: slog.LevelDebug, Format: "json", Writer: &buf})
	if err != nil {
		t.Fatal(err)
	}

	logger.Info("teste",
		"phone", "+55 (11) 91234-5678",
		"jid", "5511912345678@s.whatsapp.net",
		slog.Group("cliente", "celular", "11912345678"),
		"nota", "contato 5511912345678@s.whatsapp.net",
		"seguro", "texto normal",
	)

	out := buf.String()
	for _, leaked := range []string{
		"5511912345678",
		"11) 91234-5678",
		"11912345678",
	} {
		if strings.Contains(out, leaked) {
			t.Fatalf("log vazou %q:\n%s", leaked, out)
		}
	}
	for _, expected := range []string{
		"55*********78",
		"55*********78@s.whatsapp.net",
		"11*******78",
		"texto normal",
	} {
		if !strings.Contains(out, expected) {
			t.Errorf("log não contém %q:\n%s", expected, out)
		}
	}

	var decoded map[string]any
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("JSON inválido: %v\n%s", err, out)
	}
	if decoded["msg"] != "teste" {
		t.Errorf("msg = %v", decoded["msg"])
	}
}

func TestTextLoggerAndLevel(t *testing.T) {
	var buf bytes.Buffer
	logger, err := New(Options{Level: slog.LevelInfo, Format: "text", Writer: &buf})
	if err != nil {
		t.Fatal(err)
	}
	logger.Debug("não deve aparecer")
	logger.Info("aparece", "phone", "5511912345678")
	out := buf.String()
	if strings.Contains(out, "não deve aparecer") {
		t.Errorf("debug não filtrado:\n%s", out)
	}
	if !strings.Contains(out, "aparece") || !strings.Contains(out, "55*********78") {
		t.Errorf("log info incorreto:\n%s", out)
	}
}

func TestInvalidFormat(t *testing.T) {
	if _, err := New(Options{Format: "xml"}); err == nil {
		t.Fatal("esperava erro para formato inválido")
	}
}
