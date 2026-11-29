package paymentterm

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
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// PaymentTerm como a API devolve.
type PaymentTerm struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name" example:"7/14/21"`
	Days         []int     `json:"days" doc:"Days after the issue date of each installment" example:"[7,14,21]"`
	Installments int       `json:"installments"`
	Active       bool      `json:"active"`
	Version      int32     `json:"version"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// PaymentTermRef é a condição dentro de outro cadastro (fornecedor, cliente).
type PaymentTermRef struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Days   []int  `json:"days"`
	Active bool   `json:"active"`
}

func fromDB(t db.PaymentTerm) PaymentTerm {
	d := toInts(t.Days)
	return PaymentTerm{ID: t.ID, Name: t.Name, Days: d, Installments: len(d), Active: t.Active, Version: t.Version, UpdatedAt: t.UpdatedAt}
}

// RefFromDB monta a referência usada nos cadastros.
func RefFromDB(t db.PaymentTerm) *PaymentTermRef {
	return &PaymentTermRef{ID: t.ID, Name: t.Name, Days: toInts(t.Days), Active: t.Active}
}

// --- Entradas ------------------------------------------------------------------------

// TermFields: nome e prazos de uma condição (criar e alterar).
type TermFields struct {
	Name string `json:"name,omitempty" maxLength:"40" doc:"Empty = automatic (À vista, 30 dias, 7/14/21...)"`
	Days []int  `json:"days" minItems:"1" maxItems:"24" doc:"Days after the issue date of each installment, ascending"`
}

func (f *TermFields) Resolve(huma.Context) []error {
	f.Name = strings.TrimSpace(f.Name)
	if err := CheckDays(f.Days); err != nil {
		return []error{&huma.ErrorDetail{Location: "body.days", Message: err.Error(), Value: f.Days}}
	}
	if f.Name == "" {
		f.Name = DefaultName(f.Days)
	}
	return nil
}

type createInput struct {
	Body TermFields
}

type updateInput struct {
	ID   int64 `path:"id"`
	Body struct {
		TermFields
		Active  bool  `json:"active"`
		Version int32 `json:"version" minimum:"1"`
	}
}

type idInput struct {
	ID int64 `path:"id"`
}

type listInput struct {
	IncludeInactive bool `query:"includeInactive"`
}

type listOutput struct {
	Body struct {
		Items []PaymentTerm `json:"items"`
	}
}

type termOutput struct{ Body PaymentTerm }

type scheduleInput struct {
	Days   []int  `query:"days,explode" required:"true" doc:"Days of each installment, one parameter each: days=7&days=14&days=21"`
	Amount string `query:"amount" required:"true" doc:"Total, e.g. 1500.00"`
	Date   string `query:"date" doc:"Issue date (YYYY-MM-DD); default today"`
}

type scheduleOutput struct {
	Body struct {
		Total        money.Money   `json:"total"`
		Installments []Installment `json:"installments"`
	}
}

type handler struct{ db postgres.DB }

// Register: qualquer usuário logado vê as condições (as telas de cadastro,
// venda e compra escolhem uma) e calcula parcelas; cadastrar e alterar exige
// payment_terms.edit.
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	tags := []string{"Payment terms"}

	huma.Register(api, huma.Operation{
		OperationID: "list-payment-terms", Method: http.MethodGet, Path: "/payment-terms",
		Summary: "List payment terms", Tags: tags,
	}, h.list)
	huma.Register(api, huma.Operation{
		OperationID: "payment-term-schedule", Method: http.MethodGet, Path: "/payment-terms/schedule",
		Summary:     "Installments and due dates for a total",
		Description: "The installments always add up to the total: leftover cents go to the first ones.",
		Tags:        tags,
	}, h.schedule)
	huma.Register(api, huma.Operation{
		OperationID: "get-payment-term", Method: http.MethodGet, Path: "/payment-terms/{id}",
		Summary: "One payment term", Tags: tags,
	}, h.get)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-payment-term", Method: http.MethodPost, Path: "/payment-terms",
		Summary: "Create a payment term", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.PaymentTermsEdit), h.create)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-payment-term", Method: http.MethodPut, Path: "/payment-terms/{id}",
		Summary: "Update a payment term", Tags: tags,
	}, auth.PaymentTermsEdit), h.update)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "deactivate-payment-term", Method: http.MethodDelete, Path: "/payment-terms/{id}",
		Summary:     "Deactivate a payment term",
		Description: "Logical delete: it stops being offered, but suppliers and customers that already use it keep it.",
		Tags:        tags, DefaultStatus: http.StatusNoContent,
	}, auth.PaymentTermsEdit), h.deactivate)
}

func (h *handler) list(ctx context.Context, in *listInput) (*listOutput, error) {
	out := &listOutput{}
	out.Body.Items = []PaymentTerm{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListPaymentTerms(ctx, in.IncludeInactive)
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, fromDB(r))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) get(ctx context.Context, in *idInput) (*termOutput, error) {
	var out PaymentTerm
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		t, err := tx.GetPaymentTerm(ctx, in.ID)
		out = fromDB(t)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &termOutput{Body: out}, nil
}

func (h *handler) create(ctx context.Context, in *createInput) (*termOutput, error) {
	var out PaymentTerm
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		t, err := tx.CreatePaymentTerm(ctx, db.CreatePaymentTermParams{Name: in.Body.Name, Days: toInt16s(in.Body.Days)})
		out = fromDB(t)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &termOutput{Body: out}, nil
}

func (h *handler) update(ctx context.Context, in *updateInput) (*termOutput, error) {
	b := in.Body
	var out PaymentTerm
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		t, err := tx.UpdatePaymentTerm(ctx, db.UpdatePaymentTermParams{
			ID: in.ID, Version: b.Version, Name: b.Name, Days: toInt16s(b.Days), Active: b.Active,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// Não existe (404) ou outra pessoa salvou no meio (409)?
			if _, err := tx.GetPaymentTerm(ctx, in.ID); err != nil {
				return err
			}
			return postgres.StaleError()
		}
		out = fromDB(t)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &termOutput{Body: out}, nil
}

func (h *handler) deactivate(ctx context.Context, in *idInput) (*struct{}, error) {
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if _, err := tx.GetPaymentTerm(ctx, in.ID); err != nil {
			return err
		}
		_, err := tx.DeactivatePaymentTerm(ctx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return nil, nil
}

func (h *handler) schedule(_ context.Context, in *scheduleInput) (*scheduleOutput, error) {
	total, err := money.Parse(in.Amount)
	if err != nil || total.IsNegative() {
		return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: "query.amount", Message: "invalid amount", Value: in.Amount})
	}
	issued := time.Now().In(saoPaulo)
	if in.Date != "" {
		if issued, err = time.Parse(time.DateOnly, in.Date); err != nil {
			return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: "query.date", Message: "invalid date", Value: in.Date})
		}
	}
	list, err := Schedule(total, issued, in.Days)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: "query.days", Message: err.Error(), Value: in.Days})
	}
	out := &scheduleOutput{}
	out.Body.Total = total
	out.Body.Installments = list
	return out, nil
}

// Fuso do box: "hoje" é o dia no Rio, não em UTC (às 22h de Brasília já é
// amanhã em UTC).
var saoPaulo = func() *time.Location {
	if loc, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return loc
	}
	return time.FixedZone("BRT", -3*3600)
}()

func mapError(err error) error {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return huma.Error404NotFound("payment term not found")
	case errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "payment_terms_name_idx":
		return huma.Error409Conflict("a payment term with this name already exists")
	case errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "payment_terms_days_idx":
		return huma.Error409Conflict("a payment term with these days already exists")
	}
	return err
}

// ---------------------------------------------------------------------------
// Escolha da condição padrão num cadastro (fornecedor, cliente)
// ---------------------------------------------------------------------------

// Getter é o que Check precisa do banco.
type Getter interface {
	GetPaymentTerm(ctx context.Context, id int64) (db.PaymentTerm, error)
}

// Check confere a condição escolhida: tem que existir e, se mudou, estar
// ativa (uma condição inativa continua valendo onde já estava).
func Check(ctx context.Context, g Getter, chosen, current *int64, location string) error {
	if chosen == nil {
		return nil
	}
	t, err := g.GetPaymentTerm(ctx, *chosen)
	if errors.Is(err, pgx.ErrNoRows) {
		return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: location, Message: "payment term not found", Value: *chosen})
	}
	if err != nil {
		return err
	}
	if !t.Active && (current == nil || *current != *chosen) {
		return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: location, Message: "payment term is inactive", Value: *chosen})
	}
	return nil
}

// LoadRef busca a condição para mostrar no cadastro (nil = sem condição).
func LoadRef(ctx context.Context, g Getter, id *int64) (*PaymentTermRef, error) {
	if id == nil {
		return nil, nil
	}
	t, err := g.GetPaymentTerm(ctx, *id)
	if err != nil {
		return nil, err
	}
	return RefFromDB(t), nil
}
