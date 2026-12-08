package adminapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/store"
)

func (s *Server) handleListAreas(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.ListDeliveryAreas(r.Context(), queryBool(r, "include_inactive", false))
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]areaDTO, 0, len(rows))
	for _, a := range rows {
		out = append(out, toAreaDTO(a))
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleGetArea(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	a, err := s.st.GetDeliveryArea(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	etag(w, a.Version)
	writeData(w, http.StatusOK, toAreaDTO(*a))
}

type areaRequest struct {
	Name            string `json:"name"`
	CEPPrefixes     string `json:"cep_prefixes"`
	FeeCents        int64  `json:"fee_cents"`
	ETAMinMinutes   int    `json:"eta_min_minutes"`
	ETAMaxMinutes   int    `json:"eta_max_minutes"`
	MinOrderCents   int64  `json:"min_order_cents"`
	Active          *bool  `json:"active"`
	ExpectedVersion int64  `json:"expected_version"`
}

func (req areaRequest) toInput() store.DeliveryAreaInput {
	in := store.DeliveryAreaInput{
		Name: req.Name, CEPPrefixes: req.CEPPrefixes, FeeCents: req.FeeCents,
		ETAMinMinutes: req.ETAMinMinutes, ETAMaxMinutes: req.ETAMaxMinutes,
		MinOrderCents: req.MinOrderCents, Active: true,
	}
	if req.Active != nil {
		in.Active = *req.Active
	}
	return in
}

func (s *Server) handleCreateArea(w http.ResponseWriter, r *http.Request) {
	var req areaRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	a, err := s.st.CreateDeliveryArea(r.Context(), req.toInput(), time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "delivery.area_create", "delivery_area", a.ID, nil, toAreaDTO(*a))
	etag(w, a.Version)
	writeData(w, http.StatusCreated, toAreaDTO(*a))
}

func (s *Server) handleUpdateArea(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req areaRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	current, err := s.st.GetDeliveryArea(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	version := req.ExpectedVersion
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "a área foi alterada; recarregue", nil)
		return
	}
	in := req.toInput()
	if strings.TrimSpace(in.Name) == "" {
		in.Name = current.Name
	}
	if req.Active == nil {
		in.Active = current.Active
	}
	if in.CEPPrefixes == "" {
		in.CEPPrefixes = current.CEPPrefixes
	}
	p := principalFrom(r)
	a, err := s.st.UpdateDeliveryArea(r.Context(), id, in, version, p.User.ID, time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, p, "delivery.area_update", "delivery_area", id, toAreaDTO(*current), toAreaDTO(*a))
	etag(w, a.Version)
	writeData(w, http.StatusOK, toAreaDTO(*a))
}

func (s *Server) handleDeleteArea(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	current, err := s.st.GetDeliveryArea(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	version := queryInt64(r, "version", current.Version)
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "a área foi alterada; recarregue", nil)
		return
	}
	p := principalFrom(r)
	if err := s.st.DeleteDeliveryArea(r.Context(), id, version, p.User.ID, time.Now().UTC()); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, p, "delivery.area_delete", "delivery_area", id, toAreaDTO(*current), nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAreaVersions(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	rows, err := s.st.ListDeliveryAreaVersions(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]areaVersionDTO, 0, len(rows))
	for _, v := range rows {
		out = append(out, areaVersionDTO{
			ID: v.ID, AreaID: v.AreaID, Version: v.Version, Snapshot: toAreaDTO(v.Snapshot),
			CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt.UTC(),
		})
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleRestoreArea(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	rawVersion := strings.TrimSpace(r.PathValue("version"))
	version, err := strconv.ParseInt(rawVersion, 10, 64)
	if err != nil || version <= 0 {
		s.fail(w, domain.Invalid("version", "versão inválida"))
		return
	}
	p := principalFrom(r)
	a, err := s.st.RestoreDeliveryAreaVersion(r.Context(), id, version, p.User.ID, time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, p, "delivery.area_restore", "delivery_area", id, nil, map[string]any{"version": version})
	etag(w, a.Version)
	writeData(w, http.StatusOK, toAreaDTO(*a))
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.st.GetSettings(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	etag(w, settings.Version)
	writeData(w, http.StatusOK, toSettingsDTO(settings))
}

type settingsRequest struct {
	StoreName       string            `json:"store_name"`
	PixKey          string            `json:"pix_key"`
	PixHolder       string            `json:"pix_holder"`
	MinOrderCents   int64             `json:"min_order_cents"`
	PrepTimeMin     int               `json:"prep_time_min"`
	OpenOverride    string            `json:"open_override"`
	Hours           domain.Hours      `json:"hours"`
	Messages        map[string]string `json:"messages"`
	ExpectedVersion int64             `json:"expected_version"`
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req settingsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	current, err := s.st.GetSettings(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	version := req.ExpectedVersion
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "as configurações foram alteradas; recarregue", nil)
		return
	}
	in := *current
	if strings.TrimSpace(req.StoreName) != "" {
		in.StoreName = req.StoreName
	}
	if req.PixKey != "" {
		in.PixKey = req.PixKey
	}
	if req.PixHolder != "" {
		in.PixHolder = req.PixHolder
	}
	if req.MinOrderCents > 0 {
		in.MinOrderCents = req.MinOrderCents
	}
	if req.PrepTimeMin > 0 {
		in.PrepTimeMin = req.PrepTimeMin
	}
	if req.OpenOverride != "" {
		in.OpenOverride = domain.OpenOverride(req.OpenOverride)
	}
	if len(req.Hours) > 0 {
		in.Hours = req.Hours
	}
	if req.Messages != nil {
		in.Messages = req.Messages
	}
	p := principalFrom(r)
	updated, err := s.st.UpdateSettings(r.Context(), in, version, time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, p, "settings.update", "settings", updated.ID, toSettingsDTO(current), toSettingsDTO(updated))
	etag(w, updated.Version)
	writeData(w, http.StatusOK, toSettingsDTO(updated))
}
