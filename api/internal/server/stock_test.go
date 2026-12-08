package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type lotResp struct {
	ID          int64   `json:"id"`
	Code        string  `json:"code"`
	Balance     string  `json:"balance"`
	State       string  `json:"state"`
	Weekday     string  `json:"weekday"`
	ExpiresOn   *string `json:"expiresOn"`
	AvgWeightKg *string `json:"avgWeightKg"`
	Version     int32   `json:"version"`
	Location    struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"location"`
	PurchaseMode string `json:"purchaseMode"`
	Movements    []struct {
		Kind     string  `json:"kind"`
		Quantity string  `json:"quantity"`
		Reason   *string `json:"reason"`
	} `json:"movements"`
}

func TestIntegrationStock(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	ctx := t.Context()
	if _, err := env.pool.Exec(ctx, "DELETE FROM stock_locations WHERE name = 'Câmara do estoque'"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "vend@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-teste-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "vend@test.com", "password": "senha-teste-123"}, nil)

	var tomato, sup, direct, cust idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{
		"name": "Tomate", "category": "vegetable", "stockUnit": "box", "shelfLifeDays": 5,
	}, &tomato)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{
		"personType": "company", "legalName": "Sítio do Zé", "defaultPurchaseMode": "consignment", "consignmentCommission": "10",
	}, &sup)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "company", "legalName": "Fazenda Boa"}, &direct)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Restaurante"}, &cust)

	// --- Entradas: o lote de 3 dias atrás vence antes ------------------------------------
	type entryR struct {
		ID                    int64     `json:"id"`
		PurchaseMode          string    `json:"purchaseMode"`
		ConsignmentCommission *string   `json:"consignmentCommission"`
		Lots                  []lotResp `json:"lots"`
	}
	var e1, e2 entryR
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{
		"supplierId": sup.ID, "receivedOn": day(-3),
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "10", "weightKg": "185"}},
	}, &e1)
	if e1.PurchaseMode != "consignment" || e1.ConsignmentCommission == nil || *e1.ConsignmentCommission != "10" ||
		len(e1.Lots) != 1 || e1.Lots[0].State != "attention" || *e1.Lots[0].ExpiresOn != day(2) || *e1.Lots[0].AvgWeightKg != "18.5" {
		t.Fatalf("entry 1: %+v", e1)
	}
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{
		"supplierId": direct.ID, "documentNumber": "NF 123",
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "20", "unitCost": "80.00"}},
	}, &e2)
	lotA, lotB := e1.Lots[0], e2.Lots[0]
	if lotB.PurchaseMode != "direct" || lotB.State != "attention" { // vence em 5 dias: atenção começa 7 dias antes
		t.Fatalf("entry 2: %+v", e2)
	}
	for name, body := range map[string]map[string]any{
		"data futura":          {"supplierId": direct.ID, "receivedOn": day(1), "lines": []map[string]any{{"productId": tomato.ID, "quantity": "1"}}},
		"consignação sem taxa": {"supplierId": direct.ID, "purchaseMode": "consignment", "lines": []map[string]any{{"productId": tomato.ID, "quantity": "1"}}},
		"quantidade zero":      {"supplierId": direct.ID, "lines": []map[string]any{{"productId": tomato.ID, "quantity": "0"}}},
	} {
		if st, out := admin.raw("POST", "/stock/entries", body); st != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", name, st, out)
		}
	}

	var lots struct {
		Items []lotResp `json:"items"`
	}
	seller.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/lots?productId=%d", tomato.ID), nil, &lots)
	if len(lots.Items) != 2 || lots.Items[0].ID != lotA.ID {
		t.Fatalf("lots order: %+v", lots.Items)
	}
	seller.expect(http.StatusOK, "GET", "/stock/lots?search="+lotB.Code, nil, &lots)
	if len(lots.Items) != 1 || lots.Items[0].ID != lotB.ID {
		t.Fatalf("search by code: %+v", lots.Items)
	}

	// --- Pedido: reserva, separação com o lote lido na etiqueta --------------------------------
	type saleR struct {
		ID      int64  `json:"id"`
		Status  string `json:"status"`
		Version int32  `json:"version"`
		Items   []struct {
			ID      int64   `json:"id"`
			Missing *string `json:"missing"`
			Lots    []struct {
				LotID    int64  `json:"lotId"`
				Quantity string `json:"quantity"`
			} `json:"lots"`
		} `json:"items"`
	}
	order := func(qty string) map[string]any {
		return map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "pickup",
			"items": []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": qty, "unitPrice": "90.00"}}}
	}
	var s1 saleR
	seller.expect(http.StatusCreated, "POST", "/sales", order("12"), &s1)
	var avail struct {
		Balance, Reserved, Available string
	}
	seller.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/products/%d/availability", tomato.ID), nil, &avail)
	if avail.Balance != "30" || avail.Reserved != "12" || avail.Available != "18" {
		t.Fatalf("availability: %+v", avail)
	}
	var picking struct {
		Lines []struct {
			Shortfall string `json:"shortfall"`
			Plan      []struct {
				LotID    int64  `json:"lotId"`
				Quantity string `json:"quantity"`
			} `json:"plan"`
			Options []struct{} `json:"options"`
		} `json:"lines"`
	}
	seller.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d/picking", s1.ID), nil, &picking)
	if p := picking.Lines[0]; len(p.Plan) != 2 || p.Plan[0].LotID != lotA.ID || p.Plan[0].Quantity != "10" || p.Plan[1].Quantity != "2" || len(p.Options) != 2 {
		t.Fatalf("picking: %+v", picking)
	}
	path := fmt.Sprintf("/sales/%d/status", s1.ID)
	if st, out := seller.raw("POST", path, map[string]any{"action": "separate", "version": s1.Version,
		"picks": []map[string]any{{"saleItemId": s1.Items[0].ID, "lotId": 999999}}}); st != http.StatusUnprocessableEntity || !strings.Contains(out, "L999999") {
		t.Fatalf("bad pick: %d %s", st, out)
	}
	seller.expect(http.StatusOK, "POST", path, map[string]any{"action": "separate", "version": s1.Version,
		"picks": []map[string]any{{"saleItemId": s1.Items[0].ID, "lotId": lotB.ID}}}, &s1)
	if it := s1.Items[0]; len(it.Lots) != 1 || it.Lots[0].LotID != lotB.ID || it.Lots[0].Quantity != "12" || it.Missing != nil {
		t.Fatalf("separated from lot read: %+v", s1)
	}

	// --- Entrega direta sem estoque suficiente: sai o que tem, o resto fica faltando -----------
	var s2 saleR
	seller.expect(http.StatusCreated, "POST", "/sales", order("25"), &s2)
	seller.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/status", s2.ID), map[string]any{"action": "deliver", "version": s2.Version}, &s2)
	if it := s2.Items[0]; len(it.Lots) != 2 || it.Missing == nil || *it.Missing != "7" {
		t.Fatalf("delivered with shortfall: %+v", s2)
	}

	// --- Cancelar a venda separada devolve ao lote ---------------------------------------
	seller.expect(http.StatusOK, "POST", path, map[string]any{"action": "cancel", "reason": "Desistiu", "version": s1.Version}, nil)
	var b lotResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/lots/%d", lotB.ID), nil, &b)
	// 20 − 12 (venda 1) − 8 (venda 2) + 12 (cancelada) = 12
	if b.Balance != "12" {
		t.Fatalf("after cancel: %+v", b)
	}

	// --- Balcão: entregue na hora já tira do estoque ---------------------------------------
	counter := map[string]any{"channel": "counter", "deliveryMode": "pickup", "deliverNow": true,
		"items": []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": "1", "unitPrice": "90.00"}}}
	seller.expect(http.StatusCreated, "POST", "/sales", counter, nil)

	// --- Perda, contagem, troca de local --------------------------------------------------
	lb := fmt.Sprintf("/stock/lots/%d", lotB.ID)
	if st, _ := admin.raw("POST", lb+"/loss", map[string]any{"quantity": "50", "reason": "damaged"}); st != http.StatusUnprocessableEntity {
		t.Fatalf("loss above balance: %d", st)
	}
	admin.expect(http.StatusOK, "POST", lb+"/loss", map[string]any{"quantity": "2", "reason": "damaged", "notes": "caiu da pilha"}, &b)
	admin.expect(http.StatusOK, "POST", lb+"/count", map[string]any{"counted": "8"}, &b) // 11 − 2 = 9; contou 8
	if b.Balance != "8" {
		t.Fatalf("after loss and count: %+v", b)
	}
	kinds := []string{}
	for _, m := range b.Movements {
		kinds = append(kinds, m.Kind+":"+m.Quantity)
	}
	if strings.Join(kinds, " ") != "entry:20 sale:-12 sale:-8 sale_return:12 sale:-1 loss:-2 adjustment:-1" {
		t.Fatalf("movements: %v", kinds)
	}
	var cam struct {
		ID int64 `json:"id"`
	}
	admin.expect(http.StatusCreated, "POST", "/stock-locations", map[string]any{"name": "Câmara do estoque", "kind": "cold_room"}, &cam)
	admin.expect(http.StatusOK, "PUT", lb+"/location", map[string]any{"locationId": cam.ID, "version": b.Version}, &b)
	if b.Location.ID != cam.ID {
		t.Fatalf("moved: %+v", b)
	}
	if st, _ := admin.raw("PUT", lb+"/location", map[string]any{"locationId": cam.ID, "version": b.Version - 1}); st != http.StatusConflict {
		t.Fatalf("stale move: %d", st)
	}

	// --- Resumo, histórico, permissões ------------------------------------------------------
	var byProduct struct {
		Items []struct {
			Product struct {
				ID int64 `json:"id"`
			} `json:"product"`
			Balance string `json:"balance"`
			State   string `json:"state"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/stock/products", nil, &byProduct)
	if byProduct.Items[0].Product.ID != tomato.ID || byProduct.Items[0].Balance != "8" {
		t.Fatalf("by product: %+v", byProduct.Items)
	}
	var h historyResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/audit/lot/%d", lotB.ID), nil, &h)
	if len(h.Events) < 5 {
		t.Fatalf("lot history: %d", len(h.Events))
	}
	seller.expect(http.StatusForbidden, "POST", "/stock/entries", map[string]any{"supplierId": direct.ID, "lines": []map[string]any{{"productId": tomato.ID, "quantity": "1"}}}, nil)
	seller.expect(http.StatusForbidden, "POST", lb+"/loss", map[string]any{"quantity": "1", "reason": "other"}, nil)

	// --- Cores do dia: todos veem, quem edita o estoque muda --------------------------------
	var colors struct {
		Items []struct {
			Weekday, Name, Color string
		} `json:"items"`
	}
	seller.expect(http.StatusOK, "GET", "/stock/day-colors", nil, &colors)
	if len(colors.Items) != 7 || colors.Items[1].Weekday != "monday" || colors.Items[1].Name != "vermelho" {
		t.Fatalf("day colors: %+v", colors)
	}
	monday := map[string]any{"items": []map[string]any{{"weekday": "monday", "name": "rosa", "color": "#EC4899"}}}
	seller.expect(http.StatusForbidden, "PUT", "/stock/day-colors", monday, nil)
	if st, _ := admin.raw("PUT", "/stock/day-colors", map[string]any{"items": []map[string]any{{"weekday": "monday", "name": "rosa", "color": "rosa"}}}); st != http.StatusUnprocessableEntity {
		t.Fatalf("bad color: %d", st)
	}
	admin.expect(http.StatusOK, "PUT", "/stock/day-colors", monday, &colors)
	if colors.Items[1].Name != "rosa" || colors.Items[1].Color != "#ec4899" {
		t.Fatalf("changed: %+v", colors.Items[1])
	}
	admin.expect(http.StatusOK, "PUT", "/stock/day-colors", map[string]any{"items": []map[string]any{{"weekday": "monday", "name": "vermelho", "color": "#dc2626"}}}, nil)
}
