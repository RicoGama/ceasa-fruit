package nfe

import (
	"bytes"
	"crypto/sha1" //nolint:gosec
	"crypto/x509"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/certificate"
	"github.com/RicoGama/ceasa-fruit/api/internal/certificate/certtest"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

func emitter() Emitter {
	return Emitter{
		CNPJ: "11222333000181", Name: "IRMÃOS FAISÃO FRUTÍCOLA LTDA", TradeName: "Irmãos Faisão", IE: "12345678", CRT: 3, UFCode: 33,
		Address: Address{
			Street: "Av. Brasil", Number: "19001", Complement: "Pavilhão 21 — Box 5", District: "Irajá", CityCode: 3304557,
			CityName: "Rio de Janeiro", UF: "RJ", CEP: "21530001", Phone: "(21) 3333-4444",
		},
	}
}

func item(desc, cst string, rate string, total string) Item {
	q := quantity.MustParse("2")
	price := money.MustParse(total)
	gross := price.MulInt(2)
	it := Item{
		Code: "17", Description: desc, NCM: "07020000", CFOP: "5102", Unit: "CX", Quantity: q,
		UnitPrice: price, Gross: gross, Discount: money.MustParse("1.00"), Origin: 0,
		PIS: Tax{CST: "06"}, COFINS: Tax{CST: "06"},
	}
	net := gross.Sub(it.Discount)
	it.ICMS = Tax{CST: cst}
	if rate != "" {
		r := money.MustParsePercent(rate)
		v, _ := net.Percent(r)
		it.ICMS = Tax{CST: cst, Base: net, Rate: r, Value: v}
	}
	return it
}

func signer(t *testing.T) *certificate.Parsed {
	t.Helper()
	pfx, pass := certtest.PFX(certtest.Options{})
	p, err := certificate.Parse(pfx, pass, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

var issued = time.Date(2026, 12, 1, 13, 30, 0, 0, time.UTC)

// Os casos que a nota monta hoje.
func cases() map[string]*Document {
	nfe := &Document{
		Model: ModelNFe, Series: 1, Number: 1234, Code: "00012345", IssuedAt: issued, Environment: Homologation,
		OperationNature: "Venda de mercadoria", FinalConsumer: false, Presence: 3, Software: "CEASA Fruit 1.0",
		Emitter: emitter(),
		Recipient: &Recipient{
			Document: "11444777000161", Name: "Mercadinho & Cia <Ltda>", IndIE: 1, IE: "87654321", Email: "compras@mercadinho.com.br",
			Address: &Address{Street: "Rua A", Number: "10", District: "Centro", CityCode: 3304904, CityName: "São Gonçalo", UF: "RJ", CEP: "24400000"},
		},
		Items:   []Item{item("Tomate Italiano Extra AA", "40", "", "90.00"), item("Banana Prata", "40", "", "45.50")},
		Freight: 3,
		Bill: &Bill{Number: "77", Original: money.MustParse("269.00"), Net: money.MustParse("269.00"), Duplicates: []Duplicate{
			{Number: "001", Due: issued.AddDate(0, 0, 7), Amount: money.MustParse("134.50")},
			{Number: "002", Due: issued.AddDate(0, 0, 14), Amount: money.MustParse("134.50")},
		}},
		Payments:       []Payment{{Deferred: true, Kind: "15", Amount: money.MustParse("269.00")}},
		AdditionalInfo: "Venda nº 77.\nObrigado pela preferência!",
		Tech:           &TechResponsible{CNPJ: "11222333000181", Contact: "Suporte", Email: "suporte@example.com", Phone: "21999990000"},
	}

	interstate := *nfe
	interstate.Interstate, interstate.FinalConsumer, interstate.Presence = true, false, 9
	interstate.Recipient = &Recipient{
		Document: "11444777000161", Name: "Atacado SP", IndIE: 1, IE: "110042490114",
		Address: &Address{Street: "Rua B", Number: "s/n", District: "Brás", CityCode: 3550308, CityName: "São Paulo", UF: "SP", CEP: "03000000"},
	}
	i1 := item("Morango", "00", "12", "30.00")
	i1.CFOP = "6102"
	i1.PIS = Tax{CST: "01", Base: money.MustParse("59.00"), Rate: money.MustParsePercent("0.65"), Value: money.MustParse("0.38")}
	i1.COFINS = Tax{CST: "01", Base: money.MustParse("59.00"), Rate: money.MustParsePercent("3"), Value: money.MustParse("1.77")}
	interstate.Items = []Item{i1}
	interstate.Bill = nil
	interstate.Payments = []Payment{{Kind: "99", Desc: "Depósito", Amount: money.MustParse("59.00")}}
	interstate.Tech = nil

	// Entrega com frete cobrado (frete por km): vFrete nos itens e no total,
	// modalidade 0 (por conta do remetente).
	freight := *nfe
	freight.Number = 1235
	freight.Items = []Item{item("Tomate Italiano Extra AA", "40", "", "90.00"), item("Banana Prata", "40", "", "45.50")}
	freight.Items[0].Freight = money.MustParse("40.00")
	freight.Items[1].Freight = money.MustParse("23.70")
	freight.Freight = 0
	freight.Bill = &Bill{Number: "78", Original: money.MustParse("332.70"), Net: money.MustParse("332.70"), Duplicates: []Duplicate{
		{Number: "001", Due: issued.AddDate(0, 0, 7), Amount: money.MustParse("332.70")},
	}}
	freight.Payments = []Payment{{Deferred: true, Kind: "15", Amount: money.MustParse("332.70")}}

	nfce := &Document{
		Model: ModelNFCe, Series: 1, Number: 9, Code: "87654321", IssuedAt: issued, Environment: Homologation,
		OperationNature: "Venda de mercadoria", FinalConsumer: true, Presence: 1, Software: "CEASA Fruit 1.0",
		Emitter: emitter(), Items: []Item{item("Laranja Pera", "102", "", "20.00")},
		Freight: 9, Payments: []Payment{{Kind: "01", Amount: money.MustParse("39.00")}},
		CSC:       &CSC{ID: "000001", Token: "ABCDEF12-3456-7890-ABCD-EF1234567890"},
		QRCodeURL: "https://consultadfe.fazenda.rj.gov.br/consultaNFCe/QRCode", ConsultURL: "www.fazenda.rj.gov.br/nfce/consulta",
	}
	nfce.Emitter.CRT = 1

	nfceCPF := *nfce
	nfceCPF.Recipient = &Recipient{Document: "52998224725", Name: "Maria", IndIE: 9}
	nfceCPF.Environment = Production
	nfceCPF.Items = []Item{item("Abacaxi", "900", "", "10.00"), item("Coco", "500", "", "5.00")}
	nfceCPF.Items = nfceCPF.Items[:1]
	nfceCPF.Payments = []Payment{{Kind: "20", Amount: money.MustParse("10.00")}, {Kind: "03", Amount: money.MustParse("9.00")}}

	// Contingência: NF-e na SVC-AN, NFC-e offline.
	nfeSVC := *nfe
	nfeSVC.EmissionType, nfeSVC.ContingencyAt, nfeSVC.ContingencyReason = EmissionSVCAN, issued, "SEFAZ autorizadora fora do ar"
	nfceOffline := *nfce
	nfceOffline.EmissionType, nfceOffline.ContingencyAt, nfceOffline.ContingencyReason = EmissionOffline, issued, "Sem resposta da SEFAZ no balcão"

	return map[string]*Document{
		"nfe-frete": &freight, "nfe": nfe, "nfe-interstate": &interstate, "nfce": nfce, "nfce-cpf": &nfceCPF,
		"nfe-svc": &nfeSVC, "nfce-offline": &nfceOffline}
}

func TestSignAndValidate(t *testing.T) {
	p := signer(t)
	dir := t.TempDir()
	for name, d := range cases() {
		t.Run(name, func(t *testing.T) {
			s, err := Sign(d, p.Key, p.Certificate)
			if err != nil {
				t.Fatal(err)
			}
			cert, err := Verify(s.XML)
			if err != nil {
				t.Fatal(err)
			}
			if !cert.Equal(p.Certificate) {
				t.Fatal("certificate")
			}
			if !strings.Contains(string(s.XML), `Id="NFe`+s.Key+`"`) || len(s.Key) != 44 {
				t.Fatalf("key %s", s.Key)
			}
			file := filepath.Join(dir, name+".xml")
			if err := os.WriteFile(file, s.XML, 0o600); err != nil {
				t.Fatal(err)
			}
			if os.Getenv("NFE_KEEP") != "" {
				_ = os.WriteFile(filepath.Join(os.Getenv("NFE_KEEP"), name+".xml"), s.XML, 0o600)
			}
			xmllint(t, s.XML, file)
		})
	}
}

// xmllint (libxml2) valida contra o XSD oficial e confere que o XML já está
// na forma canônica, que é a base do resumo assinado.
func xmllint(t *testing.T, xml []byte, file string) {
	t.Helper()
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	out, err := exec.Command("xmllint", "--noout", "--schema", "testdata/schemas/nfe_v4.00.xsd", file).CombinedOutput()
	if err != nil {
		t.Fatalf("XSD: %s", out)
	}
	c14n, err := exec.Command("xmllint", "--c14n", file).Output()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(c14n, xml) {
		t.Fatalf("not canonical:\n%s\n%s", c14n, xml)
	}
}

func TestTamperedXMLFails(t *testing.T) {
	p := signer(t)
	s, err := Sign(cases()["nfe"], p.Key, p.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	bad := bytes.Replace(s.XML, []byte("<vNF>269.00</vNF>"), []byte("<vNF>2.00</vNF>"), 1)
	if _, err := Verify(bad); err == nil {
		t.Fatal("changed value passed")
	}
}

func TestHomologationTexts(t *testing.T) {
	p := signer(t)
	s, _ := Sign(cases()["nfe"], p.Key, p.Certificate)
	if !strings.Contains(string(s.XML), "<xNome>"+homologationName+"</xNome>") {
		t.Fatal("NF-e in homologation must use the fixed recipient name")
	}
	s, _ = Sign(cases()["nfce"], p.Key, p.Certificate)
	if !strings.Contains(string(s.XML), "<xProd>"+homologationItem+"</xProd>") {
		t.Fatal("NFC-e in homologation must use the fixed first item")
	}
	// Texto com caracteres fora do Latin-1 e quebras de linha.
	if got := clean("  Pavilhão 21 — Box\n5  “A”  ", 60); got != `Pavilhão 21 - Box 5 "A"` {
		t.Fatalf("clean: %q", got)
	}
}

func TestQRCode(t *testing.T) {
	p := signer(t)
	s, err := Sign(cases()["nfce"], p.Key, p.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(strings.SplitN(s.QRCode, "?p=", 2)[1], "|")
	if len(parts) != 5 || parts[0] != s.Key || parts[1] != "2" || parts[2] != "2" || parts[3] != "1" || len(parts[4]) != 40 {
		t.Fatalf("qr: %s", s.QRCode)
	}
}

func TestContingency(t *testing.T) {
	p := signer(t)
	c := cases()
	s, err := Sign(c["nfce-offline"], p.Key, p.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	if s.Key[34] != '9' || !strings.Contains(string(s.XML), "<tpEmis>9</tpEmis>") ||
		!strings.Contains(string(s.XML), "<xJust>Sem resposta da SEFAZ no balcão</xJust>") {
		t.Fatalf("offline: %s", s.Key)
	}
	// QR Code offline: chave|2|tpAmb|dia|vNF|digVal(hex)|idCSC|hash.
	parts := strings.Split(strings.SplitN(s.QRCode, "?p=", 2)[1], "|")
	digest, _ := between(string(s.XML), "<DigestValue>", "</DigestValue>")
	if len(parts) != 8 || parts[0] != s.Key || parts[3] != "01" || parts[4] != "39.00" || parts[5] != hex.EncodeToString([]byte(digest)) ||
		parts[6] != "1" || len(parts[7]) != 40 {
		t.Fatalf("qr: %s", s.QRCode)
	}
	h := sha1.Sum([]byte(strings.Join(parts[:7], "|") + "ABCDEF12-3456-7890-ABCD-EF1234567890")) //nolint:gosec
	if strings.ToUpper(hex.EncodeToString(h[:])) != parts[7] {
		t.Fatal("qr hash")
	}
	if s, _ := Sign(c["nfe-svc"], p.Key, p.Certificate); s.Key[34] != '6' {
		t.Fatalf("svc: %s", s.Key)
	}
	// Sem justificativa, ou tipo que não é do modelo.
	d := *c["nfce-offline"]
	d.ContingencyReason = "curta"
	if _, err := Sign(&d, p.Key, p.Certificate); err == nil {
		t.Fatal("short reason")
	}
	d = *c["nfe"]
	d.EmissionType, d.ContingencyAt, d.ContingencyReason = EmissionOffline, issued, "SEFAZ autorizadora fora do ar"
	if _, err := Sign(&d, p.Key, p.Certificate); err == nil {
		t.Fatal("NF-e offline")
	}
}

func TestUnsupported(t *testing.T) {
	p := signer(t)
	d := cases()["nfe"]
	d.Items[0].ICMS.CST = "60"
	if _, err := Sign(d, p.Key, p.Certificate); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("CST 60: %v", err)
	}
	d = cases()["nfe"]
	d.Payments[0].Amount = money.MustParse("10.00")
	if _, err := Sign(d, p.Key, p.Certificate); err == nil {
		t.Fatal("payments different from the total")
	}
}

var _ = x509.Certificate{}

// Frete da entrega: nos itens, no total e na modalidade; entra no vNF.
func TestFreightXML(t *testing.T) {
	d := cases()["nfe-frete"]
	x, _, err := buildInfNFe(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<vFrete>40.00</vFrete>", "<vFrete>23.70</vFrete>", "<vFrete>63.70</vFrete>",
		"<vNF>332.70</vNF>", "<modFrete>0</modFrete>"} {
		if !strings.Contains(x, want) {
			t.Errorf("missing %s", want)
		}
	}
	if x, _, _ := buildInfNFe(cases()["nfe"]); !strings.Contains(x, "<vFrete>0.00</vFrete>") || strings.Count(x, "<vFrete>") != 1 {
		t.Error("no freight: only the zero total")
	}
}
