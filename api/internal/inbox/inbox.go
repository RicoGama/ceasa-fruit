// Package inbox é a caixa de entrada de pedidos: todo pedido nasce aqui,
// venha de onde vier, e tem uma linha do tempo até a entrega.
//
// Canais:
//   - e-mail: a caixa pedidos@ é lida por IMAP (MailPoller) e cada e-mail
//     vira um pedido, com os anexos;
//   - site: o pedido da área do cliente aparece aqui sozinho (gatilho no
//     banco); confirmar e recusar continuam no pedido do site;
//   - telefone, balcão, WhatsApp, vendedor: quem atendeu registra, com o
//     texto e a foto do papel.
//
// Quem atende "pega" o pedido (os outros veem que já tem dono), lança a venda
// a partir dele (POST /sales com inboxOrderId: Convert, na mesma transação)
// ou descarta com o motivo. Depois de virar venda, a linha do tempo segue a
// venda: separada, entregue, nota fiscal.
package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// Canais e situações.
const (
	SourceEmail = "email"
	SourceSite  = "site"

	StatusNew        = "new"
	StatusInProgress = "in_progress"
	StatusConverted  = "converted"
	StatusDiscarded  = "discarded"

	EventReceived  = "received"
	EventClaimed   = "claimed"
	EventReleased  = "released"
	EventCustomer  = "customer"
	EventNote      = "note"
	EventConverted = "converted"
	EventDiscarded = "discarded"
	EventReopened  = "reopened"
)

// Limites do lançamento manual (foto do papel).
const (
	maxUploadFiles = 10
	maxUploadBytes = 40 << 20
)

// Order: um pedido recebido.
type Order struct {
	ID            int64          `json:"id"`
	Source        string         `json:"source" enum:"email,site,phone,counter,whatsapp,salesperson,other"`
	Status        string         `json:"status" enum:"new,in_progress,converted,discarded"`
	Customer      *CustomerRef   `json:"customer" doc:"Null = customer not identified yet"`
	SenderName    *string        `json:"senderName"`
	SenderEmail   *string        `json:"senderEmail"`
	SenderPhone   *string        `json:"senderPhone"`
	ForwardedBy   *string        `json:"forwardedBy,omitempty" doc:"E-mail forwarded to the orders mailbox by someone of the company"`
	Subject       *string        `json:"subject"`
	Snippet       string         `json:"snippet,omitempty" doc:"List: start of the text"`
	Body          *string        `json:"body,omitempty" doc:"Detail: the full text"`
	WebOrderID    *int64         `json:"webOrderId" doc:"Site orders: confirmed or rejected in the web order"`
	SaleID        *int64         `json:"saleId"`
	StoreOrderID  *int64         `json:"storeOrderId" doc:"Became a store order map (one sale per store)"`
	SaleNumber    *int64         `json:"saleNumber"`
	SaleStatus    *string        `json:"saleStatus" enum:"confirmed,separated,delivered,cancelled"`
	AssignedTo    *int64         `json:"assignedTo"`
	AssignedName  *string        `json:"assignedName"`
	DiscardReason *string        `json:"discardReason"`
	ReceivedAt    time.Time      `json:"receivedAt"`
	CreatedByName *string        `json:"createdByName,omitempty"`
	AttachmentCnt int32          `json:"attachmentCount"`
	Attachments   []Attachment   `json:"attachments,omitempty"`
	Timeline      []TimelineItem `json:"timeline,omitempty"`
	// Quem pediu pelo formulário do site (sem login): os dados que a pessoa
	// informou, para a proposta e para o cadastro do cliente.
	Requester *Requester `json:"requester,omitempty"`
	Version   int32      `json:"version"`
}

