package server

import (
	"fmt"
	"net/http"
	"regexp"
	"testing"
)

// portalLogin dá acesso a um cliente, cria a senha pelo link do e-mail e entra.
func portalLogin(t *testing.T, env *integrationEnv, admin *client, customerID int64, email string) *client {
	t.Helper()
	admin.expect(http.StatusCreated, "POST", fmt.Sprintf("/customers/%d/portal-accounts", customerID), map[string]any{"name": "Comprador", "email": email}, nil)
	msg := env.mailer.waitFor(t, email, "Seu acesso à área do cliente")
	token := regexp.MustCompile(`token=([A-Za-z0-9]+)`).FindStringSubmatch(msg.Text)[1]
	c := newClient(t, env.srv.URL)
	c.expect(http.StatusNoContent, "POST", "/portal/auth/password/reset", map[string]any{"token": token, "password": "senha-cliente-1"}, nil)
	c.expect(http.StatusOK, "POST", "/portal/auth/login", map[string]any{"email": email, "password": "senha-cliente-1"}, nil)
	return c
}

type portalProductsResp struct {
	Date  string `json:"date"`
	Items []struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		Available bool   `json:"available"`
		Prices    []struct {
			UnitKind  string  `json:"unitKind"`
			UnitLabel string  `json:"unitLabel"`
			Price     *string `json:"price"`
		} `json:"prices"`
	} `json:"items"`
}

func (r portalProductsResp) price(t *testing.T, name, kind string) *string {
	t.Helper()
	for _, p := range r.Items {
		if p.Name == name {
			for _, f := range p.Prices {
				if f.UnitKind == kind {
					return f.Price
				}
			}
		}
	}
	t.Fatalf("%s/%s not in the catalog: %+v", name, kind, r.Items)
	return nil
}

func (r portalProductsResp) available(name string) bool {
	for _, p := range r.Items {
		if p.Name == name {
			return p.Available
		}
	}
	return false
}

