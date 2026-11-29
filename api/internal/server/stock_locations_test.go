package server

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type locationResp struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`
	MinTemp   *string `json:"minTemp"`
	MaxTemp   *string `json:"maxTemp"`
	IsDefault bool    `json:"isDefault"`
	Active    bool    `json:"active"`
	Version   int32   `json:"version"`
}

func TestIntegrationStockLocations(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	ctx := t.Context()
	// A tabela não é zerada entre testes: volta ao que a instalação traz.
	if _, err := env.pool.Exec(ctx, `DELETE FROM stock_locations WHERE name <> 'Box';
		UPDATE stock_locations SET is_default = true, active = true WHERE name = 'Box'`); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var list struct {
		Items []locationResp `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/stock-locations", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Name != "Box" || !list.Items[0].IsDefault {
		t.Fatalf("installation: %+v", list.Items)
	}
	box := list.Items[0]

	// --- Câmara fria com faixa de temperatura ------------------------------------------
	var cam locationResp
	admin.expect(http.StatusCreated, "POST", "/stock-locations", map[string]any{
		"name": "Câmara 1", "kind": "cold_room", "minTemp": "-1.5", "maxTemp": "4",
	}, &cam)
	if cam.MinTemp == nil || *cam.MinTemp != "-1.5" || *cam.MaxTemp != "4" || cam.IsDefault {
		t.Fatalf("cold room: %+v", cam)
	}
	// Faixa invertida, temperatura absurda, nome repetido: recusados.
	for name, body := range map[string]map[string]any{
		"inverted range": {"name": "Câmara 2", "kind": "cold_room", "minTemp": "8", "maxTemp": "2"},
		"absurd":         {"name": "Câmara 2", "kind": "cold_room", "minTemp": "-80"},
		"two decimals":   {"name": "Câmara 2", "kind": "cold_room", "minTemp": "2.55"},
	} {
		if st, out := admin.raw("POST", "/stock-locations", body); st != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", name, st, out)
		}
	}
	if st, out := admin.raw("POST", "/stock-locations", map[string]any{"name": "câmara 1", "kind": "cold_room"}); st != http.StatusConflict ||
		!strings.Contains(out, "this name already exists") {
		t.Fatalf("same name: %d %s", st, out)
	}
	// Temperatura só vale para câmara fria (num depósito é ignorada).
	var dep locationResp
	admin.expect(http.StatusCreated, "POST", "/stock-locations", map[string]any{"name": "Depósito", "kind": "warehouse", "minTemp": "2"}, &dep)
	if dep.MinTemp != nil {
		t.Fatalf("warehouse with temperature: %+v", dep)
	}

	// --- Sempre um padrão --------------------------------------------------------------
	boxPath := fmt.Sprintf("/stock-locations/%d", box.ID)
	if st, out := admin.raw("PUT", boxPath, map[string]any{"name": "Box", "kind": "box", "isDefault": false, "active": true, "version": box.Version}); st != http.StatusUnprocessableEntity ||
		!strings.Contains(out, "always be a default") {
		t.Fatalf("unset the only default: %d %s", st, out)
	}
	admin.expect(http.StatusUnprocessableEntity, "DELETE", boxPath, nil, nil)
	// Marcar a câmara como padrão tira o padrão do box.
	camPath := fmt.Sprintf("/stock-locations/%d", cam.ID)
	admin.expect(http.StatusOK, "PUT", camPath, map[string]any{
		"name": "Câmara 1", "kind": "cold_room", "minTemp": "-1.5", "maxTemp": "4", "isDefault": true, "active": true, "version": cam.Version,
	}, &cam)
	admin.expect(http.StatusOK, "GET", boxPath, nil, &box)
	if !cam.IsDefault || box.IsDefault {
		t.Fatalf("default moved: cam %v box %v", cam.IsDefault, box.IsDefault)
	}
	// Versão velha: 409.
	admin.expect(http.StatusConflict, "PUT", camPath, map[string]any{"name": "Câmara Um", "kind": "cold_room", "isDefault": true, "active": true, "version": 1}, nil)

	// --- Duas pessoas marcando padrões diferentes ao mesmo tempo: um padrão só ---------
	admin.expect(http.StatusOK, "GET", boxPath, nil, &box)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/stock-locations/%d", dep.ID), nil, &dep)
	var wg sync.WaitGroup
	for _, l := range []locationResp{box, dep} {
		wg.Go(func() {
			admin.do("PUT", fmt.Sprintf("/stock-locations/%d", l.ID), map[string]any{
				"name": l.Name, "kind": l.Kind, "isDefault": true, "active": true, "version": l.Version,
			}, nil)
		})
	}
	wg.Wait()
	if n := countRows(t, env, "SELECT count(*) FROM stock_locations WHERE is_default"); n != 1 {
		t.Fatalf("defaults after concurrent updates: %d", n)
	}

	// --- Inativar ----------------------------------------------------------------------
	admin.expect(http.StatusNoContent, "DELETE", camPath, nil, nil)
	admin.expect(http.StatusOK, "GET", "/stock-locations", nil, &list)
	for _, l := range list.Items {
		if l.ID == cam.ID {
			t.Fatal("inactive location listed")
		}
	}

	// --- Histórico e permissões --------------------------------------------------------
	var h historyResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/audit/stock_location/%d", cam.ID), nil, &h)
	if len(h.Events) < 3 {
		t.Fatalf("history: %d events", len(h.Events))
	}
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Conferente", "email": "conf@test.com", "roleId": roleID(t, env.pool, "checker"), "password": "senha-conf-123",
	}, nil)
	checker := newClient(t, env.srv.URL)
	checker.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "conf@test.com", "password": "senha-conf-123"}, nil)
	checker.expect(http.StatusOK, "GET", "/stock-locations", nil, nil)
	checker.expect(http.StatusForbidden, "POST", "/stock-locations", map[string]any{"name": "Câmara 3", "kind": "cold_room"}, nil)
}
