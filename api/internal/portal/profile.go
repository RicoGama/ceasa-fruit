package portal

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// PortalProfile: o cadastro do cliente como ele vê em "Meus dados".
type PortalProfile struct {
	PersonType        string  `json:"personType" enum:"individual,company"`
	Document          *string `json:"document" doc:"CPF/CNPJ (read-only)"`
	LegalName         string  `json:"legalName" doc:"Read-only: changed by the company"`
	TradeName         *string `json:"tradeName" doc:"Read-only"`
	StateRegistration *string `json:"stateRegistration" doc:"Read-only"`
	PortalProfileContact
	CityName *string `json:"cityName"`
	State    *string `json:"state"`
	Version  int32   `json:"version"`
}

// PortalProfileContact: o que o próprio cliente pode mudar (contato e endereço).
// No PUT, campo ausente = apagar (a tela manda todos).
type PortalProfileContact struct {
	Email      *string `json:"email,omitempty" format:"email" maxLength:"254"`
	Phone      *string `json:"phone,omitempty" maxLength:"20"`
	Whatsapp   *string `json:"whatsapp,omitempty" maxLength:"20"`
	PostalCode *string `json:"postalCode,omitempty" pattern:"^[0-9]{8}$"`
	Street     *string `json:"street,omitempty" maxLength:"120"`
	Number     *string `json:"number,omitempty" maxLength:"20"`
	Complement *string `json:"complement,omitempty" maxLength:"80"`
	District   *string `json:"district,omitempty" maxLength:"80"`
	CityID     *int32  `json:"cityId,omitempty"`
}

type profileOutput struct{ Body PortalProfile }

type profileInput struct {
	Body struct {
		PortalProfileContact
		Version int32 `json:"version" minimum:"1"`
	}
}

func (h *handler) profile(ctx context.Context, _ *struct{}) (*profileOutput, error) {
	s, _ := FromContext(ctx)
	var out PortalProfile
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = loadProfile(ctx, tx, s.CustomerID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &profileOutput{Body: out}, nil
}

var digits = regexp.MustCompile(`\D`)

// updateProfile grava só contato e endereço, sempre do cliente da conta logada.
func (h *handler) updateProfile(ctx context.Context, in *profileInput) (*profileOutput, error) {
	s, _ := FromContext(ctx)
	b := in.Body
	clean := func(v *string) *string {
		if v == nil {
			return nil
		}
		if t := strings.TrimSpace(*v); t != "" {
			return &t
		}
		return nil
	}
	phone := func(v *string) *string {
		if v = clean(v); v == nil {
			return nil
		}
		d := digits.ReplaceAllString(*v, "")
		return &d
	}
	var email *string
	if e := clean(b.Email); e != nil {
		n := auth.NormalizeEmail(*e)
		email = &n
	}
	var out PortalProfile
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.UpdatePortalProfile(ctx, db.UpdatePortalProfileParams{
			ID: s.CustomerID, Version: b.Version, Email: email, Phone: phone(b.Phone), Whatsapp: phone(b.Whatsapp),
			PostalCode: clean(b.PostalCode), Street: clean(b.Street), Number: clean(b.Number), Complement: clean(b.Complement),
			District: clean(b.District), CityID: b.CityID,
		})
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23503" {
			return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: "body.cityId", Message: "city not found", Value: b.CityID})
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return postgres.StaleError()
		}
		out, err = loadProfile(ctx, tx, s.CustomerID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &profileOutput{Body: out}, nil
}

func loadProfile(ctx context.Context, tx postgres.Tx, customerID int64) (PortalProfile, error) {
	p, err := tx.GetPortalProfile(ctx, customerID)
	if err != nil {
		return PortalProfile{}, err
	}
	return PortalProfile{
		PersonType: p.PersonType, Document: p.Document, LegalName: p.LegalName, TradeName: p.TradeName,
		StateRegistration: p.StateRegistration, CityName: p.CityName, State: p.StateCode, Version: p.Version,
		PortalProfileContact: PortalProfileContact{
			Email: p.Email, Phone: p.Phone, Whatsapp: p.Whatsapp, PostalCode: p.PostalCode, Street: p.Street,
			Number: p.Number, Complement: p.Complement, District: p.District, CityID: p.CityID,
		},
	}, nil
}

// registerPortal: as rotas que o cliente usa.
func (h *handler) registerPortal(public, portal huma.API) {
	tags := []string{"Customer portal"}
	huma.Register(public, huma.Operation{
		OperationID: "portal-login", Method: http.MethodPost, Path: "/portal/auth/login",
		Summary: "Customer logs in to the portal", Tags: tags,
	}, h.login)
	huma.Register(public, huma.Operation{
		OperationID: "portal-logout", Method: http.MethodPost, Path: "/portal/auth/logout",
		Summary: "Customer logs out", Tags: tags, DefaultStatus: http.StatusNoContent,
	}, h.logout)
	huma.Register(public, huma.Operation{
		OperationID: "portal-forgot-password", Method: http.MethodPost, Path: "/portal/auth/password/forgot",
		Summary:     "Customer asks for a password link by email",
		Description: "Always answers 202, whether the email has access or not.",
		Tags:        tags, DefaultStatus: http.StatusAccepted,
	}, h.forgot)
	huma.Register(public, huma.Operation{
		OperationID: "portal-reset-password", Method: http.MethodPost, Path: "/portal/auth/password/reset",
		Summary: "Create or change the password with the emailed token", Tags: tags, DefaultStatus: http.StatusNoContent,
	}, h.reset)
	huma.Register(portal, huma.Operation{
		OperationID: "portal-get-me", Method: http.MethodGet, Path: "/portal/me",
		Summary: "Logged customer account", Tags: tags,
	}, h.me)
	huma.Register(portal, huma.Operation{
		OperationID: "portal-get-profile", Method: http.MethodGet, Path: "/portal/profile",
		Summary: "The customer's own registration", Tags: tags,
	}, h.profile)
	huma.Register(portal, huma.Operation{
		OperationID: "portal-update-profile", Method: http.MethodPut, Path: "/portal/profile",
		Summary:     "Change contact and address",
		Description: "Document, legal name and state registration are changed by the company only.",
		Tags:        tags,
	}, h.updateProfile)
}
