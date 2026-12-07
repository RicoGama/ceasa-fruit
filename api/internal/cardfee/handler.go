package cardfee

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
)

// ---------------------------------------------------------------------------
// Tipos da API
// ---------------------------------------------------------------------------

// FeeRate: a taxa de uma modalidade da maquininha.
type FeeRate struct {
	Modality       string        `json:"modality" enum:"debit,credit,pix"`
	Installments   int16         `json:"installments" minimum:"1" maximum:"12" doc:"Credit: number of installments (1 = à vista). Debit and Pix: 1"`
	FeePercent     money.Percent `json:"feePercent" doc:"What the acquirer keeps (3.15 = 3.15%)"`
	SettlementDays int16         `json:"settlementDays" minimum:"0" maximum:"400" doc:"D+N: calendar days until the money arrives (installments without anticipation: the first one)"`
}

// Acquirer: uma maquininha (credenciadora) com as taxas.
type Acquirer struct {
	ID                     int64     `json:"id"`
	Name                   string    `json:"name"`
	AnticipateInstallments bool      `json:"anticipateInstallments" doc:"Installments: the whole net amount arrives at once (D+N of the rate); otherwise one per month"`
	BankAccountID          *int64    `json:"bankAccountId" doc:"Company bank account where the money arrives"`
	Active                 bool      `json:"active"`
	Notes                  *string   `json:"notes"`
	Rates                  []FeeRate `json:"rates"`
	Version                int32     `json:"version"`
}

// AcquirerFields: o que se edita.
type AcquirerFields struct {
	Name                   string    `json:"name" minLength:"2" maxLength:"60" doc:"e.g. Stone do caixa 1"`
	AnticipateInstallments bool      `json:"anticipateInstallments,omitempty"`
	BankAccountID          *int64    `json:"bankAccountId,omitempty" minimum:"1"`
	Active                 *bool     `json:"active,omitempty" doc:"Default true"`
	Notes                  *string   `json:"notes,omitempty" maxLength:"500"`
	Rates                  []FeeRate `json:"rates" maxItems:"14"`
}

type listInput struct {
	IncludeInactive bool `query:"includeInactive"`
}

type listOutput struct {
	Body struct {
		Items []Acquirer `json:"items"`
	}
}

type acquirerOutput struct{ Body Acquirer }

type createInput struct{ Body AcquirerFields }

type updateInput struct {
	ID   int64 `path:"id"`
	Body struct {
		AcquirerFields
		Version int32 `json:"version" minimum:"1"`
	}
}

type simulateInput struct {
	ID           int64  `path:"id"`
	Amount       string `query:"amount" required:"true" doc:"Amount charged on the card, e.g. 1500.00"`
	Modality     string `query:"modality" enum:"debit,credit,pix"`
	Installments int16  `query:"installments" minimum:"1" maximum:"12" default:"1"`
}

// SimSettlement: um repasse previsto.
type SimSettlement struct {
	Number int         `json:"number"`
	Date   string      `json:"date" format:"date"`
	Amount money.Money `json:"amount"`
}

type simulateOutput struct {
	Body struct {
		FeePercent  money.Percent   `json:"feePercent"`
		Fee         money.Money     `json:"fee"`
		Net         money.Money     `json:"net"`
		Settlements []SimSettlement `json:"settlements"`
	}
}

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

type handler struct{ db postgres.DB }

// Register: ver as maquininhas (e simular) pode quem cadastra as taxas, quem
// recebe (caixa, contas a receber) e quem vende; cadastrar, card_fees.edit.
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	tags := []string{"Card fees"}
	view := []auth.Permission{auth.CardFeesEdit, auth.ReceivablesView, auth.CashOperate, auth.SalesView}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-card-acquirers", Method: http.MethodGet, Path: "/card-acquirers",
		Summary: "Card machines (acquirers) with their fees", Tags: tags,
	}, view...), h.list)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-card-acquirer", Method: http.MethodPost, Path: "/card-acquirers",
		Summary: "Register a card machine and its fees", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.CardFeesEdit), h.create)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-card-acquirer", Method: http.MethodPut, Path: "/card-acquirers/{id}",
		Summary: "Change a card machine and its fees (the list of rates replaces the old one)", Tags: tags,
	}, auth.CardFeesEdit), h.update)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "simulate-card-fee", Method: http.MethodGet, Path: "/card-acquirers/{id}/simulate",
		Summary: "Fee, net amount and when the money arrives, for an amount charged today", Tags: tags,
	}, view...), h.simulate)
	registerSettlements(api, h, tags)
}

