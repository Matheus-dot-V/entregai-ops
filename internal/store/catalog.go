package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/text"
)

// --- Categorias -------------------------------------------------------------

// CreateCategory cria uma categoria.
func (s *Store) CreateCategory(ctx context.Context, name string, position int, active bool, now time.Time) (*domain.Category, error) {
	name = domain.CleanLine(name, 80)
	if name == "" {
		return nil, domain.Invalid("name", "informe o nome da categoria")
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO categories (name, position, active, version, created_at, updated_at)
		VALUES (?, ?, ?, 1, ?, ?)`, name, position, boolInt(active), ts(now), ts(now))
	if err != nil {
		return nil, err
	}
	id, err := lastInsertID(res)
	if err != nil {
		return nil, err
	}
	return s.GetCategory(ctx, id)
}

// GetCategory busca uma categoria.
func (s *Store) GetCategory(ctx context.Context, id int64) (*domain.Category, error) {
	var c domain.Category
	var active int
	var created, updated string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, position, active, version, created_at, updated_at FROM categories WHERE id = ?`, id).
		Scan(&c.ID, &c.Name, &c.Position, &active, &c.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.Active = active == 1
	c.CreatedAt = parseTS(created)
	c.UpdatedAt = parseTS(updated)
	return &c, nil
}

// ListCategories lista categorias na ordem de exibição.
func (s *Store) ListCategories(ctx context.Context, includeInactive bool) ([]domain.Category, error) {
	q := `SELECT id, name, position, active, version, created_at, updated_at FROM categories`
	if !includeInactive {
		q += ` WHERE active = 1`
	}
	q += ` ORDER BY position, id`
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Category
	for rows.Next() {
		var c domain.Category
		var active int
		var created, updated string
		if err := rows.Scan(&c.ID, &c.Name, &c.Position, &active, &c.Version, &created, &updated); err != nil {
			return nil, err
		}
		c.Active = active == 1
		c.CreatedAt = parseTS(created)
		c.UpdatedAt = parseTS(updated)
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdateCategory atualiza com controle otimista.
func (s *Store) UpdateCategory(ctx context.Context, id int64, name string, position int, active bool, version int64, now time.Time) (*domain.Category, error) {
	name = domain.CleanLine(name, 80)
	if name == "" {
		return nil, domain.Invalid("name", "informe o nome da categoria")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE categories SET name = ?, position = ?, active = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND version = ?`, name, position, boolInt(active), ts(now), id, version)
	if err != nil {
		return nil, err
	}
	if err := checkVersion(res); err != nil {
		return nil, err
	}
	return s.GetCategory(ctx, id)
}

// DeleteCategory desativa uma categoria vazia.
func (s *Store) DeleteCategory(ctx context.Context, id int64, version int64, now time.Time) error {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM items WHERE category_id = ?`, id).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return domain.ErrConflict
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE categories SET active = 0, version = version + 1, updated_at = ? WHERE id = ? AND version = ?`,
		ts(now), id, version)
	if err != nil {
		return err
	}
	return checkVersion(res)
}

// --- Itens ------------------------------------------------------------------

// ExtraInput é a entrada de adicional.
type ExtraInput struct {
	Name       string
	PriceCents int64
	Active     bool
	MaxQty     int
}

// ItemInput é a entrada de criação/edição de item.
type ItemInput struct {
	CategoryID  int64
	Name        string
	Description string
	PriceCents  int64
	StockQty    int64
	TrackStock  bool
	Active      bool
	Position    int
	ImageURL    string
	Aliases     []string
	Extras      []ExtraInput
}

func (in *ItemInput) normalize() error {
	in.Name = domain.CleanLine(in.Name, 120)
	in.Description = domain.CleanText(in.Description, 500)
	in.ImageURL = strings.TrimSpace(in.ImageURL)
	if in.Name == "" {
		return domain.Invalid("name", "informe o nome do item")
	}
	if in.CategoryID <= 0 {
		return domain.Invalid("category_id", "categoria obrigatória")
	}
	if !domain.ValidMoney(in.PriceCents) {
		return domain.Invalid("price_cents", "preço fora da faixa permitida")
	}
	if in.StockQty < 0 {
		return domain.Invalid("stock_qty", "estoque não pode ser negativo")
	}
	if in.ImageURL != "" {
		if len(in.ImageURL) > 500 || (!strings.HasPrefix(in.ImageURL, "https://") && !strings.HasPrefix(in.ImageURL, "http://")) {
			return domain.Invalid("image_url", "use uma URL http(s) de até 500 caracteres")
		}
	}
	if in.Position < 0 {
		in.Position = 0
	}
	for i := range in.Extras {
		in.Extras[i].Name = domain.CleanLine(in.Extras[i].Name, 80)
		if in.Extras[i].Name == "" {
			return domain.Invalid("extras", "nome do adicional vazio")
		}
		if !domain.ValidMoney(in.Extras[i].PriceCents) {
			return domain.Invalid("extras", "preço do adicional fora da faixa permitida")
		}
		if in.Extras[i].MaxQty < 1 || in.Extras[i].MaxQty > 10 {
			in.Extras[i].MaxQty = 1
		}
	}
	in.Aliases = cleanAliases(in.Aliases)
	return nil
}

func cleanAliases(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range in {
		a = domain.CleanLine(a, 80)
		n := text.Normalize(a)
		if a == "" || n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, a)
		if len(out) >= 20 {
			break
		}
	}
	return out
}

// CreateItem cria o item, aliases e adicionais em uma transação.
func (s *Store) CreateItem(ctx context.Context, in ItemInput, now time.Time) (*domain.Item, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	var id int64
	err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM categories WHERE id = ?`, in.CategoryID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return domain.Invalid("category_id", "categoria não encontrada")
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO items (category_id, name, description, price_cents, stock_qty, track_stock,
				active, position, image_url, version, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`,
			in.CategoryID, in.Name, in.Description, in.PriceCents, in.StockQty, boolInt(in.TrackStock),
			boolInt(in.Active), in.Position, in.ImageURL, ts(now), ts(now))
		if err != nil {
			return err
		}
		id, err = lastInsertID(res)
		if err != nil {
			return err
		}
		for _, a := range in.Aliases {
			if _, err := tx.ExecContext(ctx, `
				INSERT OR IGNORE INTO item_aliases (item_id, alias, normalized) VALUES (?, ?, ?)`,
				id, a, text.Normalize(a)); err != nil {
				return err
			}
		}
		for _, e := range in.Extras {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO item_extras (item_id, name, price_cents, active, max_qty) VALUES (?, ?, ?, ?, ?)`,
				id, e.Name, e.PriceCents, boolInt(e.Active), e.MaxQty); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetItem(ctx, id)
}

// UpdateItem atualiza os campos base do item com controle otimista.
func (s *Store) UpdateItem(ctx context.Context, id int64, in ItemInput, version int64, now time.Time) (*domain.Item, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	current, err := s.GetItem(ctx, id)
	if err != nil {
		return nil, err
	}
	if current.Version != version {
		return nil, domain.ErrVersionConflict
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE items SET category_id = ?, name = ?, description = ?, price_cents = ?, stock_qty = ?,
			track_stock = ?, active = ?, position = ?, image_url = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND version = ?`,
		in.CategoryID, in.Name, in.Description, in.PriceCents, in.StockQty, boolInt(in.TrackStock),
		boolInt(in.Active), in.Position, in.ImageURL, ts(now), id, version)
	if err != nil {
		return nil, err
	}
	if err := checkVersion(res); err != nil {
		return nil, err
	}
	return s.GetItem(ctx, id)
}

// DeleteItem desativa o item (soft delete).
func (s *Store) DeleteItem(ctx context.Context, id int64, version int64, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE items SET active = 0, version = version + 1, updated_at = ? WHERE id = ? AND version = ?`,
		ts(now), id, version)
	if err != nil {
		return err
	}
	return checkVersion(res)
}

func (s *Store) scanItemBase(row interface {
	Scan(dest ...any) error
}) (*domain.Item, error) {
	var it domain.Item
	var track, active int
	var created, updated, category string
	err := row.Scan(&it.ID, &it.CategoryID, &it.Name, &it.Description, &it.PriceCents, &it.StockQty,
		&track, &active, &it.Position, &it.ImageURL, &it.Version, &created, &updated, &category)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	it.TrackStock = track == 1
	it.Active = active == 1
	it.CreatedAt = parseTS(created)
	it.UpdatedAt = parseTS(updated)
	it.Category = category
	return &it, nil
}

const itemSelect = `
	SELECT i.id, i.category_id, i.name, i.description, i.price_cents, i.stock_qty,
	       i.track_stock, i.active, i.position, i.image_url, i.version, i.created_at, i.updated_at,
	       c.name
	FROM items i JOIN categories c ON c.id = i.category_id`

// GetItem devolve o item com aliases e extras.
func (s *Store) GetItem(ctx context.Context, id int64) (*domain.Item, error) {
	it, err := s.scanItemBase(s.db.QueryRowContext(ctx, itemSelect+` WHERE i.id = ?`, id))
	if err != nil {
		return nil, err
	}
	if it.Aliases, err = s.listAliases(ctx, id); err != nil {
		return nil, err
	}
	if it.Extras, err = s.listExtras(ctx, id); err != nil {
		return nil, err
	}
	return it, nil
}

func (s *Store) listAliases(ctx context.Context, itemID int64) ([]domain.Alias, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, item_id, alias, normalized FROM item_aliases WHERE item_id = ? ORDER BY id`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Alias
	for rows.Next() {
		var a domain.Alias
		if err := rows.Scan(&a.ID, &a.ItemID, &a.Alias, &a.Normalized); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) listExtras(ctx context.Context, itemID int64) ([]domain.Extra, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, item_id, name, price_cents, active, max_qty FROM item_extras WHERE item_id = ? ORDER BY id`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Extra
	for rows.Next() {
		var e domain.Extra
		var active int
		if err := rows.Scan(&e.ID, &e.ItemID, &e.Name, &e.PriceCents, &active, &e.MaxQty); err != nil {
			return nil, err
		}
		e.Active = active == 1
		out = append(out, e)
	}
	return out, rows.Err()
}

// ItemFilter filtra a listagem do cardápio.
type ItemFilter struct {
	CategoryID  int64
	Search      string
	ActiveOnly  bool
	LowStock    bool
	LowStockMax int64
	Cursor      int64
	Limit       int
}

// ListItems lista itens com aliases e extras anexados.
func (s *Store) ListItems(ctx context.Context, f ItemFilter) ([]domain.Item, string, error) {
	limit := pageLimit(f.Limit, 50)
	q := itemSelect + ` WHERE 1=1`
	var args []any
	if f.CategoryID > 0 {
		q += ` AND i.category_id = ?`
		args = append(args, f.CategoryID)
	}
	if f.Search != "" {
		q += ` AND (i.name LIKE ? OR i.description LIKE ? OR EXISTS (SELECT 1 FROM item_aliases a WHERE a.item_id = i.id AND a.alias LIKE ?))`
		like := "%" + f.Search + "%"
		args = append(args, like, like, like)
	}
	if f.ActiveOnly {
		q += ` AND i.active = 1`
	}
	if f.LowStock {
		q += ` AND i.track_stock = 1 AND i.stock_qty <= ?`
		args = append(args, f.LowStockMax)
	}
	if f.Cursor > 0 {
		q += ` AND i.id > ?`
		args = append(args, f.Cursor)
	}
	q += ` ORDER BY i.position, i.id LIMIT ?`
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", err
	}
	var items []domain.Item
	for rows.Next() {
		it, err := s.scanItemBase(rows)
		if err != nil {
			rows.Close()
			return nil, "", err
		}
		items = append(items, *it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, "", err
	}
	if err := rows.Close(); err != nil {
		return nil, "", err
	}
	for i := range items {
		if items[i].Aliases, err = s.listAliases(ctx, items[i].ID); err != nil {
			return nil, "", err
		}
		if items[i].Extras, err = s.listExtras(ctx, items[i].ID); err != nil {
			return nil, "", err
		}
	}
	var next string
	if len(items) > limit {
		next = cursorString(items[limit].ID)
		items = items[:limit]
	}
	return items, next, nil
}

// AddAlias cria um sinônimo.
func (s *Store) AddAlias(ctx context.Context, itemID int64, alias string) (*domain.Alias, error) {
	alias = domain.CleanLine(alias, 80)
	norm := text.Normalize(alias)
	if alias == "" || norm == "" {
		return nil, domain.Invalid("alias", "sinônimo vazio")
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO item_aliases (item_id, alias, normalized) VALUES (?, ?, ?)`, itemID, alias, norm)
	if err != nil {
		return nil, err
	}
	id, _ := lastInsertID(res)
	if id > 0 {
		var a domain.Alias
		if err := s.db.QueryRowContext(ctx, `SELECT id, item_id, alias, normalized FROM item_aliases WHERE id = ?`, id).
			Scan(&a.ID, &a.ItemID, &a.Alias, &a.Normalized); err != nil {
			return nil, err
		}
		return &a, nil
	}
	var a domain.Alias
	err = s.db.QueryRowContext(ctx, `SELECT id, item_id, alias, normalized FROM item_aliases WHERE item_id = ? AND normalized = ?`, itemID, norm).
		Scan(&a.ID, &a.ItemID, &a.Alias, &a.Normalized)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// DeleteAlias remove um sinônimo.
func (s *Store) DeleteAlias(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM item_aliases WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// AddExtra cria um adicional.
func (s *Store) AddExtra(ctx context.Context, itemID int64, in ExtraInput) (*domain.Extra, error) {
	in.Name = domain.CleanLine(in.Name, 80)
	if in.Name == "" || in.PriceCents < 0 {
		return nil, domain.Invalid("extra", "adicional inválido")
	}
	if in.MaxQty < 1 || in.MaxQty > 10 {
		in.MaxQty = 1
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO item_extras (item_id, name, price_cents, active, max_qty) VALUES (?, ?, ?, ?, ?)`,
		itemID, in.Name, in.PriceCents, boolInt(in.Active), in.MaxQty)
	if err != nil {
		return nil, err
	}
	id, err := lastInsertID(res)
	if err != nil {
		return nil, err
	}
	var e domain.Extra
	var active int
	if err := s.db.QueryRowContext(ctx, `SELECT id, item_id, name, price_cents, active, max_qty FROM item_extras WHERE id = ?`, id).
		Scan(&e.ID, &e.ItemID, &e.Name, &e.PriceCents, &active, &e.MaxQty); err != nil {
		return nil, err
	}
	e.Active = active == 1
	return &e, nil
}

// UpdateExtra edita um adicional.
func (s *Store) UpdateExtra(ctx context.Context, id int64, in ExtraInput) (*domain.Extra, error) {
	in.Name = domain.CleanLine(in.Name, 80)
	if in.Name == "" || in.PriceCents < 0 {
		return nil, domain.Invalid("extra", "adicional inválido")
	}
	if in.MaxQty < 1 || in.MaxQty > 10 {
		in.MaxQty = 1
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE item_extras SET name = ?, price_cents = ?, active = ?, max_qty = ? WHERE id = ?`,
		in.Name, in.PriceCents, boolInt(in.Active), in.MaxQty, id)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, domain.ErrNotFound
	}
	var e domain.Extra
	var active int
	if err := s.db.QueryRowContext(ctx, `SELECT id, item_id, name, price_cents, active, max_qty FROM item_extras WHERE id = ?`, id).
		Scan(&e.ID, &e.ItemID, &e.Name, &e.PriceCents, &active, &e.MaxQty); err != nil {
		return nil, err
	}
	e.Active = active == 1
	return &e, nil
}

// DeleteExtra remove um adicional.
func (s *Store) DeleteExtra(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM item_extras WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// AdjustStock define o estoque atual e registra o movimento.
func (s *Store) AdjustStock(ctx context.Context, itemID, newQty int64, reason, actorType string, actorID int64, now time.Time) (*domain.Item, error) {
	reason = domain.CleanLine(reason, 300)
	if reason == "" {
		return nil, domain.Invalid("reason", "informe o motivo do ajuste")
	}
	if newQty < 0 {
		return nil, domain.Invalid("quantity", "estoque não pode ser negativo")
	}
	err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var before int64
		if err := tx.QueryRowContext(ctx, `SELECT stock_qty FROM items WHERE id = ?`, itemID).Scan(&before); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE items SET stock_qty = ?, version = version + 1, updated_at = ? WHERE id = ?`,
			newQty, ts(now), itemID); err != nil {
			return err
		}
		if before != newQty {
			_, err := tx.ExecContext(ctx, `
				INSERT INTO stock_movements (item_id, delta, before_qty, after_qty, reason, actor_type, actor_id, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				itemID, newQty-before, before, newQty, reason, actorType, actorID, ts(now))
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetItem(ctx, itemID)
}

// StockRow é uma linha da tela de estoque.
type StockRow struct {
	ItemID     int64
	Name       string
	Category   string
	StockQty   int64
	TrackStock bool
	Active     bool
	LowStock   bool
	PriceCents int64
}

// ListStock lista o estoque para o painel.
func (s *Store) ListStock(ctx context.Context) ([]StockRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.name, c.name, i.stock_qty, i.track_stock, i.active, i.price_cents
		FROM items i JOIN categories c ON c.id = i.category_id
		ORDER BY i.stock_qty, i.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StockRow
	for rows.Next() {
		var r StockRow
		var track, active int
		if err := rows.Scan(&r.ItemID, &r.Name, &r.Category, &r.StockQty, &track, &active, &r.PriceCents); err != nil {
			return nil, err
		}
		r.TrackStock = track == 1
		r.Active = active == 1
		r.LowStock = r.TrackStock && r.StockQty <= 5
		out = append(out, r)
	}
	return out, rows.Err()
}

// ScoredItem é um item com pontuação de busca.
type ScoredItem struct {
	Item  domain.Item
	Score float64
}

// SearchItems busca itens ativos por nome, alias e categoria.
func (s *Store) SearchItems(ctx context.Context, query string, limit int) ([]ScoredItem, error) {
	if limit <= 0 || limit > 20 {
		limit = 8
	}
	items, _, err := s.ListItems(ctx, ItemFilter{ActiveOnly: true, Limit: 100})
	if err != nil {
		return nil, err
	}
	candidates := make([]text.Candidate, 0, len(items))
	byID := make(map[int64]domain.Item, len(items))
	for _, it := range items {
		terms := []string{it.Name, it.Category}
		for _, a := range it.Aliases {
			terms = append(terms, a.Alias)
		}
		candidates = append(candidates, text.Candidate{ID: it.ID, Terms: terms})
		byID[it.ID] = it
	}
	matches := text.Search(query, candidates)
	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]ScoredItem, 0, len(matches))
	for _, m := range matches {
		if it, ok := byID[m.ID]; ok {
			out = append(out, ScoredItem{Item: it, Score: m.Score})
		}
	}
	return out, nil
}

// CountItems conta itens (para validação de importação).
func (s *Store) CountItems(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM items`).Scan(&n)
	return n, err
}
