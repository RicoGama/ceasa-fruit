// Package routing localiza endereços e calcula a distância de carro entre
// dois pontos, pelo OpenRouteService (gratuito até um limite diário, que
// sobra: a distância de cada cliente é calculada uma vez e guardada).
//
// Chave em ROUTING_ORS_KEY (cadastro grátis em openrouteservice.org). Sem
// chave, o sistema funciona: quem vende digita a distância.
package routing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Point: latitude e longitude.
type Point struct{ Lat, Lng float64 }

// Erros que a tela explica.
var (
	ErrNotConfigured = errors.New("routing service not configured")
	ErrNotFound      = errors.New("address not found")
	ErrNoRoute       = errors.New("no route between the points")
)

// Service: o que o sistema usa (trocado nos testes).
type Service interface {
	Geocode(ctx context.Context, address string) (Point, error)
	// DistanceKm: a distância de carro, em km.
	DistanceKm(ctx context.Context, from, to Point) (float64, error)
}

// ORS: o OpenRouteService.
type ORS struct {
	BaseURL string // padrão https://api.openrouteservice.org
	Key     string
	Client  *http.Client
}

// New devolve o serviço configurado, ou nil sem chave.
func New(baseURL, key string) Service {
	if key == "" {
		return nil
	}
	if baseURL == "" {
		baseURL = "https://api.openrouteservice.org"
	}
	return &ORS{BaseURL: strings.TrimSuffix(baseURL, "/"), Key: key, Client: &http.Client{Timeout: 20 * time.Second}}
}

// Geocode acha o ponto de um endereço no Brasil.
func (o *ORS) Geocode(ctx context.Context, address string) (Point, error) {
	q := url.Values{"api_key": {o.Key}, "text": {address}, "boundary.country": {"BR"}, "size": {"1"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.BaseURL+"/geocode/search?"+q.Encode(), nil)
	if err != nil {
		return Point{}, err
	}
	var out struct {
		Features []struct {
			Geometry struct {
				Coordinates []float64 `json:"coordinates"` // [lng, lat]
			} `json:"geometry"`
		} `json:"features"`
	}
	if err := o.do(req, &out); err != nil {
		return Point{}, err
	}
	if len(out.Features) == 0 || len(out.Features[0].Geometry.Coordinates) < 2 {
		return Point{}, ErrNotFound
	}
	c := out.Features[0].Geometry.Coordinates
	return Point{Lat: c[1], Lng: c[0]}, nil
}

// DistanceKm calcula a rota de carro.
func (o *ORS) DistanceKm(ctx context.Context, from, to Point) (float64, error) {
	body, _ := json.Marshal(map[string]any{"coordinates": [][]float64{{from.Lng, from.Lat}, {to.Lng, to.Lat}}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.BaseURL+"/v2/directions/driving-car", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", o.Key)
	req.Header.Set("Content-Type", "application/json")
	var out struct {
		Routes []struct {
			Summary struct {
				Distance float64 `json:"distance"` // metros
			} `json:"summary"`
		} `json:"routes"`
	}
	if err := o.do(req, &out); err != nil {
		return 0, err
	}
	if len(out.Routes) == 0 {
		return 0, ErrNoRoute
	}
	return out.Routes[0].Summary.Distance / 1000, nil
}

func (o *ORS) do(req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	res, err := o.Client.Do(req)
	if err != nil {
		return fmt.Errorf("routing service: %w", err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	switch {
	case res.StatusCode == http.StatusNotFound:
		return ErrNoRoute // ORS: 404 = não achou rota entre os pontos
	case res.StatusCode >= 400:
		msg := strings.TrimSpace(string(b))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return fmt.Errorf("routing service: HTTP %d: %s", res.StatusCode, msg)
	}
	return json.Unmarshal(b, out)
}
