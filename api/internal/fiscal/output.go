package fiscal

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/certificate"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/fiscal/danfe"
	"github.com/RicoGama/ceasa-fruit/api/internal/fiscal/nfe"
	sendmail "github.com/RicoGama/ceasa-fruit/api/internal/mail"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// ---------------------------------------------------------------------------
// Etapa 5d: o que sai da nota autorizada.
//
//   - DANFE da NF-e em PDF (A4), gerado do XML autorizado.
//   - Cupom da NFC-e: a API devolve os dados lidos do XML e a tela imprime
//     na térmica de 80 mm (com o QR Code).
//   - E-mail ao cliente com o XML (e o DANFE), sozinho ao autorizar ou pelo
//     botão.
//   - Contingência: NFC-e offline (imprime na hora, vai para a SEFAZ quando
//     ela voltar) e NF-e na SVC-AN.
//   - Exportação dos XML do período (ZIP) para o contador. Os XML ficam no
//     banco e não se apagam (gatilho da migração 00044).
// ---------------------------------------------------------------------------

// printableXML: a nota tem XML que vale imprimir? Autorizada, cancelada (o
// DANFE sai com a marca) ou NFC-e em contingência offline (ainda na fila).
func printableXML(inv db.GetInvoiceRow) bool {
	if inv.Xml == nil {
		return false
	}
	switch inv.Status {
	case "authorized", "cancelled":
		return true
	case "processing":
		return inv.EmissionType == nfe.EmissionOffline
	}
	return false
}

func loadNote(ctx context.Context, database postgres.DB, id int64) (db.GetInvoiceRow, *danfe.Note, error) {
	var inv db.GetInvoiceRow
	err := database.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		inv, err = tx.GetInvoice(ctx, id)
		return mapError(err)
	})
	if err != nil {
		return inv, nil, err
	}
	if !printableXML(inv) {
		return inv, nil, huma.Error409Conflict("the invoice has no authorized XML to print")
	}
	n, err := danfe.Parse([]byte(*inv.Xml))
	return inv, n, err
}

// ---------------------------------------------------------------------------
// DANFE (PDF)
// ---------------------------------------------------------------------------

type danfeInput struct {
	ID    int64 `path:"id"`
	Print bool  `query:"print" doc:"true = the copies set in the fiscal settings (to print); false = one copy"`
}

type pdfOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	Body               []byte
}

