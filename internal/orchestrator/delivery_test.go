package orchestrator

import (
	"context"
	"strings"
	"testing"
	"time"

	"deliverybot/internal/config"
	"deliverybot/internal/domain"
	"deliverybot/internal/geocoding"
	"deliverybot/internal/store"
)

type fixedGeocoder struct {
	result geocoding.Result
	found  bool
	err    error
	calls  int
	query  string
}

func (g *fixedGeocoder) Geocode(_ context.Context, address string) (geocoding.Result, bool, error) {
	g.calls++
	g.query = address
	return g.result, g.found, g.err
}

func TestLocationAddressParsingAndPolygonBlocking(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/bot.db", store.Options{BusyTimeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	now := time.Date(2026, 12, 5, 19, 0, 0, 0, time.UTC)
	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}

	if _, err := st.CreateDeliveryArea(ctx, store.DeliveryAreaInput{
		Name: "Centro", CEPPrefixes: "01000", FeeCents: 500,
		ETAMinMinutes: 20, ETAMaxMinutes: 40, MinOrderCents: 0, Active: true,
	}, now); err != nil {
		t.Fatalf("CreateDeliveryArea: %v", err)
	}
	if _, err := st.CreateDeliveryBand(ctx, store.DeliveryBandInput{
		Name: "Raio 3 km", MaxDistanceM: 3000, FeeCents: 590,
		ETAMinMinutes: 20, ETAMaxMinutes: 35, Active: true,
	}, now); err != nil {
		t.Fatalf("CreateDeliveryBand: %v", err)
	}
	if _, err := st.CreateDeliveryPolygon(ctx, store.DeliveryPolygonInput{
		Name: "Área alagada", Kind: "block", Active: true,
		Points: []domain.DeliveryPoint{
			{XM: 500, YM: 500}, {XM: 1500, YM: 500},
			{XM: 1500, YM: 1500}, {XM: 500, YM: 1500},
		},
	}, now); err != nil {
		t.Fatalf("CreateDeliveryPolygon: %v", err)
	}
	// Loja em (-23.55052, -46.633308).
	if _, err := st.UpdateDeliveryConfig(ctx, true, -23.55052, -46.633308, now); err != nil {
		t.Fatalf("UpdateDeliveryConfig: %v", err)
	}

	cust, err := st.GetOrCreateCustomer(ctx, "5511999990000@s.whatsapp.net", "5511999990000", "Cliente Teste", now)
	if err != nil {
		t.Fatalf("GetOrCreateCustomer: %v", err)
	}

	geocoder := &fixedGeocoder{}
	svc := New(Options{
		Config:   config.Config{Location: time.UTC},
		Store:    st,
		Geocoder: geocoder,
	})

	// 1. Ponto dentro do polígono bloqueado (~1000m, ~1000m), mesmo citando "Centro", deve ser bloqueado.
	blockedRaw := "[loc:-23.541470,-46.623500] Centro, 01000-100"
	if !isAddressMessage("centro 01000 100", blockedRaw) {
		t.Fatal("isAddressMessage deveria reconhecer localização com coordenadas")
	}
	rawAddr, cep := parseAddressText(blockedRaw)
	area, _, rejectMsg, _, err := svc.resolveAddressForBot(ctx, cust.ID, blockedRaw, rawAddr, cep, settings, now)
	if err != nil {
		t.Fatalf("resolveAddressForBot bloqueado: %v", err)
	}
	if area != nil || !strings.Contains(rejectMsg, "Área alagada") {
		t.Fatalf("esperava bloqueio pelo polígono, obteve area=%v msg=%q", area, rejectMsg)
	}

	// 2. Ponto fora do raio máximo (> 3 km) também é barrado.
	farRaw := "[loc:-23.500000,-46.633308] Centro"
	rawAddr, cep = parseAddressText(farRaw)
	area, _, rejectMsg, _, err = svc.resolveAddressForBot(ctx, cust.ID, farRaw, rawAddr, cep, settings, now)
	if err != nil {
		t.Fatalf("resolveAddressForBot fora do raio: %v", err)
	}
	if area != nil || !strings.Contains(rejectMsg, "fora da nossa área") {
		t.Fatalf("esperava rejeição fora do raio, obteve area=%v msg=%q", area, rejectMsg)
	}

	// Localização sem bairro/CEP ainda calcula o preço pelas faixas de distância.
	gpsOnly := "[loc:-23.550520,-46.633308]"
	area, view, rejectMsg, geocoded, err := svc.resolveAddressForBot(ctx, cust.ID, gpsOnly, "", "", settings, now)
	if err != nil {
		t.Fatalf("resolveAddressForBot localização: %v", err)
	}
	if area != nil || view == nil || geocoded || rejectMsg != "" || view.DeliveryFeeCents != 590 ||
		view.Cart.DeliveryQuote == nil || view.AreaName != "Raio 3 km" {
		t.Fatalf("esperava cotação de distância no carrinho sem bairro/CEP, area=%v view=%v geocoded=%v msg=%q", area, view, geocoded, rejectMsg)
	}

	// 3. Ponto válido dentro do raio (origem) + área cadastrada salva o endereço no carrinho.
	okRaw := "[loc:-23.550520,-46.633308] Rua Direita 10, Centro, 01000-100"
	rawAddr, cep = parseAddressText(okRaw)
	area, view, rejectMsg, geocoded, err = svc.resolveAddressForBot(ctx, cust.ID, okRaw, rawAddr, cep, settings, now)
	if err != nil {
		t.Fatalf("resolveAddressForBot válido: %v", err)
	}
	if rejectMsg != "" || area == nil || view == nil || view.AreaName != "Centro" {
		t.Fatalf("esperava área salva Centro, obteve area=%v view=%v msg=%q", area, view, rejectMsg)
	}
	if geocoded || geocoder.calls != 0 {
		t.Fatal("endereço já atendido por CEP não deveria ser enviado ao geocodificador")
	}
}

