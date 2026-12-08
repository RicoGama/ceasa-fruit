// Package danfe imprime a nota a partir do XML: o DANFE da NF-e (PDF A4,
// retrato) e os dados do cupom da NFC-e (a tela monta o cupom de 80 mm).
//
// Tudo sai do XML assinado (e do protocolo, quando há): o que se imprime é
// exatamente o que a SEFAZ autorizou, não o que está no banco hoje.
package danfe

import (
	"encoding/xml"
	"errors"
	"strings"
	"time"
)

// Note: a nota lida do XML (NFe ou nfeProc). Os valores ficam como vieram
// (texto com ponto decimal); quem imprime formata.
type Note struct {
	Key               string
	Model             int
	Series            int
	Number            int
	IssuedAt          time.Time
	ExitAt            *time.Time
	Nature            string
	EmissionType      int // 1 normal, 6 SVC-AN, 9 offline
	Environment       int // 1 produção, 2 homologação
	ContingencyAt     *time.Time
	ContingencyReason string

	Emitter   Party
	Recipient *Party

	Items    []Item
	Totals   Totals
	Freight  int // modFrete
	Bill     *Bill
	Payments []Payment
	Change   string // vTroco

	AdditionalInfo string
	FiscoInfo      string

	// NFC-e.
	QRCode     string
	ConsultURL string

	// Protocolo de autorização (vazio na NFC-e offline ainda não enviada).
	Protocol     string
	AuthorizedAt *time.Time
}

// Party: emitente ou destinatário.
type Party struct {
	Document                                                   string // CNPJ ou CPF
	Name                                                       string
	TradeName                                                  string
	IE                                                         string
	Email                                                      string
	Street, Number, Complement, District, City, UF, CEP, Phone string
}

// Item: um produto.
type Item struct {
	Code, Description, NCM, CFOP, Unit   string
	Quantity, UnitPrice, Total, Discount string
	Origin, CST                          string // CST ou CSOSN
	ICMSBase, ICMSRate, ICMSValue        string
}

// Totals: o ICMSTot.
type Totals struct {
	ICMSBase, ICMS, STBase, ST, Products, Freight, Insurance, Discount string
	Import, IPI, PIS, COFINS, Other, Total, Taxes                      string
}

// Bill: fatura e duplicatas.
type Bill struct {
	Number, Original, Discount, Net string
	Duplicates                      []Duplicate
}

// Duplicate: uma parcela.
type Duplicate struct {
	Number string
	Due    time.Time
	Amount string
}

// Payment: uma forma de pagamento.
type Payment struct {
	Kind   string // tPag
	Desc   string // xPag
	Amount string
}

// ---------------------------------------------------------------------------
// Leitura
// ---------------------------------------------------------------------------

type xAddress struct {
	Street     string `xml:"xLgr"`
	Number     string `xml:"nro"`
	Complement string `xml:"xCpl"`
	District   string `xml:"xBairro"`
	City       string `xml:"xMun"`
	UF         string `xml:"UF"`
	CEP        string `xml:"CEP"`
	Phone      string `xml:"fone"`
}

