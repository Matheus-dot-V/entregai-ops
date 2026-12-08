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

const (
	tierKnownMinOrders   = 1
	tierTrustedMinOrders = 5
	tierTrustedMinSpend  = 20000 // R$ 200,00
)

// --- Clientes ---------------------------------------------------------------

func (s *Store) scanCustomer(row *sql.Row) (*domain.Customer, error) {
	var c domain.Customer
	var tier, blocked, created, lastSeen string
	err := row.Scan(&c.ID, &c.WAJID, &c.Phone, &c.PushName, &tier, &c.Strikes, &blocked,
		&c.OrdersPaid, &c.TotalSpentCents, &created, &lastSeen, &c.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("ler cliente: %w", err)
	}
	c.Tier = domain.Tier(tier)
	c.BlockedUntil = parseTS(blocked)
	c.CreatedAt = parseTS(created)
	c.LastSeenAt = parseTS(lastSeen)
	return &c, nil
}

// GetOrCreateCustomer cria ou atualiza o contato do WhatsApp.
func (s *Store) GetOrCreateCustomer(ctx context.Context, jid, phone, pushName string, now time.Time) (*domain.Customer, error) {
	jid = strings.TrimSpace(jid)
	if jid == "" {
		return nil, domain.Invalid("jid", "JID vazio")
	}
	phone = domain.Digits(phone)
	if phone == "" {
		phone = domain.Digits(strings.SplitN(jid, "@", 2)[0])
	}
	pushName = domain.CleanLine(pushName, 120)

	c, err := s.GetCustomerByJID(ctx, jid)
	if err == nil {
		_, _ = s.db.ExecContext(ctx, `
			UPDATE customers SET last_seen_at = ?,
				push_name = CASE WHEN ? <> '' THEN ? ELSE push_name END
			WHERE id = ?`, ts(now), pushName, pushName, c.ID)
		if pushName != "" {
			c.PushName = pushName
		}
		c.LastSeenAt = now
		return c, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO customers (wa_jid, phone, push_name, tier, strikes, blocked_until,
			orders_paid, total_spent_cents, created_at, last_seen_at, version)
		VALUES (?, ?, ?, 'new', 0, '', 0, 0, ?, ?, 1)`,
		jid, phone, pushName, ts(now), ts(now))
	if err != nil {
		if isUniqueErr(err) {
			return s.GetCustomerByJID(ctx, jid)
		}
		return nil, fmt.Errorf("criar cliente: %w", err)
	}
	id, err := lastInsertID(res)
	if err != nil {
		return nil, err
	}
	return s.GetCustomerByID(ctx, id)
}

// GetCustomerByID busca um cliente.
func (s *Store) GetCustomerByID(ctx context.Context, id int64) (*domain.Customer, error) {
	return s.scanCustomer(s.db.QueryRowContext(ctx, `
		SELECT id, wa_jid, phone, push_name, tier, strikes, blocked_until,
		       orders_paid, total_spent_cents, created_at, last_seen_at, version
		FROM customers WHERE id = ?`, id))
}

// GetCustomerByJID busca um cliente pelo JID.
func (s *Store) GetCustomerByJID(ctx context.Context, jid string) (*domain.Customer, error) {
	return s.scanCustomer(s.db.QueryRowContext(ctx, `
		SELECT id, wa_jid, phone, push_name, tier, strikes, blocked_until,
		       orders_paid, total_spent_cents, created_at, last_seen_at, version
		FROM customers WHERE wa_jid = ?`, jid))
}

// AddStrikes incrementa strikes e, se atingir o limite, bloqueia temporariamente.
func (s *Store) AddStrikes(ctx context.Context, customerID int64, maxStrikes int, blockUntil time.Time, now time.Time) (int, error) {
	return s.addStrikesTx(ctx, s.db, customerID, maxStrikes, blockUntil, now)
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Store) addStrikesTx(ctx context.Context, ex execer, customerID int64, maxStrikes int, blockUntil time.Time, now time.Time) (int, error) {
	var strikes int
	if err := ex.QueryRowContext(ctx, `SELECT strikes FROM customers WHERE id = ?`, customerID).Scan(&strikes); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, domain.ErrNotFound
		}
		return 0, err
	}
	strikes++
	blocked := ""
	if strikes >= maxStrikes {
		blocked = ts(blockUntil)
	}
	if _, err := ex.ExecContext(ctx, `
		UPDATE customers SET strikes = ?, blocked_until = CASE WHEN ? <> '' THEN ? ELSE blocked_until END,
			version = version + 1 WHERE id = ?`, strikes, blocked, blocked, customerID); err != nil {
		return 0, err
	}
	return strikes, nil
}

// ResetStrikes zera os strikes após atendimento normal.
func (s *Store) ResetStrikes(ctx context.Context, customerID int64) {
	_, _ = s.db.ExecContext(ctx, `UPDATE customers SET strikes = 0 WHERE id = ? AND strikes > 0`, customerID)
}

// SetCustomerTier altera manualmente o tier (com auditoria na API).
func (s *Store) SetCustomerTier(ctx context.Context, customerID int64, tier domain.Tier, version int64, now time.Time) (*domain.Customer, error) {
	if !tier.Valid() {
		return nil, domain.Invalid("tier", "tier inválido")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE customers SET tier = ?, version = version + 1 WHERE id = ? AND version = ?`,
		string(tier), customerID, version)
	if err != nil {
		return nil, err
	}
	if err := checkVersion(res); err != nil {
		return nil, err
	}
	return s.GetCustomerByID(ctx, customerID)
}

