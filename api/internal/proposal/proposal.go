// Package proposal é a proposta de preços: a resposta do comercial a um
// pedido da caixa de entrada, inclusive de quem ainda não é cliente (e por
// isso não vê preço nenhum no site). Cada envio é uma versão nova; a anterior
// fica guardada. A última pode ser aceita (o cliente confirmou) ou perdida
// (com o motivo), e tudo entra na linha do tempo do pedido até virar venda.
//
// O preço só sai para quem pediu, por decisão de uma pessoa: a proposta vai
// por e-mail para o endereço do pedido (ou o vendedor copia o texto para o
// WhatsApp). Nada abre o catálogo de preços.
package proposal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/mail"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/portal"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// Motivos de proposta perdida.
var lostReasons = map[string]string{
	"price":            "Preço",
	"delivery":         "Prazo ou entrega",
	"no_answer":        "Cliente não respondeu",
	"bought_elsewhere": "Comprou de outro",
	"no_stock":         "Faltou mercadoria",
	"other":            "Outro motivo",
}

// ---------------------------------------------------------------------------
// Tipos da API
// ---------------------------------------------------------------------------

// ProposalItem: uma linha da proposta.
type ProposalItem struct {
	ProductID   int64             `json:"productId"`
	ProductName string            `json:"productName"`
	Line        string            `json:"line" enum:"conventional,select"`
	UnitKind    string            `json:"unitKind" enum:"stock,kg,packaging"`
	PackagingID *int64            `json:"packagingId"`
	UnitLabel   string            `json:"unitLabel"`
	Quantity    quantity.Quantity `json:"quantity"`
	UnitPrice   money.Money       `json:"unitPrice"`
	Total       money.Money       `json:"total"`
}

// Proposal: uma versão da proposta.
type Proposal struct {
	ID              int64          `json:"id"`
	InboxOrderID    int64          `json:"inboxOrderId"`
	Version         int32          `json:"version"`
	Status          string         `json:"status" enum:"sent,superseded,accepted,lost"`
	Expired         bool           `json:"expired" doc:"Sent and past its validity without an answer"`
	RecipientName   *string        `json:"recipientName"`
	RecipientEmail  *string        `json:"recipientEmail"`
	EmailedTo       *string        `json:"emailedTo" doc:"Where the email went (empty: sent by WhatsApp or phone)"`
	ValidUntil      string         `json:"validUntil" format:"date"`
	DeliveryMode    string         `json:"deliveryMode" enum:"pickup,delivery"`
	Freight         money.Money    `json:"freight"`
	PaymentTermID   *int64         `json:"paymentTermId"`
	PaymentTermName *string        `json:"paymentTermName"`
	Notes           *string        `json:"notes"`
	Subtotal        money.Money    `json:"subtotal"`
	Total           money.Money    `json:"total"`
	Items           []ProposalItem `json:"items"`
	LostReason      *string        `json:"lostReason" enum:"price,delivery,no_answer,bought_elsewhere,no_stock,other"`
	DecisionNote    *string        `json:"decisionNote"`
	DecidedBy       *string        `json:"decidedBy"`
	DecidedAt       *time.Time     `json:"decidedAt"`
	CreatedBy       *string        `json:"createdBy"`
	CreatedAt       time.Time      `json:"createdAt"`
	Text            string         `json:"text" doc:"The proposal as plain text (to paste on WhatsApp)"`
}

// ProposalDraftItem: uma linha sugerida para a proposta nova.
type ProposalDraftItem struct {
	ProductID   int64             `json:"productId"`
	ProductName string            `json:"productName"`
	Line        string            `json:"line" enum:"conventional,select"`
	UnitKind    string            `json:"unitKind" enum:"stock,kg,packaging"`
	PackagingID *int64            `json:"packagingId"`
	Quantity    quantity.Quantity `json:"quantity"`
	UnitPrice   *money.Money      `json:"unitPrice" doc:"Suggested: customer table or daily price; null = no price today"`
}

// ProposalDraft: o ponto de partida de uma proposta (a anterior, ou o que foi pedido).
type ProposalDraft struct {
	From           string              `json:"from" enum:"previous,requested,empty"`
	Items          []ProposalDraftItem `json:"items"`
	RecipientName  *string             `json:"recipientName"`
	RecipientEmail *string             `json:"recipientEmail"`
	ValidUntil     string              `json:"validUntil" format:"date"`
	DeliveryMode   string              `json:"deliveryMode" enum:"pickup,delivery"`
	Notes          *string             `json:"notes"`
	// Itens do texto do pedido que não foram achados no cadastro (o vendedor lança à mão).
	NotFound []string `json:"notFound"`
}