func (h *handler) danfe(ctx context.Context, in *danfeInput) (*pdfOutput, error) {
	inv, n, err := loadNote(ctx, h.db, in.ID)
	if err != nil {
		return nil, err
	}
	if inv.Model != nfe.ModelNFe {
		return nil, huma.Error409Conflict("the NFC-e prints the receipt, not the A4 DANFE")
	}
	copies := 1
	if in.Print {
		err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
			s, err := tx.GetFiscalSettings(ctx)
			copies = int(s.DanfeCopies)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	pdf, err := danfe.PDF(n, danfe.Options{Copies: copies, Cancelled: inv.Status == "cancelled"})
	if err != nil {
		return nil, err
	}
	return &pdfOutput{ContentType: "application/pdf", Body: pdf,
		ContentDisposition: fmt.Sprintf(`inline; filename="danfe-%s.pdf"`, n.Key)}, nil
}

// ---------------------------------------------------------------------------
// Cupom da NFC-e (dados para a tela imprimir)
// ---------------------------------------------------------------------------

// InvoiceReceipt: o cupom (DANFE NFC-e), com os valores já formatados.
type InvoiceReceipt struct {
	Environment      string                  `json:"environment" enum:"homologation,production"`
	Offline          bool                    `json:"offline" doc:"Issued in offline contingency, still pending at SEFAZ"`
	ContingencyAt    *time.Time              `json:"contingencyAt"`
	Number           int                     `json:"number"`
	Series           int                     `json:"series"`
	IssuedAt         time.Time               `json:"issuedAt"`
	AccessKey        string                  `json:"accessKey" doc:"In groups of 4 digits"`
	Protocol         *string                 `json:"protocol"`
	AuthorizedAt     *time.Time              `json:"authorizedAt"`
	EmitterName      string                  `json:"emitterName"`
	EmitterTradeName string                  `json:"emitterTradeName"`
	EmitterDocument  string                  `json:"emitterDocument"`
	EmitterIE        string                  `json:"emitterIe"`
	EmitterAddress   string                  `json:"emitterAddress"`
	Consumer         *InvoiceReceiptConsumer `json:"consumer" doc:"Empty = consumer not identified"`
	Items            []InvoiceReceiptItem    `json:"items"`
	TotalProducts    string                  `json:"totalProducts"`
	Discount         string                  `json:"discount"`
	Freight          string                  `json:"freight" doc:"Delivery freight (0,00 = none)"`
	Total            string                  `json:"total"`
	Payments         []InvoiceReceiptPayment `json:"payments"`
	Change           string                  `json:"change"`
	QRCode           string                  `json:"qrCode"`
	ConsultURL       string                  `json:"consultUrl"`
	AdditionalInfo   string                  `json:"additionalInfo"`
	Copies           int16                   `json:"copies" doc:"Copies to print (fiscal settings)"`
	AutoPrint        bool                    `json:"autoPrint" doc:"Print by itself when the NFC-e is authorized"`
}

// InvoiceReceiptConsumer: o consumidor identificado.
type InvoiceReceiptConsumer struct {
	Document string `json:"document"`
	Name     string `json:"name"`
}

// InvoiceReceiptItem: uma linha do cupom.
type InvoiceReceiptItem struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	Quantity    string `json:"quantity"`
	Unit        string `json:"unit"`
	UnitPrice   string `json:"unitPrice"`
	Total       string `json:"total"`
}

// InvoiceReceiptPayment: uma forma de pagamento.
type InvoiceReceiptPayment struct {
	Name   string `json:"name"`
	Amount string `json:"amount"`
}

type receiptOutput struct{ Body InvoiceReceipt }

func (h *handler) receipt(ctx context.Context, in *invoiceIDInput) (*receiptOutput, error) {
	inv, n, err := loadNote(ctx, h.db, in.ID)
	if err != nil {
		return nil, err
	}
	if inv.Model != nfe.ModelNFCe || inv.Status == "cancelled" {
		return nil, huma.Error409Conflict("only an authorized NFC-e (or one in offline contingency) prints the receipt")
	}
	var settings db.FiscalSetting
	if err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		settings, err = tx.GetFiscalSettings(ctx)
		return err
	}); err != nil {
		return nil, err
	}
	e := n.Emitter
	addr := e.Street + ", " + e.Number
	if e.Complement != "" {
		addr += " - " + e.Complement
	}
	addr += " - " + e.District + " - " + e.City + "/" + e.UF
	r := InvoiceReceipt{
		Environment: inv.Environment, Offline: n.EmissionType == nfe.EmissionOffline, ContingencyAt: n.ContingencyAt,
		Number: n.Number, Series: n.Series, IssuedAt: n.IssuedAt, AccessKey: danfe.KeyGroups(n.Key),
		AuthorizedAt: n.AuthorizedAt, EmitterName: e.Name, EmitterTradeName: e.TradeName,
		EmitterDocument: danfe.Document(e.Document), EmitterIE: e.IE, EmitterAddress: addr,
		TotalProducts: danfe.Number(n.Totals.Products, 2), Discount: danfe.Number(n.Totals.Discount, 2),
		Freight: danfe.Number(n.Totals.Freight, 2),
		Total:   danfe.Number(n.Totals.Total, 2), Change: danfe.Number(n.Change, 2), QRCode: n.QRCode, ConsultURL: n.ConsultURL,
		AdditionalInfo: n.AdditionalInfo, Copies: settings.ReceiptCopies, AutoPrint: settings.ReceiptAutoPrint,
		Items: []InvoiceReceiptItem{}, Payments: []InvoiceReceiptPayment{},
	}
	if n.Protocol != "" {
		r.Protocol = &n.Protocol
	}
	if c := n.Recipient; c != nil {
		r.Consumer = &InvoiceReceiptConsumer{Document: danfe.Document(c.Document), Name: c.Name}
	}
	for _, it := range n.Items {
		r.Items = append(r.Items, InvoiceReceiptItem{Code: it.Code, Description: it.Description, Quantity: danfe.Quantity(it.Quantity),
			Unit: it.Unit, UnitPrice: danfe.Number(it.UnitPrice, 2), Total: danfe.Number(it.Total, 2)})
	}
	for _, p := range n.Payments {
		r.Payments = append(r.Payments, InvoiceReceiptPayment{Name: danfe.PaymentName(p.Kind, p.Desc), Amount: danfe.Number(p.Amount, 2)})
	}
	return &receiptOutput{Body: r}, nil
}