// Requester: os dados informados no formulário "Minha cotação" do site.
type Requester struct {
	Company      string `json:"company"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	City         string `json:"city"`
	BusinessType string `json:"businessType"`
}

// CustomerRef: o cliente do pedido.
type CustomerRef struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Document *string `json:"document,omitempty"`
}

// Attachment: um anexo (o arquivo é baixado à parte).
type Attachment struct {
	ID          int64  `json:"id"`
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int32  `json:"size"`
}

// TimelineItem: um passo da vida do pedido.
type TimelineItem struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind" enum:"received,claimed,released,customer,note,converted,discarded,reopened,proposal_sent,proposal_accepted,proposal_lost,sale_separated,sale_delivered,sale_cancelled,sale_confirmed,invoice_authorized,invoice_cancelled"`
	Note *string   `json:"note"`
	User *string   `json:"user"`
}

// MailStatus: a leitura da caixa pedidos@.
type MailStatus struct {
	Configured    bool       `json:"configured" doc:"false = ORDERS_IMAP_HOST not set: e-mail is not read"`
	Address       string     `json:"address"`
	LastCheckedAt *time.Time `json:"lastCheckedAt"`
	LastSuccessAt *time.Time `json:"lastSuccessAt"`
	LastError     *string    `json:"lastError"`
}

// Options: o que o pacote precisa.
type Options struct {
	DB   postgres.DB
	Mail *MailPoller // nil = sem leitura de e-mail
}

type handler struct {
	db   postgres.DB
	mail *MailPoller
}

// ---------------------------------------------------------------------------
// Entradas e saídas
// ---------------------------------------------------------------------------

type listInput struct {
	Status   string `query:"status" enum:"open,new,in_progress,converted,discarded" doc:"open = new and in progress. Empty = all"`
	Source   string `query:"source" enum:"email,site,phone,counter,whatsapp,salesperson,other"`
	Mine     bool   `query:"mine" doc:"Only the ones I am handling"`
	Search   string `query:"search" maxLength:"80" doc:"Customer, sender, subject or text"`
	Page     int32  `query:"page" minimum:"1" default:"1"`
	PageSize int32  `query:"pageSize" minimum:"1" maximum:"100" default:"50"`
}

type listOutput struct {
	Body struct {
		Items []Order `json:"items"`
		Total int64   `json:"total"`
	}
}

type countersOutput struct {
	Body struct {
		New  int32      `json:"new" doc:"Nobody took them yet (the menu badge)"`
		Mine int32      `json:"mine" doc:"The ones I am handling"`
		Mail MailStatus `json:"mail"`
	}
}

type idInput struct {
	ID int64 `path:"id"`
}

type orderOutput struct{ Body Order }

type createInput struct {
	RawBody huma.MultipartFormFiles[struct {
		Source      string          `form:"source" required:"true" enum:"phone,counter,whatsapp,salesperson,other" doc:"How the order arrived"`
		CustomerID  string          `form:"customerId" required:"false" doc:"Customer id (empty = not identified)"`
		SenderName  string          `form:"senderName" required:"false" doc:"Who called / sent (when not a customer yet)"`
		SenderPhone string          `form:"senderPhone" required:"false"`
		Body        string          `form:"body" required:"false" doc:"What the customer asked, as said"`
		Files       []huma.FormFile `form:"files" required:"false" doc:"Photos of the paper, PDF, spreadsheet (up to 10)"`
	}]
}

type versionInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Version int32 `json:"version" minimum:"1"`
	}
}

type customerInput struct {
	ID   int64 `path:"id"`
	Body struct {
		CustomerID *int64 `json:"customerId" minimum:"1" doc:"Null = remove"`
		Version    int32  `json:"version" minimum:"1"`
	}
}

type noteInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Note    string `json:"note" minLength:"1" maxLength:"2000"`
		Version int32  `json:"version" minimum:"1"`
	}
}

type discardInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Reason  string `json:"reason" minLength:"1" maxLength:"300"`
		Version int32  `json:"version" minimum:"1"`
	}
}

type attachmentInput struct {
	ID           int64 `path:"id"`
	AttachmentID int64 `path:"attachmentId"`
}

type fileOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	CacheControl       string `header:"Cache-Control"`
	Body               []byte
}

