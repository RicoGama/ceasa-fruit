package server

import (
	"archive/zip"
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
	byNumber  map[string]string // modelo+série+número → chave autorizada
	paths     []string          // caminho de cada chamada (a SVC fica em /svc/)
	seq       int
	events    map[string][]string // chave → procEventoNFe registrados
	inuts     map[string]bool     // faixas inutilizadas (o pedido assinado, sem a assinatura)
	loseNext  bool                // o próximo evento/inutilização é registrado, mas a resposta se perde
}

var (
	reEvKey  = regexp.MustCompile(`<chNFe>(\d{44})</chNFe>`)
	reTpEv   = regexp.MustCompile(`<tpEvento>(\d+)</tpEvento>`)
	reSeqEv  = regexp.MustCompile(`<nSeqEvento>(\d+)</nSeqEvento>`)
	reInutID = regexp.MustCompile(`<infInut Id="(ID\d+)"`)
)

// numberID: emitente, modelo, série e número (a chave sem a data, o tpEmis e o código).
func numberID(key string) string { return key[6:34] }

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
	f.paths = append(f.paths, r.URL.Path)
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
		if other, ok := f.byNumber[numberID(key)]; ok && other != key {
			// O número já foi autorizado com outra chave (contingência).
			soap(`<retEnviNFe versao="4.00"><cStat>104</cStat><xMotivo>Lote processado</xMotivo>` +
				prot(key, "", 539, "Rejeicao: Duplicidade de NF-e, com diferenca na Chave de Acesso [chNFe:"+other+"]") + `</retEnviNFe>`)
			return
		}
		switch next {
		case "fail":
			// SEFAZ fora do ar: a nota nem chega.
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		case "down":
			// a nota chega, é autorizada, mas a resposta se perde
			f.seq++
			f.known[key] = fmt.Sprintf("33326%010d", f.seq)
			f.byNumber[numberID(key)] = key
			http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
		case "reject":
			soap(`<retEnviNFe versao="4.00"><cStat>104</cStat><xMotivo>Lote processado</xMotivo>` + prot(key, "", 778, "Rejeicao: Informado NCM inexistente") + `</retEnviNFe>`)
		default:
			f.seq++
			f.known[key] = fmt.Sprintf("33326%010d", f.seq)
			f.byNumber[numberID(key)] = key
			soap(`<retEnviNFe versao="4.00"><cStat>104</cStat><xMotivo>Lote processado</xMotivo>` + prot(key, f.known[key], 100, "Autorizado o uso da NF-e") + `</retEnviNFe>`)
		}
	case "NfeConsulta4.asmx", "NFeConsultaProtocolo4.asmx":
		key := reChNFe.FindStringSubmatch(body)[1]
		if n, ok := f.known[key]; ok {
			soap(`<retConsSitNFe versao="4.00"><cStat>100</cStat><xMotivo>Autorizado o uso da NF-e</xMotivo>` + prot(key, n, 100, "Autorizado o uso da NF-e") +
				strings.Join(f.events[key], "") + `</retConsSitNFe>`)
		} else {
			soap(`<retConsSitNFe versao="4.00"><cStat>217</cStat><xMotivo>Rejeicao: NF-e nao consta na base de dados da SEFAZ</xMotivo></retConsSitNFe>`)
		}
	case "recepcaoevento4.asmx":
		if !strings.Contains(body, "<Signature") {
			soap(`<retEnvEvento versao="1.00"><cStat>215</cStat><xMotivo>Falha no schema</xMotivo></retEnvEvento>`)
			return
		}
		key, tp, sq := reEvKey.FindStringSubmatch(body)[1], reTpEv.FindStringSubmatch(body)[1], reSeqEv.FindStringSubmatch(body)[1]
		for _, e := range f.events[key] {
			if strings.Contains(e, "<tpEvento>"+tp+"</tpEvento>") && strings.Contains(e, "<nSeqEvento>"+sq+"</nSeqEvento>") {
				soap(`<retEnvEvento versao="1.00"><cStat>128</cStat><xMotivo>Lote de Evento Processado</xMotivo><retEvento versao="1.00"><infEvento><tpAmb>2</tpAmb><cStat>573</cStat><xMotivo>Rejeicao: Duplicidade de evento</xMotivo></infEvento></retEvento></retEnvEvento>`)
				return
			}
		}
		f.seq++
		ret := fmt.Sprintf(`<retEvento versao="1.00"><infEvento><tpAmb>2</tpAmb><cStat>135</cStat><xMotivo>Evento registrado e vinculado a NF-e</xMotivo><nProt>33326%010d</nProt></infEvento></retEvento>`, f.seq)
		ev := body[strings.Index(body, "<evento"):]
		ev = ev[:strings.Index(ev, "</evento>")+len("</evento>")]
		f.events[key] = append(f.events[key], `<procEventoNFe versao="1.00">`+ev+ret+`</procEventoNFe>`)
		if f.loseNext {
			f.loseNext = false
			http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
			return
		}
		soap(`<retEnvEvento versao="1.00"><cStat>128</cStat><xMotivo>Lote de Evento Processado</xMotivo>` + ret + `</retEnvEvento>`)
	case "nfeinutilizacao4.asmx":
		id := reInutID.FindStringSubmatch(body)[1]
		if f.inuts[id] {
			soap(`<retInutNFe versao="4.00"><infInut><tpAmb>2</tpAmb><cStat>563</cStat><xMotivo>Rejeicao: Ja existe pedido de inutilizacao com a mesma faixa</xMotivo></infInut></retInutNFe>`)
			return
		}
		f.inuts[id] = true
		if f.loseNext {
			f.loseNext = false
			http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
			return
		}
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
	fake := &fakeSefaz{known: map[string]string{}, byNumber: map[string]string{}, events: map[string][]string{}, inuts: map[string]bool{}}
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
		"TRUNCATE invoice_inutilizations",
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
		Model        int     `json:"model"`
		Status       string  `json:"status"`
		EmissionType int     `json:"emissionType"`
		EmailedTo    *string `json:"emailedTo"`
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

	// --- 4b. A SEFAZ registra o evento, mas a resposta se perde ----------------------------
	// O reenvio recebe "duplicidade"; o sistema consulta a nota e grava o que a
	// SEFAZ tem (cancelamento, carta de correção) em vez de mostrar erro.
	lose := func() {
		fake.mu.Lock()
		fake.loseNext = true
		fake.mu.Unlock()
	}
	_, invC := newInvoice()
	transmit(invC.ID)
	if invC = wait(invC.ID); invC.Status != "authorized" {
		t.Fatalf("authorized: %+v", invC)
	}
	lose()
	if st, _ := admin.raw("POST", fmt.Sprintf("/invoices/%d/corrections", invC.ID), map[string]any{"text": "Endereco de entrega: Rua das Flores, 10"}); st != http.StatusServiceUnavailable {
		t.Fatalf("cce lost answer: %d", st)
	}
	admin.expect(http.StatusCreated, "POST", fmt.Sprintf("/invoices/%d/corrections", invC.ID), map[string]any{"text": "Endereco de entrega: Rua das Flores, 10"}, &invC)
	if len(invC.Events) != 1 || invC.Events[0].Seq != 1 || invC.Events[0].Protocol == "" {
		t.Fatalf("cce reconciled: %+v", invC.Events)
	}
	lose()
	if st, _ := admin.raw("POST", fmt.Sprintf("/invoices/%d/cancel", invC.ID), map[string]any{"reason": "Venda desfeita a pedido do cliente"}); st != http.StatusServiceUnavailable {
		t.Fatalf("cancel lost answer: %d", st)
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/invoices/%d", invC.ID), nil, &invC)
	if invC.Status != "authorized" {
		t.Fatalf("still authorized here: %+v", invC)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/invoices/%d/cancel", invC.ID), map[string]any{"reason": "Venda desfeita a pedido do cliente"}, &invC)
	if invC.Status != "cancelled" || len(invC.Events) != 2 || invC.Events[1].Kind != "cancellation" || invC.Events[1].Protocol == "" {
		t.Fatalf("cancel reconciled: %+v", invC)
	}
	var cancelXML string
	if err := env.pool.QueryRow(t.Context(), "SELECT xml FROM invoice_events WHERE invoice_id = $1 AND kind = 'cancellation'", invC.ID).Scan(&cancelXML); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cancelXML, "<procEventoNFe") || !strings.Contains(cancelXML, "<tpEvento>110111</tpEvento>") {
		t.Fatalf("cancel xml from the consult: %s", cancelXML)
	}
	// Inutilização: 563 (mesma faixa) no reenvio grava a inutilização.
	lose()
	if st, _ := admin.raw("POST", "/fiscal/inutilizations", map[string]any{"model": 55, "series": 1, "first": 30, "last": 31,
		"reason": "Numeros pulados por falha no sistema"}); st != http.StatusServiceUnavailable {
		t.Fatalf("inutilization lost answer: %d", st)
	}
	admin.expect(http.StatusCreated, "POST", "/fiscal/inutilizations", map[string]any{"model": 55, "series": 1, "first": 30, "last": 31,
		"reason": "Numeros pulados por falha no sistema"}, nil)
	admin.expect(http.StatusOK, "GET", "/fiscal/inutilizations", nil, &list)
	if len(list.Items) != 2 || list.Items[0].First != 30 {
		t.Fatalf("inutilization reconciled: %+v", list)
	}

	// --- 5. Contingência da NF-e (SVC-AN), DANFE e e-mail --------------------------------
	_, inv5 := newInvoice()
	fake.mu.Lock()
	fake.authorize = []string{"fail"}
	fake.mu.Unlock()
	first := transmit(inv5.ID)
	for i := 0; i < 100; i++ {
		admin.expect(http.StatusOK, "GET", fmt.Sprintf("/invoices/%d", inv5.ID), nil, &mid)
		if mid.LastError != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st, _ := admin.raw("POST", fmt.Sprintf("/invoices/%d/contingency", inv5.ID), map[string]any{"reason": "curta"}); st != http.StatusUnprocessableEntity {
		t.Fatalf("short reason: %d", st)
	}
	var cont invR
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/invoices/%d/contingency", inv5.ID), map[string]any{"reason": "SEFAZ autorizadora fora do ar"}, &cont)
	if cont.Status != "processing" || cont.EmissionType != 6 || *cont.AccessKey == *first.AccessKey || (*cont.AccessKey)[34] != '6' ||
		*cont.Number != *first.Number {
		t.Fatalf("contingency: %+v", cont)
	}
	if st, _ := admin.raw("POST", fmt.Sprintf("/invoices/%d/contingency", inv5.ID), map[string]any{"reason": "SEFAZ autorizadora fora do ar"}); st != http.StatusConflict {
		t.Fatalf("contingency twice: %d", st)
	}
	fake.mu.Lock()
	before = len(fake.paths)
	fake.mu.Unlock()
	if err := env.queueFiscal(t, inv5.ID); err != nil {
		t.Fatal(err)
	}
	if inv5 = wait(inv5.ID); inv5.Status != "authorized" || inv5.EmissionType != 6 {
		t.Fatalf("authorized in SVC: %+v", inv5)
	}
	fake.mu.Lock()
	paths := append([]string(nil), fake.paths[before:]...)
	fake.mu.Unlock()
	if !strings.Contains(strings.Join(paths, " "), "/ws/svc/NFeAutorizacao4/NFeAutorizacao4.asmx") {
		t.Fatalf("must go to SVC-AN: %v", paths)
	}
	st5, pdf := admin.raw("GET", fmt.Sprintf("/invoices/%d/danfe", inv5.ID), nil)
	if st5 != http.StatusOK || !strings.HasPrefix(pdf, "%PDF") {
		t.Fatalf("danfe: %d %.40s", st5, pdf)
	}
	if st, _ := admin.raw("GET", fmt.Sprintf("/invoices/%d/receipt", inv5.ID), nil); st != http.StatusConflict {
		t.Fatalf("NF-e has no receipt: %d", st)
	}
	// O cliente não tem e-mail: precisa informar.
	if st, out := admin.raw("POST", fmt.Sprintf("/invoices/%d/email", inv5.ID), map[string]any{}); st != http.StatusUnprocessableEntity ||
		!strings.Contains(out, "no email") {
		t.Fatalf("email without address: %d %s", st, out)
	}
	admin.expect(http.StatusAccepted, "POST", fmt.Sprintf("/invoices/%d/email", inv5.ID), map[string]any{"to": "compras@mercado.test"}, nil)
	msg := env.mailer.waitFor(t, "compras@mercado.test", fmt.Sprintf("NF-e nº %d", *inv5.Number))
	if len(msg.Attachments) != 2 || !strings.HasSuffix(msg.Attachments[0].Name, "-procNFe.xml") ||
		!strings.Contains(string(msg.Attachments[0].Data), "<nfeProc") || !strings.HasPrefix(string(msg.Attachments[1].Data), "%PDF") {
		t.Fatalf("attachments: %+v", msg.Attachments)
	}
	for i := 0; i < 50; i++ {
		admin.expect(http.StatusOK, "GET", fmt.Sprintf("/invoices/%d", inv5.ID), nil, &inv5)
		if inv5.EmailedTo != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if inv5.EmailedTo == nil || *inv5.EmailedTo != "compras@mercado.test" {
		t.Fatalf("emailed: %+v", inv5)
	}

	// --- 6. A nota normal tinha sido autorizada: a contingência dá 539 e vale a normal ----
	_, inv6 := newInvoice()
	fake.mu.Lock()
	fake.authorize = []string{"down"}
	fake.mu.Unlock()
	normal := transmit(inv6.ID)
	for i := 0; i < 100; i++ {
		admin.expect(http.StatusOK, "GET", fmt.Sprintf("/invoices/%d", inv6.ID), nil, &mid)
		if mid.LastError != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/invoices/%d/contingency", inv6.ID), map[string]any{"reason": "SEFAZ autorizadora fora do ar"}, &cont)
	if err := env.queueFiscal(t, inv6.ID); err != nil {
		t.Fatal(err)
	}
	if inv6 = wait(inv6.ID); inv6.Status != "authorized" || inv6.EmissionType != 1 || *inv6.AccessKey != *normal.AccessKey {
		t.Fatalf("the normal one counts: %+v", inv6)
	}

	// --- 7. NFC-e offline: o cupom sai antes da SEFAZ, e-mail automático -----------------
	var sb map[string]any
	admin.expect(http.StatusOK, "GET", "/fiscal/settings", nil, &sb)
	admin.expect(http.StatusOK, "PUT", "/fiscal/settings", map[string]any{"environment": "homologation", "nfeSeries": 1, "nfceSeries": 1,
		"operationNature": sb["operationNature"], "nfceCscId": "1", "nfceCsc": "ABCD1234EFGH5678", "receiptCopies": 2,
		"version": sb["version"]}, &sb)
	if sb["receiptCopies"] != float64(2) || sb["emailInvoices"] != true {
		t.Fatalf("settings: %+v", sb)
	}
	var cs idResp
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "individual", "document": "52998224725",
		"legalName": "Maria Consumidora", "email": "maria@cliente.test"}, &cs)
	var s7 idResp
	admin.expect(http.StatusCreated, "POST", "/sales", map[string]any{"customerId": cs.ID, "channel": "counter", "deliveryMode": "pickup",
		"items": []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": "1", "unitPrice": "30.00"}}}, &s7)
	var inv7 invR
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/invoice", s7.ID), map[string]any{}, &inv7)
	if inv7.Model != 65 || !inv7.Ready {
		t.Fatalf("nfc-e draft: %+v", inv7)
	}
	if st, _ := admin.raw("GET", fmt.Sprintf("/invoices/%d/receipt", inv7.ID), nil); st != http.StatusConflict {
		t.Fatalf("draft has no receipt: %d", st)
	}
	fake.mu.Lock()
	fake.authorize = []string{"fail", "fail"}
	fake.mu.Unlock()
	transmit(inv7.ID)
	for i := 0; i < 100; i++ {
		admin.expect(http.StatusOK, "GET", fmt.Sprintf("/invoices/%d", inv7.ID), nil, &mid)
		if mid.LastError != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/invoices/%d/contingency", inv7.ID), map[string]any{"reason": "Sem resposta da SEFAZ no balcao"}, &cont)
	if cont.EmissionType != 9 || (*cont.AccessKey)[34] != '9' {
		t.Fatalf("offline: %+v", cont)
	}
	var rc struct {
		Offline   bool    `json:"offline"`
		Protocol  *string `json:"protocol"`
		QRCode    string  `json:"qrCode"`
		Total     string  `json:"total"`
		Copies    int     `json:"copies"`
		AccessKey string  `json:"accessKey"`
		Consumer  *struct {
			Document string `json:"document"`
		} `json:"consumer"`
		Items []struct {
			Description string `json:"description"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/invoices/%d/receipt", inv7.ID), nil, &rc)
	if !rc.Offline || rc.Protocol != nil || !strings.Contains(rc.QRCode, "|2|2|") || rc.Total != "30,00" || rc.Copies != 2 ||
		rc.Consumer == nil || rc.Consumer.Document != "529.982.247-25" || len(rc.Items) != 1 || len(rc.AccessKey) != 54 {
		t.Fatalf("receipt: %+v", rc)
	}
	// A SEFAZ ainda fora: continua na fila, o cupom continua valendo.
	if err := env.queueFiscal(t, inv7.ID); err != nil {
		t.Fatal(err)
	}
	if err := env.queueFiscal(t, inv7.ID); err != nil {
		t.Fatal(err)
	}
	if inv7 = wait(inv7.ID); inv7.Status != "authorized" || inv7.EmissionType != 9 {
		t.Fatalf("offline authorized: %+v", inv7)
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/invoices/%d/receipt", inv7.ID), nil, &rc)
	if rc.Offline != true || rc.Protocol == nil {
		t.Fatalf("receipt after authorization: %+v", rc)
	}
	msg = env.mailer.waitFor(t, "maria@cliente.test", "NFC-e nº")
	if len(msg.Attachments) != 1 || !strings.Contains(msg.Text, "fazenda.rj.gov.br") {
		t.Fatalf("nfc-e email: %+v", msg)
	}

	// --- 8. Guarda dos XML: exportação e nada se apaga ------------------------------------
	today := time.Now().Format(time.DateOnly)
	stz, zipped := admin.raw("GET", "/fiscal/xml-export?from="+today+"&to="+today, nil)
	if stz != http.StatusOK || !strings.HasPrefix(zipped, "PK") {
		t.Fatalf("export: %d", stz)
	}
	zr, err := zip.NewReader(strings.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[strings.SplitN(f.Name, "/", 2)[0]] = true
	}
	if !names["nfe"] || !names["nfce"] || !names["eventos"] || !names["inutilizacoes"] || len(zr.File) < 8 {
		t.Fatalf("zip: %v (%d files)", names, len(zr.File))
	}
	if st, _ := admin.raw("GET", "/fiscal/xml-export?from=2000-01-01&to=2000-01-31", nil); st != http.StatusNotFound {
		t.Fatalf("empty period: %d", st)
	}
	if _, err := env.pool.Exec(t.Context(), "DELETE FROM invoices WHERE id = $1", inv5.ID); err == nil ||
		!strings.Contains(err.Error(), "must be kept") {
		t.Fatalf("authorized invoice deleted: %v", err)
	}
	if _, err := env.pool.Exec(t.Context(), "DELETE FROM invoice_events"); err == nil {
		t.Fatal("events deleted")
	}
}