// ---------------------------------------------------------------------------
// E-mail ao cliente
// ---------------------------------------------------------------------------

// EmailInvoiceArgs: mandar a nota por e-mail. A mensagem (com os anexos) é
// montada na hora de enviar, a partir do XML guardado.
type EmailInvoiceArgs struct {
	InvoiceID int64  `json:"invoiceId"`
	To        string `json:"to"`
}

// Kind identifica o job no River.
func (EmailInvoiceArgs) Kind() string { return "email_invoice" }

// InsertOpts: na fila das notas, algumas tentativas (o SMTP pode estar fora).
func (EmailInvoiceArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueFiscal, MaxAttempts: 10}
}

// EmailInvoiceWorker executa o job.
type EmailInvoiceWorker struct {
	river.WorkerDefaults[EmailInvoiceArgs]
	Service *Service
}

// Work monta e envia o e-mail.
func (w *EmailInvoiceWorker) Work(ctx context.Context, job *river.Job[EmailInvoiceArgs]) error {
	return w.Service.EmailInvoice(ctx, job.Args.InvoiceID, job.Args.To)
}

// EmailInvoice manda o XML (e o DANFE, na NF-e) para to.
func (s *Service) EmailInvoice(ctx context.Context, id int64, to string) error {
	if s.Mailer == nil {
		return errors.New("fiscal: no mailer configured")
	}
	var inv db.GetInvoiceRow
	var company db.GetInvoiceCompanyRow
	err := s.DB.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		if inv, err = tx.GetInvoice(ctx, id); err != nil {
			return err
		}
		company, err = tx.GetInvoiceCompany(ctx)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if inv.Xml == nil || (inv.Status != "authorized" && inv.Status != "cancelled") {
		return nil // não está mais autorizada: nada a enviar
	}
	n, err := danfe.Parse([]byte(*inv.Xml))
	if err != nil {
		return err
	}
	kind := "NF-e"
	if n.Model == nfe.ModelNFCe {
		kind = "NFC-e"
	}
	name := "cliente"
	if n.Recipient != nil && n.Recipient.Name != "" {
		name = n.Recipient.Name
	}
	companyName := company.Name
	if t := deref(company.TradeName); t != "" {
		companyName = t
	}
	consult := ""
	if n.Model == nfe.ModelNFCe {
		consult = n.ConsultURL
	}
	attach := []sendmail.Attachment{{Name: n.Key + "-procNFe.xml", ContentType: "application/xml",
		Data: append([]byte(`<?xml version="1.0" encoding="UTF-8"?>`), *inv.Xml...)}}
	if n.Model == nfe.ModelNFe {
		pdf, err := danfe.PDF(n, danfe.Options{Cancelled: inv.Status == "cancelled"})
		if err != nil {
			return err
		}
		attach = append(attach, sendmail.Attachment{Name: "danfe-" + n.Key + ".pdf", ContentType: "application/pdf", Data: pdf})
	}
	msg, err := sendmail.Render("invoice", to, name, map[string]any{
		"Name": name, "Kind": kind, "Number": n.Number, "Series": n.Series, "Company": companyName,
		"Total": danfe.Number(n.Totals.Total, 2), "Issued": n.IssuedAt.In(brazil).Format("02/01/2006"),
		"Key": danfe.KeyGroups(n.Key), "ConsultURL": consult, "Cancelled": inv.Status == "cancelled",
		"HasPDF": n.Model == nfe.ModelNFe,
	})
	if err != nil {
		return err
	}
	msg.Attachments = attach
	if err := s.Mailer.Send(ctx, msg); err != nil {
		return err
	}
	return s.DB.InTx(ctx, func(tx postgres.Tx) error {
		return tx.SetInvoiceEmailed(ctx, db.SetInvoiceEmailedParams{ID: id, EmailedTo: &to})
	})
}

