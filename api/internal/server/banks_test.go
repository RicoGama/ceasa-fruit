package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/bank"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

type institution struct {
	ISPB      string  `json:"ispb"`
	Code      *string `json:"code"`
	ShortName string  `json:"shortName"`
	Name      string  `json:"name"`
	Listed    bool    `json:"listed"`
}

type institutionList struct {
	Items []institution `json:"items"`
}

type bankSync struct {
	LastError    *string `json:"lastError"`
	Institutions int     `json:"institutions"`
}

func TestIntegrationFinancialInstitutions(t *testing.T) {
	// Servidor falso no lugar do Banco Central: devolve o arquivo real com
	// mudanças (ou um erro, quando fail está ligado).
	real, err := os.ReadFile("../bank/testdata/ParticipantesSTR.csv")
	if err != nil {
		t.Fatal(err)
	}
	var fail atomic.Bool
	var body atomic.Value
	body.Store(string(real))
	bcb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fail.Load() {
			http.Error(w, "fora do ar", http.StatusBadGateway)
			return
		}
		fmt.Fprint(w, body.Load())
	}))
	t.Cleanup(bcb.Close)

	env := setupIntegrationEnv(t, func(d *Deps) {
		d.BankSyncer = &bank.Syncer{DB: postgres.NewDB(d.Pool), URL: bcb.URL}
	})
	resetDatabase(t, env.pool)
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)
	// A tabela não é zerada entre testes: volta à lista original antes de começar.
	original, err := bank.ParseList(strings.NewReader(string(real)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(t.Context(), "DELETE FROM financial_institutions WHERE ispb = '99999999'"); err != nil {
		t.Fatal(err)
	}
	if err := postgres.NewDB(env.pool).InTx(t.Context(), func(tx postgres.Tx) error {
		_, err := bank.Apply(t.Context(), tx, original)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// --- Busca (a lista da instalação já está lá) -----------------------------------
	search := func(q string, extra ...string) []institution {
		t.Helper()
		var l institutionList
		path := "/financial-institutions?search=" + strings.ReplaceAll(q, " ", "%20")
		for _, e := range extra {
			path += "&" + e
		}
		admin.expect(http.StatusOK, "GET", path, nil, &l)
		return l.Items
	}
	if r := search("341"); len(r) == 0 || r[0].Code == nil || *r[0].Code != "341" || !strings.Contains(r[0].Name, "ITAÚ") {
		t.Fatalf("by code: %+v", r)
	}
	if r := search("itau"); len(r) == 0 || r[0].ISPB != "60701190" {
		t.Fatalf("by name without accent: %+v", r)
	}
	if r := search("00000000"); len(r) != 1 || *r[0].Code != "001" {
		t.Fatalf("by ISPB: %+v", r)
	}
	if r := search("sicoob"); len(r) == 0 {
		t.Fatal("sicoob not found")
	}
	var one institution
	admin.expect(http.StatusOK, "GET", "/financial-institutions/00000208", nil, &one)
	if one.Code == nil || *one.Code != "070" {
		t.Fatalf("get: %+v", one)
	}
	admin.expect(http.StatusNotFound, "GET", "/financial-institutions/99999999", nil, nil)

	// --- Atualização: nome mudou, banco novo, um saiu, código passou para outro -----
	changed := strings.Replace(string(real), "BRB - BCO DE BRASILIA S.A.,070", "BRB BANCO DE BRASILIA,070", 1)
	// sai: Banco Inter (077) ...
	lines := strings.Split(changed, "\n")
	kept := lines[:0]
	for _, l := range lines {
		if strings.HasPrefix(l, "00416968,") { // Banco Inter
			continue
		}
		kept = append(kept, l)
	}
	// ... e o código 077 passa para uma instituição nova.
	kept = append(kept, "99999999,NOVO BANCO,077,Não,Internet,NOVO BANCO S.A.,01/12/2026")
	body.Store(strings.Join(kept, "\n"))

	var st bankSync
	admin.expect(http.StatusOK, "POST", "/financial-institutions-sync", nil, &st)
	if st.LastError != nil || st.Institutions != len(strings.Split(strings.TrimSpace(string(real)), "\n"))-1 {
		t.Fatalf("sync status: %+v", st)
	}
	admin.expect(http.StatusOK, "GET", "/financial-institutions/00000208", nil, &one)
	if one.ShortName != "BRB BANCO DE BRASILIA" {
		t.Fatalf("name not updated: %+v", one)
	}
	if r := search("077"); len(r) == 0 || r[0].ISPB != "99999999" { // o código exato vem primeiro
		t.Fatalf("code 077 should be the new bank: %+v", r)
	}
	// O Inter saiu da lista, mas não foi apagado (contas antigas apontam para ele).
	admin.expect(http.StatusOK, "GET", "/financial-institutions/00416968", nil, &one)
	if one.Listed || one.Code != nil {
		t.Fatalf("Inter after leaving the list: %+v", one)
	}
	if r := search("inter"); containsISPB(r, "00416968") {
		t.Fatal("unlisted institution shown by default")
	}
	if r := search("banco inter", "includeUnlisted=true"); !containsISPB(r, "00416968") {
		t.Fatal("unlisted institution not found with includeUnlisted")
	}

	// Rodar de novo com a mesma lista não muda nada (updated_at fica igual).
	var before, after string
	_ = env.pool.QueryRow(t.Context(), "SELECT max(updated_at)::text FROM financial_institutions").Scan(&before)
	admin.expect(http.StatusOK, "POST", "/financial-institutions-sync", nil, nil)
	_ = env.pool.QueryRow(t.Context(), "SELECT max(updated_at)::text FROM financial_institutions").Scan(&after)
	if before != after {
		t.Fatalf("second sync rewrote rows: %s -> %s", before, after)
	}

	// --- Sem internet / lista quebrada: nada muda, erro anotado ---------------------
	fail.Store(true)
	admin.expect(http.StatusUnprocessableEntity, "POST", "/financial-institutions-sync", nil, nil)
	fail.Store(false)
	body.Store("<html>manutenção</html>")
	admin.expect(http.StatusUnprocessableEntity, "POST", "/financial-institutions-sync", nil, nil)
	admin.expect(http.StatusOK, "GET", "/financial-institutions-sync", nil, &st)
	if st.LastError == nil || st.Institutions < 400 {
		t.Fatalf("after failures: %+v", st)
	}
	if r := search("341"); len(r) == 0 {
		t.Fatal("list damaged by a failed update")
	}

	// --- Só quem altera a empresa pode forçar a atualização -------------------------
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "vend@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "vend@test.com", "password": "senha-vend-123"}, nil)
	seller.expect(http.StatusOK, "GET", "/financial-institutions?search=341", nil, nil) // consultar, todos podem
	seller.expect(http.StatusForbidden, "POST", "/financial-institutions-sync", nil, nil)
}

func containsISPB(list []institution, ispb string) bool {
	for _, i := range list {
		if i.ISPB == ispb {
			return true
		}
	}
	return false
}
