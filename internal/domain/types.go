// Package domain contém tipos, regras e erros compartilhados pelo bot e pela
// API administrativa. Valores monetários são sempre inteiros em centavos de
// real (BRL); datas são UTC.
package domain

import (
	"errors"
	"time"
)

// Role é o papel de um usuário administrativo.
type Role string

const (
	RoleOperator Role = "operator"
	RoleAdmin    Role = "admin"
)

func (r Role) Valid() bool { return r == RoleOperator || r == RoleAdmin }

// Tier classifica o cliente para limites de custo e prioridade de fila.
type Tier string

const (
	TierNew     Tier = "new"
	TierKnown   Tier = "known"
	TierTrusted Tier = "trusted"
)

func (t Tier) Valid() bool { return t == TierNew || t == TierKnown || t == TierTrusted }

// Priority devolve a prioridade de fila (menor = mais prioritário).
func (t Tier) Priority() int {
	switch t {
	case TierTrusted:
		return 0
	case TierKnown:
		return 1
	default:
		return 2
	}
}

// OrderStatus é o estado do pedido. paid_confirmed só pode ser atingido pela
// aprovação humana de um pagamento.
type OrderStatus string

const (
	StatusAwaitingPayment OrderStatus = "awaiting_payment"
	StatusPaymentReview   OrderStatus = "payment_review"
	StatusPaidConfirmed   OrderStatus = "paid_confirmed"
	StatusPreparing       OrderStatus = "preparing"
	StatusOutForDelivery  OrderStatus = "out_for_delivery"
	StatusDelivered       OrderStatus = "delivered"
	StatusCancelled       OrderStatus = "cancelled"
	StatusExpired         OrderStatus = "expired"
)

func (s OrderStatus) Valid() bool {
	switch s {
	case StatusAwaitingPayment, StatusPaymentReview, StatusPaidConfirmed,
		StatusPreparing, StatusOutForDelivery, StatusDelivered,
		StatusCancelled, StatusExpired:
		return true
	}
	return false
}

// PaymentStatus é o estado do comprovante/pagamento.
type PaymentStatus string

const (
	PaymentPending  PaymentStatus = "pending"
	PaymentApproved PaymentStatus = "approved"
	PaymentRejected PaymentStatus = "rejected"
)

func (s PaymentStatus) Valid() bool {
	return s == PaymentPending || s == PaymentApproved || s == PaymentRejected
}

// ConversationMode define se quem responde é a IA ou um operador humano.
type ConversationMode string

const (
	ModeAI    ConversationMode = "ai"
	ModeHuman ConversationMode = "human"
)

// ActorType identifica quem praticou uma ação auditada.
type ActorType string

const (
	ActorSystem   ActorType = "system"
	ActorCustomer ActorType = "customer"
	ActorBot      ActorType = "bot"
	ActorHuman    ActorType = "human"
)

// OpenOverride controla a abertura da loja.
type OpenOverride string

const (
	OpenAuto   OpenOverride = "auto"
	OpenAlways OpenOverride = "open"
	OpenClosed OpenOverride = "closed"
)

