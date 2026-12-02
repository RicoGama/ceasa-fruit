package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type webOrderResp struct {
	ID             int64   `json:"id"`
	Status         string  `json:"status"`
	RejectReason   *string `json:"rejectReason"`
	SaleID         *int64  `json:"saleId"`
	SaleNumber     *int64  `json:"saleNumber"`
	ItemCount      int32   `json:"itemCount"`
	UnpricedCount  int32   `json:"unpricedCount"`
	EstimatedTotal string  `json:"estimatedTotal"`
	DecidedBy      *string `json:"decidedBy"`
	Items          []struct {
		ProductName string  `json:"productName"`
		UnitLabel   string  `json:"unitLabel"`
		QuotedPrice *string `json:"quotedPrice"`
	} `json:"items"`
}

func TestIntegrationWebOrders(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	if _, err := env.pool.Exec(t.Context(), "TRUNCATE price_tables CASCADE"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var tomato, banana idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Tomate", "category": "vegetable", "stockUnit": "box"}, &tomato)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Banana", "category": "fruit", "stockUnit": "box"}, &banana)
	admin.expect(http.StatusOK, "PUT", "/prices/daily", map[string]any{"date": day(0), "prices": []map[string]any{
		{"productId": tomato.ID, "unitKind": "stock", "price": "100.00"},
	}}, nil)
	var table, custA, custB idResp
	admin.expect(http.StatusCreated, "POST", "/price-tables", map[string]any{"name": "Menos 10", "adjustmentPercent": "-10"}, &table)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Cliente A", "priceTableId": table.ID}, &custA)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Cliente B"}, &custB)
	a := portalLogin(t, env, admin, custA.ID, "a@pedido.com")
	b := portalLogin(t, env, admin, custB.ID, "b@pedido.com")

	items := []map[string]any{
		{"productId": tomato.ID, "unitKind": "stock", "quantity": "3"},
		{"productId": banana.ID, "unitKind": "stock", "quantity": "2"}, // sem preço hoje: pode pedir
	}
	order := func(c *client) webOrderResp {
		var o webOrderResp
		c.expect(http.StatusCreated, "POST", "/portal/orders", map[string]any{"deliveryMode": "delivery", "desiredDate": day(1), "notes": "Entregar cedo", "items": items}, &o)
		return o
	}

	// --- O cliente pede ----------------------------------------------------------------
	o1 := order(a)
	if o1.Status != "pending" || o1.ItemCount != 2 || o1.UnpricedCount != 1 || o1.EstimatedTotal != "270.00" ||
		o1.Items[0].QuotedPrice == nil || *o1.Items[0].QuotedPrice != "90.00" || o1.Items[1].QuotedPrice != nil || o1.Items[0].UnitLabel != "caixa" {
		t.Fatalf("order: %+v", o1)
	}
	for name, body := range map[string]map[string]any{
		"data passada":        {"deliveryMode": "pickup", "desiredDate": day(-1), "items": items},
		"quantidade zero":     {"deliveryMode": "pickup", "items": []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": "0"}}},
		"produto inexistente": {"deliveryMode": "pickup", "items": []map[string]any{{"productId": 999999, "unitKind": "stock", "quantity": "1"}}},
		"forma que não vende": {"deliveryMode": "pickup", "items": []map[string]any{{"productId": tomato.ID, "unitKind": "kg", "quantity": "1"}}},
	} {
		if st, out := a.raw("POST", "/portal/orders", body); st != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", name, st, out)
		}
	}
	// O outro cliente não vê.
	b.expect(http.StatusNotFound, "GET", fmt.Sprintf("/portal/orders/%d", o1.ID), nil, nil)
	b.expect(http.StatusNotFound, "POST", fmt.Sprintf("/portal/orders/%d/cancel", o1.ID), nil, nil)

	// --- O box vê o pendente --------------------------------------------------------------
	var list struct {
		Items   []webOrderResp `json:"items"`
		Pending int64          `json:"pending"`
	}
	admin.expect(http.StatusOK, "GET", "/web-orders", nil, &list)
	if list.Pending != 1 || len(list.Items) != 1 {
		t.Fatalf("staff list: %+v", list)
	}

	// --- Recusar, com o motivo, e o cliente fica sabendo ----------------------------------
	admin.expect(http.StatusUnprocessableEntity, "POST", fmt.Sprintf("/web-orders/%d/reject", o1.ID), map[string]any{"reason": "x"}, nil)
	var rej webOrderResp
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/web-orders/%d/reject", o1.ID), map[string]any{"reason": "Sem banana hoje"}, &rej)
	if rej.Status != "rejected" || rej.DecidedBy == nil {
		t.Fatalf("rejected: %+v", rej)
	}
	msg := env.mailer.waitFor(t, "a@pedido.com", fmt.Sprintf("Pedido nº %d não confirmado", o1.ID))
	if !strings.Contains(msg.Text, "Sem banana hoje") {
		t.Fatalf("reject email: %s", msg.Text)
	}
	var seen webOrderResp
	a.expect(http.StatusOK, "GET", fmt.Sprintf("/portal/orders/%d", o1.ID), nil, &seen)
	if seen.Status != "rejected" || seen.RejectReason == nil || *seen.RejectReason != "Sem banana hoje" || seen.DecidedBy != nil {
		t.Fatalf("customer sees: %+v", seen)
	}
	a.expect(http.StatusConflict, "POST", fmt.Sprintf("/portal/orders/%d/cancel", o1.ID), nil, nil)

	// --- O cliente cancela outro antes da decisão ------------------------------------------
	o2 := order(a)
	a.expect(http.StatusOK, "POST", fmt.Sprintf("/portal/orders/%d/cancel", o2.ID), nil, &seen)
	if seen.Status != "cancelled" {
		t.Fatalf("cancelled: %+v", seen)
	}
	admin.expect(http.StatusConflict, "POST", fmt.Sprintf("/web-orders/%d/reject", o2.ID), map[string]any{"reason": "Tarde"}, nil)

	// --- Confirmar = lançar a venda ligada ao pedido ----------------------------------------
	o3 := order(a)
	saleBody := func(customer, orderID int64) map[string]any {
		return map[string]any{
			"customerId": customer, "channel": "website", "deliveryMode": "delivery", "deliveryDate": day(1), "webOrderId": orderID,
			"items": []map[string]any{
				{"productId": tomato.ID, "unitKind": "stock", "quantity": "3", "unitPrice": "90.00"},
				{"productId": banana.ID, "unitKind": "stock", "quantity": "2", "unitPrice": "40.00"}, // o box definiu o preço
			},
		}
	}
	// Venda para outro cliente não confirma o pedido (e nada é gravado).
	if st, out := admin.raw("POST", "/sales", saleBody(custB.ID, o3.ID)); st != http.StatusUnprocessableEntity || !strings.Contains(out, "customer of the web order") {
		t.Fatalf("sale for another customer: %d %s", st, out)
	}
	if n := countRows(t, env, "SELECT count(*) FROM sales"); n != 0 {
		t.Fatalf("sale saved even though the order check failed: %d", n)
	}
	var sale idResp
	admin.expect(http.StatusCreated, "POST", "/sales", saleBody(custA.ID, o3.ID), &sale)
	a.expect(http.StatusOK, "GET", fmt.Sprintf("/portal/orders/%d", o3.ID), nil, &seen)
	if seen.Status != "accepted" || seen.SaleID == nil || *seen.SaleID != sale.ID || seen.SaleNumber == nil {
		t.Fatalf("accepted: %+v", seen)
	}
	env.mailer.waitFor(t, "a@pedido.com", fmt.Sprintf("Pedido nº %d confirmado", o3.ID))
	// A venda aparece em "minhas compras".
	a.expect(http.StatusOK, "GET", fmt.Sprintf("/portal/purchases/%d", sale.ID), nil, nil)
	// O mesmo pedido não confirma duas vendas.
	if st, out := admin.raw("POST", "/sales", saleBody(custA.ID, o3.ID)); st != http.StatusConflict {
		t.Fatalf("second sale for the same order: %d %s", st, out)
	}
	admin.expect(http.StatusOK, "GET", "/web-orders?status=pending", nil, &list)
	if list.Pending != 0 || len(list.Items) != 0 {
		t.Fatalf("still pending: %+v", list)
	}
	// Histórico do pedido.
	var h historyResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/audit/web_order/%d", o3.ID), nil, &h)
	if len(h.Events) < 2 {
		t.Fatalf("history: %d events", len(h.Events))
	}
	// Sem login do portal: nada.
	admin.expect(http.StatusUnauthorized, "POST", "/portal/orders", map[string]any{"deliveryMode": "pickup", "items": items}, nil)
}
