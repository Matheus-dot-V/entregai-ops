// Package debounce agrupa mensagens consecutivas da mesma conversa antes de
// acionar o processamento, com um teto máximo de espera.
package debounce

import (
	"sync"
	"time"
)

type entry struct {
	timer *time.Timer
	first time.Time
	last  time.Time
	fn    func()
}

// Scheduler agenda callbacks por chave.
type Scheduler struct {
	mu      sync.Mutex
	window  time.Duration
	maxWait time.Duration
	entries map[string]*entry
	stopped bool
}

// New cria um scheduler. window é a espera após a última mensagem e maxWait é
// o tempo máximo desde a primeira mensagem não respondida.
func New(window, maxWait time.Duration) *Scheduler {
	if window <= 0 {
		window = time.Second
	}
	if maxWait < window {
		maxWait = window
	}
	return &Scheduler{window: window, maxWait: maxWait, entries: map[string]*entry{}}
}

// Trigger agenda ou reagenda a chave. Devolve true quando a chave ainda não
// tinha um callback pendente.
func (s *Scheduler) Trigger(key string, fn func()) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || key == "" || fn == nil {
		return false
	}
	now := time.Now()
	if e, ok := s.entries[key]; ok {
		e.last = now
		delay := s.window
		if remaining := s.maxWait - now.Sub(e.first); remaining < delay {
			delay = remaining
		}
		if delay < 10*time.Millisecond {
			delay = 10 * time.Millisecond
		}
		e.timer.Reset(delay)
		return false
	}
	e := &entry{first: now, last: now, fn: fn}
	e.timer = time.AfterFunc(s.window, func() { s.fire(key, e) })
	s.entries[key] = e
	return true
}

func (s *Scheduler) fire(key string, e *entry) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	current, ok := s.entries[key]
	if !ok || current != e {
		s.mu.Unlock()
		return
	}
	delete(s.entries, key)
	s.mu.Unlock()
	func() {
		// O callback é responsável por enfileirar o job. Ele nunca deve
		// derrubar o processo se entrar em pânico.
		defer func() { _ = recover() }()
		e.fn()
	}()
}

// Stop cancela timers pendentes.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	for key, e := range s.entries {
		e.timer.Stop()
		delete(s.entries, key)
	}
}