type checkOutput struct {
	Body struct {
		Imported int        `json:"imported" doc:"New orders created by this check"`
		Mail     MailStatus `json:"mail"`
	}
}

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

// Register adiciona as rotas: ver exige sales.view; atender, sales.edit.
func Register(api huma.API, opts Options) {
	h := &handler{db: opts.DB, mail: opts.Mail}
	tags := []string{"Orders inbox"}
	view := func(op huma.Operation) huma.Operation { return auth.Protect(api, op, auth.SalesView) }
	edit := func(op huma.Operation) huma.Operation { return auth.Protect(api, op, auth.SalesEdit) }

	huma.Register(api, view(huma.Operation{
		OperationID: "list-inbox", Method: http.MethodGet, Path: "/inbox",
		Summary: "Orders received, newest first", Tags: tags,
	}), h.list)
	huma.Register(api, view(huma.Operation{
		OperationID: "get-inbox-counters", Method: http.MethodGet, Path: "/inbox/counters",
		Summary: "New orders (menu badge), mine, and the orders mailbox status", Tags: tags,
	}), h.counters)
	huma.Register(api, view(huma.Operation{
		OperationID: "get-inbox-order", Method: http.MethodGet, Path: "/inbox/{id}",
		Summary: "An order received, with attachments and timeline", Tags: tags,
	}), h.get)
	huma.Register(api, view(huma.Operation{
		OperationID: "get-inbox-attachment", Method: http.MethodGet, Path: "/inbox/{id}/attachments/{attachmentId}",
		Summary: "Download an attachment", Tags: tags,
	}), h.attachment)
	huma.Register(api, edit(huma.Operation{
		OperationID: "create-inbox-order", Method: http.MethodPost, Path: "/inbox",
		Summary:     "Register an order received by phone, counter, WhatsApp...",
		Description: "Multipart: the text and the photos of the paper. E-mail and site orders arrive by themselves.",
		Tags:        tags, DefaultStatus: http.StatusCreated, MaxBodyBytes: maxUploadBytes + (1 << 20),
	}), h.create)
	huma.Register(api, edit(huma.Operation{
		OperationID: "claim-inbox-order", Method: http.MethodPost, Path: "/inbox/{id}/claim",
		Summary: "Take the order (I am handling it)", Tags: tags,
	}), h.claim)
	huma.Register(api, edit(huma.Operation{
		OperationID: "release-inbox-order", Method: http.MethodPost, Path: "/inbox/{id}/release",
		Summary: "Give the order back to the queue", Tags: tags,
	}), h.release)
	huma.Register(api, edit(huma.Operation{
		OperationID: "set-inbox-customer", Method: http.MethodPost, Path: "/inbox/{id}/customer",
		Summary: "Set who the customer is", Tags: tags,
	}), h.setCustomer)
	huma.Register(api, edit(huma.Operation{
		OperationID: "add-inbox-note", Method: http.MethodPost, Path: "/inbox/{id}/notes",
		Summary: "Add a note to the timeline", Tags: tags,
	}), h.note)
	huma.Register(api, edit(huma.Operation{
		OperationID: "discard-inbox-order", Method: http.MethodPost, Path: "/inbox/{id}/discard",
		Summary:     "Discard (not an order, duplicated...)",
		Description: "Site orders are rejected in the web order instead.",
		Tags:        tags,
	}), h.discard)
	huma.Register(api, edit(huma.Operation{
		OperationID: "reopen-inbox-order", Method: http.MethodPost, Path: "/inbox/{id}/reopen",
		Summary: "Reopen a discarded order, or one whose sale was cancelled",
		Tags:    tags,
	}), h.reopen)
	huma.Register(api, edit(huma.Operation{
		OperationID: "check-inbox-mail", Method: http.MethodPost, Path: "/inbox/mail/check",
		Summary: "Read the orders mailbox now", Tags: tags,
	}), h.checkMail)
}

