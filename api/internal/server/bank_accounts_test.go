package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type accountResp struct {
	ID          int64 `json:"id"`
	Institution *struct {
		ISPB string  `json:"ispb"`
		Code *string `json:"code"`
		Name string  `json:"name"`
	} `json:"institution"`
	LegacyBank   *string `json:"legacyBank"`
	Branch       *string `json:"branch"`
	Number       *string `json:"number"`
	NumberDigit  *string `json:"numberDigit"`
	IsDefault    bool    `json:"isDefault"`
	IssuesBoleto bool    `json:"issuesBoleto"`
	BoletoWallet *string `json:"boletoWallet"`
}

type withAccounts struct {
	ID           int64         `json:"id"`
	Version      int32         `json:"version"`
	BankAccounts []accountResp `json:"bankAccounts"`
}

const (
	ispbItau = "60701190"
	ispbBB   = "00000000"
)

func TestIntegrationBankAccounts(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	ctx := context.Background()
	if _, err := env.pool.Exec(ctx, "UPDATE financial_institutions SET listed = true WHERE ispb IN ('60701190', '00000000')"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	// --- Fornecedor com duas contas (nenhuma marcada: a primeira é a principal) --------
	body := map[string]any{
		"personType": "individual", "legalName": "Sítio do Zé",
		"bankAccounts": []map[string]any{
			{"ispb": ispbItau, "branch": "0001", "number": "12.345", "numberDigit": "6"},
			{"ispb": ispbBB, "branch": "1234", "number": "99999", "numberDigit": "x"},
		},
	}
	var sup withAccounts
	admin.expect(http.StatusCreated, "POST", "/suppliers", body, &sup)
	if len(sup.BankAccounts) != 2 || !sup.BankAccounts[0].IsDefault || sup.BankAccounts[1].IsDefault {
		t.Fatalf("created: %+v", sup.BankAccounts)
	}
	itau, bb := sup.BankAccounts[0], sup.BankAccounts[1]
	if itau.Institution == nil || *itau.Institution.Code != "341" || *itau.Number != "12345" || *bb.NumberDigit != "X" {
		t.Fatalf("account details: %+v / %+v", itau, bb)
	}

	// --- Edição: muda a agência do Itaú, tira o BB, põe uma nova como principal ---------
	body["version"] = sup.Version
	body["bankAccounts"] = []map[string]any{
		{"id": itau.ID, "ispb": ispbItau, "branch": "0002", "number": "12345", "numberDigit": "6"},
		{"ispb": ispbBB, "branch": "4321", "number": "777", "isDefault": true},
	}
	path := fmt.Sprintf("/suppliers/%d", sup.ID)
	admin.expect(http.StatusOK, "PUT", path, body, &sup)
	if len(sup.BankAccounts) != 2 || sup.BankAccounts[0].ID != itau.ID || *sup.BankAccounts[0].Branch != "0002" ||
		sup.BankAccounts[0].IsDefault || !sup.BankAccounts[1].IsDefault {
		t.Fatalf("after edit: %+v", sup.BankAccounts)
	}
	if n := countRows(t, env, fmt.Sprintf("SELECT count(*) FROM bank_accounts WHERE id = %d", bb.ID)); n != 0 {
		t.Fatal("removed account still there")
	}

	// O histórico mostra a troca de agência com o nome do banco, não o ISPB.
	var h historyResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/audit/party/%d", sup.ID), nil, &h)
	if got := strings.Join(h.summary(0), " "); !strings.Contains(got, `bank_accounts:updated branch="0001">"0002"`) ||
		!strings.Contains(got, "bank_accounts:deleted") || !strings.Contains(got, "bank_accounts:created") {
		t.Fatalf("history: %s", got)
	}
	if !strings.Contains(h.Refs["bank:"+strings.TrimLeft(ispbItau, "0")], "341 · ITAÚ") {
		t.Fatalf("bank name in history refs: %v", h.Refs)
	}

	// --- Recusas ------------------------------------------------------------------------
	refuse := func(name string, accounts []map[string]any, want string) {
		t.Helper()
		body["version"] = sup.Version
		body["bankAccounts"] = accounts
		st, out := admin.raw("PUT", path, body)
		if st != http.StatusUnprocessableEntity || !strings.Contains(out, want) {
			t.Fatalf("%s: %d %s", name, st, out)
		}
	}
	refuse("bank that does not exist", []map[string]any{{"ispb": "99999998", "branch": "1", "number": "1"}}, "bank not found")
	refuse("new account without bank", []map[string]any{{"branch": "1", "number": "1"}}, "bank is required")
	refuse("boleto on a person", []map[string]any{{"ispb": ispbItau, "branch": "1", "number": "1", "issuesBoleto": true}}, "only for company accounts")

	// Conta de outra pessoa não pode ser "editada" por aqui.
	other := withAccounts{}
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{
		"personType": "individual", "legalName": "Outro Sítio",
		"bankAccounts": []map[string]any{{"ispb": ispbItau, "branch": "9", "number": "9"}},
	}, &other)
	refuse("account of another person", []map[string]any{{"id": other.BankAccounts[0].ID, "ispb": ispbItau, "branch": "1", "number": "1"}}, "bank account not found")

	// Banco que saiu da lista: não pode ser escolhido para conta nova, mas a
	// conta que já era dele continua.
	if _, err := env.pool.Exec(ctx, "UPDATE financial_institutions SET listed = false WHERE ispb = $1", ispbBB); err != nil {
		t.Fatal(err)
	}
	refuse("unlisted bank on a new account", []map[string]any{{"ispb": ispbBB, "branch": "1", "number": "1"}}, "bank not found")
	keep := []map[string]any{
		{"id": sup.BankAccounts[0].ID, "ispb": ispbItau, "branch": "0002", "number": "12345", "numberDigit": "6"},
		{"id": sup.BankAccounts[1].ID, "ispb": ispbBB, "branch": "4321", "number": "777", "isDefault": true},
	}
	body["version"] = sup.Version
	body["bankAccounts"] = keep
	admin.expect(http.StatusOK, "PUT", path, body, &sup)
	if _, err := env.pool.Exec(ctx, "UPDATE financial_institutions SET listed = true WHERE ispb = $1", ispbBB); err != nil {
		t.Fatal(err)
	}

	// --- Conta antiga com banco não reconhecido (veio da conversão) --------------------
	var legacyID int64
	if err := env.pool.QueryRow(ctx, `INSERT INTO bank_accounts (party_id, legacy_bank, branch, number, position)
		VALUES ($1, 'Caixinha da vovó', '12', '999', 5) RETURNING id`, sup.ID).Scan(&legacyID); err != nil {
		t.Fatal(err)
	}
	admin.expect(http.StatusOK, "GET", path, nil, &sup)
	legacy := sup.BankAccounts[2]
	if legacy.Institution != nil || legacy.LegacyBank == nil || *legacy.LegacyBank != "Caixinha da vovó" {
		t.Fatalf("legacy account: %+v", legacy)
	}
	// Salvar o resto sem mexer nela: continua lá, com o texto antigo.
	body["version"] = sup.Version
	body["bankAccounts"] = append(keep, map[string]any{"id": legacyID, "branch": "12", "number": "999"})
	admin.expect(http.StatusOK, "PUT", path, body, &sup)
	if len(sup.BankAccounts) != 3 || sup.BankAccounts[2].LegacyBank == nil {
		t.Fatalf("legacy kept: %+v", sup.BankAccounts)
	}
	// Escolhendo o banco certo, o texto antigo some.
	body["version"] = sup.Version
	body["bankAccounts"] = append(keep, map[string]any{"id": legacyID, "ispb": ispbBB, "branch": "12", "number": "999"})
	admin.expect(http.StatusOK, "PUT", path, body, &sup)
	if sup.BankAccounts[2].Institution == nil || sup.BankAccounts[2].LegacyBank != nil {
		t.Fatalf("legacy fixed: %+v", sup.BankAccounts[2])
	}

	// --- O mesmo CNPJ vira cliente: as contas vêm junto na busca por documento --------
	pj := withAccounts{}
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{
		"personType": "company", "legalName": "Box 21 Ltda", "document": "11.222.333/0001-81",
		"bankAccounts": []map[string]any{{"ispb": ispbItau, "branch": "0001", "number": "555"}},
	}, &pj)
	var match withAccounts
	admin.expect(http.StatusOK, "GET", "/parties/by-document/11222333000181", nil, &match)
	if len(match.BankAccounts) != 1 || match.BankAccounts[0].ID != pj.BankAccounts[0].ID {
		t.Fatalf("lookup accounts: %+v", match.BankAccounts)
	}

	// --- Empresa: contas com boleto --------------------------------------------------
	var company struct {
		Name         string        `json:"name"`
		Version      int32         `json:"version"`
		BankAccounts []accountResp `json:"bankAccounts"`
	}
	admin.expect(http.StatusOK, "GET", "/company", nil, &company)
	admin.expect(http.StatusOK, "PUT", "/company", map[string]any{
		"name": company.Name, "version": company.Version,
		"bankAccounts": []map[string]any{
			{"ispb": ispbItau, "branch": "0910", "number": "12345", "numberDigit": "1", "label": "Cobrança",
				"issuesBoleto": true, "boletoWallet": "109", "boletoAgreement": "123456"},
			{"ispb": ispbBB, "branch": "1234", "number": "5678"},
		},
	}, &company)
	if len(company.BankAccounts) != 2 || !company.BankAccounts[0].IssuesBoleto || *company.BankAccounts[0].BoletoWallet != "109" ||
		!company.BankAccounts[0].IsDefault {
		t.Fatalf("company accounts: %+v", company.BankAccounts)
	}
	// Salvar a empresa sem mandar as contas não mexe nelas.
	admin.expect(http.StatusOK, "PUT", "/company", map[string]any{"name": company.Name, "version": company.Version}, &company)
	if len(company.BankAccounts) != 2 {
		t.Fatalf("accounts lost when not sent: %+v", company.BankAccounts)
	}
	// Quem não altera a empresa não vê as contas dela.
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "vend@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "vend@test.com", "password": "senha-vend-123"}, nil)
	var sellerView struct {
		BankAccounts []accountResp `json:"bankAccounts"`
	}
	seller.expect(http.StatusOK, "GET", "/company", nil, &sellerView)
	if len(sellerView.BankAccounts) != 0 {
		t.Fatalf("seller sees company accounts: %+v", sellerView.BankAccounts)
	}
}

// raw envia JSON e devolve status e corpo como texto (para conferir mensagens de erro).
func (c *client) raw(method, path string, body any) (int, string) {
	c.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, c.base+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}
