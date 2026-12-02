package server

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

var portalToken = regexp.MustCompile(`token=([A-Za-z0-9]+)`)

type portalAccountResp struct {
	ID          int64   `json:"id"`
	Status      string  `json:"status"`
	Email       string  `json:"email"`
	InvitedBy   *string `json:"invitedBy"`
	LastLoginAt *string `json:"lastLoginAt"`
	Version     int32   `json:"version"`
}

func TestIntegrationPortalAccess(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	ctx := t.Context()
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var cust, other idResp
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{
		"personType": "company", "document": "11444777000161", "legalName": "Mercado Bom Ltda", "tradeName": "Mercado Bom",
		"taxpayerType": "non_taxpayer",
	}, &cust)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{
		"personType": "company", "document": "06990590000123", "legalName": "Outro Cliente Ltda", "taxpayerType": "non_taxpayer",
	}, &other)

	// --- O box dá acesso: convite por e-mail -------------------------------------------
	var acc portalAccountResp
	path := fmt.Sprintf("/customers/%d/portal-accounts", cust.ID)
	admin.expect(http.StatusCreated, "POST", path, map[string]any{"name": "Jorge", "email": " Jorge@Mercado.com "}, &acc)
	if acc.Status != "invited" || acc.Email != "jorge@mercado.com" || acc.InvitedBy == nil || *acc.InvitedBy != "Admin" {
		t.Fatalf("created: %+v", acc)
	}
	if st, out := admin.raw("POST", fmt.Sprintf("/customers/%d/portal-accounts", other.ID), map[string]any{"name": "Xavier", "email": "jorge@mercado.com"}); st != http.StatusConflict ||
		!strings.Contains(out, "already has access") {
		t.Fatalf("same email twice: %d %s", st, out)
	}
	invite := env.mailer.waitFor(t, "jorge@mercado.com", "Seu acesso à área do cliente")
	if !strings.Contains(invite.Text, "jorge@mercado.com") || !strings.Contains(invite.Text, "/portal/criar-senha?token=") {
		t.Fatalf("invite email: %s", invite.Text)
	}
	token := portalToken.FindStringSubmatch(invite.Text)[1]

	// Funcionário sem permissão de editar clientes não convida.
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Conferente", "email": "conf@test.com", "roleId": roleID(t, env.pool, "checker"), "password": "senha-conf-123",
	}, nil)
	checker := newClient(t, env.srv.URL)
	checker.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "conf@test.com", "password": "senha-conf-123"}, nil)
	checker.expect(http.StatusForbidden, "POST", path, map[string]any{"name": "Fulano", "email": "f@x.com"}, nil)

	// --- O cliente cria a senha e entra ---------------------------------------------------
	customer := newClient(t, env.srv.URL)
	customer.expect(http.StatusUnauthorized, "GET", "/portal/me", nil, nil)
	customer.expect(http.StatusUnauthorized, "POST", "/portal/auth/login", map[string]any{"email": "jorge@mercado.com", "password": "qualquer-coisa"}, nil)
	customer.expect(http.StatusNoContent, "POST", "/portal/auth/password/reset", map[string]any{"token": token, "password": "senha-do-jorge"}, nil)
	customer.expect(http.StatusBadRequest, "POST", "/portal/auth/password/reset", map[string]any{"token": token, "password": "outra-senha-123"}, nil)
	customer.expect(http.StatusUnauthorized, "POST", "/portal/auth/login", map[string]any{"email": "jorge@mercado.com", "password": "errada-123"}, nil)
	var me struct {
		Account  struct{ Name string } `json:"account"`
		Customer struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"customer"`
		Company string `json:"company"`
	}
	customer.expect(http.StatusOK, "POST", "/portal/auth/login", map[string]any{"email": "JORGE@mercado.com", "password": "senha-do-jorge"}, &me)
	if me.Customer.ID != cust.ID || me.Account.Name != "Jorge" || me.Company == "" {
		t.Fatalf("me: %+v", me)
	}
	customer.expect(http.StatusOK, "GET", "/portal/me", nil, nil)

	// --- Os dois logins não se misturam ----------------------------------------------------
	admin.expect(http.StatusUnauthorized, "GET", "/portal/me", nil, nil)    // funcionário não entra no portal
	customer.expect(http.StatusUnauthorized, "GET", "/customers", nil, nil) // cliente não entra no sistema interno
	customer.expect(http.StatusUnauthorized, "GET", path, nil, nil)         // nem na lista de logins
	customer.expect(http.StatusUnauthorized, "GET", "/sales", nil, nil)     // nem nas vendas
	customer.expect(http.StatusUnauthorized, "GET", "/auth/me", nil, nil)

	// --- Meus dados: só contato e endereço, sempre do próprio cliente ------------------
	var prof struct {
		LegalName string  `json:"legalName"`
		Document  *string `json:"document"`
		Email     *string `json:"email"`
		Phone     *string `json:"phone"`
		CityName  *string `json:"cityName"`
		Version   int32   `json:"version"`
	}
	customer.expect(http.StatusOK, "GET", "/portal/profile", nil, &prof)
	if prof.LegalName != "Mercado Bom Ltda" || prof.Document == nil || *prof.Document != "11444777000161" {
		t.Fatalf("profile: %+v", prof)
	}
	upd := map[string]any{"email": "Compras@Mercado.com", "phone": "(21) 3333-4444", "postalCode": "21530000", "street": "Rua A",
		"number": "10", "district": "Irajá", "cityId": 3304557, "version": prof.Version}
	if st, out := customer.raw("PUT", "/portal/profile", map[string]any{"legalName": "Outro Nome", "version": prof.Version}); st != http.StatusUnprocessableEntity {
		t.Fatalf("changing the legal name must be refused: %d %s", st, out)
	}
	if st, out := customer.raw("PUT", "/portal/profile", upd); st != http.StatusOK {
		t.Fatalf("update profile: %d %s", st, out)
	}
	customer.expect(http.StatusOK, "GET", "/portal/profile", nil, &prof)
	if prof.Email == nil || *prof.Email != "compras@mercado.com" || prof.Phone == nil || *prof.Phone != "2133334444" ||
		prof.CityName == nil || *prof.CityName != "Rio de Janeiro" || prof.LegalName != "Mercado Bom Ltda" {
		t.Fatalf("updated: %+v", prof)
	}
	customer.expect(http.StatusConflict, "PUT", "/portal/profile", upd, nil) // versão antiga
	var cities []struct{ Name string }
	customer.expect(http.StatusOK, "GET", "/portal/cities?search=niter", nil, &cities)
	if len(cities) == 0 || cities[0].Name != "Niterói" {
		t.Fatalf("cities: %+v", cities)
	}
	// O outro cliente não mudou.
	var otherName string
	if err := env.pool.QueryRow(ctx, "SELECT coalesce(email, '') FROM parties WHERE id = $1", other.ID).Scan(&otherName); err != nil || otherName != "" {
		t.Fatalf("other customer touched: %q %v", otherName, err)
	}

	// O histórico do cliente mostra que foi o próprio cliente.
	var hist struct {
		Events []struct {
			ByCustomer bool `json:"byCustomer"`
			Actor      *struct {
				Name string `json:"name"`
			} `json:"actor"`
		} `json:"events"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/audit/party/%d", cust.ID), nil, &hist)
	if len(hist.Events) == 0 || !hist.Events[0].ByCustomer || hist.Events[0].Actor == nil || hist.Events[0].Actor.Name != "Jorge (área do cliente)" {
		t.Fatalf("history: %+v", hist.Events)
	}
	// Registro de acessos: a entrada do cliente aparece, identificada.
	var log struct {
		Items []struct {
			Area     string  `json:"area"`
			Kind     string  `json:"kind"`
			UserName *string `json:"userName"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/access-log", nil, &log)
	found := false
	for _, it := range log.Items {
		if it.Area == "portal" && it.Kind == "session" && it.UserName != nil && *it.UserName == "Jorge (Mercado Bom)" {
			found = true
		}
	}
	if !found {
		t.Fatalf("portal login not in the access log: %+v", log.Items)
	}

	// --- Desativar: a sessão aberta cai e não entra mais ------------------------------
	var list struct {
		Items []portalAccountResp `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", path, nil, &list)
	if len(list.Items) != 1 || list.Items[0].Status != "active" || list.Items[0].LastLoginAt == nil {
		t.Fatalf("list: %+v", list.Items)
	}
	acc = list.Items[0]
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/portal-accounts/%d", acc.ID), map[string]any{
		"name": "Jorge", "email": "jorge@mercado.com", "active": false, "version": acc.Version,
	}, &acc)
	if acc.Status != "disabled" {
		t.Fatalf("disabled: %+v", acc)
	}
	customer.expect(http.StatusUnauthorized, "GET", "/portal/me", nil, nil)
	customer.expect(http.StatusUnauthorized, "POST", "/portal/auth/login", map[string]any{"email": "jorge@mercado.com", "password": "senha-do-jorge"}, nil)
	admin.expect(http.StatusConflict, "POST", fmt.Sprintf("/portal-accounts/%d/invite", acc.ID), nil, nil)

	// --- Reativar e reenviar o convite: o link antigo já não vale ------------------------
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/portal-accounts/%d", acc.ID), map[string]any{
		"name": "Jorge", "email": "jorge@mercado.com", "active": true, "version": acc.Version,
	}, &acc)
	env.mailer.reset()
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/portal-accounts/%d/invite", acc.ID), nil, &acc)
	again := env.mailer.waitFor(t, "jorge@mercado.com", "Seu acesso à área do cliente")
	newToken := portalToken.FindStringSubmatch(again.Text)[1]
	if newToken == token {
		t.Fatal("the new invite must have a new link")
	}

	// --- Esqueci a senha: responde igual para quem não existe ------------------------
	customer.expect(http.StatusAccepted, "POST", "/portal/auth/password/forgot", map[string]any{"email": "ninguem@x.com"}, nil)
	customer.expect(http.StatusAccepted, "POST", "/portal/auth/password/forgot", map[string]any{"email": "jorge@mercado.com"}, nil)
	reset := env.mailer.waitFor(t, "jorge@mercado.com", "Troca de senha da área do cliente")
	resetToken := portalToken.FindStringSubmatch(reset.Text)[1]
	customer.expect(http.StatusNoContent, "POST", "/portal/auth/password/reset", map[string]any{"token": resetToken, "password": "senha-nova-jorge"}, nil)
	customer.expect(http.StatusOK, "POST", "/portal/auth/login", map[string]any{"email": "jorge@mercado.com", "password": "senha-nova-jorge"}, nil)

	// --- Cliente inativado pelo box: o acesso cai junto -----------------------------
	if _, err := env.pool.Exec(ctx, "UPDATE customers SET status = 'inactive' WHERE party_id = $1", cust.ID); err != nil {
		t.Fatal(err)
	}
	customer.expect(http.StatusUnauthorized, "GET", "/portal/me", nil, nil)
}

// reset esquece os e-mails já recebidos.
func (f *fakeMailer) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = nil
}
