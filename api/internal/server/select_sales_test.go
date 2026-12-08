package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Faisão Select, parte 2: preço do dia Select e o item Select na venda, que
// só sai de lote Select (e o convencional, só de lote convencional).
func TestIntegrationFaisaoSelectSales(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	if _, err := env.pool.Exec(t.Context(), "DELETE FROM price_tables WHERE name = 'Rede -5%'"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var maca, pera, sup, cust, table idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{
		"name": "Maçã", "category": "fruit", "stockUnit": "box", "selectEligible": true, "selectCriteria": []string{"Calibre 100 a 120"},
	}, &maca)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Pera", "category": "fruit", "stockUnit": "box"}, &pera)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "company", "legalName": "Pomar do Sul"}, &sup)
	admin.expect(http.StatusCreated, "POST", "/price-tables", map[string]any{"name": "Rede -5%", "adjustmentPercent": "-5",
		"items": []map[string]any{{"productId": maca.ID, "unitKind": "stock", "price": "80.00"}}}, &table)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Mercado", "priceTableId": table.ID}, &cust)

	// --- Preço do dia: coluna Select só no produto elegível --------------------------
	today := day(0)
	admin.expect(http.StatusOK, "PUT", "/prices/daily", map[string]any{"date": today, "prices": []map[string]any{
		{"productId": maca.ID, "unitKind": "stock", "price": "100.00"},
		{"productId": maca.ID, "unitKind": "stock", "line": "select", "price": "130.00"},
	}}, nil)
	if st, out := admin.raw("PUT", "/prices/daily", map[string]any{"date": today, "prices": []map[string]any{
		{"productId": pera.ID, "unitKind": "stock", "line": "select", "price": "50.00"},
	}}); st != http.StatusUnprocessableEntity || !strings.Contains(out, "not Faisão Select eligible") {
		t.Fatalf("select price on non-eligible: %d %s", st, out)
	}
	var grid struct {
		Rows []struct {
			ProductID      int64   `json:"productId"`
			Price          *string `json:"price"`
			SelectEligible bool    `json:"selectEligible"`
			SelectPrice    *string `json:"selectPrice"`
		} `json:"rows"`
	}
	admin.expect(http.StatusOK, "GET", "/prices/daily?date="+today, nil, &grid)
	for _, r := range grid.Rows {
		if r.ProductID == maca.ID && (!r.SelectEligible || r.Price == nil || *r.Price != "100.00" || r.SelectPrice == nil || *r.SelectPrice != "130.00") {
			t.Fatalf("grid maçã: %+v", r)
		}
		if r.ProductID == pera.ID && (r.SelectEligible || r.SelectPrice != nil) {
			t.Fatalf("grid pera: %+v", r)
		}
	}
	// Cotação: o preço próprio da tabela é do convencional; o Select usa o
	// preço do dia Select com o ajuste da tabela (130 − 5% = 123,50).
	type quoteR struct {
		Items []struct {
			UnitKind string  `json:"unitKind"`
			Price    *string `json:"price"`
			Source   string  `json:"source"`
		} `json:"items"`
	}
	var q quoteR
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/prices/quote?productId=%d&customerId=%d", maca.ID, cust.ID), nil, &q)
	if *q.Items[0].Price != "80.00" || q.Items[0].Source != "table" {
		t.Fatalf("conventional quote: %+v", q)
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/prices/quote?productId=%d&customerId=%d&line=select", maca.ID, cust.ID), nil, &q)
	if *q.Items[0].Price != "123.50" || q.Items[0].Source != "table_daily" {
		t.Fatalf("select quote: %+v", q)
	}

	// --- Estoque: 100 caixas, 20 classificadas como Select ------------------------------
	var entry struct {
		Lots []lotResp `json:"lots"`
	}
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{
		"supplierId": sup.ID, "lines": []map[string]any{{"productId": maca.ID, "quantity": "100"}},
	}, &entry)
	pallet := entry.Lots[0]
	var cls struct {
		SelectLot struct {
			ID int64 `json:"id"`
		} `json:"selectLot"`
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/stock/lots/%d/select", pallet.ID), map[string]any{
		"quantity": "20", "criteria": []string{"Calibre 100 a 120"},
	}, &cls)
	selectLot := cls.SelectLot.ID
	type avail struct {
		Balance   string `json:"balance"`
		Available string `json:"available"`
	}
	var a avail
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/products/%d/availability?line=select", maca.ID), nil, &a)
	if a.Balance != "20" {
		t.Fatalf("select availability: %+v", a)
	}

	// --- Venda: um item Select e um convencional ---------------------------------------
	type saleR struct {
		ID      int64 `json:"id"`
		Version int32 `json:"version"`
		Items   []struct {
			ID        int64   `json:"id"`
			Line      string  `json:"line"`
			ListPrice *string `json:"listPrice"`
			Lots      []struct {
				LotID    int64  `json:"lotId"`
				Quantity string `json:"quantity"`
			} `json:"lots"`
		} `json:"items"`
	}
	item := func(line, qty, price string) map[string]any {
		it := map[string]any{"productId": maca.ID, "unitKind": "stock", "quantity": qty, "unitPrice": price}
		if line != "" {
			it["line"] = line
		}
		return it
	}
	if st, out := admin.raw("POST", "/sales", map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "pickup",
		"items": []map[string]any{{"productId": pera.ID, "line": "select", "unitKind": "stock", "quantity": "1", "unitPrice": "10.00"}}}); st != http.StatusUnprocessableEntity ||
		!strings.Contains(out, "not Faisão Select eligible") {
		t.Fatalf("select item of non-eligible: %d %s", st, out)
	}
	var s saleR
	admin.expect(http.StatusCreated, "POST", "/sales", map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "pickup",
		"items": []map[string]any{item("select", "5", "123.50"), item("", "10", "80.00")}}, &s)
	if s.Items[0].Line != "select" || s.Items[0].ListPrice == nil || *s.Items[0].ListPrice != "123.50" || s.Items[1].Line != "conventional" {
		t.Fatalf("sale items: %+v", s.Items)
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/products/%d/availability?line=select", maca.ID), nil, &a)
	if a.Available != "15" {
		t.Fatalf("select reserved: %+v", a)
	}

	// Separação: o plano do item Select só tem o lote Select.
	var pick struct {
		Lines []struct {
			Line    string                  `json:"line"`
			Plan    []struct{ LotID int64 } `json:"plan"`
			Options []struct{ LotID int64 } `json:"options"`
		} `json:"lines"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d/picking", s.ID), nil, &pick)
	if pick.Lines[0].Line != "select" || len(pick.Lines[0].Options) != 1 || pick.Lines[0].Options[0].LotID != selectLot ||
		len(pick.Lines[1].Options) != 1 || pick.Lines[1].Options[0].LotID != pallet.ID {
		t.Fatalf("picking: %+v", pick)
	}
	// Etiqueta da outra linha: recusada.
	path := fmt.Sprintf("/sales/%d/status", s.ID)
	for name, c := range map[string]struct {
		item, lot int64
		msg       string
	}{
		"convencional lendo Select": {s.Items[1].ID, selectLot, "is Faisão Select, but the item is conventional"},
		"Select lendo convencional": {s.Items[0].ID, pallet.ID, "is conventional, but the item is Faisão Select"},
	} {
		if st, out := admin.raw("POST", path, map[string]any{"action": "separate", "version": s.Version,
			"picks": []map[string]any{{"saleItemId": c.item, "lotId": c.lot}}}); st != http.StatusUnprocessableEntity || !strings.Contains(out, c.msg) {
			t.Fatalf("%s: %d %s", name, st, out)
		}
	}
	admin.expect(http.StatusOK, "POST", path, map[string]any{"action": "separate", "version": s.Version,
		"picks": []map[string]any{{"saleItemId": s.Items[0].ID, "lotId": selectLot}}}, &s)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d", s.ID), nil, &s)
	if len(s.Items[0].Lots) != 1 || s.Items[0].Lots[0].LotID != selectLot || s.Items[0].Lots[0].Quantity != "5" ||
		len(s.Items[1].Lots) != 1 || s.Items[1].Lots[0].LotID != pallet.ID || s.Items[1].Lots[0].Quantity != "10" {
		t.Fatalf("lots after separate: %+v", s.Items)
	}
	var lots struct {
		Items []struct {
			ID      int64  `json:"id"`
			Balance string `json:"balance"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/lots?productId=%d", maca.ID), nil, &lots)
	for _, l := range lots.Items {
		if (l.ID == selectLot && l.Balance != "15") || (l.ID == pallet.ID && l.Balance != "70") {
			t.Fatalf("balances: %+v", lots.Items)
		}
	}
}
