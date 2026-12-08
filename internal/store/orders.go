package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"deliverybot/internal/domain"
)

// --- Pedidos ----------------------------------------------------------------

const orderSelect = `
	SELECT o.id, o.code, o.checkout_id, o.customer_id, o.status, o.subtotal_cents, o.delivery_fee_cents,
	       o.total_cents, COALESCE(o.area_id, 0), o.address_json, o.notes, o.version, o.expires_at,
	       o.created_at, o.updated_at, o.paid_confirmed_at, o.cancelled_at, o.cancel_reason, o.delivered_at,
	       o.payment_method
	FROM orders o`

func scanOrder(row interface{ Scan(...any) error }) (*domain.Order, error) {
	var o domain.Order
	var status, address, expires, created, updated, paid, cancelled, cancelReason, delivered, method string
	err := row.Scan(&o.ID, &o.Code, &o.CheckoutID, &o.CustomerID, &status, &o.SubtotalCents, &o.DeliveryFeeCents,
		&o.TotalCents, &o.AreaID, &address, &o.Notes, &o.Version, &expires,
		&created, &updated, &paid, &cancelled, &cancelReason, &delivered, &method)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	o.Status = domain.OrderStatus(status)
	_ = jsonUnmarshal(address, &o.Address)
	o.ExpiresAt = parseTS(expires)
	o.CreatedAt = parseTS(created)
	o.UpdatedAt = parseTS(updated)
	o.PaidConfirmedAt = parseTS(paid)
	o.CancelledAt = parseTS(cancelled)
	o.CancelReason = cancelReason
	o.DeliveredAt = parseTS(delivered)
	o.PaymentMethod = method
	return &o, nil
}

// GetOrder devolve pedido + itens + pagamento mais recente + cliente.
func (s *Store) GetOrder(ctx context.Context, id int64) (*domain.OrderView, error) {
	o, err := scanOrder(s.db.QueryRowContext(ctx, orderSelect+` WHERE o.id = ?`, id))
	if err != nil {
		return nil, err
	}
	items, err := s.listOrderItems(ctx, id)
	if err != nil {
		return nil, err
	}
	customer, err := s.GetCustomerByID(ctx, o.CustomerID)
	if err != nil {
		return nil, err
	}
	payment, err := s.latestPaymentForOrder(ctx, id)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	return &domain.OrderView{Order: *o, Items: items, Payment: payment, Customer: customer}, nil
}

func (s *Store) listOrderItems(ctx context.Context, orderID int64) ([]domain.OrderItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, order_id, item_id, name, qty, unit_price_cents, extras_json, notes, line_total_cents
		FROM order_items WHERE order_id = ? ORDER BY id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.OrderItem
	for rows.Next() {
		var it domain.OrderItem
		var extras string
		if err := rows.Scan(&it.ID, &it.OrderID, &it.ItemID, &it.Name, &it.Qty, &it.UnitPriceCents, &extras, &it.Notes, &it.LineTotalCents); err != nil {
			return nil, err
		}
		_ = jsonUnmarshal(extras, &it.Extras)
		out = append(out, it)
	}
	return out, rows.Err()
}

