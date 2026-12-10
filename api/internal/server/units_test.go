package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Boxes: cada box tem o seu estoque, os seus balcões e as suas vendas; a
// venda só baixa lotes do box dela; o gestor vê cada box ou tudo somado.
func TestIntegrationUnits(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	type unitR struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		IsMain    bool   `json:"isMain"`
		Active    bool   `json:"active"`
		Locations int    `json:"locations"`
		Lots      int    `json:"lots"`
		Version   int32  `json:"version"`
	}
	var units struct {
		Items []unitR `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/units", nil, &units)
	if len(units.Items) != 1 || !units.Items[0].IsMain {
		t.Fatalf("units: %+v", units.Items)
	}
	main := units.Items[0]

	// --- Box novo: nasce com o seu local padrão ----------------------------------------
	var box2 unitR
	admin.expect(http.StatusCreated, "POST", "/units", map[string]any{"name": "Box 2"}, &box2)
	if box2.IsMain || box2.Locations != 1 {
		t.Fatalf("box 2: %+v", box2)
	}
	if st, _ := admin.raw("POST", "/units", map[string]any{"name": "box 2"}); st != http.StatusConflict {
		t.Fatalf("duplicate name: %d", st)
	}
	var locs struct {
		Items []struct {
			ID        int64  `json:"id"`
			UnitID    int64  `json:"unitId"`
			Name      string `json:"name"`
			IsDefault bool   `json:"isDefault"`
			Version   int32  `json:"version"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock-locations?unitId=%d", box2.ID), nil, &locs)
	if len(locs.Items) != 1 || !locs.Items[0].IsDefault || locs.Items[0].UnitID != box2.ID {
		t.Fatalf("box 2 locations: %+v", locs.Items)
	}
	box2Loc := locs.Items[0]
	// O mesmo nome de local nos dois boxes; uma câmara no box 2.
	var cold struct {
		ID     int64 `json:"id"`
		UnitID int64 `json:"unitId"`
	}
	admin.expect(http.StatusCreated, "POST", "/stock-locations", map[string]any{"unitId": box2.ID, "name": "Câmara 1", "kind": "cold_room"}, &cold)
	admin.expect(http.StatusCreated, "POST", "/stock-locations", map[string]any{"unitId": main.ID, "name": "Câmara 1", "kind": "cold_room"}, nil)
	if cold.UnitID != box2.ID {
		t.Fatalf("cold room: %+v", cold)
	}

	// --- Entradas: 5 caixas no principal, 10 no box 2 ---------------------------------------
	var tomato, sup idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Tomate", "category": "vegetable", "stockUnit": "box"}, &tomato)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "company", "legalName": "Fazenda Boa"}, &sup)
	type entryR struct {
		Lots []struct {
			ID       int64 `json:"id"`
			Version  int32 `json:"version"`
			Location struct {
				ID int64 `json:"id"`
			} `json:"location"`
			Unit struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"unit"`
		} `json:"lots"`
	}
	var eMain, eBox2 entryR
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{"supplierId": sup.ID,
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "5"}}}, &eMain)
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{"supplierId": sup.ID, "unitId": box2.ID,
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "10"}}}, &eBox2)
	if eMain.Lots[0].Unit.ID != main.ID || eBox2.Lots[0].Unit.ID != box2.ID || eBox2.Lots[0].Location.ID != box2Loc.ID {
		t.Fatalf("entries: %+v / %+v", eMain, eBox2)
	}
	// Local de outro box na entrada: recusado.
	if st, out := admin.raw("POST", "/stock/entries", map[string]any{"supplierId": sup.ID, "unitId": main.ID,
		"lines": []map[string]any{{"productId": tomato.ID, "quantity": "1", "locationId": cold.ID}}}); st != http.StatusUnprocessableEntity ||
		!strings.Contains(out, "in this box") {
		t.Fatalf("location of another box: %d %s", st, out)
	}
	lotMain, lotBox2 := eMain.Lots[0], eBox2.Lots[0]

	balance := func(unitQuery string) string {
		t.Helper()
		var p struct {
			Items []struct {
				Product struct {
					ID int64 `json:"id"`
				} `json:"product"`
				Balance   string `json:"balance"`
				Available string `json:"available"`
			} `json:"items"`
		}
		admin.expect(http.StatusOK, "GET", "/stock/products"+unitQuery, nil, &p)
		for _, it := range p.Items {
			if it.Product.ID == tomato.ID {
				return it.Balance + "/" + it.Available
			}
		}
		return "?"
	}
	if b := balance(""); b != "15/15" {
		t.Fatalf("all boxes: %s", b)
	}
	if b := balance(fmt.Sprintf("?unitId=%d", main.ID)); b != "5/5" {
		t.Fatalf("main: %s", b)
	}
	if b := balance(fmt.Sprintf("?unitId=%d", box2.ID)); b != "10/10" {
		t.Fatalf("box 2: %s", b)
	}

	// --- Venda no box 2: reserva e baixa só no box 2 -------------------------------------------
	type saleR struct {
		ID       int64  `json:"id"`
		UnitID   int64  `json:"unitId"`
		UnitName string `json:"unitName"`
		Version  int32  `json:"version"`
		Items    []struct {
			ID      int64   `json:"id"`
			Missing *string `json:"missing"`
			Lots    []struct {
				LotID    int64  `json:"lotId"`
				Quantity string `json:"quantity"`
			} `json:"lots"`
		} `json:"items"`
	}
	sale := func(unitID int64, qty string, deliver bool) map[string]any {
		b := map[string]any{"channel": "counter", "deliveryMode": "pickup", "deliverNow": deliver,
			"items": []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": qty, "unitPrice": "50.00"}}}
		if unitID > 0 {
			b["unitId"] = unitID
		}
		return b
	}
	var order saleR
	admin.expect(http.StatusCreated, "POST", "/sales", sale(box2.ID, "4", false), &order)
	if order.UnitID != box2.ID || order.UnitName != "Box 2" {
		t.Fatalf("order: %+v", order)
	}
	var av struct {
		Balance   string `json:"balance"`
		Available string `json:"available"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/products/%d/availability?unitId=%d", tomato.ID, box2.ID), nil, &av)
	if av.Balance != "10" || av.Available != "6" {
		t.Fatalf("box 2 availability: %+v", av)
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/products/%d/availability?unitId=%d", tomato.ID, main.ID), nil, &av)
	if av.Available != "5" {
		t.Fatalf("main availability: %+v", av)
	}
	// Separação: a sugestão só traz lotes do box 2; o lote do principal é recusado.
	var picking struct {
		Lines []struct {
			Plan []struct {
				LotID int64 `json:"lotId"`
			} `json:"plan"`
			Options []struct {
				LotID int64 `json:"lotId"`
			} `json:"options"`
		} `json:"lines"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d/picking", order.ID), nil, &picking)
	if !strings.Contains(fmt.Sprint(picking), fmt.Sprint(lotBox2.ID)) || strings.Contains(fmt.Sprint(picking), fmt.Sprint(lotMain.ID)) {
		t.Fatalf("picking: %+v", picking)
	}
	if st, out := admin.raw("POST", fmt.Sprintf("/sales/%d/status", order.ID), map[string]any{"action": "separate", "version": order.Version,
		"picks": []map[string]any{{"saleItemId": order.Items[0].ID, "lotId": lotMain.ID}}}); st != http.StatusUnprocessableEntity ||
		!strings.Contains(out, "another box") {
		t.Fatalf("pick from another box: %d %s", st, out)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/status", order.ID), map[string]any{"action": "separate", "version": order.Version}, &order)
	if len(order.Items[0].Lots) != 1 || order.Items[0].Lots[0].LotID != lotBox2.ID {
		t.Fatalf("separated: %+v", order)
	}

	// --- Balcão do principal: 7 caixas, só 5 no box; não pega do box 2 -------------------------
	var counter saleR
	admin.expect(http.StatusCreated, "POST", "/sales", sale(main.ID, "7", true), &counter)
	if counter.UnitID != main.ID || counter.Items[0].Missing == nil || *counter.Items[0].Missing != "2" ||
		len(counter.Items[0].Lots) != 1 || counter.Items[0].Lots[0].LotID != lotMain.ID {
		t.Fatalf("counter sale: %+v", counter)
	}
	if b := balance(fmt.Sprintf("?unitId=%d", box2.ID)); b != "6/6" {
		t.Fatalf("box 2 after: %s", b)
	}
	var list struct {
		Items []saleR `json:"items"`
		Total int     `json:"total"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales?unitId=%d", box2.ID), nil, &list)
	if list.Total != 1 || list.Items[0].ID != order.ID {
		t.Fatalf("sales of box 2: %+v", list)
	}

	// --- Lote não muda de box por "mudar de local" ----------------------------------------------
	if st, out := admin.raw("PUT", fmt.Sprintf("/stock/lots/%d/location", lotBox2.ID),
		map[string]any{"locationId": lotMain.Location.ID, "version": lotBox2.Version}); st != http.StatusConflict || !strings.Contains(out, "transfer") {
		t.Fatalf("move to another box: %d %s", st, out)
	}

	// --- Balcões por box: o mesmo nome nos dois ---------------------------------------------
	var reg struct {
		ID       int64  `json:"id"`
		UnitID   int64  `json:"unitId"`
		UnitName string `json:"unitName"`
	}
	admin.expect(http.StatusCreated, "POST", "/cash/registers", map[string]any{"unitId": box2.ID, "name": "Balcão 1"}, &reg)
	if reg.UnitID != box2.ID || reg.UnitName != "Box 2" {
		t.Fatalf("register: %+v", reg)
	}

	// --- Box de trabalho: a venda sem box vai para o box da pessoa -------------------------------
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{"name": "Vendedor do box 2", "email": "v2@test.com",
		"roleId": roleID(t, env.pool, "seller"), "password": "senha-teste-123", "unitId": box2.ID}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "v2@test.com", "password": "senha-teste-123"}, nil)
	var me struct {
		User struct {
			UnitID *int64 `json:"unitId"`
		} `json:"user"`
	}
	seller.expect(http.StatusOK, "GET", "/auth/me", nil, &me)
	if me.User.UnitID == nil || *me.User.UnitID != box2.ID {
		t.Fatalf("me: %+v", me)
	}
	var mine saleR
	seller.expect(http.StatusCreated, "POST", "/sales", sale(0, "1", false), &mine)
	if mine.UnitID != box2.ID {
		t.Fatalf("sale without box: %+v", mine)
	}
	if st, _ := admin.raw("POST", "/sales", sale(999999, "1", false)); st != http.StatusUnprocessableEntity {
		t.Fatalf("unknown box: %d", st)
	}

	// --- Desativar: só box vazio; o principal nunca ---------------------------------------------
	admin.expect(http.StatusOK, "GET", "/units", nil, &units)
	for _, u := range units.Items {
		if u.ID == box2.ID {
			box2 = u
		}
	}
	if box2.Lots != 1 {
		t.Fatalf("box 2 lots: %+v", box2)
	}
	if st, out := admin.raw("PUT", fmt.Sprintf("/units/%d", box2.ID), map[string]any{"name": "Box 2", "isMain": false, "active": false,
		"version": box2.Version}); st != http.StatusConflict || !strings.Contains(out, "stock") {
		t.Fatalf("deactivate with stock: %d %s", st, out)
	}
	if st, _ := admin.raw("PUT", fmt.Sprintf("/units/%d", main.ID), map[string]any{"name": main.Name, "isMain": false, "active": true,
		"version": main.Version}); st != http.StatusUnprocessableEntity {
		t.Fatalf("unmark main: %d", st)
	}
	// Trocar o principal: o antigo deixa de ser.
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/units/%d", box2.ID), map[string]any{"name": "Box 2", "isMain": true, "active": true,
		"version": box2.Version}, &box2)
	admin.expect(http.StatusOK, "GET", "/units", nil, &units)
	if !units.Items[0].IsMain || units.Items[0].ID != box2.ID || units.Items[1].IsMain {
		t.Fatalf("main swapped: %+v", units.Items)
	}
	// Volta o principal de antes (o reset dos outros testes conta com ele).
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/units/%d", main.ID), map[string]any{"name": main.Name, "isMain": true, "active": true,
		"version": units.Items[1].Version}, nil)
}

