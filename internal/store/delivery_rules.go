package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"deliverybot/internal/domain"
)

// --- Faixas por distância ---------------------------------------------------

// DeliveryBandInput é a entrada de criação/edição de uma faixa.
type DeliveryBandInput struct {
	Name           string
	MaxDistanceM   int
	FeeCents       int64
	MinOrderCents  int64
	FreeAboveCents int64
	ETAMinMinutes  int
	ETAMaxMinutes  int
	Active         bool
	Position       int
}

func (in *DeliveryBandInput) normalize() error {
	in.Name = domain.CleanLine(in.Name, 80)
	if in.Name == "" {
		return domain.Invalid("name", "informe o nome da faixa")
	}
	if in.MaxDistanceM < 100 || in.MaxDistanceM > 100_000 {
		return domain.Invalid("max_distance_m", "distância deve estar entre 0,1 km e 100 km")
	}
	if !domain.ValidMoney(in.FeeCents) {
		return domain.Invalid("fee_cents", "taxa fora da faixa permitida")
	}
	if !domain.ValidMoney(in.MinOrderCents) {
		return domain.Invalid("min_order_cents", "pedido mínimo fora da faixa permitida")
	}
	if !domain.ValidMoney(in.FreeAboveCents) {
		return domain.Invalid("free_above_cents", "valor de frete grátis fora da faixa permitida")
	}
	if in.FreeAboveCents > 0 && in.FreeAboveCents < in.MinOrderCents {
		return domain.Invalid("free_above_cents", "frete grátis deve ser maior ou igual ao pedido mínimo")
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
	if in.Position < 0 {
		in.Position = 0
	}
	return nil
}

// CreateDeliveryBand cria uma faixa de distância.
func (s *Store) CreateDeliveryBand(ctx context.Context, in DeliveryBandInput, now time.Time) (*domain.DeliveryBand, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	if err := s.ensureBandSlot(ctx, in.MaxDistanceM, 0); err != nil {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO delivery_bands (name, max_distance_m, fee_cents, min_order_cents, free_above_cents,
			eta_min_minutes, eta_max_minutes, active, position, version, created_at, updated_at, deleted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, '')`,
		in.Name, in.MaxDistanceM, in.FeeCents, in.MinOrderCents, in.FreeAboveCents,
		in.ETAMinMinutes, in.ETAMaxMinutes, boolInt(in.Active), in.Position, ts(now), ts(now))
	if err != nil {
		if isUniqueErr(err) {
			return nil, domain.Invalid("max_distance_m", "já existe uma faixa com essa distância")
		}
		return nil, err
	}
	id, err := lastInsertID(res)
	if err != nil {
		return nil, err
	}
	return s.GetDeliveryBand(ctx, id)
}

func (s *Store) ensureBandSlot(ctx context.Context, distanceM int, excludeID int64) error {
	var count, same int
	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(CASE WHEN max_distance_m = ? THEN 1 ELSE 0 END), 0)
		FROM delivery_bands WHERE deleted_at = '' AND id <> ?`, distanceM, excludeID).Scan(&count, &same); err != nil {
		return err
	}
	if same > 0 {
		return domain.Invalid("max_distance_m", "já existe uma faixa com essa distância")
	}
	if count >= 20 {
		return domain.Invalid("bands", "limite de 20 faixas por loja")
	}
	return nil
}

// GetDeliveryBand busca uma faixa (mesmo inativa).
func (s *Store) GetDeliveryBand(ctx context.Context, id int64) (*domain.DeliveryBand, error) {
	var b domain.DeliveryBand
	var active int
	var created, updated, deleted string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, max_distance_m, fee_cents, min_order_cents, free_above_cents,
		       eta_min_minutes, eta_max_minutes, active, position, version, created_at, updated_at, deleted_at
		FROM delivery_bands WHERE id = ?`, id).
		Scan(&b.ID, &b.Name, &b.MaxDistanceM, &b.FeeCents, &b.MinOrderCents, &b.FreeAboveCents,
			&b.ETAMinMinutes, &b.ETAMaxMinutes, &active, &b.Position, &b.Version, &created, &updated, &deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	b.Active = active == 1
	b.CreatedAt = parseTS(created)
	b.UpdatedAt = parseTS(updated)
	b.DeletedAt = parseTS(deleted)
	return &b, nil
}

// ListDeliveryBands lista faixas por distância crescente.
func (s *Store) ListDeliveryBands(ctx context.Context, includeInactive bool) ([]domain.DeliveryBand, error) {
	q := `
		SELECT id, name, max_distance_m, fee_cents, min_order_cents, free_above_cents,
		       eta_min_minutes, eta_max_minutes, active, position, version, created_at, updated_at, deleted_at
		FROM delivery_bands`
	if !includeInactive {
		q += ` WHERE deleted_at = '' AND active = 1`
	}
	q += ` ORDER BY max_distance_m, position, id`
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.DeliveryBand
	for rows.Next() {
		var b domain.DeliveryBand
		var active int
		var created, updated, deleted string
		if err := rows.Scan(&b.ID, &b.Name, &b.MaxDistanceM, &b.FeeCents, &b.MinOrderCents, &b.FreeAboveCents,
			&b.ETAMinMinutes, &b.ETAMaxMinutes, &active, &b.Position, &b.Version, &created, &updated, &deleted); err != nil {
			return nil, err
		}
		b.Active = active == 1
		b.CreatedAt = parseTS(created)
		b.UpdatedAt = parseTS(updated)
		b.DeletedAt = parseTS(deleted)
		out = append(out, b)
	}
	return out, rows.Err()
}

// UpdateDeliveryBand atualiza uma faixa com controle otimista.
func (s *Store) UpdateDeliveryBand(ctx context.Context, id int64, in DeliveryBandInput, version int64, now time.Time) (*domain.DeliveryBand, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	current, err := s.GetDeliveryBand(ctx, id)
	if err != nil {
		return nil, err
	}
	if current.Version != version {
		return nil, domain.ErrVersionConflict
	}
	if err := s.ensureBandSlot(ctx, in.MaxDistanceM, id); err != nil {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE delivery_bands SET name = ?, max_distance_m = ?, fee_cents = ?, min_order_cents = ?,
			free_above_cents = ?, eta_min_minutes = ?, eta_max_minutes = ?, active = ?, position = ?,
			version = version + 1, updated_at = ?
		WHERE id = ? AND version = ?`,
		in.Name, in.MaxDistanceM, in.FeeCents, in.MinOrderCents, in.FreeAboveCents,
		in.ETAMinMinutes, in.ETAMaxMinutes, boolInt(in.Active), in.Position, ts(now), id, version)
	if err != nil {
		if isUniqueErr(err) {
			return nil, domain.Invalid("max_distance_m", "já existe uma faixa com essa distância")
		}
		return nil, err
	}
	if err := checkVersion(res); err != nil {
		return nil, err
	}
	return s.GetDeliveryBand(ctx, id)
}

