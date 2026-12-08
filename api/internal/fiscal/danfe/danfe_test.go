package danfe

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/certificate"
	"github.com/RicoGama/ceasa-fruit/api/internal/certificate/certtest"
	"github.com/RicoGama/ceasa-fruit/api/internal/fiscal/nfe"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

var issued = time.Date(2026, 12, 1, 13, 30, 0, 0, time.FixedZone("", -3*3600))

func document(model, items int) *nfe.Document {
	d := &nfe.Document{
		Model: model, Series: 1, Number: 1234, Code: "00012345", IssuedAt: issued, Environment: nfe.Homologation,
		OperationNature: "Venda de mercadoria", Presence: 1, Software: "CEASA Fruit 1.0", Freight: 3,
		Emitter: nfe.Emitter{
			CNPJ: "11222333000181", Name: "IRMÃOS FAISÃO COMÉRCIO DE FRUTAS LTDA", TradeName: "Irmãos Faisão", IE: "12345678", CRT: 3,
			UFCode: 33, Address: nfe.Address{Street: "Av. Brasil", Number: "19001", Complement: "Pavilhão 21 - Box 5", District: "Irajá",
				CityCode: 3304557, CityName: "Rio de Janeiro", UF: "RJ", CEP: "21530001", Phone: "2133334444"},
		},
		AdditionalInfo: "Venda nº 77.",
	}
	var total money.Money
	for i := 0; i < items; i++ {
		desc := fmt.Sprintf("Tomate Italiano Extra AA caixa %d", i+1)
		if i%7 == 3 {
			desc = "Banana Prata climatizada de primeira qualidade, caixa de madeira com 20 kg, procedência Vale do Ribeira"
		}
		price := money.MustParse("45.50")
		d.Items = append(d.Items, nfe.Item{
			Code: fmt.Sprint(100 + i), Description: desc, NCM: "07020000", CFOP: "5102", Unit: "CX",
			Quantity: quantity.MustParse("2"), UnitPrice: price, Gross: price.MulInt(2), Origin: 0,
			ICMS: nfe.Tax{CST: "40"}, PIS: nfe.Tax{CST: "06"}, COFINS: nfe.Tax{CST: "06"},
		})
		total = total.Add(price.MulInt(2))
	}
	if model == nfe.ModelNFe {
		d.Recipient = &nfe.Recipient{Document: "11444777000161", Name: "11.444.777/0001-61", IndIE: 1, IE: "87654321",
			Email:   "compras@mercadinho.com.br",
			Address: &nfe.Address{Street: "Rua A", Number: "10", District: "Centro", CityCode: 3304904, CityName: "São Gonçalo", UF: "RJ", CEP: "24400000"}}
		half := money.FromCents(total.Cents() / 2)
		d.Bill = &nfe.Bill{Number: "77", Original: total, Net: total, Duplicates: []nfe.Duplicate{
			{Number: "001", Due: issued.AddDate(0, 0, 7), Amount: half},
			{Number: "002", Due: issued.AddDate(0, 0, 14), Amount: total.Sub(half)},
		}}
		d.Payments = []nfe.Payment{{Deferred: true, Kind: "15", Amount: total}}
	} else {
		d.Payments = []nfe.Payment{{Kind: "01", Amount: total}}
		d.CSC = &nfe.CSC{ID: "1", Token: "ABCDEF12-3456-7890-ABCD-EF1234567890"}
		d.QRCodeURL, d.ConsultURL = "https://consultadfe.fazenda.rj.gov.br/consultaNFCe/QRCode", "www.fazenda.rj.gov.br/nfce/consulta"
	}
	return d
}

