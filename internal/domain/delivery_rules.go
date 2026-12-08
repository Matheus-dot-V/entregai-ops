package domain

import (
	"math"
	"time"
)

// Fontes de uma cotação de entrega.
const (
	DeliverySourceArea    = "area"
	DeliverySourceBand    = "band"
	DeliverySourcePolygon = "polygon"
)

// DeliveryPoint é um ponto do mapa esquemático em metros, relativo à loja.
type DeliveryPoint struct {
	XM int `json:"x_m"`
	YM int `json:"y_m"`
}

// LatLngToMeters projeta uma coordenada geográfica em metros relativos à loja,
// usando a mesma projeção equiretangular local do painel.
func LatLngToMeters(storeLat, storeLng, lat, lng float64) (int, int) {
	latRad := storeLat * math.Pi / 180
	xm := int(math.Round((lng - storeLng) * 111320 * math.Cos(latRad)))
	ym := int(math.Round((lat - storeLat) * 110540))
	return xm, ym
}

// DeliveryBand é uma faixa de distância (raio) com taxa e prazo próprios.
// A faixa aplicável é a de menor max_distance_m que ainda cobre a distância.
type DeliveryBand struct {
	ID             int64
	Name           string
	MaxDistanceM   int
	FeeCents       int64
	MinOrderCents  int64
	FreeAboveCents int64
	ETAMinMinutes  int
	ETAMaxMinutes  int
	Active         bool
	Position       int
	Version        int64
	CreatedAt      time.Time
	UpdatedAt      time.Time
	DeletedAt      time.Time
}

// DeliveryPolygon é uma região desenhada no mapa esquemático. kind "block"
// exclui a região; kind "special" aplica taxa/prazo próprios.
type DeliveryPolygon struct {
	ID             int64
	Name           string
	Kind           string
	Points         []DeliveryPoint
	FeeCents       int64
	MinOrderCents  int64
	FreeAboveCents int64
	ETAMinMinutes  int
	ETAMaxMinutes  int
	Active         bool
	Version        int64
	CreatedAt      time.Time
	UpdatedAt      time.Time
	DeletedAt      time.Time
}

// Contains informa se o ponto está dentro do polígono (ray casting).
func (p DeliveryPolygon) Contains(xm, ym int) bool {
	if len(p.Points) < 3 {
		return false
	}
	inside := false
	j := len(p.Points) - 1
	for i := range p.Points {
		xi, yi := p.Points[i].XM, p.Points[i].YM
		xj, yj := p.Points[j].XM, p.Points[j].YM
		if (yi > ym) != (yj > ym) {
			// Evita divisão por zero: yi != yj garante denominador não nulo.
			xCross := float64(xj-xi)*float64(ym-yi)/float64(yj-yi) + float64(xi)
			if float64(xm) < xCross {
				inside = !inside
			}
		}
		j = i
	}
	return inside
}

// AreaM2 devolve a área do polígono em metros quadrados (shoelace).
func (p DeliveryPolygon) AreaM2() float64 {
	if len(p.Points) < 3 {
		return 0
	}
	var sum float64
	j := len(p.Points) - 1
	for i := range p.Points {
		sum += float64(p.Points[j].XM)*float64(p.Points[i].YM) -
			float64(p.Points[i].XM)*float64(p.Points[j].YM)
		j = i
	}
	return math.Abs(sum) / 2
}

// DeliveryConfig é a configuração do simulador de entrega.
type DeliveryConfig struct {
	UseAreas  bool
	StoreLat  float64
	StoreLng  float64
	UpdatedAt time.Time
}

// DeliveryQuote é o resultado de uma simulação de frete. O servidor decide a
// regra; a IA nunca calcula taxa, prazo ou elegibilidade.
type DeliveryQuote struct {
	Available      bool
	Blocked        bool
	Source         string
	Reason         string
	DistanceM      int
	OrderCents     int64
	FeeCents       int64
	MinOrderCents  int64
	FreeAboveCents int64
	FreeDelivery   bool
	BelowMin       bool
	ETAMinMinutes  int
	ETAMaxMinutes  int
	Area           *DeliveryArea
	Band           *DeliveryBand
	Polygon        *DeliveryPolygon
}
