package cardfee

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
)

// Cartões a receber: os repasses previstos das maquininhas num período, para
// saber quando o dinheiro entra, e a conciliação: marcar o que caiu na conta
// (data e valor que realmente caiu), achar o que atrasou e as diferenças.

// ExpectedSettlement: um repasse previsto.
type ExpectedSettlement struct {
	ID            int64       `json:"id"`
	ExpectedOn    string      `json:"expectedOn" format:"date"`
	Amount        money.Money `json:"amount" doc:"Net of this installment"`
	Number        int16       `json:"number"`
	Installments  int32       `json:"installments"`
	Modality      string      `json:"modality" enum:"debit,credit,pix"`
	AcquirerID    int64       `json:"acquirerId"`
	AcquirerName  string      `json:"acquirerName"`
	SaleID        int64       `json:"saleId"`
	SaleNumber    int64       `json:"saleNumber"`
	CustomerName  string      `json:"customerName"`
	ReceivedOn    string      `json:"receivedOn" format:"date"`
	ReceiptAmount money.Money `json:"receiptAmount" doc:"Gross amount charged"`
	ReceiptFee    money.Money `json:"receiptFee"`
	Authorization *string     `json:"authorization"`
	// Conciliação
	Status        string       `json:"status" enum:"pending,overdue,settled,divergent" doc:"divergent = arrived with a different amount"`
	SettledOn     *string      `json:"settledOn" format:"date"`
	SettledAmount *money.Money `json:"settledAmount"`
	Difference    *money.Money `json:"difference" doc:"Settled − expected (negative = arrived less)"`
	SettledBy     *string      `json:"settledBy"`
	SettledAt     *time.Time   `json:"settledAt"`
	SettleNotes   *string      `json:"settleNotes"`
}

// SettlementTotals: os números do topo.
type SettlementTotals struct {
	OverdueTotal  money.Money `json:"overdueTotal" doc:"All overdue, regardless of the period"`
	OverdueCount  int32       `json:"overdueCount"`
	UpcomingTotal money.Money `json:"upcomingTotal" doc:"All still to arrive (today on)"`
	SettledTotal  money.Money `json:"settledTotal" doc:"Arrived, in the period"`
	Differences   money.Money `json:"differences" doc:"Sum of differences in the period"`
}

// SettlementDay: o total previsto de um dia.
type SettlementDay struct {
	Date  string      `json:"date" format:"date"`
	Total money.Money `json:"total"`
}

type settlementsInput struct {
	From       string `query:"from" format:"date" doc:"Empty = today"`
	To         string `query:"to" format:"date" doc:"Empty = 30 days after from"`
	AcquirerID int64  `query:"acquirerId" minimum:"0"`
	Status     string `query:"status" enum:"pending,overdue,settled,all" default:"all" doc:"overdue ignores from/to: every overdue one"`
}

type settlementsOutput struct {
	Body struct {
		Items  []ExpectedSettlement `json:"items"`
		Days   []SettlementDay      `json:"days"`
		Total  money.Money          `json:"total" doc:"Expected total of the items listed"`
		Totals SettlementTotals     `json:"totals"`
	}
}

type settleInput struct {
	Body struct {
		Items []struct {
			ID     int64        `json:"id" minimum:"1"`
			Amount *money.Money `json:"amount,omitempty" doc:"What really arrived (empty = the expected amount)"`
		} `json:"items" minItems:"1" maxItems:"500"`
		SettledOn string  `json:"settledOn,omitempty" format:"date" doc:"Day it arrived in the account (empty = today)"`
		Notes     *string `json:"notes,omitempty" maxLength:"300"`
	}
}

type unsettleInput struct {
	Body struct {
		IDs []int64 `json:"ids" minItems:"1" maxItems:"500"`
	}
}

type countOutput struct {
	Body struct {
		Updated int64 `json:"updated" doc:"How many changed (already settled or reversed ones are skipped)"`
	}
}

func registerSettlements(api huma.API, h *handler, tags []string) {
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-card-settlements", Method: http.MethodGet, Path: "/card-settlements",
		Summary: "Expected card machine deposits in a period (receipts not reversed)", Tags: tags,
	}, auth.ReceivablesView, auth.CardFeesEdit), h.settlements)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "settle-card-settlements", Method: http.MethodPost, Path: "/card-settlements/settle",
		Summary: "Mark expected deposits as arrived in the account (reconciliation)", Tags: tags,
	}, auth.ReceivablesEdit), h.settle)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "unsettle-card-settlements", Method: http.MethodPost, Path: "/card-settlements/unsettle",
		Summary: "Undo the reconciliation of deposits", Tags: tags,
	}, auth.ReceivablesEdit), h.unsettle)
}

