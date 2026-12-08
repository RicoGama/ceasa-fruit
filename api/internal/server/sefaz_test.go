package server

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/certificate/certtest"
	"github.com/RicoGama/ceasa-fruit/api/internal/fiscal"
	"github.com/RicoGama/ceasa-fruit/api/internal/fiscal/nfe"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/secrets"
)

// fakeSefaz faz o papel da SEFAZ: autoriza ou rejeita conforme o que o teste
// pediu, guarda o que recebeu e exige o certificado na conexão.
type fakeSefaz struct {
	mu        sync.Mutex
	calls     []string          // serviço de cada chamada
	authorize []string          // próximas respostas da autorização: "ok", "reject", "down"
	known     map[string]string // chave → protocolo (a "base" da SEFAZ)
	seq       int
}

var reKey = regexp.MustCompile(`Id="NFe(\d{44})"`)
var reChNFe = regexp.MustCompile(`<chNFe>(\d{44})</chNFe>`)

func (f *fakeSefaz) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		http.Error(w, "certificado obrigatorio", http.StatusForbidden)
		return
	}
	b, _ := io.ReadAll(r.Body)
	body := string(b)
	f.mu.Lock()
	defer f.mu.Unlock()
	svc := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	f.calls = append(f.calls, svc)
	soap := func(inner string) {
		w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><soap:Envelope xmlns:soap="http://www.w3.org/2003/05/soap-envelope"><soap:Body><nfeResultMsg xmlns="http://www.portalfiscal.inf.br/nfe/wsdl/x">`+inner+`</nfeResultMsg></soap:Body></soap:Envelope>`)
	}
	prot := func(key, nProt string, code int, reason string) string {
		p := `<protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><verAplic>FAKE</verAplic><chNFe>` + key + `</chNFe><dhRecbto>2026-12-08T10:00:00-03:00</dhRecbto>`
		if nProt != "" {
			p += `<nProt>` + nProt + `</nProt>`
		}
		return p + fmt.Sprintf(`<cStat>%d</cStat><xMotivo>%s</xMotivo></infProt></protNFe>`, code, reason)
	}
	switch svc {
	case "NFeAutorizacao4.asmx":
		key := reKey.FindStringSubmatch(body)[1]
		next := "ok"
		if len(f.authorize) > 0 {
			next, f.authorize = f.authorize[0], f.authorize[1:]
		}
		switch next {
		case "down":
			// a nota chega, é autorizada, mas a resposta se perde
			f.seq++
			f.known[key] = fmt.Sprintf("33326%010d", f.seq)
			http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
		case "reject":
			soap(`<retEnviNFe versao="4.00"><cStat>104</cStat><xMotivo>Lote processado</xMotivo>` + prot(key, "", 778, "Rejeicao: Informado NCM inexistente") + `</retEnviNFe>`)
		default:
			f.seq++
			f.known[key] = fmt.Sprintf("33326%010d", f.seq)
			soap(`<retEnviNFe versao="4.00"><cStat>104</cStat><xMotivo>Lote processado</xMotivo>` + prot(key, f.known[key], 100, "Autorizado o uso da NF-e") + `</retEnviNFe>`)
		}
	case "NfeConsulta4.asmx":
		key := reChNFe.FindStringSubmatch(body)[1]
		if n, ok := f.known[key]; ok {
			soap(`<retConsSitNFe versao="4.00"><cStat>100</cStat><xMotivo>Autorizado o uso da NF-e</xMotivo>` + prot(key, n, 100, "Autorizado o uso da NF-e") + `</retConsSitNFe>`)
		} else {
			soap(`<retConsSitNFe versao="4.00"><cStat>217</cStat><xMotivo>Rejeicao: NF-e nao consta na base de dados da SEFAZ</xMotivo></retConsSitNFe>`)
		}
	case "recepcaoevento4.asmx":
		if !strings.Contains(body, "<Signature") {
			soap(`<retEnvEvento versao="1.00"><cStat>215</cStat><xMotivo>Falha no schema</xMotivo></retEnvEvento>`)
			return
		}
		f.seq++
		soap(fmt.Sprintf(`<retEnvEvento versao="1.00"><cStat>128</cStat><xMotivo>Lote de Evento Processado</xMotivo><retEvento versao="1.00"><infEvento><tpAmb>2</tpAmb><cStat>135</cStat><xMotivo>Evento registrado e vinculado a NF-e</xMotivo><nProt>33326%010d</nProt></infEvento></retEvento></retEnvEvento>`, f.seq))
	case "nfeinutilizacao4.asmx":
		soap(`<retInutNFe versao="4.00"><infInut><tpAmb>2</tpAmb><cStat>102</cStat><xMotivo>Inutilizacao de numero homologado</xMotivo><nProt>333260000009999</nProt></infInut></retInutNFe>`)
	case "NfeStatusServico4.asmx":
		soap(`<retConsStatServ versao="4.00"><cStat>107</cStat><xMotivo>Servico em Operacao</xMotivo></retConsStatServ>`)
	default:
		http.Error(w, "servico desconhecido "+svc, http.StatusNotFound)
	}
}

func TestIntegrationSefaz(t *testing.T) {
	box, err := secrets.New("chave-de-teste-com-mais-de-32-caracteres!!")
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeSefaz{known: map[string]string{}}
	srv := httptest.NewUnstartedServer(fake)
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())

	env := setupIntegrationEnv(t, func(d *Deps) {
		d.Secrets = box
		d.Fiscal = &fiscal.Service{DB: postgres.NewDB(d.Pool), Box: box, Logger: d.Logger,
			Sefaz: fiscal.SefazConfig{BaseURL: srv.URL + "/ws", RootCAs: roots, Timeout: 5 * time.Second}}
	})
	resetDatabase(t, env.pool)
	for _, q := range []string{
		"UPDATE fiscal_settings SET environment = 'homologation', nfce_csc_id = NULL, nfce_csc = NULL",
		"DELETE FROM digital_certificates",
		"DELETE FROM invoice_sequences",
		"DELETE FROM invoice_inutilizations",
	} {
		if _, err := env.pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	// Empresa, certificado, cliente e produto prontos para a nota.
	var company struct {
		Name    string `json:"name"`
		Version int32  `json:"version"`
	}
	admin.expect(http.StatusOK, "GET", "/company", nil, &company)
	admin.expect(http.StatusOK, "PUT", "/company", map[string]any{"name": company.Name, "document": "11222333000181", "stateRegistration": "87654321",
		"taxRegime": "presumido", "street": "Av. Brasil", "number": "19001", "district": "Irajá", "postalCode": "21530000", "cityId": 3304557,
		"version": company.Version}, nil)
	pfx, pass := certtest.PFX(certtest.Options{})
	if st, out := admin.sendCertificate(pfx, pass); st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("certificate: %d %s", st, out)
	}
	var groups struct {
		Items []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/fiscal/tax-groups", nil, &groups)
	var hortifruti int64
	for _, g := range groups.Items {
		if g.Name == "Hortifrúti in natura" {
			hortifruti = g.ID
		}
	}
	var tomato, cust idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Tomate", "category": "vegetable", "stockUnit": "box",
		"ncm": "07020000", "taxGroupId": hortifruti}, &tomato)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "document": "11444777000161",
		"legalName": "Mercado Bom Ltda", "taxpayerType": "taxpayer", "stateRegistration": "12345678",
		"address": map[string]any{"street": "Av. Brasil", "number": "1", "district": "Irajá", "postalCode": "21530000", "cityId": 3304557}}, &cust)

	type invR struct {
		ID           int64   `json:"id"`
		Status       string  `json:"status"`
		Number       *int32  `json:"number"`
		AccessKey    *string `json:"accessKey"`
		Protocol     *string `json:"protocol"`
		StatusReason *string `json:"statusReason"`
		LastError    *string `json:"lastError"`
		Ready        bool    `json:"ready"`
		Events       []struct {
			Kind     string `json:"kind"`
			Seq      int    `json:"seq"`
			Protocol string `json:"protocol"`
		} `json:"events"`
	}
	newInvoice := func() (int64, invR) {
		t.Helper()
		var s idResp
		admin.expect(http.StatusCreated, "POST", "/sales", map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "pickup",
			"items": []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": "2", "unitPrice": "100.00"}}}, &s)
		var inv invR
		admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/invoice", s.ID), map[string]any{}, &inv)
		if !inv.Ready {
			t.Fatalf("not ready: %+v", inv)
		}
		return s.ID, inv
	}
	// wait: espera a fila terminar (a nota sai de "processing").
	wait := func(id int64) invR {
		t.Helper()
		var inv invR
		for i := 0; i < 150; i++ {
			admin.expect(http.StatusOK, "GET", fmt.Sprintf("/invoices/%d", id), nil, &inv)
			if inv.Status != "processing" {
				return inv
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("still processing: %+v", inv)
		return inv
	}
	transmit := func(id int64) invR {
		t.Helper()
		var inv invR
		admin.expect(http.StatusOK, "POST", fmt.Sprintf("/invoices/%d/transmit", id), nil, &inv)
		if inv.Status != "processing" || inv.Number == nil || inv.AccessKey == nil {
			t.Fatalf("transmit: %+v", inv)
		}
		return inv
	}

	// --- Status do serviço ---------------------------------------------------------------
	var st struct {
		Items []struct {
			Model  int  `json:"model"`
			Online bool `json:"online"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/fiscal/sefaz-status", nil, &st)
	if len(st.Items) != 2 || !st.Items[0].Online || !st.Items[1].Online {
		t.Fatalf("status: %+v", st)
	}

	// --- 1. Autorizada ----------------------------------------------------------------
	sale1, inv1 := newInvoice()
	sent := transmit(inv1.ID)
	if *sent.Number != 1 {
		t.Fatalf("first number: %+v", sent)
	}
	if st, _ := admin.raw("POST", fmt.Sprintf("/invoices/%d/transmit", inv1.ID), nil); st != http.StatusConflict {
		t.Fatalf("transmit twice: %d", st)
	}
	inv1 = wait(inv1.ID)
	if inv1.Status != "authorized" || inv1.Protocol == nil || !strings.Contains(*inv1.StatusReason, "100") {
		t.Fatalf("authorized: %+v", inv1)
	}
	st1, xml := admin.raw("GET", fmt.Sprintf("/invoices/%d/xml", inv1.ID), nil)
	if st1 != http.StatusOK || !strings.Contains(xml, "<nfeProc ") || !strings.Contains(xml, "<protNFe versao=\"4.00\">") {
		t.Fatalf("nfeProc: %d %s", st1, xml)
	}
	if _, err := nfe.Verify([]byte(xml)); err != nil {
		t.Fatalf("signature inside nfeProc: %v", err)
	}
	// Venda com nota autorizada não cancela nem muda.
	var sale struct {
		Version int32 `json:"version"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d", sale1), nil, &sale)
	if st, out := admin.raw("POST", fmt.Sprintf("/sales/%d/status", sale1), map[string]any{"action": "cancel", "reason": "teste", "version": sale.Version}); st != http.StatusConflict ||
		!strings.Contains(out, "cancel the invoice first") {
		t.Fatalf("cancel sale with invoice: %d %s", st, out)
	}

	// Carta de correção e cancelamento.
	if st, out := admin.raw("POST", fmt.Sprintf("/invoices/%d/corrections", inv1.ID), map[string]any{"text": "curta"}); st != http.StatusUnprocessableEntity {
		t.Fatalf("short cce: %d %s", st, out)
	}
	admin.expect(http.StatusCreated, "POST", fmt.Sprintf("/invoices/%d/corrections", inv1.ID), map[string]any{"text": "Endereco de entrega: Rua das Flores, 10"}, &inv1)
	admin.expect(http.StatusCreated, "POST", fmt.Sprintf("/invoices/%d/corrections", inv1.ID), map[string]any{"text": "Endereco de entrega: Rua das Flores, 12"}, &inv1)
	if len(inv1.Events) != 2 || inv1.Events[1].Seq != 2 || inv1.Events[0].Kind != "correction" {
		t.Fatalf("cce: %+v", inv1.Events)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/invoices/%d/cancel", inv1.ID), map[string]any{"reason": "Venda desfeita a pedido do cliente"}, &inv1)
	if inv1.Status != "cancelled" || len(inv1.Events) != 3 || inv1.Events[2].Kind != "cancellation" {
		t.Fatalf("cancelled: %+v", inv1)
	}
	if st, _ := admin.raw("POST", fmt.Sprintf("/invoices/%d/cancel", inv1.ID), map[string]any{"reason": "Venda desfeita a pedido do cliente"}); st != http.StatusConflict {
		t.Fatalf("cancel twice: %d", st)
	}
	var evXML string
	if err := env.pool.QueryRow(t.Context(), "SELECT xml FROM invoice_events WHERE invoice_id = $1 AND kind = 'cancellation'", inv1.ID).Scan(&evXML); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(evXML, "<procEventoNFe") || !strings.Contains(evXML, "<cStat>135</cStat>") {
		t.Fatalf("procEventoNFe: %s", evXML)
	}
	if _, err := nfe.VerifyElement([]byte(evXML), "infEvento"); err != nil {
		t.Fatalf("event signature: %v", err)
	}
	// Com a nota cancelada, a venda pode ser cancelada.
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d", sale1), nil, &sale)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/status", sale1), map[string]any{"action": "cancel", "reason": "nota cancelada", "version": sale.Version}, nil)

	// --- 2. Rejeitada: refazer reaproveita o número ----------------------------------------
	sale2, inv2 := newInvoice()
	fake.mu.Lock()
	fake.authorize = []string{"reject"}
	fake.mu.Unlock()
	transmit(inv2.ID)
	inv2 = wait(inv2.ID)
	if inv2.Status != "rejected" || *inv2.Number != 2 || !strings.Contains(*inv2.StatusReason, "778") {
		t.Fatalf("rejected: %+v", inv2)
	}
	var redo invR
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/invoice", sale2), map[string]any{}, &redo)
	if redo.Status != "draft" || redo.Number == nil || *redo.Number != 2 {
		t.Fatalf("redo keeps number: %+v", redo)
	}
	transmit(redo.ID)
	if redo = wait(redo.ID); redo.Status != "authorized" || *redo.Number != 2 {
		t.Fatalf("redo authorized: %+v", redo)
	}

	// --- 3. A SEFAZ autoriza mas a resposta se perde: consulta antes de reenviar ------------
	_, inv3 := newInvoice()
	fake.mu.Lock()
	fake.authorize = []string{"down"}
	before := len(fake.calls)
	fake.mu.Unlock()
	transmit(inv3.ID)
	var mid invR
	for i := 0; i < 100; i++ { // a primeira tentativa falha e anota o erro
		admin.expect(http.StatusOK, "GET", fmt.Sprintf("/invoices/%d", inv3.ID), nil, &mid)
		if mid.LastError != nil || mid.Status != "processing" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if mid.LastError == nil || !strings.Contains(*mid.LastError, "não respondeu") {
		t.Fatalf("last error: %+v", mid)
	}
	// A fila tenta de novo em 10s; para o teste não esperar, roda a 2ª tentativa já.
	if err := env.queueFiscal(t, inv3.ID); err != nil {
		t.Fatal(err)
	}
	inv3 = wait(inv3.ID)
	fake.mu.Lock()
	calls := append([]string(nil), fake.calls[before:]...)
	fake.mu.Unlock()
	if inv3.Status != "authorized" || inv3.LastError != nil {
		t.Fatalf("authorized after timeout: %+v", inv3)
	}
	authCount := 0
	for _, c := range calls {
		if c == "NFeAutorizacao4.asmx" {
			authCount++
		}
	}
	if authCount != 1 || calls[len(calls)-1] != "NfeConsulta4.asmx" {
		t.Fatalf("must consult instead of sending twice: %v", calls)
	}

	// --- 4. Inutilização --------------------------------------------------------------
	if st, out := admin.raw("POST", "/fiscal/inutilizations", map[string]any{"model": 55, "series": 1, "first": 1, "last": 5,
		"reason": "Numeros pulados por falha no sistema"}); st != http.StatusConflict || !strings.Contains(out, "already sent") {
		t.Fatalf("inutilize used numbers: %d %s", st, out)
	}
	var inut struct {
		Protocol string `json:"protocol"`
	}
	admin.expect(http.StatusCreated, "POST", "/fiscal/inutilizations", map[string]any{"model": 55, "series": 1, "first": 10, "last": 12,
		"reason": "Numeros pulados por falha no sistema"}, &inut)
	if inut.Protocol != "333260000009999" {
		t.Fatalf("inutilization: %+v", inut)
	}
	var list struct {
		Items []struct {
			First int `json:"first"`
			Last  int `json:"last"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/fiscal/inutilizations", nil, &list)
	if len(list.Items) != 1 || list.Items[0].First != 10 || list.Items[0].Last != 12 {
		t.Fatalf("list: %+v", list)
	}
}
