package messenger

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	"deliverybot/internal/notify"
)

// WhatsMeowOptions configura o transporte WhatsApp Web (dispositivo pareado).
type WhatsMeowOptions struct {
	SessionDBPath string
	MaxMediaBytes int64
	Logger        *slog.Logger
	Publisher     notify.Publisher
}

// WhatsMeow implementa Messenger usando whatsmeow.
type WhatsMeow struct {
	opts WhatsMeowOptions

	mu         sync.Mutex
	container  *sqlstore.Container
	client     *whatsmeow.Client
	handler    func(context.Context, Inbound)
	ctx        context.Context
	connected  bool
	loggedIn   bool
	selfJID    string
	pushName   string
	lastError  string
	qr         QRState
	generation uint64
	mediaSlots chan struct{}
}

// NewWhatsMeow cria o transporte. Ele só abre o banco em Start.
func NewWhatsMeow(opts WhatsMeowOptions) *WhatsMeow {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.MaxMediaBytes <= 0 {
		opts.MaxMediaBytes = 10 << 20
	}
	if opts.Publisher == nil {
		opts.Publisher = notify.Nop{}
	}
	return &WhatsMeow{opts: opts, mediaSlots: make(chan struct{}, 2)}
}

// Start implementa Messenger.
func (w *WhatsMeow) Start(ctx context.Context, handler func(context.Context, Inbound)) error {
	w.mu.Lock()
	w.ctx = ctx
	w.handler = handler
	w.mu.Unlock()
	return w.boot(ctx, true)
}

func (w *WhatsMeow) boot(ctx context.Context, requestQR bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.container == nil {
		dsn, err := sessionDSN(w.opts.SessionDBPath)
		if err != nil {
			return err
		}
		db, err := sql.Open("sqlite", dsn)
		if err != nil {
			return fmt.Errorf("whatsapp: abrir sessão: %w", err)
		}
		db.SetMaxOpenConns(1)
		container := sqlstore.NewWithDB(db, "sqlite3", waLog.Noop)
		if err := container.Upgrade(ctx); err != nil {
			_ = container.Close()
			return fmt.Errorf("whatsapp: preparar sessão: %w", err)
		}
		w.container = container
	}
	if w.client != nil {
		w.client.Disconnect()
		w.client = nil
	}
	device, err := w.container.GetFirstDevice(ctx)
	if err != nil {
		return fmt.Errorf("whatsapp: ler dispositivo: %w", err)
	}
	w.client = whatsmeow.NewClient(device, waLog.Noop)
	w.generation++
	gen := w.generation
	w.client.AddEventHandler(func(evt any) { w.handleEvent(ctx, gen, evt) })

	// O canal de QR precisa ser obtido antes de conectar quando ainda não há
	// dispositivo pareado.
	if requestQR && device.ID == nil {
		qrChan, err := w.client.GetQRChannel(ctx)
		if err != nil {
			return fmt.Errorf("whatsapp: iniciar QR: %w", err)
		}
		go w.readQR(ctx, gen, qrChan)
	}
	if err := w.client.Connect(); err != nil {
		w.lastError = err.Error()
		w.publishStatusLocked()
		return fmt.Errorf("whatsapp: conectar: %w", err)
	}
	w.connected = w.client.IsConnected()
	w.loggedIn = w.client.IsLoggedIn()
	if device.ID != nil {
		w.selfJID = device.ID.String()
	}
	w.pushName = device.PushName
	w.publishStatusLocked()
	return nil
}

func (w *WhatsMeow) readQR(ctx context.Context, gen uint64, ch <-chan whatsmeow.QRChannelItem) {
	for item := range ch {
		w.mu.Lock()
		if gen != w.generation {
			w.mu.Unlock()
			return
		}
		switch item.Event {
		case whatsmeow.QRChannelEventCode:
			png, err := qrcode.Encode(item.Code, qrcode.Medium, 256)
			dataURL := ""
			if err == nil {
				dataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
			}
			w.qr = QRState{Available: true, Code: item.Code, DataURL: dataURL, ExpiresAt: time.Now().UTC().Add(item.Timeout)}
			w.lastError = ""
			w.mu.Unlock()
			w.opts.Publisher.Publish(notify.Event{Type: "whatsapp.qr", At: time.Now().UTC(), Data: w.QR()})
		case whatsmeow.QRChannelSuccess.Event:
			w.qr = QRState{}
			w.connected = true
			w.loggedIn = true
			w.mu.Unlock()
			w.publishStatus()
		case whatsmeow.QRChannelTimeout.Event:
			w.qr = QRState{}
			w.lastError = "tempo para leitura do QR esgotado"
			w.mu.Unlock()
			w.publishStatus()
		case "error":
			w.qr = QRState{}
			if item.Error != nil {
				w.lastError = item.Error.Error()
			}
			w.mu.Unlock()
			w.publishStatus()
			return
		default:
			w.mu.Unlock()
		}
	}
}

