package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/site"
)

// Faisão Select, parte 3: Select disponível/esgotado no site, preço e estoque
// Select na área do cliente e o pedido do site com item Select.
func TestIntegrationFaisaoSelectWeb(t *testing.T) {
	vps := &fakeSite{}
	vpsSrv := httptest.NewServer(vps)
	t.Cleanup(vpsSrv.Close)
	env := setupIntegrationEnv(t, func(d *Deps) {
		d.SitePusher = &site.Pusher{DB: postgres.NewDB(d.Pool), URL: vpsSrv.URL, Token: "token-do-site", Logger: slog.New(slog.DiscardHandler)}
	})
	resetDatabase(t, env.pool)
	if _, err := env.pool.Exec(t.Context(), "UPDATE site_sync SET last_hash = NULL, sort_mode = 'manual'"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var maca, pera, sup, cust idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{
		"name": "Maçã", "category": "fruit", "stockUnit": "box", "selectEligible": true, "selectCriteria": []string{"Calibre"},
	}, &maca)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Pera", "category": "fruit", "stockUnit": "box"}, &pera)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "company", "legalName": "Pomar"}, &sup)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "legalName": "Mercado Bom"}, &cust)
	admin.expect(http.StatusOK, "PUT", "/prices/daily", map[string]any{"date": day(0), "prices": []map[string]any{
		{"productId": maca.ID, "unitKind": "stock", "price": "100.00"},
		{"productId": maca.ID, "unitKind": "stock", "line": "select", "price": "130.00"},
		{"productId": pera.ID, "unitKind": "stock", "price": "50.00"},
	}}, nil)

	// --- Site: Maçã cotada como Select; Pera também marcada, mas não é elegível ----
	for _, p := range []int64{maca.ID, pera.ID} {
		admin.expect(http.StatusCreated, "POST", "/site/items", map[string]any{"productId": p, "category": "fruit", "selectOption": true}, nil)
	}
	status := func() map[int64]*string {
		t.Helper()
		admin.expect(http.StatusOK, "POST", "/site/push", nil, nil)
		vps.mu.Lock()
		defer vps.mu.Unlock()
		out := map[int64]*string{}
		for _, it := range vps.catalog.Items {
			out[it.ID] = it.SelectStatus
		}
		return out
	}
	str := func(p *string) string {
		if p == nil {
			return "<nil>"
		}
		return *p
	}
	if st := status(); str(st[maca.ID]) != "sold_out" || st[pera.ID] != nil {
		t.Fatalf("site, sem estoque Select: maçã %s pera %s", str(st[maca.ID]), str(st[pera.ID]))
	}

	// 100 caixas, 5 viram Select.
	var entry struct {
		Lots []lotResp `json:"lots"`
	}
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{
		"supplierId": sup.ID, "lines": []map[string]any{{"productId": maca.ID, "quantity": "100"}},
	}, &entry)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/stock/lots/%d/select", entry.Lots[0].ID), map[string]any{"quantity": "5", "criteria": []string{"Calibre"}}, nil)
	if st := status(); str(st[maca.ID]) != "available" {
		t.Fatalf("site, com Select: %s", str(st[maca.ID]))
	}

	// --- Área do cliente: preço e estoque Select -------------------------------------
	c := portalLogin(t, env, admin, cust.ID, "compras@mercado.com")
	type offer struct {
		UnitKind string  `json:"unitKind"`
		Price    *string `json:"price"`
	}
	var prods struct {
		Items []struct {
			ID     int64   `json:"id"`
			Prices []offer `json:"prices"`
			Select *struct {
				Available bool    `json:"available"`
				Prices    []offer `json:"prices"`
			} `json:"select"`
		} `json:"items"`
	}
	c.expect(http.StatusOK, "GET", "/portal/products", nil, &prods)
	for _, p := range prods.Items {
		switch p.ID {
		case maca.ID:
			if p.Select == nil || !p.Select.Available || str(p.Select.Prices[0].Price) != "130.00" || str(p.Prices[0].Price) != "100.00" {
				t.Fatalf("maçã no portal: %+v", p)
			}
		case pera.ID:
			if p.Select != nil {
				t.Fatalf("pera não é Select: %+v", p)
			}
		}
	}

	// Pedido com item Select (preço visto: 130) e convencional.
	if st, out := c.raw("POST", "/portal/orders", map[string]any{"deliveryMode": "pickup", "items": []map[string]any{
		{"productId": pera.ID, "line": "select", "unitKind": "stock", "quantity": "1"},
	}}); st != http.StatusUnprocessableEntity || !strings.Contains(out, "not Faisão Select eligible") {
		t.Fatalf("pera Select: %d %s", st, out)
	}
	var order struct {
		ID    int64 `json:"id"`
		Items []struct {
			Line        string  `json:"line"`
			QuotedPrice *string `json:"quotedPrice"`
		} `json:"items"`
	}
	c.expect(http.StatusCreated, "POST", "/portal/orders", map[string]any{"deliveryMode": "pickup", "items": []map[string]any{
		{"productId": maca.ID, "line": "select", "unitKind": "stock", "quantity": "5"},
		{"productId": maca.ID, "unitKind": "stock", "quantity": "2"},
	}}, &order)
	if order.Items[0].Line != "select" || str(order.Items[0].QuotedPrice) != "130.00" || order.Items[1].Line != "conventional" || str(order.Items[1].QuotedPrice) != "100.00" {
		t.Fatalf("pedido: %+v", order.Items)
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/web-orders/%d", order.ID), nil, &order)
	if order.Items[0].Line != "select" {
		t.Fatalf("pedido no box: %+v", order.Items)
	}

	// O box confirma: as 5 caixas Select ficam prometidas → esgotado no site e no portal.
	admin.expect(http.StatusCreated, "POST", "/sales", map[string]any{"customerId": cust.ID, "channel": "website", "deliveryMode": "pickup", "webOrderId": order.ID,
		"items": []map[string]any{
			{"productId": maca.ID, "line": "select", "unitKind": "stock", "quantity": "5", "unitPrice": "130.00"},
			{"productId": maca.ID, "unitKind": "stock", "quantity": "2", "unitPrice": "100.00"},
		}}, nil)
	if st := status(); str(st[maca.ID]) != "sold_out" {
		t.Fatalf("site, Select prometido: %s", str(st[maca.ID]))
	}
	c.expect(http.StatusOK, "GET", "/portal/products", nil, &prods)
	for _, p := range prods.Items {
		if p.ID == maca.ID && (p.Select == nil || p.Select.Available) {
			t.Fatalf("maçã Select deveria estar esgotada: %+v", p.Select)
		}
	}
}