// User é um operador ou administrador do painel.
type User struct {
	ID           int64
	Email        string
	Name         string
	PasswordHash string
	Role         Role
	Active       bool
	Version      int64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Session é uma sessão autenticada. TokenHash é SHA-256 do token do cookie.
type Session struct {
	TokenHash   string
	UserID      int64
	CSRFToken   string
	CreatedAt   time.Time
	ExpiresAt   time.Time
	StepUpUntil time.Time
	IP          string
	UserAgent   string
	LastSeenAt  time.Time
	User        User
}

// Customer é um contato do WhatsApp.
type Customer struct {
	ID              int64
	WAJID           string
	Phone           string
	PushName        string
	Tier            Tier
	Strikes         int
	BlockedUntil    time.Time
	OrdersPaid      int
	TotalSpentCents int64
	CreatedAt       time.Time
	LastSeenAt      time.Time
	Version         int64
}

// Conversation guarda o modo de atendimento e a última atividade.
type Conversation struct {
	ID             int64
	CustomerID     int64
	Mode           ConversationMode
	UnreadCount    int
	LastInboundAt  time.Time
	LastOutboundAt time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
	Version        int64
	Customer       *Customer
}

// Message é uma mensagem trocada na conversa.
type Message struct {
	ID             int64
	ConversationID int64
	WAMessageID    string
	Direction      string // "in" ou "out"
	Author         string // customer, bot, human, system
	Body           string
	MediaKind      string
	CreatedAt      time.Time
}

// Category agrupa itens do cardápio.
type Category struct {
	ID        int64
	Name      string
	Position  int
	Active    bool
	Version   int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Alias é um sinônimo usado na busca do cardápio.
type Alias struct {
	ID         int64
	ItemID     int64
	Alias      string
	Normalized string
}

// Extra é um adicional de um item.
type Extra struct {
	ID         int64
	ItemID     int64
	Name       string
	PriceCents int64
	Active     bool
	MaxQty     int
}

// Item é um produto do cardápio.
type Item struct {
	ID          int64
	CategoryID  int64
	Name        string
	Description string
	PriceCents  int64
	StockQty    int64
	TrackStock  bool
	Active      bool
	Position    int
	ImageURL    string
	Version     int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Category    string
	Aliases     []Alias
	Extras      []Extra
}

// Address é o endereço de entrega informado pelo cliente.
type Address struct {
	Neighborhood string `json:"neighborhood"`
	Street       string `json:"street"`
	Number       string `json:"number"`
	Complement   string `json:"complement"`
	Reference    string `json:"reference"`
	CEP          string `json:"cep"`
}

// Empty informa se o endereço não tem nem bairro nem rua.
func (a Address) Empty() bool { return a.Neighborhood == "" && a.Street == "" }

// DayHours define o horário de um dia da semana.
type DayHours struct {
	Enabled bool   `json:"enabled"`
	Open    string `json:"open"`  // HH:MM
	Close   string `json:"close"` // HH:MM; menor que Open significa virada de dia
}

// Hours é o horário semanal; chaves mon..sun.
type Hours map[string]DayHours

// StoreSettings é a configuração única da loja.
type StoreSettings struct {
	ID            int64
	StoreName     string
	PixKey        string
	PixHolder     string
	MinOrderCents int64
	PrepTimeMin   int
	OpenOverride  OpenOverride
	Hours         Hours
	Messages      map[string]string
	Version       int64
	UpdatedAt     time.Time
}

// DeliveryArea é uma área de entrega.
type DeliveryArea struct {
	ID            int64
	Name          string
	CEPPrefixes   string
	FeeCents      int64
	ETAMinMinutes int
	ETAMaxMinutes int
	MinOrderCents int64
	Active        bool
	Version       int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
	DeletedAt     time.Time
}

// AreaVersion é um snapshot histórico de uma área de entrega.
type AreaVersion struct {
	ID        int64
	AreaID    int64
	Version   int64
	Snapshot  DeliveryArea
	CreatedBy int64
	CreatedAt time.Time
}

// CartExtra é um adicional escolhido no carrinho.
type CartExtra struct {
	ExtraID    int64  `json:"extra_id"`
	Name       string `json:"name"`
	PriceCents int64  `json:"price_cents"`
	Qty        int    `json:"qty"`
}

// CartItem é uma linha do carrinho.
type CartItem struct {
	ID             int64
	CartID         int64
	ItemID         int64
	Name           string
	Qty            int
	UnitPriceCents int64
	Notes          string
	Extras         []CartExtra
	LineTotalCents int64
	TrackStock     bool
	StockQty       int64
}

// Cart é o carrinho aberto de um cliente.
type Cart struct {
	ID            int64
	CustomerID    int64
	Status        string
	AreaID        int64
	Address       Address
	DeliveryQuote *CartDeliveryQuote
	Version       int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type CartDeliveryQuote struct {
	Source         string `json:"source"`
	Label          string `json:"label"`
	FeeCents       int64  `json:"fee_cents"`
	MinOrderCents  int64  `json:"min_order_cents"`
	FreeAboveCents int64  `json:"free_above_cents"`
	ETAMinMinutes  int    `json:"eta_min_minutes"`
	ETAMaxMinutes  int    `json:"eta_max_minutes"`
}

// CartView é o carrinho com totais calculados exclusivamente pelo código.
type CartView struct {
	Cart             Cart
	Items            []CartItem
	SubtotalCents    int64
	DeliveryFeeCents int64
	TotalCents       int64
	MinOrderCents    int64
	BelowMin         bool
	AreaName         string
	StoreOpen        bool
	ClosedReason     string
	Issues           []string
}

// Order é um pedido confirmado (snapshot imutável de itens e preços).
type Order struct {
	ID               int64
	Code             string
	CheckoutID       int64
	CustomerID       int64
	Status           OrderStatus
	SubtotalCents    int64
	DeliveryFeeCents int64
	TotalCents       int64
	AreaID           int64
	Address          Address
	Notes            string
	Version          int64
	ExpiresAt        time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
	PaidConfirmedAt  time.Time
	CancelledAt      time.Time
	CancelReason     string
	DeliveredAt      time.Time
	PaymentMethod    string
}

// OrderView é o pedido com itens, pagamento e cliente.
type OrderView struct {
	Order    Order
	Items    []OrderItem
	Payment  *Payment
	Customer *Customer
}

// OrderListItem é uma linha da lista de pedidos.
type OrderListItem struct {
	Order         Order
	Customer      *Customer
	ItemCount     int
	PaymentID     int64
	PaymentStatus string
}

// OrderItem é uma linha congelada do pedido.
type OrderItem struct {
	ID             int64
	OrderID        int64
	ItemID         int64
	Name           string
	Qty            int
	UnitPriceCents int64
	Extras         []CartExtra
	Notes          string
	LineTotalCents int64
}

// Reservation é a reserva de estoque de um pedido.
type Reservation struct {
	ID         int64
	OrderID    int64
	ItemID     int64
	Qty        int64
	Status     string // held, confirmed, released
	CreatedAt  time.Time
	UpdatedAt  time.Time
	ReleasedAt time.Time
}

// Receipt é o arquivo de comprovante armazenado por hash.
type Receipt struct {
	ID          int64
	SHA256      string
	MIME        string
	SizeBytes   int64
	StorageName string
	CreatedAt   time.Time
	UseCount    int
}

// Payment é uma tentativa de pagamento PIX vinculada a um pedido.
type Payment struct {
	ID           int64
	OrderID      int64
	Status       PaymentStatus
	AmountCents  int64
	Receipt      *Receipt
	RejectReason string
	ReviewedBy   int64
	ReviewedAt   time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Version      int64
	OrderCode    string
	Customer     *Customer
}

// CheckoutSession é o resumo server-side que antecede a criação do pedido.
type CheckoutSession struct {
	ID               int64
	Token            string
	TokenHash        string
	CustomerID       int64
	CartID           int64
	CartVersion      int64
	AreaID           int64
	Address          Address
	SubtotalCents    int64
	DeliveryFeeCents int64
	TotalCents       int64
	ExpiresAt        time.Time
	UsedAt           time.Time
	CreatedAt        time.Time
}

// Block é um bloqueio manual de número.
type Block struct {
	ID         int64
	CustomerID int64
	JID        string
	Phone      string
	Reason     string
	CreatedBy  int64
	CreatedAt  time.Time
	ExpiresAt  time.Time
	RevokedAt  time.Time
	Customer   *Customer
}

// AuditEntry é um registro imutável de auditoria.
type AuditEntry struct {
	ID         int64
	ActorType  ActorType
	ActorID    int64
	ActorLabel string
	Action     string
	EntityType string
	EntityID   int64
	BeforeJSON string
	AfterJSON  string
	IP         string
	UserAgent  string
	CreatedAt  time.Time
}

// DailyBudget é o consumo agregado de LLM por dia (micros de real).
type DailyBudget struct {
	Day            string
	SpentMicros    int64
	NewSpentMicros int64
}

// Erros sentinela de negócio.
var (
	ErrNotFound          = errors.New("registro não encontrado")
	ErrConflict          = errors.New("conflito de estado")
	ErrVersionConflict   = errors.New("versão desatualizada")
	ErrInsufficientStock = errors.New("estoque insuficiente")
	ErrInvalidTransition = errors.New("transição de estado inválida")
	ErrDuplicate         = errors.New("registro duplicado")
	ErrBudgetExceeded    = errors.New("orçamento diário esgotado")
	ErrUnauthorized      = errors.New("não autorizado")
)

// ValidationError indica entrada inválida com campo identificável.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Field == "" {
		return e.Message
	}
	return e.Field + ": " + e.Message
}

// Invalid cria um ValidationError.
func Invalid(field, message string) error { return &ValidationError{Field: field, Message: message} }
