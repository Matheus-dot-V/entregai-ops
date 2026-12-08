// Package notify define os eventos em tempo real publicados pela aplicação e
// consumidos pela Admin API via SSE.
package notify

import "time"

// Event é um evento de domínio entregue aos clientes conectados.
type Event struct {
	ID   uint64    `json:"id"`
	Type string    `json:"type"`
	At   time.Time `json:"at"`
	Data any       `json:"data,omitempty"`
}

// Publisher recebe eventos. Implementações não podem bloquear o chamador.
type Publisher interface {
	Publish(Event)
}

// Nop descarta eventos (usado em testes e quando SSE está desligado).
type Nop struct{}

// Publish implementa Publisher.
func (Nop) Publish(Event) {}
