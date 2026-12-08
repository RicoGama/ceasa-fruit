package receivable

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// LateChargeRules: multa e juros de atraso (resposta 4.7 do box: multa de 2%
// e juros de R$ 2,21 ao dia).
type LateChargeRules struct {
	LateFeePercent money.Percent `json:"lateFeePercent" doc:"Late fee on the amount paid late (2 = 2%)"`
	DailyInterest  money.Money   `json:"dailyInterest" doc:"Interest per day late, a fixed amount"`
}

// DefaultLateChargeRules: as do box, enquanto a empresa não estiver cadastrada.
var DefaultLateChargeRules = LateChargeRules{LateFeePercent: money.MustParsePercent("2"), DailyInterest: money.MustParse("2.21")}

// For: a multa e os juros de quem paga principal com atraso, de due até on.
// Em dia (ou antes), nada.
func (r LateChargeRules) For(principal money.Money, due, on time.Time) (fee, interest money.Money, err error) {
	days := int64(on.Sub(due).Hours() / 24)
	if days <= 0 || !principal.IsPositive() {
		return 0, 0, nil
	}
	fee, err = principal.Percent(r.LateFeePercent)
	return fee, money.Money(int64(r.DailyInterest) * days), err
}

// LoadLateChargeRules: as regras da empresa.
func LoadLateChargeRules(ctx context.Context, tx postgres.Tx) (LateChargeRules, error) {
	r, err := tx.GetLateChargeRules(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return DefaultLateChargeRules, nil
	}
	if err != nil {
		return LateChargeRules{}, err
	}
	return LateChargeRules{LateFeePercent: r.LateFeePercent, DailyInterest: r.DailyInterest}, nil
}

type lateChargeRulesOutput struct{ Body LateChargeRules }

type updateLateChargeRulesInput struct {
	Body LateChargeRules
}

func registerLateCharges(api huma.API, h *handler) {
	tags := []string{"Receivables"}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-late-charge-rules", Method: http.MethodGet, Path: "/late-charge-rules",
		Summary: "Late fee and daily interest charged on overdue installments", Tags: tags,
	}, auth.ReceivablesView, auth.CashOperate, auth.SalesView), h.getLateCharges)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-late-charge-rules", Method: http.MethodPut, Path: "/late-charge-rules",
		Summary: "Change the late fee and the daily interest", Tags: tags,
	}, auth.ReceivablesEdit), h.updateLateCharges)
}

func (h *handler) getLateCharges(ctx context.Context, _ *struct{}) (*lateChargeRulesOutput, error) {
	var out LateChargeRules
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = LoadLateChargeRules(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &lateChargeRulesOutput{Body: out}, nil
}

func (h *handler) updateLateCharges(ctx context.Context, in *updateLateChargeRulesInput) (*lateChargeRulesOutput, error) {
	b := in.Body
	if b.LateFeePercent < 0 || b.LateFeePercent > money.MustParsePercent("100") {
		return nil, fieldError("body.lateFeePercent", "the late fee must be between 0 and 100%", b.LateFeePercent)
	}
	if b.DailyInterest < 0 {
		return nil, fieldError("body.dailyInterest", "the daily interest cannot be negative", b.DailyInterest)
	}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.UpdateLateChargeRules(ctx, db.UpdateLateChargeRulesParams{LateFeePercent: b.LateFeePercent, DailyInterest: b.DailyInterest})
		if err != nil {
			return err
		}
		if n == 0 {
			return huma.Error409Conflict("register the company first")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &lateChargeRulesOutput{Body: b}, nil
}
