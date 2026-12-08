package adminapi

import (
	"net/http"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/store"
)

// --- DTOs -------------------------------------------------------------------

type bandDTO struct {
	ID             int64      `json:"id"`
	Name           string     `json:"name"`
	MaxDistanceM   int        `json:"max_distance_m"`
	FeeCents       int64      `json:"fee_cents"`
	FeeBRL         string     `json:"fee_brl"`
	MinOrderCents  int64      `json:"min_order_cents"`
	MinOrderBRL    string     `json:"min_order_brl"`
	FreeAboveCents int64      `json:"free_above_cents"`
	FreeAboveBRL   string     `json:"free_above_brl"`
	ETAMinMinutes  int        `json:"eta_min_minutes"`
	ETAMaxMinutes  int        `json:"eta_max_minutes"`
	Active         bool       `json:"active"`
	Position       int        `json:"position"`
	Version        int64      `json:"version"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	DeletedAt      *time.Time `json:"deleted_at"`
}

func toBandDTO(b domain.DeliveryBand) bandDTO {
	return bandDTO{
		ID: b.ID, Name: b.Name, MaxDistanceM: b.MaxDistanceM,
		FeeCents: b.FeeCents, FeeBRL: domain.FormatBRL(b.FeeCents),
		MinOrderCents: b.MinOrderCents, MinOrderBRL: domain.FormatBRL(b.MinOrderCents),
		FreeAboveCents: b.FreeAboveCents, FreeAboveBRL: domain.FormatBRL(b.FreeAboveCents),
		ETAMinMinutes: b.ETAMinMinutes, ETAMaxMinutes: b.ETAMaxMinutes,
		Active: b.Active, Position: b.Position, Version: b.Version,
		CreatedAt: b.CreatedAt.UTC(), UpdatedAt: b.UpdatedAt.UTC(), DeletedAt: timePtr(b.DeletedAt),
	}
}

type polygonDTO struct {
	ID             int64                  `json:"id"`
	Name           string                 `json:"name"`
	Kind           string                 `json:"kind"`
	Points         []domain.DeliveryPoint `json:"points"`
	FeeCents       int64                  `json:"fee_cents"`
	FeeBRL         string                 `json:"fee_brl"`
	MinOrderCents  int64                  `json:"min_order_cents"`
	MinOrderBRL    string                 `json:"min_order_brl"`
	FreeAboveCents int64                  `json:"free_above_cents"`
	FreeAboveBRL   string                 `json:"free_above_brl"`
	ETAMinMinutes  int                    `json:"eta_min_minutes"`
	ETAMaxMinutes  int                    `json:"eta_max_minutes"`
	Active         bool                   `json:"active"`
	Version        int64                  `json:"version"`
	CreatedAt      time.Time              `json:"created_at"`
	UpdatedAt      time.Time              `json:"updated_at"`
	DeletedAt      *time.Time             `json:"deleted_at"`
}

func toPolygonDTO(p domain.DeliveryPolygon) polygonDTO {
	points := p.Points
	if points == nil {
		points = []domain.DeliveryPoint{}
	}
	return polygonDTO{
		ID: p.ID, Name: p.Name, Kind: p.Kind, Points: points,
		FeeCents: p.FeeCents, FeeBRL: domain.FormatBRL(p.FeeCents),
		MinOrderCents: p.MinOrderCents, MinOrderBRL: domain.FormatBRL(p.MinOrderCents),
		FreeAboveCents: p.FreeAboveCents, FreeAboveBRL: domain.FormatBRL(p.FreeAboveCents),
		ETAMinMinutes: p.ETAMinMinutes, ETAMaxMinutes: p.ETAMaxMinutes,
		Active: p.Active, Version: p.Version,
		CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(), DeletedAt: timePtr(p.DeletedAt),
	}
}

type deliveryConfigDTO struct {
	UseAreas  bool      `json:"use_areas"`
	StoreLat  float64   `json:"store_lat"`
	StoreLng  float64   `json:"store_lng"`
	UpdatedAt time.Time `json:"updated_at"`
}

type deliveryRefDTO struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"`
}

