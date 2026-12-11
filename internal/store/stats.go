package store

import (
	"context"
	"fmt"
	"time"

	"deliverybot/internal/domain"
)

// DailyPoint é um valor agregado por dia (UTC, YYYY-MM-DD).
type DailyPoint struct {
	Day   string `json:"day"`
	Value int64  `json:"value"`
}

// DailyRevenue devolve receita confirmada por dia no intervalo.
func (s *Store) DailyRevenue(ctx context.Context, from, to time.Time) ([]DailyPoint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT substr(paid_confirmed_at, 1, 10) AS day, COALESCE(SUM(total_cents), 0)
		FROM orders
		WHERE paid_confirmed_at <> ''
		  AND paid_confirmed_at >= ? AND paid_confirmed_at <= ?
		  AND status IN ('paid_confirmed','preparing','out_for_delivery','delivered')
		GROUP BY day ORDER BY day`, ts(from), ts(to))
	if err != nil {
		return nil, fmt.Errorf("receita diária: %w", err)
	}
	defer rows.Close()
	return scanDailyPoints(rows)
}

// DailyOrders conta pedidos criados por dia no intervalo, opcionalmente por
// status. status vazio conta todos.
func (s *Store) DailyOrders(ctx context.Context, from, to time.Time, status string) ([]DailyPoint, error) {
	q := `
		SELECT substr(created_at, 1, 10) AS day, COUNT(*)
		FROM orders WHERE created_at >= ? AND created_at <= ?`
	args := []any{ts(from), ts(to)}
	if status != "" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	q += ` GROUP BY day ORDER BY day`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("pedidos diários: %w", err)
	}
	defer rows.Close()
	return scanDailyPoints(rows)
}

// DailyCustomers conta clientes novos por dia.
func (s *Store) DailyCustomers(ctx context.Context, from, to time.Time) ([]DailyPoint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT substr(created_at, 1, 10) AS day, COUNT(*)
		FROM customers WHERE created_at >= ? AND created_at <= ?
		GROUP BY day ORDER BY day`, ts(from), ts(to))
	if err != nil {
		return nil, fmt.Errorf("clientes diários: %w", err)
	}
	defer rows.Close()
	return scanDailyPoints(rows)
}

// DailyMessages conta mensagens por dia e direção.
func (s *Store) DailyMessages(ctx context.Context, from, to time.Time, direction string) ([]DailyPoint, error) {
	q := `
		SELECT substr(created_at, 1, 10) AS day, COUNT(*)
		FROM messages WHERE created_at >= ? AND created_at <= ?`
	args := []any{ts(from), ts(to)}
	if direction != "" {
		q += ` AND direction = ?`
		args = append(args, direction)
	}
	q += ` GROUP BY day ORDER BY day`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("mensagens diárias: %w", err)
	}
	defer rows.Close()
	return scanDailyPoints(rows)
}

// DailyMessagesByAuthor conta mensagens por dia e autor.
func (s *Store) DailyMessagesByAuthor(ctx context.Context, from, to time.Time, author string) ([]DailyPoint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT substr(created_at, 1, 10) AS day, COUNT(*)
		FROM messages WHERE created_at >= ? AND created_at <= ? AND author = ?
		GROUP BY day ORDER BY day`, ts(from), ts(to), author)
	if err != nil {
		return nil, fmt.Errorf("mensagens diárias por autor: %w", err)
	}
	defer rows.Close()
	return scanDailyPoints(rows)
}

// DailyAuditAction conta eventos de auditoria por dia e ação.
func (s *Store) DailyAuditAction(ctx context.Context, from, to time.Time, action string) ([]DailyPoint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT substr(created_at, 1, 10) AS day, COUNT(*)
		FROM audit_log WHERE action = ? AND created_at >= ? AND created_at <= ?
		GROUP BY day ORDER BY day`, action, ts(from), ts(to))
	if err != nil {
		return nil, fmt.Errorf("auditoria diária: %w", err)
	}
	defer rows.Close()
	return scanDailyPoints(rows)
}

// MessageAuthorCounts devolve a contagem de mensagens por autor no intervalo.
func (s *Store) MessageAuthorCounts(ctx context.Context, from, to time.Time) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT author, COUNT(*) FROM messages
		WHERE created_at >= ? AND created_at <= ?
		GROUP BY author`, ts(from), ts(to))
	if err != nil {
		return nil, fmt.Errorf("mensagens por autor: %w", err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var author string
		var count int64
		if err := rows.Scan(&author, &count); err != nil {
			return nil, err
		}
		out[author] = count
	}
	return out, rows.Err()
}

// ConversationModeCounts devolve o retrato atual das conversas por modo.
type ConversationModeCounts struct {
	Total  int64
	AI     int64
	Human  int64
	Unread int64
}

// ConversationModeCounts agrega as conversas atuais por modo de atendimento.
func (s *Store) ConversationModeCounts(ctx context.Context) (ConversationModeCounts, error) {
	var c ConversationModeCounts
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN mode = 'ai' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN mode = 'human' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(unread_count), 0)
		FROM conversations`).Scan(&c.Total, &c.AI, &c.Human, &c.Unread)
	if err != nil {
		return ConversationModeCounts{}, fmt.Errorf("conversas por modo: %w", err)
	}
	return c, nil
}

