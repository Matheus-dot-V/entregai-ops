package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestOrderTransitions(t *testing.T) {
	allowed := [][2]OrderStatus{
		{StatusAwaitingPayment, StatusPaymentReview},
		{StatusAwaitingPayment, StatusCancelled},
		{StatusAwaitingPayment, StatusExpired},
		{StatusPaymentReview, StatusPaidConfirmed},
		{StatusPaymentReview, StatusAwaitingPayment},
		{StatusPaidConfirmed, StatusPreparing},
		{StatusPreparing, StatusOutForDelivery},
		{StatusOutForDelivery, StatusDelivered},
		{StatusPreparing, StatusCancelled},
	}
	for _, pair := range allowed {
		if !CanTransition(pair[0], pair[1]) {
			t.Errorf("transicao %s -> %s deveria ser permitida", pair[0], pair[1])
		}
	}
	denied := [][2]OrderStatus{
		{StatusAwaitingPayment, StatusPaidConfirmed},
		{StatusAwaitingPayment, StatusPreparing},
		{StatusPaymentReview, StatusPreparing},
		{StatusDelivered, StatusCancelled},
		{StatusCancelled, StatusAwaitingPayment},
		{StatusExpired, StatusPaidConfirmed},
		{StatusOutForDelivery, StatusPreparing},
	}
	for _, pair := range denied {
		if CanTransition(pair[0], pair[1]) {
			t.Errorf("transicao %s -> %s deveria ser negada", pair[0], pair[1])
		}
	}
	// Idempotencia: repetir o mesmo estado nunca e um erro de transicao.
	for _, st := range []OrderStatus{StatusAwaitingPayment, StatusDelivered, StatusCancelled} {
		if !CanTransition(st, st) {
			t.Errorf("transicao idempotente %s -> %s negada", st, st)
		}
	}
}

func TestPaidConfirmedIsNotAnAdminTarget(t *testing.T) {
	if AdminStatusTarget(StatusPaidConfirmed) {
		t.Fatal("paid_confirmed nao pode ser alvo direto do painel")
	}
	for _, st := range []OrderStatus{StatusPreparing, StatusOutForDelivery, StatusDelivered, StatusCancelled} {
		if !AdminStatusTarget(st) {
			t.Errorf("painel deveria poder definir %s", st)
		}
	}
	for _, st := range []OrderStatus{StatusAwaitingPayment, StatusPaymentReview, StatusExpired} {
		if AdminStatusTarget(st) {
			t.Errorf("painel nao deveria poder definir %s", st)
		}
	}
}

func TestTerminalAndOpenStatus(t *testing.T) {
	for _, st := range []OrderStatus{StatusDelivered, StatusCancelled, StatusExpired} {
		if !IsTerminal(st) {
			t.Errorf("%s deveria ser terminal", st)
		}
		if IsOpenStatus(st) {
			t.Errorf("%s nao deveria ser aberto", st)
		}
	}
	for _, st := range []OrderStatus{StatusAwaitingPayment, StatusPaymentReview, StatusPaidConfirmed, StatusPreparing, StatusOutForDelivery} {
		if IsTerminal(st) {
			t.Errorf("%s nao deveria ser terminal", st)
		}
		if !IsOpenStatus(st) {
			t.Errorf("%s deveria ser aberto", st)
		}
	}
}

func TestCustomerCancelAndRestock(t *testing.T) {
	if !CustomerMayCancel(StatusAwaitingPayment) {
		t.Fatal("cliente deveria poder cancelar aguardando pagamento")
	}
	for _, st := range []OrderStatus{StatusPaymentReview, StatusPaidConfirmed, StatusPreparing, StatusDelivered} {
		if CustomerMayCancel(st) {
			t.Errorf("cliente nao deveria cancelar %s", st)
		}
	}
	for _, st := range []OrderStatus{StatusAwaitingPayment, StatusPaymentReview, StatusPaidConfirmed, StatusPreparing} {
		if !RestockOnCancel(st) {
			t.Errorf("cancelar %s deveria devolver estoque", st)
		}
	}
	for _, st := range []OrderStatus{StatusOutForDelivery, StatusDelivered, StatusCancelled, StatusExpired} {
		if RestockOnCancel(st) {
			t.Errorf("cancelar %s nao deveria devolver estoque", st)
		}
	}
}