type deliveryQuoteDTO struct {
	Available      bool            `json:"available"`
	Blocked        bool            `json:"blocked"`
	Source         string          `json:"source"`
	Reason         string          `json:"reason"`
	DistanceM      int             `json:"distance_m"`
	OrderCents     int64           `json:"order_cents"`
	OrderBRL       string          `json:"order_brl"`
	FeeCents       int64           `json:"fee_cents"`
	FeeBRL         string          `json:"fee_brl"`
	MinOrderCents  int64           `json:"min_order_cents"`
	MinOrderBRL    string          `json:"min_order_brl"`
	FreeAboveCents int64           `json:"free_above_cents"`
	FreeAboveBRL   string          `json:"free_above_brl"`
	FreeDelivery   bool            `json:"free_delivery"`
	BelowMin       bool            `json:"below_min"`
	ETAMinMinutes  int             `json:"eta_min_minutes"`
	ETAMaxMinutes  int             `json:"eta_max_minutes"`
	Area           *deliveryRefDTO `json:"area,omitempty"`
	Band           *deliveryRefDTO `json:"band,omitempty"`
	Polygon        *deliveryRefDTO `json:"polygon,omitempty"`
}

func toDeliveryQuoteDTO(q domain.DeliveryQuote) deliveryQuoteDTO {
	out := deliveryQuoteDTO{
		Available: q.Available, Blocked: q.Blocked, Source: q.Source, Reason: q.Reason,
		DistanceM: q.DistanceM, OrderCents: q.OrderCents, OrderBRL: domain.FormatBRL(q.OrderCents),
		FeeCents: q.FeeCents, FeeBRL: domain.FormatBRL(q.FeeCents),
		MinOrderCents: q.MinOrderCents, MinOrderBRL: domain.FormatBRL(q.MinOrderCents),
		FreeAboveCents: q.FreeAboveCents, FreeAboveBRL: domain.FormatBRL(q.FreeAboveCents),
		FreeDelivery: q.FreeDelivery, BelowMin: q.BelowMin,
		ETAMinMinutes: q.ETAMinMinutes, ETAMaxMinutes: q.ETAMaxMinutes,
	}
	if q.Area != nil {
		out.Area = &deliveryRefDTO{ID: q.Area.ID, Name: q.Area.Name}
	}
	if q.Band != nil {
		out.Band = &deliveryRefDTO{ID: q.Band.ID, Name: q.Band.Name}
	}
	if q.Polygon != nil {
		out.Polygon = &deliveryRefDTO{ID: q.Polygon.ID, Name: q.Polygon.Name, Kind: q.Polygon.Kind}
	}
	return out
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// --- Faixas por distância ---------------------------------------------------

type bandRequest struct {
	Name            string `json:"name"`
	MaxDistanceM    int    `json:"max_distance_m"`
	FeeCents        int64  `json:"fee_cents"`
	MinOrderCents   int64  `json:"min_order_cents"`
	FreeAboveCents  int64  `json:"free_above_cents"`
	ETAMinMinutes   int    `json:"eta_min_minutes"`
	ETAMaxMinutes   int    `json:"eta_max_minutes"`
	Active          *bool  `json:"active"`
	Position        int    `json:"position"`
	ExpectedVersion int64  `json:"expected_version"`
}

func (req bandRequest) toInput() store.DeliveryBandInput {
	in := store.DeliveryBandInput{
		Name: req.Name, MaxDistanceM: req.MaxDistanceM, FeeCents: req.FeeCents,
		MinOrderCents: req.MinOrderCents, FreeAboveCents: req.FreeAboveCents,
		ETAMinMinutes: req.ETAMinMinutes, ETAMaxMinutes: req.ETAMaxMinutes,
		Position: req.Position, Active: true,
	}
	if req.Active != nil {
		in.Active = *req.Active
	}
	return in
}

func (s *Server) handleListBands(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.ListDeliveryBands(r.Context(), queryBool(r, "include_inactive", false))
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]bandDTO, 0, len(rows))
	for _, b := range rows {
		out = append(out, toBandDTO(b))
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleGetBand(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	b, err := s.st.GetDeliveryBand(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	etag(w, b.Version)
	writeData(w, http.StatusOK, toBandDTO(*b))
}

func (s *Server) handleCreateBand(w http.ResponseWriter, r *http.Request) {
	var req bandRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	b, err := s.st.CreateDeliveryBand(r.Context(), req.toInput(), time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "delivery.band_create", "delivery_band", b.ID, nil, toBandDTO(*b))
	etag(w, b.Version)
	writeData(w, http.StatusCreated, toBandDTO(*b))
}

func (s *Server) handleUpdateBand(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req bandRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	current, err := s.st.GetDeliveryBand(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	version := req.ExpectedVersion
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "a faixa foi alterada; recarregue", nil)
		return
	}
	in := req.toInput()
	if in.Name == "" {
		in.Name = current.Name
	}
	if req.Active == nil {
		in.Active = current.Active
	}
	b, err := s.st.UpdateDeliveryBand(r.Context(), id, in, version, time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "delivery.band_update", "delivery_band", id, toBandDTO(*current), toBandDTO(*b))
	etag(w, b.Version)
	writeData(w, http.StatusOK, toBandDTO(*b))
}

func (s *Server) handleDeleteBand(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	current, err := s.st.GetDeliveryBand(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	version := queryInt64(r, "version", current.Version)
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "a faixa foi alterada; recarregue", nil)
		return
	}
	if err := s.st.DeleteDeliveryBand(r.Context(), id, version, time.Now().UTC()); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "delivery.band_delete", "delivery_band", id, toBandDTO(*current), nil)
	w.WriteHeader(http.StatusNoContent)
}

