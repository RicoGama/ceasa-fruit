package fiscal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/fiscal/nfe"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
	"github.com/RicoGama/ceasa-fruit/api/internal/secrets"
)

// ---------------------------------------------------------------------------
// Tipos da API
// ---------------------------------------------------------------------------

// FiscalSettings: a configuração da emissão.
type FiscalSettings struct {
	Environment     string  `json:"environment" enum:"homologation,production" doc:"Homologation = test notes, without fiscal value"`
	NfeSeries       int16   `json:"nfeSeries"`
	NfceSeries      int16   `json:"nfceSeries"`
	NfceCscID       *string `json:"nfceCscId" doc:"Id of the NFC-e CSC token (the token itself is never returned)"`
	HasNfceCsc      bool    `json:"hasNfceCsc"`
	OperationNature string  `json:"operationNature"`
	AdditionalInfo  *string `json:"additionalInfo"`
	// Próximo número de cada modelo, no ambiente e na série atuais.
	NfeNextNumber  int32            `json:"nfeNextNumber"`
	NfceNextNumber int32            `json:"nfceNextNumber"`
	Tech           *TechResponsible `json:"techResponsible" doc:"Who made the system (required on the invoice by some states)"`
	NfceQrcodeURL  string           `json:"nfceQrcodeUrl" doc:"NFC-e QR Code address published by the state SEFAZ"`
	NfceConsultURL string           `json:"nfceConsultUrl" doc:"NFC-e consultation address printed on the receipt"`
	// Impressão e e-mail (etapa 5d).
	DanfeCopies      int16 `json:"danfeCopies" doc:"Copies of the A4 DANFE when printing"`
	ReceiptCopies    int16 `json:"receiptCopies" doc:"Copies of the NFC-e receipt (80 mm)"`
	ReceiptAutoPrint bool  `json:"receiptAutoPrint" doc:"Print the receipt by itself when the NFC-e is authorized"`
	EmailInvoices    bool  `json:"emailInvoices" doc:"Email the authorized invoice to the customer (when the customer has an email)"`
	Version          int32 `json:"version"`
}

// TechResponsible: o responsável técnico pelo sistema.
type TechResponsible struct {
	Cnpj    string `json:"cnpj" pattern:"^[0-9]{14}$"`
	Contact string `json:"contact" minLength:"2" maxLength:"60"`
	Email   string `json:"email" format:"email" maxLength:"60"`
	Phone   string `json:"phone" pattern:"^[0-9]{6,14}$"`
}

// TaxRule: a regra de imposto de um grupo para um destino.
type TaxRule struct {
	Destination string        `json:"destination" enum:"internal,interstate"`
	Cfop        string        `json:"cfop" pattern:"^[1-7][0-9]{3}$"`
	IcmsCst     string        `json:"icmsCst" pattern:"^[0-9]{2,3}$" doc:"CST (2 digits) or CSOSN of the Simples (3 digits)"`
	IcmsRate    money.Percent `json:"icmsRate"`
	PisCst      string        `json:"pisCst" pattern:"^[0-9]{2}$"`
	PisRate     money.Percent `json:"pisRate"`
	CofinsCst   string        `json:"cofinsCst" pattern:"^[0-9]{2}$"`
	CofinsRate  money.Percent `json:"cofinsRate"`
	IbsCbsCst   *string       `json:"ibsCbsCst,omitempty" pattern:"^[0-9]{3}$"`
	IbsCbsClass *string       `json:"ibsCbsClass,omitempty" pattern:"^[0-9]{6}$" doc:"cClassTrib"`
}

// TaxGroup: produtos com o mesmo tratamento de imposto.
type TaxGroup struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	ValidatedBy *string    `json:"validatedBy" doc:"Who (the accountant) checked the rules"`
	ValidatedAt *time.Time `json:"validatedAt"`
	Products    int32      `json:"products"`
	Rules       []TaxRule  `json:"rules"`
	Version     int32      `json:"version"`
}

// InvoiceAddress: endereço do destinatário.
type InvoiceAddress struct {
	Street     *string `json:"street"`
	Number     *string `json:"number"`
	Complement *string `json:"complement"`
	District   *string `json:"district"`
	CityID     *int32  `json:"cityId"`
	CityName   *string `json:"cityName"`
	State      *string `json:"state"`
	PostalCode *string `json:"postalCode"`
}

// InvoiceRecipient: o destinatário como estava na hora.
type InvoiceRecipient struct {
	PartyID           int64          `json:"partyId"`
	Name              string         `json:"name"`
	Document          *string        `json:"document"`
	StateRegistration *string        `json:"stateRegistration"`
	TaxpayerType      string         `json:"taxpayerType" enum:"taxpayer,exempt,non_taxpayer"`
	Email             *string        `json:"email"`
	Address           InvoiceAddress `json:"address"`
}

// InvoiceItem: um item da nota com os impostos.
type InvoiceItem struct {
	Position    int16             `json:"position"`
	ProductID   int64             `json:"productId"`
	Description string            `json:"description"`
	Ncm         *string           `json:"ncm"`
	Cest        *string           `json:"cest"`
	Cfop        *string           `json:"cfop"`
	Origin      int16             `json:"origin"`
	Unit        string            `json:"unit"`
	Quantity    quantity.Quantity `json:"quantity"`
	UnitPrice   money.Money       `json:"unitPrice"`
	Gross       money.Money       `json:"gross"`
	Discount    money.Money       `json:"discount"`
	Total       money.Money       `json:"total"`
	IcmsCst     *string           `json:"icmsCst"`
	IcmsBase    money.Money       `json:"icmsBase"`
	IcmsRate    money.Percent     `json:"icmsRate"`
	IcmsValue   money.Money       `json:"icmsValue"`
	PisCst      *string           `json:"pisCst"`
	PisValue    money.Money       `json:"pisValue"`
	CofinsCst   *string           `json:"cofinsCst"`
	CofinsValue money.Money       `json:"cofinsValue"`
	IbsCbsCst   *string           `json:"ibsCbsCst"`
	IbsCbsClass *string           `json:"ibsCbsClass"`
}