// GetLatestOrder devolve o pedido mais recente do cliente.
func (s *Store) GetLatestOrder(ctx context.Context, customerID int64) (*domain.OrderView, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM orders WHERE customer_id = ? ORDER BY id DESC LIMIT 1`, customerID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.GetOrder(ctx, id)
}

// GetActiveOrderForPayment busca pedido aguardando pagamento/análise.
func (s *Store) GetActiveOrderForPayment(ctx context.Context, customerID int64) (*domain.Order, error) {
	return scanOrder(s.db.QueryRowContext(ctx, orderSelect+`
		WHERE o.customer_id = ? AND o.status IN ('awaiting_payment', 'payment_review')
		ORDER BY o.id DESC LIMIT 1`, customerID))
}

// GetOrderByCheckout busca o pedido criado por um checkout.
func (s *Store) GetOrderByCheckout(ctx context.Context, checkoutID int64) (*domain.Order, error) {
	return scanOrder(s.db.QueryRowContext(ctx, orderSelect+` WHERE o.checkout_id = ?`, checkoutID))
}

// OrderFilter filtra a listagem de pedidos.
type OrderFilter struct {
	Status        string
	Statuses      []string
	PaymentStatus string
	Search        string
	From          time.Time
	To            time.Time
	Cursor        int64
	Limit         int
	Oldest        bool
}

// ListOrders lista pedidos com contagem de itens e status do último pagamento.
func (s *Store) ListOrders(ctx context.Context, f OrderFilter) ([]domain.OrderListItem, string, error) {
	limit := pageLimit(f.Limit, 50)
	q := `
		SELECT o.id, o.code, o.checkout_id, o.customer_id, o.status, o.subtotal_cents, o.delivery_fee_cents,
		       o.total_cents, COALESCE(o.area_id, 0), o.address_json, o.notes, o.version, o.expires_at,
		       o.created_at, o.updated_at, o.paid_confirmed_at, o.cancelled_at, o.cancel_reason, o.delivered_at,
		       o.payment_method,
		       cu.id, cu.wa_jid, cu.phone, cu.push_name, cu.tier, cu.strikes, cu.blocked_until,
		       cu.orders_paid, cu.total_spent_cents, cu.created_at, cu.last_seen_at, cu.version,
		       (SELECT COUNT(*) FROM order_items oi WHERE oi.order_id = o.id),
		       COALESCE((SELECT p.id FROM payments p WHERE p.order_id = o.id ORDER BY p.id DESC LIMIT 1), 0),
		       COALESCE((SELECT p.status FROM payments p WHERE p.order_id = o.id ORDER BY p.id DESC LIMIT 1), '')
		FROM orders o JOIN customers cu ON cu.id = o.customer_id WHERE 1=1`
	var args []any
	if f.Status != "" {
		q += ` AND o.status = ?`
		args = append(args, f.Status)
	} else if len(f.Statuses) > 0 {
		placeholders := make([]string, 0, len(f.Statuses))
		for _, st := range f.Statuses {
			placeholders = append(placeholders, "?")
			args = append(args, st)
		}
		q += ` AND o.status IN (` + strings.Join(placeholders, ",") + `)`
	}
	if f.PaymentStatus != "" {
		q += ` AND COALESCE((SELECT p.status FROM payments p WHERE p.order_id = o.id ORDER BY p.id DESC LIMIT 1), '') = ?`
		args = append(args, f.PaymentStatus)
	}
	if f.Search != "" {
		q += ` AND (o.code LIKE ? OR cu.push_name LIKE ? OR cu.phone LIKE ?)`
		like := "%" + f.Search + "%"
		args = append(args, like, like, "%"+domain.Digits(f.Search)+"%")
	}
	if !f.From.IsZero() {
		q += ` AND o.created_at >= ?`
		args = append(args, ts(f.From))
	}
	if !f.To.IsZero() {
		q += ` AND o.created_at <= ?`
		args = append(args, ts(f.To))
	}
	if f.Oldest {
		if f.Cursor > 0 {
			q += ` AND o.id > ?`
			args = append(args, f.Cursor)
		}
		q += ` ORDER BY o.id ASC LIMIT ?`
	} else {
		if f.Cursor > 0 {
			q += ` AND o.id < ?`
			args = append(args, f.Cursor)
		}
		q += ` ORDER BY o.id DESC LIMIT ?`
	}
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []domain.OrderListItem
	for rows.Next() {
		var item domain.OrderListItem
		var o domain.Order
		var status, address, expires, created, updated, paid, cancelled, cancelReason, delivered, method string
		var cust domain.Customer
		var tier, blocked, cCreated, cLast string
		var itemCount, paymentID int64
		var paymentStatus string
		if err := rows.Scan(&o.ID, &o.Code, &o.CheckoutID, &o.CustomerID, &status, &o.SubtotalCents, &o.DeliveryFeeCents,
			&o.TotalCents, &o.AreaID, &address, &o.Notes, &o.Version, &expires,
			&created, &updated, &paid, &cancelled, &cancelReason, &delivered, &method,
			&cust.ID, &cust.WAJID, &cust.Phone, &cust.PushName, &tier, &cust.Strikes, &blocked,
			&cust.OrdersPaid, &cust.TotalSpentCents, &cCreated, &cLast, &cust.Version,
			&itemCount, &paymentID, &paymentStatus); err != nil {
			return nil, "", err
		}
		o.Status = domain.OrderStatus(status)
		_ = jsonUnmarshal(address, &o.Address)
		o.ExpiresAt = parseTS(expires)
		o.CreatedAt = parseTS(created)
		o.UpdatedAt = parseTS(updated)
		o.PaidConfirmedAt = parseTS(paid)
		o.CancelledAt = parseTS(cancelled)
		o.CancelReason = cancelReason
		o.DeliveredAt = parseTS(delivered)
		o.PaymentMethod = method
		cust.Tier = domain.Tier(tier)
		cust.BlockedUntil = parseTS(blocked)
		cust.CreatedAt = parseTS(cCreated)
		cust.LastSeenAt = parseTS(cLast)
		item.Order = o
		item.Customer = &cust
		item.ItemCount = int(itemCount)
		item.PaymentID = paymentID
		item.PaymentStatus = paymentStatus
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	var next string
	if len(out) > limit {
		next = cursorString(out[limit].Order.ID)
		out = out[:limit]
	}
	return out, next, nil
}

// --- Transições de pedido ---------------------------------------------------

// AdvanceOrderStatus aplica preparing/out_for_delivery/delivered com auditoria.
func (s *Store) AdvanceOrderStatus(ctx context.Context, orderID int64, target domain.OrderStatus, actor domain.AuditEntry, note string, now time.Time) (*domain.Order, error) {
	switch target {
	case domain.StatusPreparing, domain.StatusOutForDelivery, domain.StatusDelivered:
	default:
		return nil, domain.ErrInvalidTransition
	}
	var changed bool
	err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		current, err := scanOrder(tx.QueryRowContext(ctx, orderSelect+` WHERE o.id = ?`, orderID))
		if err != nil {
			return err
		}
		if current.Status == target {
			return nil // idempotente
		}
		if !domain.CanTransition(current.Status, target) {
			return domain.ErrInvalidTransition
		}
		delivered := ""
		if target == domain.StatusDelivered {
			delivered = ts(now)
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE orders SET status = ?, version = version + 1, updated_at = ?,
				delivered_at = CASE WHEN ? <> '' THEN ? ELSE delivered_at END
			WHERE id = ? AND version = ?`,
			string(target), ts(now), delivered, delivered, orderID, current.Version)
		if err != nil {
			return err
		}
		if err := checkVersion(res); err != nil {
			return err
		}
		actor.Action = "order.status"
		actor.EntityType = "order"
		actor.EntityID = orderID
		actor.BeforeJSON = mustJSON(map[string]any{"status": current.Status})
		actor.AfterJSON = mustJSON(map[string]any{"status": target, "note": note})
		actor.CreatedAt = now
		if err := insertAuditTx(ctx, tx, actor); err != nil {
			return err
		}
		changed = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	_ = changed
	return s.getOrderBase(ctx, orderID)
}

