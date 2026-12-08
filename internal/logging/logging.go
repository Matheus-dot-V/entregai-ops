// Package logging cria loggers slog com mascaramento de dados sensíveis.
//
// Telefones e JIDs são mascarados tanto por nome de atributo (phone, jid,
// msisdn etc.) quanto por padrão textual de JID do WhatsApp em qualquer
// atributo string. O texto da mensagem do log não é alterado; por isso, o
// código das próximas fases nunca deve registrar o conteúdo bruto de mensagens
// ou números completos.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"
)

// Options controla a construção do logger.
type Options struct {
	Level     slog.Level
	Format    string // "text" (padrão) ou "json"
	Writer    io.Writer
	AddSource bool
}

// New devolve um *slog.Logger configurado. O chamador é dono do Writer.
func New(opts Options) (*slog.Logger, error) {
	w := opts.Writer
	if w == nil {
		w = os.Stdout
	}
	handlerOpts := &slog.HandlerOptions{
		Level:       opts.Level,
		AddSource:   opts.AddSource,
		ReplaceAttr: redactAttr,
	}

	var handler slog.Handler
	switch strings.ToLower(strings.TrimSpace(opts.Format)) {
	case "", "text":
		handler = slog.NewTextHandler(w, handlerOpts)
	case "json":
		handler = slog.NewJSONHandler(w, handlerOpts)
	default:
		return nil, fmt.Errorf("logging: formato inválido %q (use text ou json)", opts.Format)
	}
	return slog.New(handler), nil
}

// MaskPhone mascara um telefone preservando o início e o fim para correlação
// mínima em logs. Ex.: "5511912345678" -> "55*********78".
func MaskPhone(s string) string {
	var digits strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	if d == "" {
		return "***"
	}
	if len(d) < 7 {
		return strings.Repeat("*", len(d))
	}
	return d[:2] + strings.Repeat("*", len(d)-4) + d[len(d)-2:]
}

// MaskJID mascara a parte local de um JID e preserva o domínio.
// Ex.: "5511912345678@s.whatsapp.net" -> "55*********78@s.whatsapp.net".
func MaskJID(jid string) string {
	at := strings.LastIndexByte(jid, '@')
	if at < 0 {
		return MaskPhone(jid)
	}
	local, domain := jid[:at], jid[at:]
	if local == "" {
		return "***" + domain
	}
	return MaskPhone(local) + domain
}

var jidPattern = regexp.MustCompile(`(?i)\b[0-9][0-9-]*(?::[0-9]+)?@(?:s\.whatsapp\.net|c\.us|g\.us)\b`)

func redactAttr(_ []string, a slog.Attr) slog.Attr {
	if a.Value.Kind() != slog.KindString {
		return a
	}
	value := a.Value.String()
	if sensitiveKey(a.Key) {
		if strings.Contains(value, "@") {
			value = MaskJID(value)
		} else {
			value = MaskPhone(value)
		}
	} else {
		value = jidPattern.ReplaceAllStringFunc(value, MaskJID)
	}
	a.Value = slog.StringValue(value)
	return a
}

func sensitiveKey(key string) bool {
	k := strings.ToLower(key)
	for _, term := range []string{
		"phone", "telefone", "celular", "jid", "msisdn", "whatsapp", "remote_jid",
	} {
		if strings.Contains(k, term) {
			return true
		}
	}
	return false
}