func (h *handler) list(ctx context.Context, in *listInput) (*listOutput, error) {
	out := &listOutput{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListCardAcquirers(ctx, in.IncludeInactive)
		if err != nil {
			return err
		}
		out.Body.Items, err = withRates(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) create(ctx context.Context, in *createInput) (*acquirerOutput, error) {
	f, err := clean(in.Body)
	if err != nil {
		return nil, err
	}
	var out Acquirer
	err = h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := checkAccount(ctx, tx, f.BankAccountID); err != nil {
			return err
		}
		id, err := tx.CreateCardAcquirer(ctx, db.CreateCardAcquirerParams{
			Name: f.Name, AnticipateInstallments: f.AnticipateInstallments, BankAccountID: f.BankAccountID,
			Active: f.Active == nil || *f.Active, Notes: f.Notes,
		})
		if err != nil {
			return mapError(err)
		}
		if err := saveRates(ctx, tx, id, f.Rates); err != nil {
			return err
		}
		out, err = load(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &acquirerOutput{Body: out}, nil
}

func (h *handler) update(ctx context.Context, in *updateInput) (*acquirerOutput, error) {
	f, err := clean(in.Body.AcquirerFields)
	if err != nil {
		return nil, err
	}
	var out Acquirer
	err = h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := checkAccount(ctx, tx, f.BankAccountID); err != nil {
			return err
		}
		n, err := tx.UpdateCardAcquirer(ctx, db.UpdateCardAcquirerParams{
			ID: in.ID, Version: in.Body.Version, Name: f.Name, AnticipateInstallments: f.AnticipateInstallments,
			BankAccountID: f.BankAccountID, Active: f.Active == nil || *f.Active, Notes: f.Notes,
		})
		if err != nil {
			return mapError(err)
		}
		if n == 0 {
			if _, err := tx.GetCardAcquirer(ctx, in.ID); errors.Is(err, pgx.ErrNoRows) {
				return huma.Error404NotFound("not found")
			}
			return postgres.StaleError()
		}
		if err := saveRates(ctx, tx, in.ID, f.Rates); err != nil {
			return err
		}
		out, err = load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &acquirerOutput{Body: out}, nil
}

func (h *handler) simulate(ctx context.Context, in *simulateInput) (*simulateOutput, error) {
	amount, err := money.Parse(in.Amount)
	if err != nil || !amount.IsPositive() {
		return nil, fieldError("query.amount", "amount must be positive", in.Amount)
	}
	if in.Modality != Credit {
		in.Installments = 1
	}
	out := &simulateOutput{}
	err = h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		a, err := load(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		for _, r := range a.Rates {
			if r.Modality == in.Modality && r.Installments == in.Installments {
				res, err := Simulate(amount, Rate{Modality: r.Modality, Installments: int(r.Installments), FeePercent: r.FeePercent,
					SettlementDays: int(r.SettlementDays)}, a.AnticipateInstallments, price.Today())
				if err != nil {
					return err
				}
				out.Body.FeePercent, out.Body.Fee, out.Body.Net = r.FeePercent, res.Fee, res.Net
				for _, s := range res.Settlements {
					out.Body.Settlements = append(out.Body.Settlements, SimSettlement{Number: s.Number, Date: s.Date.Format(time.DateOnly), Amount: s.Amount})
				}
				return nil
			}
		}
		return huma.Error422UnprocessableEntity("this card machine has no fee for this modality")
	})
	if err != nil {
		return nil, notFound(err)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Apoio
// ---------------------------------------------------------------------------

// clean confere e arruma os campos: nome sem espaços sobrando, observação
// vazia = nenhuma, débito e Pix sempre em 1 vez, sem taxa repetida.
func clean(f AcquirerFields) (AcquirerFields, error) {
	f.Name = strings.TrimSpace(f.Name)
	if len([]rune(f.Name)) < 2 {
		return f, fieldError("body.name", "name is too short", f.Name)
	}
	if f.Notes != nil {
		if n := strings.TrimSpace(*f.Notes); n == "" {
			f.Notes = nil
		} else {
			f.Notes = &n
		}
	}
	seen := map[string]bool{}
	for i, r := range f.Rates {
		loc := fmt.Sprintf("body.rates[%d]", i)
		if r.Modality != Credit && r.Installments != 1 {
			return f, fieldError(loc+".installments", "debit and Pix are always 1 installment", r.Installments)
		}
		if r.FeePercent < 0 || r.FeePercent >= money.PercentFromInt(100) {
			return f, fieldError(loc+".feePercent", "fee must be between 0% and 100%", r.FeePercent)
		}
		k := key(r.Modality, r.Installments)
		if seen[k] {
			return f, fieldError(loc, "this fee is repeated", k)
		}
		seen[k] = true
	}
	return f, nil
}

func key(modality string, installments int16) string {
	return fmt.Sprintf("%s:%d", modality, installments)
}

func saveRates(ctx context.Context, tx postgres.Tx, id int64, rates []FeeRate) error {
	keep := make([]string, 0, len(rates))
	for _, r := range rates {
		keep = append(keep, key(r.Modality, r.Installments))
	}
	if err := tx.DeleteCardFeeRatesExcept(ctx, db.DeleteCardFeeRatesExceptParams{AcquirerID: id, Keep: keep}); err != nil {
		return err
	}
	for _, r := range rates {
		if err := tx.UpsertCardFeeRate(ctx, db.UpsertCardFeeRateParams{
			AcquirerID: id, Modality: r.Modality, Installments: r.Installments, FeePercent: r.FeePercent, SettlementDays: r.SettlementDays,
		}); err != nil {
			return err
		}
	}
	return nil
}

func checkAccount(ctx context.Context, tx postgres.Tx, id *int64) error {
	if id == nil {
		return nil
	}
	if _, err := tx.GetCompanyBankAccount(ctx, *id); errors.Is(err, pgx.ErrNoRows) {
		return fieldError("body.bankAccountId", "bank account not found", *id)
	} else if err != nil {
		return err
	}
	return nil
}

func load(ctx context.Context, tx postgres.Tx, id int64) (Acquirer, error) {
	a, err := tx.GetCardAcquirer(ctx, id)
	if err != nil {
		return Acquirer{}, err
	}
	list, err := withRates(ctx, tx, []db.CardAcquirer{a})
	if err != nil {
		return Acquirer{}, err
	}
	return list[0], nil
}

func withRates(ctx context.Context, tx postgres.Tx, rows []db.CardAcquirer) ([]Acquirer, error) {
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	rates, err := tx.ListCardFeeRates(ctx, ids)
	if err != nil {
		return nil, err
	}
	by := map[int64][]FeeRate{}
	for _, r := range rates {
		by[r.AcquirerID] = append(by[r.AcquirerID], FeeRate{
			Modality: r.Modality, Installments: r.Installments, FeePercent: r.FeePercent, SettlementDays: r.SettlementDays,
		})
	}
	out := make([]Acquirer, 0, len(rows))
	for _, r := range rows {
		rs := by[r.ID]
		if rs == nil {
			rs = []FeeRate{}
		}
		out = append(out, Acquirer{
			ID: r.ID, Name: r.Name, AnticipateInstallments: r.AnticipateInstallments, BankAccountID: r.BankAccountID,
			Active: r.Active, Notes: r.Notes, Rates: rs, Version: r.Version,
		})
	}
	return out, nil
}

func fieldError(location, msg string, value any) error {
	return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: location, Message: msg, Value: value})
}

func mapError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return huma.Error409Conflict("a card machine with this name already exists")
	}
	return err
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return huma.Error404NotFound("not found")
	}
	return err
}