type orderInput struct {
	ID int64 `path:"id" minimum:"1"`
}

type listOutput struct {
	Body struct {
		Items []Proposal `json:"items"`
	}
}

type draftOutput struct{ Body ProposalDraft }

// ProposalItemInput: uma linha da proposta a enviar.
type ProposalItemInput struct {
	ProductID   int64             `json:"productId" minimum:"1"`
	Line        string            `json:"line,omitempty" enum:"conventional,select"`
	UnitKind    string            `json:"unitKind" enum:"stock,kg,packaging"`
	PackagingID *int64            `json:"packagingId,omitempty" minimum:"1"`
	Quantity    quantity.Quantity `json:"quantity"`
	UnitPrice   money.Money       `json:"unitPrice"`
}

type sendInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Items         []ProposalItemInput `json:"items" minItems:"1" maxItems:"200"`
		ValidUntil    string              `json:"validUntil" format:"date"`
		DeliveryMode  string              `json:"deliveryMode" enum:"pickup,delivery"`
		Freight       money.Money         `json:"freight,omitempty"`
		PaymentTermID *int64              `json:"paymentTermId,omitempty" minimum:"1"`
		Notes         *string             `json:"notes,omitempty" maxLength:"1000"`
		RecipientName *string             `json:"recipientName,omitempty" maxLength:"120"`
		// E-mail para onde mandar (vazio: só gravar, o vendedor manda pelo WhatsApp).
		Email *string `json:"email,omitempty" format:"email" maxLength:"150"`
	}
}

type proposalOutput struct{ Body Proposal }

type decideInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Note *string `json:"note,omitempty" maxLength:"500"`
	}
}

type loseInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Reason string  `json:"reason" enum:"price,delivery,no_answer,bought_elsewhere,no_stock,other"`
		Note   *string `json:"note,omitempty" maxLength:"500"`
	}
}

// Options: o que as rotas precisam.
type Options struct {
	DB     postgres.DB
	Emails auth.EmailQueue
}

// Register adiciona as rotas (ver: sales.view; fazer: sales.edit).
func Register(api huma.API, opts Options) {
	h := &handler{opts: opts}
	tags := []string{"Proposals"}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-proposals", Method: http.MethodGet, Path: "/inbox/{id}/proposals",
		Summary: "The price proposals of an order received (newest version first)", Tags: tags,
	}, auth.SalesView), h.list)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "proposal-draft", Method: http.MethodGet, Path: "/inbox/{id}/proposal-draft",
		Summary:     "Starting point for a new proposal",
		Description: "The last proposal (to revise it) or what was requested on the site form, with suggested prices for today.",
		Tags:        tags,
	}, auth.SalesEdit), h.draft)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "send-proposal", Method: http.MethodPost, Path: "/inbox/{id}/proposals",
		Summary:     "Send a price proposal (a new version replaces the open one)",
		Description: "With email, it goes to that address now; without it, it is only recorded (the seller sends the text on WhatsApp).",
		Tags:        tags, DefaultStatus: http.StatusCreated,
	}, auth.SalesEdit), h.send)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "accept-proposal", Method: http.MethodPost, Path: "/proposals/{id}/accept",
		Summary: "The customer accepted: the sale is launched from it", Tags: tags,
	}, auth.SalesEdit), h.accept)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "lose-proposal", Method: http.MethodPost, Path: "/proposals/{id}/lose",
		Summary: "The proposal did not close (reason); the order is discarded", Tags: tags,
	}, auth.SalesEdit), h.lose)
}

type handler struct{ opts Options }

func (h *handler) list(ctx context.Context, in *orderInput) (*listOutput, error) {
	out := &listOutput{}
	err := h.opts.DB.InReadTx(ctx, func(tx postgres.Tx) error {
		if _, err := tx.GetInboxOrder(ctx, in.ID); err != nil {
			return notFound(err)
		}
		var err error
		out.Body.Items, err = List(ctx, tx, in.ID)
		return err
	})
	return out, err
}

