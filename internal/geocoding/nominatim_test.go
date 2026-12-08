package geocoding

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestNominatimGeocodeAndCache(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/search" {
			t.Errorf("path = %q, want /search", r.URL.Path)
		}
		if r.URL.Query().Get("q") != "Rua das Flores, 123, São Paulo" {
			t.Errorf("query = %q", r.URL.Query().Get("q"))
		}
		if r.URL.Query().Get("countrycodes") != "br" || r.URL.Query().Get("addressdetails") != "1" {
			t.Errorf("missing Brazilian address lookup parameters: %s", r.URL.RawQuery)
		}
		if r.Header.Get("User-Agent") != nominatimUserAgent {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		if r.Header.Get("Accept-Language") != "pt-BR" {
			t.Errorf("Accept-Language = %q", r.Header.Get("Accept-Language"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `[{"lat":"-23.55","lon":"-46.63","address":{"suburb":"Centro"}}]`)
	}))
	defer server.Close()

	geocoder := NewNominatim(server.URL)
	result, found, err := geocoder.Geocode(context.Background(), "  Rua das Flores, 123, São Paulo ")
	if err != nil {
		t.Fatalf("Geocode: %v", err)
	}
	if !found || result.Latitude != -23.55 || result.Longitude != -46.63 || result.Address["suburb"] != "Centro" {
		t.Fatalf("unexpected result: found=%v result=%+v", found, result)
	}
	result.Address["suburb"] = "alterado"
	cached, found, err := geocoder.Geocode(context.Background(), "Rua das Flores, 123, São Paulo")
	if err != nil {
		t.Fatalf("cached Geocode: %v", err)
	}
	if !found || cached.Address["suburb"] != "Centro" {
		t.Fatalf("cache returned mutable result: %+v", cached)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1 (cached result)", got)
	}
}

func TestNominatimRejectsInvalidCoordinates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `[{"lat":"91","lon":"-46","address":{}}]`)
	}))
	defer server.Close()

	_, _, err := NewNominatim(server.URL).Geocode(context.Background(), "endereço teste")
	if err == nil {
		t.Fatal("expected invalid latitude error")
	}
}