func (h *handler) list(ctx context.Context, in *listInput) (*listOutput, error) {
	out := &listOutput{}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		status, source, search := nonEmpty(in.Status), nonEmpty(in.Source), nonEmpty(in.Search)
		var mine *int64
		if in.Mine {
			mine = actor(ctx)
		}
		rows, err := tx.ListInboxOrders(ctx, db.ListInboxOrdersParams{
			Status: status, Source: source, AssignedTo: mine, Search: search,
			MaxRows: in.PageSize, Skip: (in.Page - 1) * in.PageSize,
		})
		if err != nil {
			return err
		}
		total, err := tx.CountInboxOrders(ctx, db.CountInboxOrdersParams{
			Status: status, Source: source, AssignedTo: mine, Search: search,
		})
		if err != nil {
			return err
		}
		out.Body.Total = int64(total)
		out.Body.Items = make([]Order, 0, len(rows))
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, Order{
				ID: r.ID, Source: r.Source, Status: r.Status,
				Customer:   customerRef(r.CustomerID, r.CustomerTradeName, r.CustomerLegalName, nil),
				SenderName: r.SenderName, SenderEmail: r.SenderEmail, SenderPhone: r.SenderPhone,
				Subject: r.Subject, Snippet: oneLine(r.Snippet), WebOrderID: r.WebOrderID,
				SaleID: r.SaleID, SaleNumber: r.SaleNumber, SaleStatus: r.SaleStatus,
				AssignedTo: r.AssignedTo, AssignedName: r.AssignedName, ReceivedAt: r.ReceivedAt,
				AttachmentCnt: r.Attachments, Version: r.Version,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) counters(ctx context.Context, _ *struct{}) (*countersOutput, error) {
	out := &countersOutput{}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		c, err := tx.InboxCounters(ctx, actor(ctx))
		if err != nil {
			return err
		}
		out.Body.New, out.Body.Mine = c.NewCount, c.MineCount
		out.Body.Mail, err = h.mailStatus(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) mailStatus(ctx context.Context, tx postgres.Tx) (MailStatus, error) {
	st := MailStatus{Configured: h.mail.Configured()}
	if h.mail != nil {
		st.Address = h.mail.Config.Address
	}
	if !st.Configured {
		return st, nil
	}
	s, err := tx.GetInboxMailState(ctx)
	if err != nil {
		return st, err
	}
	st.LastCheckedAt, st.LastSuccessAt, st.LastError = s.LastCheckedAt, s.LastSuccessAt, s.LastError
	return st, nil
}

func (h *handler) get(ctx context.Context, in *idInput) (*orderOutput, error) {
	var out Order
	err := h.db.InTx(ctx, func(tx postgres.Tx) (err error) {
		out, err = Load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &orderOutput{Body: out}, nil
}

func (h *handler) attachment(ctx context.Context, in *attachmentInput) (*fileOutput, error) {
	var a db.InboxAttachment
	err := h.db.InTx(ctx, func(tx postgres.Tx) (err error) {
		a, err = tx.GetInboxAttachment(ctx, db.GetInboxAttachmentParams{ID: in.AttachmentID, OrderID: in.ID})
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	// Imagem e PDF abrem no navegador; o resto baixa. Nunca HTML inline.
	disposition := "attachment"
	if strings.HasPrefix(a.ContentType, "image/") || a.ContentType == "application/pdf" {
		disposition = "inline"
	}
	ct := a.ContentType
	if strings.Contains(ct, "html") || strings.Contains(ct, "svg") || strings.Contains(ct, "javascript") {
		ct, disposition = "application/octet-stream", "attachment"
	}
	return &fileOutput{
		ContentType:        ct,
		ContentDisposition: mime.FormatMediaType(disposition, map[string]string{"filename": a.Filename}),
		CacheControl:       "private, max-age=3600",
		Body:               a.Data,
	}, nil
}

func (h *handler) create(ctx context.Context, in *createInput) (*orderOutput, error) {
	form := in.RawBody.Data()
	// O Huma (2.40) só preenche os campos de texto obrigatórios do formulário
	// com arquivos: os opcionais vêm direto do multipart.
	if f := in.RawBody.Form; f != nil {
		get := func(k, cur string) string {
			if cur == "" && len(f.Value[k]) > 0 {
				return f.Value[k][0]
			}
			return cur
		}
		form.CustomerID = get("customerId", form.CustomerID)
		form.SenderName = get("senderName", form.SenderName)
		form.SenderPhone = get("senderPhone", form.SenderPhone)
		form.Body = get("body", form.Body)
	}
	body := strings.TrimSpace(form.Body)
	if len(form.Files) > maxUploadFiles {
		return nil, fieldError("body.files", "too many files (up to 10)", len(form.Files))
	}
	if body == "" && len(form.Files) == 0 {
		return nil, fieldError("body.body", "write what was ordered or attach a photo", "")
	}
	if len([]rune(body)) > maxBodyChars {
		return nil, fieldError("body.body", "text too long", len(body))
	}
	var customerID *int64
	if c := strings.TrimSpace(form.CustomerID); c != "" {
		n, err := strconv.ParseInt(c, 10, 64)
		if err != nil || n < 1 {
			return nil, fieldError("body.customerId", "customer not found", c)
		}
		customerID = &n
	}
	files := make([]File, 0, len(form.Files))
	for _, f := range form.Files {
		data, err := io.ReadAll(io.LimitReader(f, maxAttachmentBytes+1))
		if err != nil {
			return nil, huma.Error400BadRequest("could not read the file")
		}
		if len(data) > maxAttachmentBytes {
			return nil, fieldError("body.files", "file too large (up to 15 MB)", f.Filename)
		}
		ct := f.ContentType
		if ct == "" || ct == "application/octet-stream" {
			if byExt := mime.TypeByExtension(strings.ToLower(filepath.Ext(f.Filename))); byExt != "" {
				ct = byExt
			} else {
				ct = http.DetectContentType(data)
			}
		}
		if i := strings.Index(ct, ";"); i > 0 && !strings.HasPrefix(ct, "text/") {
			ct = strings.TrimSpace(ct[:i])
		}
		files = append(files, File{Filename: cleanFilename(f.Filename), ContentType: ct, Data: data})
	}

	var out Order
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if customerID != nil {
			if _, err := tx.InboxCustomerName(ctx, *customerID); errors.Is(err, pgx.ErrNoRows) {
				return fieldError("body.customerId", "customer not found", *customerID)
			} else if err != nil {
				return err
			}
		}
		user := actor(ctx)
		id, err := tx.CreateInboxOrder(ctx, db.CreateInboxOrderParams{
			Source: form.Source, CustomerID: customerID,
			SenderName: nonEmpty(form.SenderName), SenderPhone: nonEmpty(form.SenderPhone),
			Body: nonEmpty(body), ReceivedAt: time.Now(), CreatedBy: user,
		})
		if err != nil {
			return err
		}
		for _, f := range files {
			if _, err := tx.AddInboxAttachment(ctx, db.AddInboxAttachmentParams{
				OrderID: id, Filename: f.Filename, ContentType: f.ContentType, SizeBytes: int32(len(f.Data)), Data: f.Data,
			}); err != nil {
				return err
			}
		}
		// Quem registrou já está atendendo.
		if user != nil {
			if _, err := tx.SetInboxAssignment(ctx, db.SetInboxAssignmentParams{
				ID: id, Version: 1, Status: StatusInProgress, AssignedTo: user,
			}); err != nil {
				return err
			}
		}
		if err := tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: id, Kind: EventReceived, UserID: user}); err != nil {
			return err
		}
		out, err = Load(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &orderOutput{Body: out}, nil
}

// change trava o pedido, confere a versão e aplica a ação.
func (h *handler) change(ctx context.Context, id int64, version int32, fn func(tx postgres.Tx, o db.LockInboxOrderRow) error) (*orderOutput, error) {
	var out Order
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		o, err := tx.LockInboxOrder(ctx, id)
		if err != nil {
			return err
		}
		if o.Version != version {
			return postgres.StaleError()
		}
		if err := fn(tx, o); err != nil {
			return err
		}
		out, err = Load(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &orderOutput{Body: out}, nil
}

func (h *handler) claim(ctx context.Context, in *versionInput) (*orderOutput, error) {
	return h.change(ctx, in.ID, in.Body.Version, func(tx postgres.Tx, o db.LockInboxOrderRow) error {
		if !open(o.Status) {
			return huma.Error409Conflict("the order is no longer open")
		}
		user := actor(ctx)
		if user != nil && o.AssignedTo != nil && *o.AssignedTo == *user {
			return nil // já é meu
		}
		var note *string
		if o.AssignedTo != nil {
			prev, _ := Load(ctx, tx, o.ID)
			if prev.AssignedName != nil {
				n := "Assumiu de " + *prev.AssignedName
				note = &n
			}
		}
		if _, err := tx.SetInboxAssignment(ctx, db.SetInboxAssignmentParams{
			ID: o.ID, Version: o.Version, Status: StatusInProgress, AssignedTo: user,
		}); err != nil {
			return err
		}
		return tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: o.ID, Kind: EventClaimed, Note: note, UserID: user})
	})
}

func (h *handler) release(ctx context.Context, in *versionInput) (*orderOutput, error) {
	return h.change(ctx, in.ID, in.Body.Version, func(tx postgres.Tx, o db.LockInboxOrderRow) error {
		if o.Status != StatusInProgress {
			return huma.Error409Conflict("nobody is handling this order")
		}
		if _, err := tx.SetInboxAssignment(ctx, db.SetInboxAssignmentParams{ID: o.ID, Version: o.Version, Status: StatusNew}); err != nil {
			return err
		}
		return tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: o.ID, Kind: EventReleased, UserID: actor(ctx)})
	})
}

func (h *handler) setCustomer(ctx context.Context, in *customerInput) (*orderOutput, error) {
	return h.change(ctx, in.ID, in.Body.Version, func(tx postgres.Tx, o db.LockInboxOrderRow) error {
		if o.Status == StatusConverted {
			return huma.Error409Conflict("the order is already a sale")
		}
		if o.WebOrderID != nil { // pedido da área do cliente: decide-se no pedido do site
			return huma.Error409Conflict("a site order always has its customer")
		}
		note := "Cliente removido"
		if c := in.Body.CustomerID; c != nil {
			name, err := tx.InboxCustomerName(ctx, *c)
			if errors.Is(err, pgx.ErrNoRows) {
				return fieldError("body.customerId", "customer not found", *c)
			}
			if err != nil {
				return err
			}
			note = name
		}
		if _, err := tx.SetInboxCustomer(ctx, db.SetInboxCustomerParams{ID: o.ID, Version: o.Version, CustomerID: in.Body.CustomerID}); err != nil {
			return err
		}
		return tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: o.ID, Kind: EventCustomer, Note: &note, UserID: actor(ctx)})
	})
}