func (w *WhatsMeow) handleEvent(ctx context.Context, gen uint64, evt any) {
	w.mu.Lock()
	if gen != w.generation {
		w.mu.Unlock()
		return
	}
	handler := w.handler
	w.mu.Unlock()

	switch v := evt.(type) {
	case *events.Connected:
		w.mu.Lock()
		w.connected = true
		w.loggedIn = w.client != nil && w.client.IsLoggedIn()
		if w.client != nil && w.client.Store != nil && w.client.Store.ID != nil {
			w.selfJID = w.client.Store.ID.String()
		}
		w.mu.Unlock()
		w.publishStatus()
	case *events.Disconnected:
		w.mu.Lock()
		w.connected = false
		w.qr = QRState{}
		w.mu.Unlock()
		w.publishStatus()
	case *events.LoggedOut:
		w.mu.Lock()
		w.connected = false
		w.loggedIn = false
		w.selfJID = ""
		w.qr = QRState{}
		w.mu.Unlock()
		w.publishStatus()
	case *events.Message:
		if handler == nil || v.Info.IsFromMe || v.Info.IsGroup {
			return
		}
		if v.Info.Chat.IsBroadcastList() {
			return
		}
		if v.Info.Chat.Server != types.DefaultUserServer && v.Info.Chat.Server != types.HiddenUserServer {
			return
		}
		in := inboundFromEvent(v)
		if in.Media != nil {
			if in.Media.Size > w.opts.MaxMediaBytes {
				in.Media = nil
				in.Text = strings.TrimSpace(in.Text + "\n[arquivo grande demais]")
			} else {
				go w.downloadMedia(ctx, gen, handler, in, v)
				return
			}
		}
		if strings.TrimSpace(in.Text) == "" && in.Media == nil && in.Location == nil {
			return
		}
		go handler(ctx, in)
	}
}

func inboundFromEvent(v *events.Message) Inbound {
	text := v.Message.GetConversation()
	if text == "" {
		if ext := v.Message.GetExtendedTextMessage(); ext != nil {
			text = ext.GetText()
		}
	}
	sender := v.Info.Sender
	if sender.Server == types.HiddenUserServer && !v.Info.SenderAlt.IsEmpty() {
		sender = v.Info.SenderAlt
	}
	in := Inbound{
		ID:        string(v.Info.ID),
		ChatJID:   v.Info.Chat.String(),
		SenderJID: sender.String(),
		PushName:  v.Info.PushName,
		Text:      text,
		Timestamp: v.Info.Timestamp,
	}
	if img := v.Message.GetImageMessage(); img != nil {
		if text == "" {
			text = img.GetCaption()
			in.Text = text
		}
		in.Media = &Media{Kind: "image", MIME: img.GetMimetype(), Size: int64(img.GetFileLength())}
	}
	if doc := v.Message.GetDocumentMessage(); doc != nil {
		if text == "" {
			text = doc.GetCaption()
			in.Text = text
		}
		in.Media = &Media{Kind: "document", MIME: doc.GetMimetype(), FileName: doc.GetFileName(), Size: int64(doc.GetFileLength())}
	}
	if loc := v.Message.GetLocationMessage(); loc != nil {
		in.Location = &Location{
			Latitude:  loc.GetDegreesLatitude(),
			Longitude: loc.GetDegreesLongitude(),
			Name:      loc.GetName(),
			Address:   loc.GetAddress(),
		}
	}
	if in.Timestamp.IsZero() {
		in.Timestamp = time.Now().UTC()
	}
	return in
}

