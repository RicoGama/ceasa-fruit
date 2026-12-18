// Package dashboard é o painel do gestor (Visão geral): cotações, vendas,
// compras, perdas e estoque por lote de verdade, num mês e num box (ou em
// todos). Tudo é calculado na hora a partir das tabelas de cada módulo; não
// há números guardados à parte.
package dashboard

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
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// Period: o mês escolhido e o anterior (para comparar).
type DashPeriod struct {
	Month    string    `json:"month" example:"2026-12"`
	From     time.Time `json:"from" format:"date"`
	To       time.Time `json:"to" format:"date" doc:"Last day counted (today, in the current month)"`
	PrevFrom time.Time `json:"prevFrom" format:"date"`
	PrevTo   time.Time `json:"prevTo" format:"date" doc:"Same number of days of the previous month, for a fair comparison"`
}

// Money2: um valor do período e o do período anterior.
type DashMoney2 struct {
	Value    money.Money `json:"value"`
	Previous money.Money `json:"previous"`
}

// Quotes: a caixa de pedidos (todo pedido que chega).
type DashQuotes struct {
	Open      int64 `json:"open" doc:"New or in progress, now"`
	Waiting   int64 `json:"waiting" doc:"Nobody picked them up yet"`
	Received  int64 `json:"received" doc:"Arrived in the period"`
	Converted int64 `json:"converted" doc:"Arrived in the period and became a sale"`
	Discarded int64 `json:"discarded" doc:"Discarded in the period (lost)"`
}

// DashProposals: propostas de preço respondidas no período (a versão mais
// nova de cada pedido).
type DashProposals struct {
	Sent          int64              `json:"sent"`
	Accepted      int64              `json:"accepted"`
	Lost          int64              `json:"lost"`
	Waiting       int64              `json:"waiting" doc:"Sent and still valid"`
	Expired       int64              `json:"expired" doc:"Sent and past validity without an answer"`
	AcceptedValue money.Money        `json:"acceptedValue"`
	LossReasons   []DashProposalLoss `json:"lossReasons"`
}

// DashProposalLoss: propostas perdidas por motivo.
type DashProposalLoss struct {
	Reason string `json:"reason" enum:"price,delivery,no_answer,bought_elsewhere,no_stock,other"`
	Count  int64  `json:"count"`
}

// Sales: vendas do período (sem as canceladas).
type DashSales struct {
	Count         int64       `json:"count"`
	CountPrevious int64       `json:"countPrevious"`
	Total         DashMoney2  `json:"total"`
	Customers     int64       `json:"customers"`
	AverageTicket money.Money `json:"averageTicket"`
}

// Purchases: entradas de fornecedor no período.
type DashPurchases struct {
	Entries int64             `json:"entries"`
	Total   DashMoney2        `json:"total"`
	Kg      quantity.Quantity `json:"kg"`
}

// Losses: perdas registradas nos lotes no período, ao custo.
type DashLosses struct {
	Count   int64             `json:"count"`
	Total   DashMoney2        `json:"total"`
	Kg      quantity.Quantity `json:"kg"`
	Reasons []DashLossReason  `json:"reasons"`
}

// LossReason: perdas por motivo.
type DashLossReason struct {
	Reason string      `json:"reason" enum:"damaged,overripe,rotten,temperature,other"`
	Total  money.Money `json:"total"`
	Count  int64       `json:"count"`
}

// Stock: o estoque de agora, por idade dos lotes.
type DashStock struct {
	Lots     int64             `json:"lots"`
	Value    money.Money       `json:"value" doc:"Balance × unit cost (consignment lots have no cost)"`
	Kg       quantity.Quantity `json:"kg"`
	Fresh    int64             `json:"fresh" doc:"Lots up to 2 days old"`
	Middle   int64             `json:"middle" doc:"3 to 5 days old"`
	Old      int64             `json:"old" doc:"More than 5 days old: should go first"`
	Held     int64             `json:"held" doc:"On hold (under evaluation)"`
	Priority int64             `json:"priority" doc:"Marked to go first"`
	Expiring int64             `json:"expiring" doc:"Expire within 2 days"`
}

