package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type termResp struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Days    []int  `json:"days"`
	Active  bool   `json:"active"`
	Version int32  `json:"version"`
}

func TestIntegrationPaymentTerms(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	ctx := t.Context()
	// A tabela não é zerada entre testes: tira as criadas por rodadas anteriores.
	if _, err := env.pool.Exec(ctx, `DELETE FROM payment_terms WHERE name IN ('10/20', 'Quinzenal', 'Quinzena')`); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	// --- As que vêm na instalação, à vista primeiro ------------------------------------
	var list struct {
		Items []termResp `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/payment-terms", nil, &list)
	if len(list.Items) < 10 || list.Items[0].Name != "À vista" {
		t.Fatalf("seeded terms: %+v", list.Items)
	}

	// --- Criar: nome automático, prazos repetidos e nome repetido recusados ------------
	var term termResp
	admin.expect(http.StatusCreated, "POST", "/payment-terms", map[string]any{"days": []int{10, 20}}, &term)
	if term.Name != "10/20" || len(term.Days) != 2 || !term.Active {
		t.Fatalf("created: %+v", term)
	}
	st, body := admin.raw("POST", "/payment-terms", map[string]any{"name": "Outra", "days": []int{10, 20}})
	if st != http.StatusConflict || !strings.Contains(body, "these days already exist") {
		t.Fatalf("same days: %d %s", st, body)
	}
	st, body = admin.raw("POST", "/payment-terms", map[string]any{"name": "30 DIAS", "days": []int{31}})
	if st != http.StatusConflict || !strings.Contains(body, "this name already exists") {
		t.Fatalf("same name: %d %s", st, body)
	}
	st, body = admin.raw("POST", "/payment-terms", map[string]any{"days": []int{30, 14}})
	if st != http.StatusUnprocessableEntity || !strings.Contains(body, "due after the previous one") {
		t.Fatalf("out of order: %d %s", st, body)
	}

	// --- Alterar com versão -------------------------------------------------------------
	path := fmt.Sprintf("/payment-terms/%d", term.ID)
	old := term.Version
	admin.expect(http.StatusOK, "PUT", path, map[string]any{"name": "Quinzenal", "days": []int{15, 30}, "active": true, "version": term.Version}, &term)
	if term.Name != "Quinzenal" || term.Days[0] != 15 {
		t.Fatalf("updated: %+v", term)
	}
	admin.expect(http.StatusConflict, "PUT", path, map[string]any{"name": "Quinzena", "days": []int{15, 30}, "active": true, "version": old}, nil)
	// A mesma conferência do cadastro vale na alteração.
	admin.expect(http.StatusUnprocessableEntity, "PUT", path, map[string]any{"days": []int{30, 15}, "active": true, "version": term.Version}, nil)
	var renamed termResp
	admin.expect(http.StatusOK, "PUT", path, map[string]any{"name": "", "days": []int{15, 30}, "active": true, "version": term.Version}, &renamed)
	if renamed.Name != "15/30" {
		t.Fatalf("empty name on update: %q", renamed.Name)
	}
	admin.expect(http.StatusOK, "PUT", path, map[string]any{"name": "Quinzenal", "days": []int{15, 30}, "active": true, "version": renamed.Version}, &term)

	// --- Parcelas ---------------------------------------------------------------------------
	var sched struct {
		Total        string `json:"total"`
		Installments []struct {
			Number  int    `json:"number"`
			DueDate string `json:"dueDate"`
			Amount  string `json:"amount"`
		} `json:"installments"`
	}
	admin.expect(http.StatusOK, "GET", "/payment-terms/schedule?days=7&days=14&days=21&amount=100.00&date=2026-11-29", nil, &sched)
	if len(sched.Installments) != 3 || sched.Installments[0].Amount != "33.34" || sched.Installments[2].DueDate != "2026-12-20" {
		t.Fatalf("schedule: %+v", sched)
	}
	admin.expect(http.StatusUnprocessableEntity, "GET", "/payment-terms/schedule?days=30&days=14&amount=100.00", nil, nil)
	admin.expect(http.StatusUnprocessableEntity, "GET", "/payment-terms/schedule?days=30&amount=abc", nil, nil)
	// Vírgula não é o formato: dá erro, em vez de pegar só o primeiro prazo calado.
	admin.expect(http.StatusUnprocessableEntity, "GET", "/payment-terms/schedule?days=7,14&amount=100.00", nil, nil)

	// --- Fornecedor e cliente com condição padrão ----------------------------------------
	type withTerm struct {
		ID                 int64     `json:"id"`
		Version            int32     `json:"version"`
		DefaultPaymentTerm *termResp `json:"defaultPaymentTerm"`
	}
	var sup withTerm
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{
		"personType": "individual", "legalName": "Sítio Quinzenal", "defaultPaymentTermId": term.ID,
	}, &sup)
	if sup.DefaultPaymentTerm == nil || sup.DefaultPaymentTerm.Name != "Quinzenal" {
		t.Fatalf("supplier term: %+v", sup.DefaultPaymentTerm)
	}
	var cus withTerm
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{
		"personType": "individual", "legalName": "Restaurante Quinzenal", "defaultPaymentTermId": term.ID,
	}, &cus)
	if cus.DefaultPaymentTerm == nil || cus.DefaultPaymentTerm.ID != term.ID {
		t.Fatalf("customer term: %+v", cus.DefaultPaymentTerm)
	}

	// Inativar: some da lista, mas quem já usa continua com ela.
	admin.expect(http.StatusNoContent, "DELETE", path, nil, nil)
	admin.expect(http.StatusOK, "GET", "/payment-terms", nil, &list)
	for _, it := range list.Items {
		if it.ID == term.ID {
			t.Fatal("inactive term listed by default")
		}
	}
	supPath := fmt.Sprintf("/suppliers/%d", sup.ID)
	admin.expect(http.StatusOK, "PUT", supPath, map[string]any{
		"personType": "individual", "legalName": "Sítio Quinzenal (editado)", "defaultPaymentTermId": term.ID, "version": sup.Version,
	}, &sup)
	if sup.DefaultPaymentTerm == nil || sup.DefaultPaymentTerm.Active {
		t.Fatalf("supplier keeps the inactive term: %+v", sup.DefaultPaymentTerm)
	}
	// ... mas não dá para escolher uma inativa num cadastro novo.
	st, body = admin.raw("POST", "/suppliers", map[string]any{"personType": "individual", "legalName": "Outro", "defaultPaymentTermId": term.ID})
	if st != http.StatusUnprocessableEntity || !strings.Contains(body, "payment term is inactive") {
		t.Fatalf("inactive on new supplier: %d %s", st, body)
	}

	// --- Histórico e permissões --------------------------------------------------------
	var h historyResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/audit/payment_term/%d", term.ID), nil, &h)
	if len(h.Events) < 3 {
		t.Fatalf("payment term history: %d events", len(h.Events))
	}
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "vend@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "vend@test.com", "password": "senha-vend-123"}, nil)
	seller.expect(http.StatusOK, "GET", "/payment-terms", nil, nil)
	seller.expect(http.StatusOK, "GET", "/payment-terms/schedule?days=30&amount=50.00", nil, nil)
	seller.expect(http.StatusForbidden, "POST", "/payment-terms", map[string]any{"days": []int{45}}, nil)
}