// Invoice: a nota fiscal.
type Invoice struct {
	ID                int64             `json:"id"`
	SaleID            int64             `json:"saleId"`
	SaleNumber        int64             `json:"saleNumber"`
	Model             int16             `json:"model" enum:"55,65" doc:"55 = NF-e, 65 = NFC-e"`
	Environment       string            `json:"environment" enum:"homologation,production"`
	Series            int16             `json:"series"`
	Number            *int32            `json:"number" doc:"Given on transmission"`
	Status            string            `json:"status" enum:"draft,processing,authorized,rejected,denied,cancelled,inutilized"`
	StatusReason      *string           `json:"statusReason" doc:"SEFAZ answer (rejection reason, authorization message) or the cancellation reason"`
	Protocol          *string           `json:"protocol" doc:"Authorization protocol"`
	IssuedAt          *time.Time        `json:"issuedAt"`
	AuthorizedAt      *time.Time        `json:"authorizedAt"`
	LastError         *string           `json:"lastError" doc:"While processing: the last temporary failure (SEFAZ down...); the queue keeps trying"`
	EmissionType      int16             `json:"emissionType" enum:"1,6,9" doc:"1 normal, 6 contingency SVC-AN (NF-e), 9 offline contingency (NFC-e)"`
	ContingencyAt     *time.Time        `json:"contingencyAt"`
	ContingencyReason *string           `json:"contingencyReason"`
	EmailedTo         *string           `json:"emailedTo" doc:"Last email sent with the invoice"`
	EmailedAt         *time.Time        `json:"emailedAt"`
	Events            []InvoiceEvent    `json:"events" doc:"Cancellation and correction letters"`
	Destination       string            `json:"destination" enum:"internal,interstate"`
	OperationNature   string            `json:"operationNature"`
	Recipient         *InvoiceRecipient `json:"recipient" doc:"Empty = consumer without registration (NFC-e)"`
	TotalProducts     money.Money       `json:"totalProducts"`
	TotalDiscount     money.Money       `json:"totalDiscount"`
	TotalFreight      money.Money       `json:"totalFreight" doc:"Delivery freight (apportioned in the items)"`
	Total             money.Money       `json:"total"`
	IcmsBase          money.Money       `json:"icmsBase"`
	IcmsValue         money.Money       `json:"icmsValue"`
	PisValue          money.Money       `json:"pisValue"`
	CofinsValue       money.Money       `json:"cofinsValue"`
	Issues            []Issue           `json:"issues" doc:"What is missing to transmit (errors block; warnings do not)"`
	Ready             bool              `json:"ready" doc:"No blocking issue"`
	AccessKey         *string           `json:"accessKey"`
	Items             []InvoiceItem     `json:"items"`
	Version           int32             `json:"version"`
	CreatedAt         time.Time         `json:"createdAt"`
}

