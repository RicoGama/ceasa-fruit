// Package receivable cuida do dinheiro que entra pelas vendas (etapa 3):
// as contas a receber (as parcelas das vendas), os recebimentos com estorno,
// o caixa do turno e o limite de crédito do cliente.
package receivable

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/cardfee"
	"github.com/RicoGama/ceasa-fruit/api/internal/check"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
)

// ---------------------------------------------------------------------------
// Tipos da API
// ---------------------------------------------------------------------------

// ReceivableCustomer: o cliente da parcela.
type ReceivableCustomer struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Receivable: uma parcela a receber.
type Receivable struct {
	ID           int64               `json:"id" doc:"Installment id"`
	SaleID       int64               `json:"saleId"`
	SaleNumber   int64               `json:"saleNumber"`
	SaleStatus   string              `json:"saleStatus" enum:"confirmed,separated,delivered,cancelled"`
	Customer     *ReceivableCustomer `json:"customer"`
	Number       int16               `json:"number"`
	Installments int32               `json:"installments" doc:"How many installments the sale has"`
	DueDate      string              `json:"dueDate" format:"date"`
	Amount       money.Money         `json:"amount"`
	PaidAmount   money.Money         `json:"paidAmount"`
	Remaining    money.Money         `json:"remaining"`
	Method       string              `json:"method" enum:"cash,pix,card,boleto,check,credit" doc:"Planned payment method"`
	LateFee      *money.Money        `json:"lateFee,omitempty" doc:"Overdue boleto: late fee if paid today"`
	Interest     *money.Money        `json:"interest,omitempty" doc:"Overdue boleto: interest if paid today"`
	PaidAt       *time.Time          `json:"paidAt"`
	State        string              `json:"state" enum:"open,overdue,paid"`
}

// ReceivableTotals: quanto falta receber.
type ReceivableTotals struct {
	Overdue   money.Money `json:"overdue"`
	DueToday  money.Money `json:"dueToday"`
	Next7Days money.Money `json:"next7Days"`
	OpenTotal money.Money `json:"openTotal"`
}

// Receipt: um recebimento.
type Receipt struct {
	ID                int64        `json:"id"`
	InstallmentID     int64        `json:"installmentId"`
	InstallmentNumber int16        `json:"installmentNumber"`
	Amount            money.Money  `json:"amount" doc:"What pays the installment (without late fee and interest)"`
	LateFee           money.Money  `json:"lateFee"`
	Interest          money.Money  `json:"interest"`
	Total             money.Money  `json:"total" doc:"Amount + late fee + interest: what the customer paid"`
	Method            string       `json:"method" enum:"cash,pix,card,check,boleto,transfer"`
	ReceivedOn        string       `json:"receivedOn" format:"date"`
	CheckID           *int64       `json:"checkId"`
	CheckNumber       *string      `json:"checkNumber"`
	CheckStatus       *string      `json:"checkStatus"`
	CashSessionID     *int64       `json:"cashSessionId"`
	Notes             *string      `json:"notes"`
	CreatedBy         *string      `json:"createdBy"`
	CreatedAt         time.Time    `json:"createdAt"`
	ReversedAt        *time.Time   `json:"reversedAt"`
	ReversedBy        *string      `json:"reversedBy"`
	ReverseReason     *string      `json:"reverseReason"`
	Card              *ReceiptCard `json:"card" doc:"Card (or Pix on the card machine): machine, fee and when the money arrives"`
}

// ReceiptCard: o que a maquininha fez com o recebimento.
type ReceiptCard struct {
	AcquirerID    int64              `json:"acquirerId"`
	AcquirerName  string             `json:"acquirerName"`
	Modality      string             `json:"modality" enum:"debit,credit,pix"`
	Installments  int16              `json:"installments"`
	FeePercent    money.Percent      `json:"feePercent" doc:"The fee at the time of the receipt"`
	Fee           money.Money        `json:"fee"`
	Net           money.Money        `json:"net" doc:"What arrives in the bank account"`
	Authorization *string            `json:"authorization" doc:"NSU / authorization code on the slip"`
	Settlements   []CardSettlementIn `json:"settlements"`
}

// CardSettlementIn: um repasse previsto.
type CardSettlementIn struct {
	Number     int16       `json:"number"`
	ExpectedOn string      `json:"expectedOn" format:"date"`
	Amount     money.Money `json:"amount"`
}

