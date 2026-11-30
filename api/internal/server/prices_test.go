package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type quoteResp struct {
	PriceTable *string `json:"priceTable"`
	Items      []struct {
		UnitKind   string  `json:"unitKind"`
		UnitLabel  string  `json:"unitLabel"`
		Price      *string `json:"price"`
		DailyPrice *string `json:"dailyPrice"`
		DailyDate  *string `json:"dailyDate"`
		Source     string  `json:"source"`
	} `json:"items"`
}

func TestIntegrationPrices(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	ctx := t.Context()
	if _, err := env.pool.Exec(ctx, "TRUNCATE price_tables CASCADE"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var banana struct {
		ID         int64 `json:"id"`
		Packagings []struct {
			ID int64 `json:"id"`
		} `json:"packagings"`
	}
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{
		"name": "Banana", "variety": "Prata", "category": "fruit", "stockUnit": "box", "nominalWeightKg": "20", "sellsByWeight": true,
		"packagings": []map[string]any{{"name": "Pilha 40", "quantity": "40"}},
	}, &banana)

	// --- Preço do dia ----------------------------------------------------------------------
	var grid struct {
		Date string `json:"date"`
		Rows []struct {
			UnitKind  string  `json:"unitKind"`
			UnitLabel string  `json:"unitLabel"`
			Price     *string `json:"price"`
			UpdatedBy *string `json:"updatedBy"`
			LastPrice *string `json:"lastPrice"`
			LastDate  *string `json:"lastDate"`
		} `json:"rows"`
	}
	admin.expect(http.StatusOK, "GET", "/prices/daily", nil, &grid)
	if grid.Date != day(0) || len(grid.Rows) != 3 || grid.Rows[0].UnitLabel != "caixa" || grid.Rows[1].UnitKind != "kg" ||
		grid.Rows[2].UnitLabel != "Pilha 40" || grid.Rows[0].Price != nil {
		t.Fatalf("empty grid: %+v", grid)
	}
	admin.expect(http.StatusOK, "PUT", "/prices/daily", map[string]any{"date": day(-1), "prices": []map[string]any{
		{"productId": banana.ID, "unitKind": "stock", "price": "100.00"},
	}}, nil)
	// Hoje sem preço publicado: vale o de ontem.
	var q quoteResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/prices/quote?productId=%d", banana.ID), nil, &q)
	if q.Items[0].Price == nil || *q.Items[0].Price != "100.00" || *q.Items[0].DailyDate != day(-1) || q.Items[0].Source != "daily" ||
		q.Items[1].Price != nil || q.Items[1].Source != "none" {
		t.Fatalf("quote with yesterday: %+v", q)
	}
	admin.expect(http.StatusOK, "PUT", "/prices/daily", map[string]any{"date": day(0), "prices": []map[string]any{
		{"productId": banana.ID, "unitKind": "stock", "price": "110.00"},
		{"productId": banana.ID, "unitKind": "kg", "price": "5.50"},
	}}, &grid)
	if *grid.Rows[0].Price != "110.00" || *grid.Rows[0].LastPrice != "100.00" || *grid.Rows[0].LastDate != day(-1) ||
		grid.Rows[0].UpdatedBy == nil || *grid.Rows[1].Price != "5.50" {
		t.Fatalf("grid today: %+v", grid)
	}
	// Ovo não vende a quilo; pilha de outro produto não vale.
	if st, out := admin.raw("PUT", "/prices/daily", map[string]any{"date": day(0), "prices": []map[string]any{
		{"productId": banana.ID, "unitKind": "packaging", "packagingId": 999999, "price": "1.00"},
	}}); st != http.StatusUnprocessableEntity || !strings.Contains(out, "packaging not found") {
		t.Fatalf("bad packaging: %d %s", st, out)
	}

	// --- Tabelas de preço -----------------------------------------------------------------
	var minus10, own struct {
		ID      int64 `json:"id"`
		Version int32 `json:"version"`
		Items   []struct {
			UnitLabel string `json:"unitLabel"`
		} `json:"items"`
	}
	admin.expect(http.StatusCreated, "POST", "/price-tables", map[string]any{"name": "Atacado -10%", "adjustmentPercent": "-10"}, &minus10)
	admin.expect(http.StatusCreated, "POST", "/price-tables", map[string]any{"name": "Rede Bom Preço", "items": []map[string]any{
		{"productId": banana.ID, "unitKind": "stock", "price": "95.00"},
	}}, &own)
	if len(own.Items) != 1 || own.Items[0].UnitLabel != "caixa" {
		t.Fatalf("own table: %+v", own)
	}
	if st, _ := admin.raw("POST", "/price-tables", map[string]any{"name": "atacado -10%"}); st != http.StatusConflict {
		t.Fatalf("duplicate name: %d", st)
	}
	var plain, atacado, rede idResp
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Cliente Comum"}, &plain)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Atacadão", "priceTableId": minus10.ID}, &atacado)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Rede", "priceTableId": own.ID}, &rede)

	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/prices/quote?productId=%d&customerId=%d", banana.ID, atacado.ID), nil, &q)
	if q.PriceTable == nil || *q.Items[0].Price != "99.00" || q.Items[0].Source != "table_daily" || *q.Items[0].DailyPrice != "110.00" ||
		*q.Items[1].Price != "4.95" {
		t.Fatalf("quote -10%%: %+v", q)
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/prices/quote?productId=%d&customerId=%d", banana.ID, rede.ID), nil, &q)
	if *q.Items[0].Price != "95.00" || q.Items[0].Source != "table" || *q.Items[1].Price != "5.50" || q.Items[1].Source != "daily" {
		t.Fatalf("quote own price: %+v", q)
	}

	// --- Venda: preço abaixo da tabela conta como desconto -------------------------------------
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "vend@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "vend@test.com", "password": "senha-vend-123"}, nil)
	sale := func(customer int64, price string) map[string]any {
		return map[string]any{"customerId": customer, "channel": "phone", "deliveryMode": "pickup",
			"items": []map[string]any{{"productId": banana.ID, "unitKind": "stock", "quantity": "10", "unitPrice": price}}}
	}
	// 110 na tabela; a 104 são 5,45% abaixo (limite do vendedor: 5%).
	if st, out := seller.raw("POST", "/sales", sale(plain.ID, "104.00")); st != http.StatusUnprocessableEntity || !strings.Contains(out, "above your limit") {
		t.Fatalf("below list price: %d %s", st, out)
	}
	var s struct {
		Items []struct {
			ListPrice *string `json:"listPrice"`
		} `json:"items"`
	}
	seller.expect(http.StatusCreated, "POST", "/sales", sale(plain.ID, "104.50"), &s)
	if s.Items[0].ListPrice == nil || *s.Items[0].ListPrice != "110.00" {
		t.Fatalf("list price: %+v", s)
	}
	// O Atacadão paga 99 pela tabela: vender a 99 não é desconto.
	seller.expect(http.StatusCreated, "POST", "/sales", sale(atacado.ID, "99.00"), &s)
	if *s.Items[0].ListPrice != "99.00" {
		t.Fatalf("table list price: %+v", s)
	}

	// --- Tabela inativa: volta ao preço do dia ------------------------------------------------
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/price-tables/%d", minus10.ID),
		map[string]any{"name": "Atacado -10%", "adjustmentPercent": "-10", "active": false, "version": minus10.Version}, nil)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/prices/quote?productId=%d&customerId=%d", banana.ID, atacado.ID), nil, &q)
	if q.PriceTable != nil || *q.Items[0].Price != "110.00" {
		t.Fatalf("inactive table: %+v", q)
	}
	if st, out := admin.raw("POST", "/customers", map[string]any{"personType": "individual", "legalName": "Outro", "priceTableId": minus10.ID}); st != http.StatusUnprocessableEntity ||
		!strings.Contains(out, "inactive") {
		t.Fatalf("customer with inactive table: %d %s", st, out)
	}

	// Apagar o preço de hoje: volta a valer o de ontem.
	admin.expect(http.StatusOK, "PUT", "/prices/daily", map[string]any{"date": day(0), "prices": []map[string]any{
		{"productId": banana.ID, "unitKind": "stock"},
	}}, &grid)
	if grid.Rows[0].Price != nil {
		t.Fatalf("cleared: %+v", grid.Rows[0])
	}

	// --- Histórico e permissões -------------------------------------------------------------
	var h historyResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/audit/product/%d", banana.ID), nil, &h)
	if len(h.Events) < 3 {
		t.Fatalf("product history with prices: %d", len(h.Events))
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/audit/price_table/%d", own.ID), nil, &h)
	seller.expect(http.StatusOK, "GET", "/prices/daily", nil, nil)
	seller.expect(http.StatusOK, "GET", "/price-tables", nil, nil)
	seller.expect(http.StatusForbidden, "PUT", "/prices/daily", map[string]any{"date": day(0), "prices": []map[string]any{}}, nil)
	seller.expect(http.StatusForbidden, "POST", "/price-tables", map[string]any{"name": "Minha"}, nil)
}
