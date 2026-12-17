package server

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/portalsync"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/signup"
)

// Pedido de acesso pelo site: nada é liberado sozinho. O box confere se o
// CPF/CNPJ já é cliente e o comercial aprova (cria cliente + acesso + convite)
// ou recusa (aviso genérico).
func TestIntegrationPortalSignups(t *testing.T) {
	env := setupIntegrationEnv(t, func(d *Deps) { d.PortalURL = "https://site.test/area" })
	resetDatabase(t, env.pool)
	ctx := t.Context()
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	// Já é cliente (com este e-mail no cadastro) e um que é só fornecedor.
	var cust, sup idResp
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "document": "11.222.333/0001-81",
		"legalName": "Mercado Bom Preço Ltda", "email": "compras@bompreco.test"}, &cust)
	admin.expect(http.StatusCreated, "POST", "/suppliers", map[string]any{"personType": "company", "document": "45.723.174/0001-10",
		"legalName": "Sítio que também compra"}, &sup)

	vps := &fakeVPS{customers: map[string]portalsync.Customer{}, statuses: map[string]portalsync.QuoteStatus{}, token: "segredo"}
	srv := httptest.NewServer(vps)
	t.Cleanup(srv.Close)
	syncer := &portalsync.Syncer{DB: postgres.NewDB(env.pool), URL: srv.URL, Token: "segredo", Emails: env.queue,
		PortalURL: "https://site.test/area", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	now := time.Now()
	reqs := []signup.SiteSignup{
		{ID: "1", Document: "11222333000181", LegalName: "Mercado Bom Preço", ContactName: "Ana", Email: "compras@bompreco.test", Phone: "21999990000", CreatedAt: now},
		{ID: "2", Document: "11444777000161", LegalName: "Hortifruti Novo Ltda", TradeName: "Horti Novo", ContactName: "Beto", Email: "Beto@HortiNovo.test", Phone: "21988887777", City: "Niterói / RJ", BusinessType: "Hortifruti / quitanda", CreatedAt: now},
		{ID: "3", Document: "11222333000181", LegalName: "Concorrente", ContactName: "Zé", Email: "ze@concorrente.test", Phone: "21977776666", CreatedAt: now},
		{ID: "4", Document: "45723174000110", LegalName: "Sítio", ContactName: "Dona Maria", Email: "maria@sitio.test", Phone: "21966665555", CreatedAt: now},
		{ID: "5", Document: "11111111111111", LegalName: "Inválido", ContactName: "X", Email: "x@x.test", CreatedAt: now}, // ignorado
	}
	vps.inbox = portalsync.Inbox{Signups: reqs}
	if err := syncer.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if a := vps.acks[len(vps.acks)-1]; len(a.Signups) != 5 {
		t.Fatalf("ack: %+v", a)
	}
	vps.inbox = portalsync.Inbox{Signups: reqs[:1]} // de novo (ack perdido): não duplica
	if err := syncer.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}

	type sR struct {
		ID           int64   `json:"id"`
		Status       string  `json:"status"`
		Email        string  `json:"email"`
		Known        string  `json:"known"`
		CustomerID   *int64  `json:"customerId"`
		EmailMatches bool    `json:"emailMatches"`
		SameDocument int     `json:"sameDocument"`
		AccountID    *int64  `json:"accountId"`
		RejectReason *string `json:"rejectReason"`
		Version      int32   `json:"version"`
	}
	var list struct {
		Items   []sR  `json:"items"`
		Pending int64 `json:"pending"`
	}
	admin.expect(http.StatusOK, "GET", "/portal-signups?status=pending", nil, &list)
	if list.Pending != 4 || len(list.Items) != 4 {
		t.Fatalf("pending: %+v", list)
	}
	by := map[string]sR{}
	for _, it := range list.Items {
		by[it.Email] = it
	}
	known, novo, rival, supplier := by["compras@bompreco.test"], by["beto@hortinovo.test"], by["ze@concorrente.test"], by["maria@sitio.test"]
	if known.Known != "customer" || known.CustomerID == nil || *known.CustomerID != cust.ID || !known.EmailMatches || known.SameDocument != 1 {
		t.Fatalf("known customer: %+v", known)
	}
	if rival.Known != "customer" || rival.EmailMatches { // mesmo CNPJ, e-mail de fora: o moderador vê
		t.Fatalf("rival: %+v", rival)
	}
	if novo.Known != "new" || supplier.Known != "supplier" {
		t.Fatalf("new/supplier: %+v %+v", novo, supplier)
	}

	// Ninguém tem acesso ainda.
	var accs struct {
		Items []struct{ Email string } `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/customers/%d/portal-accounts", cust.ID), nil, &accs)
	if len(accs.Items) != 0 {
		t.Fatalf("access before approval: %+v", accs)
	}

	// Aprovar o cliente conhecido: acesso para ele + convite com o link do site.
	var got sR
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/portal-signups/%d/approve", known.ID), map[string]any{"version": known.Version}, &got)
	if got.Status != "approved" || got.AccountID == nil {
		t.Fatalf("approved: %+v", got)
	}
	inv := env.mailer.waitFor(t, "compras@bompreco.test", "Seu acesso à área do cliente")
	if !strings.Contains(inv.Text, "https://site.test/area/criar-senha?token=") {
		t.Fatalf("invite: %s", inv.Text)
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/customers/%d/portal-accounts", cust.ID), nil, &accs)
	if len(accs.Items) != 1 {
		t.Fatalf("account: %+v", accs)
	}
	// Decidido não muda mais.
	admin.expect(http.StatusConflict, "POST", fmt.Sprintf("/portal-signups/%d/approve", known.ID), map[string]any{"version": got.Version}, nil)

	// CNPJ novo: vira cliente (com o tipo escolhido) e ganha o acesso.
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/portal-signups/%d/approve", novo.ID), map[string]any{"version": novo.Version, "customerType": "retailer"}, &got)
	var c struct {
		LegalName string  `json:"legalName"`
		TradeName *string `json:"tradeName"`
		Document  *string `json:"document"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/customers/%d", *got.CustomerID), nil, &c)
	if c.LegalName != "Hortifruti Novo Ltda" || c.TradeName == nil || *c.TradeName != "Horti Novo" {
		t.Fatalf("new customer: %+v", c)
	}
	env.mailer.waitFor(t, "beto@hortinovo.test", "Seu acesso à área do cliente")

	// Só fornecedor: a mesma pessoa passa a ser cliente também.
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/portal-signups/%d/approve", supplier.ID), map[string]any{"version": supplier.Version}, &got)
	if got.CustomerID == nil || *got.CustomerID != sup.ID {
		t.Fatalf("supplier became customer: %+v", got)
	}

	// O concorrente: recusado, recebe só o aviso genérico; nada é criado.
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/portal-signups/%d/reject", rival.ID), map[string]any{"version": rival.Version, "reason": "E-mail não é do cliente; liguei e não conhecem"}, &got)
	if got.Status != "rejected" || got.RejectReason == nil || got.AccountID != nil {
		t.Fatalf("rejected: %+v", got)
	}
	notice := env.mailer.waitFor(t, "ze@concorrente.test", "Seu pedido de acesso")
	if strings.Contains(notice.Text, "liguei") {
		t.Fatalf("internal reason leaked: %s", notice.Text)
	}
	admin.expect(http.StatusOK, "GET", "/portal-signups", nil, &list)
	if list.Pending != 0 {
		t.Fatalf("still pending: %+v", list)
	}

	// Conferente (só vê clientes) não decide.
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Conferente", "email": "c@test.com", "roleId": roleID(t, env.pool, "checker"), "password": "senha-conf-123",
	}, nil)
	checker := newClient(t, env.srv.URL)
	checker.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "c@test.com", "password": "senha-conf-123"}, nil)
	checker.expect(http.StatusOK, "GET", "/portal-signups", nil, nil)
	checker.expect(http.StatusForbidden, "POST", fmt.Sprintf("/portal-signups/%d/reject", novo.ID), map[string]any{"version": 1, "reason": "teste"}, nil)

	// Vendedor edita clientes, mas aprovar pedido de acesso é outra permissão.
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "v@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-vend-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "v@test.com", "password": "senha-vend-123"}, nil)
	seller.expect(http.StatusForbidden, "POST", fmt.Sprintf("/portal-signups/%d/reject", novo.ID), map[string]any{"version": 1, "reason": "teste"}, nil)

	// Nem pelo cadastro do cliente: dar acesso direto é a mesma permissão.
	seller.expect(http.StatusForbidden, "POST", fmt.Sprintf("/customers/%d/portal-accounts", cust.ID), map[string]any{"name": "Fulano", "email": "fulano@bompreco.test"}, nil)
	seller.expect(http.StatusOK, "GET", fmt.Sprintf("/customers/%d/portal-accounts", cust.ID), nil, nil) // ver, pode

	// O gerente recebe a permissão por padrão.
	var mgr int
	if err := env.pool.QueryRow(ctx, "SELECT count(*) FROM role_permissions rp JOIN roles r ON r.id = rp.role_id WHERE r.key = 'manager' AND rp.permission = 'portal_signups.approve'").Scan(&mgr); err != nil || mgr != 1 {
		t.Fatalf("manager permission: %d %v", mgr, err)
	}
}
