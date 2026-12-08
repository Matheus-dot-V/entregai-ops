package domain

import "time"

// allowedTransitions é a única fonte de verdade das transições de pedido.
var allowedTransitions = map[OrderStatus]map[OrderStatus]bool{
	StatusAwaitingPayment: {StatusPaymentReview: true, StatusCancelled: true, StatusExpired: true},
	StatusPaymentReview:   {StatusPaidConfirmed: true, StatusAwaitingPayment: true, StatusCancelled: true, StatusExpired: true},
	StatusPaidConfirmed:   {StatusPreparing: true, StatusCancelled: true},
	StatusPreparing:       {StatusOutForDelivery: true, StatusCancelled: true},
	StatusOutForDelivery:  {StatusDelivered: true, StatusCancelled: true},
	StatusDelivered:       {},
	StatusCancelled:       {},
	StatusExpired:         {},
}

// CanTransition informa se from -> to é permitido.
func CanTransition(from, to OrderStatus) bool {
	if from == to {
		return true // idempotente
	}
	return allowedTransitions[from][to]
}

// IsTerminal informa se o pedido não muda mais de estado.
func IsTerminal(s OrderStatus) bool {
	return s == StatusDelivered || s == StatusCancelled || s == StatusExpired
}

// IsOpenStatus informa se o pedido ainda consome reservas/estoque.
func IsOpenStatus(s OrderStatus) bool {
	return s != StatusDelivered && s != StatusCancelled && s != StatusExpired
}

// AdminStatusTarget informa se um status pode ser definido diretamente pelo
// painel. paid_confirmed NUNCA entra aqui: só a aprovação de pagamento o faz.
func AdminStatusTarget(s OrderStatus) bool {
	switch s {
	case StatusPreparing, StatusOutForDelivery, StatusDelivered, StatusCancelled:
		return true
	}
	return false
}

// CustomerMayCancel informa se o cliente pode cancelar sozinho.
func CustomerMayCancel(s OrderStatus) bool { return s == StatusAwaitingPayment }

// RestockOnCancel informa se o cancelamento devolve estoque.
func RestockOnCancel(s OrderStatus) bool {
	switch s {
	case StatusAwaitingPayment, StatusPaymentReview, StatusPaidConfirmed, StatusPreparing:
		return true
	}
	return false
}

// OrderStatusLabel devolve o rótulo pt-BR para exibição.
func OrderStatusLabel(s OrderStatus) string {
	switch s {
	case StatusAwaitingPayment:
		return "Aguardando pagamento"
	case StatusPaymentReview:
		return "Comprovante em análise"
	case StatusPaidConfirmed:
		return "Pagamento confirmado"
	case StatusPreparing:
		return "Em preparo"
	case StatusOutForDelivery:
		return "Saiu para entrega"
	case StatusDelivered:
		return "Entregue"
	case StatusCancelled:
		return "Cancelado"
	case StatusExpired:
		return "Expirado"
	default:
		return string(s)
	}
}

// PaymentStatusLabel devolve o rótulo pt-BR do pagamento.
func PaymentStatusLabel(s PaymentStatus) string {
	switch s {
	case PaymentPending:
		return "Pendente"
	case PaymentApproved:
		return "Aprovado"
	case PaymentRejected:
		return "Recusado"
	default:
		return string(s)
	}
}

// ActiveReservation informa se a reserva ainda conta para o estoque.
func ActiveReservation(status string) bool { return status == "held" || status == "confirmed" }

// ExpireCutoff calcula o instante em que um pedido aguardando pagamento deve
// expirar. ttl é a duração da reserva.
func ExpireCutoff(now time.Time, ttl time.Duration) time.Time { return now.Add(ttl) }