func insertAuditTx(ctx context.Context, tx *sql.Tx, e domain.AuditEntry) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO audit_log (actor_type, actor_id, actor_label, action, entity_type, entity_id,
		                       before_json, after_json, ip, user_agent, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(e.ActorType), e.ActorID, e.ActorLabel, e.Action, e.EntityType, e.EntityID,
		e.BeforeJSON, e.AfterJSON, e.IP, e.UserAgent, ts(e.CreatedAt))
	return err
}

func (s *Store) getOrderBase(ctx context.Context, id int64) (*domain.Order, error) {
	return scanOrder(s.db.QueryRowContext(ctx, orderSelect+` WHERE o.id = ?`, id))
}

// CancelParams controla cancelamento por cliente ou operador.
type CancelParams struct {
	OrderID    int64
	CustomerID int64 // >0 quando o próprio cliente cancela
	Actor      domain.AuditEntry
	Reason     string
	Now        time.Time
}

// CancelOrder cancela e devolve estoque, de forma idempotente.
func (s *Store) CancelOrder(ctx context.Context, p CancelParams) (*domain.Order, error) {
	reason := domain.CleanLine(p.Reason, 300)
	if reason == "" {
		reason = "cancelado"
	}
	err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		o, err := scanOrder(tx.QueryRowContext(ctx, orderSelect+` WHERE o.id = ?`, p.OrderID))
		if err != nil {
			return err
		}
		if p.CustomerID > 0 && o.CustomerID != p.CustomerID {
			return domain.ErrNotFound
		}
		if o.Status == domain.StatusCancelled {
			return nil
		}
		if p.CustomerID > 0 {
			if !domain.CustomerMayCancel(o.Status) {
				return domain.ErrInvalidTransition
			}
		} else {
			if !domain.RestockOnCancel(o.Status) {
				return domain.ErrInvalidTransition
			}
		}
		if !domain.CanTransition(o.Status, domain.StatusCancelled) {
			return domain.ErrInvalidTransition
		}
		if domain.RestockOnCancel(o.Status) {
			rows, err := tx.QueryContext(ctx, `SELECT id, item_id, qty, status FROM reservations WHERE order_id = ? AND status IN ('held', 'confirmed')`, p.OrderID)
			if err != nil {
				return err
			}
			type resv struct {
				id, itemID, qty int64
			}
			var list []resv
			for rows.Next() {
				var r resv
				var status string
				if err := rows.Scan(&r.id, &r.itemID, &r.qty, &status); err != nil {
					rows.Close()
					return err
				}
				list = append(list, r)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return err
			}
			rows.Close()
			for _, r := range list {
				if _, err := tx.ExecContext(ctx, `
					UPDATE items SET stock_qty = stock_qty + ?, version = version + 1, updated_at = ? WHERE id = ?`,
					r.qty, ts(p.Now), r.itemID); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `
					UPDATE reservations SET status = 'released', released_at = ?, updated_at = ? WHERE id = ?`,
					ts(p.Now), ts(p.Now), r.id); err != nil {
					return err
				}
			}
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE orders SET status = 'cancelled', cancelled_at = ?, cancel_reason = ?, version = version + 1, updated_at = ?
			WHERE id = ? AND version = ?`, ts(p.Now), reason, ts(p.Now), p.OrderID, o.Version)
		if err != nil {
			return err
		}
		if err := checkVersion(res); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE payments SET status = 'rejected', reject_reason = 'pedido cancelado', reviewed_at = ?, updated_at = ?, version = version + 1
			WHERE order_id = ? AND status = 'pending'`, ts(p.Now), ts(p.Now), p.OrderID)
		if err != nil {
			return err
		}
		p.Actor.Action = "order.cancel"
		p.Actor.EntityType = "order"
		p.Actor.EntityID = p.OrderID
		p.Actor.BeforeJSON = mustJSON(map[string]any{"status": o.Status})
		p.Actor.AfterJSON = mustJSON(map[string]any{"status": domain.StatusCancelled, "reason": reason})
		p.Actor.CreatedAt = p.Now
		return insertAuditTx(ctx, tx, p.Actor)
	})
	if err != nil {
		return nil, err
	}
	return s.getOrderBase(ctx, p.OrderID)
}