func TestLabels(t *testing.T) {
	if got := OrderStatusLabel(StatusAwaitingPayment); got != "Aguardando pagamento" {
		t.Errorf("rotulo = %q", got)
	}
	if got := PaymentStatusLabel(PaymentApproved); got != "Aprovado" {
		t.Errorf("rotulo = %q", got)
	}
	if got := OrderStatusLabel(OrderStatus("desconhecido")); got != "desconhecido" {
		t.Errorf("rotulo desconhecido = %q", got)
	}
}

func TestFormatBRL(t *testing.T) {
	cases := map[int64]string{
		0:          "R$ 0,00",
		5:          "R$ 0,05",
		99:         "R$ 0,99",
		100:        "R$ 1,00",
		123456:     "R$ 1.234,56",
		100000000:  "R$ 1.000.000,00",
		-123456:    "-R$ 1.234,56",
		9999999999: "R$ 99.999.999,99",
	}
	for cents, want := range cases {
		if got := FormatBRL(cents); got != want {
			t.Errorf("FormatBRL(%d) = %q, quer %q", cents, got, want)
		}
	}
	if cents, brl := Money(4590); cents != 4590 || brl != "R$ 45,90" {
		t.Errorf("Money = %d %q", cents, brl)
	}
}

func TestPercent(t *testing.T) {
	cases := []struct {
		part, total int64
		want        int
	}{
		{1, 3, 33},
		{0, 3, 0},
		{3, 3, 100},
		{5, 2, 100},
		{-1, 10, 0},
		{10, 0, 0},
	}
	for _, c := range cases {
		if got := Percent(c.part, c.total); got != c.want {
			t.Errorf("Percent(%d,%d) = %d, quer %d", c.part, c.total, got, c.want)
		}
	}
}

func TestCleanText(t *testing.T) {
	cases := []struct{ in, want string }{
		{"a\x00b\u200Bc", "abc"},
		{"  a   b  ", "a b"},
		{"linha1\r\nlinha2", "linha1\nlinha2"},
		{"a\tb", "a b"},
		{"\u2028texto\u2029", "texto"},
	}
	for _, c := range cases {
		if got := CleanText(c.in, 0); got != c.want {
			t.Errorf("CleanText(%q) = %q, quer %q", c.in, got, c.want)
		}
	}
	if got := CleanLine("a\nb", 0); got != "a b" {
		t.Errorf("CleanLine = %q", got)
	}
	long := strings.Repeat("é", 10)
	if got := CleanText(long, 4); got != "éééé" {
		t.Errorf("truncamento = %q", got)
	}
	if got := CleanText(long, 0); got != long {
		t.Errorf("sem limite alterou texto: %q", got)
	}
}

func TestDigitsAndMasks(t *testing.T) {
	if got := Digits("(11) 99999-9999"); got != "11999999999" {
		t.Errorf("Digits = %q", got)
	}
	if got := MaskPhone("+55 (11) 99999-9999"); got != "(11) 9****-9999" {
		t.Errorf("MaskPhone = %q", got)
	}
	if got := MaskPhone("123"); got != "***23" {
		t.Errorf("MaskPhone curto = %q", got)
	}
	if got := MaskJID("5511999999999@s.whatsapp.net"); got != "(11) 9****-9999@s.whatsapp.net" {
		t.Errorf("MaskJID = %q", got)
	}
	if got := MaskJID("sem arroba"); !strings.HasPrefix(got, "***") {
		t.Errorf("MaskJID invalido = %q", got)
	}
}

func TestValidateHours(t *testing.T) {
	if err := ValidateHours(DefaultHours()); err != nil {
		t.Fatalf("horario padrao invalido: %v", err)
	}
	empty := Hours{}
	var verr *ValidationError
	if err := ValidateHours(empty); !errors.As(err, &verr) || verr.Field != "hours" {
		t.Fatalf("horario vazio = %v", err)
	}
	bad := DefaultHours()
	bad["segunda"] = DayHours{Enabled: true, Open: "25:00", Close: "23:00"}
	if err := ValidateHours(bad); !errors.As(err, &verr) {
		t.Fatalf("hora invalida aceita: %v", err)
	}
	bad = DefaultHours()
	bad["segunda"] = DayHours{Enabled: true, Open: "10:00", Close: "10:00"}
	if err := ValidateHours(bad); err == nil {
		t.Fatal("abertura igual ao fechamento deveria falhar")
	}
	allOff := Hours{}
	for _, k := range WeekdayKeys {
		allOff[k] = DayHours{Enabled: false}
	}
	if err := ValidateHours(allOff); err == nil {
		t.Fatal("todos os dias desligados deveria falhar")
	}
}

