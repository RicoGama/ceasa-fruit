package server

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/price"
)

// Conciliação dos cartões: atrasado, marcar o que caiu (com ou sem
// diferença), desfazer, e quem pode.
func TestIntegrationCardReconciliation(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var prod, cust, acq idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Caqui", "category": "fruit", "stockUnit": "box"}, &prod)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Mercado Bom"}, &cust)
	admin.expect(http.StatusCreated, "POST", "/card-acquirers", map[string]any{"name": "Stone", "rates": []map[string]any{
		{"modality": "debit", "installments": 1, "feePercent": "1", "settlementDays": 1},
		{"modality": "credit", "installments": 1, "feePercent": "3", "settlementDays": 30},
	}}, &acq)
	type saleR struct {
		Installments []installmentResp `json:"installments"`
	}
	today := price.Today()
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }
	receive := func(amount, modality, on string) {
		t.Helper()
		var s saleR
		admin.expect(http.StatusCreated, "POST", "/sales", map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "pickup",
			"items": []map[string]any{{"productId": prod.ID, "unitKind": "stock", "quantity": "1", "unitPrice": amount}}}, &s)
		admin.expect(http.StatusCreated, "POST", fmt.Sprintf("/receivables/%d/receipts", s.Installments[0].ID), map[string]any{
			"amount": amount, "method": "card", "receivedOn": on, "card": map[string]any{"acquirerId": acq.ID, "modality": modality}}, nil)
	}
	receive("100.00", "debit", day(-10)) // caía ontem há 9 dias: atrasado (99,00)
	receive("200.00", "debit", day(-1))  // cai hoje (198,00)
	receive("300.00", "credit", day(0))  // cai em 30 dias (291,00)

	type item struct {
		ID         int64   `json:"id"`
		ExpectedOn string  `json:"expectedOn"`
		Amount     string  `json:"amount"`
		Status     string  `json:"status"`
		SettledOn  *string `json:"settledOn"`
		Difference *string `json:"difference"`
		SettledBy  *string `json:"settledBy"`
	}
	type listR struct {
		Items  []item `json:"items"`
		Totals struct {
			OverdueTotal  string `json:"overdueTotal"`
			OverdueCount  int    `json:"overdueCount"`
			UpcomingTotal string `json:"upcomingTotal"`
			SettledTotal  string `json:"settledTotal"`
			Differences   string `json:"differences"`
		} `json:"totals"`
	}
	list := func(q string) listR {
		t.Helper()
		var l listR
		admin.expect(http.StatusOK, "GET", "/card-settlements?"+q, nil, &l)
		return l
	}
	period := fmt.Sprintf("from=%s&to=%s", day(-30), day(60))
	l := list(period)
	if len(l.Items) != 3 || l.Items[0].Status != "overdue" || l.Items[1].Status != "pending" ||
		l.Totals.OverdueTotal != "99.00" || l.Totals.OverdueCount != 1 || l.Totals.UpcomingTotal != "489.00" {
		t.Fatalf("start: %+v", l)
	}
	if o := list("status=overdue"); len(o.Items) != 1 || o.Items[0].Amount != "99.00" {
		t.Fatalf("overdue filter: %+v", o.Items)
	}
	overdue, todayItem := l.Items[0], l.Items[1]

	// O atrasado caiu ontem, R$ 2,00 a menos; o de hoje caiu certo.
	var res struct {
		Updated int `json:"updated"`
	}
	admin.expect(http.StatusOK, "POST", "/card-settlements/settle", map[string]any{"settledOn": day(-1),
		"items": []map[string]any{{"id": overdue.ID, "amount": "97.00"}}, "notes": "tarifa extra"}, &res)
	admin.expect(http.StatusOK, "POST", "/card-settlements/settle", map[string]any{"items": []map[string]any{{"id": todayItem.ID}}}, &res)
	// Marcar de novo não muda nada; data futura é recusada.
	admin.expect(http.StatusOK, "POST", "/card-settlements/settle", map[string]any{"items": []map[string]any{{"id": todayItem.ID, "amount": "1.00"}}}, &res)
	if res.Updated != 0 {
		t.Fatalf("settled twice: %d", res.Updated)
	}
	admin.expect(http.StatusUnprocessableEntity, "POST", "/card-settlements/settle", map[string]any{"settledOn": day(1), "items": []map[string]any{{"id": overdue.ID}}}, nil)

	l = list(period)
	if l.Items[0].Status != "divergent" || *l.Items[0].Difference != "-2.00" || *l.Items[0].SettledOn != day(-1) || l.Items[0].SettledBy == nil ||
		l.Items[1].Status != "settled" || *l.Items[1].Difference != "0.00" ||
		l.Totals.OverdueCount != 0 || l.Totals.SettledTotal != "295.00" || l.Totals.Differences != "-2.00" || l.Totals.UpcomingTotal != "291.00" {
		t.Fatalf("after settle: %+v", l)
	}
	if s := list(period + "&status=settled"); len(s.Items) != 2 {
		t.Fatalf("settled filter: %+v", s.Items)
	}
	if p := list(period + "&status=pending"); len(p.Items) != 1 || p.Items[0].Amount != "291.00" {
		t.Fatalf("pending filter: %+v", p.Items)
	}

	// Desfazer: volta a atrasado.
	admin.expect(http.StatusOK, "POST", "/card-settlements/unsettle", map[string]any{"ids": []int64{overdue.ID}}, &res)
	if l = list(period); res.Updated != 1 || l.Items[0].Status != "overdue" || l.Items[0].SettledOn != nil {
		t.Fatalf("unsettle: %+v", l.Items[0])
	}

	// O conferente não concilia.
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Conferente", "email": "c@test.com", "roleId": roleID(t, env.pool, "checker"), "password": "senha-conf-123",
	}, nil)
	checker := newClient(t, env.srv.URL)
	checker.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "c@test.com", "password": "senha-conf-123"}, nil)
	checker.expect(http.StatusForbidden, "POST", "/card-settlements/settle", map[string]any{"items": []map[string]any{{"id": overdue.ID}}}, nil)
}
