package fiscal

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/certificate"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/document"
	"github.com/RicoGama/ceasa-fruit/api/internal/fiscal/nfe"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/secrets"
)

// Software: o que vai em verProc.
const Software = "CEASA Fruit 1.0"

// Erros de montar o XML (viram 409 com a explicação).
var (
	errNotDraft    = errors.New("only a draft invoice can be prepared")
	errHasIssues   = errors.New("the invoice has pending issues")
	errSaleChanged = errors.New("the sale changed after the draft: redo the draft")
	errNoIBGEState = errors.New("the company city has no state code")
	errUnsupported = errors.New("the invoice has a tax situation not supported yet")
)

// assemble monta o documento da NF-e/NFC-e a partir do rascunho, da venda e
// do cadastro da empresa. number e code são o número e o código numérico
// (cNF) que a nota vai usar.
func assemble(ctx context.Context, tx postgres.Tx, box *secrets.Box, inv db.GetInvoiceRow, number int32, code string, at time.Time) (*nfe.Document, error) {
	if inv.Status != "draft" {
		return nil, errNotDraft
	}
	var issues []Issue
	if err := json.Unmarshal(inv.Issues, &issues); err != nil {
		return nil, err
	}
	for _, i := range issues {
		if i.Severity == Error {
			return nil, errHasIssues
		}
	}
	settings, err := tx.GetFiscalSettings(ctx)
	if err != nil {
		return nil, err
	}
	company, err := tx.GetInvoiceCompany(ctx)
	if err != nil {
		return nil, err
	}
	if company.StateIbge == nil {
		return nil, errNoIBGEState
	}
	sale, err := tx.GetInvoiceSale(ctx, inv.SaleID)
	if err != nil {
		return nil, err
	}
	if sale.Total != inv.Total {
		return nil, errSaleChanged
	}

	env := nfe.Homologation
	if inv.Environment == "production" {
		env = nfe.Production
	}
	crt := 3
	if deref(company.TaxRegime) == "simples" {
		crt = 1
	}
	d := &nfe.Document{
		Model: int(inv.Model), Series: int(inv.Series), Number: int(number), Code: code, IssuedAt: at, Environment: env,
		OperationNature: inv.OperationNature, Interstate: inv.Destination == "interstate", Software: Software,
		Emitter: nfe.Emitter{
			CNPJ: document.Normalize(deref(company.Document)), Name: company.Name, TradeName: deref(company.TradeName),
			IE: onlyDigits(deref(company.StateRegistration)), CRT: crt, UFCode: int(*company.StateIbge),
			Address: nfe.Address{
				Street: deref(company.Street), Number: deref(company.Number), Complement: deref(company.Complement),
				District: deref(company.District), CityCode: int(derefInt(company.CityID)), CityName: deref(company.CityName),
				UF: deref(company.StateCode), CEP: onlyDigits(deref(company.PostalCode)), Phone: deref(company.Phone),
			},
		},
	}

	// Presença do comprador e frete.
	switch sale.Channel {
	case "counter":
		d.Presence = 1
	case "website":
		d.Presence = 2
	case "salesperson":
		d.Presence = 5 // presencial, fora do estabelecimento
	default:
		d.Presence = 3 // telefone, WhatsApp
	}
	d.Freight = 9
	if sale.DeliveryMode == "delivery" {
		d.Freight = 3 // transporte próprio, por conta de quem vende
		if inv.TotalFreight.IsPositive() {
			d.Freight = 0 // frete cobrado na nota: por conta do remetente (CIF)
		}
		if d.Model == nfe.ModelNFCe {
			d.Presence = 4 // entrega em domicílio
		}
	}

	// Destinatário.
	var rec *InvoiceRecipient
	if err := json.Unmarshal(inv.Recipient, &rec); err != nil {
		return nil, err
	}
	d.FinalConsumer = d.Model == nfe.ModelNFCe
	if rec != nil {
		r := &nfe.Recipient{Document: document.Normalize(deref(rec.Document)), Name: rec.Name, Email: deref(rec.Email), IndIE: 9}
		if d.Model == nfe.ModelNFe {
			switch rec.TaxpayerType {
			case "taxpayer":
				r.IndIE, r.IE = 1, onlyDigits(deref(rec.StateRegistration))
			case "exempt":
				r.IndIE = 2
			}
			d.FinalConsumer = rec.TaxpayerType != "taxpayer"
		}
		a := rec.Address
		if a.Street != nil && a.Number != nil && a.District != nil && a.CityID != nil {
			r.Address = &nfe.Address{
				Street: *a.Street, Number: *a.Number, Complement: deref(a.Complement), District: *a.District,
				CityCode: int(*a.CityID), CityName: deref(a.CityName), UF: deref(a.State), CEP: onlyDigits(deref(a.PostalCode)),
			}
		}
		if r.Document != "" {
			d.Recipient = r
		}
	}

	// Itens.
	items, err := tx.ListInvoiceItems(ctx, inv.ID)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		icms, pis, cofins := deref(it.IcmsCst), deref(it.PisCst), deref(it.CofinsCst)
		if !nfe.SupportedICMS(icms) || !nfe.SupportedPISCOFINS(pis) || !nfe.SupportedPISCOFINS(cofins) {
			return nil, errUnsupported
		}
		d.Items = append(d.Items, nfe.Item{
			Code: strconv.FormatInt(it.ProductID, 10), Description: it.Description, NCM: deref(it.Ncm), CEST: deref(it.Cest),
			CFOP: deref(it.Cfop), Unit: it.Unit, Quantity: it.Quantity, UnitPrice: it.UnitPrice, Gross: it.Gross,
			Discount: it.Discount, Freight: it.Freight, Origin: int(it.Origin),
			ICMS:   nfe.Tax{CST: icms, Base: it.IcmsBase, Rate: it.IcmsRate, Value: it.IcmsValue},
			PIS:    nfe.Tax{CST: pis, Base: it.Total.Add(it.Freight), Rate: it.PisRate, Value: it.PisValue},
			COFINS: nfe.Tax{CST: cofins, Base: it.Total.Add(it.Freight), Rate: it.CofinsRate, Value: it.CofinsValue},
		})
	}

	// Pagamento e duplicatas.
	inst, err := tx.ListInvoiceInstallments(ctx, sale.ID)
	if err != nil {
		return nil, err
	}
	soldOn := sale.SoldAt.In(brazil).Format(time.DateOnly)
	var sum money.Money
	var dups []nfe.Duplicate
	for _, i := range inst {
		deferred := i.DueDate.Format(time.DateOnly) > soldOn
		d.Payments = append(d.Payments, nfe.Payment{Deferred: deferred, Kind: paymentKind(i.Method), Amount: i.Amount})
		sum = sum.Add(i.Amount)
		if deferred {
			dups = append(dups, nfe.Duplicate{Number: fmt.Sprintf("%03d", len(dups)+1), Due: i.DueDate, Amount: i.Amount})
		}
	}
	if len(inst) == 0 && inv.Total.IsZero() {
		d.Payments = []nfe.Payment{{Kind: "90"}}
	} else if sum != inv.Total {
		return nil, errSaleChanged
	}
	if len(dups) > 0 {
		var net money.Money
		for _, x := range dups {
			net = net.Add(x.Amount)
		}
		d.Bill = &nfe.Bill{Number: strconv.FormatInt(sale.Number, 10), Original: net, Net: net, Duplicates: dups}
	}

	// Informações complementares, responsável técnico, CSC.
	info := fmt.Sprintf("Venda nº %d.", sale.Number)
	if s := deref(settings.AdditionalInfo); s != "" {
		info = s + " " + info
	}
	d.AdditionalInfo = info
	if settings.TechCnpj != nil {
		d.Tech = &nfe.TechResponsible{CNPJ: *settings.TechCnpj, Contact: deref(settings.TechContact), Email: deref(settings.TechEmail), Phone: deref(settings.TechPhone)}
	}
	if d.Model == nfe.ModelNFCe {
		if box == nil {
			return nil, secrets.ErrNotConfigured
		}
		token, err := box.Open(settings.NfceCsc, "nfce-csc")
		if err != nil {
			return nil, certificate.ErrOtherKey
		}
		d.CSC = &nfe.CSC{ID: deref(settings.NfceCscID), Token: string(token)}
		d.QRCodeURL, d.ConsultURL = settings.NfceQrcodeUrl, settings.NfceConsultUrl
	}
	return d, nil
}

