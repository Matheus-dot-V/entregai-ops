package adminapi

import (
	"sync"
	"time"

	"deliverybot/internal/notify"
)

const hubBuffer = 256

// Hub distribui eventos para clientes SSE e guarda um pequeno histórico para
// reconexão com Last-Event-ID.
type Hub struct {
	mu     sync.Mutex
	nextID uint64
	ring   []notify.Event
	subs   map[uint64]chan notify.Event
	subSeq uint64
	closed bool
}

// NewHub cria um hub vazio.
func NewHub() *Hub {
	return &Hub{subs: map[uint64]chan notify.Event{}}
}

// Publish implementa notify.Publisher. Nunca bloqueia o chamador.
func (h *Hub) Publish(ev notify.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	if ev.ID == 0 {
		h.nextID++
		ev.ID = h.nextID
	} else if ev.ID > h.nextID {
		h.nextID = ev.ID
	}
	if ev.At.IsZero() {
		ev.At = time.Now().UTC()
	}
	h.ring = append(h.ring, ev)
	if len(h.ring) > 512 {
		h.ring = append([]notify.Event(nil), h.ring[len(h.ring)-512:]...)
	}
	for id, ch := range h.subs {
		select {
		case ch <- ev:
		default:
			// Cliente lento: descarta o evento. Ele pode ressincronizar via
			// REST e reconectar com Last-Event-ID.
			_ = id
		}
	}
}

// Subscribe registra um cliente. lastID permite reenviar eventos perdidos.
func (h *Hub) Subscribe(lastID uint64) (<-chan notify.Event, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ch := make(chan notify.Event, hubBuffer)
	id := h.subSeq + 1
	h.subSeq = id
	if h.closed {
		close(ch)
		return ch, func() {}
	}
	for _, ev := range h.ring {
		if ev.ID <= lastID {
			continue
		}
		select {
		case ch <- ev:
		default:
			// Histórico maior que o buffer: envia os mais recentes.
			select {
			case <-ch:
			default:
			}
			ch <- ev
		}
	}
	h.subs[id] = ch
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if current, ok := h.subs[id]; ok {
				delete(h.subs, id)
				close(current)
			}
		})
	}
	return ch, cancel
}

// Close encerra todas as assinaturas.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for id, ch := range h.subs {
		delete(h.subs, id)
		close(ch)
	}
}
