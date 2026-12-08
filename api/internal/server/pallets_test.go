package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// 9.7: controle de pallets (resposta 1.12 do box).
func TestIntegrationPallets(t *testing.T) {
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

	var prod, cust, sup idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Caqui", "category": "fruit", "stockUnit": "box"}, &prod)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Mercado Bom"}, &cust)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "individual", "legalName": "Sítio Bom"}, &sup)
	var sale struct {
		ID     int64 `json:"id"`
		Number int64 `json:"number"`
	}
	admin.expect(http.StatusCreated, "POST", "/sales", map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "delivery",
		"items": []map[string]any{{"productId": prod.ID, "unitKind": "stock", "quantity": "60", "unitPrice": "50.00"}}}, &sale)

	type movR struct {
		ID         int64   `json:"id"`
		PartyID    int64   `json:"partyId"`
		Kind       string  `json:"kind"`
		Quantity   int32   `json:"quantity"`
		SaleNumber *int64  `json:"saleNumber"`
		CreatedBy  *string `json:"createdBy"`
	}
	// Saiu com a venda: o cliente vem da venda.
	var m1 movR
	admin.expect(http.StatusCreated, "POST", "/pallets/movements", map[string]any{"kind": "lent", "quantity": 3, "saleId": sale.ID}, &m1)
	if m1.PartyID != cust.ID || m1.SaleNumber == nil || *m1.SaleNumber != sale.Number || m1.CreatedBy == nil {
		t.Fatalf("lent: %+v", m1)
	}
	admin.expect(http.StatusCreated, "POST", "/pallets/movements", map[string]any{"partyId": cust.ID, "kind": "returned", "quantity": 1}, nil)
	admin.expect(http.StatusCreated, "POST", "/pallets/movements", map[string]any{"partyId": sup.ID, "kind": "received", "quantity": 5}, nil)
	admin.expect(http.StatusCreated, "POST", "/pallets/movements", map[string]any{"partyId": sup.ID, "kind": "given_back", "quantity": 2}, nil)

	for name, c := range map[string]struct {
		body map[string]any
		msg  string
	}{
		"cliente como fornecedor": {map[string]any{"partyId": cust.ID, "kind": "received", "quantity": 1}, "not a supplier"},
		"fornecedor como cliente": {map[string]any{"partyId": sup.ID, "kind": "lent", "quantity": 1}, "not a customer"},
		"venda de outro":          {map[string]any{"partyId": sup.ID, "kind": "lent", "quantity": 1, "saleId": sale.ID}, "another customer"},
		"venda com fornecedor":    {map[string]any{"partyId": sup.ID, "kind": "received", "quantity": 1, "saleId": sale.ID}, "only pallets of a customer"},
		"sem ninguém":             {map[string]any{"kind": "lent", "quantity": 1}, "choose the customer"},
		"data futura":             {map[string]any{"partyId": cust.ID, "kind": "lent", "quantity": 1, "occurredOn": day(1)}, "future"},
	} {
		if st, out := admin.raw("POST", "/pallets/movements", c.body); st != http.StatusUnprocessableEntity || !strings.Contains(out, c.msg) {
			t.Fatalf("%s: %d %s", name, st, out)
		}
	}
	// Vendedor vê, não lança.
	if st, _ := seller.raw("POST", "/pallets/movements", map[string]any{"partyId": cust.ID, "kind": "lent", "quantity": 1}); st != http.StatusForbidden {
		t.Fatalf("seller creates: %d", st)
	}

	type balR struct {
		Items []struct {
			PartyID      int64 `json:"partyId"`
			WithCustomer int32 `json:"withCustomer"`
			OwedSupplier int32 `json:"owedSupplier"`
		} `json:"items"`
		WithCustomers int32 `json:"withCustomers"`
		OwedSuppliers int32 `json:"owedSuppliers"`
	}
	var bal balR
	seller.expect(http.StatusOK, "GET", "/pallets/balances", nil, &bal)
	if len(bal.Items) != 2 || bal.WithCustomers != 2 || bal.OwedSuppliers != 3 {
		t.Fatalf("balances: %+v", bal)
	}

	// Lançamento errado: cancela (não apaga) e sai do saldo.
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/pallets/movements/%d/cancel", m1.ID), map[string]any{"reason": "eram 2, não 3"}, nil)
	if st, _ := admin.raw("POST", fmt.Sprintf("/pallets/movements/%d/cancel", m1.ID), map[string]any{"reason": "de novo"}); st != http.StatusConflict {
		t.Fatalf("cancel twice: %d", st)
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/pallets/balances?partyId=%d", cust.ID), nil, &bal)
	if len(bal.Items) != 1 || bal.Items[0].WithCustomer != -1 {
		t.Fatalf("after cancel: %+v", bal)
	}
	var movs struct {
		Items []struct {
			ID          int64   `json:"id"`
			CancelledAt *string `json:"cancelledAt"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/pallets/movements?saleId=%d", sale.ID), nil, &movs)
	if len(movs.Items) != 1 || movs.Items[0].CancelledAt == nil {
		t.Fatalf("sale movements: %+v", movs)
	}
}
