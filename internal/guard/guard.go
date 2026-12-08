// Package guard valida a saída de texto do modelo antes de enviá-la ao
// cliente. A IA pode conversar, mas não pode inventar preços, chaves PIX,
// links, telefones ou e-mails: qualquer valor monetário precisa estar na
// allowlist calculada pelo código a partir do banco.
package guard

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"deliverybot/internal/domain"
	"deliverybot/internal/text"
)

// Policy descreve o que a resposta pode conter.
type Policy struct {
	MaxChars          int
	AllowedMoneyCents map[int64]bool
	AllowedValues     map[string]bool // URLs, e-mails, telefones e chaves permitidos
	Canary            string
	StoreName         string
}

// ViolationError lista todas as violações encontradas.
type ViolationError struct {
	Violations []string
}

func (e *ViolationError) Error() string {
	return "saída bloqueada: " + strings.Join(e.Violations, "; ")
}

// Check limpa e valida o texto. Devolve o texto limpo ou um erro.
func Check(raw string, p Policy) (string, error) {
	max := p.MaxChars
	if max <= 0 {
		max = 1200
	}
	out := domain.CleanText(raw, max+1)
	if out == "" {
		return "", &ViolationError{Violations: []string{"resposta vazia"}}
	}
	if utf8.RuneCountInString(out) > max {
		return "", &ViolationError{Violations: []string{fmt.Sprintf("resposta acima de %d caracteres", max)}}
	}
	var violations []string
	if p.Canary != "" && strings.Contains(strings.ToLower(out), strings.ToLower(p.Canary)) {
		violations = append(violations, "vazamento de instrução interna")
	}
	if strings.Contains(out, "R$") {
		values := text.ExtractMoney(out)
		if len(values) == 0 {
			violations = append(violations, "valor monetário ilegível")
		}
	}
	for _, v := range text.ExtractMoney(out) {
		if !p.AllowedMoneyCents[v] {
			violations = append(violations, fmt.Sprintf("valor não autorizado: %s", domain.FormatBRL(v)))
		}
	}
	allowed := func(v string) bool {
		if p.AllowedValues == nil {
			return false
		}
		if p.AllowedValues[v] {
			return true
		}
		return p.AllowedValues[strings.ToLower(v)]
	}
	for _, u := range text.ExtractURLs(out) {
		if !allowed(u) {
			violations = append(violations, "link não autorizado")
		}
	}
	for _, e := range text.ExtractEmails(out) {
		if !allowed(e) {
			violations = append(violations, "e-mail não autorizado")
		}
	}
	for _, ph := range text.ExtractPhones(out) {
		if !allowed(ph) && !allowed(domain.Digits(ph)) {
			violations = append(violations, "telefone não autorizado")
		}
	}
	for _, v := range text.ExtractPIXLike(out) {
		if allowed(v) || allowed(strings.ToLower(v)) {
			continue
		}
		// Sequências longas (chave aleatória, UUID, base64) não podem vir da IA.
		if len(v) >= 20 {
			violations = append(violations, "chave ou identificador não autorizado")
			break
		}
	}
	if len(violations) > 0 {
		return "", &ViolationError{Violations: dedupe(violations)}
	}
	return out, nil
}

// IsViolation informa se o erro veio do guard.
func IsViolation(err error) bool {
	var v *ViolationError
	return errors.As(err, &v)
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