// ExpireOrders expira pedidos aguardando pagamento cujo prazo venceu.
func (s *Store) ExpireOrders(ctx context.Context, now time.Time) ([]domain.Order, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM orders
		WHERE status IN ('awaiting_payment', 'payment_review') AND expires_at <> '' AND expires_at <= ?
		ORDER BY id LIMIT 500`, ts(now))
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	var expired []domain.Order
	for _, id := range ids {
		var o *domain.Order
		err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
			current, err := scanOrder(tx.QueryRowContext(ctx, orderSelect+` WHERE o.id = ?`, id))
			if err != nil {
				return err
			}
			if current.Status != domain.StatusAwaitingPayment && current.Status != domain.StatusPaymentReview {
				return nil
			}
			if current.ExpiresAt.IsZero() || current.ExpiresAt.After(now) {
				return nil
			}
			rows, err := tx.QueryContext(ctx, `SELECT id, item_id, qty FROM reservations WHERE order_id = ? AND status = 'held'`, id)
			if err != nil {
				return err
			}
			type resv struct{ id, itemID, qty int64 }
			var list []resv
			for rows.Next() {
				var r resv
				if err := rows.Scan(&r.id, &r.itemID, &r.qty); err != nil {
					rows.Close()
					return err
				}
				list = append(list, r)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return err
			}
			rows.Close()
			for _, r := range list {
				if _, err := tx.ExecContext(ctx, `
					UPDATE items SET stock_qty = stock_qty + ?, version = version + 1, updated_at = ? WHERE id = ?`,
					r.qty, ts(now), r.itemID); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `
					UPDATE reservations SET status = 'released', released_at = ?, updated_at = ? WHERE id = ?`,
					ts(now), ts(now), r.id); err != nil {
					return err
				}
			}
			res, err := tx.ExecContext(ctx, `
				UPDATE orders SET status = 'expired', version = version + 1, updated_at = ?,
					cancel_reason = 'pagamento não enviado a tempo', cancelled_at = ?
				WHERE id = ? AND version = ? AND status IN ('awaiting_payment', 'payment_review')`,
				ts(now), ts(now), id, current.Version)
			if err != nil {
				return err
			}
			if err := checkVersion(res); err != nil {
				return nil // corrida com aprovação/cancelamento: não expira
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE payments SET status = 'rejected', reject_reason = 'pedido expirado', reviewed_at = ?, updated_at = ?, version = version + 1
				WHERE order_id = ? AND status = 'pending'`, ts(now), ts(now), id); err != nil {
				return err
			}
			audit := domain.AuditEntry{
				ActorType: domain.ActorSystem, ActorLabel: "scheduler", Action: "order.expire",
				EntityType: "order", EntityID: id,
				BeforeJSON: mustJSON(map[string]any{"status": current.Status}),
				AfterJSON:  mustJSON(map[string]any{"status": domain.StatusExpired}),
				CreatedAt:  now,
			}
			if err := insertAuditTx(ctx, tx, audit); err != nil {
				return err
			}
			o = current
			o.Status = domain.StatusExpired
			o.UpdatedAt = now
			o.CancelledAt = now
			o.CancelReason = "pagamento não enviado a tempo"
			return nil
		})
		if err != nil {
			return expired, err
		}
		if o != nil {
			expired = append(expired, *o)
		}
	}
	return expired, nil
}