func (h *handler) settlements(ctx context.Context, in *settlementsInput) (*settlementsOutput, error) {
	from := price.Today()
	if in.From != "" {
		d, err := time.Parse(time.DateOnly, in.From)
		if err != nil {
			return nil, fieldError("query.from", "invalid date", in.From)
		}
		from = d
	}
	to := from.AddDate(0, 0, 30)
	if in.To != "" {
		d, err := time.Parse(time.DateOnly, in.To)
		if err != nil || d.Before(from) {
			return nil, fieldError("query.to", "invalid date", in.To)
		}
		to = d
	}
	today := price.Today()
	if in.Status == "overdue" {
		from, to = today.AddDate(-2, 0, 0), today.AddDate(0, 0, -1)
	}
	if to.Sub(from) > 800*24*time.Hour {
		return nil, fieldError("query.to", "period too long (max 800 days)", in.To)
	}
	var acq *int64
	if in.AcquirerID > 0 {
		acq = &in.AcquirerID
	}
	out := &settlementsOutput{}
	out.Body.Items, out.Body.Days = []ExpectedSettlement{}, []SettlementDay{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		t, err := tx.CardSettlementTotals(ctx, db.CardSettlementTotalsParams{Today: today, AcquirerID: acq})
		if err != nil {
			return err
		}
		out.Body.Totals = SettlementTotals{OverdueTotal: t.OverdueTotal, OverdueCount: t.OverdueCount, UpcomingTotal: t.UpcomingTotal}
		rows, err := tx.ListCardSettlements(ctx, db.ListCardSettlementsParams{DateFrom: from, DateTo: to, AcquirerID: acq, Status: in.Status, Today: today})
		for _, r := range rows {
			day := r.ExpectedOn.Format(time.DateOnly)
			it := ExpectedSettlement{
				ID: r.ID, ExpectedOn: day, Amount: r.Amount, Number: r.Number, Installments: r.Installments, Modality: r.Modality,
				AcquirerID: r.AcquirerID, AcquirerName: r.AcquirerName, SaleID: r.SaleID, SaleNumber: r.SaleNumber,
				CustomerName: r.CustomerName, ReceivedOn: r.ReceivedOn.Format(time.DateOnly), ReceiptAmount: r.ReceiptAmount,
				ReceiptFee: deref(r.ReceiptFee), Authorization: r.CardAuthorization,
				SettledAmount: r.SettledAmount, SettledBy: r.SettledByName, SettledAt: r.SettledAt, SettleNotes: r.SettleNotes,
				Status: "pending",
			}
			switch {
			case r.SettledOn != nil:
				d := r.SettledOn.Format(time.DateOnly)
				diff := r.SettledAmount.Sub(r.Amount)
				it.SettledOn, it.Difference, it.Status = &d, &diff, "settled"
				if !diff.IsZero() {
					it.Status = "divergent"
				}
				out.Body.Totals.SettledTotal = out.Body.Totals.SettledTotal.Add(*r.SettledAmount)
				out.Body.Totals.Differences = out.Body.Totals.Differences.Add(diff)
			case r.ExpectedOn.Before(today):
				it.Status = "overdue"
			}
			out.Body.Items = append(out.Body.Items, it)
			if n := len(out.Body.Days); n == 0 || out.Body.Days[n-1].Date != day {
				out.Body.Days = append(out.Body.Days, SettlementDay{Date: day})
			}
			last := &out.Body.Days[len(out.Body.Days)-1]
			last.Total = last.Total.Add(r.Amount)
			out.Body.Total = out.Body.Total.Add(r.Amount)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func deref(m *money.Money) money.Money {
	if m == nil {
		return 0
	}
	return *m
}

func (h *handler) settle(ctx context.Context, in *settleInput) (*countOutput, error) {
	on := price.Today()
	if in.Body.SettledOn != "" {
		d, err := time.Parse(time.DateOnly, in.Body.SettledOn)
		if err != nil || d.After(on) {
			return nil, fieldError("body.settledOn", "date cannot be in the future", in.Body.SettledOn)
		}
		on = d
	}
	notes := in.Body.Notes
	if notes != nil {
		if t := strings.TrimSpace(*notes); t == "" {
			notes = nil
		} else {
			notes = &t
		}
	}
	for i, it := range in.Body.Items {
		if it.Amount != nil && it.Amount.IsNegative() {
			return nil, fieldError(fmt.Sprintf("body.items[%d].amount", i), "amount cannot be negative", *it.Amount)
		}
	}
	by := actorID(ctx)
	out := &countOutput{}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		for _, it := range in.Body.Items {
			n, err := tx.SettleCardSettlement(ctx, db.SettleCardSettlementParams{
				ID: it.ID, SettledOn: &on, SettledAmount: it.Amount, SettledBy: by, SettleNotes: notes,
			})
			if err != nil {
				return err
			}
			out.Body.Updated += n
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) unsettle(ctx context.Context, in *unsettleInput) (*countOutput, error) {
	out := &countOutput{}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.UnsettleCardSettlements(ctx, in.Body.IDs)
		out.Body.Updated = n
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func actorID(ctx context.Context) *int64 {
	if s, ok := auth.FromContext(ctx); ok && s != nil {
		id := s.UserID
		return &id
	}
	return nil
}