func (h *handler) note(ctx context.Context, in *noteInput) (*orderOutput, error) {
	return h.change(ctx, in.ID, in.Body.Version, func(tx postgres.Tx, o db.LockInboxOrderRow) error {
		note := strings.TrimSpace(in.Body.Note)
		if note == "" {
			return fieldError("body.note", "write the note", "")
		}
		if _, err := tx.TouchInboxOrder(ctx, db.TouchInboxOrderParams{ID: o.ID, Version: o.Version}); err != nil {
			return err
		}
		return tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: o.ID, Kind: EventNote, Note: &note, UserID: actor(ctx)})
	})
}

func (h *handler) discard(ctx context.Context, in *discardInput) (*orderOutput, error) {
	return h.change(ctx, in.ID, in.Body.Version, func(tx postgres.Tx, o db.LockInboxOrderRow) error {
		if o.WebOrderID != nil { // pedido da área do cliente: decide-se no pedido do site
			return huma.Error409Conflict("reject the site order in the web orders screen")
		}
		if !open(o.Status) {
			return huma.Error409Conflict("the order is no longer open")
		}
		reason := strings.TrimSpace(in.Body.Reason)
		if reason == "" {
			return fieldError("body.reason", "say why", "")
		}
		if _, err := tx.DiscardInboxOrder(ctx, db.DiscardInboxOrderParams{ID: o.ID, Version: o.Version, Reason: &reason}); err != nil {
			return err
		}
		return tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: o.ID, Kind: EventDiscarded, Note: &reason, UserID: actor(ctx)})
	})
}