// Product: uma linha da tabela por fruta.
type DashProduct struct {
	ID              int64             `json:"id"`
	Name            string            `json:"name"`
	Variety         *string           `json:"variety"`
	Category        string            `json:"category"`
	StockUnit       string            `json:"stockUnit"`
	HasWeight       bool              `json:"hasWeight" doc:"False: no average weight, so it counts 0 kg"`
	SalesValue      money.Money       `json:"salesValue"`
	SalesQty        quantity.Quantity `json:"salesQty" doc:"In the stock unit"`
	SalesKg         quantity.Quantity `json:"salesKg"`
	SalesKgPrev     quantity.Quantity `json:"salesKgPrev"`
	PurchasesValue  money.Money       `json:"purchasesValue"`
	PurchasesQty    quantity.Quantity `json:"purchasesQty"`
	PurchasesKg     quantity.Quantity `json:"purchasesKg"`
	PurchasesKgPrev quantity.Quantity `json:"purchasesKgPrev"`
	LossesQty       quantity.Quantity `json:"lossesQty"`
	LossesKg        quantity.Quantity `json:"lossesKg"`
	LossesValue     money.Money       `json:"lossesValue"`
	StockQty        quantity.Quantity `json:"stockQty"`
	StockKg         quantity.Quantity `json:"stockKg"`
	StockLots       int64             `json:"stockLots"`
}

// Day: vendas de um dia.
type DashDay struct {
	Day   time.Time   `json:"day" format:"date"`
	Count int64       `json:"count"`
	Total money.Money `json:"total"`
}

// Customer: os clientes que mais compraram.
type DashCustomer struct {
	ID    *int64      `json:"id"`
	Name  string      `json:"name"`
	Count int64       `json:"count"`
	Total money.Money `json:"total"`
}

// Attention: o que pede ação agora.
type DashAttention struct {
	InboxNew          int64 `json:"inboxNew"`
	WebPending        int64 `json:"webPending"`
	Shortages         int64 `json:"shortages" doc:"Confirmed orders the free stock does not cover (not yet acknowledged)"`
	LotsHeld          int64 `json:"lotsHeld"`
	LotsExpiring      int64 `json:"lotsExpiring"`
	PurchasesLate     int64 `json:"purchasesLate"`
	TransfersArriving int64 `json:"transfersArriving"`
}

// OpenOrder: um pedido da caixa ainda sem resposta.
type DashOpenOrder struct {
	ID           int64     `json:"id"`
	Source       string    `json:"source"`
	Status       string    `json:"status"`
	ReceivedAt   time.Time `json:"receivedAt"`
	Subject      *string   `json:"subject"`
	Who          string    `json:"who"`
	AssignedName *string   `json:"assignedName"`
}

// Dashboard: tudo o que o painel mostra.
type Dashboard struct {
	Period       DashPeriod      `json:"period"`
	Quotes       DashQuotes      `json:"quotes"`
	Proposals    DashProposals   `json:"proposals"`
	Sales        DashSales       `json:"sales"`
	Purchases    DashPurchases   `json:"purchases"`
	Losses       DashLosses      `json:"losses"`
	Stock        DashStock       `json:"stock"`
	Products     []DashProduct   `json:"products"`
	SalesByDay   []DashDay       `json:"salesByDay"`
	TopCustomers []DashCustomer  `json:"topCustomers"`
	Attention    DashAttention   `json:"attention"`
	OpenOrders   []DashOpenOrder `json:"openOrders"`
	ProductsNoKg int             `json:"productsWithoutWeight" doc:"Products in the table without average weight (their kg is 0)"`
}

type getInput struct {
	Month  string `query:"month" pattern:"^\\d{4}-(0[1-9]|1[0-2])$" doc:"YYYY-MM; empty = current month"`
	UnitID int64  `query:"unitId" doc:"Box; 0 = all boxes"`
}

type getOutput struct{ Body Dashboard }

// Register adiciona GET /dashboard (permissão dashboard.view).
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-dashboard", Method: http.MethodGet, Path: "/dashboard",
		Summary:     "Manager dashboard: quotes, sales, purchases, losses and stock",
		Description: "Month to date compared with the same days of the previous month. Dates are Rio days; kg uses the product average weight.",
		Tags:        []string{"Dashboard"},
	}, auth.DashboardView), h.get)
}