// --- Pagamentos e comprovantes ----------------------------------------------

// ReceiptInput é o metadado de um arquivo já gravado em disco.
type ReceiptInput struct {
	SHA256      string
	MIME        string
	SizeBytes   int64
	StorageName string
}

const paymentSelect = `
	SELECT p.id, p.order_id, p.status, p.amount_cents, p.reject_reason, COALESCE(p.reviewed_by, 0),
	       p.reviewed_at, p.created_at, p.updated_at, p.version,
	       r.id, r.sha256, r.mime, r.size_bytes, r.storage_name, r.created_at,
	       o.code,
	       cu.id, cu.wa_jid, cu.phone, cu.push_name, cu.tier, cu.strikes, cu.blocked_until,
	       cu.orders_paid, cu.total_spent_cents, cu.created_at, cu.last_seen_at, cu.version,
	       (SELECT COUNT(*) FROM payments p2 WHERE p2.receipt_id = r.id)
	FROM payments p
	JOIN receipts r ON r.id = p.receipt_id
	JOIN orders o ON o.id = p.order_id
	JOIN customers cu ON cu.id = o.customer_id`

func scanPayment(row interface{ Scan(...any) error }) (*domain.Payment, error) {
	var p domain.Payment
	var receipt domain.Receipt
	var status, reject, reviewedAt, created, updated string
	var rCreated, orderCode, tier, blocked, cCreated, cLast string
	var cust domain.Customer
	var useCount int64
	err := row.Scan(&p.ID, &p.OrderID, &status, &p.AmountCents, &reject, &p.ReviewedBy,
		&reviewedAt, &created, &updated, &p.Version,
		&receipt.ID, &receipt.SHA256, &receipt.MIME, &receipt.SizeBytes, &receipt.StorageName, &rCreated,
		&orderCode,
		&cust.ID, &cust.WAJID, &cust.Phone, &cust.PushName, &tier, &cust.Strikes, &blocked,
		&cust.OrdersPaid, &cust.TotalSpentCents, &cCreated, &cLast, &cust.Version,
		&useCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.Status = domain.PaymentStatus(status)
	p.RejectReason = reject
	p.ReviewedAt = parseTS(reviewedAt)
	p.CreatedAt = parseTS(created)
	p.UpdatedAt = parseTS(updated)
	receipt.CreatedAt = parseTS(rCreated)
	receipt.UseCount = int(useCount)
	p.Receipt = &receipt
	p.OrderCode = orderCode
	cust.Tier = domain.Tier(tier)
	cust.BlockedUntil = parseTS(blocked)
	cust.CreatedAt = parseTS(cCreated)
	cust.LastSeenAt = parseTS(cLast)
	p.Customer = &cust
	return &p, nil
}

// GetPayment busca um pagamento.
func (s *Store) GetPayment(ctx context.Context, id int64) (*domain.Payment, error) {
	return scanPayment(s.db.QueryRowContext(ctx, paymentSelect+` WHERE p.id = ?`, id))
}

func (s *Store) latestPaymentForOrder(ctx context.Context, orderID int64) (*domain.Payment, error) {
	return scanPayment(s.db.QueryRowContext(ctx, paymentSelect+` WHERE p.order_id = ? ORDER BY p.id DESC LIMIT 1`, orderID))
}

// ListPayments lista pagamentos por status.
func (s *Store) ListPayments(ctx context.Context, status string, cursor int64, limit int) ([]domain.Payment, string, error) {
	limit = pageLimit(limit, 50)
	q := paymentSelect + ` WHERE 1=1`
	var args []any
	if status != "" {
		q += ` AND p.status = ?`
		args = append(args, status)
	}
	if cursor > 0 {
		q += ` AND p.id < ?`
		args = append(args, cursor)
	}
	q += ` ORDER BY p.id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []domain.Payment
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	var next string
	if len(out) > limit {
		next = cursorString(out[limit].ID)
		out = out[:limit]
	}
	return out, next, nil
}

// SubmitReceipt vincula um comprovante ao pedido ativo e cria/atualiza o
// pagamento pendente. Comprovantes repetidos são aceitos, mas contados.
func (s *Store) SubmitReceipt(ctx context.Context, customerID int64, in ReceiptInput, now time.Time) (*domain.Payment, error) {
	in.SHA256 = strings.ToLower(strings.TrimSpace(in.SHA256))
	if len(in.SHA256) != 64 {
		return nil, domain.Invalid("receipt", "hash inválido")
	}
	if in.SizeBytes <= 0 || in.StorageName == "" {
		return nil, domain.Invalid("receipt", "arquivo inválido")
	}
	var paymentID int64
	err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		order, err := scanOrder(tx.QueryRowContext(ctx, orderSelect+`
			WHERE o.customer_id = ? AND o.status IN ('awaiting_payment', 'payment_review')
			ORDER BY o.id DESC LIMIT 1`, customerID))
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO receipts (sha256, mime, size_bytes, storage_name, created_at)
			VALUES (?, ?, ?, ?, ?)`, in.SHA256, in.MIME, in.SizeBytes, in.StorageName, ts(now))
		if err != nil {
			return err
		}
		var receiptID int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM receipts WHERE sha256 = ?`, in.SHA256).Scan(&receiptID); err != nil {
			return err
		}
		_ = res
		if order.Status == domain.StatusAwaitingPayment {
			if _, err := tx.ExecContext(ctx, `
				UPDATE orders SET status = 'payment_review', version = version + 1, updated_at = ?
				WHERE id = ? AND status = 'awaiting_payment'`, ts(now), order.ID); err != nil {
				return err
			}
		}
		var pendingID int64
		err = tx.QueryRowContext(ctx, `SELECT id FROM payments WHERE order_id = ? AND status = 'pending'`, order.ID).Scan(&pendingID)
		if errors.Is(err, sql.ErrNoRows) {
			res, err := tx.ExecContext(ctx, `
				INSERT INTO payments (order_id, status, amount_cents, receipt_id, reject_reason, reviewed_by,
					reviewed_at, created_at, updated_at, version)
				VALUES (?, 'pending', ?, ?, '', NULL, '', ?, ?, 1)`,
				order.ID, order.TotalCents, receiptID, ts(now), ts(now))
			if err != nil {
				return err
			}
			paymentID, err = lastInsertID(res)
			if err != nil {
				return err
			}
		} else if err == nil {
			if _, err := tx.ExecContext(ctx, `
				UPDATE payments SET receipt_id = ?, amount_cents = ?, updated_at = ?, version = version + 1
				WHERE id = ? AND status = 'pending'`, receiptID, order.TotalCents, ts(now), pendingID); err != nil {
				return err
			}
			paymentID = pendingID
		} else {
			return err
		}
		audit := domain.AuditEntry{
			ActorType: domain.ActorCustomer, ActorID: customerID, ActorLabel: "cliente",
			Action: "payment.receipt", EntityType: "payment", EntityID: paymentID,
			AfterJSON: mustJSON(map[string]any{"order_code": order.Code, "sha256": in.SHA256, "mime": in.MIME}),
			CreatedAt: now,
		}
		return insertAuditTx(ctx, tx, audit)
	})
	if err != nil {
		return nil, err
	}
	return s.GetPayment(ctx, paymentID)
}

// ApprovePayment é o ÚNICO caminho para paid_confirmed. Exige revisor humano
// ativo e grava auditoria na mesma transação.
func (s *Store) ApprovePayment(ctx context.Context, paymentID, reviewerID int64, reviewerLabel, ip, ua string, now time.Time) (*domain.Payment, error) {
	var already bool
	err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var role string
		var active int
		if err := tx.QueryRowContext(ctx, `SELECT role, active FROM users WHERE id = ?`, reviewerID).Scan(&role, &active); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrUnauthorized
			}
			return err
		}
		if active != 1 || (role != "admin" && role != "operator") {
			return domain.ErrUnauthorized
		}
		var status string
		var orderID, amount int64
		var version int64
		if err := tx.QueryRowContext(ctx, `
			SELECT status, order_id, amount_cents, version FROM payments WHERE id = ?`, paymentID).
			Scan(&status, &orderID, &amount, &version); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		if status == "approved" {
			already = true
			return nil
		}
		if status != "pending" {
			return domain.ErrConflict
		}
		order, err := scanOrder(tx.QueryRowContext(ctx, orderSelect+` WHERE o.id = ?`, orderID))
		if err != nil {
			return err
		}
		if order.Status != domain.StatusPaymentReview {
			return domain.ErrInvalidTransition
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE payments SET status = 'approved', reviewed_by = ?, reviewed_at = ?, updated_at = ?, version = version + 1
			WHERE id = ? AND status = 'pending'`, reviewerID, ts(now), ts(now), paymentID)
		if err != nil {
			return err
		}
		if err := checkVersion(res); err != nil {
			return domain.ErrConflict
		}
		res, err = tx.ExecContext(ctx, `
			UPDATE orders SET status = 'paid_confirmed', paid_confirmed_at = ?, expires_at = '',
				version = version + 1, updated_at = ? WHERE id = ? AND status = 'payment_review'`,
			ts(now), ts(now), order.ID)
		if err != nil {
			return err
		}
		if err := checkVersion(res); err != nil {
			return domain.ErrConflict
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE reservations SET status = 'confirmed', updated_at = ? WHERE order_id = ? AND status = 'held'`,
			ts(now), order.ID); err != nil {
			return err
		}
		if err := s.recordPaidOrderTx(ctx, tx, order.CustomerID, order.TotalCents); err != nil {
			return err
		}
		audit := domain.AuditEntry{
			ActorType: domain.ActorHuman, ActorID: reviewerID, ActorLabel: reviewerLabel,
			Action: "payment.approve", EntityType: "payment", EntityID: paymentID,
			BeforeJSON: mustJSON(map[string]any{"payment_status": status, "order_status": order.Status}),
			AfterJSON: mustJSON(map[string]any{
				"payment_status": "approved", "order_status": "paid_confirmed", "amount_cents": amount,
			}),
			IP: ip, UserAgent: ua, CreatedAt: now,
		}
		return insertAuditTx(ctx, tx, audit)
	})
	if err != nil {
		return nil, err
	}
	_ = already
	return s.GetPayment(ctx, paymentID)
}

// RejectPayment recusa o comprovante e devolve o pedido para awaiting_payment.
func (s *Store) RejectPayment(ctx context.Context, paymentID, reviewerID int64, reviewerLabel, reason, ip, ua string, now time.Time) (*domain.Payment, error) {
	reason = domain.CleanLine(reason, 300)
	if len([]rune(reason)) < 3 {
		return nil, domain.Invalid("reason", "informe o motivo da recusa")
	}
	err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var role string
		var active int
		if err := tx.QueryRowContext(ctx, `SELECT role, active FROM users WHERE id = ?`, reviewerID).Scan(&role, &active); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrUnauthorized
			}
			return err
		}
		if active != 1 || (role != "admin" && role != "operator") {
			return domain.ErrUnauthorized
		}
		var status string
		var orderID int64
		if err := tx.QueryRowContext(ctx, `SELECT status, order_id FROM payments WHERE id = ?`, paymentID).Scan(&status, &orderID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		if status == "rejected" {
			return nil
		}
		if status != "pending" {
			return domain.ErrConflict
		}
		order, err := scanOrder(tx.QueryRowContext(ctx, orderSelect+` WHERE o.id = ?`, orderID))
		if err != nil {
			return err
		}
		if order.Status != domain.StatusPaymentReview {
			return domain.ErrInvalidTransition
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE payments SET status = 'rejected', reject_reason = ?, reviewed_by = ?, reviewed_at = ?,
				updated_at = ?, version = version + 1 WHERE id = ? AND status = 'pending'`,
			reason, reviewerID, ts(now), ts(now), paymentID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE orders SET status = 'awaiting_payment', expires_at = ?, version = version + 1, updated_at = ?
			WHERE id = ? AND status = 'payment_review'`, ts(now.Add(15*time.Minute)), ts(now), order.ID); err != nil {
			return err
		}
		audit := domain.AuditEntry{
			ActorType: domain.ActorHuman, ActorID: reviewerID, ActorLabel: reviewerLabel,
			Action: "payment.reject", EntityType: "payment", EntityID: paymentID,
			BeforeJSON: mustJSON(map[string]any{"payment_status": status, "order_status": order.Status}),
			AfterJSON: mustJSON(map[string]any{
				"payment_status": "rejected", "order_status": "awaiting_payment", "reason": reason,
			}),
			IP: ip, UserAgent: ua, CreatedAt: now,
		}
		return insertAuditTx(ctx, tx, audit)
	})
	if err != nil {
		return nil, err
	}
	return s.GetPayment(ctx, paymentID)
}

// --- Estatísticas -----------------------------------------------------------

// StatusCount é a contagem de pedidos por status.
type StatusCount struct {
	Status string
	Count  int64
}

// OrderCounts devolve a contagem por status.
func (s *Store) OrderCounts(ctx context.Context) ([]StatusCount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM orders GROUP BY status ORDER BY status`)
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

