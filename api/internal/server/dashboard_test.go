package server

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/dashboard"
)

func TestDashboardPeriod(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	p, err := dashboard.PeriodOf("", d("2026-03-31"))
	if err != nil || p.From != d("2026-03-01") || p.To != d("2026-03-31") || p.PrevFrom != d("2026-02-01") || p.PrevTo != d("2026-02-28") {
		t.Fatalf("whole month: %+v %v", p, err)
	}
	p, _ = dashboard.PeriodOf("", d("2026-03-10")) // mês corrente: até hoje, contra os mesmos dias
	if p.To != d("2026-03-10") || p.PrevTo != d("2026-02-10") {
		t.Fatalf("month to date: %+v", p)
	}
	p, _ = dashboard.PeriodOf("2026-01", d("2026-03-10")) // mês passado: inteiro
	if p.To != d("2026-01-31") || p.PrevFrom != d("2025-12-01") || p.PrevTo != d("2025-12-31") {
		t.Fatalf("past month: %+v", p)
	}
}

func TestIntegrationDashboard(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var tomato, sup, cust idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Tomate", "category": "vegetable", "stockUnit": "box", "nominalWeightKg": "20"}, &tomato)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "company", "legalName": "Fazenda Boa"}, &sup)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "legalName": "Mercado"}, &cust)

	var entry struct {
		Lots []struct {
			ID int64 `json:"id"`
		} `json:"lots"`
	}
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{"supplierId": sup.ID, "receivedOn": day(0),
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "10", "unitCost": "50.00"}}}, &entry)
	admin.expect(http.StatusCreated, "POST", "/sales", map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "pickup",
		"items": []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": "3", "unitPrice": "90.00"}}}, nil)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/stock/lots/%d/loss", entry.Lots[0].ID), map[string]any{"quantity": "2", "reason": "damaged"}, nil)
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("source", "phone")
	_ = w.WriteField("senderName", "Seu Zé")
	_ = w.WriteField("body", "4 cx de tomate")
	_ = w.Close()
	req, _ := http.NewRequest(http.MethodPost, env.srv.URL+"/inbox", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := admin.http.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("inbox: %v %v", err, resp)
	}
	resp.Body.Close()

	var d struct {
		Quotes struct{ Open, Waiting, Received int64 }
		Sales  struct {
			Count         int64
			Total         struct{ Value string }
			AverageTicket string
		}
		Purchases struct {
			Total struct{ Value string }
			Kg    string
		}
		Losses struct {
			Total   struct{ Value string }
			Kg      string
			Reasons []struct{ Reason, Total string }
		}
		Stock struct {
			Lots  int64
			Kg    string
			Value string
			Fresh int64
		}
		Products []struct {
			Name                                    string
			SalesKg, PurchasesKg, LossesKg, StockKg string
		}
		Attention  struct{ InboxNew, Shortages int64 }
		OpenOrders []struct{ Who string }
	}
	admin.expect(http.StatusOK, "GET", "/dashboard", nil, &d)
	if d.Sales.Count != 1 || d.Sales.Total.Value != "270.00" || d.Sales.AverageTicket != "270.00" {
		t.Fatalf("sales: %+v", d.Sales)
	}
	if d.Purchases.Total.Value != "500.00" || d.Purchases.Kg != "200" {
		t.Fatalf("purchases: %+v", d.Purchases)
	}
	if d.Losses.Total.Value != "100.00" || d.Losses.Kg != "40" || len(d.Losses.Reasons) != 1 || d.Losses.Reasons[0].Reason != "damaged" {
		t.Fatalf("losses: %+v", d.Losses)
	}
	if d.Stock.Lots != 1 || d.Stock.Kg != "160" || d.Stock.Value != "400.00" || d.Stock.Fresh != 1 {
		t.Fatalf("stock: %+v", d.Stock)
	}
	if len(d.Products) != 1 || d.Products[0].SalesKg != "60" || d.Products[0].PurchasesKg != "200" || d.Products[0].LossesKg != "40" || d.Products[0].StockKg != "160" {
		t.Fatalf("products: %+v", d.Products)
	}
	if d.Quotes.Open != 1 || d.Quotes.Received != 1 || d.Quotes.Waiting != 0 || // lançado à mão: já fica com quem lançou
		len(d.OpenOrders) != 1 || d.OpenOrders[0].Who != "Seu Zé" {
		t.Fatalf("quotes: %+v %+v %+v", d.Quotes, d.Attention, d.OpenOrders)
	}

	// Outro box: as vendas, compras e estoque são por box.
	var unit idResp
	admin.expect(http.StatusCreated, "POST", "/units", map[string]any{"name": "Box 2"}, &unit)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/dashboard?unitId=%d", unit.ID), nil, &d)
	if d.Sales.Count != 0 || d.Purchases.Total.Value != "0.00" || d.Stock.Lots != 0 || len(d.Products) != 0 {
		t.Fatalf("other box: %+v %+v %+v", d.Sales, d.Purchases, d.Stock)
	}
	admin.expect(http.StatusUnprocessableEntity, "GET", "/dashboard?month=2099-01", nil, nil)

	// Sem a permissão: nada.
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "v@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "v@test.com", "password": "senha-vend-123"}, nil)
	seller.expect(http.StatusForbidden, "GET", "/dashboard", nil, nil)
}
