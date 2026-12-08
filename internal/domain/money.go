package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// MaxMoneyCents é o teto de um valor monetário individual aceito pela
// aplicação (R$ 10.000.000,00). O limite evita overflow em somas e rejeita
// valores absurdos vindos de configuração ou da API.
const MaxMoneyCents int64 = 1_000_000_000

// ValidMoney informa se o valor em centavos está na faixa aceita.
func ValidMoney(cents int64) bool { return cents >= 0 && cents <= MaxMoneyCents }

// FormatBRL formata centavos como "R$ 1.234,56". Negativos recebem sinal.
func FormatBRL(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	whole := cents / 100
	frac := cents % 100
	digits := strconv.FormatInt(whole, 10)

	var b strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	out := fmt.Sprintf("R$ %s,%02d", b.String(), frac)
	if neg {
		return "-" + out
	}
	return out
}

// BRLFields é embutido nos DTOs JSON para expor centavos e texto em reais.
type BRLFields struct {
	Cents int64  `json:"-"`
	BRL   string `json:"-"`
}

// Money devolve o par {*_cents, *_brl} para um campo.
func Money(cents int64) (int64, string) { return cents, FormatBRL(cents) }

// Percent devolve um percentual inteiro 0-100.
func Percent(part, total int64) int {
	if total <= 0 {
		return 0
	}
	p := part * 100 / total
	if p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return int(p)
}
