package adminapi

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/store"
)

type userDTO struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Role      string    `json:"role"`
	Active    bool      `json:"active"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toUserDTO(u *domain.User) userDTO {
	if u == nil {
		return userDTO{}
	}
	return userDTO{
		ID: u.ID, Email: u.Email, Name: u.Name, Role: string(u.Role), Active: u.Active,
		Version: u.Version, CreatedAt: u.CreatedAt.UTC(), UpdatedAt: u.UpdatedAt.UTC(),
	}
}

type customerDTO struct {
	ID              int64      `json:"id"`
	WAJID           string     `json:"wa_jid"`
	Phone           string     `json:"phone"`
	PushName        string     `json:"push_name"`
	Tier            string     `json:"tier"`
	Strikes         int        `json:"strikes"`
	Blocked         bool       `json:"blocked"`
	BlockedUntil    *time.Time `json:"blocked_until"`
	OrdersPaid      int        `json:"orders_paid"`
	TotalSpentCents int64      `json:"total_spent_cents"`
	TotalSpentBRL   string     `json:"total_spent_brl"`
	CreatedAt       time.Time  `json:"created_at"`
	LastSeenAt      *time.Time `json:"last_seen_at"`
	Version         int64      `json:"version"`
}

func toCustomerDTO(c *domain.Customer) customerDTO {
	if c == nil {
		return customerDTO{}
	}
	return customerDTO{
		ID: c.ID, WAJID: c.WAJID, Phone: c.Phone, PushName: c.PushName, Tier: string(c.Tier),
		Strikes: c.Strikes, Blocked: !c.BlockedUntil.IsZero() && c.BlockedUntil.After(time.Now().UTC()),
		BlockedUntil: nullableTime(c.BlockedUntil), OrdersPaid: c.OrdersPaid,
		TotalSpentCents: c.TotalSpentCents, TotalSpentBRL: domain.FormatBRL(c.TotalSpentCents),
		CreatedAt: c.CreatedAt.UTC(), LastSeenAt: nullableTime(c.LastSeenAt), Version: c.Version,
	}
}

type categoryDTO struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Position  int       `json:"position"`
	Active    bool      `json:"active"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toCategoryDTO(c domain.Category) categoryDTO {
	return categoryDTO{
		ID: c.ID, Name: c.Name, Position: c.Position, Active: c.Active, Version: c.Version,
		CreatedAt: c.CreatedAt.UTC(), UpdatedAt: c.UpdatedAt.UTC(),
	}
}

type aliasDTO struct {
	ID     int64  `json:"id"`
	ItemID int64  `json:"item_id"`
	Alias  string `json:"alias"`
}

func toAliasDTO(a domain.Alias) aliasDTO {
	return aliasDTO{ID: a.ID, ItemID: a.ItemID, Alias: a.Alias}
}

type extraDTO struct {
	ID         int64  `json:"id"`
	ItemID     int64  `json:"item_id"`
	Name       string `json:"name"`
	PriceCents int64  `json:"price_cents"`
	PriceBRL   string `json:"price_brl"`
	Active     bool   `json:"active"`
	MaxQty     int    `json:"max_qty"`
}

func toExtraDTO(e domain.Extra) extraDTO {
	return extraDTO{
		ID: e.ID, ItemID: e.ItemID, Name: e.Name, PriceCents: e.PriceCents,
		PriceBRL: domain.FormatBRL(e.PriceCents), Active: e.Active, MaxQty: e.MaxQty,
	}
}

type itemDTO struct {
	ID          int64      `json:"id"`
	CategoryID  int64      `json:"category_id"`
	Category    string     `json:"category"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	PriceCents  int64      `json:"price_cents"`
	PriceBRL    string     `json:"price_brl"`
	StockQty    int64      `json:"stock_qty"`
	TrackStock  bool       `json:"track_stock"`
	SoldOut     bool       `json:"sold_out"`
	Active      bool       `json:"active"`
	Position    int        `json:"position"`
	ImageURL    string     `json:"image_url"`
	Version     int64      `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	Aliases     []aliasDTO `json:"aliases"`
	Extras      []extraDTO `json:"extras"`
}

