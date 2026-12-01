package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/certificate/certtest"
	"github.com/RicoGama/ceasa-fruit/api/internal/secrets"
)

type invoiceResp struct {
	ID          int64  `json:"id"`
	Model       int16  `json:"model"`
	Destination string `json:"destination"`
	Status      string `json:"status"`
	Ready       bool   `json:"ready"`
	Total       string `json:"total"`
	IcmsValue   string `json:"icmsValue"`
	PisValue    string `json:"pisValue"`
	CofinsValue string `json:"cofinsValue"`
	Recipient   *struct {
		Name string `json:"name"`
	} `json:"recipient"`
	Issues []struct {
		Severity, Where, Message string
	} `json:"issues"`
	Items []struct {
		Cfop      *string `json:"cfop"`
		IcmsCst   *string `json:"icmsCst"`
		IcmsValue string  `json:"icmsValue"`
		Unit      string  `json:"unit"`
	} `json:"items"`
}

func (r invoiceResp) has(where, text string) bool {
	for _, i := range r.Issues {
		if strings.HasPrefix(i.Where, where) && strings.Contains(i.Message, text) {
			return true
		}
	}
	return false
}

func TestIntegrationFiscal(t *testing.T) {
	box, err := secrets.New("chave-de-teste-com-mais-de-32-caracteres!!")
	if err != nil {
		t.Fatal(err)
	}
	env := setupIntegrationEnv(t, func(d *Deps) { d.Secrets = box })
	resetDatabase(t, env.pool)
	ctx := t.Context()
	for _, q := range []string{
		"DELETE FROM tax_groups WHERE name = 'Teste fiscal'",
		"UPDATE tax_groups SET validated_by = NULL, validated_at = NULL",
		"DELETE FROM tax_rules WHERE tax_group_id IN (SELECT id FROM tax_groups WHERE name <> 'Hortifrúti in natura')",
		"UPDATE fiscal_settings SET environment = 'homologation', nfce_csc_id = NULL, nfce_csc = NULL",
		"DELETE FROM digital_certificates",
	} {
		if _, err := env.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)
	admin.expect(http.StatusCreated, "POST", "/users", map[string]any{
		"name": "Vendedor", "email": "vend@test.com", "roleId": roleID(t, env.pool, "seller"), "password": "senha-teste-123",
	}, nil)
	seller := newClient(t, env.srv.URL)
	seller.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "vend@test.com", "password": "senha-teste-123"}, nil)

	// --- Grupos fiscais que vêm com o sistema ------------------------------------------
	var groups struct {
		Items []struct {
			ID      int64  `json:"id"`
			Name    string `json:"name"`
			Version int32  `json:"version"`
			Rules   []struct {
				Destination, Cfop, IcmsCst string
			} `json:"rules"`
		} `json:"items"`
	}
	seller.expect(http.StatusOK, "GET", "/fiscal/tax-groups", nil, &groups)
	group := map[string]int64{}
	var eggVersion int32
	for _, g := range groups.Items {
		group[g.Name] = g.ID
		if g.Name == "Ovos" {
			eggVersion = g.Version
		}
		if g.Name == "Hortifrúti in natura" && (len(g.Rules) != 2 || g.Rules[0].Cfop != "5102" || g.Rules[0].IcmsCst != "40") {
			t.Fatalf("seed rules: %+v", g)
		}
	}

	// --- Cadastros ------------------------------------------------------------------
	var tomato, egg, cust, sp idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{
		"name": "Tomate", "category": "vegetable", "stockUnit": "box", "ncm": "07020000", "taxGroupId": group["Hortifrúti in natura"],
	}, &tomato)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{
		"name": "Ovo", "category": "egg", "stockUnit": "dozen", "taxGroupId": group["Ovos"],
	}, &egg)
	if st, _ := admin.raw("POST", "/products", map[string]any{"name": "X", "category": "other", "stockUnit": "unit", "taxGroupId": 999999}); st != http.StatusUnprocessableEntity {
		t.Fatalf("bad tax group: %d", st)
	}
	address := func(city int) map[string]any {
		return map[string]any{"street": "Av. Brasil", "number": "19001", "district": "Irajá", "postalCode": "21530000", "cityId": city}
	}
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{
		"personType": "company", "document": "11444777000161", "legalName": "Mercado Bom Ltda", "taxpayerType": "taxpayer",
		"stateRegistration": "12345678", "address": address(3304557),
	}, &cust)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{
		"personType": "company", "document": "06990590000123", "legalName": "Rede Paulista Ltda", "taxpayerType": "non_taxpayer",
		"address": address(3550308), // São Paulo
	}, &sp)

	sale := func(customer any, channel string, items ...map[string]any) int64 {
		body := map[string]any{"channel": channel, "deliveryMode": "pickup", "items": items}
		if customer != nil {
			body["customerId"] = customer
		}
		var s idResp
		admin.expect(http.StatusCreated, "POST", "/sales", body, &s)
		return s.ID
	}
	tomatoItem := map[string]any{"productId": tomato.ID, "unitKind": "stock", "quantity": "2", "unitPrice": "100.00"}
	eggItem := map[string]any{"productId": egg.ID, "unitKind": "stock", "quantity": "10", "unitPrice": "10.00"}

	// --- Nota de venda para empresa do RJ: o que falta ----------------------------------
	s1 := sale(cust.ID, "phone", tomatoItem, eggItem)
	var inv invoiceResp
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/invoice", s1), map[string]any{}, &inv)
	if inv.Model != 55 || inv.Destination != "internal" || inv.Ready || inv.Recipient == nil || inv.Recipient.Name != "Mercado Bom Ltda" ||
		*inv.Items[0].Cfop != "5102" || inv.Items[0].Unit != "CX" || inv.Total != "300.00" {
		t.Fatalf("draft: %+v", inv)
	}
	for _, want := range [][2]string{
		{"company", "CNPJ"}, {"company", "regime"}, {"certificate", "certificado"},
		{"product:", "Ovo está sem NCM"}, {"tax_group:", "Ovos não tem regra"}, {"tax_group:", "não foram validadas"},
	} {
		if !inv.has(want[0], want[1]) {
			t.Fatalf("missing issue %v: %+v", want, inv.Issues)
		}
	}
	seller.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d/invoice", s1), nil, nil)
	seller.expect(http.StatusForbidden, "POST", fmt.Sprintf("/sales/%d/invoice", s1), map[string]any{}, nil)

	// --- Corrigir: empresa, certificado, NCM, regra dos ovos validada pelo contador ----------
	var company struct {
		Name    string `json:"name"`
		Version int32  `json:"version"`
	}
	admin.expect(http.StatusOK, "GET", "/company", nil, &company)
	cb := map[string]any{"name": company.Name, "document": "11222333000181", "stateRegistration": "87654321", "taxRegime": "presumido",
		"street": "Av. Brasil", "number": "19001", "district": "Irajá", "postalCode": "21530000", "cityId": 3304557, "version": company.Version}
	admin.expect(http.StatusOK, "PUT", "/company", cb, &company)
	pfx, pass := certtest.PFX(certtest.Options{})
	if st, out := admin.sendCertificate(pfx, pass); st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("certificate: %d %s", st, out)
	}
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/products/%d", egg.ID), map[string]any{
		"name": "Ovo", "category": "egg", "stockUnit": "dozen", "ncm": "04072100", "taxGroupId": group["Ovos"], "version": 1,
	}, nil)
	eggRules := []map[string]any{
		{"destination": "internal", "cfop": "5102", "icmsCst": "00", "icmsRate": "18", "pisCst": "01", "pisRate": "1.65", "cofinsCst": "01", "cofinsRate": "7.6"},
		{"destination": "interstate", "cfop": "6102", "icmsCst": "00", "icmsRate": "12", "pisCst": "01", "pisRate": "1.65", "cofinsCst": "01", "cofinsRate": "7.6"},
	}
	bad := []map[string]any{{"destination": "internal", "cfop": "6102", "icmsCst": "00", "icmsRate": "0", "pisCst": "01", "pisRate": "0", "cofinsCst": "01", "cofinsRate": "0"}}
	if st, out := admin.raw("PUT", fmt.Sprintf("/fiscal/tax-groups/%d", group["Ovos"]), map[string]any{"name": "Ovos", "rules": bad, "version": eggVersion}); st != http.StatusUnprocessableEntity ||
		!strings.Contains(out, "CFOP") {
		t.Fatalf("bad cfop: %d %s", st, out)
	}
	var g struct {
		ValidatedBy *string `json:"validatedBy"`
		Version     int32   `json:"version"`
	}
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/fiscal/tax-groups/%d", group["Ovos"]), map[string]any{
		"name": "Ovos", "rules": eggRules, "validatedBy": "Contador Silva", "version": eggVersion,
	}, &g)
	if g.ValidatedBy == nil || *g.ValidatedBy != "Contador Silva" {
		t.Fatalf("validated: %+v", g)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/invoice", s1), map[string]any{}, &inv)
	// Ovos: ICMS 18% de 100 = 18; PIS 1,65; COFINS 7,60. Hortifrúti isento.
	if inv.IcmsValue != "18.00" || inv.PisValue != "1.65" || inv.CofinsValue != "7.60" || *inv.Items[1].IcmsCst != "00" ||
		inv.has("company", "") || inv.has("certificate", "") || inv.has("product:", "") || inv.has("tax_group:", "Ovos") {
		t.Fatalf("after fixes: %+v", inv)
	}
	// Só sobra o aviso do hortifrúti não validado: em homologação não impede.
	if !inv.Ready || !inv.has("tax_group:", "Hortifrúti in natura ainda não foram validadas") {
		t.Fatalf("ready in homologation: %+v", inv)
	}

	// --- Produção: regra não validada impede; Simples exige CSOSN ------------------------------
	var settings struct {
		Version int32 `json:"version"`
	}
	admin.expect(http.StatusOK, "GET", "/fiscal/settings", nil, &settings)
	sb := map[string]any{"environment": "production", "nfeSeries": 1, "nfceSeries": 1, "operationNature": "Venda de mercadoria", "version": settings.Version}
	admin.expect(http.StatusOK, "PUT", "/fiscal/settings", sb, &settings)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/invoice", s1), map[string]any{}, &inv)
	if inv.Ready {
		t.Fatalf("production with not validated rules: %+v", inv.Issues)
	}
	cb["taxRegime"], cb["version"] = "simples", company.Version
	admin.expect(http.StatusOK, "PUT", "/company", cb, &company)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/invoice", s1), map[string]any{}, &inv)
	if !inv.has("tax_group:", "CSOSN") {
		t.Fatalf("simples needs CSOSN: %+v", inv.Issues)
	}

	// --- Para SP: interestadual, CFOP 6102 --------------------------------------------
	s2 := sale(sp.ID, "phone", tomatoItem)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/invoice", s2), map[string]any{}, &inv)
	if inv.Destination != "interstate" || *inv.Items[0].Cfop != "6102" {
		t.Fatalf("interstate: %+v", inv)
	}

	// --- Balcão sem cliente: NFC-e, precisa do CSC --------------------------------------
	s3 := sale(nil, "counter", tomatoItem)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/invoice", s3), map[string]any{}, &inv)
	if inv.Model != 65 || inv.Recipient != nil || !inv.has("settings", "CSC") {
		t.Fatalf("nfc-e: %+v", inv)
	}
	sb["nfceCscId"], sb["nfceCsc"], sb["version"] = "1", "ABCD1234EFGH5678", settings.Version
	admin.expect(http.StatusOK, "PUT", "/fiscal/settings", sb, &settings)
	var shown map[string]any
	admin.expect(http.StatusOK, "GET", "/fiscal/settings", nil, &shown)
	if shown["hasNfceCsc"] != true || shown["nfceCsc"] != nil {
		t.Fatalf("csc never returned: %+v", shown)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/invoice", s3), map[string]any{}, &inv)
	if inv.has("settings", "CSC") {
		t.Fatalf("csc set: %+v", inv.Issues)
	}
	// NF-e sem cliente, NFC-e para empresa: recusadas.
	if st, _ := admin.raw("POST", fmt.Sprintf("/sales/%d/invoice", s3), map[string]any{"model": 55}); st != http.StatusUnprocessableEntity {
		t.Fatalf("nf-e without customer: %d", st)
	}
	if st, _ := admin.raw("POST", fmt.Sprintf("/sales/%d/invoice", s1), map[string]any{"model": 65}); st != http.StatusUnprocessableEntity {
		t.Fatalf("nfc-e for a company: %d", st)
	}

	// --- Lista, histórico, venda cancelada ------------------------------------------------
	var list struct {
		Items []struct {
			Status     string `json:"status"`
			IssueCount int32  `json:"issueCount"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/invoices?status=draft", nil, &list)
	if len(list.Items) != 3 {
		t.Fatalf("drafts: %d (refazer o rascunho não pode duplicar)", len(list.Items))
	}
	var h historyResp
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/audit/tax_group/%d", group["Ovos"]), nil, &h)
	if len(h.Events) < 1 {
		t.Fatalf("tax group history: %d", len(h.Events))
	}
	s4 := sale(cust.ID, "phone", tomatoItem)
	var s4r struct {
		Version int32 `json:"version"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d", s4), nil, &s4r)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/status", s4), map[string]any{"action": "cancel", "reason": "x", "version": s4r.Version}, nil)
	if st, _ := admin.raw("POST", fmt.Sprintf("/sales/%d/invoice", s4), map[string]any{}); st != http.StatusConflict {
		t.Fatalf("cancelled sale: %d", st)
	}
	seller.expect(http.StatusForbidden, "PUT", "/fiscal/settings", sb, nil)
}