func TestIsStoreOpen(t *testing.T) {
	loc := time.UTC
	settings := StoreSettings{OpenOverride: OpenAuto, Hours: DefaultHours()}
	// 2026-12-05 e sabado.
	saturday := time.Date(2026, 12, 5, 19, 0, 0, 0, loc)
	if open, reason := IsStoreOpen(settings, saturday, loc); !open {
		t.Fatalf("deveria estar aberta: %s", reason)
	}
	closed := time.Date(2026, 12, 5, 15, 0, 0, 0, loc)
	if open, reason := IsStoreOpen(settings, closed, loc); open || reason == "" {
		t.Fatalf("deveria estar fechada, aberta=%v motivo=%q", open, reason)
	}
	settings.OpenOverride = OpenAlways
	if open, _ := IsStoreOpen(settings, closed, loc); !open {
		t.Fatal("override open deveria abrir")
	}
	settings.OpenOverride = OpenClosed
	if open, _ := IsStoreOpen(settings, saturday, loc); open {
		t.Fatal("override closed deveria fechar")
	}
}

func TestNextOpening(t *testing.T) {
	loc := time.UTC
	settings := StoreSettings{OpenOverride: OpenAuto, Hours: DefaultHours()}
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, loc)
	next, ok := NextOpening(settings, now, loc)
	if !ok || !next.After(now) || next.Hour() != 18 {
		t.Fatalf("proxima abertura = %v ok=%v", next, ok)
	}
	settings.OpenOverride = OpenClosed
	if _, ok := NextOpening(settings, now, loc); ok {
		t.Fatal("loja fechada pelo operador nao tem proxima abertura")
	}
}

func TestValidateMessages(t *testing.T) {
	if err := ValidateMessages(DefaultMessages()); err != nil {
		t.Fatalf("mensagens padrao: %v", err)
	}
	if err := ValidateMessages(map[string]string{"desconhecida": "x"}); err == nil {
		t.Fatal("chave desconhecida aceita")
	}
	if err := ValidateMessages(map[string]string{"greeting": strings.Repeat("a", 1001)}); err == nil {
		t.Fatal("mensagem longa aceita")
	}
}

func TestRoleTierAndStatusValidity(t *testing.T) {
	if !RoleAdmin.Valid() || !RoleOperator.Valid() || Role("x").Valid() {
		t.Fatal("validacao de papel incorreta")
	}
	if !TierNew.Valid() || !TierKnown.Valid() || !TierTrusted.Valid() || Tier("x").Valid() {
		t.Fatal("validacao de tier incorreta")
	}
	if TierTrusted.Priority() >= TierKnown.Priority() || TierKnown.Priority() >= TierNew.Priority() {
		t.Fatal("prioridade de tier incorreta")
	}
	if !StatusAwaitingPayment.Valid() || OrderStatus("x").Valid() {
		t.Fatal("validacao de status incorreta")
	}
	if !PaymentPending.Valid() || PaymentStatus("x").Valid() {
		t.Fatal("validacao de pagamento incorreta")
	}
	if !ActiveReservation("held") || !ActiveReservation("confirmed") || ActiveReservation("released") {
		t.Fatal("reserva ativa incorreta")
	}
}

func TestLatLngToMeters(t *testing.T) {
	xm, ym := LatLngToMeters(-23.55052, -46.633308, -23.55052, -46.633308)
	if xm != 0 || ym != 0 {
		t.Fatalf("mesmo ponto = (%d,%d), quer (0,0)", xm, ym)
	}
	xm, ym = LatLngToMeters(-23.55052, -46.633308, -23.54147, -46.62350)
	if xm <= 900 || xm >= 1100 || ym <= 900 || ym >= 1100 {
		t.Fatalf("deslocamento ~1km = (%d,%d), fora da faixa esperada", xm, ym)
	}
}
