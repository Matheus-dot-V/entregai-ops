package orchestrator

import (
	"regexp"
	"strconv"
	"strings"
)

func hasPhrase(norm string, phrases ...string) bool {
	padded := " " + norm + " "
	for _, p := range phrases {
		if strings.Contains(padded, " "+p+" ") {
			return true
		}
	}
	return false
}

func isMenuRequest(norm string) bool {
	return hasPhrase(norm, "cardapio", "menu", "opcoes", "o que tem", "o que voces tem", "produtos", "ver itens")
}

func isCartRequest(norm string) bool {
	return hasPhrase(norm, "carrinho", "meu carrinho", "ver carrinho", "resumo", "meu pedido") && !hasPhrase(norm, "status", "acompanhar")
}

func isStatusRequest(norm string) bool {
	return hasPhrase(norm, "status", "acompanhar", "onde esta", "meu pedido", "pedido atual", "andamento", "rastrear")
}

func isCheckoutRequest(norm string) bool {
	return hasPhrase(norm, "fechar pedido", "fechar o pedido", "finalizar", "finalizar pedido", "fazer pedido",
		"quero pagar", "como pago", "como pagar", "forma de pagamento", "pix", "pagar", "concluir pedido")
}

func isHumanRequest(norm string) bool {
	return hasPhrase(norm, "atendente", "humano", "pessoa", "falar com alguem", "falar com uma pessoa",
		"atendimento humano", "suporte", "dono", "responsavel")
}

func isCancelRequest(norm string) bool {
	return hasPhrase(norm, "cancelar", "cancela", "cancelamento", "desistir", "nao quero mais", "desisti")
}

func isConfirmation(norm string) bool {
	switch norm {
	case "confirmo", "confirmar", "confirma", "pode confirmar", "sim confirmo", "sim pode confirmar",
		"tenho certeza", "pode fechar", "esta certo", "tudo certo", "confirmo sim":
		return true
	}
	return strings.HasPrefix(norm, "confirmo ") || strings.HasPrefix(norm, "sim confirmo ")
}

var cepPattern = regexp.MustCompile(`\b\d{5}-?\d{3}\b`)

var locCoordPattern = regexp.MustCompile(`\[loc:(-?\d+(?:\.\d+)?),(-?\d+(?:\.\d+)?)\]`)

var streetWords = []string{"rua", "avenida", "av", "travessa", "alameda", "estrada", "rodovia", "praca", "beco", "viela"}

func isAddressMessage(norm, raw string) bool {
	if locCoordPattern.MatchString(raw) {
		return true
	}
	if hasPhrase(norm, "endereco", "meu endereco", "endereco de entrega", "entregar em", "entrega em") {
		return true
	}
	if cepPattern.MatchString(raw) {
		return true
	}
	return hasPhrase(norm, streetWords...) && regexp.MustCompile(`\b\d{1,6}\b`).MatchString(norm)
}

func parseLocationCoords(raw string) (lat, lng float64, ok bool) {
	m := locCoordPattern.FindStringSubmatch(raw)
	if len(m) != 3 {
		return 0, 0, false
	}
	la, err1 := strconv.ParseFloat(m[1], 64)
	ln, err2 := strconv.ParseFloat(m[2], 64)
	if err1 != nil || err2 != nil || la < -90 || la > 90 || ln < -180 || ln > 180 {
		return 0, 0, false
	}
	return la, ln, true
}

func parseAddressText(raw string) (string, string) {
	out := locCoordPattern.ReplaceAllString(raw, " ")
	out = domainCleanAddress(out)
	cep := ""
	if m := cepPattern.FindString(out); m != "" {
		cep = strings.NewReplacer("-", "", " ", "").Replace(m)
	}
	norm := strings.ToLower(domainCleanAddress(out))
	for _, prefix := range []string{
		"meu endereco e", "meu endereco", "endereco de entrega e", "endereco de entrega",
		"endereco e", "endereco", "entregar em", "entrega em",
	} {
		if strings.HasPrefix(norm, prefix) {
			rest := strings.TrimSpace(out[len(prefix):])
			rest = strings.TrimLeft(rest, ":,- ")
			if rest != "" {
				out = rest
			}
			break
		}
	}
	if i := strings.IndexAny(out, ":"); i >= 0 && i < 30 {
		left := strings.ToLower(out[:i])
		if strings.Contains(left, "endereco") || strings.Contains(left, "entrega") {
			out = strings.TrimSpace(out[i+1:])
		}
	}
	out = domainCleanAddress(out)
	if len([]rune(out)) > 300 {
		out = string([]rune(out)[:300])
	}
	return out, cep
}

func domainCleanAddress(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimSpace(s)
}

func containsAny(norm string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(norm, sub) {
			return true
		}
	}
	return false
}

func stripWords(norm string, words ...string) string {
	drop := map[string]bool{}
	for _, w := range words {
		drop[w] = true
	}
	var out []string
	for _, f := range strings.Fields(norm) {
		if !drop[f] {
			out = append(out, f)
		}
	}
	return strings.Join(out, " ")
}
