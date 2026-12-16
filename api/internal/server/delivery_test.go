package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/routing"
)

// fakeORS: o OpenRouteService no formato documentado. Endereço com "Irajá"
// = o box; com "Niterói" = 18.234 km; com "Nowhere" = não acha.
func fakeORS(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/geocode/search":
			text := r.URL.Query().Get("text")
			if r.URL.Query().Get("api_key") != "k" || r.URL.Query().Get("boundary.country") != "BR" {
				http.Error(w, "bad", http.StatusForbidden)
				return
			}
			coords := map[string][]float64{"Irajá": {-43.32, -22.83}, "Niterói": {-43.10, -22.90}, "Gonçalo": {-43.05, -22.82}}
			for k, c := range coords {
				if strings.Contains(text, k) {
					fmt.Fprintf(w, `{"features":[{"geometry":{"coordinates":[%f,%f]}}]}`, c[0], c[1])
					return
				}
			}
			fmt.Fprint(w, `{"features":[]}`)
		case "/v2/directions/driving-car":
			if r.Header.Get("Authorization") != "k" {
				http.Error(w, "bad", http.StatusForbidden)
				return
			}
			var body struct {
				Coordinates [][]float64 `json:"coordinates"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			dist := 18234.0
			if body.Coordinates[1][0] > -43.08 { // São Gonçalo, mais longe
				dist = 31160
			}
			fmt.Fprintf(w, `{"routes":[{"summary":{"distance":%f,"duration":1500}}]}`, dist)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

// Frete por km: configuração, onde fica o box, distância do cliente
// (calculada uma vez, corrigida à mão), frete na venda e o limite de desconto.
func TestIntegrationFreight(t *testing.T) {
	ors, calls := fakeORS(t)
	env := setupIntegrationEnv(t, func(d *Deps) { d.Routing = routing.New(ors.URL, "k") })
	resetDatabase(t, env.pool)
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	type settingsR struct {
		Enabled           bool    `json:"enabled"`
		PricePerKm        *string `json:"pricePerKm"`
		RoutingConfigured bool    `json:"routingConfigured"`
		Units             []struct {
			ID       int64    `json:"id"`
			Latitude *float64 `json:"latitude"`
		} `json:"units"`
		Version int32 `json:"version"`
	}
	var s settingsR
	admin.expect(http.StatusOK, "GET", "/delivery/settings", nil, &s)
	if s.Enabled || !s.RoutingConfigured || len(s.Units) != 1 {
		t.Fatalf("settings: %+v", s)
	}
	box := s.Units[0].ID

	var cust, prod idResp
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "legalName": "Mercado Niterói",
		"address": map[string]any{"street": "Rua da Conceição", "number": "100", "district": "Centro", "cityId": 3303302, "postalCode": "24020-080"}}, &cust)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Abacate", "category": "fruit", "stockUnit": "box"}, &prod)

	type quoteR struct {
		Enabled  bool `json:"enabled"`
		Distance struct {
			Km      *string `json:"km"`
			Manual  bool    `json:"manual"`
			Problem *string `json:"problem"`
		} `json:"distance"`
		Km             *string `json:"km"`
		Suggested      *string `json:"suggested"`
		Free           bool    `json:"free"`
		MinimumApplied bool    `json:"minimumApplied"`
	}
	quote := func(goods string) quoteR {
		var q quoteR
		if st, out := admin.raw("GET", fmt.Sprintf("/delivery/quote?customerId=%d&unitId=%d&goods=%s", cust.ID, box, goods), nil); st != 200 {
			t.Fatalf("quote %d %s", st, out)
		}
		admin.expect(http.StatusOK, "GET", fmt.Sprintf("/delivery/quote?customerId=%d&unitId=%d&goods=%s", cust.ID, box, goods), nil, &q)
		return q
	}
	// Sem o box localizado: a tela pede a distância.
	if q := quote("100.00"); q.Enabled || q.Distance.Km != nil || q.Distance.Problem == nil || *q.Distance.Problem != "unit_not_located" {
		t.Fatalf("unit not located: %+v", q)
	}

	// Configura: R$ 3,50/km, mínimo R$ 30; o box em Irajá.
	admin.expect(http.StatusOK, "PUT", "/delivery/settings", map[string]any{"pricePerKm": "3.50", "minimumFee": "30.00", "roundTrip": false, "version": s.Version}, &s)
	admin.expect(http.StatusConflict, "PUT", "/delivery/settings", map[string]any{"pricePerKm": "4.00", "minimumFee": "0.00", "roundTrip": false, "version": 1}, nil)
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/delivery/units/%d", box), map[string]any{"address": "Av. Brasil, 19001, Irajá, Rio de Janeiro - RJ"}, nil)
	admin.expect(http.StatusUnprocessableEntity, "PUT", fmt.Sprintf("/delivery/units/%d", box), map[string]any{"address": "Nowhere"}, nil)

	q := quote("100.00")
	if !q.Enabled || q.Distance.Km == nil || *q.Distance.Km != "18.2" || q.Suggested == nil || *q.Suggested != "63.70" || q.Distance.Manual {
		t.Fatalf("quote: %+v", q)
	}
	// Guardada: a segunda consulta não chama o serviço.
	before := calls.Load()
	if q := quote("100.00"); *q.Suggested != "63.70" || calls.Load() != before {
		t.Fatalf("stored distance: %+v, calls %d→%d", q, before, calls.Load())
	}

	// Mudou o endereço: calcula de novo.
	if _, err := env.pool.Exec(context.Background(), "UPDATE parties SET district = 'Alcântara', city_id = 3304904 WHERE id = $1", cust.ID); err != nil {
		t.Fatal(err) // São Gonçalo
	}
	if q := quote("100.00"); *q.Distance.Km != "31.2" || *q.Suggested != "109.20" {
		t.Fatalf("after address change: %+v", q)
	}

	// Correção manual: vale e não recalcula; esquecer a correção volta ao cálculo.
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/customers/%d/distances/%d", cust.ID, box), map[string]any{"km": "20"}, nil)
	if q := quote("100.00"); *q.Distance.Km != "20" || !q.Distance.Manual || *q.Suggested != "70.00" {
		t.Fatalf("manual: %+v", q)
	}
	var dists struct {
		Items []struct {
			UnitID    int64   `json:"unitId"`
			Km        *string `json:"km"`
			Manual    bool    `json:"manual"`
			UpdatedBy *string `json:"updatedBy"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/customers/%d/distances", cust.ID), nil, &dists)
	if len(dists.Items) != 1 || !dists.Items[0].Manual || dists.Items[0].UpdatedBy == nil {
		t.Fatalf("distances: %+v", dists)
	}

	// Mínimo e frete grátis.
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/customers/%d/distances/%d", cust.ID, box), map[string]any{"km": "5"}, nil)
	if q := quote("100.00"); *q.Suggested != "30.00" || !q.MinimumApplied {
		t.Fatalf("minimum: %+v", q)
	}
	admin.expect(http.StatusOK, "GET", "/delivery/settings", nil, &s)
	admin.expect(http.StatusOK, "PUT", "/delivery/settings", map[string]any{"pricePerKm": "3.50", "minimumFee": "30.00", "freeAbove": "500.00", "roundTrip": true, "version": s.Version}, &s)
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/customers/%d/distances/%d", cust.ID, box), map[string]any{"km": "20"}, nil)
	if q := quote("600.00"); *q.Suggested != "0.00" || !q.Free {
		t.Fatalf("free above: %+v", q)
	}
	if q := quote("100.00"); *q.Km != "40" || *q.Suggested != "140.00" {
		t.Fatalf("round trip: %+v", q)
	}

	// --- Na venda ------------------------------------------------------------------------------------
	type saleR struct {
		ID       int64  `json:"id"`
		Total    string `json:"total"`
		Subtotal string `json:"subtotal"`
		Freight  *struct {
			Amount    string  `json:"amount"`
			Km        *string `json:"km"`
			RoundTrip bool    `json:"roundTrip"`
			Suggested *string `json:"suggested"`
		} `json:"freight"`
		Installments []struct {
			Amount string `json:"amount"`
		} `json:"installments"`
		Version int32 `json:"version"`
	}
	body := func(mode string, freight map[string]any) map[string]any {
		b := map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": mode,
			"items": []map[string]any{{"productId": prod.ID, "unitKind": "stock", "quantity": "2", "unitPrice": "50.00"}}}
		if freight != nil {
			b["freight"] = freight
		}
		return b
	}
	var sale saleR
	admin.expect(http.StatusCreated, "POST", "/sales", body("delivery", map[string]any{"km": "20"}), &sale)
	if sale.Total != "240.00" || sale.Subtotal != "100.00" || sale.Freight == nil || sale.Freight.Amount != "140.00" ||
		!sale.Freight.RoundTrip || *sale.Freight.Suggested != "140.00" || sale.Installments[0].Amount != "240.00" {
		t.Fatalf("sale with freight: %+v", sale)
	}
	if st, out := admin.raw("POST", "/sales", body("pickup", map[string]any{"km": "20"})); st != http.StatusUnprocessableEntity || !strings.Contains(out, "freight only on delivery") {
		t.Fatalf("freight on pickup: %d %s", st, out)
	}
	// Alterar para retirada tira o frete.
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/sales/%d", sale.ID), func() map[string]any {
		b := body("pickup", nil)
		b["version"] = sale.Version
		return b
	}(), &sale)
	if sale.Total != "100.00" || sale.Freight != nil {
		t.Fatalf("changed to pickup: %+v", sale)
	}

	// Vendedor (limite de 5%): frete abaixo da regra conta como desconto.
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "vend@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "vend@test.com", "password": "senha-vend-123"}, nil)
	if st, out := seller.raw("POST", "/sales", body("delivery", map[string]any{"km": "20", "amount": "120.00"})); st != http.StatusUnprocessableEntity || !strings.Contains(out, "freight discount above your limit") {
		t.Fatalf("seller freight discount: %d %s", st, out)
	}
	seller.expect(http.StatusCreated, "POST", "/sales", body("delivery", map[string]any{"km": "20", "amount": "133.00"}), &sale)
	if sale.Freight.Amount != "133.00" || sale.Total != "233.00" {
		t.Fatalf("seller freight within limit: %+v", sale)
	}
	// Para mais (pedágio) pode.
	seller.expect(http.StatusCreated, "POST", "/sales", body("delivery", map[string]any{"km": "20", "amount": "150.00"}), &sale)

	// Outro ponto de saída: o caminhão sai do box 2 (a distância é a do box 2).
	var box2 idResp
	admin.expect(http.StatusCreated, "POST", "/units", map[string]any{"name": "Box 2"}, &box2)
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/delivery/units/%d", box2.ID), map[string]any{"address": "Rua X, 10, São Gonçalo - RJ"}, nil)
	var q2 quoteR
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/delivery/quote?customerId=%d&unitId=%d&goods=100.00", cust.ID, box2.ID), nil, &q2)
	if q2.Distance.Km == nil || *q2.Distance.Km != "31.2" {
		t.Fatalf("box 2 distance: %+v", q2)
	}
	var fromBox2 struct {
		Freight *struct {
			FromUnitID *int64  `json:"fromUnitId"`
			FromUnit   *string `json:"fromUnit"`
		} `json:"freight"`
	}
	b2 := body("delivery", map[string]any{"km": "31.2", "fromUnitId": box2.ID})
	admin.expect(http.StatusCreated, "POST", "/sales", b2, &fromBox2)
	if fromBox2.Freight == nil || fromBox2.Freight.FromUnitID == nil || *fromBox2.Freight.FromUnitID != box2.ID || fromBox2.Freight.FromUnit == nil || *fromBox2.Freight.FromUnit != "Box 2" {
		t.Fatalf("freight from box 2: %+v", fromBox2.Freight)
	}
	if st, out := admin.raw("POST", "/sales", body("delivery", map[string]any{"km": "10", "fromUnitId": 999999})); st != http.StatusUnprocessableEntity || !strings.Contains(out, "box not found") {
		t.Fatalf("unknown box: %d %s", st, out)
	}

	// Sem preço do km: não cobra frete.
	admin.expect(http.StatusOK, "GET", "/delivery/settings", nil, &s)
	admin.expect(http.StatusOK, "PUT", "/delivery/settings", map[string]any{"minimumFee": "0.00", "roundTrip": false, "version": s.Version}, &s)
	if st, out := admin.raw("POST", "/sales", body("delivery", map[string]any{"km": "20"})); st != http.StatusUnprocessableEntity || !strings.Contains(out, "not configured") {
		t.Fatalf("freight not configured: %d %s", st, out)
	}
}