// CountPaymentsPending conta comprovantes aguardando análise.
func (s *Store) CountPaymentsPending(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM payments WHERE status = 'pending'`).Scan(&n)
	return n, err
}

// CountHumanConversations conta conversas em atendimento humano.
func (s *Store) CountHumanConversations(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversations WHERE mode = 'human'`).Scan(&n)
	return n, err
}

// CountCustomersSince conta clientes criados desde um instante.
func (s *Store) CountCustomersSince(ctx context.Context, since time.Time) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE created_at >= ?`, ts(since)).Scan(&n)
	return n, err
}

// CountOrdersSince conta pedidos criados desde um instante.
func (s *Store) CountOrdersSince(ctx context.Context, since time.Time) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE created_at >= ?`, ts(since)).Scan(&n)
	return n, err
}

// CountMessagesSince conta mensagens por direção desde um instante.
func (s *Store) CountMessagesSince(ctx context.Context, direction string, since time.Time) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE direction = ? AND created_at >= ?`, direction, ts(since)).Scan(&n)
	return n, err
}

// CountAuditSince conta eventos de auditoria por ação desde um instante.
func (s *Store) CountAuditSince(ctx context.Context, action string, since time.Time) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = ? AND created_at >= ?`, action, ts(since)).Scan(&n)
	return n, err
}