type xNFe struct {
	Inf struct {
		ID  string `xml:"Id,attr"`
		Ide struct {
			Model  int    `xml:"mod"`
			Series int    `xml:"serie"`
			Number int    `xml:"nNF"`
			Issued string `xml:"dhEmi"`
			Exit   string `xml:"dhSaiEnt"`
			Nature string `xml:"natOp"`
			TpEmis int    `xml:"tpEmis"`
			TpAmb  int    `xml:"tpAmb"`
			DhCont string `xml:"dhCont"`
			XJust  string `xml:"xJust"`
		} `xml:"ide"`
		Emit struct {
			CNPJ    string   `xml:"CNPJ"`
			Name    string   `xml:"xNome"`
			Fant    string   `xml:"xFant"`
			Address xAddress `xml:"enderEmit"`
			IE      string   `xml:"IE"`
		} `xml:"emit"`
		Dest *struct {
			CNPJ    string   `xml:"CNPJ"`
			CPF     string   `xml:"CPF"`
			Name    string   `xml:"xNome"`
			Address xAddress `xml:"enderDest"`
			IE      string   `xml:"IE"`
			Email   string   `xml:"email"`
		} `xml:"dest"`
		Det []struct {
			Prod struct {
				Code      string `xml:"cProd"`
				Desc      string `xml:"xProd"`
				NCM       string `xml:"NCM"`
				CFOP      string `xml:"CFOP"`
				Unit      string `xml:"uCom"`
				Qty       string `xml:"qCom"`
				UnitPrice string `xml:"vUnCom"`
				Total     string `xml:"vProd"`
				Discount  string `xml:"vDesc"`
			} `xml:"prod"`
			ICMS struct {
				Group struct {
					Orig  string `xml:"orig"`
					CST   string `xml:"CST"`
					CSOSN string `xml:"CSOSN"`
					VBC   string `xml:"vBC"`
					PICMS string `xml:"pICMS"`
					VICMS string `xml:"vICMS"`
				} `xml:",any"`
			} `xml:"imposto>ICMS"`
		} `xml:"det"`
		Tot struct {
			VBC      string `xml:"vBC"`
			VICMS    string `xml:"vICMS"`
			VBCST    string `xml:"vBCST"`
			VST      string `xml:"vST"`
			VProd    string `xml:"vProd"`
			VFrete   string `xml:"vFrete"`
			VSeg     string `xml:"vSeg"`
			VDesc    string `xml:"vDesc"`
			VII      string `xml:"vII"`
			VIPI     string `xml:"vIPI"`
			VPIS     string `xml:"vPIS"`
			VCOFINS  string `xml:"vCOFINS"`
			VOutro   string `xml:"vOutro"`
			VNF      string `xml:"vNF"`
			VTotTrib string `xml:"vTotTrib"`
		} `xml:"total>ICMSTot"`
		ModFrete int `xml:"transp>modFrete"`
		Cobr     *struct {
			Fat struct {
				Number   string `xml:"nFat"`
				Original string `xml:"vOrig"`
				Discount string `xml:"vDesc"`
				Net      string `xml:"vLiq"`
			} `xml:"fat"`
			Dup []struct {
				Number string `xml:"nDup"`
				Due    string `xml:"dVenc"`
				Amount string `xml:"vDup"`
			} `xml:"dup"`
		} `xml:"cobr"`
		Pag struct {
			Det []struct {
				Kind   string `xml:"tPag"`
				Desc   string `xml:"xPag"`
				Amount string `xml:"vPag"`
			} `xml:"detPag"`
			Change string `xml:"vTroco"`
		} `xml:"pag"`
		InfCpl     string `xml:"infAdic>infCpl"`
		InfAdFisco string `xml:"infAdic>infAdFisco"`
	} `xml:"infNFe"`
	Supl struct {
		QRCode   string `xml:"qrCode"`
		URLChave string `xml:"urlChave"`
	} `xml:"infNFeSupl"`
}

type xProc struct {
	NFe  xNFe `xml:"NFe"`
	Prot struct {
		Number string `xml:"infProt>nProt"`
		At     string `xml:"infProt>dhRecbto"`
		Code   int    `xml:"infProt>cStat"`
	} `xml:"protNFe"`
}

// ErrNotInvoice: o XML não é uma NF-e.
var ErrNotInvoice = errors.New("danfe: not an NF-e XML")

// Parse lê uma <NFe> assinada ou um <nfeProc> (a nota com o protocolo).
func Parse(raw []byte) (*Note, error) {
	var x xNFe
	var proc xProc
	if strings.Contains(string(raw[:min(len(raw), 200)]), "<nfeProc") {
		if err := xml.Unmarshal(raw, &proc); err != nil {
			return nil, err
		}
		x = proc.NFe
	} else if err := xml.Unmarshal(raw, &x); err != nil {
		return nil, err
	}
	inf := x.Inf
	if !strings.HasPrefix(inf.ID, "NFe") || len(inf.ID) != 47 {
		return nil, ErrNotInvoice
	}
	n := &Note{
		Key: inf.ID[3:], Model: inf.Ide.Model, Series: inf.Ide.Series, Number: inf.Ide.Number, Nature: inf.Ide.Nature,
		EmissionType: inf.Ide.TpEmis, Environment: inf.Ide.TpAmb, ContingencyReason: inf.Ide.XJust,
		Freight: inf.ModFrete, Change: inf.Pag.Change, AdditionalInfo: inf.InfCpl, FiscoInfo: inf.InfAdFisco,
		QRCode: strings.TrimSpace(x.Supl.QRCode), ConsultURL: strings.TrimSpace(x.Supl.URLChave),
	}
	var err error
	if n.IssuedAt, err = time.Parse(time.RFC3339, inf.Ide.Issued); err != nil {
		return nil, err
	}
	n.ExitAt = parseTime(inf.Ide.Exit)
	n.ContingencyAt = parseTime(inf.Ide.DhCont)
	e := inf.Emit
	n.Emitter = party(e.CNPJ, e.Name, e.IE, e.Address)
	n.Emitter.TradeName = e.Fant
	if d := inf.Dest; d != nil {
		doc := d.CNPJ
		if doc == "" {
			doc = d.CPF
		}
		p := party(doc, d.Name, d.IE, d.Address)
		p.Email = d.Email
		n.Recipient = &p
	}
	for _, d := range inf.Det {
		g := d.ICMS.Group
		cst := g.CST
		if cst == "" {
			cst = g.CSOSN
		}
		n.Items = append(n.Items, Item{
			Code: d.Prod.Code, Description: d.Prod.Desc, NCM: d.Prod.NCM, CFOP: d.Prod.CFOP, Unit: d.Prod.Unit,
			Quantity: d.Prod.Qty, UnitPrice: d.Prod.UnitPrice, Total: d.Prod.Total, Discount: d.Prod.Discount,
			Origin: g.Orig, CST: cst, ICMSBase: g.VBC, ICMSRate: g.PICMS, ICMSValue: g.VICMS,
		})
	}
	t := inf.Tot
	n.Totals = Totals{ICMSBase: t.VBC, ICMS: t.VICMS, STBase: t.VBCST, ST: t.VST, Products: t.VProd, Freight: t.VFrete,
		Insurance: t.VSeg, Discount: t.VDesc, Import: t.VII, IPI: t.VIPI, PIS: t.VPIS, COFINS: t.VCOFINS, Other: t.VOutro,
		Total: t.VNF, Taxes: t.VTotTrib}
	if c := inf.Cobr; c != nil {
		b := &Bill{Number: c.Fat.Number, Original: c.Fat.Original, Discount: c.Fat.Discount, Net: c.Fat.Net}
		for _, d := range c.Dup {
			due, _ := time.Parse(time.DateOnly, d.Due)
			b.Duplicates = append(b.Duplicates, Duplicate{Number: d.Number, Due: due, Amount: d.Amount})
		}
		n.Bill = b
	}
	for _, p := range inf.Pag.Det {
		n.Payments = append(n.Payments, Payment{Kind: p.Kind, Desc: p.Desc, Amount: p.Amount})
	}
	if proc.Prot.Number != "" {
		n.Protocol = proc.Prot.Number
		n.AuthorizedAt = parseTime(proc.Prot.At)
	}
	return n, nil
}