func (w *WhatsMeow) downloadMedia(ctx context.Context, gen uint64, handler func(context.Context, Inbound), in Inbound, evt *events.Message) {
	w.mediaSlots <- struct{}{}
	defer func() { <-w.mediaSlots }()
	w.mu.Lock()
	if gen != w.generation || w.client == nil {
		w.mu.Unlock()
		return
	}
	client := w.client
	w.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	data, err := client.DownloadAny(ctx, evt.Message)
	if err != nil {
		w.opts.Logger.Warn("falha ao baixar mídia do WhatsApp", "err", err)
		in.Media = nil
		in.Text = strings.TrimSpace(in.Text + "\n[falha ao baixar o arquivo]")
		handler(ctx, in)
		return
	}
	if int64(len(data)) > w.opts.MaxMediaBytes {
		in.Media = nil
		in.Text = strings.TrimSpace(in.Text + "\n[arquivo grande demais]")
		handler(ctx, in)
		return
	}
	if in.Media == nil {
		in.Media = &Media{}
	}
	in.Media.Data = data
	in.Media.Size = int64(len(data))
	if in.Media.MIME == "" {
		in.Media.MIME = http.DetectContentType(data)
	}
	handler(ctx, in)
}

// SendText implementa Messenger.
func (w *WhatsMeow) SendText(ctx context.Context, to, text string) (string, error) {
	w.mu.Lock()
	client := w.client
	connected := w.connected
	w.mu.Unlock()
	if client == nil || !connected {
		return "", ErrNotConnected
	}
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", fmt.Errorf("whatsapp: JID inválido: %w", err)
	}
	resp, err := client.SendMessage(ctx, jid, &waE2E.Message{Conversation: proto.String(text)})
	if err != nil {
		return "", fmt.Errorf("whatsapp: enviar mensagem: %w", err)
	}
	return string(resp.ID), nil
}

// Status implementa Messenger.
func (w *WhatsMeow) Status() Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	return Status{
		Provider:  string(ProviderWhatsMeow),
		Connected: w.connected,
		LoggedIn:  w.loggedIn,
		SelfJID:   w.selfJID,
		PushName:  w.pushName,
		HasQR:     w.qr.Available,
		UpdatedAt: time.Now().UTC(),
		LastError: w.lastError,
	}
}

// QR implementa Messenger.
func (w *WhatsMeow) QR() QRState {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.qr.Available || time.Now().After(w.qr.ExpiresAt) {
		return QRState{}
	}
	return w.qr
}

// Logout desvincula o aparelho e apaga a sessão local.
func (w *WhatsMeow) Logout(ctx context.Context) error {
	w.mu.Lock()
	client := w.client
	container := w.container
	var id *types.JID
	if client != nil && client.Store != nil {
		id = client.Store.ID
	}
	w.mu.Unlock()
	if client != nil {
		_ = client.Logout(ctx)
		client.Disconnect()
	}
	if container != nil && id != nil {
		if device, err := container.GetDevice(ctx, *id); err == nil && device != nil {
			_ = container.DeleteDevice(ctx, device)
		}
	}
	w.mu.Lock()
	w.connected = false
	w.loggedIn = false
	w.selfJID = ""
	w.qr = QRState{}
	w.client = nil
	w.mu.Unlock()
	w.publishStatus()
	return nil
}

// Reconnect refaz a conexão e reinicia o fluxo de QR se necessário.
func (w *WhatsMeow) Reconnect(ctx context.Context) error {
	w.mu.Lock()
	w.connected = false
	w.loggedIn = false
	w.qr = QRState{}
	w.mu.Unlock()
	return w.boot(ctx, true)
}

// Close implementa Messenger.
func (w *WhatsMeow) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.client != nil {
		w.client.Disconnect()
		w.client = nil
	}
	if w.container != nil {
		err := w.container.Close()
		w.container = nil
		return err
	}
	return nil
}

func (w *WhatsMeow) publishStatus() {
	w.opts.Publisher.Publish(notify.Event{Type: "whatsapp.status", At: time.Now().UTC(), Data: w.Status()})
}

func (w *WhatsMeow) publishStatusLocked() {
	w.opts.Publisher.Publish(notify.Event{Type: "whatsapp.status", At: time.Now().UTC(), Data: Status{
		Provider:  string(ProviderWhatsMeow),
		Connected: w.connected,
		LoggedIn:  w.loggedIn,
		SelfJID:   w.selfJID,
		PushName:  w.pushName,
		HasQR:     w.qr.Available,
		UpdatedAt: time.Now().UTC(),
		LastError: w.lastError,
	}})
}

func sessionDSN(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("whatsapp: caminho da sessão vazio")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	slash := filepath.ToSlash(abs)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	return "file:" + slash + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)", nil
}
