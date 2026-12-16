package server

import (
	"fmt"
	"net/http"
	"testing"
)

func TestIntegrationPurchases(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "vend@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-teste-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "vend@test.com", "password": "senha-teste-123"}, nil)

	var tomato, banana, sup, other, cust idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Tomate", "category": "vegetable", "stockUnit": "box"}, &tomato)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Banana", "category": "fruit", "stockUnit": "box"}, &banana)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "company", "legalName": "Fazenda Boa"}, &sup)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "company", "legalName": "Outro Sítio"}, &other)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "legalName": "Mercado"}, &cust)

	// O vendedor não compra.
	if st, _ := seller.raw("GET", "/purchases", nil); st != http.StatusForbidden {
		t.Fatalf("seller sees purchases: %d", st)
	}

	type orderR struct {
		ID       int64  `json:"id"`
		Code     string `json:"code"`
		Status   string `json:"status"`
		Total    string `json:"total"`
		Editable bool   `json:"editable"`
		Version  int32  `json:"version"`
		Lines    []struct {
			ID       int64  `json:"id"`
			Received string `json:"received"`
			Pending  string `json:"pending"`
		} `json:"lines"`
		Entries []struct {
			ID int64 `json:"id"`
		} `json:"entries"`
	}
	var po orderR
	admin.expect(http.StatusCreated, "POST", "/purchases", map[string]any{"supplierId": sup.ID, "expectedOn": day(1),
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "20", "unitCost": "50.00"}, {"productId": banana.ID, "quantity": "10"}}}, &po)
	if po.Status != "open" || po.Total != "1000.00" || !po.Editable || po.Code != fmt.Sprintf("PC%d", po.ID) {
		t.Fatalf("created: %+v", po)
	}
	if st, _ := admin.raw("POST", "/purchases", map[string]any{"supplierId": sup.ID,
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "1"}, {"productId": tomato.ID, "quantity": "2"}}}); st != http.StatusUnprocessableEntity {
		t.Fatalf("repeated product: %d", st)
	}
	// Alterar antes de chegar.
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/purchases/%d", po.ID), map[string]any{"supplierId": sup.ID, "version": po.Version,
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "20", "unitCost": "50.00"}, {"productId": banana.ID, "quantity": "12"}}}, &po)

	// Chega parte: a entrada ligada ao pedido liga cada lote à linha do produto.
	if st, _ := admin.raw("POST", "/stock/entries", map[string]any{"supplierId": other.ID, "purchaseOrderId": po.ID,
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "1"}}}); st != http.StatusUnprocessableEntity {
		t.Fatalf("entry from another supplier: %d", st)
	}
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{"supplierId": sup.ID, "purchaseOrderId": po.ID,
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "15"}, {"productId": banana.ID, "quantity": "12"}}}, nil)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/purchases/%d", po.ID), nil, &po)
	if po.Status != "partial" || po.Editable || po.Lines[0].Received != "15" || po.Lines[0].Pending != "5" || po.Lines[1].Pending != "0" || len(po.Entries) != 1 {
		t.Fatalf("partial: %+v", po)
	}
	if st, _ := admin.raw("PUT", fmt.Sprintf("/purchases/%d", po.ID), map[string]any{"supplierId": sup.ID, "version": po.Version,
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "1"}}}); st != http.StatusConflict {
		t.Fatalf("change after arrival: %d", st)
	}
	var list struct {
		Items []struct {
			ID           int64  `json:"id"`
			Status       string `json:"status"`
			PendingLines int32  `json:"pendingLines"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/purchases?status=pending", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Status != "partial" || list.Items[0].PendingLines != 1 {
		t.Fatalf("pending list: %+v", list)
	}

	// --- Reposição: vendeu 8 de tomate; livres 15−8; 5 pedidos e não chegaram --------------------
	if st, out := admin.raw("POST", "/sales", map[string]any{"customerId": cust.ID, "channel": "counter", "deliveryMode": "pickup", "deliverNow": true,
		"items": []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": "8", "unitPrice": "90.00"}}}); st != http.StatusCreated {
		t.Fatalf("sale: %d %s", st, out)
	}
	admin.expect(http.StatusCreated, "POST", "/sales", map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "pickup",
		"items": []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": "4", "unitPrice": "90.00"}}}, nil)
	var rep struct {
		Items []struct {
			Product struct {
				ID int64 `json:"id"`
			} `json:"product"`
			PerDay, Free, Reserved, Ordered, Suggested string
			Supplier                                   *struct {
				ID int64 `json:"id"`
			} `json:"supplier"`
		} `json:"items"`
	}
	// 8 vendidas em 2 dias = 4/dia × 3 dias = 12; + 4 reservadas − 7 livres − 5 pedidas = 4
	admin.expect(http.StatusOK, "GET", "/purchases/replenishment?days=3&lookback=2", nil, &rep)
	if len(rep.Items) != 1 || rep.Items[0].Product.ID != tomato.ID || rep.Items[0].PerDay != "4" || rep.Items[0].Free != "7" ||
		rep.Items[0].Reserved != "4" || rep.Items[0].Ordered != "5" || rep.Items[0].Suggested != "4" || rep.Items[0].Supplier == nil || rep.Items[0].Supplier.ID != sup.ID {
		t.Fatalf("replenishment: %+v", rep)
	}

	// --- Fechar com pendência: o que faltava deixa de contar como pedido ---------------------
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/purchases/%d/close", po.ID), map[string]any{"reason": "Não tem mais tomate", "version": po.Version}, &po)
	if po.Status != "closed" {
		t.Fatalf("closed: %+v", po)
	}
	admin.expect(http.StatusOK, "GET", "/purchases/replenishment?days=3&lookback=2", nil, &rep)
	if rep.Items[0].Ordered != "0" || rep.Items[0].Suggested != "9" {
		t.Fatalf("after close: %+v", rep)
	}
	if st, _ := admin.raw("POST", "/stock/entries", map[string]any{"supplierId": sup.ID, "purchaseOrderId": po.ID,
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "1"}}}); st != http.StatusUnprocessableEntity {
		t.Fatalf("entry on closed order: %d", st)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/purchases/%d/reopen", po.ID), map[string]any{"version": po.Version}, &po)
	if po.Status != "partial" {
		t.Fatalf("reopened: %+v", po)
	}

	// Cancelar só antes de chegar.
	if st, _ := admin.raw("POST", fmt.Sprintf("/purchases/%d/close", po.ID), map[string]any{"reason": "x", "cancel": true, "version": po.Version}); st != http.StatusConflict {
		t.Fatalf("cancel after arrival: %d", st)
	}
	var po2 orderR
	admin.expect(http.StatusCreated, "POST", "/purchases", map[string]any{"supplierId": other.ID, "lines": []map[string]any{{"productId": banana.ID, "quantity": "3"}}}, &po2)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/purchases/%d/close", po2.ID), map[string]any{"reason": "Pedi errado", "cancel": true, "version": po2.Version}, &po2)
	if po2.Status != "cancelled" {
		t.Fatalf("cancelled: %+v", po2)
	}
	if st, _ := admin.raw("POST", fmt.Sprintf("/purchases/%d/reopen", po2.ID), map[string]any{"version": po2.Version}); st != http.StatusConflict {
		t.Fatalf("reopen cancelled: %d", st)
	}
}
