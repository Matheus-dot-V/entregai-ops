// Package messenger abstrai o transporte de mensagens (WhatsApp). O bot só
// envia mensagens em resposta a um contato que escreveu primeiro.
package messenger

import (
	"context"
	"errors"
	"time"
)

// Provider identifica o transporte em uso.
type Provider string

const (
	ProviderDisabled  Provider = "disabled"
	ProviderFake      Provider = "fake"
	ProviderWhatsMeow Provider = "whatsmeow"
)

// Media é um arquivo recebido.
type Media struct {
	Kind     string // image | document
	MIME     string
	FileName string
	Size     int64
	Data     []byte
}

// Location é uma localização compartilhada pelo cliente no WhatsApp.
type Location struct {
	Latitude  float64
	Longitude float64
	Name      string
	Address   string
}

// Inbound é uma mensagem recebida do WhatsApp.
type Inbound struct {
	ID        string
	ChatJID   string
	SenderJID string
	PushName  string
	Text      string
	Media     *Media
	Location  *Location
	Timestamp time.Time
}

// Status é o estado do transporte para o painel.
type Status struct {
	Provider  string    `json:"provider"`
	Connected bool      `json:"connected"`
	LoggedIn  bool      `json:"logged_in"`
	SelfJID   string    `json:"self_jid,omitempty"`
	PushName  string    `json:"push_name,omitempty"`
	HasQR     bool      `json:"has_qr"`
	UpdatedAt time.Time `json:"updated_at"`
	LastError string    `json:"last_error,omitempty"`
}

// QRState é o QR code atual para pareamento.
type QRState struct {
	Available bool      `json:"available"`
	Code      string    `json:"code,omitempty"`
	DataURL   string    `json:"data_url,omitempty"`
	ExpiresAt time.Time `json:"expires_at,omitempty"`
}

// Messenger é o contrato usado pelo orquestrador e pela Admin API.
type Messenger interface {
	Start(ctx context.Context, handler func(context.Context, Inbound)) error
	SendText(ctx context.Context, to, text string) (string, error)
	Status() Status
	QR() QRState
	Logout(ctx context.Context) error
	Close() error
}

// ErrNotConnected indica transporte indisponível.
var ErrNotConnected = errors.New("mensageria: transporte não conectado")
