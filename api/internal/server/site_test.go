package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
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
	resetDatabase(t, env.pool)
	ctx := t.Context()
	for _, q := range []string{
		"UPDATE site_sync SET last_hash = NULL, last_success_at = NULL, last_error = NULL",
		"DELETE FROM site_items WHERE name = 'Ovos brancos'",
		"UPDATE site_items SET active = true, version = 1, position = CASE name WHEN 'Maçã' THEN 10 WHEN 'Maçãs Faisãozinho' THEN 20 ELSE position END",
	} {
		if _, err := env.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	type item struct {
		ID           int64   `json:"id"`
		Name         string  `json:"name"`
		SelectOption bool    `json:"selectOption"`
		Line         *string `json:"line"`
		Active       bool    `json:"active"`
		Version      int32   `json:"version"`
	}
	var list struct {
		Items []item `json:"items"`
		Sync  struct {
			Configured bool    `json:"configured"`
			Pending    bool    `json:"pending"`
			LastError  *string `json:"lastError"`
		} `json:"sync"`
	}
	admin.expect(http.StatusOK, "GET", "/site/items", nil, &list)
	// Vem com os itens do layout do designer.
	if len(list.Items) < 27 || list.Items[0].Name != "Maçã" || !list.Items[0].SelectOption || list.Items[1].Line == nil ||
		!list.Sync.Configured || !list.Sync.Pending {
		t.Fatalf("seed: %d items, %+v", len(list.Items), list.Sync)
	}

	// --- Envio para a VPS ------------------------------------------------------------
	if err := pusher.PushOnce(ctx, false); err != nil {
		t.Fatal(err)
	}
	if vps.calls != 1 || len(vps.catalog.Items) != len(list.Items) || vps.catalog.Hash == "" {
		t.Fatalf("push: %d calls, %d items", vps.calls, len(vps.catalog.Items))
	}
	// Sem mudança, não reenvia.
	if err := pusher.PushOnce(ctx, false); err != nil || vps.calls != 1 {
		t.Fatalf("unchanged catalog sent again: %d %v", vps.calls, err)
	}

	// --- Alterar: inativo sai do site; o envio fica pendente ----------------------------
	first := list.Items[0]
	var upd item
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/site/items/%d", first.ID), map[string]any{
		"name": "Maçã", "category": "fruit", "description": "Gala e Fuji.", "selectOption": true, "active": false, "version": first.Version,
	}, &upd)
	admin.expect(http.StatusConflict, "PUT", fmt.Sprintf("/site/items/%d", first.ID), map[string]any{
		"name": "Maçã", "category": "fruit", "selectOption": true, "active": true, "version": first.Version,
	}, nil)
	var created item
	admin.expect(http.StatusCreated, "POST", "/site/items", map[string]any{"name": "Ovos brancos", "category": "egg"}, &created)
	admin.expect(http.StatusConflict, "POST", "/site/items", map[string]any{"name": "ovos BRANCOS", "category": "egg", "active": true}, nil)
	admin.expect(http.StatusOK, "GET", "/site/items", nil, &list)
	if !list.Sync.Pending {
		t.Fatal("changes must leave the push pending")
	}
	if err := pusher.PushOnce(ctx, false); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, it := range vps.catalog.Items {
		names = append(names, it.Name)
	}
	joined := strings.Join(names, "|")
	if vps.calls != 2 || strings.Contains(joined, "Maçã|") || !strings.Contains(joined, "Ovos brancos") {
		t.Fatalf("second push: %d calls, %s", vps.calls, joined)
	}

	// --- Reordenar --------------------------------------------------------------------
	ids := []int64{created.ID}
	for _, it := range list.Items {
		if it.ID != created.ID {
			ids = append(ids, it.ID)
		}
	}
	admin.expect(http.StatusOK, "PUT", "/site/items-order", map[string]any{"ids": ids}, &list)
	if list.Items[0].ID != created.ID {
		t.Fatalf("order: %+v", list.Items[0])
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
	if list.Sync.LastError != nil || list.Sync.Pending || vps.catalog.Items[0].Name != "Ovos brancos" {
		t.Fatalf("after recovery: %+v", list.Sync)
	}

	// Sem a permissão: nada.
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "v@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "v@test.com", "password": "senha-vend-123"}, nil)
	seller.expect(http.StatusForbidden, "GET", "/site/items", nil, nil)
}
