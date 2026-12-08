package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"deliverybot/internal/domain"
)

// ExtraSelection é a escolha de um adicional com quantidade.
type ExtraSelection struct {
	ExtraID int64
	Qty     int
}

type cartExtraStored struct {
	ExtraID int64 `json:"extra_id"`
	Qty     int   `json:"qty"`
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// --- Carrinho ---------------------------------------------------------------

// EnsureOpenCart devolve o carrinho aberto, criando um se necessário.
func (s *Store) EnsureOpenCart(ctx context.Context, customerID int64, now time.Time) (*domain.Cart, error) {
	c, err := s.getOpenCart(ctx, s.db, customerID)
	if err == nil {
		return c, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO carts (customer_id, status, area_id, address_json, version, created_at, updated_at)
		VALUES (?, 'open', NULL, '', 1, ?, ?)`, customerID, ts(now), ts(now))
	if err != nil {
		if isUniqueErr(err) {
			return s.getOpenCart(ctx, s.db, customerID)
		}
		return nil, fmt.Errorf("criar carrinho: %w", err)
	}
	id, err := lastInsertID(res)
	if err != nil {
		return nil, err
	}
	return s.getOpenCartByID(ctx, s.db, id)
}

func (s *Store) getOpenCart(ctx context.Context, q querier, customerID int64) (*domain.Cart, error) {
	row := q.QueryRowContext(ctx, `
		SELECT id, customer_id, status, COALESCE(area_id, 0), address_json, delivery_quote_json,
		       version, created_at, updated_at
		FROM carts WHERE customer_id = ? AND status = 'open'`, customerID)
	return scanCart(row)
}

func (s *Store) getOpenCartByID(ctx context.Context, q querier, id int64) (*domain.Cart, error) {
	row := q.QueryRowContext(ctx, `
		SELECT id, customer_id, status, COALESCE(area_id, 0), address_json, delivery_quote_json,
		       version, created_at, updated_at
		FROM carts WHERE id = ?`, id)
	return scanCart(row)
}

func scanCart(row interface{ Scan(...any) error }) (*domain.Cart, error) {
	var c domain.Cart
	var address, quote, created, updated string
	err := row.Scan(&c.ID, &c.CustomerID, &c.Status, &c.AreaID, &address, &quote, &c.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = jsonUnmarshal(address, &c.Address)
	if quote != "" {
		var deliveryQuote domain.CartDeliveryQuote
		if err := jsonUnmarshal(quote, &deliveryQuote); err != nil {
			return nil, fmt.Errorf("cotação de entrega inválida no carrinho: %w", err)
		}
		c.DeliveryQuote = &deliveryQuote
	}
	c.CreatedAt = parseTS(created)
	c.UpdatedAt = parseTS(updated)
	return &c, nil
}

// AddCartItem adiciona (ou soma) um item ao carrinho. Preços vêm do banco.
func (s *Store) AddCartItem(ctx context.Context, customerID, itemID int64, qty int, notes string, extras []ExtraSelection, settings *domain.StoreSettings, loc *time.Location, now time.Time) (*domain.CartView, error) {
	if qty < 1 || qty > 50 {
		return nil, domain.Invalid("qty", "quantidade deve estar entre 1 e 50")
	}
	notes = domain.CleanLine(notes, 140)
	cart, err := s.EnsureOpenCart(ctx, customerID, now)
	if err != nil {
		return nil, err
	}
	extras = normalizeExtras(extras)
	err = s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var price, stock int64
		var track, active int
		if err := tx.QueryRowContext(ctx, `
			SELECT price_cents, stock_qty, track_stock, active FROM items WHERE id = ?`, itemID).
			Scan(&price, &stock, &track, &active); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.Invalid("item_id", "item não encontrado")
			}
			return err
		}
		if active != 1 {
			return domain.Invalid("item_id", "item indisponível")
		}
		for _, e := range extras {
			var eActive, maxQty int
			if err := tx.QueryRowContext(ctx, `
				SELECT active, max_qty FROM item_extras WHERE id = ? AND item_id = ?`, e.ExtraID, itemID).
				Scan(&eActive, &maxQty); err != nil {
				return domain.Invalid("extras", "adicional inválido para este item")
			}
			if eActive != 1 {
				return domain.Invalid("extras", "adicional indisponível")
			}
			if e.Qty < 1 || e.Qty > maxQty {
				return domain.Invalid("extras", "quantidade de adicional inválida")
			}
		}
		if track == 1 && stock < int64(qty) {
			return domain.ErrInsufficientStock
		}

		extrasJSON := mustJSON(extras)
		var existingID int64
		var existingQty int
		var existingExtras string
		err := tx.QueryRowContext(ctx, `
			SELECT id, qty, extras_json FROM cart_items
			WHERE cart_id = ? AND item_id = ? AND notes = ? ORDER BY id LIMIT 1`,
			cart.ID, itemID, notes).Scan(&existingID, &existingQty, &existingExtras)
		merge := err == nil && sameExtrasJSON(existingExtras, extrasJSON)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if merge {
			newQty := existingQty + qty
			if newQty > 50 {
				return domain.Invalid("qty", "quantidade máxima por item é 50")
			}
			if track == 1 && stock < int64(newQty) {
				return domain.ErrInsufficientStock
			}
			if _, err := tx.ExecContext(ctx, `UPDATE cart_items SET qty = ?, updated_at = ? WHERE id = ?`, newQty, ts(now), existingID); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO cart_items (cart_id, item_id, qty, notes, extras_json, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)`, cart.ID, itemID, qty, notes, extrasJSON, ts(now), ts(now)); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE carts SET version = version + 1, updated_at = ? WHERE id = ?`, ts(now), cart.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetCartView(ctx, customerID, settings, loc, now)
}

func normalizeExtras(in []ExtraSelection) []ExtraSelection {
	agg := map[int64]int{}
	for _, e := range in {
		if e.ExtraID <= 0 || e.Qty <= 0 {
			continue
		}
		agg[e.ExtraID] += e.Qty
	}
	out := make([]ExtraSelection, 0, len(agg))
	for id, qty := range agg {
		if qty > 10 {
			qty = 10
		}
		out = append(out, ExtraSelection{ExtraID: id, Qty: qty})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ExtraID < out[j].ExtraID })
	return out
}

func sameExtrasJSON(a, b string) bool {
	var aa, bb []cartExtraStored
	if err := jsonUnmarshal(a, &aa); err != nil {
		return false
	}
	if err := jsonUnmarshal(b, &bb); err != nil {
		return false
	}
	if len(aa) != len(bb) {
		return false
	}
	sort.Slice(aa, func(i, j int) bool { return aa[i].ExtraID < aa[j].ExtraID })
	sort.Slice(bb, func(i, j int) bool { return bb[i].ExtraID < bb[j].ExtraID })
	for i := range aa {
		if aa[i] != bb[i] {
			return false
		}
	}
	return true
}

// UpdateCartItemQty altera a quantidade (0 remove) validando propriedade.
func (s *Store) UpdateCartItemQty(ctx context.Context, customerID, cartItemID int64, qty int, settings *domain.StoreSettings, loc *time.Location, now time.Time) (*domain.CartView, error) {
	if qty < 0 || qty > 50 {
		return nil, domain.Invalid("qty", "quantidade inválida")
	}
	cart, err := s.getOpenCart(ctx, s.db, customerID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	err = s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var itemID int64
		var currentQty int
		var stock, track int64
		err := tx.QueryRowContext(ctx, `
			SELECT ci.item_id, ci.qty, i.stock_qty, i.track_stock
			FROM cart_items ci JOIN items i ON i.id = ci.item_id
			WHERE ci.id = ? AND ci.cart_id = ?`, cartItemID, cart.ID).Scan(&itemID, &currentQty, &stock, &track)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		_ = currentQty
		if qty > 0 && track == 1 {
			var other int64
			if err := tx.QueryRowContext(ctx, `
				SELECT COALESCE(SUM(qty), 0) FROM cart_items
				WHERE cart_id = ? AND item_id = ? AND id <> ?`, cart.ID, itemID, cartItemID).Scan(&other); err != nil {
				return err
			}
			if stock < other+int64(qty) {
				return domain.ErrInsufficientStock
			}
		}
		if qty == 0 {
			if _, err := tx.ExecContext(ctx, `DELETE FROM cart_items WHERE id = ? AND cart_id = ?`, cartItemID, cart.ID); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, `UPDATE cart_items SET qty = ?, updated_at = ? WHERE id = ? AND cart_id = ?`, qty, ts(now), cartItemID, cart.ID); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE carts SET version = version + 1, updated_at = ? WHERE id = ?`, ts(now), cart.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetCartView(ctx, customerID, settings, loc, now)
}

// RemoveCartItem remove uma linha do carrinho.
func (s *Store) RemoveCartItem(ctx context.Context, customerID, cartItemID int64, settings *domain.StoreSettings, loc *time.Location, now time.Time) (*domain.CartView, error) {
	return s.UpdateCartItemQty(ctx, customerID, cartItemID, 0, settings, loc, now)
}

// SetCartAddress grava o endereço e a área de entrega.
func (s *Store) SetCartAddress(ctx context.Context, customerID int64, area domain.DeliveryArea, address domain.Address, now time.Time) (*domain.Cart, error) {
	address = domain.Address{
		Neighborhood: domain.CleanLine(address.Neighborhood, 80),
		Street:       domain.CleanLine(address.Street, 120),
		Number:       domain.CleanLine(address.Number, 20),
		Complement:   domain.CleanLine(address.Complement, 80),
		Reference:    domain.CleanLine(address.Reference, 120),
		CEP:          domain.Digits(address.CEP),
	}
	if len(address.CEP) > 8 {
		address.CEP = address.CEP[:8]
	}
	if address.Neighborhood == "" && address.Street == "" {
		return nil, domain.Invalid("address", "informe ao menos o bairro ou a rua")
	}
	cart, err := s.EnsureOpenCart(ctx, customerID, now)
	if err != nil {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE carts SET area_id = ?, address_json = ?, delivery_quote_json = '', version = version + 1, updated_at = ?
		WHERE id = ? AND status = 'open'`, area.ID, mustJSON(address), ts(now), cart.ID)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, domain.ErrConflict
	}
	return s.getOpenCartByID(ctx, s.db, cart.ID)
}

// SetCartDistanceQuote grava endereço e cotação de frete sem exigir uma área por bairro.
func (s *Store) SetCartDistanceQuote(ctx context.Context, customerID int64, quote domain.CartDeliveryQuote, address domain.Address, now time.Time) (*domain.Cart, error) {
	if quote.Source != domain.DeliverySourceBand && quote.Source != domain.DeliverySourcePolygon {
		return nil, domain.Invalid("delivery_quote", "origem da cotação por distância inválida")
	}
	if !domain.ValidMoney(quote.FeeCents) || !domain.ValidMoney(quote.MinOrderCents) ||
		!domain.ValidMoney(quote.FreeAboveCents) || quote.ETAMinMinutes < 0 ||
		quote.ETAMaxMinutes < quote.ETAMinMinutes {
		return nil, domain.Invalid("delivery_quote", "valores da cotação por distância inválidos")
	}
	quote.Label = domain.CleanLine(quote.Label, 80)
	if quote.Label == "" {
		quote.Label = "Por distância"
	}
	address = domain.Address{
		Neighborhood: domain.CleanLine(address.Neighborhood, 80),
		Street:       domain.CleanLine(address.Street, 120),
		Number:       domain.CleanLine(address.Number, 20),
		Complement:   domain.CleanLine(address.Complement, 80),
		Reference:    domain.CleanLine(address.Reference, 120),
		CEP:          domain.Digits(address.CEP),
	}
	if len(address.CEP) > 8 {
		address.CEP = address.CEP[:8]
	}
	if address.Neighborhood == "" && address.Street == "" {
		return nil, domain.Invalid("address", "informe ao menos o bairro ou a rua")
	}
	cart, err := s.EnsureOpenCart(ctx, customerID, now)
	if err != nil {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE carts SET area_id = NULL, address_json = ?, delivery_quote_json = ?,
			version = version + 1, updated_at = ?
		WHERE id = ? AND status = 'open'`, mustJSON(address), mustJSON(quote), ts(now), cart.ID)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, domain.ErrConflict
	}
	return s.getOpenCartByID(ctx, s.db, cart.ID)
}