// paymentKind: a forma de pagamento da parcela no código da SEFAZ (tPag).
func paymentKind(method string) string {
	switch method {
	case "cash":
		return "01"
	case "check":
		return "02"
	case "card":
		return "03" // cartão de crédito (a venda não separa crédito de débito)
	case "credit":
		return "05" // crédito loja (fiado)
	case "boleto":
		return "15"
	case "pix":
		return "20" // PIX estático (sem integração com a maquininha)
	}
	return "99"
}

// numericCode: o cNF, 8 dígitos aleatórios diferentes do número da nota.
func numericCode(number int32) (string, error) {
	for {
		n, err := rand.Int(rand.Reader, big.NewInt(100_000_000))
		if err != nil {
			return "", err
		}
		code := fmt.Sprintf("%08d", n.Int64())
		if n.Int64() != int64(number) {
			return code, nil
		}
	}
}

var brazil = func() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("BRT", -3*3600)
}()

// onlyDigits tira a máscara (IE, CEP).
func onlyDigits(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			b = append(b, s[i])
		}
	}
	return string(b)
}

func derefInt(p *int32) int32 {
	if p == nil {
		return 0
	}
	return *p
}

// ---------------------------------------------------------------------------
// XML de conferência
// ---------------------------------------------------------------------------

type xmlOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	Body               []byte
}

