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

// --- Usuários ---------------------------------------------------------------

// CreateUser insere um usuário e devolve o registro criado.
func (s *Store) CreateUser(ctx context.Context, email, name, passwordHash string, role domain.Role, now time.Time) (*domain.User, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO users (email, name, password_hash, role, active, version, created_at, updated_at)
		VALUES (?, ?, ?, ?, 1, 1, ?, ?)`,
		email, name, passwordHash, string(role), ts(now), ts(now))
	if err != nil {
		if isUniqueErr(err) {
			return nil, domain.ErrDuplicate
		}
		return nil, fmt.Errorf("criar usuário: %w", err)
	}
	id, err := lastInsertID(res)
	if err != nil {
		return nil, err
	}
	return s.GetUserByID(ctx, id)
}

// GetUserByID busca um usuário (inclusive inativo).
func (s *Store) GetUserByID(ctx context.Context, id int64) (*domain.User, error) {
	return s.scanUser(s.db.QueryRowContext(ctx, `
		SELECT id, email, name, password_hash, role, active, version, created_at, updated_at
		FROM users WHERE id = ?`, id))
}

// GetUserByEmail busca um usuário pelo e-mail (case-insensitive).
func (s *Store) GetUserByEmail(ctx context.Context, email string) (*domain.User, error) {
	return s.scanUser(s.db.QueryRowContext(ctx, `
		SELECT id, email, name, password_hash, role, active, version, created_at, updated_at
		FROM users WHERE email = ?`, strings.TrimSpace(strings.ToLower(email))))
}

func (s *Store) scanUser(row *sql.Row) (*domain.User, error) {
	var u domain.User
	var role string
	var active int
	var created, updated string
	err := row.Scan(&u.ID, &u.Email, &u.Name, &u.PasswordHash, &role, &active, &u.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("ler usuário: %w", err)
	}
	u.Role = domain.Role(role)
	u.Active = active == 1
	u.CreatedAt = parseTS(created)
	u.UpdatedAt = parseTS(updated)
	return &u, nil
}

// ListUsers lista usuários ativos (ou todos) em ordem de id.
func (s *Store) ListUsers(ctx context.Context, includeInactive bool) ([]domain.User, error) {
	q := `SELECT id, email, name, password_hash, role, active, version, created_at, updated_at FROM users`
	if !includeInactive {
		q += ` WHERE active = 1`
	}
	q += ` ORDER BY id`
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("listar usuários: %w", err)
	}
	defer rows.Close()
	var out []domain.User
	for rows.Next() {
		var u domain.User
		var role string
		var active int
		var created, updated string
		if err := rows.Scan(&u.ID, &u.Email, &u.Name, &u.PasswordHash, &role, &active, &u.Version, &created, &updated); err != nil {
			return nil, err
		}
		u.Role = domain.Role(role)
		u.Active = active == 1
		u.CreatedAt = parseTS(created)
		u.UpdatedAt = parseTS(updated)
		out = append(out, u)
	}
	return out, rows.Err()
}

// UpdateUser aplica edição otimista. passwordHash nil mantém a senha atual.
func (s *Store) UpdateUser(ctx context.Context, id int64, name string, role domain.Role, active bool, passwordHash *string, version int64, now time.Time) (*domain.User, error) {
	current, err := s.GetUserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if current.Version != version {
		return nil, domain.ErrVersionConflict
	}
	hash := current.PasswordHash
	if passwordHash != nil {
		hash = *passwordHash
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE users SET name = ?, role = ?, active = ?, password_hash = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND version = ?`,
		name, string(role), boolInt(active), hash, ts(now), id, version)
	if err != nil {
		return nil, fmt.Errorf("atualizar usuário: %w", err)
	}
	if err := checkVersion(res); err != nil {
		return nil, err
	}
	return s.GetUserByID(ctx, id)
}

// DeactivateUser desativa um usuário sem apagar o histórico.
func (s *Store) DeactivateUser(ctx context.Context, id int64, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE users SET active = 0, version = version + 1, updated_at = ? WHERE id = ? AND active = 1`, ts(now), id)
	if err != nil {
		return fmt.Errorf("desativar usuário: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// CountActiveAdmins conta administradores ativos (proteção contra remover o último).
func (s *Store) CountActiveAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND active = 1`).Scan(&n)
	return n, err
}

