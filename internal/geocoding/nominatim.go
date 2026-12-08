package geocoding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultNominatimURL = "https://nominatim.openstreetmap.org"
	nominatimUserAgent  = "EntregaOps/1.0"
	requestInterval     = time.Second
	cacheTTL            = 30 * 24 * time.Hour
	maxCacheEntries     = 2048
	maxResponseBytes    = 1 << 20
)

type Geocoder interface {
	Geocode(context.Context, string) (Result, bool, error)
}

type Result struct {
	Latitude  float64
	Longitude float64
	Address   map[string]string
}

type Nominatim struct {
	baseURL string
	client  *http.Client

	mu          sync.Mutex
	nextRequest time.Time
	cache       map[string]cacheEntry
}

type cacheEntry struct {
	result    Result
	found     bool
	expiresAt time.Time
}

type nominatimResult struct {
	Latitude  string            `json:"lat"`
	Longitude string            `json:"lon"`
	Address   map[string]string `json:"address"`
}

func NewNominatim(baseURL string) *Nominatim {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultNominatimURL
	}
	return &Nominatim{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: 5 * time.Second},
		cache:   make(map[string]cacheEntry),
	}
}

func (n *Nominatim) Geocode(ctx context.Context, address string) (Result, bool, error) {
	query := strings.Join(strings.Fields(address), " ")
	if query == "" {
		return Result{}, false, errors.New("geocoding: endereço vazio")
	}
	if len([]rune(query)) > 300 {
		return Result{}, false, errors.New("geocoding: endereço excede 300 caracteres")
	}
	key := strings.ToLower(query)
	now := time.Now()

	n.mu.Lock()
	if entry, ok := n.cache[key]; ok && now.Before(entry.expiresAt) {
		n.mu.Unlock()
		return cloneResult(entry.result), entry.found, nil
	}
	start := now
	if n.nextRequest.After(start) {
		start = n.nextRequest
	}
	wait := time.Until(start)
	n.nextRequest = start.Add(requestInterval)
	n.mu.Unlock()

	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return Result{}, false, ctx.Err()
		case <-timer.C:
		}
	}

	result, found, err := n.request(ctx, query)
	if err != nil {
		return Result{}, false, err
	}

	ttl := cacheTTL
	if !found {
		ttl = time.Hour
	}
	n.mu.Lock()
	n.trimCacheLocked(time.Now())
	n.cache[key] = cacheEntry{result: cloneResult(result), found: found, expiresAt: time.Now().Add(ttl)}
	n.mu.Unlock()
	return result, found, nil
}

func (n *Nominatim) request(ctx context.Context, query string) (Result, bool, error) {
	endpoint, err := url.Parse(n.baseURL + "/search")
	if err != nil {
		return Result{}, false, fmt.Errorf("geocoding: URL inválida: %w", err)
	}
	params := endpoint.Query()
	params.Set("q", query)
	params.Set("format", "jsonv2")
	params.Set("addressdetails", "1")
	params.Set("limit", "1")
	params.Set("countrycodes", "br")
	endpoint.RawQuery = params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return Result{}, false, fmt.Errorf("geocoding: criar requisição: %w", err)
	}
	req.Header.Set("User-Agent", nominatimUserAgent)
	req.Header.Set("Accept-Language", "pt-BR")
	resp, err := n.client.Do(req)
	if err != nil {
		return Result{}, false, fmt.Errorf("geocoding: consultar Nominatim: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Result{}, false, fmt.Errorf("geocoding: Nominatim respondeu HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return Result{}, false, fmt.Errorf("geocoding: ler resposta do Nominatim: %w", err)
	}
	if len(body) > maxResponseBytes {
		return Result{}, false, errors.New("geocoding: resposta do Nominatim excedeu o limite")
	}
	var results []nominatimResult
	if err := json.Unmarshal(body, &results); err != nil {
		return Result{}, false, fmt.Errorf("geocoding: resposta inválida do Nominatim: %w", err)
	}
	if len(results) == 0 {
		return Result{}, false, nil
	}

	lat, err := strconv.ParseFloat(results[0].Latitude, 64)
	if err != nil || math.IsNaN(lat) || math.IsInf(lat, 0) || lat < -90 || lat > 90 {
		return Result{}, false, errors.New("geocoding: latitude inválida na resposta do Nominatim")
	}
	lng, err := strconv.ParseFloat(results[0].Longitude, 64)
	if err != nil || math.IsNaN(lng) || math.IsInf(lng, 0) || lng < -180 || lng > 180 {
		return Result{}, false, errors.New("geocoding: longitude inválida na resposta do Nominatim")
	}
	return Result{Latitude: lat, Longitude: lng, Address: results[0].Address}, true, nil
}

func (n *Nominatim) trimCacheLocked(now time.Time) {
	for key, entry := range n.cache {
		if !now.Before(entry.expiresAt) {
			delete(n.cache, key)
		}
	}
	if len(n.cache) < maxCacheEntries {
		return
	}
	var oldestKey string
	var oldest time.Time
	for key, entry := range n.cache {
		if oldestKey == "" || entry.expiresAt.Before(oldest) {
			oldestKey, oldest = key, entry.expiresAt
		}
	}
	delete(n.cache, oldestKey)
}

func cloneResult(result Result) Result {
	if result.Address == nil {
		return result
	}
	address := make(map[string]string, len(result.Address))
	for key, value := range result.Address {
		address[key] = value
	}
	result.Address = address
	return result
}