// preview monta e assina a nota com o próximo número, sem reservar o número
// nem transmitir. Serve para o contador conferir e para validar o XML no
// validador público da SEFAZ antes do credenciamento.
func (h *handler) preview(ctx context.Context, in *invoiceIDInput) (*xmlOutput, error) {
	var signed *nfe.Signed
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		inv, err := tx.GetInvoice(ctx, in.ID)
		if err != nil {
			return mapError(err)
		}
		number, err := tx.GetNextInvoiceNumber(ctx, db.GetNextInvoiceNumberParams{Environment: inv.Environment, Model: inv.Model, Series: inv.Series})
		if err != nil {
			return err
		}
		code, err := numericCode(number)
		if err != nil {
			return err
		}
		d, err := assemble(ctx, tx, h.box, inv, number, code, time.Now())
		if err != nil {
			return xmlError(err)
		}
		cert, err := certificate.Load(ctx, tx, h.box, time.Now())
		if err != nil {
			return xmlError(err)
		}
		signed, err = nfe.Sign(d, cert.Key, cert.Certificate)
		if err != nil {
			return xmlError(err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &xmlOutput{
		ContentType:        "application/xml",
		ContentDisposition: fmt.Sprintf(`attachment; filename="conferencia-%s.xml"`, signed.Key),
		Body:               append([]byte(`<?xml version="1.0" encoding="UTF-8"?>`), signed.XML...),
	}, nil
}

// xmlError traduz os erros de montar e assinar em respostas da API.
func xmlError(err error) error {
	switch {
	case errors.Is(err, errNotDraft), errors.Is(err, errHasIssues), errors.Is(err, errSaleChanged),
		errors.Is(err, errNoIBGEState), errors.Is(err, errUnsupported):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, certificate.ErrNoCertificate):
		return huma.Error409Conflict("no digital certificate configured")
	case errors.Is(err, certificate.ErrExpired):
		return huma.Error409Conflict("the digital certificate expired")
	case errors.Is(err, certificate.ErrOtherKey):
		return huma.Error409Conflict(certificate.ErrOtherKey.Error())
	case errors.Is(err, secrets.ErrNotConfigured):
		return huma.Error503ServiceUnavailable("secrets key not configured")
	}
	return err
}

func registerXML(api huma.API, h *handler, tags []string) {
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "preview-invoice-xml", Method: http.MethodGet, Path: "/invoices/{id}/xml-preview",
		Summary:     "Signed XML of a draft, for checking",
		Description: "Builds and signs the invoice with the next number, without taking the number or sending it to SEFAZ.",
		Tags:        tags,
		Responses: map[string]*huma.Response{"200": {Description: "NF-e XML", Content: map[string]*huma.MediaType{
			"application/xml": {Schema: &huma.Schema{Type: "string"}},
		}}},
	}, auth.InvoicesEdit), h.preview)
}
