package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// WeekdayKeys mapeia time.Weekday para a chave usada no JSON de horários.
var WeekdayKeys = [...]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// DefaultHours devolve um horário inicial razoável (todos os dias 18:00-23:30).
func DefaultHours() Hours {
	h := Hours{}
	for _, k := range WeekdayKeys {
		h[k] = DayHours{Enabled: true, Open: "18:00", Close: "23:30"}
	}
	return h
}

// DefaultMessages são as mensagens padrão do bot.
func DefaultMessages() map[string]string {
	return map[string]string{
		"greeting":         "Olá! Sou o atendente virtual da {loja}. Posso mostrar o cardápio, montar seu pedido e calcular a entrega. O que você deseja?",
		"closed":           "A loja está fechada no momento. Você pode ver o cardápio, mas não consigo fechar pedidos agora.",
		"payment_pending":  "Recebi seu comprovante! Ele será analisado por uma pessoa da loja. Assim que for confirmado, avisaremos por aqui.",
		"fallback":         "Desculpe, não entendi. Posso mostrar o cardápio, montar seu pedido, calcular a entrega e registrar o pagamento.",
		"human_handoff":    "Tudo bem, chamei uma pessoa da loja para continuar o atendimento por aqui.",
		"receipt_missing":  "Para analisar o pagamento, envie a foto ou o PDF do comprovante PIX por aqui.",
		"order_expired":    "Seu pedido expirou porque o pagamento não foi enviado a tempo. Se ainda quiser, posso montar outro pedido.",
		"rate_limited":     "Você enviou muitas mensagens em pouco tempo. Aguarde alguns instantes e tente novamente.",
		"blocked":          "Não consigo continuar este atendimento.",
		"budget_exhausted": "O atendimento automático está temporariamente indisponível. Tente novamente mais tarde ou fale com a loja.",
	}
}

// ValidateHours valida as chaves e os horários. Exige ao menos um dia ativo.
func ValidateHours(h Hours) error {
	if len(h) == 0 {
		return Invalid("hours", "informe ao menos um dia de funcionamento")
	}
	active := 0
	for key, day := range h {
		if !validWeekdayKey(key) {
			return Invalid("hours", fmt.Sprintf("dia inválido: %q", key))
		}
		if !day.Enabled {
			continue
		}
		active++
		if day.Open == "" || day.Close == "" {
			return Invalid("hours."+key, "horário de abertura e fechamento são obrigatórios")
		}
		if _, _, err := parseHHMM(day.Open); err != nil {
			return Invalid("hours."+key+".open", err.Error())
		}
		if _, _, err := parseHHMM(day.Close); err != nil {
			return Invalid("hours."+key+".close", err.Error())
		}
		if day.Open == day.Close {
			return Invalid("hours."+key, "abertura e fechamento não podem ser iguais")
		}
	}
	if active == 0 {
		return Invalid("hours", "ao menos um dia deve estar ativo")
	}
	return nil
}

func validWeekdayKey(k string) bool {
	for _, v := range WeekdayKeys {
		if k == v {
			return true
		}
	}
	return false
}

func parseHHMM(s string) (hour, minute int, err error) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("use o formato HH:MM")
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return 0, 0, fmt.Errorf("hora inválida")
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("minuto inválido")
	}
	return h, m, nil
}

// IsStoreOpen calcula se a loja está aberta agora. Devolve o motivo quando
// fechada. now deve estar no fuso da loja (loc).
func IsStoreOpen(settings StoreSettings, now time.Time, loc *time.Location) (bool, string) {
	switch settings.OpenOverride {
	case OpenAlways:
		return true, ""
	case OpenClosed:
		return false, "a loja foi fechada pelo operador"
	}
	if loc == nil {
		loc = time.UTC
	}
	local := now.In(loc)

	// Verifica o intervalo de hoje e o intervalo de ontem (que pode atravessar
	// a meia-noite).
	for offset := 0; offset >= -1; offset-- {
		day := local.AddDate(0, 0, offset)
		key := WeekdayKeys[int(day.Weekday())]
		dh, ok := settings.Hours[key]
		if !ok || !dh.Enabled {
			continue
		}
		openH, openM, err1 := parseHHMM(dh.Open)
		closeH, closeM, err2 := parseHHMM(dh.Close)
		if err1 != nil || err2 != nil {
			continue
		}
		start := time.Date(day.Year(), day.Month(), day.Day(), openH, openM, 0, 0, loc)
		end := time.Date(day.Year(), day.Month(), day.Day(), closeH, closeM, 0, 0, loc)
		if !end.After(start) {
			end = end.Add(24 * time.Hour)
		}
		if !local.Before(start) && local.Before(end) {
			return true, ""
		}
	}
	return false, "fora do horário de funcionamento"
}

// NextOpening devolve o próximo instante de abertura a partir de now.
func NextOpening(settings StoreSettings, now time.Time, loc *time.Location) (time.Time, bool) {
	if settings.OpenOverride == OpenAlways {
		return now, true
	}
	if settings.OpenOverride == OpenClosed {
		return time.Time{}, false
	}
	if loc == nil {
		loc = time.UTC
	}
	local := now.In(loc)
	for offset := 0; offset <= 7; offset++ {
		day := local.AddDate(0, 0, offset)
		key := WeekdayKeys[int(day.Weekday())]
		dh, ok := settings.Hours[key]
		if !ok || !dh.Enabled {
			continue
		}
		h, m, err := parseHHMM(dh.Open)
		if err != nil {
			continue
		}
		start := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc)
		if start.After(local) {
			return start, true
		}
	}
	return time.Time{}, false
}

// ValidateMessages valida limites das mensagens configuráveis.
func ValidateMessages(msgs map[string]string) error {
	allowed := map[string]bool{
		"greeting": true, "closed": true, "payment_pending": true, "fallback": true,
		"human_handoff": true, "receipt_missing": true, "order_expired": true,
		"rate_limited": true, "blocked": true, "budget_exhausted": true,
	}
	for k, v := range msgs {
		if !allowed[k] {
			return Invalid("messages."+k, "mensagem desconhecida")
		}
		if len([]rune(v)) > 1000 {
			return Invalid("messages."+k, "mensagem muito longa (máximo 1000 caracteres)")
		}
	}
	return nil
}
