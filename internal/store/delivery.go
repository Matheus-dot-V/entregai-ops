package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/text"
)

// --- Áreas de entrega -------------------------------------------------------

// DeliveryAreaInput é a entrada de criação/edição de área.
type DeliveryAreaInput struct {
	Name          string
	CEPPrefixes   string
	FeeCents      int64
	ETAMinMinutes int
	ETAMaxMinutes int
	MinOrderCents int64
	Active        bool
}

func (in *DeliveryAreaInput) normalize() error {
	in.Name = domain.CleanLine(in.Name, 80)
	in.CEPPrefixes = domain.CleanLine(in.CEPPrefixes, 200)
	if in.Name == "" {
		return domain.Invalid("name", "informe o nome do bairro/área")
	}
	if !domain.ValidMoney(in.FeeCents) {
		return domain.Invalid("fee_cents", "taxa fora da faixa permitida")
	}
	if !domain.ValidMoney(in.MinOrderCents) {
		return domain.Invalid("min_order_cents", "pedido mínimo fora da faixa permitida")
	}
	if in.ETAMinMinutes < 0 {
		in.ETAMinMinutes = 0
	}
	if in.ETAMaxMinutes < in.ETAMinMinutes {
		return domain.Invalid("eta_max_minutes", "prazo máximo deve ser >= mínimo")
	}
	if in.ETAMaxMinutes > 600 {
		return domain.Invalid("eta_max_minutes", "prazo máximo não pode passar de 600 minutos")
	}
	for _, p := range strings.Split(in.CEPPrefixes, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if len(p) > 8 || domain.Digits(p) != p {
			return domain.Invalid("cep_prefixes", "use prefixos de CEP numéricos separados por vírgula")
		}
	}
	return nil
}

// CreateDeliveryArea cria uma área.
func (s *Store) CreateDeliveryArea(ctx context.Context, in DeliveryAreaInput, now time.Time) (*domain.DeliveryArea, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO delivery_areas (name, cep_prefixes, fee_cents, eta_min_minutes, eta_max_minutes,
			min_order_cents, active, version, created_at, updated_at, deleted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?, ?, '')`,
		in.Name, in.CEPPrefixes, in.FeeCents, in.ETAMinMinutes, in.ETAMaxMinutes, in.MinOrderCents,
		boolInt(in.Active), ts(now), ts(now))
	if err != nil {
		return nil, err
	}
	id, err := lastInsertID(res)
	if err != nil {
		return nil, err
	}
	return s.GetDeliveryArea(ctx, id)
}

// GetDeliveryArea busca uma área (mesmo inativa).
func (s *Store) GetDeliveryArea(ctx context.Context, id int64) (*domain.DeliveryArea, error) {
	var a domain.DeliveryArea
	var active int
	var created, updated, deleted string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, cep_prefixes, fee_cents, eta_min_minutes, eta_max_minutes, min_order_cents,
		       active, version, created_at, updated_at, deleted_at
		FROM delivery_areas WHERE id = ?`, id).
		Scan(&a.ID, &a.Name, &a.CEPPrefixes, &a.FeeCents, &a.ETAMinMinutes, &a.ETAMaxMinutes,
			&a.MinOrderCents, &active, &a.Version, &created, &updated, &deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.Active = active == 1
	a.CreatedAt = parseTS(created)
	a.UpdatedAt = parseTS(updated)
	a.DeletedAt = parseTS(deleted)
	return &a, nil
}

// ListDeliveryAreas lista áreas na ordem de nome.
func (s *Store) ListDeliveryAreas(ctx context.Context, includeInactive bool) ([]domain.DeliveryArea, error) {
	q := `
		SELECT id, name, cep_prefixes, fee_cents, eta_min_minutes, eta_max_minutes, min_order_cents,
		       active, version, created_at, updated_at, deleted_at
		FROM delivery_areas`
	if !includeInactive {
		q += ` WHERE deleted_at = '' AND active = 1`
	}
	q += ` ORDER BY name, id`
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.DeliveryArea
	for rows.Next() {
		var a domain.DeliveryArea
		var active int
		var created, updated, deleted string
		if err := rows.Scan(&a.ID, &a.Name, &a.CEPPrefixes, &a.FeeCents, &a.ETAMinMinutes, &a.ETAMaxMinutes,
			&a.MinOrderCents, &active, &a.Version, &created, &updated, &deleted); err != nil {
			return nil, err
		}
		a.Active = active == 1
		a.CreatedAt = parseTS(created)
		a.UpdatedAt = parseTS(updated)
		a.DeletedAt = parseTS(deleted)
		out = append(out, a)
	}
	return out, rows.Err()
}

