package nfe

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// c14nSame confere que o XML já sai na forma canônica (o resumo da
// assinatura depende disso), como o teste da nota.
func c14nSame(t *testing.T, xml []byte) {
	t.Helper()
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	file := filepath.Join(t.TempDir(), "msg.xml")
	if err := os.WriteFile(file, xml, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("xmllint", "--c14n", file).Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != string(xml) {
		t.Fatalf("not canonical:\n%s\n%s", xml, out)
	}
}

func TestSignEvents(t *testing.T) {
	p := signer(t)
	key := strings.Repeat("3", 44)
	at := time.Date(2026, 12, 8, 10, 30, 0, 0, time.UTC)
	cancel, err := SignEvent(Event{Type: EventCancel, UFCode: 33, Environment: Homologation, CNPJ: "11.222.333/0001-81",
		Key: key, Seq: 1, At: at, Protocol: "333260000000001", Text: "Venda cancelada pelo cliente"}, 1, p.Key, p.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	if cancel.ID != "ID110111"+key+"01" {
		t.Fatalf("id: %s", cancel.ID)
	}
	if _, err := VerifyElement(cancel.Envelope, "infEvento"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	s := string(cancel.Envelope)
	for _, want := range []string{"<cOrgao>33</cOrgao>", "<CNPJ>11222333000181</CNPJ>", "<dhEvento>2026-12-08T07:30:00-03:00</dhEvento>",
		"<descEvento>Cancelamento</descEvento><nProt>333260000000001</nProt>"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s in %s", want, s)
		}
	}
	c14nSame(t, cancel.Envelope)

	cce, err := SignEvent(Event{Type: EventCorrection, UFCode: 33, Environment: Homologation, CNPJ: "11222333000181",
		Key: key, Seq: 2, At: at, Text: "Endereço de entrega: Rua A, 10"}, 2, p.Key, p.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cce.Envelope), "<xCorrecao>Endereço de entrega: Rua A, 10</xCorrecao><xCondUso>A Carta de Correcao") ||
		cce.ID != "ID110110"+key+"02" {
		t.Fatalf("cce: %s", cce.Envelope)
	}
	if _, err := VerifyElement(cce.Envelope, "infEvento"); err != nil {
		t.Fatal(err)
	}
	for name, e := range map[string]Event{
		"texto curto":        {Type: EventCancel, Key: key, Seq: 1, Protocol: "1", Text: "curto"},
		"sem protocolo":      {Type: EventCancel, Key: key, Seq: 1, Text: "Justificativa grande o bastante"},
		"sequencia invalida": {Type: EventCorrection, Key: key, Seq: 21, Text: "Correção grande o bastante"},
	} {
		if _, err := SignEvent(e, 1, p.Key, p.Certificate); err == nil {
			t.Fatalf("%s: expected error", name)
		}
	}
	proc := EventProc(cancel.Evento, `<retEvento versao="1.00"><infEvento><cStat>135</cStat></infEvento></retEvento>`)
	if !strings.HasPrefix(proc, `<procEventoNFe xmlns="http://www.portalfiscal.inf.br/nfe" versao="1.00"><evento versao="1.00"><infEvento Id=`) {
		t.Fatalf("proc: %s", proc)
	}
}

func TestSignInutilization(t *testing.T) {
	p := signer(t)
	in, err := SignInutilization(Inutilization{UFCode: 33, Environment: Homologation, CNPJ: "11222333000181", Model: ModelNFe,
		Series: 1, First: 15, Last: 17, Year: 2026, Reason: "Numeros pulados por falha no sistema"}, p.Key, p.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	if in.ID != "ID33261122233300018155001000000015000000017" {
		t.Fatalf("id: %s", in.ID)
	}
	if _, err := VerifyElement(in.Envelope, "infInut"); err != nil {
		t.Fatal(err)
	}
	c14nSame(t, in.Envelope)
	proc := InutilizationProc(string(in.Envelope), `<retInutNFe versao="4.00"><infInut><cStat>102</cStat></infInut></retInutNFe>`)
	if strings.Count(proc, `xmlns="http://www.portalfiscal.inf.br/nfe"`) != 1 {
		t.Fatalf("proc: %s", proc)
	}
	if _, err := SignInutilization(Inutilization{Model: ModelNFe, First: 5, Last: 4, Reason: "Numeros pulados por falha"}, p.Key, p.Certificate); err == nil {
		t.Fatal("expected range error")
	}
}

func TestRequests(t *testing.T) {
	for _, x := range [][]byte{StatusRequest(Homologation, 33), ConsultRequest(Homologation, strings.Repeat("3", 44)),
		AuthorizeRequest(7, []byte(`<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="x" versao="4.00"></infNFe></NFe>`)),
		ReceiptRequest(Homologation, "331000000000001")} {
		c14nSame(t, x)
	}
	proc := NFeProc([]byte(`<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe></infNFe></NFe>`), `<protNFe versao="4.00"></protNFe>`)
	if proc != `<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe></infNFe></NFe><protNFe versao="4.00"></protNFe></nfeProc>` {
		t.Fatalf("nfeProc: %s", proc)
	}
}