// List: as propostas do pedido, da mais nova para a mais antiga.
func List(ctx context.Context, tx postgres.Tx, inboxID int64) ([]Proposal, error) {
	rows, err := tx.ListProposals(ctx, inboxID)
	if err != nil {
		return nil, err
	}
	items, err := tx.ListProposalItems(ctx, inboxID)
	if err != nil {
		return nil, err
	}
	byProposal := map[int64][]ProposalItem{}
	for _, it := range items {
		byProposal[it.ProposalID] = append(byProposal[it.ProposalID], ProposalItem{
			ProductID: it.ProductID, ProductName: price.ProductName(it.ProductName, it.ProductVariety, it.ProductGrade),
			Line: it.Line, UnitKind: it.UnitKind, PackagingID: it.PackagingID, UnitLabel: it.UnitLabel,
			Quantity: it.Quantity, UnitPrice: it.UnitPrice, Total: it.Total,
		})
	}
	company, err := portal.CompanyName(ctx, tx)
	if err != nil {
		return nil, err
	}
	today := price.Today()
	out := make([]Proposal, 0, len(rows))
	for _, r := range rows {
		reason := r.LostReason
		p := Proposal{
			ID: r.ID, InboxOrderID: r.InboxOrderID, Version: r.Version, Status: r.Status,
			Expired:       r.Status == "sent" && r.ValidUntil.Before(today),
			RecipientName: r.RecipientName, RecipientEmail: r.RecipientEmail, EmailedTo: r.EmailedTo,
			ValidUntil: r.ValidUntil.Format("2006-01-02"), DeliveryMode: r.DeliveryMode, Freight: r.Freight,
			PaymentTermID: r.PaymentTermID, PaymentTermName: r.PaymentTermName, Notes: r.Notes,
			Subtotal: r.Subtotal, Total: r.Total, Items: byProposal[r.ID], LostReason: reason,
			DecisionNote: r.DecisionNote, DecidedBy: r.DecidedByName, DecidedAt: r.DecidedAt,
			CreatedBy: r.CreatedByName, CreatedAt: r.CreatedAt,
		}
		if p.Items == nil {
			p.Items = []ProposalItem{}
		}
		p.Text = Text(p, company)
		out = append(out, p)
	}
	return out, nil
}