// DeleteDeliveryBand desativa a faixa (soft delete).
func (s *Store) DeleteDeliveryBand(ctx context.Context, id int64, version int64, now time.Time) error {
	current, err := s.GetDeliveryBand(ctx, id)
	if err != nil {
		return err
	}
	if current.Version != version {
		return domain.ErrVersionConflict
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE delivery_bands SET active = 0, deleted_at = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND version = ?`, ts(now), ts(now), id, version)
	if err != nil {
		return err
	}
	return checkVersion(res)
}

// --- Polígonos --------------------------------------------------------------

// DeliveryPolygonInput é a entrada de criação/edição de um polígono.
type DeliveryPolygonInput struct {
	Name           string
	Kind           string
	Points         []domain.DeliveryPoint
	FeeCents       int64
	MinOrderCents  int64
	FreeAboveCents int64
	ETAMinMinutes  int
	ETAMaxMinutes  int
	Active         bool
}

func (in *DeliveryPolygonInput) normalize() error {
	in.Name = domain.CleanLine(in.Name, 80)
	if in.Name == "" {
		return domain.Invalid("name", "informe o nome da região")
	}
	if in.Kind != "block" && in.Kind != "special" {
		return domain.Invalid("kind", "tipo deve ser block ou special")
	}
	if len(in.Points) < 3 || len(in.Points) > 64 {
		return domain.Invalid("points", "o polígono deve ter entre 3 e 64 pontos")
	}
	seen := make(map[domain.DeliveryPoint]bool, len(in.Points))
	for _, p := range in.Points {
		if p.XM < -100_000 || p.XM > 100_000 || p.YM < -100_000 || p.YM > 100_000 {
			return domain.Invalid("points", "ponto fora do limite de 100 km")
		}
		if seen[p] {
			return domain.Invalid("points", "pontos duplicados")
		}
		seen[p] = true
	}
	poly := domain.DeliveryPolygon{Points: in.Points}
	if poly.AreaM2() < 100 {
		return domain.Invalid("points", "polígono muito pequeno")
	}
	if !domain.ValidMoney(in.FeeCents) {
		return domain.Invalid("fee_cents", "taxa fora da faixa permitida")
	}
	if !domain.ValidMoney(in.MinOrderCents) {
		return domain.Invalid("min_order_cents", "pedido mínimo fora da faixa permitida")
	}
	if !domain.ValidMoney(in.FreeAboveCents) {
		return domain.Invalid("free_above_cents", "valor de frete grátis fora da faixa permitida")
	}
	if in.FreeAboveCents > 0 && in.FreeAboveCents < in.MinOrderCents {
		return domain.Invalid("free_above_cents", "frete grátis deve ser maior ou igual ao pedido mínimo")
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
	return nil
}

// CreateDeliveryPolygon cria uma região desenhada.
func (s *Store) CreateDeliveryPolygon(ctx context.Context, in DeliveryPolygonInput, now time.Time) (*domain.DeliveryPolygon, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM delivery_polygons WHERE deleted_at = ''`).Scan(&count); err != nil {
		return nil, err
	}
	if count >= 50 {
		return nil, domain.Invalid("polygons", "limite de 50 regiões por loja")
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO delivery_polygons (name, kind, points_json, fee_cents, min_order_cents, free_above_cents,
			eta_min_minutes, eta_max_minutes, active, version, created_at, updated_at, deleted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, '')`,
		in.Name, in.Kind, mustJSON(in.Points), in.FeeCents, in.MinOrderCents, in.FreeAboveCents,
		in.ETAMinMinutes, in.ETAMaxMinutes, boolInt(in.Active), ts(now), ts(now))
	if err != nil {
		return nil, err
	}
	id, err := lastInsertID(res)
	if err != nil {
		return nil, err
	}
	return s.GetDeliveryPolygon(ctx, id)
}

// GetDeliveryPolygon busca um polígono (mesmo inativo).
func (s *Store) GetDeliveryPolygon(ctx context.Context, id int64) (*domain.DeliveryPolygon, error) {
	var p domain.DeliveryPolygon
	var active int
	var raw, created, updated, deleted string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, kind, points_json, fee_cents, min_order_cents, free_above_cents,
		       eta_min_minutes, eta_max_minutes, active, version, created_at, updated_at, deleted_at
		FROM delivery_polygons WHERE id = ?`, id).
		Scan(&p.ID, &p.Name, &p.Kind, &raw, &p.FeeCents, &p.MinOrderCents, &p.FreeAboveCents,
			&p.ETAMinMinutes, &p.ETAMaxMinutes, &active, &p.Version, &created, &updated, &deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := jsonUnmarshal(raw, &p.Points); err != nil {
		return nil, fmt.Errorf("pontos do polígono inválidos: %w", err)
	}
	p.Active = active == 1
	p.CreatedAt = parseTS(created)
	p.UpdatedAt = parseTS(updated)
	p.DeletedAt = parseTS(deleted)
	return &p, nil
}

// ListDeliveryPolygons lista as regiões desenhadas.
func (s *Store) ListDeliveryPolygons(ctx context.Context, includeInactive bool) ([]domain.DeliveryPolygon, error) {
	q := `
		SELECT id, name, kind, points_json, fee_cents, min_order_cents, free_above_cents,
		       eta_min_minutes, eta_max_minutes, active, version, created_at, updated_at, deleted_at
		FROM delivery_polygons`
	if !includeInactive {
		q += ` WHERE deleted_at = '' AND active = 1`
	}
	q += ` ORDER BY id`
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.DeliveryPolygon
	for rows.Next() {
		var p domain.DeliveryPolygon
		var active int
		var raw, created, updated, deleted string
		if err := rows.Scan(&p.ID, &p.Name, &p.Kind, &raw, &p.FeeCents, &p.MinOrderCents, &p.FreeAboveCents,
			&p.ETAMinMinutes, &p.ETAMaxMinutes, &active, &p.Version, &created, &updated, &deleted); err != nil {
			return nil, err
		}
		if err := jsonUnmarshal(raw, &p.Points); err != nil {
			return nil, fmt.Errorf("pontos do polígono %d inválidos: %w", p.ID, err)
		}
		p.Active = active == 1
		p.CreatedAt = parseTS(created)
		p.UpdatedAt = parseTS(updated)
		p.DeletedAt = parseTS(deleted)
		out = append(out, p)
	}
	return out, rows.Err()
}

// UpdateDeliveryPolygon atualiza uma região com controle otimista.
func (s *Store) UpdateDeliveryPolygon(ctx context.Context, id int64, in DeliveryPolygonInput, version int64, now time.Time) (*domain.DeliveryPolygon, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	current, err := s.GetDeliveryPolygon(ctx, id)
	if err != nil {
		return nil, err
	}
	if current.Version != version {
		return nil, domain.ErrVersionConflict
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE delivery_polygons SET name = ?, kind = ?, points_json = ?, fee_cents = ?, min_order_cents = ?,
			free_above_cents = ?, eta_min_minutes = ?, eta_max_minutes = ?, active = ?,
			version = version + 1, updated_at = ?
		WHERE id = ? AND version = ?`,
		in.Name, in.Kind, mustJSON(in.Points), in.FeeCents, in.MinOrderCents, in.FreeAboveCents,
		in.ETAMinMinutes, in.ETAMaxMinutes, boolInt(in.Active), ts(now), id, version)
	if err != nil {
		return nil, err
	}
	if err := checkVersion(res); err != nil {
		return nil, err
	}
	return s.GetDeliveryPolygon(ctx, id)
}

// DeleteDeliveryPolygon desativa a região (soft delete).
func (s *Store) DeleteDeliveryPolygon(ctx context.Context, id int64, version int64, now time.Time) error {
	current, err := s.GetDeliveryPolygon(ctx, id)
	if err != nil {
		return err
	}
	if current.Version != version {
		return domain.ErrVersionConflict
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE delivery_polygons SET active = 0, deleted_at = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND version = ?`, ts(now), ts(now), id, version)
	if err != nil {
		return err
	}
	return checkVersion(res)
}

// --- Configuração do simulador ---------------------------------------------

// GetDeliveryConfig devolve a configuração do simulador.
func (s *Store) GetDeliveryConfig(ctx context.Context) (*domain.DeliveryConfig, error) {
	var c domain.DeliveryConfig
	var useAreas int
	var updated string
	var storeLat, storeLng sql.NullFloat64
	err := s.db.QueryRowContext(ctx, `SELECT use_areas, store_lat, store_lng, updated_at FROM delivery_config WHERE id = 1`).
		Scan(&useAreas, &storeLat, &storeLng, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return &domain.DeliveryConfig{UseAreas: true}, nil
	}
	if err != nil {
		return nil, err
	}
	c.UseAreas = useAreas == 1
	c.StoreLat = storeLat.Float64
	c.StoreLng = storeLng.Float64
	c.UpdatedAt = parseTS(updated)
	return &c, nil
}

// UpdateDeliveryConfig grava a configuração do simulador.
func (s *Store) UpdateDeliveryConfig(ctx context.Context, useAreas bool, storeLat, storeLng float64, now time.Time) (*domain.DeliveryConfig, error) {
	_, err := s.db.ExecContext(ctx, `
		UPDATE delivery_config SET use_areas = ?, store_lat = ?, store_lng = ?, updated_at = ? WHERE id = 1`,
		boolInt(useAreas), storeLat, storeLng, ts(now))
	if err != nil {
		return nil, err
	}
	return s.GetDeliveryConfig(ctx)
}

// --- Cotação por distância --------------------------------------------------

// DeliveryQuoteInput reúne os dados da simulação. Mode "area" usa CEP/bairro;
// mode "distance" usa as faixas/polígonos; vazio segue a configuração.
// XM/YM são as coordenadas do ponto no mapa esquemático, em metros a partir
// da loja. Quando informadas, a distância é calculada e os polígonos são
// testados; DistanceM permite simular apenas pela faixa.
type DeliveryQuoteInput struct {
	Mode       string
	CEP        string
	Address    string
	DistanceM  int
	XM         int
	YM         int
	HasPoint   bool
	OrderCents int64
}

// QuoteDelivery resolve a regra de entrega no servidor.
func (s *Store) QuoteDelivery(ctx context.Context, in DeliveryQuoteInput) (*domain.DeliveryQuote, error) {
	if !domain.ValidMoney(in.OrderCents) {
		return nil, domain.Invalid("order_cents", "valor do pedido fora da faixa permitida")
	}
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		cfg, err := s.GetDeliveryConfig(ctx)
		if err != nil {
			return nil, err
		}
		if cfg.UseAreas && (strings.TrimSpace(in.CEP) != "" || strings.TrimSpace(in.Address) != "") {
			mode = "area"
		} else {
			mode = "distance"
		}
	}
	switch mode {
	case "area":
		if strings.TrimSpace(in.CEP) == "" && strings.TrimSpace(in.Address) == "" {
			return nil, domain.Invalid("cep", "informe o CEP ou o endereço")
		}
		return s.quoteArea(ctx, in)
	case "distance":
		if in.HasPoint {
			dist := distanceFromPoint(in.XM, in.YM)
			if dist > 100_000 {
				return nil, domain.Invalid("point", "ponto fora do limite de 100 km")
			}
			in.DistanceM = dist
		}
		if in.DistanceM < 0 || in.DistanceM > 100_000 {
			return nil, domain.Invalid("distance_m", "distância deve estar entre 0 e 100 km")
		}
		return s.quoteDistance(ctx, in)
	default:
		return nil, domain.Invalid("mode", "modo deve ser area ou distance")
	}
}