// ClearCart esvazia o carrinho, preservando o endereço.
func (s *Store) ClearCart(ctx context.Context, customerID int64, now time.Time) error {
	cart, err := s.EnsureOpenCart(ctx, customerID, now)
	if err != nil {
		return err
	}
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM cart_items WHERE cart_id = ?`, cart.ID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE carts SET version = version + 1, updated_at = ? WHERE id = ?`, ts(now), cart.ID)
		return err
	})
}

// GetCartView recalcula o carrinho com preços atuais do banco.
func (s *Store) GetCartView(ctx context.Context, customerID int64, settings *domain.StoreSettings, loc *time.Location, now time.Time) (*domain.CartView, error) {
	cart, err := s.EnsureOpenCart(ctx, customerID, now)
	if err != nil {
		return nil, err
	}
	return s.buildCartView(ctx, s.db, cart.ID, settings, loc, now)
}

func (s *Store) buildCartView(ctx context.Context, q querier, cartID int64, settings *domain.StoreSettings, loc *time.Location, now time.Time) (*domain.CartView, error) {
	cart, err := s.getOpenCartByID(ctx, q, cartID)
	if err != nil {
		return nil, err
	}
	view := &domain.CartView{Cart: *cart}
	if settings != nil {
		view.StoreOpen, view.ClosedReason = domain.IsStoreOpen(*settings, now, loc)
		view.MinOrderCents = settings.MinOrderCents
	} else {
		view.StoreOpen = true
	}

	rows, err := q.QueryContext(ctx, `
		SELECT ci.id, ci.cart_id, ci.item_id, i.name, ci.qty, i.price_cents, ci.notes, ci.extras_json,
		       i.stock_qty, i.track_stock, i.active, c.active
		FROM cart_items ci
		JOIN items i ON i.id = ci.item_id
		JOIN categories c ON c.id = i.category_id
		WHERE ci.cart_id = ? ORDER BY ci.id`, cartID)
	if err != nil {
		return nil, err
	}
	type rawLine struct {
		id, itemID, qty, price, stock int64
		name, notes, extrasJSON       string
		track, active, catActive      int
	}
	var raws []rawLine
	for rows.Next() {
		var r rawLine
		var ciID, cartIDScan, itemIDScan, qtyScan, priceScan, stockScan int64
		var track, active, catActive int
		if err := rows.Scan(&ciID, &cartIDScan, &itemIDScan, &r.name, &qtyScan, &priceScan, &r.notes, &r.extrasJSON,
			&stockScan, &track, &active, &catActive); err != nil {
			rows.Close()
			return nil, err
		}
		r.id, r.itemID, r.qty, r.price, r.stock = ciID, itemIDScan, qtyScan, priceScan, stockScan
		r.track, r.active, r.catActive = track, active, catActive
		_ = cartIDScan
		raws = append(raws, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	for _, r := range raws {
		line := domain.CartItem{
			ID: r.id, CartID: cartID, ItemID: r.itemID, Name: r.name, Qty: int(r.qty),
			UnitPriceCents: r.price, Notes: r.notes, TrackStock: r.track == 1, StockQty: r.stock,
		}
		if r.active != 1 || r.catActive != 1 {
			view.Issues = append(view.Issues, fmt.Sprintf("%s não está mais disponível", r.name))
		}
		if line.TrackStock && r.stock < r.qty {
			view.Issues = append(view.Issues, fmt.Sprintf("estoque insuficiente para %s", r.name))
		}
		var stored []cartExtraStored
		if err := jsonUnmarshal(r.extrasJSON, &stored); err != nil {
			return nil, fmt.Errorf("extras inválidos no carrinho: %w", err)
		}
		extraCents := int64(0)
		for _, e := range stored {
			var name string
			var price int64
			var active, maxQty int
			err := q.QueryRowContext(ctx, `
				SELECT name, price_cents, active, max_qty FROM item_extras WHERE id = ? AND item_id = ?`,
				e.ExtraID, r.itemID).Scan(&name, &price, &active, &maxQty)
			if errors.Is(err, sql.ErrNoRows) {
				view.Issues = append(view.Issues, fmt.Sprintf("adicional removido em %s", r.name))
				continue
			}
			if err != nil {
				return nil, err
			}
			if active != 1 {
				view.Issues = append(view.Issues, fmt.Sprintf("adicional indisponível em %s", r.name))
				continue
			}
			if e.Qty < 1 || e.Qty > maxQty {
				view.Issues = append(view.Issues, fmt.Sprintf("quantidade de adicional inválida em %s", r.name))
				continue
			}
			line.Extras = append(line.Extras, domain.CartExtra{
				ExtraID: e.ExtraID, Name: name, PriceCents: price, Qty: e.Qty,
			})
			extraCents += price * int64(e.Qty)
		}
		line.LineTotalCents = (line.UnitPriceCents + extraCents) * int64(line.Qty)
		view.SubtotalCents += line.LineTotalCents
		view.Items = append(view.Items, line)
	}

	if cart.DeliveryQuote != nil {
		quote := cart.DeliveryQuote
		view.AreaName = quote.Label
		view.DeliveryFeeCents = quote.FeeCents
		if quote.FreeAboveCents > 0 && view.SubtotalCents >= quote.FreeAboveCents {
			view.DeliveryFeeCents = 0
		}
		if quote.MinOrderCents > view.MinOrderCents {
			view.MinOrderCents = quote.MinOrderCents
		}
	} else if cart.AreaID > 0 {
		var a domain.DeliveryArea
		var active int
		var created, updated, deleted string
		err := q.QueryRowContext(ctx, `
			SELECT id, name, cep_prefixes, fee_cents, eta_min_minutes, eta_max_minutes, min_order_cents,
			       active, version, created_at, updated_at, deleted_at
			FROM delivery_areas WHERE id = ?`, cart.AreaID).
			Scan(&a.ID, &a.Name, &a.CEPPrefixes, &a.FeeCents, &a.ETAMinMinutes, &a.ETAMaxMinutes,
				&a.MinOrderCents, &active, &a.Version, &created, &updated, &deleted)
		if errors.Is(err, sql.ErrNoRows) {
			view.Issues = append(view.Issues, "área de entrega removida")
		} else if err != nil {
			return nil, err
		} else if active != 1 || deleted != "" {
			view.Issues = append(view.Issues, "área de entrega indisponível")
		} else {
			view.AreaName = a.Name
			view.DeliveryFeeCents = a.FeeCents
			if a.MinOrderCents > view.MinOrderCents {
				view.MinOrderCents = a.MinOrderCents
			}
		}
	}
	if view.Cart.Address.Street == "" && view.Cart.Address.Neighborhood == "" {
		view.Issues = append(view.Issues, "endereço de entrega não informado")
	}
	view.TotalCents = view.SubtotalCents + view.DeliveryFeeCents
	view.BelowMin = view.SubtotalCents < view.MinOrderCents
	if view.BelowMin {
		view.Issues = append(view.Issues, fmt.Sprintf("pedido mínimo de %s", domain.FormatBRL(view.MinOrderCents)))
	}
	if !view.StoreOpen {
		view.Issues = append(view.Issues, view.ClosedReason)
	}
	if len(view.Items) == 0 {
		view.Issues = append(view.Issues, "carrinho vazio")
	}
	return view, nil
}

// --- Checkout ---------------------------------------------------------------

// CheckoutInput agrupa o contexto do resumo.
type CheckoutInput struct {
	CustomerID int64
	Settings   domain.StoreSettings
	Loc        *time.Location
	Now        time.Time
	TTL        time.Duration
}

// CreateCheckout cria um resumo server-side com token de confirmação.
func (s *Store) CreateCheckout(ctx context.Context, in CheckoutInput) (*domain.CheckoutSession, error) {
	cart, err := s.EnsureOpenCart(ctx, in.CustomerID, in.Now)
	if err != nil {
		return nil, err
	}
	preView, err := s.buildCartView(ctx, s.db, cart.ID, &in.Settings, in.Loc, in.Now)
	if err != nil {
		return nil, err
	}
	if len(preView.Issues) > 0 {
		return nil, domain.Invalid("cart", strings.Join(preView.Issues, "; "))
	}
	if preView.AreaName == "" {
		return nil, domain.Invalid("area", "endereço de entrega não informado")
	}
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	hash := hashToken(token)
	var session domain.CheckoutSession
	err = s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		view, err := s.buildCartView(ctx, tx, cart.ID, &in.Settings, in.Loc, in.Now)
		if err != nil {
			return err
		}
		if len(view.Issues) > 0 {
			return domain.Invalid("cart", strings.Join(view.Issues, "; "))
		}
		if view.Cart.Version != cart.Version {
			return domain.ErrVersionConflict
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE checkout_sessions SET used_at = ? WHERE customer_id = ? AND used_at = ''`,
			ts(in.Now), in.CustomerID); err != nil {
			return err
		}
		var checkoutAreaID any
		if view.Cart.AreaID > 0 {
			checkoutAreaID = view.Cart.AreaID
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO checkout_sessions (token_hash, customer_id, cart_id, cart_version, area_id, address_json,
				subtotal_cents, delivery_fee_cents, total_cents, expires_at, used_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?)`,
			hash, in.CustomerID, cart.ID, view.Cart.Version, checkoutAreaID, mustJSON(view.Cart.Address),
			view.SubtotalCents, view.DeliveryFeeCents, view.TotalCents, ts(in.Now.Add(in.TTL)), ts(in.Now))
		if err != nil {
			return err
		}
		id, err := lastInsertID(res)
		if err != nil {
			return err
		}
		session = domain.CheckoutSession{
			ID: id, Token: token, TokenHash: hash, CustomerID: in.CustomerID, CartID: cart.ID,
			CartVersion: view.Cart.Version, AreaID: view.Cart.AreaID, Address: view.Cart.Address,
			SubtotalCents: view.SubtotalCents, DeliveryFeeCents: view.DeliveryFeeCents,
			TotalCents: view.TotalCents, ExpiresAt: in.Now.Add(in.TTL).UTC(), CreatedAt: in.Now.UTC(),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &session, nil
}

// ConfirmInput agrupa o contexto de confirmação.
type ConfirmInput struct {
	CustomerID int64
	CheckoutID int64
	Token      string
	Settings   domain.StoreSettings
	Loc        *time.Location
	Now        time.Time
	OrderTTL   time.Duration
}

// ConfirmCheckout converte o resumo em pedido, reservando estoque. Replays
// devolvem o mesmo pedido (idempotente) e nunca criam pedido duplicado. Exige o
// token emitido na criação do checkout.
func (s *Store) ConfirmCheckout(ctx context.Context, in ConfirmInput) (*domain.Order, error) {
	return s.confirmCheckout(ctx, in, true)
}

// ConfirmCheckoutOwned converte um checkout pertencente ao cliente. Use quando
// a confirmação explícita do cliente é verificada pelo chamador (fluxo do
// WhatsApp); a posse do checkout é validada aqui.
func (s *Store) ConfirmCheckoutOwned(ctx context.Context, in ConfirmInput) (*domain.Order, error) {
	return s.confirmCheckout(ctx, in, false)
}

func (s *Store) confirmCheckout(ctx context.Context, in ConfirmInput, requireToken bool) (*domain.Order, error) {
	tokenHash := hashToken(strings.TrimSpace(in.Token))
	var orderID int64
	var created bool
	err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var (
			chID, custID, cartID, cartVersion, areaID int64
			tokenStored, addressJSON, usedAt, expires string
			subtotal, delivery, total                 int64
		)
		err := tx.QueryRowContext(ctx, `
			SELECT id, customer_id, cart_id, cart_version, COALESCE(area_id, 0), token_hash, address_json,
			       subtotal_cents, delivery_fee_cents, total_cents, expires_at, used_at
			FROM checkout_sessions WHERE id = ?`, in.CheckoutID).
			Scan(&chID, &custID, &cartID, &cartVersion, &areaID, &tokenStored, &addressJSON,
				&subtotal, &delivery, &total, &expires, &usedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if custID != in.CustomerID {
			return domain.ErrNotFound
		}
		if requireToken && subtle.ConstantTimeCompare([]byte(tokenStored), []byte(tokenHash)) != 1 {
			return domain.ErrUnauthorized
		}
		if usedAt != "" {
			if err := tx.QueryRowContext(ctx, `SELECT id FROM orders WHERE checkout_id = ?`, chID).Scan(&orderID); err == nil {
				return nil // replay idempotente
			}
			return domain.ErrConflict
		}
		if !parseTS(expires).After(in.Now) {
			return domain.ErrConflict
		}
		cart, err := s.getOpenCartByID(ctx, tx, cartID)
		if err != nil {
			return domain.ErrConflict
		}
		if cart.CustomerID != in.CustomerID || cart.Status != "open" {
			return domain.ErrConflict
		}
		if cart.Version != cartVersion {
			return domain.ErrConflict
		}
		view, err := s.buildCartView(ctx, tx, cartID, &in.Settings, in.Loc, in.Now)
		if err != nil {
			return err
		}
		if len(view.Issues) > 0 {
			for _, issue := range view.Issues {
				if strings.Contains(issue, "estoque insuficiente") {
					return domain.ErrInsufficientStock
				}
			}
			return domain.Invalid("cart", strings.Join(view.Issues, "; "))
		}
		if view.SubtotalCents != subtotal || view.DeliveryFeeCents != delivery || view.TotalCents != total {
			return domain.ErrConflict
		}
		var storedAddr domain.Address
		if err := jsonUnmarshal(addressJSON, &storedAddr); err != nil {
			return err
		}

		for _, line := range view.Items {
			if !line.TrackStock {
				continue
			}
			res, err := tx.ExecContext(ctx, `
				UPDATE items SET stock_qty = stock_qty - ?, version = version + 1, updated_at = ?
				WHERE id = ? AND stock_qty >= ?`, line.Qty, ts(in.Now), line.ItemID, line.Qty)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			if n == 0 {
				return domain.ErrInsufficientStock
			}
		}

		code, err := s.uniqueOrderCode(ctx, tx)
		if err != nil {
			return err
		}
		var orderAreaID any
		if areaID > 0 {
			orderAreaID = areaID
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO orders (code, checkout_id, customer_id, status, subtotal_cents, delivery_fee_cents,
				total_cents, area_id, address_json, notes, payment_method, version, expires_at,
				created_at, updated_at, paid_confirmed_at, cancelled_at, cancel_reason, delivered_at)
			VALUES (?, ?, ?, 'awaiting_payment', ?, ?, ?, ?, ?, '', 'pix', 1, ?, ?, ?, '', '', '', '')`,
			code, chID, in.CustomerID, subtotal, delivery, total, orderAreaID, addressJSON,
			ts(in.Now.Add(in.OrderTTL)), ts(in.Now), ts(in.Now))
		if err != nil {
			return err
		}
		orderID, err = lastInsertID(res)
		if err != nil {
			return err
		}
		for _, line := range view.Items {
			extrasJSON := mustJSON(line.Extras)
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO order_items (order_id, item_id, name, qty, unit_price_cents, extras_json, notes, line_total_cents)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				orderID, line.ItemID, line.Name, line.Qty, line.UnitPriceCents, extrasJSON, line.Notes, line.LineTotalCents); err != nil {
				return err
			}
			if line.TrackStock {
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO reservations (order_id, item_id, qty, status, created_at, updated_at, released_at)
					VALUES (?, ?, ?, 'held', ?, ?, '')`, orderID, line.ItemID, line.Qty, ts(in.Now), ts(in.Now)); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE checkout_sessions SET used_at = ? WHERE id = ?`, ts(in.Now), chID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE carts SET status = 'converted', version = version + 1, updated_at = ? WHERE id = ?`, ts(in.Now), cartID); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	_ = created
	return s.getOrderBase(ctx, orderID)
}

// GetPendingCheckout devolve o checkout mais recente, não usado e não vencido
// do cliente, sem expor o token.
func (s *Store) GetPendingCheckout(ctx context.Context, customerID int64, now time.Time) (*domain.CheckoutSession, error) {
	var c domain.CheckoutSession
	var addr, expires, created, used string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, customer_id, cart_id, cart_version, COALESCE(area_id, 0), address_json,
		       subtotal_cents, delivery_fee_cents, total_cents, expires_at, used_at, created_at
		FROM checkout_sessions
		WHERE customer_id = ? AND used_at = '' AND expires_at > ?
		ORDER BY id DESC LIMIT 1`, customerID, ts(now)).
		Scan(&c.ID, &c.CustomerID, &c.CartID, &c.CartVersion, &c.AreaID, &addr,
			&c.SubtotalCents, &c.DeliveryFeeCents, &c.TotalCents, &expires, &used, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = jsonUnmarshal(addr, &c.Address)
	c.ExpiresAt = parseTS(expires)
	c.CreatedAt = parseTS(created)
	return &c, nil
}

// GetCheckout devolve um checkout pelo ID (sem token).
func (s *Store) GetCheckout(ctx context.Context, id int64) (*domain.CheckoutSession, error) {
	var c domain.CheckoutSession
	var addr, expires, created, used string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, customer_id, cart_id, cart_version, COALESCE(area_id, 0), address_json,
		       subtotal_cents, delivery_fee_cents, total_cents, expires_at, used_at, created_at
		FROM checkout_sessions WHERE id = ?`, id).
		Scan(&c.ID, &c.CustomerID, &c.CartID, &c.CartVersion, &c.AreaID, &addr,
			&c.SubtotalCents, &c.DeliveryFeeCents, &c.TotalCents, &expires, &used, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = jsonUnmarshal(addr, &c.Address)
	c.ExpiresAt = parseTS(expires)
	c.UsedAt = parseTS(used)
	c.CreatedAt = parseTS(created)
	return &c, nil
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Store) uniqueOrderCode(ctx context.Context, q querier) (string, error) {
	for i := 0; i < 10; i++ {
		code, err := randomCode(6)
		if err != nil {
			return "", err
		}
		var exists int
		if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE code = ?`, code).Scan(&exists); err != nil {
			return "", err
		}
		if exists == 0 {
			return code, nil
		}
	}
	return "", errors.New("não foi possível gerar código de pedido único")
}
