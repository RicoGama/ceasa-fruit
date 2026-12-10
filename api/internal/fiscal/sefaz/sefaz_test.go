package sefaz

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/certificate"
	"github.com/RicoGama/ceasa-fruit/api/internal/certificate/certtest"
)

// fake: uma SEFAZ de mentira com TLS que exige o certificado do cliente.
func fake(t *testing.T, handler func(action, body string) (int, string)) (*Client, *[]string) {
	t.Helper()
	var calls []string
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "no client certificate", http.StatusForbidden)
			return
		}
		b, _ := io.ReadAll(r.Body)
		ct := r.Header.Get("Content-Type")
		action := ct[strings.Index(ct, `action="`)+8 : len(ct)-1]
		calls = append(calls, r.URL.Path+" "+action)
		code, out := handler(action, string(b))
		w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, out)
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	srv.StartTLS()
	t.Cleanup(srv.Close)

	pfx, pass := certtest.PFX(certtest.Options{})
	p, err := certificate.Parse(pfx, pass, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	cli := NewHTTPClient(tls.Certificate{Certificate: [][]byte{p.Certificate.Raw}, PrivateKey: p.Key, Leaf: p.Certificate}, roots, 5*time.Second)
	return &Client{HTTP: cli, BaseURL: srv.URL + "/ws"}, &calls
}

func envelope(ns, inner string) string {
	return `<?xml version="1.0" encoding="utf-8"?><soap:Envelope xmlns:soap="http://www.w3.org/2003/05/soap-envelope"><soap:Body>` +
		`<nfeResultMsg xmlns="http://www.portalfiscal.inf.br/nfe/wsdl/` + ns + `">` + inner + `</nfeResultMsg></soap:Body></soap:Envelope>`
}

const prot = `<protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><verAplic>RS2026</verAplic><chNFe>33261211222333000181550010000000151000000150</chNFe>` +
	`<dhRecbto>2026-12-08T10:30:05-03:00</dhRecbto><nProt>333260000000123</nProt><digVal>abc=</digVal><cStat>100</cStat><xMotivo>Autorizado o uso da NF-e</xMotivo></infProt></protNFe>`

func TestAuthorize(t *testing.T) {
	c, calls := fake(t, func(action, body string) (int, string) {
		if !strings.Contains(body, `<nfeDadosMsg xmlns="http://www.portalfiscal.inf.br/nfe/wsdl/NFeAutorizacao4"><enviNFe`) {
			return 500, "bad body"
		}
		return 200, envelope("NFeAutorizacao4", `<retEnviNFe versao="4.00" xmlns="http://www.portalfiscal.inf.br/nfe"><tpAmb>2</tpAmb><cStat>104</cStat><xMotivo>Lote processado</xMotivo>`+prot+`</retEnviNFe>`)
	})
	r, err := c.Authorize(context.Background(), 33, 55, 2, []byte(`<enviNFe/>`))
	if err != nil {
		t.Fatal(err)
	}
	p := r.Protocol
	if r.Lot.Code != 104 || p == nil || !p.Authorized() || p.Number != "333260000000123" || p.Key[:2] != "33" ||
		!strings.HasPrefix(p.Raw, `<protNFe versao="4.00"><infProt>`) || p.At.IsZero() {
		t.Fatalf("result: %+v %+v", r, p)
	}
	if (*calls)[0] != "/ws/NfeAutorizacao/NFeAutorizacao4.asmx http://www.portalfiscal.inf.br/nfe/wsdl/NFeAutorizacao4/nfeAutorizacaoLote" {
		t.Fatalf("call: %v", *calls)
	}
}