// ProposalRequested: o mix pedido no formulário do site (guardado no pedido).
type ProposalRequested struct {
	Company string `json:"company"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Phone   string `json:"phone"`
	Items   []struct {
		ProductID int64  `json:"productId"`
		Select    bool   `json:"select"`
		Quantity  int64  `json:"quantity"`
		Unit      string `json:"unit"`
	} `json:"items"`
}

func (h *handler) draft(ctx context.Context, in *orderInput) (*draftOutput, error) {
	var out ProposalDraft
	err := h.opts.DB.InReadTx(ctx, func(tx postgres.Tx) error {
		o, err := tx.GetInboxOrder(ctx, in.ID)
		if err != nil {
			return notFound(err)
		}
		today := price.Today()
		out = ProposalDraft{From: "empty", Items: []ProposalDraftItem{}, NotFound: []string{}, ValidUntil: today.AddDate(0, 0, 1).Format("2006-01-02"), DeliveryMode: "pickup",
			RecipientName: o.SenderName, RecipientEmail: o.SenderEmail}
		var table *db.PriceTable
		if o.CustomerID != nil {
			c, err := tx.GetCustomer(ctx, *o.CustomerID)
			if err != nil {
				return err
			}
			if table, err = price.LoadTable(ctx, tx, c.Customer.PriceTableID); err != nil {
				return err
			}
		}
		quote := func(productID int64, line, kind string, pk *int64) (*money.Money, error) {
			q, err := price.ProductQuotes(ctx, tx, productID, table, today, line)
			if err != nil {
				return nil, err
			}
			return q[price.Key(kind, pk)].Price, nil
		}
		add := func(productID int64, line, kind string, pk *int64, qty quantity.Quantity) error {
			prod, err := tx.GetSaleProduct(ctx, productID)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && !prod.Active) {
				return nil // saiu do cadastro: o vendedor vê no texto do pedido
			}
			if err != nil {
				return err
			}
			if kind == "kg" && !prod.SellsByWeight && prod.StockUnit != "kg" {
				kind = "stock"
			}
			if line == price.LineSelect && !prod.SelectEligible {
				line = price.LineConventional
			}
			p, err := quote(productID, line, kind, pk)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, ProposalDraftItem{
				ProductID: productID, ProductName: price.ProductName(prod.Name, prod.Variety, prod.Grade),
				Line: line, UnitKind: kind, PackagingID: pk, Quantity: qty, UnitPrice: p,
			})
			return nil
		}

		// Revisar: parte da última proposta (com o preço de hoje sugerido de novo
		// só onde ela não tinha preço; o resto fica como foi enviado).
		props, err := List(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		if len(props) > 0 {
			last := props[0]
			out.From, out.ValidUntil, out.DeliveryMode, out.Notes = "previous", today.AddDate(0, 0, 1).Format("2006-01-02"), last.DeliveryMode, last.Notes
			if last.RecipientName != nil {
				out.RecipientName = last.RecipientName
			}
			if last.RecipientEmail != nil {
				out.RecipientEmail = last.RecipientEmail
			}
			for _, it := range last.Items {
				p := it.UnitPrice
				out.Items = append(out.Items, ProposalDraftItem{ProductID: it.ProductID, ProductName: it.ProductName, Line: it.Line,
					UnitKind: it.UnitKind, PackagingID: it.PackagingID, Quantity: it.Quantity, UnitPrice: &p})
			}
			return nil
		}
		raw, err := tx.GetInboxRequested(ctx, in.ID)
		if err != nil {
			return err
		}
		if len(raw) > 0 {
			var r ProposalRequested
			if err := json.Unmarshal(raw, &r); err == nil {
				for _, it := range r.Items {
					line, kind := price.LineConventional, "stock"
					if it.Select {
						line = price.LineSelect
					}
					if it.Unit == "kg" {
						kind = "kg"
					}
					qty := quantity.Quantity(max(it.Quantity, 1) * int64(quantity.One))
					if err := add(it.ProductID, line, kind, nil, qty); err != nil {
						return err
					}
				}
				if len(out.Items) > 0 {
					out.From = "requested"
				}
			}
		}
		// Pedido do site anterior ao mix guardado: lê o mix do próprio texto
		// ("- 3 caixas de Tomate · Faisão Select"), achando o produto pelo nome.
		if len(out.Items) == 0 && o.Body != nil {
			lines := ParseMix(*o.Body)
			if len(lines) > 0 {
				names, err := tx.ListActiveProductNames(ctx)
				if err != nil {
					return err
				}
				byName := map[string]int64{}
				for _, n := range names {
					byName[normName(price.ProductName(n.Name, n.Variety, n.Grade))] = n.ID
				}
				for _, l := range lines {
					id, ok := byName[normName(l.Name)]
					if !ok {
						out.NotFound = append(out.NotFound, fmt.Sprintf("%d × %s", l.Quantity, l.Name))
						continue // nome que não está no cadastro: o vendedor lança à mão
					}
					line, kind := price.LineConventional, "stock"
					if l.Select {
						line = price.LineSelect
					}
					if l.Kg {
						kind = "kg"
					}
					if err := add(id, line, kind, nil, quantity.Quantity(l.Quantity*int64(quantity.One))); err != nil {
						return err
					}
				}
				if len(out.Items) > 0 {
					out.From = "requested"
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &draftOutput{Body: out}, nil
}

func (h *handler) send(ctx context.Context, in *sendInput) (*proposalOutput, error) {
	b := in.Body
	validUntil, err := time.Parse("2006-01-02", b.ValidUntil)
	if err != nil {
		return nil, fieldError("body.validUntil", "invalid date", b.ValidUntil)
	}
	if validUntil.Before(price.Today()) {
		return nil, fieldError("body.validUntil", "the validity is already past", b.ValidUntil)
	}
	if b.DeliveryMode == "pickup" && b.Freight != 0 {
		return nil, fieldError("body.freight", "pickup has no freight", b.Freight)
	}
	var out Proposal
	err = h.opts.DB.InTx(ctx, func(tx postgres.Tx) error {
		o, err := tx.LockInboxOrder(ctx, in.ID)
		if err != nil {
			return notFound(err)
		}
		if o.WebOrderID != nil {
			return huma.Error409Conflict("an order from the customer area already has prices: confirm it in the web orders screen")
		}
		if o.Status != "new" && o.Status != "in_progress" {
			return huma.Error409Conflict("the order is not open (reopen it in the inbox first)")
		}
		if b.PaymentTermID != nil {
			if _, err := tx.GetPaymentTerm(ctx, *b.PaymentTermID); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fieldError("body.paymentTermId", "payment term not found", *b.PaymentTermID)
				}
				return err
			}
		}
		// Itens: os mesmos cálculos e rótulos da venda.
		type line struct {
			p     db.AddProposalItemParams
			total money.Money
		}
		var lines []line
		subtotal := money.Money(0)
		for i, it := range b.Items {
			loc := fmt.Sprintf("body.items[%d].", i)
			prod, err := tx.GetSaleProduct(ctx, it.ProductID)
			if errors.Is(err, pgx.ErrNoRows) {
				return fieldError(loc+"productId", "product not found", it.ProductID)
			}
			if err != nil {
				return err
			}
			if !prod.Active {
				return fieldError(loc+"productId", "this product is inactive", it.ProductID)
			}
			ln := it.Line
			if ln == "" {
				ln = price.LineConventional
			}
			if ln == price.LineSelect && !prod.SelectEligible {
				return fieldError(loc+"line", "this product is not Faisão Select eligible", it.ProductID)
			}
			if !it.Quantity.IsPositive() {
				return fieldError(loc+"quantity", "must be greater than zero", it.Quantity)
			}
			if it.UnitPrice.IsNegative() {
				return fieldError(loc+"unitPrice", "cannot be negative", it.UnitPrice)
			}
			if (it.UnitKind == "packaging") != (it.PackagingID != nil) {
				return fieldError(loc+"packagingId", "packagingId goes with unitKind packaging", it.PackagingID)
			}
			label := price.UnitName(prod.StockUnit)
			switch it.UnitKind {
			case "kg":
				if !prod.SellsByWeight && prod.StockUnit != "kg" {
					return fieldError(loc+"unitKind", "this product is not sold by weight", it.UnitKind)
				}
				label = "kg"
			case "packaging":
				pk, err := tx.GetSalePackaging(ctx, *it.PackagingID)
				if errors.Is(err, pgx.ErrNoRows) || (err == nil && pk.ProductID != prod.ID) {
					return fieldError(loc+"packagingId", "packaging not found for this product", *it.PackagingID)
				}
				if err != nil {
					return err
				}
				label = pk.Name
			}
			total, err := it.UnitPrice.Times(it.Quantity)
			if err != nil {
				return fieldError(loc+"quantity", err.Error(), it.Quantity)
			}
			subtotal = subtotal.Add(total)
			lines = append(lines, line{p: db.AddProposalItemParams{
				Position: int16(i + 1), ProductID: prod.ID, Line: ln, UnitKind: it.UnitKind, PackagingID: it.PackagingID,
				UnitLabel: label, Quantity: it.Quantity, UnitPrice: it.UnitPrice, Total: total,
			}, total: total})
		}
		by := actor(ctx)
		if err := tx.SupersedeOpenProposal(ctx, in.ID); err != nil {
			return err
		}
		version, err := tx.NextProposalVersion(ctx, in.ID)
		if err != nil {
			return err
		}
		var email *string
		if b.Email != nil && strings.TrimSpace(*b.Email) != "" {
			e := auth.NormalizeEmail(*b.Email)
			email = &e
		}
		name := trimmed(b.RecipientName)
		id, err := tx.CreateProposal(ctx, db.CreateProposalParams{
			InboxOrderID: in.ID, Version: version, CustomerID: o.CustomerID, RecipientName: name, RecipientEmail: email,
			ValidUntil: validUntil, DeliveryMode: b.DeliveryMode, Freight: b.Freight, PaymentTermID: b.PaymentTermID,
			Notes: trimmed(b.Notes), Subtotal: subtotal, Total: subtotal.Add(b.Freight), EmailedTo: email, CreatedBy: by,
		})
		if err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23505" {
				return huma.Error409Conflict("this order already has an accepted proposal")
			}
			return err
		}
		for _, l := range lines {
			l.p.ProposalID = id
			if err := tx.AddProposalItem(ctx, l.p); err != nil {
				return err
			}
		}
		// Quem responde fica com o pedido (se ainda ninguém pegou).
		if o.Status == "new" && by != nil {
			if _, err := tx.SetInboxAssignment(ctx, db.SetInboxAssignmentParams{ID: o.ID, Version: o.Version, Status: "in_progress", AssignedTo: by}); err != nil {
				return err
			}
		}
		props, err := List(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		out = props[0]
		note := fmt.Sprintf("Proposta %d.%d · %s · válida até %s", in.ID, version, brl(out.Total), dmy(out.ValidUntil))
		if email != nil {
			note += " · e-mail para " + *email
		}
		if err := tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: in.ID, Kind: "proposal_sent", Note: &note, UserID: by}); err != nil {
			return err
		}
		if email != nil {
			if h.opts.Emails == nil {
				return huma.Error503ServiceUnavailable("email sending is not configured; send the text by WhatsApp")
			}
			if err := h.mail(ctx, tx, out, *email); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &proposalOutput{Body: out}, nil
}

func (h *handler) mail(ctx context.Context, tx postgres.Tx, p Proposal, to string) error {
	company, err := portal.CompanyName(ctx, tx)
	if err != nil {
		return err
	}
	type row struct{ Name, Qty, Unit, Price, Total string }
	var rows []row
	for _, it := range p.Items {
		rows = append(rows, row{it.ProductName + selectTag(it.Line), it.Quantity.Format(), plural(it.UnitLabel, it.Quantity), brl(it.UnitPrice), brl(it.Total)})
	}
	name := ""
	if p.RecipientName != nil {
		name = *p.RecipientName
	}
	data := map[string]any{
		"Name": name, "Company": company, "Number": fmt.Sprintf("%d.%d", p.InboxOrderID, p.Version),
		"Items": rows, "Subtotal": brl(p.Subtotal), "Freight": brl(p.Freight), "HasFreight": p.Freight != 0,
		"Total": brl(p.Total), "ValidUntil": dmy(p.ValidUntil),
		"Delivery": map[bool]string{true: "Entrega no seu endereço", false: "Retirada no box"}[p.DeliveryMode == "delivery"],
		"Payment":  deref(p.PaymentTermName), "Notes": deref(p.Notes),
	}
	msg, err := mail.Render("proposal", to, name, data)
	if err != nil {
		return err
	}
	return h.opts.Emails.EnqueueEmail(ctx, tx.Raw, msg)
}

func (h *handler) accept(ctx context.Context, in *decideInput) (*proposalOutput, error) {
	return h.decide(ctx, in.ID, "accepted", nil, in.Body.Note)
}

func (h *handler) lose(ctx context.Context, in *loseInput) (*proposalOutput, error) {
	return h.decide(ctx, in.ID, "lost", &in.Body.Reason, in.Body.Note)
}

func (h *handler) decide(ctx context.Context, id int64, status string, reason, note *string) (*proposalOutput, error) {
	var out Proposal
	err := h.opts.DB.InTx(ctx, func(tx postgres.Tx) error {
		p, err := tx.LockProposal(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return huma.Error404NotFound("proposal not found")
		}
		if err != nil {
			return err
		}
		if p.Status != "sent" {
			return huma.Error409Conflict("only the open proposal can be accepted or lost")
		}
		o, err := tx.LockInboxOrder(ctx, p.InboxOrderID)
		if err != nil {
			return err
		}
		if o.Status != "new" && o.Status != "in_progress" {
			return huma.Error409Conflict("the order is not open")
		}
		by := actor(ctx)
		n := trimmed(note)
		if _, err := tx.DecideProposal(ctx, db.DecideProposalParams{ID: id, Status: status, LostReason: reason, DecisionNote: n, DecidedBy: by}); err != nil {
			return err
		}
		label := fmt.Sprintf("Proposta %d.%d aceita", p.InboxOrderID, p.Version)
		kind := "proposal_accepted"
		if status == "lost" {
			kind = "proposal_lost"
			label = fmt.Sprintf("Proposta %d.%d perdida · %s", p.InboxOrderID, p.Version, lostReasons[*reason])
		}
		if n != nil {
			label += " · " + *n
		}
		if err := tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: o.ID, Kind: kind, Note: &label, UserID: by}); err != nil {
			return err
		}
		if status == "lost" { // o pedido sai dos abertos, com o motivo
			r := "Proposta perdida: " + lostReasons[*reason]
			if n != nil {
				r += " · " + *n
			}
			if _, err := tx.DiscardInboxOrder(ctx, db.DiscardInboxOrderParams{ID: o.ID, Version: o.Version, Reason: &r}); err != nil {
				return err
			}
		}
		props, err := List(ctx, tx, p.InboxOrderID)
		if err != nil {
			return err
		}
		for _, x := range props {
			if x.ID == id {
				out = x
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &proposalOutput{Body: out}, nil
}

// Text: a proposta em texto, para colar no WhatsApp.
func Text(p Proposal, company string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*%s · Proposta %d.%d*\n", company, p.InboxOrderID, p.Version)
	if p.RecipientName != nil {
		fmt.Fprintf(&b, "Para: %s\n", *p.RecipientName)
	}
	b.WriteString("\n")
	for _, it := range p.Items {
		fmt.Fprintf(&b, "• %s %s de %s%s — %s (%s cada)\n", it.Quantity.Format(), plural(it.UnitLabel, it.Quantity), it.ProductName, selectTag(it.Line), brl(it.Total), brl(it.UnitPrice))
	}
	b.WriteString("\n")
	if p.Freight != 0 {
		fmt.Fprintf(&b, "Subtotal: %s\nFrete: %s\n", brl(p.Subtotal), brl(p.Freight))
	}
	fmt.Fprintf(&b, "*Total: %s*\n", brl(p.Total))
	if p.DeliveryMode == "delivery" {
		b.WriteString("Entrega no seu endereço\n")
	} else {
		b.WriteString("Retirada no box\n")
	}
	if p.PaymentTermName != nil {
		fmt.Fprintf(&b, "Pagamento: %s\n", *p.PaymentTermName)
	}
	fmt.Fprintf(&b, "Válida até %s.\n", dmy(p.ValidUntil))
	if p.Notes != nil {
		fmt.Fprintf(&b, "\n%s\n", *p.Notes)
	}
	return strings.TrimRight(b.String(), "\n")
}

// MixLine: uma linha do mix escrito no texto do pedido do site.
type MixLine struct {
	Quantity int64
	Kg       bool
	Name     string
	Select   bool
}

var mixLine = regexp.MustCompile(`^-\s*(\d+)\s+(\S+)\s+de\s+(.+?)(\s+·\s+Faisão Select)?\s*$`)

// ParseMix lê as linhas "- 3 caixas de Tomate" depois de "Mix de interesse:".
func ParseMix(body string) []MixLine {
	var out []MixLine
	in := false
	for _, raw := range strings.Split(body, "\n") {
		l := strings.TrimSpace(raw)
		if strings.HasPrefix(l, "Mix de interesse") {
			in = true
			continue
		}
		if !in {
			continue
		}
		if l == "" || !strings.HasPrefix(l, "-") {
			if len(out) > 0 {
				break
			}
			continue
		}
		m := mixLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		q, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || q < 1 || q > 99999 {
			continue
		}
		unit := strings.ToLower(m[2])
		out = append(out, MixLine{Quantity: q, Kg: strings.HasPrefix(unit, "quilo"), Name: m[3], Select: m[4] != ""})
	}
	return out
}

// normName: compara nomes sem acento, caixa ou espaços repetidos.
func normName(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	r := strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ü", "u", "ç", "c", "(", "", ")", "")
	return strings.Join(strings.Fields(r.Replace(s)), " ")
}

// dmy: "2026-12-19" → "19/12/2026".
func dmy(iso string) string {
	if t, err := time.Parse("2006-01-02", iso); err == nil {
		return t.Format("02/01/2006")
	}
	return iso
}

// plural: "caixa" → "caixas" quando não é 1 (os nomes da unidade de
// estoque; embalagem e "kg" ficam como estão).
func plural(label string, q quantity.Quantity) string {
	if q == quantity.One {
		return label
	}
	switch label {
	case "caixa", "unidade", "bandeja", "dúzia", "maço", "saco", "pacote", "pote", "lata", "engradado", "fardo":
		return label + "s"
	}
	return label
}

func selectTag(line string) string {
	if line == price.LineSelect {
		return " (Faisão Select)"
	}
	return ""
}

func brl(m money.Money) string { return m.Format() }

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return huma.Error404NotFound("order not found")
	}
	return err
}

func fieldError(location, msg string, v any) error {
	return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: location, Message: msg, Value: v})
}

func actor(ctx context.Context) *int64 {
	if s, ok := auth.FromContext(ctx); ok {
		return &s.UserID
	}
	return nil
}
