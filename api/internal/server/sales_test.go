package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type saleResp struct {
	ID       int64 `json:"id"`
	Number   int64 `json:"number"`
	Customer *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"customer"`
	Status       string                 `json:"status"`
	Subtotal     string                 `json:"subtotal"`
	Discount     string                 `json:"discount"`
	Total        string                 `json:"total"`
	Salesperson  *string                `json:"salesperson"`
	PaymentTerm  *struct{ Name string } `json:"paymentTerm"`
	CancelReason *string                `json:"cancelReason"`
	Actions      []string               `json:"actions"`
	Editable     bool                   `json:"editable"`
	Version      int32                  `json:"version"`
	Items        []struct {
		ProductName   string  `json:"productName"`
		UnitLabel     string  `json:"unitLabel"`
		StockQuantity *string `json:"stockQuantity"`
		Gross         string  `json:"gross"`
		Total         string  `json:"total"`
	} `json:"items"`
	Installments []struct {
		Number  int    `json:"number"`
		DueDate string `json:"dueDate"`
		Amount  string `json:"amount"`
		Method  string `json:"method"`
	} `json:"installments"`
}

func TestIntegrationSales(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	ctx := t.Context()
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	// Produtos: banana em caixa de 20 kg (vende a quilo) e ovo em unidade com bandeja de 30.
	var banana, ovo struct {
		ID         int64 `json:"id"`
		Packagings []struct {
			ID int64 `json:"id"`
		} `json:"packagings"`
	}
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{
		"name": "Banana", "variety": "Prata", "category": "fruit", "stockUnit": "box", "nominalWeightKg": "20", "sellsByWeight": true,
	}, &banana)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{
		"name": "Ovo", "category": "egg", "stockUnit": "unit", "packagings": []map[string]any{{"name": "Bandeja 30", "quantity": "30"}},
	}, &ovo)
	var cust, other idResp
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Restaurante do Zé"}, &cust)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Mercado Bloqueado"}, &other)
	// A condição do teste pode ter ficado de uma rodada anterior.
	if _, err := env.pool.Exec(ctx, "DELETE FROM payment_terms WHERE days = '{13,26,39}'"); err != nil {
		t.Fatal(err)
	}
	var term struct {
		ID int64 `json:"id"`
	}
	admin.expect(http.StatusCreated, "POST", "/payment-terms", map[string]any{"days": []int{13, 26, 39}}, &term)
	// O cliente compra em 13/26/39 por padrão.
	if _, err := env.pool.Exec(ctx, "UPDATE customers SET default_payment_term_id = $1 WHERE party_id = $2", term.ID, cust.ID); err != nil {
		t.Fatal(err)
	}

	order := map[string]any{
		"customerId": cust.ID, "channel": "phone", "deliveryMode": "delivery", "deliveryDate": day(1),
		"items": []map[string]any{
			{"productId": banana.ID, "unitKind": "stock", "quantity": "3", "unitPrice": "90.00"},
			{"productId": banana.ID, "unitKind": "kg", "quantity": "10", "unitPrice": "4.50"},
			{"productId": ovo.ID, "unitKind": "packaging", "packagingId": ovo.Packagings[0].ID, "quantity": "2", "unitPrice": "21.00", "discount": "2.00"},
		},
	}

	// --- Pedido por telefone, parcelas da condição do cliente ------------------------------
	var s saleResp
	admin.expect(http.StatusCreated, "POST", "/sales", order, &s)
	if s.Number != 1 || s.Status != "confirmed" || s.Subtotal != "357.00" || s.Discount != "2.00" || s.Total != "355.00" ||
		s.PaymentTerm == nil || s.PaymentTerm.Name != "13/26/39" || len(s.Installments) != 3 ||
		s.Installments[0].Amount != "118.34" || s.Installments[0].Method != "credit" || s.Installments[0].DueDate != day(13) ||
		!s.Editable || !slices.Equal(s.Actions, []string{"separate", "deliver", "cancel"}) || s.Salesperson == nil {
		t.Fatalf("created: %+v", s)
	}
	if it := s.Items[1]; it.UnitLabel != "kg" || it.StockQuantity == nil || *it.StockQuantity != "0.5" {
		t.Fatalf("kg item: %+v", it)
	}
	if it := s.Items[2]; it.UnitLabel != "Bandeja 30" || *it.StockQuantity != "60" || it.Total != "40.00" || it.ProductName != "Ovo" {
		t.Fatalf("packaging item: %+v", it)
	}

	// --- Regras --------------------------------------------------------------------------
	if _, err := env.pool.Exec(ctx, "UPDATE customers SET status = 'blocked', blocked_reason = 'Calote' WHERE party_id = $1", other.ID); err != nil {
		t.Fatal(err)
	}
	bad := func(name string, change func(m map[string]any), want string) {
		t.Helper()
		m := map[string]any{}
		for k, v := range order {
			m[k] = v
		}
		change(m)
		if st, out := admin.raw("POST", "/sales", m); st != http.StatusUnprocessableEntity || !strings.Contains(out, want) {
			t.Fatalf("%s: %d %s", name, st, out)
		}
	}
	bad("cliente bloqueado", func(m map[string]any) { m["customerId"] = other.ID }, "blocked")
	bad("sem cliente fora do balcão", func(m map[string]any) { delete(m, "customerId") }, "only counter")
	bad("ovo a quilo", func(m map[string]any) {
		m["items"] = []map[string]any{{"productId": ovo.ID, "unitKind": "kg", "quantity": "1", "unitPrice": "1.00"}}
	}, "not sold by kg")
	bad("embalagem de outro produto", func(m map[string]any) {
		m["items"] = []map[string]any{{"productId": banana.ID, "unitKind": "packaging", "packagingId": ovo.Packagings[0].ID, "quantity": "1", "unitPrice": "1.00"}}
	}, "packaging not found")
	bad("parcelas que não fecham", func(m map[string]any) {
		m["installments"] = []map[string]any{{"dueDate": day(0), "amount": "100.00", "method": "pix"}}
	}, "add up to")

	// Desconto acima do limite do vendedor (5%).
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "vend@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "vend@test.com", "password": "senha-vend-123"}, nil)
	counter := map[string]any{
		"channel": "counter", "deliveryMode": "pickup", "deliverNow": true,
		"items":        []map[string]any{{"productId": banana.ID, "unitKind": "stock", "quantity": "1", "unitPrice": "100.00", "discount": "6.00"}},
		"installments": []map[string]any{{"dueDate": day(0), "amount": "94.00", "method": "pix"}},
	}
	if st, out := seller.raw("POST", "/sales", counter); st != http.StatusUnprocessableEntity || !strings.Contains(out, "above your limit") {
		t.Fatalf("seller discount: %d %s", st, out)
	}
	// Com 5%: venda de balcão, sem cliente, já entregue.
	counter["items"].([]map[string]any)[0]["discount"] = "5.00"
	counter["installments"].([]map[string]any)[0]["amount"] = "95.00"
	var c saleResp
	seller.expect(http.StatusCreated, "POST", "/sales", counter, &c)
	if c.Number != 2 || c.Status != "delivered" || c.Customer != nil || len(c.Actions) != 0 || c.Installments[0].Method != "pix" {
		t.Fatalf("counter sale: %+v", c)
	}
	// O administrador não tem limite.
	counter["items"].([]map[string]any)[0]["discount"] = "50.00"
	counter["installments"].([]map[string]any)[0]["amount"] = "50.00"
	admin.expect(http.StatusCreated, "POST", "/sales", counter, nil)

	// --- Alterar, separar, entregar ------------------------------------------------------
	path := fmt.Sprintf("/sales/%d", s.ID)
	upd := map[string]any{}
	for k, v := range order {
		upd[k] = v
	}
	upd["items"] = order["items"].([]map[string]any)[:1]
	upd["version"] = s.Version
	admin.expect(http.StatusOK, "PUT", path, upd, &s)
	if s.Total != "270.00" || len(s.Items) != 1 || len(s.Installments) != 3 || s.Installments[0].Amount != "90.00" {
		t.Fatalf("updated: %+v", s)
	}
	admin.expect(http.StatusOK, "POST", path+"/status", map[string]any{"action": "separate", "version": s.Version}, &s)
	if s.Status != "separated" || s.Editable {
		t.Fatalf("separated: %+v", s)
	}
	upd["version"] = s.Version
	if st, out := admin.raw("PUT", path, upd); st != http.StatusConflict || !strings.Contains(out, "can no longer be changed") {
		t.Fatalf("edit after separate: %d %s", st, out)
	}
	if st, _ := admin.raw("POST", path+"/status", map[string]any{"action": "deliver", "version": s.Version - 1}); st != http.StatusConflict {
		t.Fatalf("stale: %d", st)
	}
	admin.expect(http.StatusOK, "POST", path+"/status", map[string]any{"action": "deliver", "version": s.Version}, &s)
	if st, out := admin.raw("POST", path+"/status", map[string]any{"action": "cancel", "reason": "desistiu", "version": s.Version}); st != http.StatusConflict ||
		!strings.Contains(out, "return") {
		t.Fatalf("cancel delivered: %d %s", st, out)
	}

	// --- Cancelar um pedido ---------------------------------------------------------------
	var s3 saleResp
	admin.expect(http.StatusCreated, "POST", "/sales", order, &s3)
	p3 := fmt.Sprintf("/sales/%d/status", s3.ID)
	if st, _ := admin.raw("POST", p3, map[string]any{"action": "cancel", "version": s3.Version}); st != http.StatusUnprocessableEntity {
		t.Fatalf("cancel without reason: %d", st)
	}
	admin.expect(http.StatusOK, "POST", p3, map[string]any{"action": "cancel", "reason": "Cliente desistiu", "version": s3.Version}, &s3)
	if s3.Status != "cancelled" || s3.CancelReason == nil {
		t.Fatalf("cancelled: %+v", s3)
	}

	// --- Lista, histórico, permissões -----------------------------------------------------
	var list struct {
		Items []saleResp `json:"items"`
		Total int64      `json:"total"`
		Sum   string     `json:"sum"`
	}
	admin.expect(http.StatusOK, "GET", "/sales?search=z%C3%A9", nil, &list)
	if list.Total != 2 || list.Sum != "270.00" || list.Items[0].ID != s3.ID {
		t.Fatalf("list: %+v", list)
	}
	var h historyResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/audit/sale/%d", s.ID), nil, &h)
	if len(h.Events) < 4 {
		t.Fatalf("sale history: %d events", len(h.Events))
	}
	seller.expect(http.StatusOK, "GET", "/sales", nil, nil)
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Conferente", "email": "conf@test.com", "roleId": roleID(t, env.pool, "checker"), "password": "senha-conf-123",
	}, nil)
	checker := newClient(t, env.srv.URL)
	checker.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "conf@test.com", "password": "senha-conf-123"}, nil)
	checker.expect(http.StatusOK, "GET", "/sales", nil, nil)
	checker.expect(http.StatusForbidden, "POST", "/sales", order, nil)
}
