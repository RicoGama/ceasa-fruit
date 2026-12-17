// Package signup é o pedido de acesso à área do cliente feito no site por
// quem ainda não tem login. Nada é liberado sozinho (pode ser um concorrente
// querendo ver os preços): o box busca o pedido na VPS, confere se o CPF/CNPJ
// já está no cadastro e o comercial aprova ou recusa.
//
//   - Aprovar um CPF/CNPJ que já é cliente: cria o acesso para esse cliente.
//   - Aprovar um CPF/CNPJ novo: cria o cliente (sobre a pessoa, se ela já
//     existir como fornecedor) e o acesso.
//
// Nos dois casos sai o convite por e-mail, com o link para criar a senha no
// site. Recusar manda um aviso genérico (o motivo fica só no sistema).
package signup

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/document"
	"github.com/RicoGama/ceasa-fruit/api/internal/mail"
	"github.com/RicoGama/ceasa-fruit/api/internal/party"
	"github.com/RicoGama/ceasa-fruit/api/internal/portal"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// SiteSignup: o pedido como chega da VPS.
type SiteSignup struct {
	ID           string    `json:"id"`
	PersonType   string    `json:"personType"`
	Document     string    `json:"document"`
	LegalName    string    `json:"legalName"`
	TradeName    string    `json:"tradeName"`
	ContactName  string    `json:"contactName"`
	Email        string    `json:"email"`
	Phone        string    `json:"phone"`
	City         string    `json:"city"`
	BusinessType string    `json:"businessType"`
	Message      string    `json:"message"`
	CreatedAt    time.Time `json:"createdAt"`
}

// Save grava o pedido vindo do site, já com o que o cadastro tem daquele
// CPF/CNPJ. false = já tinha entrado. Pedido com documento inválido é
// ignorado (o site já confere; aqui é só defesa).
func Save(ctx context.Context, tx postgres.Tx, s SiteSignup) (bool, error) {
	doc := document.Normalize(s.Document)
	email := auth.NormalizeEmail(s.Email)
	if s.ID == "" || !document.IsValid(doc) || email == "" || strings.TrimSpace(s.LegalName) == "" {
		return false, nil
	}
	personType := "company"
	if len(doc) == 11 {
		personType = "individual"
	}
	var partyID, customerID *int64
	p, err := tx.GetPartyByDocument(ctx, &doc)
	switch {
	case err == nil:
		partyID = &p.Party.ID
		if p.IsCustomer {
			customerID = &p.Party.ID
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return false, err
	}
	requested := s.CreatedAt
	if requested.IsZero() {
		requested = time.Now()
	}
	contact := strings.TrimSpace(s.ContactName)
	if contact == "" {
		contact = strings.TrimSpace(s.LegalName)
	}
	_, err = tx.CreatePortalSignup(ctx, db.CreatePortalSignupParams{
		SiteID: s.ID, PersonType: personType, Document: doc,
		LegalName: cut(s.LegalName, 150), TradeName: opt(s.TradeName, 150), ContactName: cut(contact, 120),
		Email: email, Phone: opt(s.Phone, 20), City: opt(s.City, 80), BusinessType: opt(s.BusinessType, 60),
		Message: opt(s.Message, 1000), PartyID: partyID, CustomerID: customerID, RequestedAt: requested,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // já entrou
	}
	return err == nil, err
}

// ---------------------------------------------------------------------------
// Tipos da API
// ---------------------------------------------------------------------------

// Signup: um pedido de acesso como a tela mostra.
type Signup struct {
	ID           int64   `json:"id"`
	Status       string  `json:"status" enum:"pending,approved,rejected"`
	PersonType   string  `json:"personType" enum:"individual,company"`
	Document     string  `json:"document"`
	LegalName    string  `json:"legalName"`
	TradeName    *string `json:"tradeName"`
	ContactName  string  `json:"contactName"`
	Email        string  `json:"email"`
	Phone        *string `json:"phone"`
	City         *string `json:"city"`
	BusinessType *string `json:"businessType"`
	Message      *string `json:"message"`
	// O que o cadastro tem deste CPF/CNPJ.
	Known        string  `json:"known" enum:"customer,supplier,new" doc:"customer = already a customer; supplier = the person exists only as supplier; new = not in the database"`
	PartyID      *int64  `json:"partyId"`
	CustomerID   *int64  `json:"customerId"`
	CustomerName *string `json:"customerName"`
	// O e-mail do pedido é o do cadastro do cliente (ou de um contato)?
	EmailMatches bool `json:"emailMatches" doc:"Only for known customers: the email is the one in the customer record or one of its contacts"`
	EmailTaken   bool `json:"emailTaken" doc:"There is already a portal account with this email"`
	// Outros pedidos com o mesmo CPF/CNPJ.
	SameDocument int        `json:"sameDocument"`
	AccountID    *int64     `json:"accountId"`
	RejectReason *string    `json:"rejectReason"`
	DecidedBy    *string    `json:"decidedBy"`
	DecidedAt    *time.Time `json:"decidedAt"`
	RequestedAt  time.Time  `json:"requestedAt"`
	Version      int32      `json:"version"`
}

type listInput struct {
	Status string `query:"status" enum:"pending,approved,rejected," doc:"Empty = all (pending first)"`
}

type listOutput struct {
	Body struct {
		Items   []Signup `json:"items"`
		Pending int64    `json:"pending"`
	}
}

type idInput struct {
	ID int64 `path:"id" minimum:"1"`
}

type signupOutput struct{ Body Signup }

type approveInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Version int32 `json:"version" minimum:"1"`
		// Cliente novo: o tipo de cliente (o resto vem do pedido e se completa
		// depois no cadastro).
		CustomerType string `json:"customerType,omitempty" enum:"retailer,supermarket,restaurant,street_vendor,wholesaler,institutional,consumer,other" default:"retailer"`
		// Quem recebe o acesso (padrão: o nome e o e-mail do pedido).
		Name *string `json:"name,omitempty" minLength:"2" maxLength:"120"`
	}
}

type rejectInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Version int32  `json:"version" minimum:"1"`
		Reason  string `json:"reason" minLength:"3" maxLength:"500" doc:"Kept internally; the requester gets a generic notice"`
		Notify  *bool  `json:"notify,omitempty" doc:"Send the generic notice by email (default true)"`
	}
}

// Options: o que as rotas precisam.
type Options struct {
	DB        postgres.DB
	Emails    auth.EmailQueue
	PortalURL string // onde fica a área do cliente (o site, ou o /portal do box)
}

// Register adiciona as rotas (ver: customers.view; decidir: portal_signups.approve).
func Register(api huma.API, opts Options) {
	h := &handler{opts: opts}
	tags := []string{"Portal signups"}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-portal-signups", Method: http.MethodGet, Path: "/portal-signups",
		Summary: "Access requests made on the site (pending first)", Tags: tags,
	}, auth.CustomersView), h.list)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-portal-signup", Method: http.MethodGet, Path: "/portal-signups/{id}",
		Summary: "An access request, with what the database has of its CPF/CNPJ", Tags: tags,
	}, auth.CustomersView), h.get)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "approve-portal-signup", Method: http.MethodPost, Path: "/portal-signups/{id}/approve",
		Summary:     "Approve: create the customer (if new) and the access, and send the invite",
		Description: "Known customer: the access is created for it. New CPF/CNPJ: the customer is created from the request (reusing the person when it is already a supplier).",
		Tags:        tags,
	}, auth.PortalSignupsApprove), h.approve)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "reject-portal-signup", Method: http.MethodPost, Path: "/portal-signups/{id}/reject",
		Summary: "Reject: nothing is created; the requester gets a generic notice", Tags: tags,
	}, auth.PortalSignupsApprove), h.reject)
}

type handler struct{ opts Options }

func (h *handler) list(ctx context.Context, in *listInput) (*listOutput, error) {
	out := &listOutput{}
	out.Body.Items = []Signup{}
	err := h.opts.DB.InReadTx(ctx, func(tx postgres.Tx) error {
		var status *string
		if in.Status != "" {
			status = &in.Status
		}
		rows, err := tx.ListPortalSignups(ctx, status)
		if err != nil {
			return err
		}
		for _, r := range rows {
			s, err := build(ctx, tx, db.GetPortalSignupRow(r))
			if err != nil {
				return err
			}
			out.Body.Items = append(out.Body.Items, s)
		}
		out.Body.Pending, err = tx.CountPendingPortalSignups(ctx)
		return err
	})
	return out, err
}

func (h *handler) get(ctx context.Context, in *idInput) (*signupOutput, error) {
	var out Signup
	err := h.opts.DB.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &signupOutput{Body: out}, nil
}