func TestIntegrationPortalShop(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	if _, err := env.pool.Exec(t.Context(), "TRUNCATE price_tables CASCADE"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var tomato, banana, mango idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{
		"name": "Tomate", "category": "vegetable", "stockUnit": "box", "nominalWeightKg": "20", "sellsByWeight": true,
	}, &tomato)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Banana", "category": "fruit", "stockUnit": "box"}, &banana)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Manga", "category": "fruit", "stockUnit": "box"}, &mango)

	// Tomate tem preço hoje; banana só ontem; manga só na tabela do cliente.
	admin.expect(http.StatusOK, "PUT", "/prices/daily", map[string]any{"date": day(-1), "prices": []map[string]any{
		{"productId": banana.ID, "unitKind": "stock", "price": "30.00"},
	}}, nil)
	admin.expect(http.StatusOK, "PUT", "/prices/daily", map[string]any{"date": day(0), "prices": []map[string]any{
		{"productId": tomato.ID, "unitKind": "stock", "price": "100.00"},
		{"productId": tomato.ID, "unitKind": "kg", "price": "5.00"},
	}}, nil)
	var table idResp
	admin.expect(http.StatusCreated, "POST", "/price-tables", map[string]any{"name": "Atacado -10%", "adjustmentPercent": "-10", "items": []map[string]any{
		{"productId": mango.ID, "unitKind": "stock", "price": "50.00"},
	}}, &table)
	var withTable, plain idResp
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Atacadão", "priceTableId": table.ID}, &withTable)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Cliente Comum"}, &plain)

	// Estoque: só o tomate tem.
	var sup idResp
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "individual", "legalName": "Produtor"}, &sup)
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{
		"supplierId": sup.ID, "lines": []map[string]any{{"productId": tomato.ID, "quantity": "10"}},
	}, nil)

	a := portalLogin(t, env, admin, withTable.ID, "a@cliente.com")
	b := portalLogin(t, env, admin, plain.ID, "b@cliente.com")

	// --- Produtos com o preço de hoje para cada cliente --------------------------------
	var pa, pb portalProductsResp
	a.expect(http.StatusOK, "GET", "/portal/products", nil, &pa)
	b.expect(http.StatusOK, "GET", "/portal/products", nil, &pb)
	if pa.Date != day(0) {
		t.Fatalf("date: %s", pa.Date)
	}
	str := func(p *string) string {
		if p == nil {
			return "a confirmar"
		}
		return *p
	}
	for _, c := range []struct {
		got, want string
		what      string
	}{
		{str(pa.price(t, "Tomate", "stock")), "90.00", "tabela -10% sobre o preço do dia"},
		{str(pa.price(t, "Tomate", "kg")), "4.50", "kg com o ajuste"},
		{str(pa.price(t, "Manga", "stock")), "50.00", "preço próprio da tabela vale sem preço do dia"},
		{str(pa.price(t, "Banana", "stock")), "a confirmar", "preço de ontem não aparece"},
		{str(pb.price(t, "Tomate", "stock")), "100.00", "sem tabela: o preço do dia"},
		{str(pb.price(t, "Manga", "stock")), "a confirmar", "a tabela de um cliente não vaza para outro"},
	} {
		if c.got != c.want {
			t.Fatalf("%s: got %s, want %s", c.what, c.got, c.want)
		}
	}
	if !pa.available("Tomate") || pa.available("Banana") {
		t.Fatalf("availability: %+v", pa.Items)
	}
	var search portalProductsResp
	a.expect(http.StatusOK, "GET", "/portal/products?search=mang", nil, &search)
	if len(search.Items) != 1 || search.Items[0].Name != "Manga" {
		t.Fatalf("search: %+v", search.Items)
	}

	// --- Minhas compras: só as do próprio cliente --------------------------------------
	sale := func(customer int64, price string) int64 {
		var s idResp
		admin.expect(http.StatusCreated, "POST", "/sales", map[string]any{
			"customerId": customer, "channel": "phone", "deliveryMode": "pickup",
			"items": []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": "2", "unitPrice": price}},
			"installments": []map[string]any{
				{"dueDate": day(-2), "amount": "50.00", "method": "boleto"},
				{"dueDate": day(10), "amount": fmt.Sprintf("%d.00", 2*atoi(price)-50), "method": "boleto"},
			},
		}, &s)
		return s.ID
	}
	sa := sale(withTable.ID, "90")
	sb := sale(plain.ID, "100")

	var list struct {
		Items []struct {
			ID         int64   `json:"id"`
			Total      string  `json:"total"`
			ItemCount  int32   `json:"itemCount"`
			OpenAmount string  `json:"openAmount"`
			NextDue    *string `json:"nextDue"`
		} `json:"items"`
		Total        int64  `json:"total"`
		OpenTotal    string `json:"openTotal"`
		OverdueTotal string `json:"overdueTotal"`
	}
	a.expect(http.StatusOK, "GET", "/portal/purchases", nil, &list)
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != sa || list.Items[0].Total != "180.00" || list.Items[0].ItemCount != 1 ||
		list.OpenTotal != "180.00" || list.OverdueTotal != "50.00" || list.Items[0].NextDue == nil || *list.Items[0].NextDue != day(-2) {
		t.Fatalf("purchases A: %+v", list)
	}
	var detail struct {
		Items []struct {
			ProductName string `json:"productName"`
			UnitLabel   string `json:"unitLabel"`
			Total       string `json:"total"`
		} `json:"items"`
		Installments []struct {
			State     string `json:"state"`
			Remaining string `json:"remaining"`
		} `json:"installments"`
	}
	a.expect(http.StatusOK, "GET", fmt.Sprintf("/portal/purchases/%d", sa), nil, &detail)
	if len(detail.Items) != 1 || detail.Items[0].ProductName != "Tomate" || detail.Items[0].UnitLabel != "caixa" ||
		len(detail.Installments) != 2 || detail.Installments[0].State != "overdue" || detail.Installments[1].State != "open" {
		t.Fatalf("detail: %+v", detail)
	}
	// A compra do outro cliente não existe para A.
	a.expect(http.StatusNotFound, "GET", fmt.Sprintf("/portal/purchases/%d", sb), nil, nil)
	b.expect(http.StatusOK, "GET", "/portal/purchases", nil, &list)
	if list.Total != 1 || list.Items[0].ID != sb {
		t.Fatalf("purchases B: %+v", list)
	}
	// Sem login do portal: nada.
	admin.expect(http.StatusUnauthorized, "GET", "/portal/purchases", nil, nil)
	admin.expect(http.StatusUnauthorized, "GET", "/portal/products", nil, nil)
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}