// --- Polígonos --------------------------------------------------------------

type polygonRequest struct {
	Name            string                 `json:"name"`
	Kind            string                 `json:"kind"`
	Points          []domain.DeliveryPoint `json:"points"`
	FeeCents        int64                  `json:"fee_cents"`
	MinOrderCents   int64                  `json:"min_order_cents"`
	FreeAboveCents  int64                  `json:"free_above_cents"`
	ETAMinMinutes   int                    `json:"eta_min_minutes"`
	ETAMaxMinutes   int                    `json:"eta_max_minutes"`
	Active          *bool                  `json:"active"`
	ExpectedVersion int64                  `json:"expected_version"`
}

func (req polygonRequest) toInput() store.DeliveryPolygonInput {
	in := store.DeliveryPolygonInput{
		Name: req.Name, Kind: req.Kind, Points: req.Points, FeeCents: req.FeeCents,
		MinOrderCents: req.MinOrderCents, FreeAboveCents: req.FreeAboveCents,
		ETAMinMinutes: req.ETAMinMinutes, ETAMaxMinutes: req.ETAMaxMinutes, Active: true,
	}
	if req.Active != nil {
		in.Active = *req.Active
	}
	return in
}

func (s *Server) handleListPolygons(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.ListDeliveryPolygons(r.Context(), queryBool(r, "include_inactive", false))
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]polygonDTO, 0, len(rows))
	for _, p := range rows {
		out = append(out, toPolygonDTO(p))
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleGetPolygon(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	p, err := s.st.GetDeliveryPolygon(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	etag(w, p.Version)
	writeData(w, http.StatusOK, toPolygonDTO(*p))
}

func (s *Server) handleCreatePolygon(w http.ResponseWriter, r *http.Request) {
	var req polygonRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := s.st.CreateDeliveryPolygon(r.Context(), req.toInput(), time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "delivery.polygon_create", "delivery_polygon", p.ID, nil, toPolygonDTO(*p))
	etag(w, p.Version)
	writeData(w, http.StatusCreated, toPolygonDTO(*p))
}

func (s *Server) handleUpdatePolygon(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req polygonRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	current, err := s.st.GetDeliveryPolygon(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	version := req.ExpectedVersion
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "a região foi alterada; recarregue", nil)
		return
	}
	in := req.toInput()
	if in.Name == "" {
		in.Name = current.Name
	}
	if in.Kind == "" {
		in.Kind = current.Kind
	}
	if len(in.Points) == 0 {
		in.Points = current.Points
	}
	if req.Active == nil {
		in.Active = current.Active
	}
	p, err := s.st.UpdateDeliveryPolygon(r.Context(), id, in, version, time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "delivery.polygon_update", "delivery_polygon", id, toPolygonDTO(*current), toPolygonDTO(*p))
	etag(w, p.Version)
	writeData(w, http.StatusOK, toPolygonDTO(*p))
}

func (s *Server) handleDeletePolygon(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	current, err := s.st.GetDeliveryPolygon(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	version := queryInt64(r, "version", current.Version)
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "a região foi alterada; recarregue", nil)
		return
	}
	if err := s.st.DeleteDeliveryPolygon(r.Context(), id, version, time.Now().UTC()); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "delivery.polygon_delete", "delivery_polygon", id, toPolygonDTO(*current), nil)
	w.WriteHeader(http.StatusNoContent)
}