func TestRejectedAndPending(t *testing.T) {
	rej := strings.Replace(strings.Replace(prot, "<cStat>100</cStat>", "<cStat>539</cStat>", 1), "Autorizado o uso da NF-e", "Duplicidade de NF-e com diferenca na Chave de Acesso", 1)
	rej = strings.Replace(rej, "<nProt>333260000000123</nProt>", "", 1)
	c, _ := fake(t, func(action, body string) (int, string) {
		if strings.Contains(action, "RetAutorizacao") {
			// com prefixo no envelope também
			return 200, `<s:Envelope xmlns:s="x"><s:Body><ns2:nfeResultMsg xmlns:ns2="y"><retConsReciNFe versao="4.00"><cStat>104</cStat><xMotivo>Lote processado</xMotivo>` + rej + `</retConsReciNFe></ns2:nfeResultMsg></s:Body></s:Envelope>`
		}
		return 200, envelope("NFeAutorizacao4", `<retEnviNFe versao="4.00"><cStat>103</cStat><xMotivo>Lote recebido com sucesso</xMotivo><infRec><nRec>331000000000077</nRec><tMed>1</tMed></infRec></retEnviNFe>`)
	})
	r, err := c.Authorize(context.Background(), 33, 65, 2, []byte(`<enviNFe/>`))
	if err != nil || !r.Pending() || r.Receipt != "331000000000077" || r.Protocol != nil {
		t.Fatalf("pending: %+v %v", r, err)
	}
	r, err = c.Receipt(context.Background(), 33, 65, 2, []byte(`<consReciNFe/>`))
	if err != nil || r.Protocol == nil || r.Protocol.Authorized() || r.Protocol.Code != 539 || r.Protocol.Number != "" {
		t.Fatalf("rejected: %+v %v", r, err)
	}
}

func TestTransportErrors(t *testing.T) {
	c, _ := fake(t, func(string, string) (int, string) { return 503, "Service Unavailable" })
	_, err := c.Status(context.Background(), 33, 55, 2, []byte(`<consStatServ/>`))
	var te *TransportError
	if !errors.As(err, &te) || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("err: %v", err)
	}
	// Sem o certificado do cliente, a SEFAZ nem atende.
	c.HTTP = NewHTTPClient(tls.Certificate{}, c.HTTP.Transport.(*http.Transport).TLSClientConfig.RootCAs, time.Second)
	if _, err := c.Status(context.Background(), 33, 55, 2, []byte(`<consStatServ/>`)); !errors.As(err, &te) {
		t.Fatalf("no cert: %v", err)
	}
}

func TestEventsAndInutilization(t *testing.T) {
	c, _ := fake(t, func(action, body string) (int, string) {
		switch {
		case strings.Contains(action, "RecepcaoEvento"):
			return 200, envelope("NFeRecepcaoEvento4", `<retEnvEvento versao="1.00"><idLote>1</idLote><tpAmb>2</tpAmb><cOrgao>33</cOrgao><cStat>128</cStat><xMotivo>Lote de Evento Processado</xMotivo>`+
				`<retEvento versao="1.00"><infEvento><tpAmb>2</tpAmb><cStat>135</cStat><xMotivo>Evento registrado e vinculado a NF-e</xMotivo><nProt>333260000000999</nProt></infEvento></retEvento></retEnvEvento>`)
		case strings.Contains(action, "Inutilizacao"):
			return 200, envelope("NFeInutilizacao4", `<retInutNFe versao="4.00"><infInut><tpAmb>2</tpAmb><cStat>102</cStat><xMotivo>Inutilizacao de numero homologado</xMotivo><nProt>333260000000555</nProt></infInut></retInutNFe>`)
		case strings.Contains(action, "Consulta"):
			return 200, envelope("NFeConsultaProtocolo4", `<retConsSitNFe versao="4.00"><cStat>100</cStat><xMotivo>Autorizado o uso da NF-e</xMotivo>`+prot+`</retConsSitNFe>`)
		default:
			return 200, envelope("NFeStatusServico4", `<retConsStatServ versao="4.00"><cStat>107</cStat><xMotivo>Servico em Operacao</xMotivo></retConsStatServ>`)
		}
	})
	ctx := context.Background()
	ev, err := c.SendEvent(ctx, 33, 55, 2, []byte(`<envEvento/>`))
	if err != nil || ev.Lot.Code != 128 || !ev.Registered() || ev.Protocol != "333260000000999" || !strings.HasPrefix(ev.Raw, "<retEvento versao") {
		t.Fatalf("event: %+v %v", ev, err)
	}
	in, err := c.SendInutilization(ctx, 33, 55, 2, []byte(`<inutNFe/>`))
	if err != nil || in.Code != 102 || in.Protocol != "333260000000555" || !strings.HasPrefix(in.Raw, "<retInutNFe") {
		t.Fatalf("inut: %+v %v", in, err)
	}
	cs, err := c.Consult(ctx, 33, 55, 2, []byte(`<consSitNFe/>`))
	if err != nil || cs.Code != 100 || cs.Protocol == nil || !cs.Protocol.Authorized() {
		t.Fatalf("consult: %+v %v", cs, err)
	}
	st, err := c.Status(ctx, 33, 55, 2, []byte(`<consStatServ/>`))
	if err != nil || st.Code != 107 {
		t.Fatalf("status: %+v %v", st, err)
	}
}