// RecordPaidOrder incrementa contadores e promove o tier automaticamente.
func (s *Store) RecordPaidOrder(ctx context.Context, customerID, amountCents int64) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return s.recordPaidOrderTx(ctx, tx, customerID, amountCents)
	})
}

func (s *Store) recordPaidOrderTx(ctx context.Context, tx *sql.Tx, customerID, amountCents int64) error {
	var orders int
	var tier string
	var spent int64
	if err := tx.QueryRowContext(ctx, `
		SELECT orders_paid, tier, total_spent_cents FROM customers WHERE id = ?`, customerID).
		Scan(&orders, &tier, &spent); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		return err
	}
	orders++
	spent += amountCents
	newTier := tier
	rank := func(t string) int {
		switch t {
		case "trusted":
			return 2
		case "known":
			return 1
		default:
			return 0
		}
	}
	computed := "new"
	if orders >= tierTrustedMinOrders || spent >= tierTrustedMinSpend {
		computed = "trusted"
	} else if orders >= tierKnownMinOrders {
		computed = "known"
	}
	if rank(computed) > rank(tier) {
		newTier = computed
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE customers SET orders_paid = ?, total_spent_cents = ?, tier = ?, version = version + 1
		WHERE id = ?`, orders, spent, newTier, customerID)
	return err
}

// IsBlocked verifica bloqueio temporário no cliente ou em blocks.
func (s *Store) IsBlocked(ctx context.Context, customerID int64, jid, phone string, now time.Time) (bool, string) {
	var until string
	err := s.db.QueryRowContext(ctx, `SELECT blocked_until FROM customers WHERE id = ?`, customerID).Scan(&until)
	if err == nil && until != "" && parseTS(until).After(now) {
		return true, "bloqueio temporário por uso abusivo"
	}
	var reason string
	err = s.db.QueryRowContext(ctx, `
		SELECT reason FROM blocks
		WHERE revoked_at = '' AND (expires_at = '' OR expires_at > ?)
		  AND (customer_id = ? OR (phone <> '' AND phone = ?) OR (jid <> '' AND jid = ?))
		ORDER BY id DESC LIMIT 1`, ts(now), customerID, phone, jid).Scan(&reason)
	if err == nil {
		return true, reason
	}
	return false, ""
}

// CreateBlock cria um bloqueio e devolve o registro. Se customerID for 0,
// tenta resolver pelo telefone/JID.
func (s *Store) CreateBlock(ctx context.Context, customerID int64, jid, phone, reason string, createdBy int64, expiresAt time.Time, now time.Time) (*domain.Block, error) {
	phone = domain.Digits(phone)
	reason = domain.CleanLine(reason, 300)
	if reason == "" {
		return nil, domain.Invalid("reason", "informe o motivo do bloqueio")
	}
	if customerID == 0 && phone != "" {
		_ = s.db.QueryRowContext(ctx, `SELECT id FROM customers WHERE phone = ? ORDER BY id DESC LIMIT 1`, phone).Scan(&customerID)
	}
	if customerID == 0 && jid != "" {
		_ = s.db.QueryRowContext(ctx, `SELECT id FROM customers WHERE wa_jid = ? LIMIT 1`, jid).Scan(&customerID)
	}
	if customerID == 0 && jid == "" && phone == "" {
		return nil, domain.Invalid("phone", "informe telefone, JID ou cliente")
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO blocks (customer_id, jid, phone, reason, created_by, created_at, expires_at, revoked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, '')`,
		nullInt(customerID), jid, phone, reason, nullInt(createdBy), ts(now), ts(expiresAt))
	if err != nil {
		return nil, fmt.Errorf("criar bloqueio: %w", err)
	}
	id, err := lastInsertID(res)
	if err != nil {
		return nil, err
	}
	return s.GetBlockByID(ctx, id)
}