// InvoiceEvent: cancelamento ou carta de correção registrados na SEFAZ.
type InvoiceEvent struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind" enum:"cancellation,correction"`
	Seq       int16     `json:"seq"`
	Text      string    `json:"text"`
	Protocol  string    `json:"protocol"`
	CreatedBy *string   `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
}

// InvoiceSummary: uma nota na lista.
type InvoiceSummary struct {
	ID          int64       `json:"id"`
	SaleID      int64       `json:"saleId"`
	SaleNumber  int64       `json:"saleNumber"`
	Model       int16       `json:"model" enum:"55,65"`
	Environment string      `json:"environment" enum:"homologation,production"`
	Series      int16       `json:"series"`
	Number      *int32      `json:"number"`
	Status      string      `json:"status" enum:"draft,processing,authorized,rejected,denied,cancelled,inutilized"`
	Recipient   *string     `json:"recipient"`
	Total       money.Money `json:"total"`
	IssueCount  int32       `json:"issueCount"`
	CreatedAt   time.Time   `json:"createdAt"`
}

type settingsOutput struct{ Body FiscalSettings }

type settingsInput struct {
	Body struct {
		Environment     string  `json:"environment" enum:"homologation,production"`
		NfeSeries       int16   `json:"nfeSeries" minimum:"0" maximum:"999"`
		NfceSeries      int16   `json:"nfceSeries" minimum:"0" maximum:"999"`
		OperationNature string  `json:"operationNature" minLength:"3" maxLength:"60"`
		AdditionalInfo  *string `json:"additionalInfo,omitempty" maxLength:"2000"`
		// CSC da NFC-e: informar os dois troca; csc vazio ("") apaga; ausente mantém.
		NfceCscID *string `json:"nfceCscId,omitempty" maxLength:"6"`
		NfceCsc   *string `json:"nfceCsc,omitempty" maxLength:"36"`
		// Próximo número: só para começar de onde o sistema antigo parou.
		NfeNextNumber  *int32           `json:"nfeNextNumber,omitempty" minimum:"1" maximum:"999999999"`
		NfceNextNumber *int32           `json:"nfceNextNumber,omitempty" minimum:"1" maximum:"999999999"`
		Tech           *TechResponsible `json:"techResponsible,omitempty" doc:"Empty = not informed"`
		NfceQrcodeURL  string           `json:"nfceQrcodeUrl,omitempty" maxLength:"200" doc:"Empty = keep"`
		NfceConsultURL string           `json:"nfceConsultUrl,omitempty" maxLength:"200" doc:"Empty = keep"`
		// Impressão e e-mail: ausente mantém.
		DanfeCopies      *int16 `json:"danfeCopies,omitempty" minimum:"1" maximum:"5"`
		ReceiptCopies    *int16 `json:"receiptCopies,omitempty" minimum:"1" maximum:"5"`
		ReceiptAutoPrint *bool  `json:"receiptAutoPrint,omitempty"`
		EmailInvoices    *bool  `json:"emailInvoices,omitempty"`
		Version          int32  `json:"version" minimum:"1"`
	}
}

type groupsOutput struct {
	Body struct {
		Items []TaxGroup `json:"items"`
	}
}

// TaxGroupFields: os campos editáveis de um grupo fiscal (exportado para o
// Huma achatar no corpo da alteração).
type TaxGroupFields struct {
	Name        string    `json:"name" minLength:"2" maxLength:"60"`
	Description *string   `json:"description,omitempty" maxLength:"300"`
	Rules       []TaxRule `json:"rules" maxItems:"2"`
	// Validação do contador: informar o nome marca as regras como conferidas.
	ValidatedBy *string `json:"validatedBy,omitempty" maxLength:"80" doc:"Accountant who checked the rules; empty = not validated"`
}

type createGroupInput struct{ Body TaxGroupFields }

type updateGroupInput struct {
	ID   int64 `path:"id"`
	Body struct {
		TaxGroupFields
		Version int32 `json:"version" minimum:"1"`
	}
}

type groupOutput struct{ Body TaxGroup }

type saleIDInput struct {
	ID int64 `path:"id"`
}

type generateInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Model *int16 `json:"model,omitempty" enum:"55,65" doc:"Empty = chosen by the sale (NFC-e for a consumer at the counter)"`
	}
}

type invoiceOutput struct{ Body Invoice }

type invoiceIDInput struct {
	ID int64 `path:"id"`
}

type invoicesInput struct {
	Status string `query:"status" enum:"draft,processing,authorized,rejected,denied,cancelled,inutilized"`
	Limit  int32  `query:"limit" minimum:"1" maximum:"200" default:"100"`
}

type invoicesOutput struct {
	Body struct {
		Items []InvoiceSummary `json:"items"`
	}
}

type activeOutput struct {
	Body struct {
		Invoice *Invoice `json:"invoice" doc:"The sale's draft or authorized invoice (empty = none yet)"`
	}
}

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

type handler struct {
	db    postgres.DB
	box   *secrets.Box
	svc   *Service
	queue Enqueuer // nil = sem fila (transmitir responde 503)
}

// Register: configuração e regras exigem fiscal.edit para mudar; a nota,
// invoices.view para ver e invoices.edit para gerar. Os grupos fiscais todos
// veem (o cadastro de produto escolhe um).
func Register(api huma.API, svc *Service, queue Enqueuer) {
	h := &handler{db: svc.DB, box: svc.Box, svc: svc, queue: queue}
	tags := []string{"Fiscal"}

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-fiscal-settings", Method: http.MethodGet, Path: "/fiscal/settings",
		Summary: "Invoice issuing settings", Tags: tags,
	}, auth.InvoicesView, auth.FiscalEdit), h.settings)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-fiscal-settings", Method: http.MethodPut, Path: "/fiscal/settings",
		Summary: "Change the invoice issuing settings", Tags: tags,
	}, auth.FiscalEdit), h.updateSettings)
	huma.Register(api, huma.Operation{
		OperationID: "list-tax-groups", Method: http.MethodGet, Path: "/fiscal/tax-groups",
		Summary: "Tax groups with their rules", Tags: tags,
	}, h.groups)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-tax-group", Method: http.MethodPost, Path: "/fiscal/tax-groups",
		Summary: "Create a tax group", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.FiscalEdit), h.createGroup)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-tax-group", Method: http.MethodPut, Path: "/fiscal/tax-groups/{id}",
		Summary:     "Change a tax group and its rules",
		Description: "Changing the rules without informing validatedBy clears the accountant's validation.",
		Tags:        tags,
	}, auth.FiscalEdit), h.updateGroup)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-sale-invoice", Method: http.MethodGet, Path: "/sales/{id}/invoice",
		Summary: "The sale's invoice (draft or authorized)", Tags: tags,
	}, auth.InvoicesView), h.saleInvoice)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "generate-sale-invoice", Method: http.MethodPost, Path: "/sales/{id}/invoice",
		Summary:     "Generate (or redo) the invoice draft of a sale",
		Description: "Computes taxes from the tax rules and lists what is missing to transmit. Nothing is sent to SEFAZ yet.",
		Tags:        tags,
	}, auth.InvoicesEdit), h.generate)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-invoices", Method: http.MethodGet, Path: "/invoices",
		Summary: "Invoices, newest first", Tags: tags,
	}, auth.InvoicesView), h.invoices)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-invoice", Method: http.MethodGet, Path: "/invoices/{id}",
		Summary: "An invoice with items and taxes", Tags: tags,
	}, auth.InvoicesView), h.invoice)
	registerXML(api, h, tags)
	registerSefaz(api, h, tags)
	registerOutput(api, h, tags)
}

func (h *handler) settings(ctx context.Context, _ *struct{}) (*settingsOutput, error) {
	var out FiscalSettings
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = loadSettings(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &settingsOutput{Body: out}, nil
}

var digitsOnly = regexp.MustCompile(`^[0-9]{1,6}$`)

func (h *handler) updateSettings(ctx context.Context, in *settingsInput) (*settingsOutput, error) {
	b := in.Body
	var out FiscalSettings
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.UpdateFiscalSettings(ctx, db.UpdateFiscalSettingsParams{
			Environment: b.Environment, NfeSeries: b.NfeSeries, NfceSeries: b.NfceSeries,
			OperationNature: strings.TrimSpace(b.OperationNature), AdditionalInfo: trim(b.AdditionalInfo), Version: b.Version,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return postgres.StaleError()
		}
		if b.NfceCsc != nil {
			csc := strings.TrimSpace(*b.NfceCsc)
			if csc == "" {
				if err := tx.SetNfceCsc(ctx, db.SetNfceCscParams{}); err != nil {
					return err
				}
			} else {
				if b.NfceCscID == nil || !digitsOnly.MatchString(strings.TrimSpace(*b.NfceCscID)) {
					return fieldError("body.nfceCscId", "inform the CSC id (up to 6 digits)", b.NfceCscID)
				}
				if h.box == nil {
					return huma.Error503ServiceUnavailable("secrets key not configured")
				}
				id := strings.TrimSpace(*b.NfceCscID)
				if err := tx.SetNfceCsc(ctx, db.SetNfceCscParams{NfceCscID: &id, NfceCsc: h.box.Seal([]byte(csc), "nfce-csc")}); err != nil {
					return err
				}
			}
		}
		var tech db.UpdateFiscalExtrasParams
		if t := b.Tech; t != nil {
			contact, email := strings.TrimSpace(t.Contact), strings.TrimSpace(t.Email)
			tech = db.UpdateFiscalExtrasParams{TechCnpj: &t.Cnpj, TechContact: &contact, TechEmail: &email, TechPhone: &t.Phone}
		}
		tech.NfceQrcodeUrl, tech.NfceConsultUrl = trim(&b.NfceQrcodeURL), trim(&b.NfceConsultURL)
		if u := tech.NfceQrcodeUrl; u != nil && !strings.HasPrefix(*u, "http://") && !strings.HasPrefix(*u, "https://") {
			return fieldError("body.nfceQrcodeUrl", "the address must start with http:// or https://", *u)
		}
		if err := tx.UpdateFiscalExtras(ctx, tech); err != nil {
			return err
		}
		if err := tx.UpdateFiscalOutput(ctx, db.UpdateFiscalOutputParams{DanfeCopies: b.DanfeCopies, ReceiptCopies: b.ReceiptCopies,
			ReceiptAutoPrint: b.ReceiptAutoPrint, EmailInvoices: b.EmailInvoices}); err != nil {
			return err
		}
		// Próximos números: nunca para trás do que já foi usado.
		for _, n := range []struct {
			model  int16
			next   *int32
			field  string
			series int16
		}{{ModelNFe, b.NfeNextNumber, "body.nfeNextNumber", b.NfeSeries}, {ModelNFCe, b.NfceNextNumber, "body.nfceNextNumber", b.NfceSeries}} {
			if n.next == nil {
				continue
			}
			last, err := tx.LastInvoiceNumber(ctx, db.LastInvoiceNumberParams{Environment: b.Environment, Model: n.model, Series: n.series})
			if err != nil {
				return err
			}
			if *n.next <= last {
				return fieldError(n.field, fmt.Sprintf("number %d was already used", last), *n.next)
			}
			if err := tx.SetNextInvoiceNumber(ctx, db.SetNextInvoiceNumberParams{
				Environment: b.Environment, Model: n.model, Series: n.series, NextNumber: *n.next,
			}); err != nil {
				return err
			}
		}
		var err2 error
		out, err2 = loadSettings(ctx, tx)
		return err2
	})
	if err != nil {
		return nil, err
	}
	return &settingsOutput{Body: out}, nil
}

func (h *handler) groups(ctx context.Context, _ *struct{}) (*groupsOutput, error) {
	out := &groupsOutput{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out.Body.Items, err = loadGroups(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) createGroup(ctx context.Context, in *createGroupInput) (*groupOutput, error) {
	f := in.Body
	var out TaxGroup
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		id, err := tx.CreateTaxGroup(ctx, db.CreateTaxGroupParams{Name: strings.TrimSpace(f.Name), Description: trim(f.Description)})
		if err != nil {
			return err
		}
		if err := saveGroup(ctx, tx, id, f, 1); err != nil {
			return err
		}
		out, err = loadGroup(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &groupOutput{Body: out}, nil
}

func (h *handler) updateGroup(ctx context.Context, in *updateGroupInput) (*groupOutput, error) {
	var out TaxGroup
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if _, err := tx.GetTaxGroup(ctx, in.ID); err != nil {
			return err
		}
		if err := saveGroup(ctx, tx, in.ID, in.Body.TaxGroupFields, in.Body.Version); err != nil {
			return err
		}
		var err error
		out, err = loadGroup(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &groupOutput{Body: out}, nil
}

// saveGroup grava nome, descrição, regras e a validação do contador.
func saveGroup(ctx context.Context, tx postgres.Tx, id int64, f TaxGroupFields, version int32) error {
	seen := map[string]bool{}
	for i, r := range f.Rules {
		if seen[r.Destination] {
			return fieldError(fmt.Sprintf("body.rules[%d].destination", i), "only one rule per destination", r.Destination)
		}
		seen[r.Destination] = true
		// CFOP dentro do estado começa com 5; para fora, com 6.
		if (r.Destination == "internal" && r.Cfop[0] != '5') || (r.Destination == "interstate" && r.Cfop[0] != '6') {
			return fieldError(fmt.Sprintf("body.rules[%d].cfop", i), "CFOP must start with 5 inside the state and 6 for other states", r.Cfop)
		}
		for _, p := range []money.Percent{r.IcmsRate, r.PisRate, r.CofinsRate} {
			if !p.Between(0, money.PercentFromInt(100)) {
				return fieldError(fmt.Sprintf("body.rules[%d]", i), "rates must be between 0 and 100", p)
			}
		}
	}
	var by *string
	var at *time.Time
	if v := trim(f.ValidatedBy); v != nil {
		now := time.Now()
		by, at = v, &now
	}
	n, err := tx.UpdateTaxGroup(ctx, db.UpdateTaxGroupParams{
		ID: id, Version: version, Name: strings.TrimSpace(f.Name), Description: trim(f.Description), ValidatedBy: by, ValidatedAt: at,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return postgres.StaleError()
	}
	if err := tx.DeleteTaxRules(ctx, id); err != nil {
		return err
	}
	for _, r := range f.Rules {
		if err := tx.CreateTaxRule(ctx, db.CreateTaxRuleParams{
			TaxGroupID: id, Destination: r.Destination, Cfop: r.Cfop, IcmsCst: r.IcmsCst, IcmsRate: r.IcmsRate,
			PisCst: r.PisCst, PisRate: r.PisRate, CofinsCst: r.CofinsCst, CofinsRate: r.CofinsRate,
			IbsCbsCst: trim(r.IbsCbsCst), IbsCbsClass: trim(r.IbsCbsClass),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (h *handler) saleInvoice(ctx context.Context, in *saleIDInput) (*activeOutput, error) {
	out := &activeOutput{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		inv, err := tx.GetActiveInvoiceBySale(ctx, in.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		i, err := loadInvoice(ctx, tx, inv.ID)
		out.Body.Invoice = &i
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) invoice(ctx context.Context, in *invoiceIDInput) (*invoiceOutput, error) {
	var out Invoice
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = loadInvoice(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &invoiceOutput{Body: out}, nil
}

func (h *handler) invoices(ctx context.Context, in *invoicesInput) (*invoicesOutput, error) {
	var status *string
	if in.Status != "" {
		status = &in.Status
	}
	out := &invoicesOutput{}
	out.Body.Items = []InvoiceSummary{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListInvoices(ctx, db.ListInvoicesParams{Status: status, MaxRows: in.Limit})
		for _, r := range rows {
			s := InvoiceSummary{
				ID: r.ID, SaleID: r.SaleID, SaleNumber: r.SaleNumber, Model: r.Model, Environment: r.Environment, Series: r.Series,
				Number: r.Number, Status: r.Status, Total: r.Total, IssueCount: r.IssueCount, CreatedAt: r.CreatedAt,
			}
			var rec *InvoiceRecipient
			if json.Unmarshal(r.Recipient, &rec) == nil && rec != nil {
				s.Recipient = &rec.Name
			}
			out.Body.Items = append(out.Body.Items, s)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Gerar a nota a partir da venda
// ---------------------------------------------------------------------------

func (h *handler) generate(ctx context.Context, in *generateInput) (*invoiceOutput, error) {
	var out Invoice
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		sale, err := tx.LockSaleForInvoice(ctx, in.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return huma.Error404NotFound("sale not found")
		}
		if err != nil {
			return err
		}
		if sale.Status == "cancelled" {
			return huma.Error409Conflict("the sale was cancelled")
		}
		cur, err := tx.GetActiveInvoiceBySale(ctx, sale.ID)
		var carried *db.Invoice // rejeitada (ou rascunho com número): o número passa adiante
		switch {
		case err == nil && cur.Status == "authorized":
			return huma.Error409Conflict("the sale already has an authorized invoice")
		case err == nil && cur.Status == "processing":
			return huma.Error409Conflict("the invoice is being sent to SEFAZ")
		case err == nil:
			if cur.Number != nil {
				carried = &cur
			}
			if err := tx.DeleteDraftInvoice(ctx, cur.ID); err != nil { // refaz o rascunho
				return err
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		id, err := build(ctx, tx, sale, in.Body.Model, actor(ctx))
		if err != nil {
			return err
		}
		if carried != nil {
			// A SEFAZ recusou a nota com esse número: a nova tentativa usa o
			// mesmo (senão fica um buraco na numeração). Outro modelo ou série
			// não pode levar o número: inutilize antes.
			n, err := tx.GetInvoice(ctx, id)
			if err != nil {
				return err
			}
			if n.Environment != carried.Environment || n.Model != carried.Model || n.Series != carried.Series {
				return huma.Error409Conflict(fmt.Sprintf("the rejected invoice took number %d: inutilize it before changing the model", *carried.Number))
			}
			if err := tx.SetInvoiceNumber(ctx, db.SetInvoiceNumberParams{ID: id, Number: carried.Number}); err != nil {
				return err
			}
		}
		out, err = loadInvoice(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &invoiceOutput{Body: out}, nil
}

// build monta o rascunho: destinatário, itens com os impostos pelas regras,
// totais e a lista do que falta para emitir.
func build(ctx context.Context, tx postgres.Tx, sale db.LockSaleForInvoiceRow, forced *int16, by *int64) (int64, error) {
	settings, err := tx.GetFiscalSettings(ctx)
	if err != nil {
		return 0, err
	}
	company, err := tx.GetInvoiceCompany(ctx)
	if err != nil {
		return 0, err
	}
	var issues []Issue
	add := func(sev, where, msg string) {
		issues = append(issues, Issue{Severity: sev, Where: where, Message: msg})
	}

	// Empresa (emitente).
	regime := deref(company.TaxRegime)
	switch {
	case company.Document == nil:
		add(Error, "company", "A empresa está sem CNPJ.")
	}
	if company.StateRegistration == nil {
		add(Error, "company", "A empresa está sem inscrição estadual.")
	}
	if regime == "" {
		add(Error, "company", "Informe o regime tributário da empresa (Simples, Presumido ou Real).")
	}
	if company.Street == nil || company.Number == nil || company.District == nil || company.CityID == nil || company.PostalCode == nil {
		add(Error, "company", "Complete o endereço da empresa (rua, número, bairro, município e CEP).")
	}
	if _, err := tx.GetActiveCertificate(ctx); errors.Is(err, pgx.ErrNoRows) {
		add(Error, "certificate", "Envie o certificado digital A1 da empresa.")
	} else if err != nil {
		return 0, err
	}

	// Destinatário.
	var rec *InvoiceRecipient
	kind := SaleKind{Counter: sale.Channel == "counter", Pickup: sale.DeliveryMode == "pickup", SameState: true}
	if sale.CustomerID != nil {
		p, err := tx.GetInvoiceRecipient(ctx, *sale.CustomerID)
		if err != nil {
			return 0, err
		}
		name := p.LegalName
		rec = &InvoiceRecipient{
			PartyID: p.ID, Name: name, Document: p.Document, StateRegistration: p.StateRegistration, TaxpayerType: p.TaxpayerType,
			Email: p.Email, Address: InvoiceAddress{
				Street: p.Street, Number: p.Number, Complement: p.Complement, District: p.District, CityID: p.CityID,
				CityName: p.CityName, State: p.StateCode, PostalCode: p.PostalCode,
			},
		}
		kind.HasCustomer, kind.Individual = true, p.PersonType == "individual"
		kind.SameState = p.StateCode == nil || company.StateCode == nil || *p.StateCode == *company.StateCode
	}
	model := ChooseModel(kind)
	if forced != nil {
		if err := CheckModel(*forced, kind); err != nil {
			return 0, fieldError("body.model", err.Error(), *forced)
		}
		model = *forced
	}
	dest := Destination(model, kind.SameState)
	if model == ModelNFe && rec != nil {
		a := rec.Address
		if rec.Document == nil {
			add(Error, "customer", "O cliente está sem CPF/CNPJ.")
		}
		if a.Street == nil || a.Number == nil || a.District == nil || a.CityID == nil || a.PostalCode == nil {
			add(Error, "customer", "Complete o endereço do cliente (rua, número, bairro, município e CEP).")
		}
		if rec.TaxpayerType == "taxpayer" && rec.StateRegistration == nil {
			add(Error, "customer", "O cliente é contribuinte do ICMS: informe a inscrição estadual.")
		}
	}
	if model == ModelNFCe && (settings.NfceCscID == nil || settings.NfceCsc == nil) {
		add(Error, "settings", "Informe o CSC da NFC-e (código gerado no portal da SEFAZ).")
	}

	// Itens e impostos.
	items, err := tx.ListInvoiceSaleItems(ctx, sale.ID)
	if err != nil {
		return 0, err
	}
	var lines []db.CreateInvoiceItemParams
	var totProducts, totDiscount, icmsBase, icmsValue, pisValue, cofinsValue money.Money
	// Frete da entrega: rateado entre os itens pelo valor de cada um (a SEFAZ
	// exige o vFrete nos itens somando o total); entra na base dos impostos.
	weights := make([]money.Money, len(items))
	for i, it := range items {
		weights[i] = it.Total
	}
	freightShares := Apportion(sale.Freight, weights)
	notValidated := map[string]bool{}
	unsupported := map[string]bool{}
	for idx, it := range items {
		desc := productName(it.Name, it.Variety, it.Grade)
		if it.Line == "select" {
			desc += " - Faisão Select" // a linha Select aparece na nota
		}
		ln := db.CreateInvoiceItemParams{
			Position: it.Position, ProductID: it.ProductID, Description: desc,
			Ncm: it.Ncm, Cest: it.Cest, Origin: it.Origin, Unit: Unit(it.UnitKind, it.StockUnit, it.UnitLabel),
			Quantity: it.Quantity, UnitPrice: it.UnitPrice, Gross: it.Gross, Discount: it.Discount, Total: it.Total,
			Freight: freightShares[idx],
		}
		taxBase := it.Total.Add(ln.Freight)
		where := fmt.Sprintf("product:%d", it.ProductID)
		if it.Ncm == nil {
			add(Error, where, fmt.Sprintf("%s está sem NCM.", ln.Description))
		}
		if it.TaxGroupID == nil {
			add(Error, where, fmt.Sprintf("%s está sem grupo fiscal.", ln.Description))
		} else {
			r, err := tx.GetTaxRule(ctx, db.GetTaxRuleParams{TaxGroupID: *it.TaxGroupID, Destination: dest})
			if errors.Is(err, pgx.ErrNoRows) {
				what := "dentro do estado"
				if dest == "interstate" {
					what = "para outro estado"
				}
				add(Error, fmt.Sprintf("tax_group:%d", *it.TaxGroupID), fmt.Sprintf("O grupo fiscal %s não tem regra de venda %s.", deref(it.TaxGroupName), what))
			} else if err != nil {
				return 0, err
			} else {
				cfop, cst, pis, cofins := r.Cfop, r.IcmsCst, r.PisCst, r.CofinsCst
				ln.Cfop, ln.IcmsCst, ln.PisCst, ln.CofinsCst = &cfop, &cst, &pis, &cofins
				ln.IcmsRate, ln.PisRate, ln.CofinsRate = r.IcmsRate, r.PisRate, r.CofinsRate
				ln.IbsCbsCst, ln.IbsCbsClass = r.IbsCbsCst, r.IbsCbsClass
				where := fmt.Sprintf("tax_group:%d", *it.TaxGroupID)
				if regime != "" {
					if err := CheckCST(regime, r.IcmsCst); err != nil {
						add(Error, where, fmt.Sprintf("Grupo %s: %s.", deref(it.TaxGroupName), err.Error()))
					}
				}
				if !unsupported[where] {
					if !nfe.SupportedICMS(r.IcmsCst) {
						unsupported[where] = true
						add(Error, where, fmt.Sprintf("Grupo %s: o sistema ainda não emite nota com o CST/CSOSN %s do ICMS (com substituição tributária ou redução de base).", deref(it.TaxGroupName), r.IcmsCst))
					} else if !nfe.SupportedPISCOFINS(r.PisCst) || !nfe.SupportedPISCOFINS(r.CofinsCst) {
						unsupported[where] = true
						add(Error, where, fmt.Sprintf("Grupo %s: o sistema ainda não emite PIS/COFINS por quantidade (CST 03).", deref(it.TaxGroupName)))
					}
				}
				icms, err := Compute(taxBase, r.IcmsRate)
				if err != nil {
					return 0, err
				}
				p, err := Compute(taxBase, r.PisRate)
				if err != nil {
					return 0, err
				}
				c, err := Compute(taxBase, r.CofinsRate)
				if err != nil {
					return 0, err
				}
				ln.IcmsBase, ln.IcmsValue, ln.PisValue, ln.CofinsValue = icms.Base, icms.Value, p.Value, c.Value
				if r.ValidatedAt == nil && !notValidated[deref(it.TaxGroupName)] {
					notValidated[deref(it.TaxGroupName)] = true
					sev := Warning
					if settings.Environment == "production" {
						sev = Error
					}
					add(sev, fmt.Sprintf("tax_group:%d", *it.TaxGroupID), fmt.Sprintf("As regras do grupo %s ainda não foram validadas pelo contador.", deref(it.TaxGroupName)))
				}
			}
		}
		totProducts = totProducts.Add(it.Gross)
		totDiscount = totDiscount.Add(it.Discount)
		icmsBase, icmsValue = icmsBase.Add(ln.IcmsBase), icmsValue.Add(ln.IcmsValue)
		pisValue, cofinsValue = pisValue.Add(ln.PisValue), cofinsValue.Add(ln.CofinsValue)
		lines = append(lines, ln)
	}
	if issues == nil {
		issues = []Issue{}
	}
	recJSON, err := json.Marshal(rec)
	if err != nil {
		return 0, err
	}
	issJSON, err := json.Marshal(issues)
	if err != nil {
		return 0, err
	}
	series := settings.NfeSeries
	if model == ModelNFCe {
		series = settings.NfceSeries
	}
	id, err := tx.CreateInvoice(ctx, db.CreateInvoiceParams{
		SaleID: sale.ID, Model: model, Environment: settings.Environment, Series: series, Destination: dest,
		OperationNature: settings.OperationNature, Recipient: recJSON, TotalProducts: totProducts, TotalDiscount: totDiscount,
		TotalFreight: sale.Freight, Total: totProducts.Sub(totDiscount).Add(sale.Freight), IcmsBase: icmsBase, IcmsValue: icmsValue, PisValue: pisValue, CofinsValue: cofinsValue,
		Issues: issJSON, CreatedBy: by,
	})
	if err != nil {
		return 0, err
	}
	for _, ln := range lines {
		ln.InvoiceID = id
		if err := tx.CreateInvoiceItem(ctx, ln); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// ---------------------------------------------------------------------------
// Auxiliares
// ---------------------------------------------------------------------------

func loadInvoice(ctx context.Context, tx postgres.Tx, id int64) (Invoice, error) {
	r, err := tx.GetInvoice(ctx, id)
	if err != nil {
		return Invoice{}, err
	}
	out := Invoice{
		ID: r.ID, SaleID: r.SaleID, SaleNumber: r.SaleNumber, Model: r.Model, Environment: r.Environment, Series: r.Series,
		Number: r.Number, Status: r.Status, Destination: r.Destination, OperationNature: r.OperationNature,
		TotalProducts: r.TotalProducts, TotalDiscount: r.TotalDiscount, TotalFreight: r.TotalFreight, Total: r.Total, IcmsBase: r.IcmsBase, IcmsValue: r.IcmsValue,
		PisValue: r.PisValue, CofinsValue: r.CofinsValue, AccessKey: r.AccessKey, Version: r.Version, CreatedAt: r.CreatedAt,
		StatusReason: r.StatusReason, Protocol: r.Protocol, IssuedAt: r.IssuedAt, AuthorizedAt: r.AuthorizedAt, LastError: r.LastError,
		EmissionType: r.EmissionType, ContingencyAt: r.ContingencyAt, ContingencyReason: r.ContingencyReason,
		EmailedTo: r.EmailedTo, EmailedAt: r.EmailedAt,
		Issues: []Issue{}, Items: []InvoiceItem{}, Events: []InvoiceEvent{},
	}
	events, err := tx.ListInvoiceEvents(ctx, id)
	if err != nil {
		return Invoice{}, err
	}
	for _, e := range events {
		out.Events = append(out.Events, InvoiceEvent{ID: e.ID, Kind: e.Kind, Seq: e.Seq, Text: e.Text, Protocol: e.Protocol,
			CreatedBy: e.CreatedByName, CreatedAt: e.CreatedAt})
	}
	if err := json.Unmarshal(r.Recipient, &out.Recipient); err != nil {
		return Invoice{}, err
	}
	if err := json.Unmarshal(r.Issues, &out.Issues); err != nil {
		return Invoice{}, err
	}
	out.Ready = true
	for _, i := range out.Issues {
		if i.Severity == Error {
			out.Ready = false
		}
	}
	items, err := tx.ListInvoiceItems(ctx, id)
	if err != nil {
		return Invoice{}, err
	}
	for _, it := range items {
		out.Items = append(out.Items, InvoiceItem{
			Position: it.Position, ProductID: it.ProductID, Description: it.Description, Ncm: it.Ncm, Cest: it.Cest, Cfop: it.Cfop,
			Origin: it.Origin, Unit: it.Unit, Quantity: it.Quantity, UnitPrice: it.UnitPrice, Gross: it.Gross, Discount: it.Discount,
			Total: it.Total, IcmsCst: it.IcmsCst, IcmsBase: it.IcmsBase, IcmsRate: it.IcmsRate, IcmsValue: it.IcmsValue,
			PisCst: it.PisCst, PisValue: it.PisValue, CofinsCst: it.CofinsCst, CofinsValue: it.CofinsValue,
			IbsCbsCst: it.IbsCbsCst, IbsCbsClass: it.IbsCbsClass,
		})
	}
	return out, nil
}

func loadGroups(ctx context.Context, tx postgres.Tx) ([]TaxGroup, error) {
	rows, err := tx.ListTaxGroups(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	rules, err := tx.ListTaxRules(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]TaxGroup, 0, len(rows))
	for _, r := range rows {
		g := TaxGroup{ID: r.ID, Name: r.Name, Description: r.Description, ValidatedBy: r.ValidatedBy, ValidatedAt: r.ValidatedAt,
			Products: r.Products, Version: r.Version, Rules: []TaxRule{}}
		for _, x := range rules {
			if x.TaxGroupID == r.ID {
				g.Rules = append(g.Rules, fromRule(x))
			}
		}
		out = append(out, g)
	}
	return out, nil
}

func loadGroup(ctx context.Context, tx postgres.Tx, id int64) (TaxGroup, error) {
	all, err := loadGroups(ctx, tx)
	if err != nil {
		return TaxGroup{}, err
	}
	for _, g := range all {
		if g.ID == id {
			return g, nil
		}
	}
	return TaxGroup{}, pgx.ErrNoRows
}

func fromRule(r db.TaxRule) TaxRule {
	return TaxRule{
		Destination: r.Destination, Cfop: r.Cfop, IcmsCst: r.IcmsCst, IcmsRate: r.IcmsRate, PisCst: r.PisCst, PisRate: r.PisRate,
		CofinsCst: r.CofinsCst, CofinsRate: r.CofinsRate, IbsCbsCst: r.IbsCbsCst, IbsCbsClass: r.IbsCbsClass,
	}
}

// loadSettings: a configuração com os próximos números da série atual.
func loadSettings(ctx context.Context, tx postgres.Tx) (FiscalSettings, error) {
	s, err := tx.GetFiscalSettings(ctx)
	if err != nil {
		return FiscalSettings{}, err
	}
	out := FiscalSettings{
		Environment: s.Environment, NfeSeries: s.NfeSeries, NfceSeries: s.NfceSeries, NfceCscID: s.NfceCscID,
		HasNfceCsc: s.NfceCsc != nil, OperationNature: s.OperationNature, AdditionalInfo: s.AdditionalInfo,
		NfceQrcodeURL: s.NfceQrcodeUrl, NfceConsultURL: s.NfceConsultUrl, Version: s.Version,
		DanfeCopies: s.DanfeCopies, ReceiptCopies: s.ReceiptCopies, ReceiptAutoPrint: s.ReceiptAutoPrint, EmailInvoices: s.EmailInvoices,
	}
	if s.TechCnpj != nil {
		out.Tech = &TechResponsible{Cnpj: *s.TechCnpj, Contact: deref(s.TechContact), Email: deref(s.TechEmail), Phone: deref(s.TechPhone)}
	}
	if out.NfeNextNumber, err = tx.GetNextInvoiceNumber(ctx, db.GetNextInvoiceNumberParams{Environment: s.Environment, Model: ModelNFe, Series: s.NfeSeries}); err != nil {
		return out, err
	}
	out.NfceNextNumber, err = tx.GetNextInvoiceNumber(ctx, db.GetNextInvoiceNumberParams{Environment: s.Environment, Model: ModelNFCe, Series: s.NfceSeries})
	return out, err
}

func productName(name string, variety, grade *string) string {
	if variety != nil && *variety != "" {
		name += " " + *variety
	}
	if grade != nil && *grade != "" {
		name += " " + *grade
	}
	return name
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func trim(s *string) *string {
	if s == nil {
		return nil
	}
	if t := strings.TrimSpace(*s); t != "" {
		return &t
	}
	return nil
}

func actor(ctx context.Context) *int64 {
	if s, ok := auth.FromContext(ctx); ok {
		return &s.UserID
	}
	return nil
}

func fieldError(location, msg string, v any) error {
	return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: location, Message: msg, Value: v})
}

func mapError(err error) error {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return huma.Error404NotFound("not found")
	case errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "tax_groups_name_idx":
		return huma.Error409Conflict("a tax group with this name already exists")
	}
	return err
}