// ReceiveCard: a maquininha usada no recebimento.
type ReceiveCard struct {
	AcquirerID    int64   `json:"acquirerId" minimum:"1"`
	Modality      string  `json:"modality" enum:"debit,credit,pix"`
	Installments  int16   `json:"installments,omitempty" minimum:"1" maximum:"12" doc:"Credit: number of installments (empty = 1)"`
	Authorization *string `json:"authorization,omitempty" maxLength:"40" doc:"NSU / authorization code on the slip"`
}

// CustomerCredit: a situação de crédito do cliente.
type CustomerCredit struct {
	CreditLimit *money.Money `json:"creditLimit" doc:"Empty = no limit"`
	OpenBalance money.Money  `json:"openBalance" doc:"Open installments of non-cancelled sales"`
	Overdue     money.Money  `json:"overdue"`
	Available   *money.Money `json:"available" doc:"Limit minus open balance (empty = no limit)"`
}

type listInput struct {
	State      string `query:"state" enum:"open,overdue,paid,all" default:"open"`
	CustomerID int64  `query:"customerId" minimum:"0"`
	DueFrom    string `query:"dueFrom" format:"date"`
	DueTo      string `query:"dueTo" format:"date"`
	Search     string `query:"search" maxLength:"60" doc:"Sale number or customer name"`
	Page       int32  `query:"page" minimum:"1" default:"1"`
	PageSize   int32  `query:"pageSize" minimum:"1" maximum:"100" default:"50"`
}

type listOutput struct {
	Body struct {
		Items  []Receivable     `json:"items"`
		Total  int64            `json:"total"`
		Totals ReceivableTotals `json:"totals" doc:"Whole open balance, ignoring filters"`
	}
}

type saleIDInput struct {
	ID int64 `path:"id"`
}

type receiptsOutput struct {
	Body struct {
		Items []Receipt `json:"items"`
	}
}

type receiveInput struct {
	ID   int64 `path:"id" doc:"Installment id"`
	Body struct {
		Amount     money.Money        `json:"amount" doc:"What pays the installment"`
		LateFee    money.Money        `json:"lateFee,omitempty" doc:"Late fee charged on top (only after the due date)"`
		Interest   money.Money        `json:"interest,omitempty" doc:"Interest charged on top (only after the due date)"`
		Method     string             `json:"method" enum:"cash,pix,card,check,boleto,transfer"`
		ReceivedOn string             `json:"receivedOn,omitempty" format:"date" doc:"Empty = today"`
		CheckID    *int64             `json:"checkId,omitempty" minimum:"1" doc:"Method check: a check already registered"`
		Check      *check.CheckFields `json:"check,omitempty" doc:"Method check: register the check now, in the same transaction"`
		Notes      *string            `json:"notes,omitempty" maxLength:"300"`
		Card       *ReceiveCard       `json:"card,omitempty" doc:"Method card (required when there are card machines registered) or Pix on the card machine"`
	}
}

type receiptOutput struct{ Body Receipt }

type reverseInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Reason string `json:"reason" minLength:"3" maxLength:"300"`
	}
}

type customerIDInput struct {
	ID int64 `path:"id"`
}

type creditOutput struct{ Body CustomerCredit }

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

type handler struct{ db postgres.DB }

// Register adiciona as rotas de contas a receber, caixa e crédito.
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	tags := []string{"Receivables"}

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-receivables", Method: http.MethodGet, Path: "/receivables",
		Summary: "Installments to receive, with the open balance totals", Tags: tags,
	}, auth.ReceivablesView), h.list)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-sale-receipts", Method: http.MethodGet, Path: "/sales/{id}/receipts",
		Summary: "Receipts of a sale, reversed ones included", Tags: tags,
	}, auth.SalesView, auth.ReceivablesView, auth.CashOperate), h.saleReceipts)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "receive-installment", Method: http.MethodPost, Path: "/receivables/{id}/receipts",
		Summary: "Receive (all or part of) an installment",
		Description: "Cash goes into the receiver's open cash session. Whoever only operates a cash register " +
			"(cash.operate) receives today, into their own session. A check can be registered in the same call.",
		Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.ReceivablesEdit, auth.CashOperate), h.receive)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "reverse-receipt", Method: http.MethodPost, Path: "/receipts/{id}/reverse",
		Summary:     "Reverse a receipt",
		Description: "The installment reopens. Receipts are never deleted. A cash operator can only reverse their own, while the session is open.",
		Tags:        tags,
	}, auth.ReceivablesEdit, auth.CashOperate), h.reverse)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-customer-credit", Method: http.MethodGet, Path: "/customers/{id}/credit",
		Summary: "Credit situation of a customer: limit, open balance, overdue", Tags: tags,
	}, auth.SalesView, auth.CustomersView, auth.ReceivablesView), h.credit)

	registerCash(api, h)
	registerLateCharges(api, h)
	registerRegisters(api, h)
}