func (s *Store) quoteArea(ctx context.Context, in DeliveryQuoteInput) (*domain.DeliveryQuote, error) {
	q := &domain.DeliveryQuote{Source: domain.DeliverySourceArea, OrderCents: in.OrderCents}
	area, err := s.FindDeliveryArea(ctx, in.Address, in.CEP)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			q.Reason = "nenhuma área de entrega atende este CEP/endereço"
			return q, nil
		}
		return nil, err
	}
	q.Available = true
	q.Area = area
	applyDeliveryPricing(q, area.FeeCents, area.MinOrderCents, 0, area.ETAMinMinutes, area.ETAMaxMinutes)
	return q, nil
}

func (s *Store) quoteDistance(ctx context.Context, in DeliveryQuoteInput) (*domain.DeliveryQuote, error) {
	q := &domain.DeliveryQuote{
		Source: domain.DeliverySourceBand, DistanceM: in.DistanceM, OrderCents: in.OrderCents,
	}
	polygons, err := s.ListDeliveryPolygons(ctx, false)
	if err != nil {
		return nil, err
	}
	var special *domain.DeliveryPolygon
	var specialArea float64
	if in.HasPoint {
		for i := range polygons {
			p := &polygons[i]
			if !p.Contains(in.XM, in.YM) {
				continue
			}
			if p.Kind == "block" {
				q.Available = false
				q.Blocked = true
				q.Source = domain.DeliverySourcePolygon
				q.Polygon = p
				q.Reason = "Área bloqueada: " + p.Name
				return q, nil
			}
			if p.Kind == "special" {
				area := p.AreaM2()
				if special == nil || area < specialArea {
					special = p
					specialArea = area
				}
			}
		}
	}
	if special != nil {
		q.Available = true
		q.Source = domain.DeliverySourcePolygon
		q.Polygon = special
		applyDeliveryPricing(q, special.FeeCents, special.MinOrderCents, special.FreeAboveCents,
			special.ETAMinMinutes, special.ETAMaxMinutes)
		return q, nil
	}
	bands, err := s.ListDeliveryBands(ctx, false)
	if err != nil {
		return nil, err
	}
	for i := range bands {
		b := &bands[i]
		if in.DistanceM <= b.MaxDistanceM {
			q.Available = true
			q.Source = domain.DeliverySourceBand
			q.Band = b
			applyDeliveryPricing(q, b.FeeCents, b.MinOrderCents, b.FreeAboveCents,
				b.ETAMinMinutes, b.ETAMaxMinutes)
			return q, nil
		}
	}
	q.Reason = "fora da área de entrega"
	return q, nil
}

// distanceFromPoint devolve a distância em metros entre a loja e o ponto.
func distanceFromPoint(xm, ym int) int {
	return int(math.Round(math.Hypot(float64(xm), float64(ym))))
}

func applyDeliveryPricing(q *domain.DeliveryQuote, fee, minOrder, freeAbove int64, etaMin, etaMax int) {
	q.FeeCents = fee
	q.MinOrderCents = minOrder
	q.FreeAboveCents = freeAbove
	q.ETAMinMinutes = etaMin
	q.ETAMaxMinutes = etaMax
	if freeAbove > 0 && q.OrderCents >= freeAbove {
		q.FeeCents = 0
		q.FreeDelivery = true
	}
	q.BelowMin = q.OrderCents < minOrder
}