func signed(t *testing.T, d *nfe.Document, authorized bool) []byte {
	t.Helper()
	pfx, pass := certtest.PFX(certtest.Options{})
	p, err := certificate.Parse(pfx, pass, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	s, err := nfe.Sign(d, p.Key, p.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	if !authorized {
		return s.XML
	}
	prot := `<protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><verAplic>SVRS</verAplic><chNFe>` + s.Key +
		`</chNFe><dhRecbto>2026-12-01T13:30:05-03:00</dhRecbto><nProt>333260000012345</nProt><digVal>x</digVal>` +
		`<cStat>100</cStat><xMotivo>Autorizado o uso da NF-e</xMotivo></infProt></protNFe>`
	return []byte(nfe.NFeProc(s.XML, prot))
}

func TestParse(t *testing.T) {
	raw := signed(t, document(nfe.ModelNFe, 3), true)
	n, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if n.Model != 55 || n.Number != 1234 || len(n.Key) != 44 || n.Protocol != "333260000012345" || n.AuthorizedAt == nil ||
		len(n.Items) != 3 || n.Items[0].CST != "40" || n.Totals.Total != "273.00" || n.Recipient == nil ||
		n.Recipient.Document != "11444777000161" || n.Bill == nil || len(n.Bill.Duplicates) != 2 || n.Environment != 2 {
		t.Fatalf("%+v", n)
	}
	// NFC-e offline, sem protocolo: o QR Code vem do infNFeSupl.
	d := document(nfe.ModelNFCe, 2)
	d.EmissionType, d.ContingencyAt, d.ContingencyReason = nfe.EmissionOffline, issued, "SEFAZ sem resposta no balcão"
	n, err = Parse(signed(t, d, false))
	if err != nil {
		t.Fatal(err)
	}
	if n.EmissionType != 9 || n.Protocol != "" || n.ContingencyAt == nil || !strings.Contains(n.QRCode, "?p="+n.Key+"|2|2|01|") ||
		n.ConsultURL == "" || n.Recipient != nil {
		t.Fatalf("%+v", n)
	}
	if _, err := Parse([]byte("<foo/>")); err == nil {
		t.Fatal("not an invoice")
	}
}

func TestFormat(t *testing.T) {
	for in, want := range map[string]string{"1234567.5": "1.234.567,50", "0.00": "0,00", "12": "12,00", "-3.456": "-3,45"} {
		if got := Number(in, 2); got != want {
			t.Errorf("Number(%s) = %s", in, got)
		}
	}
	if Quantity("2.5000") != "2,5" || Quantity("10.0000") != "10" || price("45.5000000000") != "45,50" || price("2.3456") != "2,3456" {
		t.Fatal("quantity/price")
	}
	if Document("11222333000181") != "11.222.333/0001-81" || Document("52998224725") != "529.982.247-25" {
		t.Fatal("document")
	}
}

func TestCode128(t *testing.T) {
	for i, p := range code128 {
		sum := 0
		for _, c := range p {
			sum += int(c - '0')
		}
		if (i < 106 && sum != 11) || (i == 106 && sum != 13) {
			t.Fatalf("symbol %d: %d modules", i, sum)
		}
	}
	s, err := Code128C("12345678")
	if err != nil {
		t.Fatal(err)
	}
	// 105 + 12×1 + 34×2 + 56×3 + 78×4 = 665; 665 mod 103 = 47.
	if fmt.Sprint(s) != "[105 12 34 56 78 47 106]" {
		t.Fatal(s)
	}
	if _, err := Code128C("123"); err == nil {
		t.Fatal("odd")
	}
}

func TestPDF(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		items  int
		opts   Options
		pages  int
		expect []string
	}{
		"short":     {3, Options{}, 1, []string{"DANFE", "FOLHA 1/1", "SEM VALOR FISCAL", "11.444.777/0001-61", "333260000012345", "11.222.333/0001-81"}},
		"long":      {100, Options{}, 3, []string{"FOLHA 1/3", "FOLHA 3/3", "caixa 100"}},
		"copies":    {3, Options{Copies: 2}, 2, []string{"FOLHA 1/1"}},
		"cancelled": {3, Options{Cancelled: true}, 1, nil},
	} {
		t.Run(name, func(t *testing.T) {
			n, err := Parse(signed(t, document(nfe.ModelNFe, c.items), true))
			if err != nil {
				t.Fatal(err)
			}
			pdf, err := PDF(n, c.opts)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(pdf, []byte("%PDF")) {
				t.Fatal("not a PDF")
			}
			file := filepath.Join(dir, name+".pdf")
			if err := os.WriteFile(file, pdf, 0o600); err != nil {
				t.Fatal(err)
			}
			if keep := os.Getenv("DANFE_KEEP"); keep != "" {
				_ = os.WriteFile(filepath.Join(keep, name+".pdf"), pdf, 0o600)
			}
			if _, err := exec.LookPath("pdftotext"); err != nil {
				t.Skip("pdftotext not installed")
			}
			out, err := exec.Command("pdftotext", "-layout", file, "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			text := string(out)
			if got := strings.Count(text, "\f"); got != c.pages {
				t.Fatalf("pages: %d", got)
			}
			for _, e := range c.expect {
				if !strings.Contains(text, e) {
					t.Errorf("missing %q", e)
				}
			}
		})
	}
	n, _ := Parse(signed(t, document(nfe.ModelNFCe, 1), false))
	if _, err := PDF(n, Options{}); err == nil {
		t.Fatal("NFC-e has no A4 DANFE")
	}
}
