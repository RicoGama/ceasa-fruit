package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/sheet"
)

// makeXLSX monta uma planilha .xlsx mínima (texto como inlineStr, números em
// <v>), com linhas vazias formatadas no fim, como as que o Excel deixa.
func makeXLSX(t *testing.T, rows [][]string, extra ...[]byte) []byte {
	t.Helper()
	var sheetXML strings.Builder
	sheetXML.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for r, row := range rows {
		fmt.Fprintf(&sheetXML, `<row r="%d">`, r+1)
		for c, v := range row {
			if v == "" {
				continue
			}
			ref := fmt.Sprintf("%s%d", sheet.ColName(c), r+1)
			if _, err := fmt.Sscanf(v, "%g", new(float64)); err == nil && !strings.ContainsAny(v, "-xX ") {
				fmt.Fprintf(&sheetXML, `<c r="%s"><v>%s</v></c>`, ref, v)
			} else {
				fmt.Fprintf(&sheetXML, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, ref, v)
			}
		}
		sheetXML.WriteString(`</row>`)
	}
	for r := len(rows) + 1; r < len(rows)+400; r++ { // "formatada até lá embaixo"
		fmt.Fprintf(&sheetXML, `<row r="%d" s="5" customFormat="1"><c r="A%d" s="5"/></row>`, r, r)
	}
	sheetXML.WriteString(`</sheetData></worksheet>`)
	files := map[string]string{
		"[Content_Types].xml":        `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`,
		"xl/workbook.xml":            `<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="MAPA" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   sheetXML.String(),
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, _ := zw.Create(name)
		_, _ = io.WriteString(w, content)
	}
	for i, b := range extra { // imagens, macro: deixam o arquivo grande
		w, _ := zw.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("xl/media/image%d.bin", i), Method: zip.Store})
		_, _ = w.Write(b)
	}
	_ = zw.Close()
	return buf.Bytes()
}

type mapResp struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
	Stores []struct {
		ID          int64   `json:"id"`
		Code        string  `json:"code"`
		Name        string  `json:"name"`
		BillingName *string `json:"billingName"`
		Total       string  `json:"total"`
		SaleID      *int64  `json:"saleId"`
		SaleNumber  *int64  `json:"saleNumber"`
	} `json:"stores"`
	Lines []struct {
		ProductID     int64    `json:"productId"`
		Factor        string   `json:"factor"`
		UnitPrice     string   `json:"unitPrice"`
		Quantities    []string `json:"quantities"`
		TotalQuantity string   `json:"totalQuantity"`
		StockQuantity string   `json:"stockQuantity"`
		Total         string   `json:"total"`
		NotMultiple   []int    `json:"notMultiple"`
		Available     *string  `json:"available"`
	} `json:"lines"`
	Total   string `json:"total"`
	Version int32  `json:"version"`
}

// Mapa de pedido por lojas: importar a planilha, conferir, gravar (e aprender
// lojas e códigos), confirmar = uma venda por loja.
func TestIntegrationStoreOrders(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var rede, filial, abacate, ovo idResp
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "legalName": "Rede Bom Preço Ltda"}, &rede)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "legalName": "Bom Preço Filial Guadalupe"}, &filial)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Abacate", "variety": "Breda", "category": "fruit", "stockUnit": "box"}, &abacate)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Ovo Branco", "category": "egg", "stockUnit": "unit"}, &ovo)

	// A planilha no formato da rede: código da loja em cima, nomes, COD, descrição, embalagem, CUSTOS, lojas, TOTAL.
	xlsx := makeXLSX(t, [][]string{
		{"REDE", "", "", "", "63", "65", "67", ""},
		{"COD", "", "", "CUSTOS", "Vicente", "Guadalupe", "Caxias", "TOTAL"},
		{"1632-147", "HF.ABACATE KG", "20", "4", "100", "200", "", "300"},
		{"21825-127", "HF.OVO BCO GD PVC 30 UNIDADES", "", "14", "750", "", "1000", "1750"},
		{"9999-1", "HF.LICHIA", "10", "30", "", "", "", ""}, // sem pedido: sai
	})
	importMap := func(file []byte, idemKey ...string) (int, string) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("customerId", fmt.Sprint(rede.ID))
		fw, _ := w.CreateFormFile("file", "MAPA - 80.xlsm")
		_, _ = fw.Write(file)
		_ = w.Close()
		req, _ := http.NewRequest(http.MethodPost, env.srv.URL+"/store-orders/import", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		if len(idemKey) > 0 {
			req.Header.Set("Idempotency-Key", idemKey[0])
		}
		resp, err := admin.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	type previewR struct {
		SourceFile string `json:"sourceFile"`
		Stores     []struct {
			Code    string `json:"code"`
			Name    string `json:"name"`
			StoreID *int64 `json:"storeId"`
		} `json:"stores"`
		Lines []struct {
			CustomerCode string   `json:"customerCode"`
			Description  string   `json:"description"`
			Factor       string   `json:"factor"`
			UnitPrice    string   `json:"unitPrice"`
			ProductID    *int64   `json:"productId"`
			Known        bool     `json:"known"`
			Quantities   []string `json:"quantities"`
		} `json:"lines"`
	}
	st, body := importMap(xlsx)
	if st != http.StatusOK {
		t.Fatalf("import: %d %s", st, body)
	}
	var pv previewR
	_ = json.Unmarshal([]byte(body), &pv)
	if len(pv.Stores) != 3 || pv.Stores[0].Code != "63" || pv.Stores[0].StoreID != nil || len(pv.Lines) != 2 {
		t.Fatalf("preview: %+v", pv)
	}
	l0, l1 := pv.Lines[0], pv.Lines[1]
	if l0.Factor != "20" || l0.UnitPrice != "4.00" || l0.ProductID == nil || *l0.ProductID != abacate.ID || l0.Known ||
		strings.Join(l0.Quantities, ",") != "100,200,0" {
		t.Fatalf("line abacate: %+v", l0)
	}
	if l1.ProductID == nil || *l1.ProductID != ovo.ID || l1.Factor != "1" {
		t.Fatalf("line ovo: %+v", l1)
	}
	// Planilha grande (35 MB na vida real), com a chave de pedido repetido
	// que a tela sempre manda: o corpo não pode ser cortado.
	big := make([]byte, 12<<20)
	for i := range big {
		big[i] = byte(i*7 + i>>8)
	}
	bigXLSX := makeXLSX(t, [][]string{
		{"REDE", "", "", "", "63"},
		{"COD", "", "", "CUSTOS", "Vicente", "TOTAL"},
		{"1632-147", "HF.ABACATE KG", "20", "4", "100", "100"},
	}, big)
	if st, out := importMap(bigXLSX, "6b4d60cd-3066-4cb5-b10a-da6cafbdeecc"); st != http.StatusOK || !strings.Contains(out, "Vicente") {
		t.Fatalf("big file with Idempotency-Key: %d %.300s", st, out)
	}
	if st, out := importMap([]byte("não é planilha")); st != http.StatusUnprocessableEntity || !strings.Contains(out, "xlsx") {
		t.Fatalf("bad file: %d %s", st, out)
	}

	// Gravar o mapa (lojas novas são criadas; códigos aprendidos). Guadalupe
	// fatura no cadastro da filial: depois de criada, ligamos.
	fields := func() map[string]any {
		stores := []map[string]any{}
		for _, s := range pv.Stores {
			stores = append(stores, map[string]any{"code": s.Code, "name": s.Name})
		}
		lines := []map[string]any{}
		for _, l := range pv.Lines {
			lines = append(lines, map[string]any{"productId": *l.ProductID, "customerCode": l.CustomerCode, "customerDescription": l.Description,
				"factor": l.Factor, "unitPrice": l.UnitPrice, "quantities": l.Quantities})
		}
		return map[string]any{"deliveryDate": "2026-12-17", "stores": stores, "lines": lines}
	}
	create := fields()
	create["customerId"] = rede.ID
	create["sourceFile"] = pv.SourceFile
	var m mapResp
	admin.expect(http.StatusCreated, "POST", "/store-orders", create, &m)
	if m.Status != "draft" || len(m.Stores) != 3 || len(m.Lines) != 2 {
		t.Fatalf("map: %+v", m)
	}
	ab := m.Lines[0]
	// 300 kg a R$ 4 = 1.200; 15 caixas de 20 kg. Ovos 1.750 × 14 = 24.500.
	if ab.TotalQuantity != "300" || ab.StockQuantity != "15" || ab.Total != "1200.00" || len(ab.NotMultiple) != 0 || ab.Available == nil ||
		m.Total != "25700.00" || m.Stores[0].Total != "10900.00" {
		t.Fatalf("totals: %+v", m)
	}

	// Lojas e códigos aprendidos: a próxima planilha já vem reconhecida.
	var stores struct {
		Items []struct {
			ID      int64  `json:"id"`
			Code    string `json:"code"`
			Name    string `json:"name"`
			Version int32  `json:"version"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/customers/%d/stores", rede.ID), nil, &stores)
	if len(stores.Items) != 3 {
		t.Fatalf("stores learned: %+v", stores)
	}
	g := stores.Items[1]
	if st, out := admin.raw("PUT", fmt.Sprintf("/customers/%d/stores/%d", rede.ID, g.ID), map[string]any{"code": g.Code, "name": "Guadalupe", "billingCustomerId": filial.ID, "active": true, "version": g.Version}); st != 200 {
		t.Fatalf("%d %s", st, out)
	}
	admin.expect(http.StatusUnprocessableEntity, "POST", fmt.Sprintf("/customers/%d/stores", rede.ID), map[string]any{"code": "63", "name": "Outra"}, nil)
	_, body = importMap(xlsx)
	_ = json.Unmarshal([]byte(body), &pv)
	if pv.Stores[0].StoreID == nil || !pv.Lines[0].Known || !pv.Lines[1].Known {
		t.Fatalf("second import not recognized: %+v", pv)
	}

	// Alterar o rascunho: Vicente pede 110 kg (não fecha a caixa de 20).
	upd := fields()
	upd["stores"] = []map[string]any{{"storeId": *pv.Stores[0].StoreID}, {"storeId": *pv.Stores[1].StoreID}, {"storeId": *pv.Stores[2].StoreID}}
	upd["lines"].([]map[string]any)[0]["quantities"] = []string{"110", "200", "0"}
	upd["version"] = m.Version
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/store-orders/%d", m.ID), upd, &m)
	if len(m.Lines[0].NotMultiple) != 1 || m.Lines[0].StockQuantity != "15.5" {
		t.Fatalf("not multiple: %+v", m.Lines[0])
	}
	admin.expect(http.StatusConflict, "PUT", fmt.Sprintf("/store-orders/%d", m.ID), upd, nil) // versão velha

	// Confirmar: uma venda por loja, no box, entrega na data do mapa.
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/store-orders/%d/confirm", m.ID), map[string]any{"version": m.Version}, &m)
	if m.Status != "confirmed" {
		t.Fatalf("confirmed: %+v", m)
	}
	for _, s := range m.Stores {
		if s.SaleID == nil {
			t.Fatalf("store without sale: %+v", s)
		}
	}
	type saleR struct {
		Customer *struct {
			ID int64 `json:"id"`
		} `json:"customer"`
		DeliveryMode string `json:"deliveryMode"`
		DeliveryDate string `json:"deliveryDate"`
		Total        string `json:"total"`
		Items        []struct {
			Quantity  string `json:"quantity"`
			UnitPrice string `json:"unitPrice"`
			Total     string `json:"total"`
		} `json:"items"`
		Notes *string `json:"notes"`
	}
	var vicente, guadalupe saleR
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d", *m.Stores[0].SaleID), nil, &vicente)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d", *m.Stores[1].SaleID), nil, &guadalupe)
	// Vicente: 110 kg = 5,5 caixas a R$ 80 (= 440) + 750 ovos a R$ 14 (= 10.500).
	if vicente.Customer == nil || vicente.Customer.ID != rede.ID || vicente.DeliveryMode != "delivery" || vicente.DeliveryDate != "2026-12-17" ||
		vicente.Items[0].Quantity != "5.5" || vicente.Items[0].UnitPrice != "80.00" || vicente.Total != "10940.00" ||
		vicente.Notes == nil || !strings.Contains(*vicente.Notes, "loja 63") {
		t.Fatalf("sale Vicente: %+v", vicente)
	}
	if guadalupe.Customer == nil || guadalupe.Customer.ID != filial.ID || guadalupe.Total != "800.00" {
		t.Fatalf("sale Guadalupe (branch): %+v", guadalupe)
	}
	admin.expect(http.StatusConflict, "POST", fmt.Sprintf("/store-orders/%d/confirm", m.ID), map[string]any{"version": m.Version}, nil)
	if st, out := admin.raw("POST", fmt.Sprintf("/store-orders/%d/cancel", m.ID), map[string]any{"reason": "x", "version": m.Version}); st != http.StatusConflict {
		t.Fatalf("cancel confirmed: %d %s", st, out)
	}

	// Rascunho cancelado; a lista mostra os dois.
	create2 := fields()
	create2["customerId"] = rede.ID
	var m2 mapResp
	admin.expect(http.StatusCreated, "POST", "/store-orders", create2, &m2)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/store-orders/%d/cancel", m2.ID), map[string]any{"reason": "Mapa repetido", "version": m2.Version}, &m2)
	if m2.Status != "cancelled" {
		t.Fatalf("cancelled: %+v", m2)
	}
	var list struct {
		Items []struct {
			ID     int64  `json:"id"`
			Status string `json:"status"`
			Stores int    `json:"stores"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/store-orders", nil, &list)
	if len(list.Items) != 2 {
		t.Fatalf("list: %+v", list)
	}
}
