package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type installmentResp struct {
	ID         int64   `json:"id"`
	Amount     string  `json:"amount"`
	PaidAmount string  `json:"paidAmount"`
	PaidAt     *string `json:"paidAt"`
}

type receiptResp struct {
	ID          int64   `json:"id"`
	Amount      string  `json:"amount"`
	Method      string  `json:"method"`
	CheckID     *int64  `json:"checkId"`
	CheckStatus *string `json:"checkStatus"`
	ReversedAt  *string `json:"reversedAt"`
	ReverseWhy  *string `json:"reverseReason"`
}

type cashResp struct {
	ID            int64   `json:"id"`
	ExpectedCash  string  `json:"expectedCash"`
	CountedAmount *string `json:"countedAmount"`
	Difference    *string `json:"difference"`
	Received      string  `json:"received"`
	Version       int32   `json:"version"`
	ByMethod      []struct {
		Method string `json:"method"`
		Total  string `json:"total"`
	} `json:"byMethod"`
	Receipts []struct {
		Reversed bool `json:"reversed"`
	} `json:"receipts"`
}

func TestIntegrationReceivables(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	ctx := t.Context()
	for _, q := range []string{
		"UPDATE financial_institutions SET listed = true WHERE ispb = '00000000'",
		"DELETE FROM payment_terms WHERE days = '{13,26,39}'",
	} {
		if _, err := env.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)
	login := func(name, email, role string) *client {
		admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
			"name": name, "email": email, "roleId": roleID(t, env.pool, role), "password": "senha-teste-123",
		}, nil)
		c := newClient(t, env.srv.URL)
		c.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": email, "password": "senha-teste-123"}, nil)
		return c
	}
	seller := login("Vendedor", "vend@test.com", "seller")
	checker := login("Conferente", "conf@test.com", "checker")

	var prod, cust, other idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Caqui", "category": "fruit", "stockUnit": "box"}, &prod)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Mercado Bom", "creditLimit": "1000.00"}, &cust)
	// Vendedor não mexe no limite de crédito.
	if st, out := seller.raw("POST", "/customers", map[string]any{"personType": "individual", "legalName": "Outro", "creditLimit": "50.00"}); st != http.StatusForbidden ||
		!strings.Contains(out, "credit limit") {
		t.Fatalf("seller credit limit: %d %s", st, out)
	}
	seller.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Outro"}, &other)
	var term idResp
	admin.expect(http.StatusCreated, "POST", "/payment-terms", map[string]any{"days": []int{13, 26, 39}}, &term)

	type saleR struct {
		ID           int64             `json:"id"`
		Version      int32             `json:"version"`
		Installments []installmentResp `json:"installments"`
	}
	order := func(qty string) map[string]any {
		return map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "pickup", "paymentTermId": term.ID,
			"items": []map[string]any{{"productId": prod.ID, "unitKind": "stock", "quantity": qty, "unitPrice": "90.00"}}}
	}

	// --- Limite de crédito --------------------------------------------------------------
	var s1 saleR
	seller.expect(http.StatusCreated, "POST", "/sales", order("10"), &s1) // 900 de 1000
	if len(s1.Installments) != 3 || s1.Installments[0].Amount != "300.00" || s1.Installments[0].PaidAmount != "0.00" {
		t.Fatalf("sale 1: %+v", s1)
	}
	if st, out := seller.raw("POST", "/sales", order("2")); st != http.StatusUnprocessableEntity || !strings.Contains(out, "credit limit") {
		t.Fatalf("over limit: %d %s", st, out)
	}
	var s2 saleR
	admin.expect(http.StatusCreated, "POST", "/sales", order("2"), &s2) // o gerente libera
	var credit struct {
		CreditLimit string `json:"creditLimit"`
		OpenBalance string `json:"openBalance"`
		Available   string `json:"available"`
	}
	seller.expect(http.StatusOK, "GET", fmt.Sprintf("/customers/%d/credit", cust.ID), nil, &credit)
	if credit.OpenBalance != "1080.00" || credit.Available != "-80.00" {
		t.Fatalf("credit: %+v", credit)
	}

	// --- Caixa e recebimento no balcão ---------------------------------------------------
	inst1 := fmt.Sprintf("/receivables/%d/receipts", s1.Installments[0].ID)
	if st, out := seller.raw("POST", inst1, map[string]any{"amount": "100.00", "method": "cash"}); st != http.StatusConflict || !strings.Contains(out, "open your cash register") {
		t.Fatalf("no cash session: %d %s", st, out)
	}
	// Balcões (resposta 4.10): o caixa abre num deles; um caixa aberto por balcão.
	var regs struct {
		Items []struct {
			ID           int64   `json:"id"`
			Name         string  `json:"name"`
			OpenUserName *string `json:"openUserName"`
		} `json:"items"`
	}
	seller.expect(http.StatusOK, "GET", "/cash/registers", nil, &regs)
	if len(regs.Items) != 2 || regs.Items[0].Name != "Balcão 1" {
		t.Fatalf("registers: %+v", regs)
	}
	if st, out := seller.raw("POST", "/cash/open", map[string]any{"openingAmount": "100.00"}); st != http.StatusUnprocessableEntity || !strings.Contains(out, "choose the counter") {
		t.Fatalf("open without counter: %d %s", st, out)
	}
	var cash cashResp
	seller.expect(http.StatusCreated, "POST", "/cash/open", map[string]any{"openingAmount": "100.00", "registerId": regs.Items[0].ID}, &cash)
	if st, _ := seller.raw("POST", "/cash/open", map[string]any{"openingAmount": "0.00", "registerId": regs.Items[1].ID}); st != http.StatusConflict {
		t.Fatalf("second open: %d", st)
	}
	if st, out := admin.raw("POST", "/cash/open", map[string]any{"openingAmount": "0.00", "registerId": regs.Items[0].ID}); st != http.StatusConflict || !strings.Contains(out, "this counter already has an open cash register") {
		t.Fatalf("counter taken: %d %s", st, out)
	}
	seller.expect(http.StatusOK, "GET", "/cash/registers", nil, &regs)
	if regs.Items[0].OpenUserName == nil || regs.Items[1].OpenUserName != nil {
		t.Fatalf("registers after open: %+v", regs)
	}
	var r1 receiptResp
	seller.expect(http.StatusCreated, "POST", inst1, map[string]any{"amount": "100.00", "method": "cash"}, &r1)
	for name, body := range map[string]map[string]any{
		"acima do saldo": {"amount": "200.01", "method": "pix"},
		"data passada":   {"amount": "10.00", "method": "pix", "receivedOn": day(-1)},
	} {
		if st, out := seller.raw("POST", inst1, body); st != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", name, st, out)
		}
	}
	seller.expect(http.StatusCreated, "POST", inst1, map[string]any{"amount": "200.00", "method": "pix"}, nil)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d", s1.ID), nil, &s1)
	if s1.Installments[0].PaidAmount != "300.00" || s1.Installments[0].PaidAt == nil {
		t.Fatalf("paid: %+v", s1.Installments[0])
	}
	if st, _ := seller.raw("POST", inst1, map[string]any{"amount": "1.00", "method": "pix"}); st != http.StatusConflict {
		t.Fatalf("already paid: %d", st)
	}
	// Venda com recebimento não muda nem cancela.
	upd := order("10")
	upd["version"] = s1.Version
	if st, out := admin.raw("PUT", fmt.Sprintf("/sales/%d", s1.ID), upd); st != http.StatusConflict || !strings.Contains(out, "receipts") {
		t.Fatalf("edit with receipts: %d %s", st, out)
	}
	if st, _ := admin.raw("POST", fmt.Sprintf("/sales/%d/status", s1.ID), map[string]any{"action": "cancel", "reason": "x", "version": s1.Version}); st != http.StatusConflict {
		t.Fatalf("cancel with receipts: %d", st)
	}

	// --- Cheque na mesma transação; devolvido reabre a parcela -----------------------------
	inst2 := fmt.Sprintf("/receivables/%d/receipts", s1.Installments[1].ID)
	chk := map[string]any{"ispb": "00000000", "branch": "1234", "account": "555-1", "number": "777", "amount": "300.00",
		"issueDate": day(0), "goodFor": day(10), "issuerName": "Mercado Bom"}
	bad := map[string]any{}
	for k, v := range chk {
		bad[k] = v
	}
	bad["account"] = "12a"
	if st, out := admin.raw("POST", inst2, map[string]any{"amount": "300.00", "method": "check", "check": bad}); st != http.StatusUnprocessableEntity ||
		!strings.Contains(out, "body.check.account") {
		t.Fatalf("bad check: %d %s", st, out)
	}
	var rc receiptResp
	admin.expect(http.StatusCreated, "POST", inst2, map[string]any{"amount": "300.00", "method": "check", "check": chk}, &rc)
	if rc.CheckID == nil || rc.CheckStatus == nil || *rc.CheckStatus != "in_hand" {
		t.Fatalf("check receipt: %+v", rc)
	}
	var c checkResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/checks/%d", *rc.CheckID), nil, &c)
	if st, out := admin.raw("POST", fmt.Sprintf("/checks/%d/movements", c.ID), map[string]any{"kind": "cancel", "occurredOn": day(0), "version": c.Version}); st != http.StatusConflict ||
		!strings.Contains(out, "reverse those receipts") {
		t.Fatalf("cancel used check: %d %s", st, out)
	}
	var company struct {
		Name         string `json:"name"`
		Version      int32  `json:"version"`
		BankAccounts []struct {
			ID int64 `json:"id"`
		} `json:"bankAccounts"`
	}
	admin.expect(http.StatusOK, "GET", "/company", nil, &company)
	admin.expect(http.StatusOK, "PUT", "/company", map[string]any{"name": company.Name, "version": company.Version,
		"bankAccounts": []map[string]any{{"ispb": "00000000", "branch": "0001", "number": "1", "numberDigit": "0"}}}, &company)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/checks/%d/movements", c.ID), map[string]any{"kind": "deposit", "companyAccountId": company.BankAccounts[0].ID, "occurredOn": day(0), "version": c.Version}, &c)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/checks/%d/movements", c.ID), map[string]any{"kind": "return", "returnReason": "11", "occurredOn": day(0), "version": c.Version}, &c)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d", s1.ID), nil, &s1)
	if s1.Installments[1].PaidAmount != "0.00" {
		t.Fatalf("returned check should reopen: %+v", s1.Installments[1])
	}
	var receipts struct {
		Items []receiptResp `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d/receipts", s1.ID), nil, &receipts)
	last := receipts.Items[len(receipts.Items)-1]
	if last.ReversedAt == nil || last.ReverseWhy == nil || !strings.Contains(*last.ReverseWhy, "alínea 11") {
		t.Fatalf("check receipt reversed: %+v", last)
	}

	// --- Estorno e fechamento do caixa ---------------------------------------------------
	if st, _ := checker.raw("POST", fmt.Sprintf("/receipts/%d/reverse", r1.ID), map[string]any{"reason": "errado"}); st != http.StatusForbidden {
		t.Fatalf("checker reverse: %d", st)
	}
	seller.expect(http.StatusOK, "POST", fmt.Sprintf("/receipts/%d/reverse", r1.ID), map[string]any{"reason": "Troco errado"}, nil)
	if st, _ := seller.raw("POST", fmt.Sprintf("/receipts/%d/reverse", r1.ID), map[string]any{"reason": "de novo"}); st != http.StatusConflict {
		t.Fatalf("double reverse: %d", st)
	}
	seller.expect(http.StatusOK, "POST", fmt.Sprintf("/cash/%d/movements", cash.ID), map[string]any{"kind": "withdrawal", "amount": "50.00", "reason": "Pagar frete"}, &cash)
	if st, _ := seller.raw("POST", fmt.Sprintf("/cash/%d/movements", cash.ID), map[string]any{"kind": "withdrawal", "amount": "1000.00", "reason": "Demais"}); st != http.StatusUnprocessableEntity {
		t.Fatalf("withdrawal above cash: %d", st)
	}
	// Troco 100 − sangria 50 (o dinheiro recebido foi estornado) = 50; contou 45.
	if cash.ExpectedCash != "50.00" || cash.Received != "200.00" || len(cash.Receipts) != 2 || !cash.Receipts[0].Reversed {
		t.Fatalf("cash before close: %+v", cash)
	}
	seller.expect(http.StatusOK, "POST", fmt.Sprintf("/cash/%d/close", cash.ID), map[string]any{"countedAmount": "45.00", "version": cash.Version}, &cash)
	if cash.Difference == nil || *cash.Difference != "-5.00" {
		t.Fatalf("closed: %+v", cash)
	}
	if st, _ := seller.raw("POST", fmt.Sprintf("/cash/%d/close", cash.ID), map[string]any{"countedAmount": "45.00", "version": cash.Version}); st != http.StatusConflict {
		t.Fatalf("close twice: %d", st)
	}

	// --- Lista, totais, histórico, permissões --------------------------------------------
	var list struct {
		Items []struct {
			State     string `json:"state"`
			Remaining string `json:"remaining"`
		} `json:"items"`
		Total  int64 `json:"total"`
		Totals struct {
			OpenTotal string `json:"openTotal"`
		} `json:"totals"`
	}
	admin.expect(http.StatusOK, "GET", "/receivables", nil, &list)
	// 900 + 180 − 200 (o pix; os R$ 100 em dinheiro foram estornados) = 880, em 6 parcelas.
	if list.Total != 6 || list.Totals.OpenTotal != "880.00" || list.Items[0].Remaining != "100.00" {
		t.Fatalf("receivables: %+v", list)
	}
	admin.expect(http.StatusOK, "GET", "/receivables?state=paid", nil, &list)
	if list.Total != 0 {
		t.Fatalf("paid: %+v", list)
	}
	var h historyResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/audit/cash_session/%d", cash.ID), nil, &h)
	if len(h.Events) < 2 {
		t.Fatalf("cash history: %d", len(h.Events))
	}
	seller.expect(http.StatusForbidden, "GET", "/receivables", nil, nil)
	checker.expect(http.StatusForbidden, "GET", "/cash/current", nil, nil)
	var sessions struct {
		Items []cashResp `json:"items"`
	}
	seller.expect(http.StatusOK, "GET", "/cash/sessions", nil, &sessions)
	if len(sessions.Items) != 1 {
		t.Fatalf("seller sessions: %d", len(sessions.Items))
	}
}
