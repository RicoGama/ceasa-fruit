package cardfee

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
)

// Cartões a receber: os repasses previstos das maquininhas num período, para
// saber quando o dinheiro entra e conferir com o extrato da credenciadora.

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
}

type settlementsOutput struct {
	Body struct {
		Items []ExpectedSettlement `json:"items"`
		Days  []SettlementDay      `json:"days"`
		Total money.Money          `json:"total"`
	}
}

func registerSettlements(api huma.API, h *handler, tags []string) {
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-card-settlements", Method: http.MethodGet, Path: "/card-settlements",
		Summary: "Expected card machine deposits in a period (receipts not reversed)", Tags: tags,
	}, auth.ReceivablesView, auth.CardFeesEdit), h.settlements)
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
	if to.Sub(from) > 400*24*time.Hour {
		return nil, fieldError("query.to", "period too long (max 400 days)", in.To)
	}
	var acq *int64
	if in.AcquirerID > 0 {
		acq = &in.AcquirerID
	}
	out := &settlementsOutput{}
	out.Body.Items, out.Body.Days = []ExpectedSettlement{}, []SettlementDay{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListCardSettlements(ctx, db.ListCardSettlementsParams{DateFrom: from, DateTo: to, AcquirerID: acq})
		for _, r := range rows {
			day := r.ExpectedOn.Format(time.DateOnly)
			out.Body.Items = append(out.Body.Items, ExpectedSettlement{
				ID: r.ID, ExpectedOn: day, Amount: r.Amount, Number: r.Number, Installments: r.Installments, Modality: r.Modality,
				AcquirerID: r.AcquirerID, AcquirerName: r.AcquirerName, SaleID: r.SaleID, SaleNumber: r.SaleNumber,
				CustomerName: r.CustomerName, ReceivedOn: r.ReceivedOn.Format(time.DateOnly), ReceiptAmount: r.ReceiptAmount,
				ReceiptFee: deref(r.ReceiptFee), Authorization: r.CardAuthorization,
			})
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