type handler struct{ db postgres.DB }

// PeriodOf: o mês (YYYY-MM) até hoje, e os mesmos dias do mês anterior.
func PeriodOf(month string, today time.Time) (DashPeriod, error) {
	from := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	if month != "" {
		t, err := time.Parse("2006-01", month)
		if err != nil {
			return DashPeriod{}, err
		}
		from = t
	}
	last := from.AddDate(0, 1, -1)
	to := last
	if !today.Before(from) && !today.After(last) {
		to = today
	}
	prevFrom := from.AddDate(0, -1, 0)
	prevLast := from.AddDate(0, 0, -1)
	prevTo := prevFrom.AddDate(0, 0, to.Day()-1)
	if prevTo.After(prevLast) {
		prevTo = prevLast
	}
	if to.Equal(last) { // mês inteiro: compara com o mês anterior inteiro
		prevTo = prevLast
	}
	return DashPeriod{Month: from.Format("2006-01"), From: from, To: to, PrevFrom: prevFrom, PrevTo: prevTo}, nil
}

func (h *handler) get(ctx context.Context, in *getInput) (*getOutput, error) {
	t := price.Today()
	today := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	p, err := PeriodOf(in.Month, today)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity("invalid month")
	}
	if p.From.After(today) {
		return nil, huma.Error422UnprocessableEntity("the month has not started yet")
	}
	var unit *int64
	if in.UnitID > 0 {
		unit = &in.UnitID
	}
	out := Dashboard{Period: p, Products: []DashProduct{}, SalesByDay: []DashDay{}, TopCustomers: []DashCustomer{}, OpenOrders: []DashOpenOrder{}}
	err = h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		return load(ctx, tx, p, today, unit, &out)
	})
	if err != nil {
		return nil, err
	}
	return &getOutput{Body: out}, nil
}

