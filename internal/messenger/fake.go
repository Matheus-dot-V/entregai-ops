package messenger

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Disabled é um transporte que não envia nem recebe mensagens.
type Disabled struct {
	logger *slog.Logger
	mu     sync.Mutex
	status Status
}

// NewDisabled cria o transporte desligado.
func NewDisabled(logger *slog.Logger) *Disabled {
	if logger == nil {
		logger = slog.Default()
	}
	return &Disabled{logger: logger, status: Status{Provider: string(ProviderDisabled), UpdatedAt: time.Now().UTC()}}
}

// Start implementa Messenger.
func (d *Disabled) Start(context.Context, func(context.Context, Inbound)) error { return nil }

// SendText implementa Messenger.
func (d *Disabled) SendText(context.Context, string, string) (string, error) {
	return "", fmt.Errorf("%w: WHATSAPP_PROVIDER=disabled", ErrNotConnected)
}

// Status implementa Messenger.
func (d *Disabled) Status() Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.status
}

// QR implementa Messenger.
func (d *Disabled) QR() QRState { return QRState{} }

// Logout implementa Messenger.
func (d *Disabled) Logout(context.Context) error { return nil }

// Close implementa Messenger.
func (d *Disabled) Close() error { return nil }

// Sent é uma mensagem registrada pelo transporte fake.
type Sent struct {
	To   string
	Text string
	ID   string
	At   time.Time
}

// Fake registra envios e permite injetar mensagens em testes.
type Fake struct {
	logger  *slog.Logger
	mu      sync.Mutex
	sent    []Sent
	handler func(context.Context, Inbound)
	status  Status
	qr      QRState
	started bool
}

// NewFake cria o transporte fake.
func NewFake(logger *slog.Logger) *Fake {
	if logger == nil {
		logger = slog.Default()
	}
	return &Fake{logger: logger, status: Status{Provider: string(ProviderFake), UpdatedAt: time.Now().UTC()}}
}

// Start implementa Messenger.
func (f *Fake) Start(_ context.Context, handler func(context.Context, Inbound)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handler = handler
	f.started = true
	f.status.Connected = true
	f.status.LoggedIn = true
	f.status.UpdatedAt = time.Now().UTC()
	return nil
}

// SendText implementa Messenger.
func (f *Fake) SendText(_ context.Context, to, text string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.started {
		return "", ErrNotConnected
	}
	id := "fake-" + randomHex(8)
	f.sent = append(f.sent, Sent{To: to, Text: text, ID: id, At: time.Now().UTC()})
	f.logger.Info("mensagem fake enviada", "to", to, "chars", len(text), "id", id)
	if len(f.sent) > 500 {
		f.sent = f.sent[len(f.sent)-500:]
	}
	return id, nil
}

// Status implementa Messenger.
func (f *Fake) Status() Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

// QR implementa Messenger.
func (f *Fake) QR() QRState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.qr
}

// Logout implementa Messenger.
func (f *Fake) Logout(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status.LoggedIn = false
	f.status.Connected = false
	f.status.UpdatedAt = time.Now().UTC()
	return nil
}

// Close implementa Messenger.
func (f *Fake) Close() error { return nil }

// Inject entrega uma mensagem ao handler, simulando o WhatsApp.
func (f *Fake) Inject(ctx context.Context, in Inbound) error {
	f.mu.Lock()
	h := f.handler
	f.mu.Unlock()
	if h == nil {
		return ErrNotConnected
	}
	if in.ID == "" {
		in.ID = "fake-in-" + randomHex(8)
	}
	if in.Timestamp.IsZero() {
		in.Timestamp = time.Now().UTC()
	}
	h(ctx, in)
	return nil
}

// SentMessages devolve uma cópia dos envios registrados.
func (f *Fake) SentMessages() []Sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Sent, len(f.sent))
	copy(out, f.sent)
	return out
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
