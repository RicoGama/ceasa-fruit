package nfe

import (
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// Modelos.
const (
	ModelNFe  = 55
	ModelNFCe = 65
)

// Ambientes (tpAmb).
const (
	Production   = 1
	Homologation = 2
)

// Textos que a SEFAZ exige em homologação.
const (
	homologationName = "NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL"
	homologationItem = "NOTA FISCAL EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL"
)

// Document: tudo o que entra no XML de uma nota.
type Document struct {
	Model           int
	Series          int
	Number          int
	Code            string // cNF (8 dígitos)
	IssuedAt        time.Time
	Environment     int // Production ou Homologation
	OperationNature string
	Interstate      bool // idDest: 1 = no estado, 2 = outro estado
	FinalConsumer   bool // indFinal
	Presence        int  // indPres: 1 presencial, 2 internet, 3 teleatendimento, 4 entrega (NFC-e), 9 outros
	Software        string

	// Contingência (tpEmis): 1 normal, 6 SVC-AN (NF-e), 9 offline (NFC-e).
	// Fora do normal, ContingencyAt e ContingencyReason vão em dhCont e xJust.
	EmissionType      int
	ContingencyAt     time.Time
	ContingencyReason string

	Emitter   Emitter
	Recipient *Recipient // vazio: NFC-e sem identificar o consumidor
	Items     []Item

	Freight  int // modFrete: 0 emitente, 1 destinatário, 3 próprio do remetente, 9 sem frete
	Bill     *Bill
	Payments []Payment

	AdditionalInfo string
	Tech           *TechResponsible

	// NFC-e: o QR Code.
	CSC        *CSC
	QRCodeURL  string
	ConsultURL string
}

// Emitter: a empresa.
type Emitter struct {
	CNPJ      string
	Name      string
	TradeName string
	Address   Address
	IE        string
	CRT       int // 1 Simples, 2 Simples com excesso, 3 regime normal, 4 MEI
	UFCode    int // código IBGE da UF
}

// Address: endereço (do emitente ou do destinatário).
type Address struct {
	Street     string
	Number     string
	Complement string
	District   string
	CityCode   int
	CityName   string
	UF         string
	CEP        string
	Phone      string
}

// Recipient: o destinatário.
type Recipient struct {
	Document string // CPF (11) ou CNPJ (14)
	Name     string
	Address  *Address
	IndIE    int // 1 contribuinte, 2 isento, 9 não contribuinte
	IE       string
	Email    string
}

// Item: um produto da nota.
type Item struct {
	Code        string
	Description string
	NCM         string
	CEST        string
	CFOP        string
	Unit        string
	Quantity    quantity.Quantity
	UnitPrice   money.Money
	Gross       money.Money // vProd
	Discount    money.Money
	Freight     money.Money // vFrete: a parte do frete da entrega neste item
	Origin      int
	ICMS        Tax // CST (2 dígitos) ou CSOSN (3)
	PIS         Tax
	COFINS      Tax
}

// Tax: um imposto do item.
type Tax struct {
	CST   string
	Base  money.Money
	Rate  money.Percent
	Value money.Money
}

// Bill: fatura e duplicatas (venda a prazo).
type Bill struct {
	Number     string
	Original   money.Money
	Discount   money.Money
	Net        money.Money
	Duplicates []Duplicate
}

// Duplicate: uma parcela.
type Duplicate struct {
	Number string // "001"
	Due    time.Time
	Amount money.Money
}

// Payment: uma forma de pagamento (detPag).
type Payment struct {
	Deferred bool   // indPag: 0 à vista, 1 a prazo
	Kind     string // tPag: 01 dinheiro, 02 cheque, 03 crédito, 04 débito, 05 crédito loja, 15 boleto, 17/20 PIX, 90 sem pagamento, 99 outros
	Desc     string // xPag (obrigatório com 99)
	Amount   money.Money
}

// TechResponsible: quem fez o sistema (exigido por algumas UFs).
type TechResponsible struct {
	CNPJ    string
	Contact string
	Email   string
	Phone   string
}

// CSC: código de segurança do contribuinte (QR Code da NFC-e).
type CSC struct {
	ID    string
	Token string
}

// Totals: os totais da nota, somados dos itens.
type Totals struct {
	Products, Discount, Freight, Total money.Money
	ICMSBase, ICMS, PIS, COFINS        money.Money
}

// Totals soma os itens.
func (d *Document) Totals() Totals {
	var t Totals
	for _, it := range d.Items {
		t.Products = t.Products.Add(it.Gross)
		t.Discount = t.Discount.Add(it.Discount)
		t.Freight = t.Freight.Add(it.Freight)
		t.ICMSBase = t.ICMSBase.Add(it.ICMS.Base)
		t.ICMS = t.ICMS.Add(it.ICMS.Value)
		t.PIS = t.PIS.Add(it.PIS.Value)
		t.COFINS = t.COFINS.Add(it.COFINS.Value)
	}
	t.Total = t.Products.Sub(t.Discount).Add(t.Freight)
	return t
}

// Key: a chave de acesso do documento.
func (d *Document) Key() AccessKey {
	return AccessKey{
		UF: d.Emitter.UFCode, Issued: d.IssuedAt, CNPJ: d.Emitter.CNPJ, Model: d.Model, Series: d.Series,
		Number: d.Number, EmissionType: d.emissionType(), Code: d.Code,
	}
}

// Emissões em contingência.
const (
	EmissionNormal  = 1
	EmissionSVCAN   = 6
	EmissionOffline = 9
)

func (d *Document) emissionType() int {
	if d.EmissionType == 0 {
		return EmissionNormal
	}
	return d.EmissionType
}