func toItemDTO(it domain.Item) itemDTO {
	aliases := make([]aliasDTO, 0, len(it.Aliases))
	for _, a := range it.Aliases {
		aliases = append(aliases, toAliasDTO(a))
	}
	extras := make([]extraDTO, 0, len(it.Extras))
	for _, e := range it.Extras {
		extras = append(extras, toExtraDTO(e))
	}
	return itemDTO{
		ID: it.ID, CategoryID: it.CategoryID, Category: it.Category, Name: it.Name,
		Description: it.Description, PriceCents: it.PriceCents, PriceBRL: domain.FormatBRL(it.PriceCents),
		StockQty: it.StockQty, TrackStock: it.TrackStock, SoldOut: it.TrackStock && it.StockQty <= 0,
		Active: it.Active, Position: it.Position, ImageURL: it.ImageURL, Version: it.Version,
		CreatedAt: it.CreatedAt.UTC(), UpdatedAt: it.UpdatedAt.UTC(), Aliases: aliases, Extras: extras,
	}
}

type stockDTO struct {
	ItemID     int64  `json:"item_id"`
	Name       string `json:"name"`
	Category   string `json:"category"`
	StockQty   int64  `json:"stock_qty"`
	TrackStock bool   `json:"track_stock"`
	Active     bool   `json:"active"`
	LowStock   bool   `json:"low_stock"`
	PriceCents int64  `json:"price_cents"`
	PriceBRL   string `json:"price_brl"`
}

func toStockDTO(r store.StockRow) stockDTO {
	return stockDTO{
		ItemID: r.ItemID, Name: r.Name, Category: r.Category, StockQty: r.StockQty,
		TrackStock: r.TrackStock, Active: r.Active, LowStock: r.LowStock,
		PriceCents: r.PriceCents, PriceBRL: domain.FormatBRL(r.PriceCents),
	}
}

type areaDTO struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	CEPPrefixes   string     `json:"cep_prefixes"`
	FeeCents      int64      `json:"fee_cents"`
	FeeBRL        string     `json:"fee_brl"`
	ETAMinMinutes int        `json:"eta_min_minutes"`
	ETAMaxMinutes int        `json:"eta_max_minutes"`
	MinOrderCents int64      `json:"min_order_cents"`
	MinOrderBRL   string     `json:"min_order_brl"`
	Active        bool       `json:"active"`
	Version       int64      `json:"version"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	DeletedAt     *time.Time `json:"deleted_at"`
}

func toAreaDTO(a domain.DeliveryArea) areaDTO {
	return areaDTO{
		ID: a.ID, Name: a.Name, CEPPrefixes: a.CEPPrefixes, FeeCents: a.FeeCents,
		FeeBRL: domain.FormatBRL(a.FeeCents), ETAMinMinutes: a.ETAMinMinutes, ETAMaxMinutes: a.ETAMaxMinutes,
		MinOrderCents: a.MinOrderCents, MinOrderBRL: domain.FormatBRL(a.MinOrderCents),
		Active: a.Active, Version: a.Version, CreatedAt: a.CreatedAt.UTC(), UpdatedAt: a.UpdatedAt.UTC(),
		DeletedAt: nullableTime(a.DeletedAt),
	}
}

type areaVersionDTO struct {
	ID        int64     `json:"id"`
	AreaID    int64     `json:"area_id"`
	Version   int64     `json:"version"`
	Snapshot  areaDTO   `json:"snapshot"`
	CreatedBy int64     `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