func TestURLs(t *testing.T) {
	c := &Client{}
	u, err := c.URL(33, 65, 2, Authorize)
	if err != nil || u != "https://nfce-homologacao.svrs.rs.gov.br/ws/NfeAutorizacao/NFeAutorizacao4.asmx" {
		t.Fatalf("%s %v", u, err)
	}
	u, _ = c.URL(33, 55, 1, Event)
	if u != "https://nfe.svrs.rs.gov.br/ws/recepcaoevento/recepcaoevento4.asmx" {
		t.Fatal(u)
	}
	if _, err := c.URL(35, 55, 1, Status); !errors.Is(err, ErrUnknownState) {
		t.Fatalf("SP: %v", err)
	}
	// Contingência da NF-e: SVC-AN (a NFC-e não tem SVC).
	svc := &Client{SVC: true}
	if u, _ := svc.URL(33, 55, 2, Authorize); u != "https://hom.svc.fazenda.gov.br/NFeAutorizacao4/NFeAutorizacao4.asmx" {
		t.Fatal(u)
	}
	if u, _ := svc.URL(33, 65, 2, Authorize); u != "https://nfce-homologacao.svrs.rs.gov.br/ws/NfeAutorizacao/NFeAutorizacao4.asmx" {
		t.Fatal(u)
	}
	if _, err := svc.URL(33, 55, 1, Inutilize); err == nil {
		t.Fatal("SVC has no inutilization")
	}
}

// A consulta traz os eventos registrados: é o que reconcilia um evento cuja
// resposta se perdeu (a SEFAZ responde "duplicidade" no reenvio).
func TestConsultEvents(t *testing.T) {
	proc := func(tp string, seq int, code int, prot string) string {
		return `<procEventoNFe versao="1.00"><evento versao="1.00"><infEvento Id="ID` + tp + `x"><tpEvento>` + tp + `</tpEvento>` +
			`<nSeqEvento>` + strconv.Itoa(seq) + `</nSeqEvento></infEvento></evento><retEvento versao="1.00"><infEvento><cStat>` +
			strconv.Itoa(code) + `</cStat><xMotivo>ok</xMotivo><nProt>` + prot + `</nProt></infEvento></retEvento></procEventoNFe>`
	}
	c, _ := fake(t, func(action, body string) (int, string) {
		return 200, envelope("NFeConsultaProtocolo4", `<retConsSitNFe versao="4.00"><cStat>101</cStat><xMotivo>Cancelamento de NF-e homologado</xMotivo>`+
			proc("110110", 1, 135, "333000000000001")+proc("110111", 1, 135, "333000000000002")+`</retConsSitNFe>`)
	})
	cs, err := c.Consult(context.Background(), 33, 55, 2, []byte(`<consSitNFe/>`))
	if err != nil || cs.Code != 101 || len(cs.Events) != 2 {
		t.Fatalf("consult: %+v %v", cs, err)
	}
	if e := cs.Find("110111", 1); e == nil || e.Protocol != "333000000000002" || !strings.HasPrefix(e.Raw, "<procEventoNFe") {
		t.Fatalf("cancellation: %+v", e)
	}
	if cs.Find("110110", 2) != nil || cs.Find("110110", 1) == nil {
		t.Fatal("correction seq")
	}
	if !Duplicate(573) || !Duplicate(580) || Duplicate(135) || !InutilizationDuplicate(563) {
		t.Fatal("codes")
	}
}
