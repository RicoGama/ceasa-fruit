package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Faisão Select, parte 1: ficha no produto, classificar parte do lote,
// desclassificar, saldo separado e a venda sem tocar no lote Select.
func TestIntegrationFaisaoSelect(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	// Produto elegível, com a ficha (espaços e repetidos saem).
	var maca struct {
		ID             int64    `json:"id"`
		SelectEligible bool     `json:"selectEligible"`
		SelectCriteria []string `json:"selectCriteria"`
	}
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{
		"name": "Maçã", "variety": "Gala", "category": "fruit", "stockUnit": "box", "shelfLifeDays": 20,
		"selectEligible": true, "selectCriteria": []string{" Calibre 100 a 120 ", "Sem manchas", "calibre 100 a 120", ""},
	}, &maca)
	if !maca.SelectEligible || strings.Join(maca.SelectCriteria, "|") != "Calibre 100 a 120|Sem manchas" {
		t.Fatalf("product: %+v", maca)
	}
	var pera, sup, cust idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Pera", "category": "fruit", "stockUnit": "box"}, &pera)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "company", "legalName": "Pomar do Sul"}, &sup)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "legalName": "Mercado"}, &cust)

	// Um pallet com 100 caixas (1.800 kg).
	var entry struct {
		Lots []lotResp `json:"lots"`
	}
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{
		"supplierId": sup.ID, "lines": []map[string]any{
			{"productId": maca.ID, "quantity": "100", "weightKg": "1800", "unitCost": "90.00"},
			{"productId": pera.ID, "quantity": "10"},
		},
	}, &entry)
	pallet, peraLot := entry.Lots[0], entry.Lots[1]

	type selLot struct {
		ID             int64    `json:"id"`
		Code           string   `json:"code"`
		Line           string   `json:"line"`
		ParentCode     *string  `json:"parentCode"`
		Balance        string   `json:"balance"`
		Quantity       string   `json:"quantity"`
		WeightKg       *string  `json:"weightKg"`
		UnitCost       *string  `json:"unitCost"`
		ExpiresOn      *string  `json:"expiresOn"`
		SelectCriteria []string `json:"selectCriteria"`
		SelectLot      *struct {
			Code    string `json:"code"`
			Balance string `json:"balance"`
		} `json:"selectLot"`
		Classifications []struct {
			Direction string   `json:"direction"`
			Quantity  string   `json:"quantity"`
			Criteria  []string `json:"criteria"`
			CreatedBy *string  `json:"createdBy"`
		} `json:"classifications"`
		Movements []struct {
			Kind       string  `json:"kind"`
			Quantity   string  `json:"quantity"`
			RelatedLot *string `json:"relatedLot"`
		} `json:"movements"`
	}
	var res struct {
		Lot       selLot `json:"lot"`
		SelectLot selLot `json:"selectLot"`
	}
	path := fmt.Sprintf("/stock/lots/%d/select", pallet.ID)
	crit := []string{"calibre 100 a 120", "Sem  manchas"}

	// Regras: critérios todos, quantidade dentro do saldo, só produto elegível.
	if st, out := admin.raw("POST", path, map[string]any{"quantity": "20", "criteria": crit[:1]}); st != http.StatusUnprocessableEntity || !strings.Contains(out, "Sem manchas") {
		t.Fatalf("missing criteria: %d %s", st, out)
	}
	if st, _ := admin.raw("POST", path, map[string]any{"quantity": "101", "criteria": crit}); st != http.StatusUnprocessableEntity {
		t.Fatalf("over balance: %d", st)
	}
	if st, out := admin.raw("POST", fmt.Sprintf("/stock/lots/%d/select", peraLot.ID), map[string]any{"quantity": "1", "criteria": []string{}}); st != http.StatusUnprocessableEntity || !strings.Contains(out, "not eligible") {
		t.Fatalf("not eligible: %d %s", st, out)
	}

	// 20 das 100 caixas passam: saem do pallet e vão para o lote Select dele.
	admin.expect(http.StatusOK, "POST", path, map[string]any{"quantity": "20", "criteria": crit, "notes": "triagem da manhã"}, &res)
	s := res.SelectLot
	if res.Lot.Balance != "80" || res.Lot.SelectLot == nil || res.Lot.SelectLot.Balance != "20" ||
		s.Line != "select" || s.ParentCode == nil || *s.ParentCode != pallet.Code || s.Balance != "20" || s.Quantity != "20" ||
		s.WeightKg == nil || *s.WeightKg != "360" || s.UnitCost == nil || *s.UnitCost != "90.00" || s.ExpiresOn == nil || *s.ExpiresOn != *pallet.ExpiresOn {
		t.Fatalf("classified: %+v / %+v", res.Lot, s)
	}
	if c := s.Classifications; len(c) != 1 || c[0].Direction != "classify" || len(c[0].Criteria) != 2 || c[0].CreatedBy == nil {
		t.Fatalf("classification record: %+v", c)
	}
	if m := res.Lot.Movements; m[len(m)-1].Kind != "select_out" || m[len(m)-1].Quantity != "-20" || *m[len(m)-1].RelatedLot != s.Code {
		t.Fatalf("parent movement: %+v", m)
	}

	// Mais 5: somam no mesmo lote Select.
	admin.expect(http.StatusOK, "POST", path, map[string]any{"quantity": "5", "criteria": crit}, &res)
	if res.SelectLot.ID != s.ID || res.SelectLot.Balance != "25" || res.Lot.Balance != "75" {
		t.Fatalf("second classification: %+v", res)
	}
	// Um lote Select não se classifica de novo.
	if st, _ := admin.raw("POST", fmt.Sprintf("/stock/lots/%d/select", s.ID), map[string]any{"quantity": "1", "criteria": crit}); st != http.StatusUnprocessableEntity {
		t.Fatalf("select of select: %d", st)
	}

	// Desclassificar 3: voltam para o pallet.
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/stock/lots/%d/unselect", s.ID), map[string]any{"quantity": "3", "notes": "machucou"}, &res)
	if res.SelectLot.Balance != "22" || res.Lot.Balance != "78" {
		t.Fatalf("declassified: %+v", res)
	}
	if st, _ := admin.raw("POST", fmt.Sprintf("/stock/lots/%d/unselect", pallet.ID), map[string]any{"quantity": "1"}); st != http.StatusUnprocessableEntity {
		t.Fatalf("unselect of conventional: %d", st)
	}

	// Saldo separado no resumo por produto.
	var stock struct {
		Items []struct {
			Product struct {
				ID int64 `json:"id"`
			} `json:"product"`
			Balance       string `json:"balance"`
			SelectBalance string `json:"selectBalance"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/stock/products", nil, &stock)
	for _, it := range stock.Items {
		if it.Product.ID == maca.ID && (it.Balance != "78" || it.SelectBalance != "22") {
			t.Fatalf("by product: %+v", it)
		}
	}
	var onlySelect struct {
		Items []selLot `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/stock/lots?line=select", nil, &onlySelect)
	if len(onlySelect.Items) != 1 || onlySelect.Items[0].ID != s.ID {
		t.Fatalf("filter select lots: %+v", onlySelect.Items)
	}

	// A venda (convencional) não tira do lote Select, nem lendo a etiqueta dele.
	type saleR struct {
		ID      int64 `json:"id"`
		Version int32 `json:"version"`
		Items   []struct {
			ID      int64   `json:"id"`
			Missing *string `json:"missing"`
			Lots    []struct {
				LotID int64 `json:"lotId"`
			} `json:"lots"`
		} `json:"items"`
	}
	var sale saleR
	admin.expect(http.StatusCreated, "POST", "/sales", map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "pickup",
		"items": []map[string]any{{"productId": maca.ID, "unitKind": "stock", "quantity": "90", "unitPrice": "100.00"}}}, &sale)
	if st, _ := admin.raw("POST", fmt.Sprintf("/sales/%d/status", sale.ID), map[string]any{"action": "separate", "version": sale.Version,
		"picks": []map[string]any{{"saleItemId": sale.Items[0].ID, "lotId": s.ID}}}); st != http.StatusUnprocessableEntity {
		t.Fatalf("picked a Select lot for a conventional sale: %d", st)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/status", sale.ID), map[string]any{"action": "deliver", "version": sale.Version}, &sale)
	if it := sale.Items[0]; len(it.Lots) != 1 || it.Lots[0].LotID != pallet.ID || it.Missing == nil || *it.Missing != "12" {
		t.Fatalf("sale took from the Select lot? %+v", it)
	}
	var sel selLot
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/lots/%d", s.ID), nil, &sel)
	if sel.Balance != "22" {
		t.Fatalf("select lot touched by the sale: %+v", sel)
	}

	// Só quem tem a permissão classifica (o vendedor não).
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "v@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "v@test.com", "password": "senha-vend-123"}, nil)
	seller.expect(http.StatusForbidden, "POST", path, map[string]any{"quantity": "1", "criteria": crit}, nil)
}
