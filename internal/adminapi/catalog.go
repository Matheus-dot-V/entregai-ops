package adminapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/store"
)

func (s *Server) handleListCategories(w http.ResponseWriter, r *http.Request) {
	includeInactive := queryBool(r, "include_inactive", false)
	rows, err := s.st.ListCategories(r.Context(), includeInactive)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]categoryDTO, 0, len(rows))
	for _, c := range rows {
		out = append(out, toCategoryDTO(c))
	}
	writeData(w, http.StatusOK, out)
}

type categoryRequest struct {
	Name            string `json:"name"`
	Position        int    `json:"position"`
	Active          *bool  `json:"active"`
	ExpectedVersion int64  `json:"expected_version"`
}

func (s *Server) handleCreateCategory(w http.ResponseWriter, r *http.Request) {
	var req categoryRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	now := time.Now().UTC()
	cat, err := s.st.CreateCategory(r.Context(), req.Name, req.Position, active, now)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "catalog.category_create", "category", cat.ID, nil, toCategoryDTO(*cat))
	etag(w, cat.Version)
	writeData(w, http.StatusCreated, toCategoryDTO(*cat))
}

func (s *Server) handleUpdateCategory(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req categoryRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	current, err := s.st.GetCategory(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	version := req.ExpectedVersion
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "a categoria foi alterada; recarregue", nil)
		return
	}
	active := current.Active
	if req.Active != nil {
		active = *req.Active
	}
	name := req.Name
	if strings.TrimSpace(name) == "" {
		name = current.Name
	}
	position := req.Position
	if position == 0 && current.Position != 0 {
		position = current.Position
	}
	updated, err := s.st.UpdateCategory(r.Context(), id, name, position, active, version, time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "catalog.category_update", "category", id, toCategoryDTO(*current), toCategoryDTO(*updated))
	etag(w, updated.Version)
	writeData(w, http.StatusOK, toCategoryDTO(*updated))
}

func (s *Server) handleDeleteCategory(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	current, err := s.st.GetCategory(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	version := queryInt64(r, "version", current.Version)
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "a categoria foi alterada; recarregue", nil)
		return
	}
	if err := s.st.DeleteCategory(r.Context(), id, version, time.Now().UTC()); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "catalog.category_delete", "category", id, toCategoryDTO(*current), nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListItems(w http.ResponseWriter, r *http.Request) {
	cursor, err := cursorFromQuery(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	rows, next, err := s.st.ListItems(r.Context(), store.ItemFilter{
		CategoryID:  queryInt64(r, "category_id", 0),
		Search:      strings.TrimSpace(r.URL.Query().Get("search")),
		ActiveOnly:  queryBool(r, "active_only", false),
		LowStock:    queryBool(r, "low_stock", false),
		LowStockMax: queryInt64(r, "low_stock_max", 5),
		Cursor:      cursor,
		Limit:       queryInt(r, "limit", 50),
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]itemDTO, 0, len(rows))
	for _, it := range rows {
		out = append(out, toItemDTO(it))
	}
	writePage(w, http.StatusOK, out, next)
}

func (s *Server) handleGetItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	it, err := s.st.GetItem(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	etag(w, it.Version)
	writeData(w, http.StatusOK, toItemDTO(*it))
}

type itemRequest struct {
	CategoryID      int64        `json:"category_id"`
	Name            string       `json:"name"`
	Description     *string      `json:"description"`
	PriceCents      *int64       `json:"price_cents"`
	StockQty        *int64       `json:"stock_qty"`
	TrackStock      *bool        `json:"track_stock"`
	Active          *bool        `json:"active"`
	Position        *int         `json:"position"`
	ImageURL        *string      `json:"image_url"`
	Aliases         []string     `json:"aliases"`
	Extras          []extraInput `json:"extras"`
	ExpectedVersion int64        `json:"expected_version"`
}

type extraInput struct {
	Name       string `json:"name"`
	PriceCents int64  `json:"price_cents"`
	Active     *bool  `json:"active"`
	MaxQty     int    `json:"max_qty"`
}

func (req itemRequest) toInput() store.ItemInput {
	in := store.ItemInput{
		CategoryID: req.CategoryID, Name: req.Name,
		Active: true,
	}
	if req.Description != nil {
		in.Description = *req.Description
	}
	if req.PriceCents != nil {
		in.PriceCents = *req.PriceCents
	}
	if req.StockQty != nil {
		in.StockQty = *req.StockQty
	}
	if req.TrackStock != nil {
		in.TrackStock = *req.TrackStock
	}
	if req.Active != nil {
		in.Active = *req.Active
	}
	if req.Position != nil {
		in.Position = *req.Position
	}
	if req.ImageURL != nil {
		in.ImageURL = *req.ImageURL
	}
	in.Aliases = req.Aliases
	for _, e := range req.Extras {
		ei := store.ExtraInput{Name: e.Name, PriceCents: e.PriceCents, Active: true, MaxQty: e.MaxQty}
		if e.Active != nil {
			ei.Active = *e.Active
		}
		in.Extras = append(in.Extras, ei)
	}
	return in
}

func (s *Server) handleCreateItem(w http.ResponseWriter, r *http.Request) {
	var req itemRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	it, err := s.st.CreateItem(r.Context(), req.toInput(), time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "catalog.item_create", "item", it.ID, nil, toItemDTO(*it))
	etag(w, it.Version)
	writeData(w, http.StatusCreated, toItemDTO(*it))
}

func (s *Server) handleUpdateItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req itemRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	current, err := s.st.GetItem(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	version := req.ExpectedVersion
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "o item foi alterado; recarregue", nil)
		return
	}
	in := req.toInput()
	// Campos omitidos no PATCH preservam o valor atual.
	if strings.TrimSpace(in.Name) == "" {
		in.Name = current.Name
	}
	if in.CategoryID <= 0 {
		in.CategoryID = current.CategoryID
	}
	if req.PriceCents == nil {
		in.PriceCents = current.PriceCents
	}
	if req.Active == nil {
		in.Active = current.Active
	}
	if req.Position == nil {
		in.Position = current.Position
	}
	if req.ImageURL == nil {
		in.ImageURL = current.ImageURL
	}
	if req.Description == nil {
		in.Description = current.Description
	}
	if req.StockQty == nil {
		in.StockQty = current.StockQty
	}
	if req.TrackStock == nil {
		in.TrackStock = current.TrackStock
	}
	updated, err := s.st.UpdateItem(r.Context(), id, in, version, time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	// Recursos relacionados são gerenciados pelos endpoints dedicados.
	if len(req.Aliases) > 0 {
		for _, a := range req.Aliases {
			if _, err := s.st.AddAlias(r.Context(), id, a); err != nil && err != domain.ErrDuplicate {
				s.log.Warn("adicionar alias", "item_id", id, "err", err)
			}
		}
	}
	s.audit(r, principalFrom(r), "catalog.item_update", "item", id, toItemDTO(*current), toItemDTO(*updated))
	etag(w, updated.Version)
	writeData(w, http.StatusOK, toItemDTO(*updated))
}