// --- Sessões ----------------------------------------------------------------

// CreateSession grava uma sessão com token já hasheado.
func (s *Store) CreateSession(ctx context.Context, tokenHash, csrf string, userID int64, expires time.Time, ip, userAgent string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, csrf_token, created_at, expires_at, step_up_until, ip, user_agent, last_seen_at)
		VALUES (?, ?, ?, ?, ?, '', ?, ?, ?)`,
		tokenHash, userID, csrf, ts(now), ts(expires), ip, userAgent, ts(now))
	if err != nil {
		return fmt.Errorf("criar sessão: %w", err)
	}
	return nil
}

// GetSession busca uma sessão válida e o usuário associado. Sessão expirada é
// removida e retorna ErrNotFound; usuário inativo retorna ErrUnauthorized.
func (s *Store) GetSession(ctx context.Context, tokenHash string, now time.Time) (*domain.Session, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT s.token_hash, s.user_id, s.csrf_token, s.created_at, s.expires_at, s.step_up_until,
		       s.ip, s.user_agent, s.last_seen_at,
		       u.id, u.email, u.name, u.password_hash, u.role, u.active, u.version, u.created_at, u.updated_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ?`, tokenHash)

	var sess domain.Session
	var csrf, created, expires, stepUp, lastSeen, ip, ua string
	var u domain.User
	var role string
	var active int
	var uCreated, uUpdated string
	err := row.Scan(&sess.TokenHash, &sess.UserID, &csrf, &created, &expires, &stepUp, &ip, &ua, &lastSeen,
		&u.ID, &u.Email, &u.Name, &u.PasswordHash, &role, &active, &u.Version, &uCreated, &uUpdated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("ler sessão: %w", err)
	}
	sess.CSRFToken = csrf
	sess.CreatedAt = parseTS(created)
	sess.ExpiresAt = parseTS(expires)
	sess.StepUpUntil = parseTS(stepUp)
	sess.LastSeenAt = parseTS(lastSeen)
	sess.IP = ip
	sess.UserAgent = ua
	u.Role = domain.Role(role)
	u.Active = active == 1
	u.CreatedAt = parseTS(uCreated)
	u.UpdatedAt = parseTS(uUpdated)
	sess.User = u

	if !sess.ExpiresAt.After(now) {
		_ = s.DeleteSession(ctx, tokenHash)
		return nil, domain.ErrNotFound
	}
	if !u.Active {
		return nil, domain.ErrUnauthorized
	}
	return &sess, nil
}

// TouchSession atualiza last_seen no máximo a cada minuto.
func (s *Store) TouchSession(ctx context.Context, tokenHash string, now time.Time) {
	_, _ = s.db.ExecContext(ctx, `
		UPDATE sessions SET last_seen_at = ?
		WHERE token_hash = ? AND last_seen_at < ?`,
		ts(now), tokenHash, ts(now.Add(-time.Minute)))
}

// SetStepUp registra a janela de reautenticação.
func (s *Store) SetStepUp(ctx context.Context, tokenHash string, until time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET step_up_until = ? WHERE token_hash = ?`, ts(until), tokenHash)
	if err != nil {
		return fmt.Errorf("gravar step-up: %w", err)
	}
	return nil
}

// DeleteSession invalida uma sessão.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// DeleteUserSessions invalida as sessões de um usuário, preservando opcionalmente
// a sessão atual (exceptHash vazio remove todas).
func (s *Store) DeleteUserSessions(ctx context.Context, userID int64, exceptHash string) error {
	if strings.TrimSpace(exceptHash) == "" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, exceptHash)
	return err
}

// DeleteExpiredSessions remove sessões vencidas.
func (s *Store) DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, ts(now))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// --- Tentativas de login ----------------------------------------------------

// RecordLoginAttempt registra sucesso/fracasso para limitar força bruta.
func (s *Store) RecordLoginAttempt(ctx context.Context, identifier, ip string, success bool, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO login_attempts (identifier, ip, success, created_at) VALUES (?, ?, ?, ?)`,
		strings.ToLower(strings.TrimSpace(identifier)), ip, boolInt(success), ts(now))
	return err
}