// --- Configuração e cotação -------------------------------------------------

func (s *Server) handleGetDeliveryConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.st.GetDeliveryConfig(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeData(w, http.StatusOK, deliveryConfigDTO{UseAreas: cfg.UseAreas, StoreLat: cfg.StoreLat, StoreLng: cfg.StoreLng, UpdatedAt: cfg.UpdatedAt.UTC()})
}

type deliveryConfigRequest struct {
	UseAreas *bool    `json:"use_areas"`
	StoreLat *float64 `json:"store_lat"`
	StoreLng *float64 `json:"store_lng"`
}

func (s *Server) handleUpdateDeliveryConfig(w http.ResponseWriter, r *http.Request) {
	var req deliveryConfigRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	before, err := s.st.GetDeliveryConfig(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	useAreas := before.UseAreas
	if req.UseAreas != nil {
		useAreas = *req.UseAreas
	}
	storeLat := before.StoreLat
	if req.StoreLat != nil {
		storeLat = *req.StoreLat
	}
	storeLng := before.StoreLng
	if req.StoreLng != nil {
		storeLng = *req.StoreLng
	}
	if (storeLat == 0) != (storeLng == 0) {
		s.fail(w, domain.Invalid("store_location", "latitude e longitude devem ser informadas juntas"))
		return
	}
	if storeLat < -90 || storeLat > 90 || storeLng < -180 || storeLng > 180 {
		s.fail(w, domain.Invalid("store_location", "coordenadas da loja inválidas"))
		return
	}
	cfg, err := s.st.UpdateDeliveryConfig(r.Context(), useAreas, storeLat, storeLng, time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "delivery.config_update", "delivery_config", 1,
		deliveryConfigDTO{UseAreas: before.UseAreas, StoreLat: before.StoreLat, StoreLng: before.StoreLng, UpdatedAt: before.UpdatedAt.UTC()},
		deliveryConfigDTO{UseAreas: cfg.UseAreas, StoreLat: cfg.StoreLat, StoreLng: cfg.StoreLng, UpdatedAt: cfg.UpdatedAt.UTC()})
	writeData(w, http.StatusOK, deliveryConfigDTO{UseAreas: cfg.UseAreas, StoreLat: cfg.StoreLat, StoreLng: cfg.StoreLng, UpdatedAt: cfg.UpdatedAt.UTC()})
}

type deliveryQuoteRequest struct {
	Mode       string `json:"mode"`
	CEP        string `json:"cep"`
	Address    string `json:"address"`
	DistanceM  *int   `json:"distance_m"`
	XM         *int   `json:"x_m"`
	YM         *int   `json:"y_m"`
	OrderCents int64  `json:"order_cents"`
}

// handleDeliveryQuote simula a regra de entrega no servidor. Diferente do
// quote por CEP (que responde 404 fora da área), a simulação sempre devolve
// 200 com available/blocked, para o mapa explicar o resultado.
func (s *Server) handleDeliveryQuote(w http.ResponseWriter, r *http.Request) {
	var req deliveryQuoteRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len([]rune(req.Address)) > 300 {
		s.fail(w, domain.Invalid("address", "endereço muito longo"))
		return
	}
	if len([]rune(req.CEP)) > 20 {
		s.fail(w, domain.Invalid("cep", "CEP inválido"))
		return
	}
	in := store.DeliveryQuoteInput{
		Mode: req.Mode, CEP: req.CEP, Address: req.Address, OrderCents: req.OrderCents,
	}
	if req.XM != nil || req.YM != nil {
		if req.XM == nil || req.YM == nil {
			s.fail(w, domain.Invalid("point", "informe x_m e y_m juntos"))
			return
		}
		in.XM, in.YM, in.HasPoint = *req.XM, *req.YM, true
	}
	if req.DistanceM != nil {
		in.DistanceM = *req.DistanceM
	}
	if !in.HasPoint && req.DistanceM == nil && in.CEP == "" && in.Address == "" {
		s.fail(w, domain.Invalid("distance_m", "informe a distância, o ponto ou o CEP"))
		return
	}
	q, err := s.st.QuoteDelivery(r.Context(), in)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeData(w, http.StatusOK, toDeliveryQuoteDTO(*q))
}
