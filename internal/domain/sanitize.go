package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// CleanText remove caracteres de controle, marcas de direção (bidi),
// zero-width e separadores Unicode. Preserva quebras de linha simples.
// O texto continua sendo texto bruto: não é HTML e nunca deve ser interpretado
// como marcação pelo front (use textContent).
func CleanText(s string, maxRunes int) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")

	var b strings.Builder
	b.Grow(len(s))
	lastSpace := false
	for _, r := range s {
		if r == '\n' {
			b.WriteRune('\n')
			lastSpace = false
			continue
		}
		if r == '\t' {
			r = ' '
		}
		// Espaços Unicode (NBSP, narrow no-break, ideográficos) viram espaço
		// ASCII para não esconder valores de preço de validadores e regexes.
		if r != ' ' && unicode.In(r, unicode.Zs) {
			r = ' '
		}
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			continue
		}
		// Substitui caracteres de compatibilidade fullwidth por equivalentes
		// ASCII quando possível, reduzindo homóglifos triviais.
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if r == ' ' {
			if lastSpace {
				continue
			}
			lastSpace = true
		} else {
			lastSpace = false
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if maxRunes > 0 && utf8.RuneCountInString(out) > maxRunes {
		out = truncateRunes(out, maxRunes)
	}
	return out
}

// CleanLine é CleanText para campos de uma linha.
func CleanLine(s string, maxRunes int) string {
	out := CleanText(s, maxRunes)
	out = strings.ReplaceAll(out, "\n", " ")
	return strings.Join(strings.Fields(out), " ")
}

func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
}

// Digits devolve apenas os dígitos de uma string.
func Digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// MaskPhone mascara um telefone preservando DDD e os quatro últimos dígitos.
func MaskPhone(phone string) string {
	d := Digits(phone)
	if len(d) < 8 {
		if len(d) <= 2 {
			return "***"
		}
		return "***" + d[len(d)-2:]
	}
	if len(d) >= 12 && strings.HasPrefix(d, "55") {
		d = d[2:]
	}
	if len(d) == 11 {
		return "(" + d[:2] + ") " + d[2:3] + "****-" + d[7:]
	}
	return "(" + d[:2] + ") ****-" + d[len(d)-4:]
}

// MaskJID mascara a parte telefônica de um JID do WhatsApp.
func MaskJID(jid string) string {
	user, server, ok := strings.Cut(jid, "@")
	if !ok {
		return MaskPhone(jid)
	}
	return MaskPhone(user) + "@" + server
}

// EnsureVisible remove caracteres invisíveis de um valor antes de exibir.
func EnsureVisible(s string) string { return CleanText(s, 0) }