// CountRecentLoginFailures conta falhas por identificador E por IP.
func (s *Store) CountRecentLoginFailures(ctx context.Context, identifier, ip string, since time.Time) (byIdentifier int, byIP int, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM login_attempts
		WHERE identifier = ? AND success = 0 AND created_at > ?`,
		strings.ToLower(strings.TrimSpace(identifier)), ts(since)).Scan(&byIdentifier)
	if err != nil {
		return 0, 0, err
	}
	err = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM login_attempts
		WHERE ip = ? AND success = 0 AND created_at > ?`, ip, ts(since)).Scan(&byIP)
	return byIdentifier, byIP, err
}

// CleanupLoginAttempts remove tentativas antigas.
func (s *Store) CleanupLoginAttempts(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM login_attempts WHERE created_at < ?`, ts(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// --- Auditoria --------------------------------------------------------------

// InsertAudit grava um evento de auditoria. Antes/depois são JSON.
func (s *Store) InsertAudit(ctx context.Context, e domain.AuditEntry) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_log (actor_type, actor_id, actor_label, action, entity_type, entity_id,
		                       before_json, after_json, ip, user_agent, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(e.ActorType), e.ActorID, e.ActorLabel, e.Action, e.EntityType, e.EntityID,
		e.BeforeJSON, e.AfterJSON, e.IP, e.UserAgent, ts(e.CreatedAt))
	if err != nil {
		return fmt.Errorf("gravar auditoria: %w", err)
	}
	return nil
}

// AuditFilter filtra a listagem de auditoria.
type AuditFilter struct {
	ActorType  string
	Action     string
	EntityType string
	EntityID   int64
	From       time.Time
	To         time.Time
	Cursor     int64
	Limit      int
}

// ListAudit devolve auditoria em ordem decrescente de id.
func (s *Store) ListAudit(ctx context.Context, f AuditFilter) ([]domain.AuditEntry, string, error) {
	limit := pageLimit(f.Limit, 50)
	q := `SELECT id, actor_type, actor_id, actor_label, action, entity_type, entity_id,
	             before_json, after_json, ip, user_agent, created_at
	      FROM audit_log WHERE 1=1`
	var args []any
	if f.ActorType != "" {
		q += ` AND actor_type = ?`
		args = append(args, f.ActorType)
	}
	if f.Action != "" {
		q += ` AND action = ?`
		args = append(args, f.Action)
	}
	if f.EntityType != "" {
		q += ` AND entity_type = ?`
		args = append(args, f.EntityType)
	}
	if f.EntityID > 0 {
		q += ` AND entity_id = ?`
		args = append(args, f.EntityID)
	}
	if !f.From.IsZero() {
		q += ` AND created_at >= ?`
		args = append(args, ts(f.From))
	}
	if !f.To.IsZero() {
		q += ` AND created_at <= ?`
		args = append(args, ts(f.To))
	}
	if f.Cursor > 0 {
		q += ` AND id < ?`
		args = append(args, f.Cursor)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", fmt.Errorf("listar auditoria: %w", err)
	}
	defer rows.Close()
	var out []domain.AuditEntry
	for rows.Next() {
		var e domain.AuditEntry
		var actor, created string
		if err := rows.Scan(&e.ID, &actor, &e.ActorID, &e.ActorLabel, &e.Action, &e.EntityType, &e.EntityID,
			&e.BeforeJSON, &e.AfterJSON, &e.IP, &e.UserAgent, &created); err != nil {
			return nil, "", err
		}
		e.ActorType = domain.ActorType(actor)
		e.CreatedAt = parseTS(created)
		out = append(out, e)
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

// --- Orçamento de LLM -------------------------------------------------------

// ReserveBudget tenta reservar custo máximo de uma chamada. A reserva já conta
// como gasto, então nunca ultrapassa o teto mesmo com chamadas concorrentes.
func (s *Store) ReserveBudget(ctx context.Context, day string, costMicros int64, isNew bool, globalCapMicros, newCapMicros int64) error {
	if costMicros < 0 {
		return domain.Invalid("cost", "custo negativo")
	}
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO daily_budget (day, spent_micros, new_spent_micros) VALUES (?, 0, 0) ON CONFLICT(day) DO NOTHING`, day); err != nil {
			return err
		}
		var spent, newSpent int64
		if err := tx.QueryRowContext(ctx, `SELECT spent_micros, new_spent_micros FROM daily_budget WHERE day = ?`, day).Scan(&spent, &newSpent); err != nil {
			return err
		}
		if spent+costMicros > globalCapMicros {
			return domain.ErrBudgetExceeded
		}
		if isNew && newSpent+costMicros > newCapMicros {
			return domain.ErrBudgetExceeded
		}
		if isNew {
			_, err := tx.ExecContext(ctx, `UPDATE daily_budget SET spent_micros = spent_micros + ?, new_spent_micros = new_spent_micros + ? WHERE day = ?`, costMicros, costMicros, day)
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE daily_budget SET spent_micros = spent_micros + ? WHERE day = ?`, costMicros, day)
		return err
	})
}

// SettleBudget ajusta a reserva para o custo real e registra o uso de tokens.
func (s *Store) SettleBudget(ctx context.Context, day string, reservedMicros, actualMicros int64, isNew bool, customerID int64, tier string, promptTokens, completionTokens int, now time.Time) error {
	if actualMicros < 0 {
		actualMicros = 0
	}
	diff := actualMicros - reservedMicros
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if diff != 0 {
			if isNew {
				if _, err := tx.ExecContext(ctx, `UPDATE daily_budget SET spent_micros = MAX(0, spent_micros + ?), new_spent_micros = MAX(0, new_spent_micros + ?) WHERE day = ?`, diff, diff, day); err != nil {
					return err
				}
			} else {
				if _, err := tx.ExecContext(ctx, `UPDATE daily_budget SET spent_micros = MAX(0, spent_micros + ?) WHERE day = ?`, diff, day); err != nil {
					return err
				}
			}
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO llm_usage (day, customer_id, tier, prompt_tokens, completion_tokens, cost_micros, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			day, customerID, tier, promptTokens, completionTokens, actualMicros, ts(now))
		return err
	})
}

// BudgetSnapshot devolve o consumo do dia.
func (s *Store) BudgetSnapshot(ctx context.Context, day string) (domain.DailyBudget, error) {
	var b domain.DailyBudget
	err := s.db.QueryRowContext(ctx, `SELECT day, spent_micros, new_spent_micros FROM daily_budget WHERE day = ?`, day).
		Scan(&b.Day, &b.SpentMicros, &b.NewSpentMicros)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.DailyBudget{Day: day}, nil
	}
	if err != nil {
		return domain.DailyBudget{}, err
	}
	return b, nil
}

// CustomerSpentToday soma o custo de um cliente no dia.
func (s *Store) CustomerSpentToday(ctx context.Context, day string, customerID int64) (int64, error) {
	var v int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(cost_micros), 0) FROM llm_usage WHERE day = ? AND customer_id = ?`, day, customerID).Scan(&v)
	return v, err
}

