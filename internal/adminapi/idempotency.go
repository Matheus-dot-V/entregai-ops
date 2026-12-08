package adminapi

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

type idempotencyEntry struct {
	status      int
	header      http.Header
	body        []byte
	fingerprint [32]byte
	expires     time.Time
	created     time.Time
}

type idempotencyCache struct {
	mu    sync.Mutex
	items map[string]idempotencyEntry
	ttl   time.Duration
}

func newIdempotencyCache(ttl time.Duration) *idempotencyCache {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &idempotencyCache{items: map[string]idempotencyEntry{}, ttl: ttl}
}

func (c *idempotencyCache) get(key string, now time.Time) (idempotencyEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[key]
	if !ok {
		return idempotencyEntry{}, false
	}
	if !e.expires.After(now) {
		delete(c.items, key)
		return idempotencyEntry{}, false
	}
	return e, true
}

func (c *idempotencyCache) put(key string, e idempotencyEntry, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.items) > 2000 {
		for k, v := range c.items {
			if !v.expires.After(now) {
				delete(c.items, k)
			}
		}
		if len(c.items) > 2000 {
			var oldestKey string
			var oldest time.Time
			for k, v := range c.items {
				if oldestKey == "" || v.created.Before(oldest) {
					oldestKey, oldest = k, v.created
				}
			}
			delete(c.items, oldestKey)
		}
	}
	e.created = now
	e.expires = now.Add(c.ttl)
	c.items[key] = e
}

type captureResponse struct {
	header http.Header
	status int
	buf    bytes.Buffer
}

func newCaptureResponse() *captureResponse {
	return &captureResponse{header: http.Header{}}
}

func (c *captureResponse) Header() http.Header { return c.header }

func (c *captureResponse) WriteHeader(status int) {
	if c.status == 0 {
		c.status = status
	}
}

func (c *captureResponse) Write(p []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	return c.buf.Write(p)
}

func (s *Server) idempotent(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if rawKey == "" {
			next(w, r)
			return
		}
		if len(rawKey) < 8 || len(rawKey) > 128 || strings.ContainsAny(rawKey, " \t\r\n") {
			writeError(w, http.StatusBadRequest, "invalid_idempotency_key", "Idempotency-Key inválido (8 a 128 caracteres sem espaços)", nil)
			return
		}
		p := principalFrom(r)
		if p == nil || p.User == nil {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "autenticação necessária", nil)
			return
		}

		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(io.LimitReader(r.Body, maxJSONBody+1))
			_ = r.Body.Close()
			r.Body = io.NopCloser(bytes.NewReader(body))
			if len(body) > maxJSONBody {
				writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "corpo da requisição muito grande", nil)
				return
			}
		}
		fingerprint := sha256.Sum256(body)
		key := fmt.Sprintf("%d|%s|%s|%s|%s", p.User.ID, p.Session.TokenHash, r.Method, r.URL.Path, rawKey)
		now := time.Now().UTC()
		if cached, ok := s.idem.get(key, now); ok {
			if cached.fingerprint != fingerprint {
				writeError(w, http.StatusConflict, "idempotency_conflict", "a mesma Idempotency-Key foi usada com um corpo diferente", nil)
				return
			}
			for k, vals := range cached.header {
				if strings.EqualFold(k, "Set-Cookie") || strings.EqualFold(k, "Content-Length") {
					continue
				}
				for _, v := range vals {
					w.Header().Add(k, v)
				}
			}
			w.Header().Set("Idempotency-Replayed", "true")
			status := cached.status
			if status == 0 {
				status = http.StatusOK
			}
			w.WriteHeader(status)
			_, _ = w.Write(cached.body)
			return
		}

		rec := newCaptureResponse()
		next(rec, r)
		status := rec.status
		if status == 0 {
			status = http.StatusNoContent
		}
		for k, vals := range rec.header {
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(status)
		_, _ = w.Write(rec.buf.Bytes())
		if status >= 200 && status < 300 {
			cachedHeader := http.Header{}
			for k, vals := range rec.header {
				cachedHeader[k] = append([]string(nil), vals...)
			}
			s.idem.put(key, idempotencyEntry{
				status: status, header: cachedHeader, body: append([]byte(nil), rec.buf.Bytes()...),
				fingerprint: fingerprint,
			}, now)
		}
	}
}
