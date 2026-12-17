package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Ajustes pedidos pelas respostas do box (seção 9 do documento de perguntas):
// 9.2 parcela vencida bloqueia venda a prazo; 9.3 pedido do site de cliente
// com parcela vencida é só à vista; 9.4 multa e juros no boleto vencido;
// 9.5 balcões de faturamento.
func TestIntegrationBoxAnswers(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	ctx := t.Context()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := env.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("DELETE FROM payment_terms WHERE days = '{17}'")
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "vend@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-teste-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "vend@test.com", "password": "senha-teste-123"}, nil)

	var prod, cust, term idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Caqui", "category": "fruit", "stockUnit": "box"}, &prod)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Mercado Bom"}, &cust)
	admin.expect(http.StatusCreated, "POST", "/payment-terms", map[string]any{"days": []int{17}}, &term)
	type saleR struct {
		ID           int64             `json:"id"`
		Version      int32             `json:"version"`
		Installments []installmentResp `json:"installments"`
	}
	sale := func(c *client, status int, method string, onCredit bool) (saleR, string) {
		t.Helper()
		body := map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "pickup", "paymentMethod": method,
			"items": []map[string]any{{"productId": prod.ID, "unitKind": "stock", "quantity": "10", "unitPrice": "50.00"}}}
		if onCredit {
			body["paymentTermId"] = term.ID
		}
		var out saleR
		st, raw := c.raw("POST", "/sales", body)
		if st != status {
			t.Fatalf("sale %s: %d %s", method, st, raw)
		}
		if st == http.StatusCreated {
			if err := json.Unmarshal([]byte(raw), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out, raw
	}

	// --- 9.2: parcela vencida bloqueia a venda a prazo (o gerente libera) ----------------
	boleto, _ := sale(seller, http.StatusCreated, "boleto", true) // 500,00 em 17 dias
	exec("UPDATE sale_installments SET due_date = (now() AT TIME ZONE 'America/Sao_Paulo')::date - 10 WHERE sale_id = $1", boleto.ID)
	if _, out := sale(seller, http.StatusUnprocessableEntity, "boleto", true); !strings.Contains(out, "overdue installments (500.00)") {
		t.Fatalf("blocked: %s", out)
	}
	sale(seller, http.StatusCreated, "pix", false)                 // à vista passa
	override, _ := sale(admin, http.StatusCreated, "boleto", true) // o gerente libera
	var by *int64
	if err := env.pool.QueryRow(ctx, "SELECT credit_override_by FROM sales WHERE id = $1", override.ID).Scan(&by); err != nil || by == nil {
		t.Fatalf("override not recorded: %v %v", by, err)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/status", override.ID), map[string]any{"action": "cancel", "reason": "teste", "version": override.Version}, nil)

	// --- 9.3: pedido do site de cliente com parcela vencida é só à vista ------------------
	var orderID int64
	if err := env.pool.QueryRow(ctx, "INSERT INTO web_orders (customer_id, delivery_mode, desired_date) VALUES ($1, 'pickup', current_date) RETURNING id", cust.ID).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	var wo struct {
		CashOnly        bool    `json:"cashOnly"`
		CustomerOverdue *string `json:"customerOverdue"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/web-orders/%d", orderID), nil, &wo)
	if !wo.CashOnly || wo.CustomerOverdue == nil || *wo.CustomerOverdue != "500.00" {
		t.Fatalf("web order: %+v", wo)
	}
	var list struct {
		Items []struct {
			ID       int64 `json:"id"`
			CashOnly bool  `json:"cashOnly"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/web-orders", nil, &list)
	if len(list.Items) != 1 || !list.Items[0].CashOnly {
		t.Fatalf("web orders: %+v", list)
	}

	// --- 9.4: multa e juros no boleto vencido ---------------------------------------------
	var rules struct {
		LateFeePercent string `json:"lateFeePercent"`
		DailyInterest  string `json:"dailyInterest"`
	}
	seller.expect(http.StatusOK, "GET", "/late-charge-rules", nil, &rules)
	if rules.LateFeePercent != "2" || rules.DailyInterest != "2.21" {
		t.Fatalf("default rules: %+v", rules)
	}
	var recv struct {
		Items []struct {
			ID       int64   `json:"id"`
			Method   string  `json:"method"`
			State    string  `json:"state"`
			LateFee  *string `json:"lateFee"`
			Interest *string `json:"interest"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/receivables?state=overdue", nil, &recv)
	if len(recv.Items) != 1 || recv.Items[0].LateFee == nil || *recv.Items[0].LateFee != "10.00" || *recv.Items[0].Interest != "22.10" {
		t.Fatalf("overdue boleto: %+v", recv.Items)
	}
	inst := fmt.Sprintf("/receivables/%d/receipts", boleto.Installments[0].ID)
	if st, out := admin.raw("POST", inst, map[string]any{"amount": "500.00", "method": "boleto", "lateFee": "-1.00"}); st != http.StatusUnprocessableEntity {
		t.Fatalf("negative fee: %d %s", st, out)
	}
	var rec struct {
		Amount   string `json:"amount"`
		LateFee  string `json:"lateFee"`
		Interest string `json:"interest"`
		Total    string `json:"total"`
	}
	admin.expect(http.StatusCreated, "POST", inst, map[string]any{"amount": "500.00", "method": "boleto", "lateFee": "10.00", "interest": "22.10"}, &rec)
	if rec.Amount != "500.00" || rec.LateFee != "10.00" || rec.Interest != "22.10" || rec.Total != "532.10" {
		t.Fatalf("receipt: %+v", rec)
	}
	var paid saleR
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d", boleto.ID), nil, &paid)
	if paid.Installments[0].PaidAmount != "500.00" || paid.Installments[0].PaidAt == nil {
		t.Fatalf("installment: %+v", paid.Installments[0])
	}
	// Em dia não tem multa.
	onTime, _ := sale(admin, http.StatusCreated, "boleto", true)
	if st, out := admin.raw("POST", fmt.Sprintf("/receivables/%d/receipts", onTime.Installments[0].ID),
		map[string]any{"amount": "100.00", "method": "pix", "interest": "1.00"}); st != http.StatusUnprocessableEntity || !strings.Contains(out, "only after the due date") {
		t.Fatalf("fee on time: %d %s", st, out)
	}
	// A regra muda na empresa; quem não é do financeiro não muda.
	if st, _ := seller.raw("PUT", "/late-charge-rules", map[string]any{"lateFeePercent": "1", "dailyInterest": "1.00"}); st != http.StatusForbidden {
		t.Fatalf("seller changes rules: %d", st)
	}
	admin.expect(http.StatusOK, "PUT", "/late-charge-rules", map[string]any{"lateFeePercent": "1.5", "dailyInterest": "3.00"}, nil)
	seller.expect(http.StatusOK, "GET", "/late-charge-rules", nil, &rules)
	if rules.LateFeePercent != "1.5" || rules.DailyInterest != "3.00" {
		t.Fatalf("rules: %+v", rules)
	}

	// --- 9.5: balcões ---------------------------------------------------------------------
	type regR struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Active  bool   `json:"active"`
		Version int32  `json:"version"`
	}
	var b3 regR
	if st, _ := seller.raw("POST", "/cash/registers", map[string]any{"name": "Balcão 3"}); st != http.StatusForbidden {
		t.Fatalf("seller creates counter: %d", st)
	}
	admin.expect(http.StatusCreated, "POST", "/cash/registers", map[string]any{"name": "Balcão 3"}, &b3)
	if st, out := admin.raw("POST", "/cash/registers", map[string]any{"name": "balcão 3"}); st != http.StatusUnprocessableEntity || !strings.Contains(out, "already a counter") {
		t.Fatalf("duplicate: %d %s", st, out)
	}
	var cash struct {
		ID           int64   `json:"id"`
		RegisterName *string `json:"registerName"`
	}
	admin.expect(http.StatusCreated, "POST", "/cash/open", map[string]any{"openingAmount": "50.00", "registerId": b3.ID}, &cash)
	if cash.RegisterName == nil || *cash.RegisterName != "Balcão 3" {
		t.Fatalf("session: %+v", cash)
	}
	if st, out := admin.raw("PUT", fmt.Sprintf("/cash/registers/%d", b3.ID), map[string]any{"name": "Balcão 3", "active": false, "version": b3.Version}); st != http.StatusConflict || !strings.Contains(out, "open cash register") {
		t.Fatalf("deactivate open: %d %s", st, out)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/cash/%d/close", cash.ID), map[string]any{"countedAmount": "50.00", "version": 1}, nil)
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/cash/registers/%d", b3.ID), map[string]any{"name": "Balcão 3", "active": false, "version": b3.Version}, &b3)
	if st, out := admin.raw("POST", "/cash/open", map[string]any{"openingAmount": "0.00", "registerId": b3.ID}); st != http.StatusUnprocessableEntity || !strings.Contains(out, "inactive") {
		t.Fatalf("open on inactive: %d %s", st, out)
	}
	var regs struct{ Items []regR }
	admin.expect(http.StatusOK, "GET", "/cash/registers", nil, &regs)
	if len(regs.Items) != 2 {
		t.Fatalf("active registers: %+v", regs)
	}
	admin.expect(http.StatusOK, "GET", "/cash/registers?all=true", nil, &regs)
	if len(regs.Items) != 3 {
		t.Fatalf("all registers: %+v", regs)
	}
}