// Transferência entre boxes: sai na hora do envio, fica em trânsito, entra no
// destino na conferência (lote novo, mesmo dia de entrada); cancelar devolve.
func TestIntegrationStockTransfers(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var units struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/units", nil, &units)
	main := units.Items[0].ID
	var box2 idResp
	admin.expect(http.StatusCreated, "POST", "/units", map[string]any{"name": "Box 2"}, &box2)
	var cold idResp
	admin.expect(http.StatusCreated, "POST", "/stock-locations", map[string]any{"unitId": box2.ID, "name": "Câmara 1", "kind": "cold_room"}, &cold)

	var mango, sup idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Manga", "category": "fruit", "stockUnit": "box",
		"shelfLifeDays": 10}, &mango)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "company", "legalName": "Sítio"}, &sup)
	type lotR struct {
		ID         int64   `json:"id"`
		Balance    string  `json:"balance"`
		ReceivedOn string  `json:"receivedOn"`
		ExpiresOn  *string `json:"expiresOn"`
		Unit       struct {
			ID int64 `json:"id"`
		} `json:"unit"`
		Location struct {
			ID int64 `json:"id"`
		} `json:"location"`
		TransferredFrom *string `json:"transferredFrom"`
		Movements       []struct {
			Kind     string  `json:"kind"`
			Quantity string  `json:"quantity"`
			Transfer *string `json:"transfer"`
		} `json:"movements"`
	}
	var e1, e2 struct {
		Lots []lotR `json:"lots"`
	}
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{"supplierId": sup.ID, "receivedOn": day(-2),
		"lines": []map[string]any{{"productId": mango.ID, "quantity": "10", "weightKg": "60"}}}, &e1)
	admin.expect(http.StatusCreated, "POST", "/stock/entries", map[string]any{"supplierId": sup.ID,
		"lines": []map[string]any{{"productId": mango.ID, "quantity": "5"}}}, &e2)
	old, recent := e1.Lots[0], e2.Lots[0]

	type transferR struct {
		ID      int64  `json:"id"`
		Code    string `json:"code"`
		Status  string `json:"status"`
		Version int32  `json:"version"`
		Items   []struct {
			ID               int64   `json:"id"`
			LotID            int64   `json:"lotId"`
			Quantity         string  `json:"quantity"`
			ReceivedQuantity *string `json:"receivedQuantity"`
			Missing          *string `json:"missing"`
			DestLotID        *int64  `json:"destLotId"`
		} `json:"items"`
	}
	stock := func(unitID int64) string {
		t.Helper()
		var av struct {
			Balance string `json:"balance"`
		}
		admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/products/%d/availability?unitId=%d", mango.ID, unitID), nil, &av)
		return av.Balance
	}

	// --- Recusas ---------------------------------------------------------------------------
	for name, body := range map[string]map[string]any{
		"mesmo box":        {"toUnitId": main, "lines": []map[string]any{{"productId": mango.ID, "quantity": "1"}}},
		"mais que o box":   {"toUnitId": box2.ID, "lines": []map[string]any{{"productId": mango.ID, "quantity": "16"}}},
		"mais que o lote":  {"toUnitId": box2.ID, "lines": []map[string]any{{"lotId": recent.ID, "quantity": "6"}}},
		"sem lote/produto": {"toUnitId": box2.ID, "lines": []map[string]any{{"quantity": "1"}}},
	} {
		if st, out := admin.raw("POST", "/stock/transfers", body); st != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", name, st, out)
		}
	}

	// --- Enviar 12 caixas pelo produto: 10 do lote antigo + 2 do novo -------------------------
	var tr transferR
	admin.expect(http.StatusCreated, "POST", "/stock/transfers", map[string]any{"toUnitId": box2.ID, "notes": "para a loja do pavilhão",
		"lines": []map[string]any{{"productId": mango.ID, "quantity": "12"}}}, &tr)
	if tr.Status != "in_transit" || tr.Code != fmt.Sprintf("T%d", tr.ID) || len(tr.Items) != 2 || tr.Items[0].LotID != old.ID ||
		tr.Items[0].Quantity != "10" || tr.Items[1].LotID != recent.ID || tr.Items[1].Quantity != "2" {
		t.Fatalf("sent: %+v", tr)
	}
	if s := stock(main); s != "3" {
		t.Fatalf("main after send: %s", s)
	}
	if s := stock(box2.ID); s != "0" {
		t.Fatalf("box 2 while in transit: %s", s)
	}
	var list struct {
		Items []struct {
			Code     string `json:"code"`
			Products string `json:"products"`
		} `json:"items"`
		Arriving int `json:"arriving"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/transfers?unitId=%d", box2.ID), nil, &list)
	if len(list.Items) != 1 || list.Arriving != 1 || list.Items[0].Products != "Manga" {
		t.Fatalf("list: %+v", list)
	}
	// O box com transferência em trânsito não desativa.
	if st, out := admin.raw("PUT", fmt.Sprintf("/units/%d", box2.ID), map[string]any{"name": "Box 2", "isMain": false, "active": false,
		"version": 1}); st != http.StatusConflict || !strings.Contains(out, "transit") {
		t.Fatalf("deactivate with transfer: %d %s", st, out)
	}

	// --- Conferência: o lote antigo chegou com 9 (1 amassada), vai para a câmara ----------------
	if st, _ := admin.raw("POST", fmt.Sprintf("/stock/transfers/%d/receive", tr.ID), map[string]any{"version": tr.Version,
		"items": []map[string]any{{"itemId": tr.Items[0].ID, "receivedQuantity": "11"}}}); st != http.StatusUnprocessableEntity {
		t.Fatalf("more than sent: %d", st)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/stock/transfers/%d/receive", tr.ID), map[string]any{"version": tr.Version,
		"notes": "uma caixa amassada", "items": []map[string]any{{"itemId": tr.Items[0].ID, "receivedQuantity": "9", "locationId": cold.ID}}}, &tr)
	if tr.Status != "received" || *tr.Items[0].ReceivedQuantity != "9" || *tr.Items[0].Missing != "1" || *tr.Items[1].Missing != "0" ||
		tr.Items[0].DestLotID == nil {
		t.Fatalf("received: %+v", tr)
	}
	if s := stock(box2.ID); s != "11" {
		t.Fatalf("box 2 after receive: %s", s)
	}
	var dest lotR
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/lots/%d", *tr.Items[0].DestLotID), nil, &dest)
	if dest.Unit.ID != box2.ID || dest.Location.ID != cold.ID || dest.ReceivedOn != old.ReceivedOn || *dest.ExpiresOn != *old.ExpiresOn ||
		dest.TransferredFrom == nil || *dest.TransferredFrom != fmt.Sprintf("L%d", old.ID) || dest.Balance != "9" ||
		len(dest.Movements) != 1 || dest.Movements[0].Kind != "transfer_in" || *dest.Movements[0].Transfer != tr.Code {
		t.Fatalf("destination lot: %+v", dest)
	}
	if st, _ := admin.raw("POST", fmt.Sprintf("/stock/transfers/%d/receive", tr.ID), map[string]any{"version": tr.Version}); st != http.StatusConflict {
		t.Fatalf("receive twice: %d", st)
	}
	// O lote de origem mostra a saída.
	var src lotR
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock/lots/%d", old.ID), nil, &src)
	if src.Balance != "0" || src.Movements[len(src.Movements)-1].Kind != "transfer_out" {
		t.Fatalf("origin lot: %+v", src)
	}

	// --- Cancelar: volta para o lote de origem ------------------------------------------------
	var tr2 transferR
	admin.expect(http.StatusCreated, "POST", "/stock/transfers", map[string]any{"toUnitId": box2.ID,
		"lines": []map[string]any{{"lotId": recent.ID, "quantity": "3"}}}, &tr2)
	if s := stock(main); s != "0" {
		t.Fatalf("main after second send: %s", s)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/stock/transfers/%d/cancel", tr2.ID), map[string]any{"reason": "caminhão quebrou",
		"version": tr2.Version}, &tr2)
	if tr2.Status != "cancelled" || stock(main) != "3" {
		t.Fatalf("cancelled: %+v %s", tr2, stock(main))
	}
	// O lote que chegou volta pelo mesmo caminho (do box 2 para o principal).
	var back transferR
	admin.expect(http.StatusCreated, "POST", "/stock/transfers", map[string]any{"fromUnitId": box2.ID, "toUnitId": main,
		"lines": []map[string]any{{"lotId": dest.ID, "quantity": "2"}}}, &back)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/stock/transfers/%d/receive", back.ID), map[string]any{"version": back.Version}, &back)
	if stock(main) != "5" || stock(box2.ID) != "9" {
		t.Fatalf("back: main %s box2 %s", stock(main), stock(box2.ID))
	}
}