func load(ctx context.Context, tx postgres.Tx, p DashPeriod, today time.Time, unit *int64, out *Dashboard) error {
	q, err := tx.DashboardQuotes(ctx, db.DashboardQuotesParams{FromDay: p.From, ToDay: p.To})
	if err != nil {
		return err
	}
	out.Quotes = DashQuotes(q)

	pr, err := tx.DashboardProposals(ctx, db.DashboardProposalsParams{FromDay: p.From, ToDay: p.To, Today: today})
	if err != nil {
		return err
	}
	out.Proposals = DashProposals{Sent: pr.Sent, Accepted: pr.Accepted, Lost: pr.Lost, Waiting: pr.Waiting, Expired: pr.Expired,
		AcceptedValue: pr.AcceptedValue, LossReasons: []DashProposalLoss{}}
	lr, err := tx.DashboardProposalLossReasons(ctx, db.DashboardProposalLossReasonsParams{FromDay: p.From, ToDay: p.To})
	if err != nil {
		return err
	}
	for _, x := range lr {
		out.Proposals.LossReasons = append(out.Proposals.LossReasons, DashProposalLoss(x))
	}

	s, err := tx.DashboardSales(ctx, db.DashboardSalesParams{FromDay: p.From, ToDay: p.To, UnitID: unit})
	if err != nil {
		return err
	}
	sp, err := tx.DashboardSales(ctx, db.DashboardSalesParams{FromDay: p.PrevFrom, ToDay: p.PrevTo, UnitID: unit})
	if err != nil {
		return err
	}
	out.Sales = DashSales{Count: s.Count, CountPrevious: sp.Count, Total: DashMoney2{s.Total, sp.Total}, Customers: s.Customers}
	if s.Count > 0 {
		out.Sales.AverageTicket = money.Money(s.Total.Cents() / s.Count)
	}

	pu, err := tx.DashboardPurchases(ctx, db.DashboardPurchasesParams{FromDay: p.From, ToDay: p.To, UnitID: unit})
	if err != nil {
		return err
	}
	pp, err := tx.DashboardPurchases(ctx, db.DashboardPurchasesParams{FromDay: p.PrevFrom, ToDay: p.PrevTo, UnitID: unit})
	if err != nil {
		return err
	}
	out.Purchases = DashPurchases{Entries: pu.Entries, Total: DashMoney2{pu.Total, pp.Total}, Kg: pu.Kg}

	lo, err := tx.DashboardLosses(ctx, db.DashboardLossesParams{FromDay: p.From, ToDay: p.To, UnitID: unit})
	if err != nil {
		return err
	}
	lp, err := tx.DashboardLosses(ctx, db.DashboardLossesParams{FromDay: p.PrevFrom, ToDay: p.PrevTo, UnitID: unit})
	if err != nil {
		return err
	}
	reasons, err := tx.DashboardLossReasons(ctx, db.DashboardLossReasonsParams{FromDay: p.From, ToDay: p.To, UnitID: unit})
	if err != nil {
		return err
	}
	out.Losses = DashLosses{Count: lo.Count, Total: DashMoney2{lo.Total, lp.Total}, Kg: lo.Kg, Reasons: []DashLossReason{}}
	for _, r := range reasons {
		out.Losses.Reasons = append(out.Losses.Reasons, DashLossReason(r))
	}

	st, err := tx.DashboardStock(ctx, db.DashboardStockParams{Today: today, UnitID: unit})
	if err != nil {
		return err
	}
	out.Stock = DashStock(st)

	rows, err := tx.DashboardProducts(ctx, db.DashboardProductsParams{FromDay: p.From, ToDay: p.To, PrevFrom: p.PrevFrom, PrevTo: p.PrevTo, UnitID: unit})
	if err != nil {
		return err
	}
	for _, r := range rows {
		kg := func(q quantity.Quantity) quantity.Quantity {
			v, err := q.Mul(r.KgPerUnit)
			if err != nil {
				return 0
			}
			return v
		}
		if !r.HasWeight {
			out.ProductsNoKg++
		}
		out.Products = append(out.Products, DashProduct{
			ID: r.ProductID, Name: r.Name, Variety: r.Variety, Category: r.Category, StockUnit: r.StockUnit, HasWeight: r.HasWeight,
			SalesValue: r.SalesValue, SalesQty: r.SalesQty, SalesKg: kg(r.SalesQty), SalesKgPrev: kg(r.SalesQtyPrev),
			PurchasesValue: r.PurchasesValue, PurchasesQty: r.PurchasesQty, PurchasesKg: kg(r.PurchasesQty), PurchasesKgPrev: kg(r.PurchasesQtyPrev),
			LossesQty: r.LossesQty, LossesKg: kg(r.LossesQty), LossesValue: r.LossesValue,
			StockQty: r.StockQty, StockKg: kg(r.StockQty), StockLots: r.StockLots,
		})
	}

	days, err := tx.DashboardSalesByDay(ctx, db.DashboardSalesByDayParams{FromDay: p.From, ToDay: p.To, UnitID: unit})
	if err != nil {
		return err
	}
	for _, d := range days {
		out.SalesByDay = append(out.SalesByDay, DashDay(d))
	}
	top, err := tx.DashboardTopCustomers(ctx, db.DashboardTopCustomersParams{FromDay: p.From, ToDay: p.To, UnitID: unit})
	if err != nil {
		return err
	}
	for _, c := range top {
		out.TopCustomers = append(out.TopCustomers, DashCustomer{ID: c.CustomerID, Name: c.Name, Count: c.Count, Total: c.Total})
	}

	a, err := tx.DashboardAttention(ctx, db.DashboardAttentionParams{UnitID: unit, Today: today})
	if err != nil {
		return err
	}
	out.Attention = DashAttention{InboxNew: a.InboxNew, WebPending: a.WebPending, LotsHeld: a.LotsHeld, LotsExpiring: a.LotsExpiring,
		PurchasesLate: a.PurchasesLate, TransfersArriving: a.TransfersArriving}
	short, err := tx.ListShortages(ctx, db.ListShortagesParams{UnitID: unit})
	if err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, r := range short {
		if r.ShortageAckAt == nil && !seen[r.SaleID] {
			seen[r.SaleID] = true
		}
	}
	out.Attention.Shortages = int64(len(seen))

	open, err := tx.DashboardOpenInbox(ctx)
	if err != nil {
		return err
	}
	for _, o := range open {
		out.OpenOrders = append(out.OpenOrders, DashOpenOrder(o))
	}
	return nil
}