func party(doc, name, ie string, a xAddress) Party {
	return Party{Document: doc, Name: name, IE: ie, Street: a.Street, Number: a.Number, Complement: a.Complement,
		District: a.District, City: a.City, UF: a.UF, CEP: a.CEP, Phone: a.Phone}
}

func parseTime(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	return &t
}

// ---------------------------------------------------------------------------
// Formatação (pt-BR)
// ---------------------------------------------------------------------------

// Number formata "1234.5" como "1.234,50" (decimals casas, cortando as que
// sobram).
func Number(s string, decimals int) string {
	if s == "" {
		s = "0"
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	intPart, frac, _ := strings.Cut(s, ".")
	for len(frac) < decimals {
		frac += "0"
	}
	if len(frac) > decimals {
		frac = frac[:decimals]
	}
	intPart = strings.TrimLeft(intPart, "0")
	if intPart == "" {
		intPart = "0"
	}
	var b strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	out := b.String()
	if decimals > 0 {
		out += "," + frac
	}
	if neg {
		out = "-" + out
	}
	return out
}

// Quantity: até 4 casas, sem os zeros do fim ("2,5", "10").
func Quantity(s string) string {
	out := Number(s, 4)
	if strings.Contains(out, ",") {
		out = strings.TrimRight(strings.TrimRight(out, "0"), ",")
	}
	return out
}

// Document formata CNPJ (00.000.000/0000-00) ou CPF (000.000.000-00).
func Document(d string) string {
	switch len(d) {
	case 14:
		return d[:2] + "." + d[2:5] + "." + d[5:8] + "/" + d[8:12] + "-" + d[12:]
	case 11:
		return d[:3] + "." + d[3:6] + "." + d[6:9] + "-" + d[9:]
	}
	return d
}

// KeyGroups: a chave em grupos de 4 dígitos.
func KeyGroups(key string) string {
	var parts []string
	for i := 0; i < len(key); i += 4 {
		parts = append(parts, key[i:min(i+4, len(key))])
	}
	return strings.Join(parts, " ")
}

// CEP formata 00000-000.
func CEP(c string) string {
	if len(c) == 8 {
		return c[:5] + "-" + c[5:]
	}
	return c
}

// PaymentName: o nome da forma de pagamento (tPag).
func PaymentName(kind, desc string) string {
	switch kind {
	case "01":
		return "Dinheiro"
	case "02":
		return "Cheque"
	case "03":
		return "Cartão de crédito"
	case "04":
		return "Cartão de débito"
	case "05":
		return "Crédito loja"
	case "10":
		return "Vale alimentação"
	case "11":
		return "Vale refeição"
	case "15":
		return "Boleto bancário"
	case "16":
		return "Depósito bancário"
	case "17", "20":
		return "PIX"
	case "90":
		return "Sem pagamento"
	}
	if desc != "" {
		return desc
	}
	return "Outros"
}

// local: a hora no fuso do Brasil (a nota vem com o fuso de quem emitiu).
var local = func() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("BRT", -3*3600)
}()