type settingsDTO struct {
	ID            int64             `json:"id"`
	StoreName     string            `json:"store_name"`
	PixKey        string            `json:"pix_key"`
	PixHolder     string            `json:"pix_holder"`
	MinOrderCents int64             `json:"min_order_cents"`
	MinOrderBRL   string            `json:"min_order_brl"`
	PrepTimeMin   int               `json:"prep_time_min"`
	OpenOverride  string            `json:"open_override"`
	Hours         domain.Hours      `json:"hours"`
	Messages      map[string]string `json:"messages"`
	Version       int64             `json:"version"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

func toSettingsDTO(s *domain.StoreSettings) settingsDTO {
	if s == nil {
		return settingsDTO{}
	}
	return settingsDTO{
		ID: s.ID, StoreName: s.StoreName, PixKey: s.PixKey, PixHolder: s.PixHolder,
		MinOrderCents: s.MinOrderCents, MinOrderBRL: domain.FormatBRL(s.MinOrderCents),
		PrepTimeMin: s.PrepTimeMin, OpenOverride: string(s.OpenOverride), Hours: s.Hours,
		Messages: s.Messages, Version: s.Version, UpdatedAt: s.UpdatedAt.UTC(),
	}
}

type orderItemDTO struct {
	ID             int64              `json:"id"`
	ItemID         int64              `json:"item_id"`
	Name           string             `json:"name"`
	Qty            int                `json:"qty"`
	UnitPriceCents int64              `json:"unit_price_cents"`
	UnitPriceBRL   string             `json:"unit_price_brl"`
	Extras         []domain.CartExtra `json:"extras"`
	Notes          string             `json:"notes"`
	LineTotalCents int64              `json:"line_total_cents"`
	LineTotalBRL   string             `json:"line_total_brl"`
}

func toOrderItemDTO(it domain.OrderItem) orderItemDTO {
	return orderItemDTO{
		ID: it.ID, ItemID: it.ItemID, Name: it.Name, Qty: it.Qty,
		UnitPriceCents: it.UnitPriceCents, UnitPriceBRL: domain.FormatBRL(it.UnitPriceCents),
		Extras: it.Extras, Notes: it.Notes, LineTotalCents: it.LineTotalCents,
		LineTotalBRL: domain.FormatBRL(it.LineTotalCents),
	}
}

type orderDTO struct {
	ID               int64          `json:"id"`
	Code             string         `json:"code"`
	Status           string         `json:"status"`
	StatusLabel      string         `json:"status_label"`
	CustomerID       int64          `json:"customer_id"`
	Customer         *customerDTO   `json:"customer,omitempty"`
	SubtotalCents    int64          `json:"subtotal_cents"`
	SubtotalBRL      string         `json:"subtotal_brl"`
	DeliveryFeeCents int64          `json:"delivery_fee_cents"`
	DeliveryFeeBRL   string         `json:"delivery_fee_brl"`
	TotalCents       int64          `json:"total_cents"`
	TotalBRL         string         `json:"total_brl"`
	AreaID           int64          `json:"area_id"`
	Address          domain.Address `json:"address"`
	Notes            string         `json:"notes"`
	Version          int64          `json:"version"`
	ExpiresAt        *time.Time     `json:"expires_at"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
	PaidConfirmedAt  *time.Time     `json:"paid_confirmed_at"`
	CancelledAt      *time.Time     `json:"cancelled_at"`
	CancelReason     string         `json:"cancel_reason"`
	DeliveredAt      *time.Time     `json:"delivered_at"`
	PaymentMethod    string         `json:"payment_method"`
	Items            []orderItemDTO `json:"items,omitempty"`
	Payment          *paymentDTO    `json:"payment,omitempty"`
}

func toOrderDTO(o domain.Order) orderDTO {
	return orderDTO{
		ID: o.ID, Code: o.Code, Status: string(o.Status), StatusLabel: domain.OrderStatusLabel(o.Status),
		CustomerID: o.CustomerID, SubtotalCents: o.SubtotalCents, SubtotalBRL: domain.FormatBRL(o.SubtotalCents),
		DeliveryFeeCents: o.DeliveryFeeCents, DeliveryFeeBRL: domain.FormatBRL(o.DeliveryFeeCents),
		TotalCents: o.TotalCents, TotalBRL: domain.FormatBRL(o.TotalCents),
		AreaID: o.AreaID, Address: o.Address, Notes: o.Notes, Version: o.Version,
		ExpiresAt: nullableTime(o.ExpiresAt), CreatedAt: o.CreatedAt.UTC(), UpdatedAt: o.UpdatedAt.UTC(),
		PaidConfirmedAt: nullableTime(o.PaidConfirmedAt), CancelledAt: nullableTime(o.CancelledAt),
		CancelReason: o.CancelReason, DeliveredAt: nullableTime(o.DeliveredAt), PaymentMethod: o.PaymentMethod,
	}
}

func toOrderViewDTO(v *domain.OrderView) orderDTO {
	if v == nil {
		return orderDTO{}
	}
	d := toOrderDTO(v.Order)
	d.Customer = customerPtr(v.Customer)
	if len(v.Items) > 0 {
		d.Items = make([]orderItemDTO, 0, len(v.Items))
		for _, it := range v.Items {
			d.Items = append(d.Items, toOrderItemDTO(it))
		}
	}
	if v.Payment != nil {
		p := toPaymentDTO(v.Payment)
		d.Payment = &p
	}
	return d
}