// recipientEmail: o e-mail do destinatário guardado na nota.
func recipientEmail(inv db.GetInvoiceRow) string {
	var rec *InvoiceRecipient
	if json.Unmarshal(inv.Recipient, &rec) != nil || rec == nil {
		return ""
	}
	return strings.TrimSpace(deref(rec.Email))
}

// autoEmail: ao autorizar, se a configuração manda e o cliente tem e-mail,
// põe o envio na fila (na mesma transação do resultado).
func autoEmail(ctx context.Context, tx postgres.Tx, id int64) error {
	client, err := river.ClientFromContextSafely[pgx.Tx](ctx)
	if err != nil {
		return nil // fora do worker da fila (não acontece na prática)
	}
	settings, err := tx.GetFiscalSettings(ctx)
	if err != nil || !settings.EmailInvoices {
		return err
	}
	inv, err := tx.GetInvoice(ctx, id)
	if err != nil {
		return err
	}
	to := recipientEmail(inv)
	if to == "" {
		return nil
	}
	_, err = client.InsertTx(ctx, tx.Raw, EmailInvoiceArgs{InvoiceID: id, To: to}, nil)
	return err
}

type emailInput struct {
	ID   int64 `path:"id"`
	Body struct {
		To string `json:"to,omitempty" maxLength:"200" doc:"Empty = the recipient's email on the invoice"`
	}
}

type emailOutput struct {
	Body struct {
		To string `json:"to"`
	}
}

func (h *handler) email(ctx context.Context, in *emailInput) (*emailOutput, error) {
	if h.queue == nil {
		return nil, huma.Error503ServiceUnavailable("the job queue is not configured")
	}
	to := strings.TrimSpace(in.Body.To)
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		inv, err := tx.GetInvoice(ctx, in.ID)
		if err != nil {
			return mapError(err)
		}
		if inv.Xml == nil || (inv.Status != "authorized" && inv.Status != "cancelled") {
			return huma.Error409Conflict("only an authorized invoice can be emailed")
		}
		if to == "" {
			to = recipientEmail(inv)
		}
		if to == "" {
			return fieldError("body.to", "the customer has no email: inform one", to)
		}
		if a, err := mail.ParseAddress(to); err != nil || a.Address != to {
			return fieldError("body.to", "invalid email", to)
		}
		return h.queue.InsertTx(ctx, tx.Raw, EmailInvoiceArgs{InvoiceID: in.ID, To: to})
	})
	if err != nil {
		return nil, err
	}
	out := &emailOutput{}
	out.Body.To = to
	return out, nil
}

// ---------------------------------------------------------------------------
// Contingência
// ---------------------------------------------------------------------------

type contingencyInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Reason string `json:"reason" minLength:"15" maxLength:"256" doc:"Why (15 to 256 characters), e.g. SEFAZ not answering"`
	}
}