// CountOrdersByStatusSince conta pedidos com um status desde um instante.
func (s *Store) CountOrdersByStatusSince(ctx context.Context, status string, since time.Time) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE status = ? AND created_at >= ?`, status, ts(since)).Scan(&n)
	return n, err
}

// AverageTicketSince devolve o ticket médio dos pedidos pagos desde um instante.
func (s *Store) AverageTicketSince(ctx context.Context, since time.Time) (int64, error) {
	var avg sql.NullFloat64
	err := s.db.QueryRowContext(ctx, `
		SELECT AVG(total_cents) FROM orders
		WHERE status IN ('paid_confirmed','preparing','out_for_delivery','delivered')
		  AND paid_confirmed_at >= ?`, ts(since)).Scan(&avg)
	if err != nil || !avg.Valid {
		return 0, err
	}
	return int64(avg.Float64), nil
}

// RevenueSince soma o total de pedidos pagos desde um instante.
func (s *Store) RevenueSince(ctx context.Context, since time.Time) (int64, error) {
	var v int64
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(total_cents), 0) FROM orders
		WHERE status IN ('paid_confirmed','preparing','out_for_delivery','delivered')
		  AND paid_confirmed_at >= ?`, ts(since)).Scan(&v)
	return v, err
}

// CountExpiredSince conta pedidos expirados desde um instante.
func (s *Store) CountExpiredSince(ctx context.Context, since time.Time) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE status = 'expired' AND updated_at >= ?`, ts(since)).Scan(&n)
	return n, err
}

// ReservationTotals devolve, por item, o total reservado ativo (held+confirmed).
func (s *Store) ReservationTotals(ctx context.Context) (map[int64]int64, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT item_id, SUM(qty) FROM reservations WHERE status IN ('held','confirmed') GROUP BY item_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id, qty int64
		if err := rows.Scan(&id, &qty); err != nil {
			return nil, err
		}
		out[id] = qty
	}
	return out, rows.Err()
}

// CountReceiptUses conta quantos pagamentos usam o mesmo comprovante.
func (s *Store) CountReceiptUses(ctx context.Context, receiptID int64) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM payments WHERE receipt_id = ?`, receiptID).Scan(&n)
	return n, err
}

// PaymentByOrder devolve o pagamento mais recente do pedido.
func (s *Store) PaymentByOrder(ctx context.Context, orderID int64) (*domain.Payment, error) {
	return s.latestPaymentForOrder(ctx, orderID)
}

// ReceiptStorageName valida e devolve o nome interno do comprovante.
func (s *Store) ReceiptStorageName(ctx context.Context, paymentID int64) (string, string, error) {
	var name, mime string
	err := s.db.QueryRowContext(ctx, `
		SELECT r.storage_name, r.mime FROM payments p JOIN receipts r ON r.id = p.receipt_id WHERE p.id = ?`, paymentID).
		Scan(&name, &mime)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", domain.ErrNotFound
	}
	if err != nil {
		return "", "", err
	}
	return name, mime, nil
}

// OrderCount devolve o total de pedidos.
func (s *Store) OrderCount(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders`).Scan(&n)
	return n, err
}

// PaymentCount devolve o total de pagamentos.
func (s *Store) PaymentCount(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM payments`).Scan(&n)
	return n, err
}

// fmt é usado em mensagens de erro de validação de seed.
var _ = fmt.Sprintf
