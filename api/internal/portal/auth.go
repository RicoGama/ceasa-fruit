package portal

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/mail"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// PortalMe: a conta logada e o cliente dela.
type PortalMe struct {
	PortalAccount PortalAccountRef  `json:"account"`
	Customer      PortalCustomerRef `json:"customer"`
	Company       string            `json:"company" doc:"Name of the company (the box) shown on the portal"`
	Stores        []PortalStore     `json:"stores" doc:"The customer's stores (chains): the quote says which one it is for"`
}

// PortalStore: uma loja do cliente (rede com várias lojas).
type PortalStore struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// PortalAccountRef: quem entrou.
type PortalAccountRef struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// PortalCustomerRef: de qual cliente é a conta.
type PortalCustomerRef struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	TradeName *string `json:"tradeName"`
}

type meOutput struct{ Body PortalMe }

type meWithCookieOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      PortalMe
}

type logoutOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
}

type loginInput struct {
	UserAgent string `header:"User-Agent"`
	Body      struct {
		Email    string `json:"email" maxLength:"254"`
		Password string `json:"password" maxLength:"128"`
	}
}

type forgotInput struct {
	Body struct {
		Email string `json:"email" maxLength:"254"`
	}
}

type resetInput struct {
	Body struct {
		Token    string `json:"token" minLength:"10" maxLength:"100"`
		Password string `json:"password" minLength:"8" maxLength:"128"`
	}
}

// Links de senha.
const (
	inviteTTL = 72 * time.Hour
	resetTTL  = time.Hour
)

func (h *handler) login(ctx context.Context, in *loginInput) (*meWithCookieOutput, error) {
	email := auth.NormalizeEmail(in.Body.Email)
	ip, ua := auth.ClientInfo(ctx, in.UserAgent)
	var (
		token       string
		expires     time.Time
		me          PortalMe
		failed      bool
		lockedUntil time.Time
	)
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := tx.LockLoginEmail(ctx, email); err != nil {
			return err
		}
		fail := func(reason string, accountID *int64) error {
			failed = true
			return tx.CreatePortalFailedLoginLog(ctx, db.CreatePortalFailedLoginLogParams{
				PortalAccountID: accountID, Email: email, Ip: ip, UserAgent: ua, Reason: &reason,
			})
		}
		until, err := auth.LoginLockedUntil(ctx, tx, email, ip, time.Now())
		if err != nil {
			return err
		}
		if !until.IsZero() {
			lockedUntil = until
			return fail("too_many_attempts", nil)
		}
		acc, err := tx.GetPortalAccountByEmail(ctx, email)
		if errors.Is(err, pgx.ErrNoRows) {
			auth.SpendPasswordTime(in.Body.Password)
			return fail("unknown_email", nil)
		}
		if err != nil {
			return err
		}
		if acc.PasswordHash == nil { // convidado que ainda não criou a senha
			auth.SpendPasswordTime(in.Body.Password)
			return fail("wrong_password", &acc.ID)
		}
		ok, err := auth.VerifyPassword(*acc.PasswordHash, in.Body.Password)
		if err != nil {
			return err
		}
		switch {
		case !ok:
			return fail("wrong_password", &acc.ID)
		case !acc.Active || !acc.CustomerActive:
			return fail("inactive_user", &acc.ID)
		}
		logID, err := tx.CreatePortalSessionLog(ctx, db.CreatePortalSessionLogParams{
			PortalAccountID: &acc.ID, Email: email, Ip: ip, UserAgent: ua,
		})
		if err != nil {
			return err
		}
		var hash []byte
		token, hash = auth.NewToken()
		expires = time.Now().Add(SessionTTL)
		if err := tx.CreatePortalSession(ctx, db.CreatePortalSessionParams{
			TokenHash: hash, AccountID: acc.ID, ExpiresAt: expires, AccessLogID: &logID,
		}); err != nil {
			return err
		}
		if err := tx.TouchPortalLogin(ctx, acc.ID); err != nil {
			return err
		}
		row, err := tx.GetPortalSession(ctx, hash)
		if err != nil {
			return err
		}
		me, err = buildMe(ctx, tx, row.AccountID, row.AccountName, row.AccountEmail, row.CustomerID, row.CustomerName, row.CustomerTradeName)
		return err
	})
	switch {
	case err != nil:
		return nil, err
	case !lockedUntil.IsZero():
		return nil, auth.TooManyAttempts(lockedUntil)
	case failed:
		return nil, huma.Error401Unauthorized("invalid email or password")
	}
	return &meWithCookieOutput{SetCookie: h.cookies.New(token, expires), Body: me}, nil
}

func (h *handler) logout(ctx context.Context, _ *struct{}) (*logoutOutput, error) {
	if s, ok := FromContext(ctx); ok {
		err := h.db.InTx(ctx, func(tx postgres.Tx) error {
			reason := "logout"
			return tx.EndPortalSession(ctx, db.EndPortalSessionParams{TokenHash: s.TokenHash, Reason: &reason})
		})
		if err != nil {
			return nil, err
		}
	}
	return &logoutOutput{SetCookie: h.cookies.Clear()}, nil
}