// UsageDay é o agregado diário exposto nas métricas.
type UsageDay struct {
	Day        string `json:"day"`
	CostMicros int64  `json:"cost_micros"`
	NewMicros  int64  `json:"new_micros"`
	Prompt     int64  `json:"prompt_tokens"`
	Completion int64  `json:"completion_tokens"`
}

// UsageByTier é o gasto diário por tier.
type UsageByTier struct {
	Tier       string `json:"tier"`
	CostMicros int64  `json:"cost_micros"`
}

// ListUsageDays devolve os últimos N dias que têm registro (inclui dias sem uso
// por meio do calendário do chamador).
func (s *Store) ListUsageDays(ctx context.Context, sinceDay string) ([]UsageDay, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT day, COALESCE(SUM(cost_micros), 0),
		       COALESCE(SUM(CASE WHEN tier = 'new' THEN cost_micros ELSE 0 END), 0),
		       COALESCE(SUM(prompt_tokens), 0), COALESCE(SUM(completion_tokens), 0)
		FROM llm_usage WHERE day >= ? GROUP BY day ORDER BY day`, sinceDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageDay
	for rows.Next() {
		var u UsageDay
		if err := rows.Scan(&u.Day, &u.CostMicros, &u.NewMicros, &u.Prompt, &u.Completion); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UsageTodayByTier agrega o gasto de hoje por tier.
func (s *Store) UsageTodayByTier(ctx context.Context, day string) ([]UsageByTier, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT tier, COALESCE(SUM(cost_micros), 0) FROM llm_usage
		WHERE day = ? GROUP BY tier ORDER BY cost_micros DESC`, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageByTier
	for rows.Next() {
		var u UsageByTier
		if err := rows.Scan(&u.Tier, &u.CostMicros); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
