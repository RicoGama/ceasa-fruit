package server

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

// sendLotPhoto envia a foto como a tela envia (multipart/form-data).
func (c *client) sendLotPhoto(lotID int64, data []byte, caption string) (int, string) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("file", "foto.png")
	_, _ = fw.Write(data)
	if caption != "" {
		_ = w.WriteField("caption", caption)
	}
	_ = w.Close()
	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/stock/lots/%d/photos", c.base, lotID), &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func TestIntegrationLotQuality(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var tomato, sup, cust idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Tomate", "category": "vegetable", "stockUnit": "box", "shelfLifeDays": 10}, &tomato)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "company", "legalName": "Fazenda Boa"}, &sup)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "legalName": "Mercado"}, &cust)

	type lotR struct {
		ID             int64   `json:"id"`
		Code           string  `json:"code"`
		Balance        string  `json:"balance"`
		HoldReason     *string `json:"holdReason"`
		PriorityReason *string `json:"priorityReason"`
		Photos         int     `json:"photos"`
		Events         []struct {
			Kind  string  `json:"kind"`
			Notes *string `json:"notes"`
		} `json:"events"`
		PhotoList []struct {
			ID      int64   `json:"id"`
			Caption *string `json:"caption"`
		} `json:"photoList"`
	}
	var e1, e2 struct {
		Lots []lotR `json:"lots"`
	}
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{"supplierId": sup.ID, "receivedOn": day(-2),
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "10"}}}, &e1)
	// Chega em avaliação: fica fora da venda.
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{"supplierId": sup.ID,
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "10", "holdReason": "Avaliar maturação"}}}, &e2)
	a, b := e1.Lots[0], e2.Lots[0]
	if b.HoldReason == nil || *b.HoldReason != "Avaliar maturação" || a.HoldReason != nil {
		t.Fatalf("hold on entry: %+v %+v", a, b)
	}
	var stockP struct {
		Items []struct {
			Balance, Held, Available string
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/stock/products?search=Tomate", nil, &stockP)
	if p := stockP.Items[0]; p.Balance != "20" || p.Held != "10" || p.Available != "10" {
		t.Fatalf("stock with hold: %+v", p)
	}

	// --- Pedidos com falta: o saldo livre (10) vai para quem entrega antes ------------------
	type saleR struct {
		ID      int64 `json:"id"`
		Version int32 `json:"version"`
		Items   []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	order := func(qty, delivery string) map[string]any {
		return map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "delivery", "deliveryDate": delivery,
			"items": []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": qty, "unitPrice": "90.00"}}}
	}
	var s1, s2 saleR
	admin.expect(http.StatusCreated, "POST", "/sales", order("5", day(2)), &s2) // vendido antes, entrega depois
	admin.expect(http.StatusCreated, "POST", "/sales", order("8", day(1)), &s1)
	type shortR struct {
		Items []struct {
			SaleID  int64 `json:"saleId"`
			Waiting bool  `json:"waiting"`
			Items   []struct {
				Ordered, Short, Free string
			} `json:"items"`
		} `json:"items"`
		Pending int `json:"pending"`
	}
	var sh shortR
	admin.expect(http.StatusOK, "GET", "/stock/shortages", nil, &sh)
	if len(sh.Items) != 1 || sh.Items[0].SaleID != s2.ID || sh.Pending != 1 ||
		sh.Items[0].Items[0].Short != "3" || sh.Items[0].Items[0].Free != "10" || sh.Items[0].Items[0].Ordered != "5" {
		t.Fatalf("shortages: %+v", sh)
	}
	admin.expect(http.StatusNoContent, "POST", fmt.Sprintf("/stock/shortages/%d/wait", s2.ID), map[string]any{"note": "Chega amanhã"}, nil)
	admin.expect(http.StatusOK, "GET", "/stock/shortages", nil, &sh)
	if sh.Pending != 0 || !sh.Items[0].Waiting {
		t.Fatalf("waiting: %+v", sh)
	}
	admin.expect(http.StatusNoContent, "DELETE", fmt.Sprintf("/stock/shortages/%d/wait", s2.ID), nil, nil)

	// Liberar o lote em avaliação acaba com a falta.
	lb := fmt.Sprintf("/stock/lots/%d", b.ID)
	admin.expect(http.StatusOK, "POST", lb+"/release", map[string]any{"notes": "Boa para venda"}, &b)
	admin.expect(http.StatusOK, "GET", "/stock/shortages", nil, &sh)
	if len(sh.Items) != 0 || sh.Pending != 0 {
		t.Fatalf("after release: %+v", sh)
	}
	if st, _ := admin.raw("POST", lb+"/release", map[string]any{}); st != http.StatusConflict {
		t.Fatalf("release twice: %d", st)
	}

	// --- Prioridade: o lote novo, marcado, sai antes do antigo ----------------------------------
	admin.expect(http.StatusOK, "PUT", lb+"/priority", map[string]any{"reason": "Amadurecendo rápido"}, &b)
	var picking struct {
		Lines []struct {
			Plan []struct {
				LotID    int64   `json:"lotId"`
				Priority *string `json:"priority"`
			} `json:"plan"`
		} `json:"lines"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d/picking", s1.ID), nil, &picking)
	if p := picking.Lines[0].Plan; len(p) != 1 || p[0].LotID != b.ID || p[0].Priority == nil {
		t.Fatalf("priority picking: %+v", picking)
	}

	// --- Em avaliação não sai nem lido na etiqueta --------------------------------------------
	la := fmt.Sprintf("/stock/lots/%d", a.ID)
	admin.expect(http.StatusOK, "POST", la+"/hold", map[string]any{"reason": "Manchas"}, &a)
	if st, out := admin.raw("POST", fmt.Sprintf("/sales/%d/status", s1.ID), map[string]any{"action": "separate", "version": s1.Version,
		"picks": []map[string]any{{"saleItemId": s1.Items[0].ID, "lotId": a.ID}}}); st != http.StatusUnprocessableEntity || !strings.Contains(out, "on hold") {
		t.Fatalf("pick held lot: %d %s", st, out)
	}
	var held struct {
		Items []struct {
			ID         int64  `json:"id"`
			HoldReason string `json:"holdReason"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/stock/held", nil, &held)
	if len(held.Items) != 1 || held.Items[0].ID != a.ID || held.Items[0].HoldReason != "Manchas" {
		t.Fatalf("held list: %+v", held)
	}
	// Separar sem escolher: sai do lote livre (o marcado), não do em avaliação.
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/status", s1.ID), map[string]any{"action": "separate", "version": s1.Version}, nil)
	admin.expect(http.StatusOK, "GET", la, nil, &a)
	if a.Balance != "10" {
		t.Fatalf("held lot was used: %+v", a)
	}

	// --- Fotos ----------------------------------------------------------------------------
	var img bytes.Buffer
	_ = png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	if st, out := admin.sendLotPhoto(a.ID, img.Bytes(), "Manchas na casca"); st != http.StatusCreated {
		t.Fatalf("photo: %d %s", st, out)
	}
	if st, _ := admin.sendLotPhoto(a.ID, []byte("não é imagem"), ""); st != http.StatusUnprocessableEntity {
		t.Fatalf("text as photo: %d", st)
	}
	admin.expect(http.StatusOK, "GET", la, nil, &a)
	if a.Photos != 1 || len(a.PhotoList) != 1 || *a.PhotoList[0].Caption != "Manchas na casca" {
		t.Fatalf("photos: %+v", a)
	}
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s%s/photos/%d", env.srv.URL, la, a.PhotoList[0].ID), nil)
	resp, err := admin.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" || !bytes.Equal(got, img.Bytes()) {
		t.Fatalf("photo download: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	admin.expect(http.StatusOK, "DELETE", fmt.Sprintf("%s/photos/%d", la, a.PhotoList[0].ID), nil, &a)
	kinds := []string{}
	for _, e := range a.Events {
		kinds = append(kinds, e.Kind)
	}
	if a.Photos != 0 || strings.Join(kinds, " ") != "hold photo_added photo_removed" {
		t.Fatalf("events: %v %+v", kinds, a)
	}
	admin.expect(http.StatusOK, "GET", lb, nil, &b)
	kinds = kinds[:0]
	for _, e := range b.Events {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, " ") != "hold release priority_on" {
		t.Fatalf("events b: %v", kinds)
	}
}