func areaSnapshotJSON(a domain.DeliveryArea) string {
	type snapshot struct {
		Name          string `json:"name"`
		CEPPrefixes   string `json:"cep_prefixes"`
		FeeCents      int64  `json:"fee_cents"`
		ETAMinMinutes int    `json:"eta_min_minutes"`
		ETAMaxMinutes int    `json:"eta_max_minutes"`
		MinOrderCents int64  `json:"min_order_cents"`
		Active        bool   `json:"active"`
		Version       int64  `json:"version"`
	}
	return mustJSON(snapshot{
		Name: a.Name, CEPPrefixes: a.CEPPrefixes, FeeCents: a.FeeCents,
		ETAMinMinutes: a.ETAMinMinutes, ETAMaxMinutes: a.ETAMaxMinutes,
		MinOrderCents: a.MinOrderCents, Active: a.Active, Version: a.Version,
	})
}

func parseAreaSnapshot(raw string) (domain.DeliveryArea, error) {
	var snap struct {
		Name          string `json:"name"`
		CEPPrefixes   string `json:"cep_prefixes"`
		FeeCents      int64  `json:"fee_cents"`
		ETAMinMinutes int    `json:"eta_min_minutes"`
		ETAMaxMinutes int    `json:"eta_max_minutes"`
		MinOrderCents int64  `json:"min_order_cents"`
		Active        bool   `json:"active"`
		Version       int64  `json:"version"`
	}
	if err := jsonUnmarshal(raw, &snap); err != nil {
		return domain.DeliveryArea{}, err
	}
	return domain.DeliveryArea{
		Name: snap.Name, CEPPrefixes: snap.CEPPrefixes, FeeCents: snap.FeeCents,
		ETAMinMinutes: snap.ETAMinMinutes, ETAMaxMinutes: snap.ETAMaxMinutes,
		MinOrderCents: snap.MinOrderCents, Active: snap.Active, Version: snap.Version,
	}, nil
}

// UpdateDeliveryArea atualiza a área e guarda o snapshot anterior.
func (s *Store) UpdateDeliveryArea(ctx context.Context, id int64, in DeliveryAreaInput, version int64, actorID int64, now time.Time) (*domain.DeliveryArea, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	current, err := s.GetDeliveryArea(ctx, id)
	if err != nil {
		return nil, err
	}
	if current.Version != version {
		return nil, domain.ErrVersionConflict
	}
	err = s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO delivery_area_versions (area_id, version, snapshot_json, created_by, created_at)
			VALUES (?, ?, ?, ?, ?)`, id, current.Version, areaSnapshotJSON(*current), actorID, ts(now)); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE delivery_areas SET name = ?, cep_prefixes = ?, fee_cents = ?, eta_min_minutes = ?,
				eta_max_minutes = ?, min_order_cents = ?, active = ?, version = version + 1, updated_at = ?
			WHERE id = ? AND version = ?`,
			in.Name, in.CEPPrefixes, in.FeeCents, in.ETAMinMinutes, in.ETAMaxMinutes, in.MinOrderCents,
			boolInt(in.Active), ts(now), id, version)
		if err != nil {
			return err
		}
		return checkVersion(res)
	})
	if err != nil {
		return nil, err
	}
	return s.GetDeliveryArea(ctx, id)
}

// DeleteDeliveryArea desativa a área e guarda snapshot.
func (s *Store) DeleteDeliveryArea(ctx context.Context, id int64, version int64, actorID int64, now time.Time) error {
	current, err := s.GetDeliveryArea(ctx, id)
	if err != nil {
		return err
	}
	if current.Version != version {
		return domain.ErrVersionConflict
	}
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO delivery_area_versions (area_id, version, snapshot_json, created_by, created_at)
			VALUES (?, ?, ?, ?, ?)`, id, current.Version, areaSnapshotJSON(*current), actorID, ts(now)); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE delivery_areas SET active = 0, deleted_at = ?, version = version + 1, updated_at = ?
			WHERE id = ? AND version = ?`, ts(now), ts(now), id, version)
		if err != nil {
			return err
		}
		return checkVersion(res)
	})
}

