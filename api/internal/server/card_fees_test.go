package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/price"
)

// Maquininhas e taxas: cadastro, regras, edição com versão e o simulador.
func TestIntegrationCardFees(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	if _, err := env.pool.Exec(t.Context(), "TRUNCATE card_acquirers RESTART IDENTITY CASCADE"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	type rate struct {
		Modality       string `json:"modality"`
		Installments   int    `json:"installments"`
		FeePercent     string `json:"feePercent"`
		SettlementDays int    `json:"settlementDays"`
	}
	type acq struct {
		ID                     int64  `json:"id"`
		Name                   string `json:"name"`
		AnticipateInstallments bool   `json:"anticipateInstallments"`
		Active                 bool   `json:"active"`
		Rates                  []rate `json:"rates"`
		Version                int32  `json:"version"`
	}
	rates := []map[string]any{
		{"modality": "debit", "installments": 1, "feePercent": "1.19", "settlementDays": 1},
		{"modality": "credit", "installments": 1, "feePercent": "3.15", "settlementDays": 30},
		{"modality": "credit", "installments": 3, "feePercent": "4.99", "settlementDays": 30},
		{"modality": "pix", "installments": 1, "feePercent": "0.5", "settlementDays": 0},
	}
	var stone acq
	admin.expect(http.StatusCreated, "POST", "/card-acquirers", map[string]any{"name": "  Stone do caixa 1 ", "rates": rates}, &stone)
	if stone.Name != "Stone do caixa 1" || !stone.Active || len(stone.Rates) != 4 || stone.Rates[0].Modality != "debit" || stone.Rates[2].Installments != 3 {
		t.Fatalf("created: %+v", stone)
	}

	// Regras.
	bad := func(body map[string]any, want string) {
		t.Helper()
		if st, out := admin.raw("POST", "/card-acquirers", body); st == http.StatusCreated || !strings.Contains(out, want) {
			t.Fatalf("want %q: %d %s", want, st, out)
		}
	}
	bad(map[string]any{"name": "stone do CAIXA 1", "rates": []any{}}, "already exists")
	bad(map[string]any{"name": "Cielo", "rates": []map[string]any{{"modality": "debit", "installments": 2, "feePercent": "1", "settlementDays": 1}}}, "always 1 installment")
	bad(map[string]any{"name": "Cielo", "rates": []map[string]any{{"modality": "debit", "installments": 1, "feePercent": "100", "settlementDays": 1}}}, "between 0% and 100%")
	bad(map[string]any{"name": "Cielo", "rates": []map[string]any{
		{"modality": "pix", "installments": 1, "feePercent": "1", "settlementDays": 0},
		{"modality": "pix", "installments": 1, "feePercent": "2", "settlementDays": 0}}}, "repeated")

	// Simulador: R$ 1.000,00 no crédito 3x sem antecipação.
	type sim struct {
		Fee         string `json:"fee"`
		Net         string `json:"net"`
		Settlements []struct {
			Date   string `json:"date"`
			Amount string `json:"amount"`
		} `json:"settlements"`
	}
	var s sim
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/card-acquirers/%d/simulate?amount=1000.00&modality=credit&installments=3", stone.ID), nil, &s)
	today := price.Today()
	if s.Fee != "49.90" || s.Net != "950.10" || len(s.Settlements) != 3 || s.Settlements[0].Date != today.AddDate(0, 0, 30).Format("2006-01-02") {
		t.Fatalf("simulate 3x: %+v", s)
	}
	if st, out := admin.raw("GET", fmt.Sprintf("/card-acquirers/%d/simulate?amount=100.00&modality=credit&installments=6", stone.ID), nil); st != http.StatusUnprocessableEntity || !strings.Contains(out, "no fee") {
		t.Fatalf("no 6x fee: %d %s", st, out)
	}

	// Editar: antecipa o parcelado, tira o Pix, muda o débito; versão velha recusada.
	var upd acq
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/card-acquirers/%d", stone.ID), map[string]any{
		"name": "Stone do caixa 1", "anticipateInstallments": true, "version": stone.Version,
		"rates": []map[string]any{rates[0], rates[1], rates[2]},
	}, &upd)
	if !upd.AnticipateInstallments || len(upd.Rates) != 3 {
		t.Fatalf("updated: %+v", upd)
	}
	admin.expect(http.StatusConflict, "PUT", fmt.Sprintf("/card-acquirers/%d", stone.ID), map[string]any{
		"name": "Stone", "version": stone.Version, "rates": []any{},
	}, nil)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/card-acquirers/%d/simulate?amount=1000.00&modality=credit&installments=3", stone.ID), nil, &s)
	if len(s.Settlements) != 1 || s.Settlements[0].Amount != "950.10" {
		t.Fatalf("anticipated: %+v", s)
	}

	// Inativa some da lista (a não ser pedindo).
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/card-acquirers/%d", stone.ID), map[string]any{
		"name": "Stone do caixa 1", "active": false, "version": upd.Version, "rates": []map[string]any{rates[0]},
	}, &upd)
	var list struct {
		Items []acq `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/card-acquirers", nil, &list)
	if len(list.Items) != 0 {
		t.Fatalf("inactive listed: %+v", list.Items)
	}
	admin.expect(http.StatusOK, "GET", "/card-acquirers?includeInactive=true", nil, &list)
	if len(list.Items) != 1 {
		t.Fatalf("include inactive: %+v", list.Items)
	}

	// O vendedor vê (vai cobrar no cartão), mas não cadastra.
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "v@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "v@test.com", "password": "senha-vend-123"}, nil)
	seller.expect(http.StatusOK, "GET", "/card-acquirers", nil, nil)
	seller.expect(http.StatusForbidden, "POST", "/card-acquirers", map[string]any{"name": "Rede", "rates": []any{}}, nil)
}
