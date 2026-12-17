package portal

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
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// PortalAccount: um login da área do cliente, como o box vê.
type PortalAccount struct {
	ID              int64      `json:"id"`
	CustomerID      int64      `json:"customerId"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	Status          string     `json:"status" enum:"invited,invite_expired,active,disabled" doc:"invited = waiting for the customer to create the password"`
	InvitedAt       *time.Time `json:"invitedAt"`
	InvitedBy       *string    `json:"invitedBy"`
	InviteExpiresAt *time.Time `json:"inviteExpiresAt"`
	LastLoginAt     *time.Time `json:"lastLoginAt"`
	Version         int32      `json:"version"`
}

type accountsOutput struct {
	Body struct {
		Items []PortalAccount `json:"items"`
	}
}

type accountOutput struct{ Body PortalAccount }

type customerIDInput struct {
	ID int64 `path:"id"`
}

// PortalAccountFields: nome e e-mail (o login) de quem vai entrar.
type PortalAccountFields struct {
	Name  string `json:"name" minLength:"2" maxLength:"80"`
	Email string `json:"email" format:"email" maxLength:"254"`
}

type createInput struct {
	ID   int64 `path:"id"`
	Body PortalAccountFields
}

type updateInput struct {
	ID   int64 `path:"id"`
	Body struct {
		PortalAccountFields
		Active  bool  `json:"active" doc:"false = the person can no longer log in (open sessions end)"`
		Version int32 `json:"version" minimum:"1"`
	}
}

type accountIDInput struct {
	ID int64 `path:"id"`
}

func (h *handler) registerAccounts(api huma.API) {
	tags := []string{"Customer portal"}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-portal-accounts", Method: http.MethodGet, Path: "/customers/{id}/portal-accounts",
		Summary: "Customer portal logins of a customer", Tags: tags,
	}, auth.CustomersView), h.list)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-portal-account", Method: http.MethodPost, Path: "/customers/{id}/portal-accounts",
		Summary:     "Give a person of the customer access to the portal",
		Description: "Sends the invitation email with a link to create the password (valid for 3 days).",
		Tags:        tags, DefaultStatus: http.StatusCreated,
	}, auth.PortalSignupsApprove), h.create)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-portal-account", Method: http.MethodPut, Path: "/portal-accounts/{id}",
		Summary: "Change name, email or disable a portal login", Tags: tags,
	}, auth.PortalSignupsApprove), h.update)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "resend-portal-invite", Method: http.MethodPost, Path: "/portal-accounts/{id}/invite",
		Summary:     "Send the invitation again",
		Description: "Old links stop working. If the person already has a password, the link lets them create a new one.",
		Tags:        tags,
	}, auth.PortalSignupsApprove), h.resend)
}

func (h *handler) list(ctx context.Context, in *customerIDInput) (*accountsOutput, error) {
	out := &accountsOutput{}
	out.Body.Items = []PortalAccount{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListPortalAccounts(ctx, in.ID)
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, fromRow(r))
		}
		return err
	})
	return out, err
}

func (h *handler) create(ctx context.Context, in *createInput) (*accountOutput, error) {
	var out PortalAccount
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if n, err := tx.CountActivePortalCustomer(ctx, in.ID); err != nil {
			return err
		} else if n == 0 {
			return huma.Error404NotFound("customer not found")
		}
		by := actor(ctx)
		acc, err := tx.CreatePortalAccount(ctx, db.CreatePortalAccountParams{
			CustomerID: in.ID, Name: strings.TrimSpace(in.Body.Name), Email: auth.NormalizeEmail(in.Body.Email), InvitedBy: by,
		})
		if err != nil {
			return mapError(err)
		}
		if err := h.invite(ctx, tx, acc, by); err != nil {
			return err
		}
		out, err = loadAccount(ctx, tx, in.ID, acc.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &accountOutput{Body: out}, nil
}

func (h *handler) update(ctx context.Context, in *updateInput) (*accountOutput, error) {
	var out PortalAccount
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		acc, err := tx.GetPortalAccount(ctx, in.ID)
		if err != nil {
			return mapError(err)
		}
		email := auth.NormalizeEmail(in.Body.Email)
		n, err := tx.UpdatePortalAccount(ctx, db.UpdatePortalAccountParams{
			ID: in.ID, Name: strings.TrimSpace(in.Body.Name), Email: email, Active: in.Body.Active, Version: in.Body.Version,
		})
		if err != nil {
			return mapError(err)
		}
		if n == 0 {
			return postgres.StaleError()
		}
		// Desativou ou trocou o login: as sessões abertas acabam e os links
		// de senha enviados ao e-mail antigo param de valer.
		if !in.Body.Active || email != acc.Email {
			reason := "deactivated"
			if err := tx.EndPortalAccountSessions(ctx, db.EndPortalAccountSessionsParams{AccountID: in.ID, Reason: &reason}); err != nil {
				return err
			}
			if err := tx.InvalidatePortalPasswordTokens(ctx, in.ID); err != nil {
				return err
			}
		}
		out, err = loadAccount(ctx, tx, acc.CustomerID, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &accountOutput{Body: out}, nil
}

func (h *handler) resend(ctx context.Context, in *accountIDInput) (*accountOutput, error) {
	var out PortalAccount
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		acc, err := tx.GetPortalAccount(ctx, in.ID)
		if err != nil {
			return mapError(err)
		}
		if !acc.Active {
			return huma.Error409Conflict("the login is disabled")
		}
		if err := tx.InvalidatePortalPasswordTokens(ctx, acc.ID); err != nil {
			return err
		}
		if err := h.invite(ctx, tx, acc, actor(ctx)); err != nil {
			return err
		}
		out, err = loadAccount(ctx, tx, acc.CustomerID, acc.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &accountOutput{Body: out}, nil
}

// invite marca o convite e manda o e-mail com o link para criar a senha.
func (h *handler) invite(ctx context.Context, tx postgres.Tx, acc db.PortalAccount, by *int64) error {
	if err := tx.MarkPortalInvited(ctx, db.MarkPortalInvitedParams{ID: acc.ID, InvitedBy: by}); err != nil {
		return err
	}
	return h.sendLink(ctx, tx, acc.ID, acc.Name, acc.Email, "invite")
}

func loadAccount(ctx context.Context, tx postgres.Tx, customerID, id int64) (PortalAccount, error) {
	rows, err := tx.ListPortalAccounts(ctx, customerID)
	if err != nil {
		return PortalAccount{}, err
	}
	for _, r := range rows {
		if r.ID == id {
			return fromRow(r), nil
		}
	}
	return PortalAccount{}, huma.Error404NotFound("not found")
}

func fromRow(a db.ListPortalAccountsRow) PortalAccount {
	out := PortalAccount{
		ID: a.ID, CustomerID: a.CustomerID, Name: a.Name, Email: a.Email, InvitedAt: a.InvitedAt, InvitedBy: a.InvitedByName,
		LastLoginAt: a.LastLoginAt, Version: a.Version, Status: "active",
	}
	pending := a.InviteExpiresAt.Year() > 1 && a.InviteExpiresAt.After(time.Now())
	switch {
	case !a.Active:
		out.Status = "disabled"
	case a.PasswordHash == nil && pending:
		out.Status, out.InviteExpiresAt = "invited", &a.InviteExpiresAt
	case a.PasswordHash == nil:
		out.Status = "invite_expired"
	}
	return out
}

func actor(ctx context.Context) *int64 {
	if s, ok := auth.FromContext(ctx); ok {
		return &s.UserID
	}
	return nil
}

func mapError(err error) error {
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return huma.Error404NotFound("not found")
	case errors.As(err, &pg) && pg.Code == "23505":
		return huma.Error409Conflict("this email already has access to the customer portal")
	}
	return err
}