func (h *handler) list(ctx context.Context, in *listInput) (*listOutput, error) {
	var from, to *time.Time
	for _, p := range []struct {
		s   string
		dst **time.Time
		loc string
	}{{in.DueFrom, &from, "query.dueFrom"}, {in.DueTo, &to, "query.dueTo"}} {
		if p.s == "" {
			continue
		}
		d, err := time.Parse(time.DateOnly, p.s)
		if err != nil {
			return nil, fieldError(p.loc, "invalid date", p.s)
		}
		*p.dst = &d
	}
	var state, search *string
	var customer *int64
	if in.State != "all" {
		state = &in.State
	}
	if s := strings.TrimSpace(in.Search); s != "" {
		search = &s
	}
	if in.CustomerID > 0 {
		customer = &in.CustomerID
	}
	today := price.Today()
	out := &listOutput{}
	out.Body.Items = []Receivable{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListReceivables(ctx, db.ListReceivablesParams{
			DueState: state, Today: today, CustomerID: customer, DueFrom: from, DueTo: to, Search: search,
			MaxRows: in.PageSize, Skip: (in.Page - 1) * in.PageSize,
		})
		if err != nil {
			return err
		}
		rules, err := LoadLateChargeRules(ctx, tx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			it := fromRow(r, today)
			// Boleto vencido: a multa e os juros se pagar hoje (o caixa pode mudar ou dispensar).
			if it.State == "overdue" && it.Method == "boleto" {
				fee, interest, err := rules.For(it.Remaining, r.DueDate, today)
				if err != nil {
					return err
				}
				it.LateFee, it.Interest = &fee, &interest
			}
			out.Body.Items = append(out.Body.Items, it)
		}
		if out.Body.Total, err = tx.CountReceivables(ctx, db.CountReceivablesParams{
			DueState: state, Today: today, CustomerID: customer, DueFrom: from, DueTo: to, Search: search,
		}); err != nil {
			return err
		}
		t, err := tx.ReceivableTotals(ctx, db.ReceivableTotalsParams{Today: today, WeekEnd: today.AddDate(0, 0, 7)})
		out.Body.Totals = ReceivableTotals{Overdue: t.Overdue, DueToday: t.DueToday, Next7Days: t.Next7Days, OpenTotal: t.OpenTotal}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) saleReceipts(ctx context.Context, in *saleIDInput) (*receiptsOutput, error) {
	out := &receiptsOutput{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out.Body.Items, err = saleReceipts(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) receive(ctx context.Context, in *receiveInput) (*receiptOutput, error) {
	b := in.Body
	sess, _ := auth.FromContext(ctx)
	full := sess != nil && sess.Can(auth.ReceivablesEdit)
	today := price.Today()
	on := today
	if b.ReceivedOn != "" {
		d, err := time.Parse(time.DateOnly, b.ReceivedOn)
		if err != nil {
			return nil, fieldError("body.receivedOn", "invalid date", b.ReceivedOn)
		}
		on = d
	}
	if on.After(today) {
		return nil, fieldError("body.receivedOn", "date cannot be in the future", b.ReceivedOn)
	}
	if !full && !on.Equal(today) {
		return nil, fieldError("body.receivedOn", "at the cash register, receipts are always today", b.ReceivedOn)
	}
	if !b.Amount.IsPositive() {
		return nil, fieldError("body.amount", "amount must be positive", b.Amount)
	}
	if b.LateFee.IsNegative() || b.Interest.IsNegative() {
		return nil, fieldError("body.lateFee", "late fee and interest cannot be negative", b.LateFee)
	}
	// O que o cliente paga: a parcela + multa + juros.
	total := b.Amount.Add(b.LateFee).Add(b.Interest)
	if b.Method == "check" && b.CheckID == nil && b.Check == nil {
		return nil, fieldError("body.check", "inform the check", nil)
	}
	if b.Method != "check" && (b.CheckID != nil || b.Check != nil) {
		return nil, fieldError("body.method", "a check was informed but the method is not check", b.Method)
	}
	if b.Card != nil {
		if b.Card.Installments == 0 {
			b.Card.Installments = 1
		}
		switch {
		case b.Method == "card" && b.Card.Modality == cardfee.Pix:
			return nil, fieldError("body.card.modality", "Pix on the card machine is received as Pix", b.Card.Modality)
		case b.Method == "pix" && b.Card.Modality != cardfee.Pix:
			return nil, fieldError("body.card.modality", "a Pix receipt can only use the Pix modality", b.Card.Modality)
		case b.Method != "card" && b.Method != "pix":
			return nil, fieldError("body.card", "a card machine was informed but the method is not card", b.Method)
		case b.Card.Modality != cardfee.Credit && b.Card.Installments != 1:
			return nil, fieldError("body.card.installments", "debit and Pix are always 1 installment", b.Card.Installments)
		}
	}
	notes := trim(b.Notes)
	var out Receipt
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		inst, err := tx.GetInstallmentForUpdate(ctx, in.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return huma.Error404NotFound("installment not found")
		}
		if err != nil {
			return err
		}
		if inst.SaleStatus == "cancelled" {
			return huma.Error409Conflict("the sale was cancelled")
		}
		remaining := inst.Amount.Sub(inst.PaidAmount)
		if !remaining.IsPositive() {
			return huma.Error409Conflict("this installment is already paid")
		}
		if b.Amount > remaining {
			return fieldError("body.amount", fmt.Sprintf("amount above what is left to receive (%s)", remaining), b.Amount)
		}
		if (b.LateFee.IsPositive() || b.Interest.IsPositive()) && !on.After(inst.DueDate) {
			return fieldError("body.lateFee", "late fee and interest only after the due date", b.LateFee)
		}

		// Caixa: dinheiro entra no caixa aberto de quem recebe; quem só opera
		// caixa recebe sempre nele.
		var sessionID *int64
		if sess != nil {
			open, err := tx.GetOpenCashSession(ctx, sess.UserID)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err == nil {
				sessionID = &open.ID
			}
		}
		if sessionID == nil && (b.Method == "cash" || !full) {
			return huma.Error409Conflict("open your cash register first")
		}

		// Cheque: um já cadastrado (pode pagar várias parcelas) ou um novo.
		var checkID *int64
		switch {
		case b.CheckID != nil:
			c, err := tx.GetReceivedCheckForReceipt(ctx, *b.CheckID)
			if errors.Is(err, pgx.ErrNoRows) {
				return fieldError("body.checkId", "check not found", *b.CheckID)
			}
			if err != nil {
				return err
			}
			if c.Direction != "received" || (c.Status != check.StatusInHand && c.Status != check.StatusDeposited && c.Status != check.StatusCleared) {
				return fieldError("body.checkId", "this check cannot pay installments in its current status", *b.CheckID)
			}
			used, err := tx.SumCheckActiveReceipts(ctx, b.CheckID)
			if err != nil {
				return err
			}
			if used.Add(total) > c.Amount {
				return fieldError("body.amount", fmt.Sprintf("the check has only %s left to use", c.Amount.Sub(used)), b.Amount)
			}
			checkID = b.CheckID
		case b.Check != nil:
			if b.Check.Amount < total {
				return fieldError("body.check.amount", "the check is smaller than the amount received", b.Check.Amount)
			}
			id, err := check.CreateReceived(ctx, tx, *b.Check, inst.CustomerID, "body.check")
			if err != nil {
				return err
			}
			checkID = &id
		}

		// Cartão: com maquininha cadastrada, ela é obrigatória; a taxa da
		// época fica gravada (mudar a taxa depois não muda o passado).
		params := db.CreateReceiptParams{
			SaleID: inst.SaleID, InstallmentID: inst.ID, Amount: b.Amount, LateFee: b.LateFee, Interest: b.Interest, Method: b.Method, ReceivedOn: on,
			CashSessionID: sessionID, CheckID: checkID, Notes: notes, CreatedBy: actor(ctx),
		}
		var settlements []cardfee.Settlement
		if b.Card == nil && b.Method == "card" {
			n, err := tx.CountActiveCardAcquirers(ctx)
			if err != nil {
				return err
			}
			if n > 0 {
				return fieldError("body.card", "choose the card machine", nil)
			}
		}
		if c := b.Card; c != nil {
			rate, err := tx.GetCardRateForReceipt(ctx, db.GetCardRateForReceiptParams{AcquirerID: c.AcquirerID, Modality: c.Modality, Installments: c.Installments})
			if errors.Is(err, pgx.ErrNoRows) {
				return fieldError("body.card", "this card machine has no fee for this modality", c)
			}
			if err != nil {
				return err
			}
			res, err := cardfee.Simulate(total, cardfee.Rate{Modality: c.Modality, Installments: int(c.Installments),
				FeePercent: rate.FeePercent, SettlementDays: int(rate.SettlementDays)}, rate.AnticipateInstallments, on)
			if err != nil {
				return err
			}
			mod := c.Modality
			params.CardAcquirerID, params.CardModality, params.CardInstallments = &rate.ID, &mod, &c.Installments
			params.CardFeePercent, params.CardFee, params.CardNet = &rate.FeePercent, &res.Fee, &res.Net
			params.CardAuthorization = trim(c.Authorization)
			settlements = res.Settlements
		}
		id, err := tx.CreateReceipt(ctx, params)
		if err != nil {
			return err
		}
		for _, st := range settlements {
			if err := tx.CreateCardSettlement(ctx, db.CreateCardSettlementParams{
				ReceiptID: id, Number: int16(st.Number), ExpectedOn: st.Date, Amount: st.Amount,
			}); err != nil {
				return err
			}
		}
		if err := tx.AddInstallmentPaid(ctx, db.AddInstallmentPaidParams{ID: inst.ID, Delta: b.Amount}); err != nil {
			return err
		}
		out, err = loadReceipt(ctx, tx, inst.SaleID, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &receiptOutput{Body: out}, nil
}

func (h *handler) reverse(ctx context.Context, in *reverseInput) (*receiptOutput, error) {
	reason := strings.TrimSpace(in.Body.Reason)
	sess, _ := auth.FromContext(ctx)
	var out Receipt
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		r, err := tx.GetReceiptForUpdate(ctx, in.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return huma.Error404NotFound("receipt not found")
		}
		if err != nil {
			return err
		}
		if r.ReversedAt != nil {
			return huma.Error409Conflict("this receipt was already reversed")
		}
		// Quem só opera caixa estorna o que recebeu no próprio caixa, ainda aberto.
		if sess == nil || !sess.Can(auth.ReceivablesEdit) {
			if sess == nil || r.SessionUserID == nil || *r.SessionUserID != sess.UserID || r.SessionClosedAt != nil {
				return huma.Error403Forbidden("you can only reverse receipts of your own open cash register")
			}
		}
		if _, err := tx.GetInstallmentForUpdate(ctx, r.InstallmentID); err != nil {
			return err
		}
		n, err := tx.ReverseReceipt(ctx, db.ReverseReceiptParams{ID: r.ID, ReverseReason: &reason, ReversedBy: actor(ctx)})
		if err != nil {
			return err
		}
		if n == 0 {
			return huma.Error409Conflict("this receipt was already reversed")
		}
		if err := tx.AddInstallmentPaid(ctx, db.AddInstallmentPaidParams{ID: r.InstallmentID, Delta: r.Amount.Neg()}); err != nil {
			return err
		}
		out, err = loadReceipt(ctx, tx, r.SaleID, r.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &receiptOutput{Body: out}, nil
}

func (h *handler) credit(ctx context.Context, in *customerIDInput) (*creditOutput, error) {
	var out CustomerCredit
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = Credit(ctx, tx, in.ID, nil)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, huma.Error404NotFound("customer not found")
	}
	if err != nil {
		return nil, err
	}
	return &creditOutput{Body: out}, nil
}

// Credit: a situação de crédito do cliente, sem contar a venda excludeSale
// (a que está sendo alterada). A venda usa isto para conferir o limite.
func Credit(ctx context.Context, tx postgres.Tx, customerID int64, excludeSale *int64) (CustomerCredit, error) {
	c, err := tx.CustomerCredit(ctx, db.CustomerCreditParams{CustomerID: customerID, ExcludeSaleID: excludeSale, Today: price.Today()})
	if err != nil {
		return CustomerCredit{}, err
	}
	out := CustomerCredit{CreditLimit: c.CreditLimit, OpenBalance: c.OpenBalance, Overdue: c.Overdue}
	if c.CreditLimit != nil {
		a := c.CreditLimit.Sub(c.OpenBalance)
		out.Available = &a
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Auxiliares
// ---------------------------------------------------------------------------

func fromRow(r db.ListReceivablesRow, today time.Time) Receivable {
	out := Receivable{
		ID: r.ID, SaleID: r.SaleID, SaleNumber: r.SaleNumber, SaleStatus: r.SaleStatus, Number: r.Number,
		Installments: r.Installments, DueDate: r.DueDate.Format(time.DateOnly), Amount: r.Amount,
		PaidAmount: r.PaidAmount, Remaining: r.Amount.Sub(r.PaidAmount), Method: r.Method, PaidAt: r.PaidAt,
	}
	switch {
	case r.PaidAt != nil:
		out.State = "paid"
	case r.DueDate.Before(today):
		out.State = "overdue"
	default:
		out.State = "open"
	}
	if r.CustomerID != nil {
		name := deref(r.CustomerLegalName)
		if r.CustomerTradeName != nil && *r.CustomerTradeName != "" {
			name = *r.CustomerTradeName
		}
		out.Customer = &ReceivableCustomer{ID: *r.CustomerID, Name: name}
	}
	return out
}

func saleReceipts(ctx context.Context, tx postgres.Tx, saleID int64) ([]Receipt, error) {
	rows, err := tx.ListSaleReceipts(ctx, saleID)
	if err != nil {
		return nil, err
	}
	sets, err := tx.ListSaleCardSettlements(ctx, saleID)
	if err != nil {
		return nil, err
	}
	bySettle := map[int64][]CardSettlementIn{}
	for _, st := range sets {
		bySettle[st.ReceiptID] = append(bySettle[st.ReceiptID], CardSettlementIn{Number: st.Number, ExpectedOn: st.ExpectedOn.Format(time.DateOnly), Amount: st.Amount})
	}
	out := []Receipt{}
	for _, r := range rows {
		rec := Receipt{
			ID: r.ID, InstallmentID: r.InstallmentID, InstallmentNumber: r.InstallmentNumber, Amount: r.Amount,
			LateFee: r.LateFee, Interest: r.Interest, Total: r.Amount.Add(r.LateFee).Add(r.Interest),
			Method: r.Method, ReceivedOn: r.ReceivedOn.Format(time.DateOnly), CheckID: r.CheckID, CheckNumber: r.CheckNumber,
			CheckStatus: r.CheckStatus, CashSessionID: r.CashSessionID, Notes: r.Notes, CreatedBy: r.CreatedByName,
			CreatedAt: r.CreatedAt, ReversedAt: r.ReversedAt, ReversedBy: r.ReversedByName, ReverseReason: r.ReverseReason,
		}
		if r.CardAcquirerID != nil {
			st := bySettle[r.ID]
			if st == nil {
				st = []CardSettlementIn{}
			}
			rec.Card = &ReceiptCard{
				AcquirerID: *r.CardAcquirerID, AcquirerName: deref(r.CardAcquirerName), Modality: deref(r.CardModality),
				Installments: deref16(r.CardInstallments), FeePercent: derefP(r.CardFeePercent), Fee: derefM(r.CardFee),
				Net: derefM(r.CardNet), Authorization: r.CardAuthorization, Settlements: st,
			}
		}
		out = append(out, rec)
	}
	return out, nil
}

func loadReceipt(ctx context.Context, tx postgres.Tx, saleID, id int64) (Receipt, error) {
	all, err := saleReceipts(ctx, tx, saleID)
	if err != nil {
		return Receipt{}, err
	}
	for _, r := range all {
		if r.ID == id {
			return r, nil
		}
	}
	return Receipt{}, pgx.ErrNoRows
}

func trim(s *string) *string {
	if s == nil {
		return nil
	}
	if t := strings.TrimSpace(*s); t != "" {
		return &t
	}
	return nil
}

func deref16(v *int16) int16 {
	if v == nil {
		return 0
	}
	return *v
}

func derefP(v *money.Percent) money.Percent {
	if v == nil {
		return 0
	}
	return *v
}

func derefM(v *money.Money) money.Money {
	if v == nil {
		return 0
	}
	return *v
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func actor(ctx context.Context) *int64 {
	if s, ok := auth.FromContext(ctx); ok {
		return &s.UserID
	}
	return nil
}

func fieldError(location, msg string, v any) error {
	return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: location, Message: msg, Value: v})
}