// DailyLLMCost devolve o custo de LLM por dia em centavos.
func (s *Store) DailyLLMCost(ctx context.Context, fromDay, toDay string) ([]DailyPoint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT day, CAST((COALESCE(SUM(cost_micros), 0) + 9999) / 10000 AS INTEGER)
		FROM llm_usage WHERE day >= ? AND day <= ?
		GROUP BY day ORDER BY day`, fromDay, toDay)
	if err != nil {
		return nil, fmt.Errorf("custo diário de LLM: %w", err)
	}
	defer rows.Close()
	return scanDailyPoints(rows)
}

func scanDailyPoints(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
}) ([]DailyPoint, error) {
	var out []DailyPoint
	for rows.Next() {
		var p DailyPoint
		if err := rows.Scan(&p.Day, &p.Value); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// TopItem é um item vendido agregado.
type TopItem struct {
	ItemID       int64
	Name         string
	Qty          int64
	RevenueCents int64
}

// TopItems devolve os itens mais vendidos desde um instante.
func (s *Store) TopItems(ctx context.Context, since time.Time, limit int) ([]TopItem, error) {
	limit = pageLimit(limit, 10)
	rows, err := s.db.QueryContext(ctx, `
		SELECT oi.item_id, MAX(oi.name), SUM(oi.qty), SUM(oi.line_total_cents)
		FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE o.status IN ('paid_confirmed','preparing','out_for_delivery','delivered')
		  AND o.paid_confirmed_at >= ?
		GROUP BY oi.item_id ORDER BY SUM(oi.qty) DESC LIMIT ?`, ts(since), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TopItem
	for rows.Next() {
		var t TopItem
		if err := rows.Scan(&t.ItemID, &t.Name, &t.Qty, &t.RevenueCents); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CustomerOrderCount conta pedidos do cliente.
func (s *Store) CustomerOrderCount(ctx context.Context, customerID int64) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE customer_id = ?`, customerID).Scan(&n)
	return n, err
}

// ListOrdersByCustomer lista os pedidos recentes de um cliente.
func (s *Store) ListOrdersByCustomer(ctx context.Context, customerID int64, limit int) ([]domain.Order, error) {
	limit = pageLimit(limit, 20)
	rows, err := s.db.QueryContext(ctx, orderSelect+`
		WHERE o.customer_id = ? ORDER BY o.id DESC LIMIT ?`, customerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Order
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *o)
	}
	return out, rows.Err()
}

// PaymentCounts devolve a contagem de pagamentos por status.
func (s *Store) PaymentCounts(ctx context.Context) ([]StatusCount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM payments GROUP BY status ORDER BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StatusCount
	for rows.Next() {
		var c StatusCount
		if err := rows.Scan(&c.Status, &c.Count); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// TodaySummary agrega os números do dia para o painel.
type TodaySummary struct {
	Orders        int64
	RevenueCents  int64
	NewCustomers  int64
	MessagesIn    int64
	MessagesOut   int64
	PendingReview int64
	HumanChats    int64
	Expired       int64
	GuardBlocked  int64
}

// SummarySince devolve um resumo dos pedidos e mensagens desde um instante.
func (s *Store) SummarySince(ctx context.Context, since time.Time) (TodaySummary, error) {
	var t TodaySummary
	err := s.db.QueryRowContext(ctx, `
		SELECT
			(SELECT COUNT(*) FROM orders WHERE created_at >= ?),
			(SELECT COALESCE(SUM(total_cents),0) FROM orders WHERE paid_confirmed_at >= ? AND status IN ('paid_confirmed','preparing','out_for_delivery','delivered')),
			(SELECT COUNT(*) FROM customers WHERE created_at >= ?),
			(SELECT COUNT(*) FROM messages WHERE direction = 'in' AND created_at >= ?),
			(SELECT COUNT(*) FROM messages WHERE direction = 'out' AND created_at >= ?),
			(SELECT COUNT(*) FROM payments WHERE status = 'pending'),
			(SELECT COUNT(*) FROM conversations WHERE mode = 'human'),
			(SELECT COUNT(*) FROM orders WHERE status = 'expired' AND updated_at >= ?),
			(SELECT COUNT(*) FROM audit_log WHERE action = 'bot.guard_rejected' AND created_at >= ?)`,
		ts(since), ts(since), ts(since), ts(since), ts(since), ts(since), ts(since)).
		Scan(&t.Orders, &t.RevenueCents, &t.NewCustomers, &t.MessagesIn, &t.MessagesOut,
			&t.PendingReview, &t.HumanChats, &t.Expired, &t.GuardBlocked)
	if err != nil {
		return t, err
	}
	return t, nil
}

// CountOrdersByStatus conta pedidos em um status.
func (s *Store) CountOrdersByStatus(ctx context.Context, status string) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE status = ?`, status).Scan(&n)
	return n, err
}

// CountCustomers conta clientes.
func (s *Store) CountCustomers(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers`).Scan(&n)
	return n, err
}
