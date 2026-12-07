package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/price"
)

// Maquininhas, parte B: o recebimento em cartão grava a maquininha, a taxa da
// época, o líquido e os repasses previstos.
func TestIntegrationCardReceipts(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var prod, cust idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Caqui", "category": "fruit", "stockUnit": "box"}, &prod)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Mercado Bom"}, &cust)
	type saleR struct {
		ID           int64             `json:"id"`
		Installments []installmentResp `json:"installments"`
	}
	sale := func(total string) saleR {
		var s saleR
		admin.expect(http.StatusCreated, "POST", "/sales", map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "pickup",
			"items": []map[string]any{{"productId": prod.ID, "unitKind": "stock", "quantity": "10", "unitPrice": total}}}, &s)
		return s
	}
	s1 := sale("100.00") // R$ 1.000,00 à vista
	path := fmt.Sprintf("/receivables/%d/receipts", s1.Installments[0].ID)

	// Sem maquininha cadastrada: cartão como antes (sem taxa).
	var none struct {
		Card *struct{} `json:"card"`
	}
	admin.expect(http.StatusCreated, "POST", path, map[string]any{"amount": "1.00", "method": "card"}, &none)
	if none.Card != nil {
		t.Fatalf("card without machine: %+v", none)
	}

	var stone struct {
		ID int64 `json:"id"`
	}
	admin.expect(http.StatusCreated, "POST", "/card-acquirers", map[string]any{"name": "Stone", "rates": []map[string]any{
		{"modality": "debit", "installments": 1, "feePercent": "1.19", "settlementDays": 1},
		{"modality": "credit", "installments": 3, "feePercent": "4.99", "settlementDays": 30},
		{"modality": "pix", "installments": 1, "feePercent": "0.5", "settlementDays": 0},
	}}, &stone)

	// Regras.
	bad := func(body map[string]any, want string) {
		t.Helper()
		if st, out := admin.raw("POST", path, body); st != http.StatusUnprocessableEntity || !strings.Contains(out, want) {
			t.Fatalf("want %q: %d %s", want, st, out)
		}
	}
	bad(map[string]any{"amount": "10.00", "method": "card"}, "choose the card machine")
	bad(map[string]any{"amount": "10.00", "method": "card", "card": map[string]any{"acquirerId": stone.ID, "modality": "credit", "installments": 6}}, "no fee for this modality")
	bad(map[string]any{"amount": "10.00", "method": "card", "card": map[string]any{"acquirerId": stone.ID, "modality": "pix"}}, "received as Pix")
	bad(map[string]any{"amount": "10.00", "method": "pix", "card": map[string]any{"acquirerId": stone.ID, "modality": "debit"}}, "only use the Pix modality")
	bad(map[string]any{"amount": "10.00", "method": "transfer", "card": map[string]any{"acquirerId": stone.ID, "modality": "debit"}}, "method is not card")
	bad(map[string]any{"amount": "10.00", "method": "card", "card": map[string]any{"acquirerId": stone.ID, "modality": "debit", "installments": 2}}, "always 1 installment")

	// Crédito 3x de R$ 999,00: taxa 4,99% = 49,85; líquido 949,15 em 3 repasses.
	type receiptR struct {
		ID   int64 `json:"id"`
		Card *struct {
			AcquirerName  string  `json:"acquirerName"`
			Modality      string  `json:"modality"`
			Installments  int     `json:"installments"`
			FeePercent    string  `json:"feePercent"`
			Fee           string  `json:"fee"`
			Net           string  `json:"net"`
			Authorization *string `json:"authorization"`
			Settlements   []struct {
				ExpectedOn string `json:"expectedOn"`
				Amount     string `json:"amount"`
			} `json:"settlements"`
		} `json:"card"`
	}
	var r receiptR
	admin.expect(http.StatusCreated, "POST", path, map[string]any{"amount": "999.00", "method": "card",
		"card": map[string]any{"acquirerId": stone.ID, "modality": "credit", "installments": 3, "authorization": " 123456 "}}, &r)
	c := r.Card
	today := price.Today()
	if c == nil || c.AcquirerName != "Stone" || c.FeePercent != "4.99" || c.Fee != "49.85" || c.Net != "949.15" || *c.Authorization != "123456" ||
		len(c.Settlements) != 3 || c.Settlements[0].ExpectedOn != today.AddDate(0, 0, 30).Format("2006-01-02") ||
		c.Settlements[0].Amount != "316.39" || c.Settlements[2].Amount != "316.38" {
		t.Fatalf("credit 3x: %+v", c)
	}

	// Mudar a taxa depois não muda o recebimento já feito.
	var list struct {
		Items []struct {
			Version int32 `json:"version"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/card-acquirers", nil, &list)
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/card-acquirers/%d", stone.ID), map[string]any{"name": "Stone", "version": list.Items[0].Version,
		"rates": []map[string]any{{"modality": "credit", "installments": 3, "feePercent": "9.99", "settlementDays": 30},
			{"modality": "pix", "installments": 1, "feePercent": "0.5", "settlementDays": 0}}}, nil)
	var receipts struct {
		Items []receiptR `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d/receipts", s1.ID), nil, &receipts)
	if got := receipts.Items[len(receipts.Items)-1].Card; got == nil || got.Fee != "49.85" {
		t.Fatalf("old receipt changed with the new fee: %+v", got)
	}

	// Pix pela maquininha (outra venda).
	s2 := sale("20.00")
	var pix receiptR
	admin.expect(http.StatusCreated, "POST", fmt.Sprintf("/receivables/%d/receipts", s2.Installments[0].ID), map[string]any{"amount": "200.00", "method": "pix",
		"card": map[string]any{"acquirerId": stone.ID, "modality": "pix"}}, &pix)
	if pix.Card == nil || pix.Card.Fee != "1.00" || pix.Card.Net != "199.00" || pix.Card.Settlements[0].ExpectedOn != today.Format("2006-01-02") {
		t.Fatalf("pix: %+v", pix.Card)
	}
	// Pix direto na conta (sem maquininha) continua valendo.
	s3 := sale("1.00")
	admin.expect(http.StatusCreated, "POST", fmt.Sprintf("/receivables/%d/receipts", s3.Installments[0].ID), map[string]any{"amount": "10.00", "method": "pix"}, nil)

	// Cartões a receber: os 3 repasses do crédito e o do Pix.
	var sets struct {
		Items []struct {
			ExpectedOn string `json:"expectedOn"`
			Amount     string `json:"amount"`
			SaleNumber int64  `json:"saleNumber"`
		} `json:"items"`
		Days []struct {
			Date  string `json:"date"`
			Total string `json:"total"`
		} `json:"days"`
		Total string `json:"total"`
	}
	q := fmt.Sprintf("/card-settlements?from=%s&to=%s", today.Format("2006-01-02"), today.AddDate(0, 0, 90).Format("2006-01-02"))
	admin.expect(http.StatusOK, "GET", q, nil, &sets)
	if len(sets.Items) != 4 || sets.Total != "1148.15" || len(sets.Days) != 4 || sets.Days[0].Total != "199.00" {
		t.Fatalf("settlements: %+v", sets)
	}

	// Estornar o recebimento tira os repasses da previsão.
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/receipts/%d/reverse", r.ID), map[string]any{"reason": "passou errado"}, nil)
	admin.expect(http.StatusOK, "GET", q, nil, &sets)
	if len(sets.Items) != 1 || sets.Total != "199.00" {
		t.Fatalf("after reversal: %+v", sets)
	}
}