func TestTypedAddressGeocodingUsesNeighborhoodAndDistanceQuote(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/bot.db", store.Options{BusyTimeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	now := time.Date(2026, 12, 5, 19, 0, 0, 0, time.UTC)
	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if _, err := st.CreateDeliveryArea(ctx, store.DeliveryAreaInput{
		Name: "Jardim Central", CEPPrefixes: "04500", FeeCents: 750,
		ETAMinMinutes: 25, ETAMaxMinutes: 40, Active: true,
	}, now); err != nil {
		t.Fatalf("CreateDeliveryArea: %v", err)
	}
	if _, err := st.CreateDeliveryBand(ctx, store.DeliveryBandInput{
		Name: "Raio 3 km", MaxDistanceM: 3000, FeeCents: 590,
		ETAMinMinutes: 20, ETAMaxMinutes: 35, Active: true,
	}, now); err != nil {
		t.Fatalf("CreateDeliveryBand: %v", err)
	}
	if _, err := st.UpdateDeliveryConfig(ctx, false, -23.55052, -46.633308, now); err != nil {
		t.Fatalf("UpdateDeliveryConfig: %v", err)
	}
	cust, err := st.GetOrCreateCustomer(ctx, "5511999990000@s.whatsapp.net", "5511999990000", "Cliente Teste", now)
	if err != nil {
		t.Fatalf("GetOrCreateCustomer: %v", err)
	}
	geocoder := &fixedGeocoder{
		found: true,
		result: geocoding.Result{
			Latitude: -23.55052, Longitude: -46.6283,
			Address: map[string]string{"suburb": "Jardim Central", "postcode": "04500-100"},
		},
	}
	svc := New(Options{
		Config:   config.Config{Location: time.UTC},
		Store:    st,
		Geocoder: geocoder,
	})
	address := "Rua das Flores, 123"
	area, view, rejectMsg, geocoded, err := svc.resolveAddressForBot(ctx, cust.ID, address, address, "", settings, now)
	if err != nil {
		t.Fatalf("resolveAddressForBot: %v", err)
	}
	if !geocoded || geocoder.calls != 1 || geocoder.query != address {
		t.Fatalf("esperava uma consulta Nominatim do endereço informado; geocoded=%v calls=%d query=%q", geocoded, geocoder.calls, geocoder.query)
	}
	if rejectMsg != "" || area != nil || view == nil || view.AreaName != "Raio 3 km" ||
		view.DeliveryFeeCents != 590 || view.Cart.DeliveryQuote == nil ||
		view.Cart.Address.Neighborhood != "Jardim Central" {
		t.Fatalf("esperava cotação por distância usando endereço geocodificado, area=%v view=%v msg=%q", area, view, rejectMsg)
	}
}