// ListDeliveryAreaVersions lista os snapshots históricos.
func (s *Store) ListDeliveryAreaVersions(ctx context.Context, areaID int64) ([]domain.AreaVersion, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, area_id, version, snapshot_json, created_by, created_at
		FROM delivery_area_versions WHERE area_id = ? ORDER BY version DESC`, areaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AreaVersion
	for rows.Next() {
		var v domain.AreaVersion
		var raw, created string
		if err := rows.Scan(&v.ID, &v.AreaID, &v.Version, &raw, &v.CreatedBy, &created); err != nil {
			return nil, err
		}
		snap, err := parseAreaSnapshot(raw)
		if err != nil {
			return nil, err
		}
		snap.ID = areaID
		v.Snapshot = snap
		v.CreatedAt = parseTS(created)
		out = append(out, v)
	}
	return out, rows.Err()
}

// RestoreDeliveryAreaVersion restaura um snapshot como nova versão.
func (s *Store) RestoreDeliveryAreaVersion(ctx context.Context, areaID, version, actorID int64, now time.Time) (*domain.DeliveryArea, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `
		SELECT snapshot_json FROM delivery_area_versions WHERE area_id = ? AND version = ?`, areaID, version).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	snap, err := parseAreaSnapshot(raw)
	if err != nil {
		return nil, fmt.Errorf("snapshot de área inválido: %w", err)
	}
	current, err := s.GetDeliveryArea(ctx, areaID)
	if err != nil {
		return nil, err
	}
	in := DeliveryAreaInput{
		Name: snap.Name, CEPPrefixes: snap.CEPPrefixes, FeeCents: snap.FeeCents,
		ETAMinMinutes: snap.ETAMinMinutes, ETAMaxMinutes: snap.ETAMaxMinutes,
		MinOrderCents: snap.MinOrderCents, Active: true,
	}
	return s.UpdateDeliveryArea(ctx, areaID, in, current.Version, actorID, now)
}

// FindDeliveryArea localiza a área pelo bairro/CEP contidos no endereço.
func (s *Store) FindDeliveryArea(ctx context.Context, addressText, cep string) (*domain.DeliveryArea, error) {
	areas, err := s.ListDeliveryAreas(ctx, false)
	if err != nil {
		return nil, err
	}
	normAddr := text.Normalize(addressText)
	cep = domain.Digits(cep)
	var best *domain.DeliveryArea
	bestLen := 0
	for i := range areas {
		a := &areas[i]
		nameNorm := text.Normalize(a.Name)
		if nameNorm != "" && strings.Contains(" "+normAddr+" ", " "+nameNorm+" ") && len(nameNorm) > bestLen {
			best = a
			bestLen = len(nameNorm)
		}
		if cep != "" {
			for _, p := range strings.Split(a.CEPPrefixes, ",") {
				p = domain.Digits(p)
				if p != "" && strings.HasPrefix(cep, p) && len(p) > bestLen {
					best = a
					bestLen = len(p)
				}
			}
		}
	}
	if best == nil {
		return nil, domain.ErrNotFound
	}
	return best, nil
}

// --- Configuração da loja ---------------------------------------------------

// GetSettings devolve a configuração única.
func (s *Store) GetSettings(ctx context.Context) (*domain.StoreSettings, error) {
	var st domain.StoreSettings
	var override, hoursRaw, messagesRaw, updated string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, store_name, pix_key, pix_holder, min_order_cents, prep_time_min,
		       open_override, hours_json, messages_json, version, updated_at
		FROM store_settings WHERE id = 1`).
		Scan(&st.ID, &st.StoreName, &st.PixKey, &st.PixHolder, &st.MinOrderCents, &st.PrepTimeMin,
			&override, &hoursRaw, &messagesRaw, &st.Version, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	st.OpenOverride = domain.OpenOverride(override)
	st.UpdatedAt = parseTS(updated)
	st.Hours = domain.DefaultHours()
	if err := jsonUnmarshal(hoursRaw, &st.Hours); err != nil {
		return nil, fmt.Errorf("horários inválidos no banco: %w", err)
	}
	st.Messages = domain.DefaultMessages()
	if err := jsonUnmarshal(messagesRaw, &st.Messages); err != nil {
		return nil, fmt.Errorf("mensagens inválidas no banco: %w", err)
	}
	return &st, nil
}

// UpdateSettings valida e grava a configuração com controle otimista.
func (s *Store) UpdateSettings(ctx context.Context, in domain.StoreSettings, version int64, now time.Time) (*domain.StoreSettings, error) {
	in.StoreName = domain.CleanLine(in.StoreName, 80)
	in.PixKey = domain.CleanLine(in.PixKey, 200)
	in.PixHolder = domain.CleanLine(in.PixHolder, 120)
	if in.StoreName == "" {
		return nil, domain.Invalid("store_name", "informe o nome da loja")
	}
	if !domain.ValidMoney(in.MinOrderCents) {
		return nil, domain.Invalid("min_order_cents", "pedido mínimo fora da faixa permitida")
	}
	if in.PrepTimeMin < 0 || in.PrepTimeMin > 240 {
		return nil, domain.Invalid("prep_time_min", "tempo de preparo deve estar entre 0 e 240 minutos")
	}
	switch in.OpenOverride {
	case domain.OpenAuto, domain.OpenAlways, domain.OpenClosed:
	default:
		return nil, domain.Invalid("open_override", "valor inválido")
	}
	if err := domain.ValidateHours(in.Hours); err != nil {
		return nil, err
	}
	if in.Messages == nil {
		in.Messages = domain.DefaultMessages()
	}
	if err := domain.ValidateMessages(in.Messages); err != nil {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE store_settings SET store_name = ?, pix_key = ?, pix_holder = ?, min_order_cents = ?,
			prep_time_min = ?, open_override = ?, hours_json = ?, messages_json = ?,
			version = version + 1, updated_at = ?
		WHERE id = 1 AND version = ?`,
		in.StoreName, in.PixKey, in.PixHolder, in.MinOrderCents, in.PrepTimeMin, string(in.OpenOverride),
		mustJSON(in.Hours), mustJSON(in.Messages), ts(now), version)
	if err != nil {
		return nil, err
	}
	if err := checkVersion(res); err != nil {
		return nil, err
	}
	return s.GetSettings(ctx)
}