func nullInt(v int64) any {
	if v <= 0 {
		return nil
	}
	return v
}

// GetBlockByID busca um bloqueio.
func (s *Store) GetBlockByID(ctx context.Context, id int64) (*domain.Block, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, COALESCE(customer_id, 0), jid, phone, reason, COALESCE(created_by, 0),
		       created_at, expires_at, revoked_at
		FROM blocks WHERE id = ?`, id)
	var b domain.Block
	var created, expires, revoked string
	err := row.Scan(&b.ID, &b.CustomerID, &b.JID, &b.Phone, &b.Reason, &b.CreatedBy, &created, &expires, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	b.CreatedAt = parseTS(created)
	b.ExpiresAt = parseTS(expires)
	b.RevokedAt = parseTS(revoked)
	return &b, nil
}

// ListBlocks lista bloqueios (ativos por padrão).
func (s *Store) ListBlocks(ctx context.Context, activeOnly bool, limit int) ([]domain.Block, error) {
	limit = pageLimit(limit, 50)
	q := `
		SELECT b.id, COALESCE(b.customer_id, 0), b.jid, b.phone, b.reason, COALESCE(b.created_by, 0),
		       b.created_at, b.expires_at, b.revoked_at,
		       c.id, c.wa_jid, c.phone, c.push_name, c.tier, c.strikes, c.blocked_until,
		       c.orders_paid, c.total_spent_cents, c.created_at, c.last_seen_at, c.version
		FROM blocks b LEFT JOIN customers c ON c.id = b.customer_id`
	if activeOnly {
		q += ` WHERE b.revoked_at = ''`
	}
	q += ` ORDER BY b.id DESC LIMIT ?`
	rows, err := s.db.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Block
	for rows.Next() {
		var b domain.Block
		var created, expires, revoked string
		var cID sql.NullInt64
		var cJID, cPhone, cName, cTier, cBlocked, cCreated, cLast sql.NullString
		var cStrikes, cOrders sql.NullInt64
		var cSpent, cVersion sql.NullInt64
		if err := rows.Scan(&b.ID, &b.CustomerID, &b.JID, &b.Phone, &b.Reason, &b.CreatedBy,
			&created, &expires, &revoked,
			&cID, &cJID, &cPhone, &cName, &cTier, &cStrikes, &cBlocked,
			&cOrders, &cSpent, &cCreated, &cLast, &cVersion); err != nil {
			return nil, err
		}
		b.CreatedAt = parseTS(created)
		b.ExpiresAt = parseTS(expires)
		b.RevokedAt = parseTS(revoked)
		if cID.Valid {
			b.Customer = &domain.Customer{
				ID: cID.Int64, WAJID: cJID.String, Phone: cPhone.String, PushName: cName.String,
				Tier: domain.Tier(cTier.String), Strikes: int(cStrikes.Int64),
				BlockedUntil: parseTS(cBlocked.String), OrdersPaid: int(cOrders.Int64),
				TotalSpentCents: cSpent.Int64, CreatedAt: parseTS(cCreated.String),
				LastSeenAt: parseTS(cLast.String), Version: cVersion.Int64,
			}
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// RevokeBlock encerra um bloqueio.
func (s *Store) RevokeBlock(ctx context.Context, id int64, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE blocks SET revoked_at = ? WHERE id = ? AND revoked_at = ''`, ts(now), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ListCustomers filtra clientes por nome/telefone e tier.
func (s *Store) ListCustomers(ctx context.Context, query, tier string, cursor int64, limit int) ([]domain.Customer, string, error) {
	limit = pageLimit(limit, 50)
	q := `SELECT id, wa_jid, phone, push_name, tier, strikes, blocked_until,
	             orders_paid, total_spent_cents, created_at, last_seen_at, version
	      FROM customers WHERE 1=1`
	var args []any
	if query != "" {
		digits := domain.Digits(query)
		q += ` AND (push_name LIKE ? OR wa_jid LIKE ? OR phone LIKE ?)`
		like := "%" + query + "%"
		args = append(args, like, like, "%"+digits+"%")
	}
	if tier != "" {
		q += ` AND tier = ?`
		args = append(args, tier)
	}
	if cursor > 0 {
		q += ` AND id < ?`
		args = append(args, cursor)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []domain.Customer
	for rows.Next() {
		var c domain.Customer
		var ct, blocked, created, last string
		if err := rows.Scan(&c.ID, &c.WAJID, &c.Phone, &c.PushName, &ct, &c.Strikes, &blocked,
			&c.OrdersPaid, &c.TotalSpentCents, &created, &last, &c.Version); err != nil {
			return nil, "", err
		}
		c.Tier = domain.Tier(ct)
		c.BlockedUntil = parseTS(blocked)
		c.CreatedAt = parseTS(created)
		c.LastSeenAt = parseTS(last)
		out = append(out, c)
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

// --- Conversas e mensagens --------------------------------------------------

// GetOrCreateConversation garante uma conversa para o cliente.
func (s *Store) GetOrCreateConversation(ctx context.Context, customerID int64, now time.Time) (*domain.Conversation, error) {
	c, err := s.GetConversationByCustomer(ctx, customerID)
	if err == nil {
		return c, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO conversations (customer_id, mode, unread_count, last_inbound_at, last_outbound_at, created_at, updated_at, version)
		VALUES (?, 'ai', 0, '', '', ?, ?, 1)`, customerID, ts(now), ts(now))
	if err != nil {
		if isUniqueErr(err) {
			return s.GetConversationByCustomer(ctx, customerID)
		}
		return nil, fmt.Errorf("criar conversa: %w", err)
	}
	id, err := lastInsertID(res)
	if err != nil {
		return nil, err
	}
	return s.GetConversationByID(ctx, id)
}

func (s *Store) scanConversation(row *sql.Row, withCustomer bool) (*domain.Conversation, error) {
	var c domain.Conversation
	var mode, created, updated, lastIn, lastOut string
	var cust domain.Customer
	var tier, blocked, cCreated, cLast string
	var unread int
	if withCustomer {
		err := row.Scan(&c.ID, &c.CustomerID, &mode, &c.UnreadCount, &lastIn, &lastOut, &created, &updated, &c.Version,
			&cust.ID, &cust.WAJID, &cust.Phone, &cust.PushName, &tier, &cust.Strikes, &blocked,
			&cust.OrdersPaid, &cust.TotalSpentCents, &cCreated, &cLast, &cust.Version)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, domain.ErrNotFound
			}
			return nil, err
		}
		cust.Tier = domain.Tier(tier)
		cust.BlockedUntil = parseTS(blocked)
		cust.CreatedAt = parseTS(cCreated)
		cust.LastSeenAt = parseTS(cLast)
		c.Customer = &cust
	} else {
		err := row.Scan(&c.ID, &c.CustomerID, &mode, &unread, &lastIn, &lastOut, &created, &updated, &c.Version)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		c.UnreadCount = unread
	}
	c.Mode = domain.ConversationMode(mode)
	c.LastInboundAt = parseTS(lastIn)
	c.LastOutboundAt = parseTS(lastOut)
	c.CreatedAt = parseTS(created)
	c.UpdatedAt = parseTS(updated)
	return &c, nil
}

// GetConversationByID busca a conversa com o cliente embutido.
func (s *Store) GetConversationByID(ctx context.Context, id int64) (*domain.Conversation, error) {
	return s.scanConversation(s.db.QueryRowContext(ctx, `
		SELECT c.id, c.customer_id, c.mode, c.unread_count, c.last_inbound_at, c.last_outbound_at,
		       c.created_at, c.updated_at, c.version,
		       cu.id, cu.wa_jid, cu.phone, cu.push_name, cu.tier, cu.strikes, cu.blocked_until,
		       cu.orders_paid, cu.total_spent_cents, cu.created_at, cu.last_seen_at, cu.version
		FROM conversations c JOIN customers cu ON cu.id = c.customer_id WHERE c.id = ?`, id), true)
}

// GetConversationByCustomer busca a conversa do cliente.
func (s *Store) GetConversationByCustomer(ctx context.Context, customerID int64) (*domain.Conversation, error) {
	return s.scanConversation(s.db.QueryRowContext(ctx, `
		SELECT c.id, c.customer_id, c.mode, c.unread_count, c.last_inbound_at, c.last_outbound_at,
		       c.created_at, c.updated_at, c.version,
		       cu.id, cu.wa_jid, cu.phone, cu.push_name, cu.tier, cu.strikes, cu.blocked_until,
		       cu.orders_paid, cu.total_spent_cents, cu.created_at, cu.last_seen_at, cu.version
		FROM conversations c JOIN customers cu ON cu.id = c.customer_id WHERE c.customer_id = ?`, customerID), true)
}

// SetConversationMode altera entre IA e humano.
func (s *Store) SetConversationMode(ctx context.Context, id int64, mode domain.ConversationMode, now time.Time) error {
	if mode != domain.ModeAI && mode != domain.ModeHuman {
		return domain.Invalid("mode", "modo inválido")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE conversations SET mode = ?, updated_at = ?, version = version + 1 WHERE id = ?`, string(mode), ts(now), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// MarkConversationRead zera o contador de não lidas.
func (s *Store) MarkConversationRead(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE conversations SET unread_count = 0 WHERE id = ?`, id)
	return err
}

// ConversationListItem é uma conversa com prévia da última mensagem.
type ConversationListItem struct {
	Conversation domain.Conversation
	LastMessage  string
	LastAt       time.Time
}

// ListConversations lista conversas com prévia.
func (s *Store) ListConversations(ctx context.Context, mode string, cursor int64, limit int) ([]ConversationListItem, string, error) {
	limit = pageLimit(limit, 50)
	q := `
		SELECT c.id, c.customer_id, c.mode, c.unread_count, c.last_inbound_at, c.last_outbound_at,
		       c.created_at, c.updated_at, c.version,
		       cu.id, cu.wa_jid, cu.phone, cu.push_name, cu.tier, cu.strikes, cu.blocked_until,
		       cu.orders_paid, cu.total_spent_cents, cu.created_at, cu.last_seen_at, cu.version,
		       COALESCE((SELECT m.body FROM messages m WHERE m.conversation_id = c.id ORDER BY m.id DESC LIMIT 1), ''),
		       COALESCE((SELECT m.created_at FROM messages m WHERE m.conversation_id = c.id ORDER BY m.id DESC LIMIT 1), '')
		FROM conversations c JOIN customers cu ON cu.id = c.customer_id WHERE 1=1`
	var args []any
	if mode != "" {
		q += ` AND c.mode = ?`
		args = append(args, mode)
	}
	if cursor > 0 {
		q += ` AND c.id < ?`
		args = append(args, cursor)
	}
	q += ` ORDER BY c.updated_at DESC, c.id DESC LIMIT ?`
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []ConversationListItem
	for rows.Next() {
		var item ConversationListItem
		var c domain.Conversation
		var cMode, created, updated, lastIn, lastOut, ct, blocked, cCreated, cLast string
		var cust domain.Customer
		var lastAt string
		if err := rows.Scan(&c.ID, &c.CustomerID, &cMode, &c.UnreadCount, &lastIn, &lastOut, &created, &updated, &c.Version,
			&cust.ID, &cust.WAJID, &cust.Phone, &cust.PushName, &ct, &cust.Strikes, &blocked,
			&cust.OrdersPaid, &cust.TotalSpentCents, &cCreated, &cLast, &cust.Version,
			&item.LastMessage, &lastAt); err != nil {
			return nil, "", err
		}
		c.Mode = domain.ConversationMode(cMode)
		c.LastInboundAt = parseTS(lastIn)
		c.LastOutboundAt = parseTS(lastOut)
		c.CreatedAt = parseTS(created)
		c.UpdatedAt = parseTS(updated)
		cust.Tier = domain.Tier(ct)
		cust.BlockedUntil = parseTS(blocked)
		cust.CreatedAt = parseTS(cCreated)
		cust.LastSeenAt = parseTS(cLast)
		c.Customer = &cust
		item.Conversation = c
		item.LastAt = parseTS(lastAt)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	var next string
	if len(out) > limit {
		next = cursorString(out[limit].Conversation.ID)
		out = out[:limit]
	}
	return out, next, nil
}

// AddMessage grava a mensagem e atualiza a conversa.
func (s *Store) AddMessage(ctx context.Context, conversationID int64, waMessageID, direction, author, body, mediaKind string, now time.Time) (*domain.Message, error) {
	body = domain.CleanText(body, 4000)
	mediaKind = domain.CleanLine(mediaKind, 40)
	if direction != "in" && direction != "out" {
		return nil, domain.Invalid("direction", "direção inválida")
	}
	switch author {
	case "customer", "bot", "human", "system":
	default:
		return nil, domain.Invalid("author", "autor inválido")
	}
	var msg domain.Message
	err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO messages (conversation_id, wa_message_id, direction, author, body, media_kind, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			conversationID, waMessageID, direction, author, body, mediaKind, ts(now))
		if err != nil {
			return err
		}
		id, err := lastInsertID(res)
		if err != nil {
			return err
		}
		msg = domain.Message{
			ID: id, ConversationID: conversationID, WAMessageID: waMessageID,
			Direction: direction, Author: author, Body: body, MediaKind: mediaKind, CreatedAt: now.UTC(),
		}
		if direction == "in" {
			_, err = tx.ExecContext(ctx, `
				UPDATE conversations SET last_inbound_at = ?, updated_at = ?, version = version + 1,
					unread_count = CASE WHEN mode = 'human' THEN unread_count + 1 ELSE unread_count END
				WHERE id = ?`, ts(now), ts(now), conversationID)
		} else {
			_, err = tx.ExecContext(ctx, `
				UPDATE conversations SET last_outbound_at = ?, updated_at = ?, version = version + 1
				WHERE id = ?`, ts(now), ts(now), conversationID)
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("gravar mensagem: %w", err)
	}
	return &msg, nil
}

// ListMessages lista mensagens em ordem decrescente de id (mais novas primeiro).
func (s *Store) ListMessages(ctx context.Context, conversationID, beforeID int64, limit int) ([]domain.Message, error) {
	limit = pageLimit(limit, 50)
	q := `SELECT id, conversation_id, wa_message_id, direction, author, body, media_kind, created_at
	      FROM messages WHERE conversation_id = ?`
	args := []any{conversationID}
	if beforeID > 0 {
		q += ` AND id < ?`
		args = append(args, beforeID)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Message
	for rows.Next() {
		var m domain.Message
		var created string
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.WAMessageID, &m.Direction, &m.Author, &m.Body, &m.MediaKind, &created); err != nil {
			return nil, err
		}
		m.CreatedAt = parseTS(created)
		out = append(out, m)
	}
	return out, rows.Err()
}

// MarkProcessed registra um ID do WhatsApp. Devolve false se já processado.
func (s *Store) MarkProcessed(ctx context.Context, waMessageID string, customerID int64, now time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO processed_messages (wa_message_id, customer_id, created_at)
		VALUES (?, ?, ?)`, waMessageID, customerID, ts(now))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// CleanupProcessed remove IDs antigos de deduplicação.
func (s *Store) CleanupProcessed(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM processed_messages WHERE created_at < ?`, ts(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