func (h *handler) approve(ctx context.Context, in *approveInput) (*signupOutput, error) {
	var out Signup
	err := h.opts.DB.InTx(ctx, func(tx postgres.Tx) error {
		s, err := lockPending(ctx, tx, in.ID, in.Body.Version)
		if err != nil {
			return err
		}
		if taken, err := tx.PortalAccountEmailTaken(ctx, s.Email); err != nil {
			return err
		} else if taken {
			return huma.Error409Conflict("there is already a portal access with this email")
		}
		by := actor(ctx)
		// O cadastro pode ter mudado desde que o pedido chegou: confere de novo.
		var customerID int64
		p, err := tx.GetPartyByDocument(ctx, &s.Document)
		switch {
		case err == nil && p.IsCustomer:
			customerID = p.Party.ID
		case err == nil || errors.Is(err, pgx.ErrNoRows):
			existing := party.Existing{}
			if err == nil { // a pessoa existe (fornecedor): vira cliente também
				existing = party.Existing{PartyID: &p.Party.ID, PartyVersion: p.Party.Version}
			}
			customerID, err = createCustomer(ctx, tx, s, existing, in.Body.CustomerType)
			if err != nil {
				return err
			}
		default:
			return err
		}
		name := s.ContactName
		if in.Body.Name != nil {
			name = strings.TrimSpace(*in.Body.Name)
		}
		acc, err := tx.CreatePortalAccount(ctx, db.CreatePortalAccountParams{
			CustomerID: customerID, Name: name, Email: s.Email, InvitedBy: by,
		})
		if err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23505" {
				return huma.Error409Conflict("there is already a portal access with this email")
			}
			return err
		}
		if err := tx.MarkPortalInvited(ctx, db.MarkPortalInvitedParams{ID: acc.ID, InvitedBy: by}); err != nil {
			return err
		}
		if err := portal.SendLink(ctx, tx, h.opts.Emails, h.opts.PortalURL, acc.ID, acc.Name, acc.Email, "invite"); err != nil {
			return err
		}
		n, err := tx.ApprovePortalSignup(ctx, db.ApprovePortalSignupParams{
			ID: s.ID, Version: s.Version, CustomerID: &customerID, AccountID: &acc.ID, DecidedBy: by,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return huma.Error409Conflict("the request changed in the meantime; reload")
		}
		out, err = load(ctx, tx, s.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &signupOutput{Body: out}, nil
}

func (h *handler) reject(ctx context.Context, in *rejectInput) (*signupOutput, error) {
	var out Signup
	err := h.opts.DB.InTx(ctx, func(tx postgres.Tx) error {
		s, err := lockPending(ctx, tx, in.ID, in.Body.Version)
		if err != nil {
			return err
		}
		reason := strings.TrimSpace(in.Body.Reason)
		n, err := tx.RejectPortalSignup(ctx, db.RejectPortalSignupParams{ID: s.ID, Version: s.Version, RejectReason: &reason, DecidedBy: actor(ctx)})
		if err != nil {
			return err
		}
		if n == 0 {
			return huma.Error409Conflict("the request changed in the meantime; reload")
		}
		if (in.Body.Notify == nil || *in.Body.Notify) && h.opts.Emails != nil {
			company, err := portal.CompanyName(ctx, tx)
			if err != nil {
				return err
			}
			msg, err := mail.Render("portal_signup_rejected", s.Email, s.ContactName, map[string]any{"Name": s.ContactName, "Company": company})
			if err != nil {
				return err
			}
			if err := h.opts.Emails.EnqueueEmail(ctx, tx.Raw, msg); err != nil {
				return err
			}
		}
		out, err = load(ctx, tx, s.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &signupOutput{Body: out}, nil
}

func lockPending(ctx context.Context, tx postgres.Tx, id int64, version int32) (db.PortalSignup, error) {
	s, err := tx.LockPortalSignup(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, huma.Error404NotFound("access request not found")
	}
	if err != nil {
		return s, err
	}
	if s.Status != "pending" {
		return s, huma.Error409Conflict("the request was already decided")
	}
	if s.Version != version {
		return s, huma.Error409Conflict("the request changed in the meantime; reload")
	}
	return s, nil
}

// createCustomer: o cliente novo com o que o pedido trouxe. Endereço, tabela
// de preço e crédito o comercial completa depois no cadastro.
func createCustomer(ctx context.Context, tx postgres.Tx, s db.PortalSignup, existing party.Existing, customerType string) (int64, error) {
	if customerType == "" {
		customerType = "retailer"
	}
	notes := "Cadastro pelo pedido de acesso no site."
	if s.City != nil {
		notes += " Cidade informada: " + *s.City + "."
	}
	if s.BusinessType != nil {
		notes += " Tipo de negócio informado: " + *s.BusinessType + "."
	}
	if existing.PartyID != nil { // a pessoa já existe (fornecedor): só ganha o papel de cliente
		return *existing.PartyID, tx.CreateCustomer(ctx, db.CreateCustomerParams{PartyID: *existing.PartyID, CustomerType: customerType, Status: "active"})
	}
	f := party.Fields{
		PersonType: s.PersonType, Document: &s.Document, LegalName: s.LegalName, TradeName: s.TradeName,
		Email: &s.Email, Phone: s.Phone, Notes: &notes,
		Contacts: []party.ContactInput{{Name: s.ContactName, Email: &s.Email, Phone: s.Phone}},
	}
	if errs := f.Normalize(); len(errs) > 0 {
		return 0, huma.Error422UnprocessableEntity("the request data is not valid for a customer record; create the customer by hand", errs...)
	}
	id, err := party.Save(ctx, tx, &f, existing)
	if err != nil {
		return 0, err
	}
	err = tx.CreateCustomer(ctx, db.CreateCustomerParams{PartyID: id, CustomerType: customerType, Status: "active"})
	return id, err
}

func load(ctx context.Context, tx postgres.Tx, id int64) (Signup, error) {
	r, err := tx.GetPortalSignup(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Signup{}, huma.Error404NotFound("access request not found")
	}
	if err != nil {
		return Signup{}, err
	}
	return build(ctx, tx, r)
}

func build(ctx context.Context, tx postgres.Tx, r db.GetPortalSignupRow) (Signup, error) {
	s := Signup{
		ID: r.ID, Status: r.Status, PersonType: r.PersonType, Document: r.Document, LegalName: r.LegalName,
		TradeName: r.TradeName, ContactName: r.ContactName, Email: r.Email, Phone: r.Phone, City: r.City,
		BusinessType: r.BusinessType, Message: r.Message, PartyID: r.PartyID, CustomerID: r.CustomerID,
		AccountID: r.AccountID, RejectReason: r.RejectReason, DecidedBy: r.DecidedByName, DecidedAt: r.DecidedAt,
		RequestedAt: r.RequestedAt, Version: r.Version,
	}
	s.CustomerName = r.CustomerTradeName
	if s.CustomerName == nil {
		s.CustomerName = r.CustomerLegalName
	}
	// Pendente: o que o cadastro tem AGORA (pode ter mudado desde que chegou).
	if r.Status == "pending" {
		p, err := tx.GetPartyByDocument(ctx, &r.Document)
		switch {
		case err == nil:
			s.PartyID = &p.Party.ID
			if p.IsCustomer {
				s.CustomerID = &p.Party.ID
				name := p.Party.LegalName
				if p.Party.TradeName != nil {
					name = *p.Party.TradeName
				}
				s.CustomerName = &name
			} else {
				s.CustomerID, s.CustomerName = nil, nil
			}
		case errors.Is(err, pgx.ErrNoRows):
			s.PartyID, s.CustomerID, s.CustomerName = nil, nil, nil
		default:
			return s, err
		}
		taken, err := tx.PortalAccountEmailTaken(ctx, r.Email)
		if err != nil {
			return s, err
		}
		s.EmailTaken = taken
	}
	switch {
	case s.CustomerID != nil:
		s.Known = "customer"
		ok, err := tx.SignupEmailMatchesCustomer(ctx, db.SignupEmailMatchesCustomerParams{CustomerID: *s.CustomerID, Email: r.Email})
		if err != nil {
			return s, err
		}
		s.EmailMatches = ok
	case s.PartyID != nil:
		s.Known = "supplier"
	default:
		s.Known = "new"
	}
	n, err := tx.CountPortalSignupsByDocument(ctx, r.Document)
	if err != nil {
		return s, err
	}
	s.SameDocument = int(n) - 1
	return s, nil
}

func actor(ctx context.Context) *int64 {
	if s, ok := auth.FromContext(ctx); ok {
		return &s.UserID
	}
	return nil
}

func cut(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func opt(s string, n int) *string {
	if s = cut(s, n); s == "" {
		return nil
	}
	return &s
}