// contingency: a nota na fila (a SEFAZ não responde) sai em contingência.
// NFC-e: offline, o cupom imprime na hora e a nota vai quando a SEFAZ
// voltar. NF-e: vai para a SVC-AN. A chave muda; a tentativa normal fica
// guardada (se ela tiver sido autorizada, vale ela).
func (h *handler) contingency(ctx context.Context, in *contingencyInput) (*invoiceOutput, error) {
	reason := strings.TrimSpace(in.Body.Reason)
	if len([]rune(reason)) < 15 {
		return nil, fieldError("body.reason", "the reason must have at least 15 characters", reason)
	}
	var out Invoice
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		locked, err := tx.LockInvoice(ctx, in.ID)
		if err != nil {
			return mapError(err)
		}
		if locked.Status != "processing" {
			return huma.Error409Conflict("only an invoice waiting for SEFAZ can go to contingency")
		}
		if locked.EmissionType != nfe.EmissionNormal {
			return huma.Error409Conflict("the invoice is already in contingency")
		}
		inv, err := tx.GetInvoice(ctx, in.ID)
		if err != nil {
			return err
		}
		if inv.AccessKey == nil || inv.Number == nil {
			return huma.Error409Conflict("the invoice has no number yet")
		}
		at := time.Now()
		// Remonta como rascunho (a venda é a mesma), com o mesmo número e código.
		inv.Status = "draft"
		d, err := assemble(ctx, tx, h.svc.Box, inv, *inv.Number, (*inv.AccessKey)[35:43], at)
		if err != nil {
			return xmlError(err)
		}
		d.EmissionType, d.ContingencyAt, d.ContingencyReason = nfe.EmissionSVCAN, at, reason
		if inv.Model == nfe.ModelNFCe {
			d.EmissionType = nfe.EmissionOffline
		}
		cert, err := certificate.Load(ctx, tx, h.svc.Box, at)
		if err != nil {
			return xmlError(err)
		}
		signed, err := nfe.Sign(d, cert.Key, cert.Certificate)
		if err != nil {
			return xmlError(err)
		}
		xml := string(signed.XML)
		n, err := tx.StartInvoiceContingency(ctx, db.StartInvoiceContingencyParams{
			ID: in.ID, EmissionType: int16(d.EmissionType), ContingencyAt: &at, ContingencyReason: &reason,
			AccessKey: &signed.Key, Xml: &xml, IssuedAt: &at,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return huma.Error409Conflict("only an invoice waiting for SEFAZ can go to contingency")
		}
		// A próxima tentativa da fila é agora (e já com a nota nova).
		if _, err := tx.Raw.Exec(ctx, `UPDATE river_job SET scheduled_at = now()
			WHERE kind = 'transmit_invoice' AND (args->>'invoiceId')::bigint = $1 AND state IN ('retryable', 'scheduled')`, in.ID); err != nil {
			return err
		}
		out, err = loadInvoice(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &invoiceOutput{Body: out}, nil
}

// ---------------------------------------------------------------------------
// Exportação dos XML (para o contador)
// ---------------------------------------------------------------------------

type exportInput struct {
	From string `query:"from" required:"true" format:"date" doc:"First day (YYYY-MM-DD)"`
	To   string `query:"to" required:"true" format:"date" doc:"Last day (YYYY-MM-DD)"`
}

type zipOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	Body               []byte
}

const xmlHeader = `<?xml version="1.0" encoding="UTF-8"?>`

func (h *handler) exportXML(ctx context.Context, in *exportInput) (*zipOutput, error) {
	from, err1 := time.ParseInLocation(time.DateOnly, in.From, brazil)
	to, err2 := time.ParseInLocation(time.DateOnly, in.To, brazil)
	if err1 != nil || err2 != nil {
		return nil, fieldError("query.from", "invalid date", in.From)
	}
	if to.Before(from) {
		return nil, fieldError("query.to", "the last day must not be before the first", in.To)
	}
	if to.Sub(from) > 366*24*time.Hour {
		return nil, fieldError("query.to", "at most one year at a time", in.To)
	}
	end := to.AddDate(0, 0, 1)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, content string) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(xmlHeader + content))
		return err
	}
	count := 0
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		settings, err := tx.GetFiscalSettings(ctx)
		if err != nil {
			return err
		}
		env := settings.Environment
		notes, err := tx.ExportInvoiceXMLs(ctx, db.ExportInvoiceXMLsParams{Environment: env, FromAt: &from, ToAt: &end})
		if err != nil {
			return err
		}
		for _, n := range notes {
			folder := "nfe"
			if n.Model == nfe.ModelNFCe {
				folder = "nfce"
			}
			if err := add(fmt.Sprintf("%s/%s-procNFe.xml", folder, deref(n.AccessKey)), deref(n.Xml)); err != nil {
				return err
			}
			count++
		}
		events, err := tx.ExportInvoiceEventXMLs(ctx, db.ExportInvoiceEventXMLsParams{Environment: env, FromAt: from, ToAt: end})
		if err != nil {
			return err
		}
		for _, e := range events {
			name := fmt.Sprintf("eventos/%s-cancelamento.xml", deref(e.AccessKey))
			if e.Kind == "correction" {
				name = fmt.Sprintf("eventos/%s-cce-%02d.xml", deref(e.AccessKey), e.Seq)
			}
			if err := add(name, e.Xml); err != nil {
				return err
			}
			count++
		}
		inuts, err := tx.ExportInutilizationXMLs(ctx, db.ExportInutilizationXMLsParams{Environment: env, FromAt: from, ToAt: end})
		if err != nil {
			return err
		}
		for _, i := range inuts {
			if err := add(fmt.Sprintf("inutilizacoes/mod%d-serie%d-%d-a-%d.xml", i.Model, i.Series, i.FirstNumber, i.LastNumber), i.Xml); err != nil {
				return err
			}
			count++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, huma.Error404NotFound("no fiscal XML in this period")
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return &zipOutput{ContentType: "application/zip", Body: buf.Bytes(),
		ContentDisposition: fmt.Sprintf(`attachment; filename="xml-fiscais-%s-a-%s.zip"`, in.From, in.To)}, nil
}

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

