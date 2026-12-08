package llm

import (
	"context"
	"errors"
	"sync"
)

// Switch encaminha chamadas para o provedor ativo e permite trocá-lo sem
// reiniciar o bot.
type Switch struct {
	mu       sync.RWMutex
	provider Provider
}

func NewSwitch(provider Provider) (*Switch, error) {
	if provider == nil {
		return nil, errors.New("llm: provedor obrigatório")
	}
	return &Switch{provider: provider}, nil
}

func (s *Switch) Replace(provider Provider) error {
	if provider == nil {
		return errors.New("llm: provedor obrigatório")
	}
	s.mu.Lock()
	s.provider = provider
	s.mu.Unlock()
	return nil
}

func (s *Switch) current() Provider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.provider
}

func (s *Switch) Name() string {
	return s.current().Name()
}

func (s *Switch) Model() string {
	return s.current().Model()
}

func (s *Switch) Chat(ctx context.Context, req Request) (Response, error) {
	return s.current().Chat(ctx, req)
}
