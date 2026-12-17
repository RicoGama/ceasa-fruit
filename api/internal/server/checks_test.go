package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/price"
)

type checkResp struct {
	ID           int64    `json:"id"`
	Direction    string   `json:"direction"`
	Status       string   `json:"status"`
	Amount       string   `json:"amount"`
	IssuerName   string   `json:"issuerName"`
	ReturnsCount int      `json:"returnsCount"`
	Version      int32    `json:"version"`
	Actions      []string `json:"actions"`
	Editable     bool     `json:"editable"`
	Movements    []struct {
		Kind           string  `json:"kind"`
		ReturnReason   *string `json:"returnReason"`
		CompanyAccount *string `json:"companyAccount"`
		CreatedBy      *string `json:"createdBy"`
	} `json:"movements"`
}

// day: a data de hoje (+offset) no Rio, como o sistema conta (price.Today):
// perto da meia-noite UTC o dia do servidor e o do Rio são diferentes.
func day(offset int) string { return price.Today().AddDate(0, 0, offset).Format(time.DateOnly) }

func TestIntegrationChecks(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	ctx := t.Context()
	if _, err := env.pool.Exec(ctx, "UPDATE financial_institutions SET listed = true WHERE ispb IN ('60701190', '00000000')"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	// Conta da empresa (para depositar), um cliente e um fornecedor.
	var company struct {
		Name         string `json:"name"`
		Version      int32  `json:"version"`
		BankAccounts []struct {
			ID int64 `json:"id"`
		} `json:"bankAccounts"`
	}
	admin.expect(http.StatusOK, "GET", "/company", nil, &company)
	admin.expect(http.StatusOK, "PUT", "/company", map[string]any{"name": company.Name, "version": company.Version,
		"bankAccounts": []map[string]any{{"ispb": "60701190", "branch": "0910", "number": "12345", "numberDigit": "1", "label": "Cobrança"}},
	}, &company)
	account := company.BankAccounts[0].ID
	var cust, sup idResp
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Restaurante do Zé"}, &cust)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "individual", "legalName": "Sítio Bom"}, &sup)

	// --- Cadastrar um cheque recebido ------------------------------------------------------
	body := map[string]any{
		"direction": "received", "ispb": "00000000", "branch": "1234", "account": "98765-x", "number": "000123",
		"amount": "1500.00", "issueDate": day(-10), "goodFor": day(-1), "issuerName": "José da Silva",
		"issuerDocument": "529.982.247-25", "partyId": cust.ID,
	}
	var c checkResp
	admin.expect(http.StatusCreated, "POST", "/checks", body, &c)
	if c.Status != "in_hand" || !c.Editable || !slices.Equal(c.Actions, []string{"deposit", "pass_on", "redeem", "cancel"}) ||
		len(c.Movements) != 1 || c.Movements[0].Kind != "register" || c.Movements[0].CreatedBy == nil {
		t.Fatalf("registered: %+v", c)
	}
	// O mesmo cheque de novo: recusado.
	if st, out := admin.raw("POST", "/checks", body); st != http.StatusConflict || !strings.Contains(out, "already registered") {
		t.Fatalf("duplicate: %d %s", st, out)
	}
	// Dados errados.
	for name, change := range map[string]map[string]any{
		"bom para antes da emissão": {"number": "999", "goodFor": day(-20)},
		"conta inválida":            {"number": "998", "account": "12a"},
		"valor zero":                {"number": "997", "amount": "0.00"},
		"documento inválido":        {"number": "996", "issuerDocument": "123"},
	} {
		b := map[string]any{}
		for k, v := range body {
			b[k] = v
		}
		for k, v := range change {
			b[k] = v
		}
		if st, out := admin.raw("POST", "/checks", b); st != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", name, st, out)
		}
	}

	// --- Lista e totais ------------------------------------------------------------------
	var list struct {
		Items  []checkResp `json:"items"`
		Total  int         `json:"total"`
		Totals []struct {
			Status   string `json:"status"`
			Quantity int    `json:"quantity"`
			Total    string `json:"total"`
		} `json:"totals"`
	}
	admin.expect(http.StatusOK, "GET", "/checks?search=jos%C3%A9", nil, &list)
	if list.Total != 1 || len(list.Totals) != 1 || list.Totals[0].Total != "1500.00" {
		t.Fatalf("list: %+v", list)
	}

	path := fmt.Sprintf("/checks/%d", c.ID)
	mv := func(want int, m map[string]any) {
		t.Helper()
		m["version"] = c.Version
		if _, ok := m["occurredOn"]; !ok {
			m["occurredOn"] = day(0)
		}
		if want == http.StatusOK {
			admin.expect(http.StatusOK, "POST", path+"/movements", m, &c)
			return
		}
		if st, out := admin.raw("POST", path+"/movements", m); st != want {
			t.Fatalf("movement %v: %d %s", m["kind"], st, out)
		}
	}

	// Ainda dá para corrigir os dados.
	edit := map[string]any{}
	for k, v := range body {
		if k != "direction" {
			edit[k] = v
		}
	}
	edit["amount"] = "1450.00"
	edit["version"] = c.Version
	admin.expect(http.StatusOK, "PUT", path, edit, &c)
	if c.Amount != "1450.00" {
		t.Fatalf("edit: %+v", c)
	}

	// --- Depósito, devolução (alínea 11), reapresentação, devolução (12), resgate ----------
	mv(http.StatusConflict, map[string]any{"kind": "clear"})                                                                 // em carteira não compensa
	mv(http.StatusUnprocessableEntity, map[string]any{"kind": "deposit"})                                                    // sem conta
	mv(http.StatusUnprocessableEntity, map[string]any{"kind": "deposit", "companyAccountId": account, "occurredOn": day(1)}) // data futura
	mv(http.StatusOK, map[string]any{"kind": "deposit", "companyAccountId": account})
	if c.Status != "deposited" || c.Editable || c.Movements[1].CompanyAccount == nil || !strings.Contains(*c.Movements[1].CompanyAccount, "Cobrança") {
		t.Fatalf("deposited: %+v", c)
	}
	// Depois de movimentado, os dados não mudam mais.
	edit["version"] = c.Version
	if st, out := admin.raw("PUT", path, edit); st != http.StatusConflict || !strings.Contains(out, "already has movements") {
		t.Fatalf("edit after deposit: %d %s", st, out)
	}
	mv(http.StatusUnprocessableEntity, map[string]any{"kind": "return"}) // sem alínea
	mv(http.StatusOK, map[string]any{"kind": "return", "returnReason": "11"})
	if c.Status != "returned" || c.ReturnsCount != 1 || !slices.Equal(c.Actions, []string{"deposit", "redeem"}) {
		t.Fatalf("returned: %+v", c)
	}
	mv(http.StatusOK, map[string]any{"kind": "deposit", "companyAccountId": account})
	mv(http.StatusOK, map[string]any{"kind": "return", "returnReason": "12"})
	mv(http.StatusUnprocessableEntity, map[string]any{"kind": "redeem", "occurredOn": day(-30)}) // antes da emissão
	mv(http.StatusOK, map[string]any{"kind": "redeem"})
	if c.Status != "redeemed" || c.ReturnsCount != 2 || len(c.Actions) != 0 || len(c.Movements) != 6 {
		t.Fatalf("redeemed: %+v", c)
	}
	// Versão velha: 409.
	stale := c.Version - 1
	if st, _ := admin.raw("POST", path+"/movements", map[string]any{"kind": "cancel", "occurredOn": day(0), "version": stale}); st != http.StatusConflict {
		t.Fatalf("stale: %d", st)
	}

	// --- Repasse a fornecedor --------------------------------------------------------------
	body["number"] = "000124"
	var c2 checkResp
	admin.expect(http.StatusCreated, "POST", "/checks", body, &c2)
	p2 := fmt.Sprintf("/checks/%d/movements", c2.ID)
	if st, out := admin.raw("POST", p2, map[string]any{"kind": "pass_on", "partyId": cust.ID, "occurredOn": day(0), "version": c2.Version}); st != http.StatusUnprocessableEntity ||
		!strings.Contains(out, "supplier not found") {
		t.Fatalf("pass on to a customer: %d %s", st, out)
	}
	admin.expect(http.StatusOK, "POST", p2, map[string]any{"kind": "pass_on", "partyId": sup.ID, "occurredOn": day(0), "version": c2.Version}, &c2)
	if c2.Status != "passed_on" || !slices.Equal(c2.Actions, []string{"clear", "return"}) {
		t.Fatalf("passed on: %+v", c2)
	}

	// --- Cheque emitido pela empresa -------------------------------------------------------
	issued := map[string]any{
		"direction": "issued", "ispb": "60701190", "branch": "0910", "account": "12345-1", "number": "850001",
		"amount": "800.00", "issueDate": day(0), "partyId": sup.ID,
	}
	if st, out := admin.raw("POST", "/checks", issued); st != http.StatusUnprocessableEntity || !strings.Contains(out, "company account") {
		t.Fatalf("issued without account: %d %s", st, out)
	}
	issued["companyAccountId"] = account
	var c3 checkResp
	admin.expect(http.StatusCreated, "POST", "/checks", issued, &c3)
	if c3.Status != "issued" || c3.IssuerName != company.Name || !slices.Equal(c3.Actions, []string{"clear", "return", "cancel"}) {
		t.Fatalf("issued: %+v", c3)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/checks/%d/movements", c3.ID), map[string]any{"kind": "clear", "occurredOn": day(0), "version": c3.Version}, &c3)
	if c3.Status != "cleared" {
		t.Fatalf("issued cleared: %+v", c3)
	}

	// --- Histórico e permissões ------------------------------------------------------------
	var h historyResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/audit/check/%d", c.ID), nil, &h)
	if len(h.Events) < 6 {
		t.Fatalf("check history: %d events", len(h.Events))
	}
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "vend@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "vend@test.com", "password": "senha-vend-123"}, nil)
	seller.expect(http.StatusForbidden, "GET", "/checks", nil, nil)
	seller.expect(http.StatusForbidden, "POST", "/checks", body, nil)
}
