package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
	"github.com/RicoGama/ceasa-fruit/api/internal/site"
)

// fakeSite faz o papel da VPS: guarda o último catálogo recebido.
type fakeSite struct {
	mu      sync.Mutex
	calls   int
	catalog site.Catalog
	fail    bool
}

func (f *fakeSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method != http.MethodPut || r.URL.Path != "/api/catalog" || r.Header.Get("Authorization") != "Bearer token-do-site" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if f.fail {
		http.Error(w, "fora do ar", http.StatusServiceUnavailable)
		return
	}
	b, _ := io.ReadAll(r.Body)
	f.calls++
	_ = json.Unmarshal(b, &f.catalog)
	w.WriteHeader(http.StatusNoContent)
}

func TestIntegrationSiteCatalog(t *testing.T) {
	vps := &fakeSite{}
	vpsSrv := httptest.NewServer(vps)
	t.Cleanup(vpsSrv.Close)
	var pusher *site.Pusher
	env := setupIntegrationEnv(t, func(d *Deps) {
		pusher = &site.Pusher{DB: postgres.NewDB(d.Pool), URL: vpsSrv.URL, Token: "token-do-site", Logger: slog.New(slog.DiscardHandler)}
		d.SitePusher = pusher
	})
	resetDatabase(t, env.pool) // produtos (e itens do site, em cascata) zerados
	ctx := t.Context()
	if _, err := env.pool.Exec(ctx, "UPDATE site_sync SET last_hash = NULL, last_success_at = NULL, last_error = NULL, sort_mode = 'manual'"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	type product struct {
		ID int64 `json:"id"`
	}
	var gala, ovos, alface product
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Maçã", "variety": "Gala", "grade": "Extra", "category": "fruit", "stockUnit": "box"}, &gala)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Ovos brancos", "category": "egg", "stockUnit": "tray"}, &ovos)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Alface", "category": "leafy", "stockUnit": "box"}, &alface)

	type item struct {
		ID           int64   `json:"id"`
		ProductID    int64   `json:"productId"`
		Name         *string `json:"name"`
		DisplayName  string  `json:"displayName"`
		SelectOption bool    `json:"selectOption"`
		Active       bool    `json:"active"`
		Version      int32   `json:"version"`
	}
	var list struct {
		Items    []item `json:"items"`
		Products []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"products"`
		Sync struct {
			Configured bool    `json:"configured"`
			Pending    bool    `json:"pending"`
			LastError  *string `json:"lastError"`
		} `json:"sync"`
	}
	// Catálogo vazio; os produtos ativos aparecem para escolher.
	admin.expect(http.StatusOK, "GET", "/site/items", nil, &list)
	if len(list.Items) != 0 || len(list.Products) != 3 || list.Products[2].Name != "Ovos brancos" || !list.Sync.Configured {
		t.Fatalf("start: %+v", list)
	}

	// --- Pôr produtos no site --------------------------------------------------------
	var maca, ovo item
	admin.expect(http.StatusCreated, "POST", "/site/items", map[string]any{
		"productId": gala.ID, "category": "fruit", "description": "Gala e Fuji.", "selectOption": true,
	}, &maca)
	if maca.DisplayName != "Maçã Gala Extra" || maca.Name != nil || maca.ProductID != gala.ID {
		t.Fatalf("created: %+v", maca)
	}
	admin.expect(http.StatusCreated, "POST", "/site/items", map[string]any{"productId": ovos.ID, "name": "  ", "category": "egg"}, &ovo)
	admin.expect(http.StatusConflict, "POST", "/site/items", map[string]any{"productId": gala.ID, "category": "fruit"}, nil)
	admin.expect(http.StatusUnprocessableEntity, "POST", "/site/items", map[string]any{"productId": 999999, "category": "fruit"}, nil)
	admin.expect(http.StatusOK, "GET", "/site/items", nil, &list)
	if len(list.Items) != 2 || len(list.Products) != 1 || list.Products[0].ID != alface.ID || !list.Sync.Pending {
		t.Fatalf("after adding: %d items, %+v", len(list.Items), list.Products)
	}

	// --- Envio para a VPS: o id é o do produto -------------------------------------------
	if err := pusher.PushOnce(ctx, false); err != nil {
		t.Fatal(err)
	}
	if vps.calls != 1 || len(vps.catalog.Items) != 2 || vps.catalog.Items[0].ID != gala.ID || vps.catalog.Items[0].Name != "Maçã Gala Extra" {
		t.Fatalf("push: %d calls, %+v", vps.calls, vps.catalog.Items)
	}
	// Sem mudança, não reenvia.
	if err := pusher.PushOnce(ctx, false); err != nil || vps.calls != 1 {
		t.Fatalf("unchanged catalog sent again: %d %v", vps.calls, err)
	}

	// --- Nome próprio no site; versão velha recusada ----------------------------------------
	var upd item
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/site/items/%d", maca.ID), map[string]any{
		"name": "Maçã", "category": "fruit", "selectOption": true, "version": maca.Version,
	}, &upd)
	if upd.DisplayName != "Maçã" {
		t.Fatalf("own name: %+v", upd)
	}
	admin.expect(http.StatusConflict, "PUT", fmt.Sprintf("/site/items/%d", maca.ID), map[string]any{
		"category": "fruit", "version": maca.Version,
	}, nil)

	// --- Renomear o produto muda o site (quando não tem nome próprio) ----------------------
	if _, err := env.pool.Exec(ctx, "UPDATE products SET name = 'Ovos vermelhos' WHERE id = $1", ovos.ID); err != nil {
		t.Fatal(err)
	}
	if err := pusher.PushOnce(ctx, false); err != nil {
		t.Fatal(err)
	}
	if vps.calls != 2 || vps.catalog.Items[0].Name != "Maçã" || vps.catalog.Items[1].Name != "Ovos vermelhos" {
		t.Fatalf("rename: %+v", vps.catalog.Items)
	}

	// --- Produto inativado sai do site; item tirado do site também ---------------------------
	admin.expect(http.StatusNoContent, "DELETE", fmt.Sprintf("/products/%d", ovos.ID), nil, nil)
	if err := pusher.PushOnce(ctx, false); err != nil {
		t.Fatal(err)
	}
	if len(vps.catalog.Items) != 1 || vps.catalog.Items[0].ID != gala.ID {
		t.Fatalf("inactive product still on the site: %+v", vps.catalog.Items)
	}
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/site/items/%d", maca.ID), map[string]any{
		"category": "fruit", "active": false, "version": upd.Version,
	}, &upd)
	if err := pusher.PushOnce(ctx, false); err != nil {
		t.Fatal(err)
	}
	if len(vps.catalog.Items) != 0 {
		t.Fatalf("hidden item still on the site: %+v", vps.catalog.Items)
	}
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/site/items/%d", maca.ID), map[string]any{
		"category": "fruit", "version": upd.Version,
	}, &upd)

	// --- Reordenar --------------------------------------------------------------------
	admin.expect(http.StatusOK, "PUT", "/site/items-order", map[string]any{"ids": []int64{ovo.ID, maca.ID}}, &list)
	if list.Items[0].ID != ovo.ID {
		t.Fatalf("order: %+v", list.Items)
	}

	// --- Site fora do ar: o erro aparece na tela, e o botão "enviar agora" avisa -----------
	vps.fail = true
	if st, out := admin.raw("POST", "/site/push", nil); st != http.StatusBadGateway || !strings.Contains(out, "503") {
		t.Fatalf("site down: %d %s", st, out)
	}
	admin.expect(http.StatusOK, "GET", "/site/items", nil, &list)
	if list.Sync.LastError == nil || !list.Sync.Pending {
		t.Fatalf("error not recorded: %+v", list.Sync)
	}
	vps.fail = false
	admin.expect(http.StatusOK, "POST", "/site/push", nil, &list)
	if list.Sync.LastError != nil || list.Sync.Pending || len(vps.catalog.Items) != 1 || vps.catalog.Items[0].Name != "Maçã Gala Extra" {
		t.Fatalf("after recovery: %+v %+v", list.Sync, vps.catalog.Items)
	}

	// --- Vários de uma vez: pula o que já está no site e os inativos ------------------------
	var pera, uva product
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Pera", "category": "fruit", "stockUnit": "box"}, &pera)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Uva", "category": "fruit", "stockUnit": "box"}, &uva)
	var manga product
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Manga", "category": "fruit", "stockUnit": "box"}, &manga)
	var bulk struct {
		Added int `json:"added"`
	}
	admin.expect(http.StatusOK, "POST", "/site/items-bulk", map[string]any{
		"productIds": []int64{uva.ID, manga.ID, pera.ID, gala.ID, ovos.ID, alface.ID},
	}, &bulk)
	if bulk.Added != 4 { // Uva, Manga, Pera, Alface (Maçã já está; Ovos está inativo)
		t.Fatalf("bulk added %d", bulk.Added)
	}
	admin.expect(http.StatusOK, "GET", "/site/items", nil, &list)
	n := len(list.Items)
	// Ordem do português: Alface, Manga, Pera, Uva
	if n != 6 || list.Items[n-4].DisplayName != "Alface" || list.Items[n-3].DisplayName != "Manga" || list.Items[n-1].DisplayName != "Uva" || len(list.Products) != 0 {
		t.Fatalf("bulk order: %+v", list.Items)
	}
	admin.expect(http.StatusUnprocessableEntity, "POST", "/site/items-bulk", map[string]any{"productIds": []int64{}}, nil)

	// --- Ordem do site: nome, preço do dia (menor/maior; sem preço no fim), manual --------
	for id, p := range map[int64]string{pera.ID: "30.00", manga.ID: "40.00", uva.ID: "50.00"} {
		if _, err := env.pool.Exec(ctx, "INSERT INTO daily_prices (price_date, product_id, unit_kind, price) VALUES ($1, $2, 'stock', $3)", price.Today(), id, p); err != nil {
			t.Fatal(err)
		}
	}
	var sorted struct {
		SortMode string `json:"sortMode"`
		Items    []struct {
			DisplayName string  `json:"displayName"`
			TodayPrice  *string `json:"todayPrice"`
		} `json:"items"`
	}
	names := func() string {
		out := []string{}
		for _, it := range sorted.Items {
			out = append(out, it.DisplayName)
		}
		return strings.Join(out, ",")
	}
	admin.expect(http.StatusOK, "GET", "/site/items", nil, &sorted)
	if sorted.SortMode != "manual" {
		t.Fatalf("default sort: %s", sorted.SortMode)
	}
	admin.expect(http.StatusOK, "PUT", "/site/sort", map[string]any{"sortMode": "name"}, &sorted)
	if got := names(); got != "Alface,Maçã Gala Extra,Manga,Ovos vermelhos,Pera,Uva" {
		t.Fatalf("by name: %s", got)
	}
	admin.expect(http.StatusOK, "PUT", "/site/sort", map[string]any{"sortMode": "price_asc"}, &sorted)
	if got := names(); !strings.HasPrefix(got, "Pera,Manga,Uva,") || sorted.Items[0].TodayPrice == nil || sorted.Items[3].TodayPrice != nil {
		t.Fatalf("by price asc: %s", got)
	}
	if err := pusher.PushOnce(ctx, false); err != nil {
		t.Fatal(err)
	}
	if vps.catalog.Items[0].Name != "Pera" || vps.catalog.Items[2].Name != "Uva" {
		t.Fatalf("site not sorted by price: %+v", vps.catalog.Items)
	}
	admin.expect(http.StatusOK, "PUT", "/site/sort", map[string]any{"sortMode": "price_desc"}, &sorted)
	if got := names(); !strings.HasPrefix(got, "Uva,Manga,Pera,") {
		t.Fatalf("by price desc: %s", got)
	}
	admin.expect(http.StatusUnprocessableEntity, "PUT", "/site/sort", map[string]any{"sortMode": "random"}, nil)
	admin.expect(http.StatusOK, "PUT", "/site/sort", map[string]any{"sortMode": "manual"}, &sorted)
	if sorted.SortMode != "manual" || sorted.Items[0].DisplayName != "Ovos vermelhos" { // ordem das setas (reordenada acima)
		t.Fatalf("manual: %s", names())
	}

	// Sem a permissão: nada.
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "v@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "v@test.com", "password": "senha-vend-123"}, nil)
	seller.expect(http.StatusForbidden, "GET", "/site/items", nil, nil)
}

// Envio na hora: com o Pusher rodando (rodada normal bem longa), um aviso de
// mudança do banco faz o site receber em menos de 2 segundos.
func TestIntegrationSiteRealtimePush(t *testing.T) {
	vps := &fakeSite{}
	vpsSrv := httptest.NewServer(vps)
	t.Cleanup(vpsSrv.Close)
	var pusher *site.Pusher
	env := setupIntegrationEnv(t, func(d *Deps) {
		pusher = &site.Pusher{DB: postgres.NewDB(d.Pool), URL: vpsSrv.URL, Token: "token-do-site", Logger: slog.New(slog.DiscardHandler), Interval: time.Hour}
		d.SitePusher = pusher
	})
	resetDatabase(t, env.pool)
	ctx := t.Context()
	if _, err := env.pool.Exec(ctx, "UPDATE site_sync SET last_hash = NULL, last_success_at = NULL, last_error = NULL, sort_mode = 'manual'"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)
	var p struct {
		ID int64 `json:"id"`
	}
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Kiwi", "category": "fruit", "stockUnit": "box"}, &p)
	admin.expect(http.StatusOK, "POST", "/site/items-bulk", map[string]any{"productIds": []int64{p.ID}}, nil)

	runCtx, stop := context.WithCancel(ctx)
	t.Cleanup(stop)
	go pusher.Run(runCtx)
	items := func() int {
		vps.mu.Lock()
		defer vps.mu.Unlock()
		return len(vps.catalog.Items)
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("site did not receive in 2s: %s", what)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	waitFor("first push", func() bool { return items() == 1 })

	// Inativar o produto na tela de Produtos: o aviso "products" dispara o envio.
	admin.expect(http.StatusNoContent, "DELETE", fmt.Sprintf("/products/%d", p.ID), nil, nil)
	pusher.Notify("users") // aviso que não interessa ao site: nada muda
	pusher.Notify("products")
	waitFor("inactive product removed", func() bool { return items() == 0 })
}