func toOrderListDTO(li domain.OrderListItem) orderDTO {
	d := toOrderDTO(li.Order)
	d.Customer = customerPtr(li.Customer)
	return d
}

type orderListItemDTO struct {
	orderDTO
	ItemCount     int    `json:"item_count"`
	PaymentID     int64  `json:"payment_id"`
	PaymentStatus string `json:"payment_status"`
}

func toOrderListItemDTO(li domain.OrderListItem) orderListItemDTO {
	return orderListItemDTO{
		orderDTO: toOrderListDTO(li), ItemCount: li.ItemCount,
		PaymentID: li.PaymentID, PaymentStatus: li.PaymentStatus,
	}
}

type receiptDTO struct {
	ID          int64     `json:"id"`
	SHA256      string    `json:"sha256"`
	MIME        string    `json:"mime"`
	SizeBytes   int64     `json:"size_bytes"`
	CreatedAt   time.Time `json:"created_at"`
	UseCount    int       `json:"use_count"`
	DownloadURL string    `json:"download_url"`
}

type paymentDTO struct {
	ID           int64        `json:"id"`
	OrderID      int64        `json:"order_id"`
	OrderCode    string       `json:"order_code"`
	Status       string       `json:"status"`
	StatusLabel  string       `json:"status_label"`
	AmountCents  int64        `json:"amount_cents"`
	AmountBRL    string       `json:"amount_brl"`
	Receipt      *receiptDTO  `json:"receipt,omitempty"`
	RejectReason string       `json:"reject_reason"`
	ReviewedBy   int64        `json:"reviewed_by"`
	ReviewedAt   *time.Time   `json:"reviewed_at"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
	Version      int64        `json:"version"`
	Customer     *customerDTO `json:"customer,omitempty"`
}

func toPaymentDTO(p *domain.Payment) paymentDTO {
	if p == nil {
		return paymentDTO{}
	}
	d := paymentDTO{
		ID: p.ID, OrderID: p.OrderID, OrderCode: p.OrderCode, Status: string(p.Status),
		StatusLabel: domain.PaymentStatusLabel(p.Status), AmountCents: p.AmountCents,
		AmountBRL: domain.FormatBRL(p.AmountCents), RejectReason: p.RejectReason,
		ReviewedBy: p.ReviewedBy, ReviewedAt: nullableTime(p.ReviewedAt),
		CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(), Version: p.Version,
	}
	d.Customer = customerPtr(p.Customer)
	if p.Receipt != nil {
		d.Receipt = &receiptDTO{
			ID: p.Receipt.ID, SHA256: p.Receipt.SHA256, MIME: p.Receipt.MIME,
			SizeBytes: p.Receipt.SizeBytes, CreatedAt: p.Receipt.CreatedAt.UTC(),
			UseCount: p.Receipt.UseCount, DownloadURL: "/api/payments/" + itoa(p.ID) + "/receipt",
		}
	}
	return d
}

func customerPtr(c *domain.Customer) *customerDTO {
	if c == nil {
		return nil
	}
	d := toCustomerDTO(c)
	return &d
}

type messageDTO struct {
	ID             int64     `json:"id"`
	ConversationID int64     `json:"conversation_id"`
	Direction      string    `json:"direction"`
	Author         string    `json:"author"`
	Body           string    `json:"body"`
	MediaKind      string    `json:"media_kind"`
	CreatedAt      time.Time `json:"created_at"`
}

func toMessageDTO(m domain.Message) messageDTO {
	return messageDTO{
		ID: m.ID, ConversationID: m.ConversationID, Direction: m.Direction, Author: m.Author,
		Body: m.Body, MediaKind: m.MediaKind, CreatedAt: m.CreatedAt.UTC(),
	}
}

type conversationDTO struct {
	ID             int64        `json:"id"`
	Mode           string       `json:"mode"`
	UnreadCount    int          `json:"unread_count"`
	LastInboundAt  *time.Time   `json:"last_inbound_at"`
	LastOutboundAt *time.Time   `json:"last_outbound_at"`
	LastMessage    string       `json:"last_message,omitempty"`
	LastMessageAt  *time.Time   `json:"last_message_at"`
	CreatedAt      time.Time    `json:"created_at"`
	UpdatedAt      time.Time    `json:"updated_at"`
	Version        int64        `json:"version"`
	Customer       *customerDTO `json:"customer,omitempty"`
}

func toConversationDTO(c *domain.Conversation) conversationDTO {
	if c == nil {
		return conversationDTO{}
	}
	return conversationDTO{
		ID: c.ID, Mode: string(c.Mode), UnreadCount: c.UnreadCount,
		LastInboundAt: nullableTime(c.LastInboundAt), LastOutboundAt: nullableTime(c.LastOutboundAt),
		CreatedAt: c.CreatedAt.UTC(), UpdatedAt: c.UpdatedAt.UTC(), Version: c.Version,
		Customer: customerPtr(c.Customer),
	}
}

func toConversationListItemDTO(li store.ConversationListItem) conversationDTO {
	d := toConversationDTO(&li.Conversation)
	d.LastMessage = li.LastMessage
	d.LastMessageAt = nullableTime(li.LastAt)
	return d
}

type blockDTO struct {
	ID         int64        `json:"id"`
	CustomerID int64        `json:"customer_id"`
	JID        string       `json:"jid"`
	Phone      string       `json:"phone"`
	Reason     string       `json:"reason"`
	CreatedBy  int64        `json:"created_by"`
	CreatedAt  time.Time    `json:"created_at"`
	ExpiresAt  *time.Time   `json:"expires_at"`
	RevokedAt  *time.Time   `json:"revoked_at"`
	Active     bool         `json:"active"`
	Customer   *customerDTO `json:"customer,omitempty"`
}

func toBlockDTO(b domain.Block) blockDTO {
	active := b.RevokedAt.IsZero() && (b.ExpiresAt.IsZero() || b.ExpiresAt.After(time.Now().UTC()))
	return blockDTO{
		ID: b.ID, CustomerID: b.CustomerID, JID: b.JID, Phone: b.Phone, Reason: b.Reason,
		CreatedBy: b.CreatedBy, CreatedAt: b.CreatedAt.UTC(), ExpiresAt: nullableTime(b.ExpiresAt),
		RevokedAt: nullableTime(b.RevokedAt), Active: active, Customer: customerPtr(b.Customer),
	}
}

type auditDTO struct {
	ID         int64     `json:"id"`
	ActorType  string    `json:"actor_type"`
	ActorID    int64     `json:"actor_id"`
	ActorLabel string    `json:"actor_label"`
	Action     string    `json:"action"`
	EntityType string    `json:"entity_type"`
	EntityID   int64     `json:"entity_id"`
	Before     any       `json:"before"`
	After      any       `json:"after"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"user_agent"`
	CreatedAt  time.Time `json:"created_at"`
}

func toAuditDTO(e domain.AuditEntry) auditDTO {
	return auditDTO{
		ID: e.ID, ActorType: string(e.ActorType), ActorID: e.ActorID, ActorLabel: e.ActorLabel,
		Action: e.Action, EntityType: e.EntityType, EntityID: e.EntityID,
		Before: rawJSON(e.BeforeJSON), After: rawJSON(e.AfterJSON),
		IP: e.IP, UserAgent: e.UserAgent, CreatedAt: e.CreatedAt.UTC(),
	}
}

type dailyPointDTO struct {
	Day   string `json:"day"`
	Value int64  `json:"value"`
}

func toDailyPoints(points []store.DailyPoint) []dailyPointDTO {
	out := make([]dailyPointDTO, 0, len(points))
	for _, p := range points {
		out = append(out, dailyPointDTO{Day: p.Day, Value: p.Value})
	}
	return out
}

type statusCountDTO struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
	Label  string `json:"label,omitempty"`
}

func toStatusCounts(counts []store.StatusCount, labels bool) []statusCountDTO {
	out := make([]statusCountDTO, 0, len(counts))
	for _, c := range counts {
		d := statusCountDTO{Status: c.Status, Count: c.Count}
		if labels {
			d.Label = domain.OrderStatusLabel(domain.OrderStatus(c.Status))
		}
		out = append(out, d)
	}
	return out
}

func rawJSONString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if s == "" {
			return ""
		}
		if json.Valid([]byte(s)) {
			return s
		}
		b, _ := json.Marshal(s)
		return string(b)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func rawJSON(s string) any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return s
	}
	return v
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}