func (s *Server) handleDeleteItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	current, err := s.st.GetItem(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	version := queryInt64(r, "version", current.Version)
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "o item foi alterado; recarregue", nil)
		return
	}
	if err := s.st.DeleteItem(r.Context(), id, version, time.Now().UTC()); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "catalog.item_delete", "item", id, toItemDTO(*current), nil)
	w.WriteHeader(http.StatusNoContent)
}

type aliasRequest struct {
	Alias string `json:"alias"`
}

func (s *Server) handleCreateAlias(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req aliasRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	alias, err := s.st.AddAlias(r.Context(), id, req.Alias)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "catalog.alias_create", "item", id, nil, toAliasDTO(*alias))
	writeData(w, http.StatusCreated, toAliasDTO(*alias))
}

func (s *Server) handleDeleteAlias(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.st.DeleteAlias(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "catalog.alias_delete", "alias", id, nil, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCreateExtra(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req extraInput
	if !decodeJSON(w, r, &req) {
		return
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	extra, err := s.st.AddExtra(r.Context(), id, store.ExtraInput{
		Name: req.Name, PriceCents: req.PriceCents, Active: active, MaxQty: req.MaxQty,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "catalog.extra_create", "item", id, nil, toExtraDTO(*extra))
	writeData(w, http.StatusCreated, toExtraDTO(*extra))
}

func (s *Server) handleUpdateExtra(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req extraInput
	if !decodeJSON(w, r, &req) {
		return
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	extra, err := s.st.UpdateExtra(r.Context(), id, store.ExtraInput{
		Name: req.Name, PriceCents: req.PriceCents, Active: active, MaxQty: req.MaxQty,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "catalog.extra_update", "extra", id, nil, toExtraDTO(*extra))
	writeData(w, http.StatusOK, toExtraDTO(*extra))
}

func (s *Server) handleDeleteExtra(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.st.DeleteExtra(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, principalFrom(r), "catalog.extra_delete", "extra", id, nil, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListStock(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.ListStock(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]stockDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, toStockDTO(row))
	}
	writeData(w, http.StatusOK, out)
}

type stockRequest struct {
	Quantity int64  `json:"quantity"`
	Reason   string `json:"reason"`
}

func (s *Server) handleAdjustStock(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req stockRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p := principalFrom(r)
	it, err := s.st.AdjustStock(r.Context(), id, req.Quantity, req.Reason, string(domain.ActorHuman), p.User.ID, time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, p, "catalog.stock_adjust", "item", id, nil, map[string]any{
		"quantity": req.Quantity, "reason": req.Reason,
	})
	etag(w, it.Version)
	writeData(w, http.StatusOK, toItemDTO(*it))
}

var _ = strconv.Itoa