func (h *handler) me(ctx context.Context, _ *struct{}) (*meOutput, error) {
	s, _ := FromContext(ctx)
	var me PortalMe
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		me, err = buildMe(ctx, tx, s.AccountID, s.Name, s.Email, s.CustomerID, s.CustomerName, s.TradeName)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &meOutput{Body: me}, nil
}

func buildMe(ctx context.Context, tx postgres.Tx, accountID int64, name, email string, customerID int64, customer string, trade *string) (PortalMe, error) {
	me := PortalMe{
		PortalAccount: PortalAccountRef{ID: accountID, Name: name, Email: email},
		Customer:      PortalCustomerRef{ID: customerID, Name: customer, TradeName: trade},
		Stores:        []PortalStore{},
	}
	company, err := companyName(ctx, tx)
	if err != nil {
		return me, err
	}
	me.Company = company
	stores, err := tx.ListCustomerStores(ctx, db.ListCustomerStoresParams{CustomerID: customerID})
	for _, st := range stores {
		me.Stores = append(me.Stores, PortalStore{ID: st.ID, Code: st.Code, Name: st.Name})
	}
	return me, err
}

// CompanyName: o nome da empresa que a área do cliente mostra.
func CompanyName(ctx context.Context, tx postgres.Tx) (string, error) { return companyName(ctx, tx) }

// companyName: nome fantasia da empresa (ou a razão social).
func companyName(ctx context.Context, tx postgres.Tx) (string, error) {
	c, err := tx.GetCompany(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return "CEASA Fruit", nil
	}
	if err != nil {
		return "", err
	}
	if c.TradeName != nil && *c.TradeName != "" {
		return *c.TradeName, nil
	}
	return c.Name, nil
}

// forgot responde sempre 202: não revela quais e-mails têm acesso.
func (h *handler) forgot(ctx context.Context, in *forgotInput) (*struct{}, error) {
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		acc, err := tx.GetPortalAccountByEmail(ctx, auth.NormalizeEmail(in.Body.Email))
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!acc.Active || !acc.CustomerActive)) {
			return nil
		}
		if err != nil {
			return err
		}
		return h.sendLink(ctx, tx, acc.ID, acc.Name, acc.Email, "reset")
	})
	return nil, err
}

// reset cria a senha (convite) ou troca (esqueci a senha). O link é de uso
// único e todas as sessões abertas da conta são encerradas.
func (h *handler) reset(ctx context.Context, in *resetInput) (*struct{}, error) {
	hash, err := auth.HashPassword(in.Body.Password)
	if err != nil {
		return nil, err
	}
	err = h.db.InTx(ctx, func(tx postgres.Tx) error {
		row, err := tx.ConsumePortalPasswordToken(ctx, auth.HashToken(strings.TrimSpace(in.Body.Token)))
		if err != nil {
			return err
		}
		if err := tx.SetPortalPassword(ctx, db.SetPortalPasswordParams{ID: row.AccountID, PasswordHash: &hash}); err != nil {
			return err
		}
		if err := tx.InvalidatePortalPasswordTokens(ctx, row.AccountID); err != nil {
			return err
		}
		reason := "password_changed"
		return tx.EndPortalAccountSessions(ctx, db.EndPortalAccountSessionsParams{AccountID: row.AccountID, Reason: &reason})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, huma.Error400BadRequest("invalid or expired token")
	}
	return nil, err
}

// sendLink cria o link de uso único e põe o e-mail na fila (na mesma transação).
func (h *handler) sendLink(ctx context.Context, tx postgres.Tx, accountID int64, name, email, kind string) error {
	return SendLink(ctx, tx, h.emails, h.portalURL, accountID, name, email, kind)
}

// SendLink: o e-mail de convite (criar a senha) ou de "esqueci a senha", com
// o link de uso único para a área do cliente em portalURL (no site, quando a
// área do cliente fica na VPS; senão, no box). O token entra no banco; com a
// área no site, o envio à VPS leva o hash dele.
func SendLink(ctx context.Context, tx postgres.Tx, emails auth.EmailQueue, portalURL string, accountID int64, name, email, kind string) error {
	if emails == nil {
		return huma.Error503ServiceUnavailable("email sending is not configured")
	}
	ttl, template := resetTTL, "portal_reset"
	if kind == "invite" {
		ttl, template = inviteTTL, "portal_invite"
	}
	token, hash := auth.NewToken()
	if err := tx.CreatePortalPasswordToken(ctx, db.CreatePortalPasswordTokenParams{
		TokenHash: hash, AccountID: accountID, Kind: kind, ExpiresAt: time.Now().Add(ttl),
	}); err != nil {
		return err
	}
	company, err := companyName(ctx, tx)
	if err != nil {
		return err
	}
	msg, err := mail.Render(template, email, name, map[string]any{
		"Name": name, "Email": email, "Company": company,
		"ResetURL":         portalURL + "/criar-senha?token=" + token,
		"LoginURL":         portalURL,
		"ExpiresInDays":    int(ttl.Hours() / 24),
		"ExpiresInMinutes": int(ttl.Minutes()),
	})
	if err != nil {
		return err
	}
	return emails.EnqueueEmail(ctx, tx.Raw, msg)
}