func registerOutput(api huma.API, h *handler, tags []string) {
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-invoice-danfe", Method: http.MethodGet, Path: "/invoices/{id}/danfe",
		Summary: "DANFE of an authorized NF-e (PDF, A4)", Tags: tags,
		Responses: map[string]*huma.Response{"200": {Description: "PDF", Content: map[string]*huma.MediaType{
			"application/pdf": {Schema: &huma.Schema{Type: "string", Format: "binary"}},
		}}},
	}, auth.InvoicesView), h.danfe)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-invoice-receipt", Method: http.MethodGet, Path: "/invoices/{id}/receipt",
		Summary: "NFC-e receipt data (to print on the 80 mm printer)", Tags: tags,
	}, auth.InvoicesView), h.receipt)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "email-invoice", Method: http.MethodPost, Path: "/invoices/{id}/email",
		Summary: "Email the invoice (XML and DANFE) to the customer", Tags: tags, DefaultStatus: http.StatusAccepted,
	}, auth.InvoicesEdit), h.email)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "invoice-contingency", Method: http.MethodPost, Path: "/invoices/{id}/contingency",
		Summary:     "Issue in contingency (SEFAZ not answering)",
		Description: "NFC-e: offline (the receipt prints now, the invoice goes when SEFAZ is back). NF-e: SVC-AN.",
		Tags:        tags,
	}, auth.InvoicesEdit), h.contingency)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "export-fiscal-xml", Method: http.MethodGet, Path: "/fiscal/xml-export",
		Summary: "ZIP with the period's fiscal XML (invoices, events, inutilizations), for the accountant", Tags: tags,
		Responses: map[string]*huma.Response{"200": {Description: "ZIP", Content: map[string]*huma.MediaType{
			"application/zip": {Schema: &huma.Schema{Type: "string", Format: "binary"}},
		}}},
	}, auth.InvoicesView), h.exportXML)
}
