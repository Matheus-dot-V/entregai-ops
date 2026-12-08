// Package queue implementa uma fila em memória com prioridade por tier,
// deduplicação por chave e desligamento gracioso.
package queue

import (
	"container/heap"
	"context"
	"sync"
	"time"
)

// Job é uma unidade de trabalho. Key identifica a conversa e evita duplicação
// enquanto um job está aguardando.
type Job struct {
	Key      string
	Priority int
	Run      func(context.Context)
	Enqueued time.Time
	seq      uint64
}

type jobHeap []*Job

func (h jobHeap) Len() int { return len(h) }
func (h jobHeap) Less(i, j int) bool {
	if h[i].Priority != h[j].Priority {
		return h[i].Priority < h[j].Priority
	}
	return h[i].seq < h[j].seq
}
func (h jobHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *jobHeap) Push(x any)   { *h = append(*h, x.(*Job)) }
func (h *jobHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	old[n-1] = nil
	*h = old[:n-1]
	return item
}

// Queue executa jobs em workers concorrentes.
type Queue struct {
	mu       sync.Mutex
	cond     *sync.Cond
	jobs     jobHeap
	waiting  map[string]bool
	closed   bool
	capacity int
	seq      uint64
	wg       sync.WaitGroup
}

// New cria a fila e inicia workers. capacity não bloqueia a enfileiração: é
// usada apenas para descartar excesso e proteger a memória.
func New(workers, capacity int) *Queue {
	if workers < 1 {
		workers = 1
	}
	if capacity < 1 {
		capacity = 100
	}
	q := &Queue{waiting: map[string]bool{}, capacity: capacity}
	q.cond = sync.NewCond(&q.mu)
	for i := 0; i < workers; i++ {
		q.wg.Add(1)
		go q.worker()
	}
	return q
}

// Enqueue adiciona um job. Devolve false se a chave já está na fila ou se a
// fila foi encerrada.
func (q *Queue) Enqueue(j Job) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false
	}
	if j.Key != "" && q.waiting[j.Key] {
		return false
	}
	if j.Run == nil {
		return false
	}
	if len(q.jobs) >= q.capacity {
		return false
	}
	if j.Priority < 0 {
		j.Priority = 0
	}
	j.Enqueued = time.Now().UTC()
	q.seq++
	j.seq = q.seq
	if j.Key != "" {
		q.waiting[j.Key] = true
	}
	heap.Push(&q.jobs, &j)
	q.cond.Signal()
	return true
}

// Len devolve o número de jobs aguardando.
func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.jobs)
}

func (q *Queue) worker() {
	defer q.wg.Done()
	for {
		q.mu.Lock()
		for len(q.jobs) == 0 && !q.closed {
			q.cond.Wait()
		}
		if len(q.jobs) == 0 && q.closed {
			q.mu.Unlock()
			return
		}
		job := heap.Pop(&q.jobs).(*Job)
		if job.Key != "" {
			delete(q.waiting, job.Key)
		}
		q.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		func() {
			defer func() {
				_ = recover()
			}()
			job.Run(ctx)
		}()
		cancel()
	}
}

// Close para de aceitar jobs, drena os pendentes e espera os workers. Se o
// contexto expirar, devolve o erro do contexto.
func (q *Queue) Close(ctx context.Context) error {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
	} else {
		q.closed = true
		q.cond.Broadcast()
		q.mu.Unlock()
	}
	done := make(chan struct{})
	go func() {
		q.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