func (h *handler) reopen(ctx context.Context, in *versionInput) (*orderOutput, error) {
	return h.change(ctx, in.ID, in.Body.Version, func(tx postgres.Tx, o db.LockInboxOrderRow) error {
		if o.WebOrderID != nil { // pedido da área do cliente: decide-se no pedido do site
			return huma.Error409Conflict("site orders are handled in the web orders screen")
		}
		var note *string
		switch {
		case o.Status == StatusDiscarded:
		case o.Status == StatusConverted && o.SaleStatus != nil && *o.SaleStatus == "cancelled":
			n := "A venda tinha sido cancelada"
			note = &n
		default:
			return huma.Error409Conflict("only a discarded order, or one whose sale was cancelled, can be reopened")
		}
		if _, err := tx.ReopenInboxOrder(ctx, db.ReopenInboxOrderParams{ID: o.ID, Version: o.Version}); err != nil {
			return err
		}
		return tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: o.ID, Kind: EventReopened, Note: note, UserID: actor(ctx)})
	})
}

func (h *handler) checkMail(ctx context.Context, _ *struct{}) (*checkOutput, error) {
	if !h.mail.Configured() {
		return nil, huma.Error409Conflict("the orders mailbox is not configured (ORDERS_IMAP_HOST)")
	}
	out := &checkOutput{}
	n, _ := h.mail.Poll(ctx) // o erro fica gravado e aparece em mail.lastError
	out.Body.Imported = n
	err := h.db.InTx(ctx, func(tx postgres.Tx) (err error) {
		out.Body.Mail, err = h.mailStatus(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Convert liga a venda ao pedido que ela atende (POST /sales com
// inboxOrderId, na mesma transação). O pedido tem de estar aberto; o do site
// se confirma pelo pedido do site (webOrderId).
func Convert(ctx context.Context, tx postgres.Tx, orderID int64, customerID *int64, saleID int64) error {
	o, err := tx.LockInboxOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return fieldError("body.inboxOrderId", "inbox order not found", orderID)
	}
	if err != nil {
		return err
	}
	if o.WebOrderID != nil { // pedido da área do cliente: decide-se no pedido do site
		return fieldError("body.inboxOrderId", "confirm the site order with webOrderId", orderID)
	}
	if !open(o.Status) {
		return huma.Error409Conflict("this order was already handled (sale or discarded)")
	}
	user := actor(ctx)
	if err := tx.ConvertInboxOrder(ctx, db.ConvertInboxOrderParams{ID: o.ID, SaleID: &saleID, CustomerID: customerID, UserID: user}); err != nil {
		return err
	}
	// Proposta ainda "enviada": virou venda, então foi aceita.
	if _, err := tx.AcceptOpenProposalOnSale(ctx, db.AcceptOpenProposalOnSaleParams{InboxOrderID: o.ID, DecidedBy: user}); err != nil {
		return err
	}
	return tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: o.ID, Kind: EventConverted, UserID: user})
}

// Load monta o pedido com anexos e linha do tempo.
func Load(ctx context.Context, tx postgres.Tx, id int64) (Order, error) {
	r, err := tx.GetInboxOrder(ctx, id)
	if err != nil {
		return Order{}, err
	}
	o := Order{
		ID: r.ID, Source: r.Source, Status: r.Status,
		Customer:   customerRef(r.CustomerID, r.CustomerTradeName, r.CustomerLegalName, r.CustomerDocument),
		SenderName: r.SenderName, SenderEmail: r.SenderEmail, SenderPhone: r.SenderPhone, ForwardedBy: r.ForwardedBy,
		Subject: r.Subject, Body: r.Body, WebOrderID: r.WebOrderID, SaleID: r.SaleID, SaleNumber: r.SaleNumber,
		SaleStatus: r.SaleStatus, AssignedTo: r.AssignedTo, AssignedName: r.AssignedName,
		DiscardReason: r.DiscardReason, ReceivedAt: r.ReceivedAt, CreatedByName: r.CreatedByName, Version: r.Version,
		StoreOrderID: r.StoreOrderID,
	}
	atts, err := tx.ListInboxAttachments(ctx, id)
	if err != nil {
		return o, err
	}
	o.Attachments = make([]Attachment, 0, len(atts))
	for _, a := range atts {
		o.Attachments = append(o.Attachments, Attachment{ID: a.ID, Filename: a.Filename, ContentType: a.ContentType, Size: a.SizeBytes})
	}
	o.AttachmentCnt = int32(len(atts))
	if raw, err := tx.GetInboxRequested(ctx, id); err != nil {
		return o, err
	} else if len(raw) > 0 {
		var rq Requester
		if json.Unmarshal(raw, &rq) == nil && (rq.Company != "" || rq.Name != "") {
			o.Requester = &rq
		}
	}

	events, err := tx.ListInboxEvents(ctx, id)
	if err != nil {
		return o, err
	}
	o.Timeline = make([]TimelineItem, 0, len(events)+4)
	for _, e := range events {
		o.Timeline = append(o.Timeline, TimelineItem{At: e.CreatedAt, Kind: e.Kind, Note: e.Note, User: e.UserName})
	}
	if r.SaleID != nil {
		if err := saleTimeline(ctx, tx, *r.SaleID, &o.Timeline); err != nil {
			return o, err
		}
	}
	sortTimeline(o.Timeline)
	return o, nil
}

// saleTimeline: o que aconteceu com a venda depois que o pedido virou venda.
func saleTimeline(ctx context.Context, tx postgres.Tx, saleID int64, out *[]TimelineItem) error {
	changes, err := tx.ListSaleStatusChanges(ctx, saleID)
	if err != nil {
		return err
	}
	for _, c := range changes {
		switch c.Status {
		case "separated", "delivered", "cancelled", "confirmed":
			*out = append(*out, TimelineItem{At: c.OccurredAt, Kind: "sale_" + c.Status, User: c.UserName})
		}
	}
	invoices, err := tx.ListSaleInvoicesForTimeline(ctx, saleID)
	if err != nil {
		return err
	}
	for _, inv := range invoices {
		name := "NF-e"
		if inv.Model == 65 {
			name = "NFC-e"
		}
		if inv.Number != nil {
			name += fmt.Sprintf(" nº %d", *inv.Number)
		}
		if inv.AuthorizedAt != nil {
			n := name
			*out = append(*out, TimelineItem{At: *inv.AuthorizedAt, Kind: "invoice_authorized", Note: &n})
		}
		if inv.Status == "cancelled" {
			n := name
			*out = append(*out, TimelineItem{At: inv.UpdatedAt, Kind: "invoice_cancelled", Note: &n})
		}
	}
	return nil
}

func sortTimeline(t []TimelineItem) {
	for i := 1; i < len(t); i++ {
		for j := i; j > 0 && t[j].At.Before(t[j-1].At); j-- {
			t[j], t[j-1] = t[j-1], t[j]
		}
	}
}

// ---------------------------------------------------------------------------
// Auxiliares
// ---------------------------------------------------------------------------

func open(status string) bool { return status == StatusNew || status == StatusInProgress }

func customerRef(id *int64, trade, legal, document *string) *CustomerRef {
	if id == nil {
		return nil
	}
	c := &CustomerRef{ID: *id, Document: document}
	switch {
	case trade != nil && *trade != "":
		c.Name = *trade
	case legal != nil:
		c.Name = *legal
	}
	return c
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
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
	if errors.Is(err, pgx.ErrNoRows) {
		return huma.Error404NotFound("inbox order not found")
	}
	return err
}
