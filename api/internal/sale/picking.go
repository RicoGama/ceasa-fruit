package sale

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
	"github.com/RicoGama/ceasa-fruit/api/internal/stock"
)

// PickLot: um lote na lista de separação.
type PickLot struct {
	LotID      int64             `json:"lotId"`
	Code       string            `json:"code"`
	Quantity   quantity.Quantity `json:"quantity" doc:"Plan: how much to take. Options: balance of the lot"`
	ReceivedOn string            `json:"receivedOn" format:"date"`
	Weekday    string            `json:"weekday" doc:"Label color"`
	Location   string            `json:"location"`
	Supplier   string            `json:"supplier"`
	State      string            `json:"state" enum:"ok,attention,critical,expired"`
}

// PickingLine: um item da venda e de onde ele deve sair.
type PickingLine struct {
	SaleItemID    int64              `json:"saleItemId"`
	ProductID     int64              `json:"productId"`
	ProductName   string             `json:"productName"`
	UnitLabel     string             `json:"unitLabel"`
	Quantity      quantity.Quantity  `json:"quantity"`
	StockQuantity *quantity.Quantity `json:"stockQuantity" doc:"Empty = packaging that varies: no automatic stock withdrawal"`
	StockUnit     string             `json:"stockUnit"`
	Plan          []PickLot          `json:"plan" doc:"Suggested: the lots that expire first"`
	Shortfall     quantity.Quantity  `json:"shortfall" doc:"Not in stock"`
	Options       []PickLot          `json:"options" doc:"Every lot of the product with balance (to choose the one read on the label)"`
}

type pickingOutput struct {
	Body struct {
		Lines []PickingLine `json:"lines"`
	}
}

func registerPicking(api huma.API, h *handler) {
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "sale-picking", Method: http.MethodGet, Path: "/sales/{id}/picking",
		Summary:     "Picking list: from which lots each item should leave",
		Description: "Suggestion only, nothing is reserved: the stock leaves when the sale is separated (or delivered).",
		Tags:        []string{"Sales"},
	}, auth.SalesView, auth.StockView), h.picking)
}

func (h *handler) picking(ctx context.Context, in *idInput) (*pickingOutput, error) {
	out := &pickingOutput{}
	out.Body.Lines = []PickingLine{}
	today := price.Today()
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		items, err := tx.ListSaleItems(ctx, in.ID)
		if err != nil {
			return err
		}
		// Saldos por produto, compartilhados entre os itens do mesmo produto.
		cands := map[int64][]stock.Candidate{}
		info := map[int64]PickLot{}
		units := map[int64]string{}
		for _, it := range items {
			if _, ok := cands[it.ProductID]; ok {
				continue
			}
			pid := it.ProductID
			conventional := "conventional" // a venda ainda não tem item Select (parte 2)
			rows, err := tx.ListLots(ctx, db.ListLotsParams{OnlyAvailable: true, ProductID: &pid, MaxRows: 200, Line: &conventional})
			if err != nil {
				return err
			}
			cands[pid] = []stock.Candidate{}
			for _, r := range rows {
				cands[pid] = append(cands[pid], stock.Candidate{ID: r.ID, Balance: r.Balance, ReceivedOn: r.ReceivedOn, ExpiresOn: r.ExpiresOn})
				sup := r.SupplierLegalName
				if r.SupplierTradeName != nil && *r.SupplierTradeName != "" {
					sup = *r.SupplierTradeName
				}
				info[r.ID] = PickLot{
					LotID: r.ID, Code: stock.Code(r.ID), ReceivedOn: r.ReceivedOn.Format(time.DateOnly), Weekday: stock.Weekday(r.ReceivedOn),
					Location: r.LocationName, Supplier: sup, State: stock.State(r.ExpiresOn, today),
				}
				units[pid] = r.StockUnit
			}
		}
		for _, it := range items {
			ln := PickingLine{
				SaleItemID: it.ID, ProductID: it.ProductID, ProductName: productName(it.ProductName, it.ProductVariety, it.ProductGrade),
				UnitLabel: it.UnitLabel, Quantity: it.Quantity, StockQuantity: it.StockQuantity, StockUnit: units[it.ProductID],
				Plan: []PickLot{}, Options: []PickLot{},
			}
			for _, c := range cands[it.ProductID] {
				o := info[c.ID]
				o.Quantity = c.Balance
				if c.Balance.IsPositive() {
					ln.Options = append(ln.Options, o)
				}
			}
			if it.StockQuantity != nil {
				takes, short := stock.Plan(cands[it.ProductID], *it.StockQuantity, nil)
				for _, t := range takes {
					p := info[t.LotID]
					p.Quantity = t.Quantity
					ln.Plan = append(ln.Plan, p)
					for i := range cands[it.ProductID] {
						if cands[it.ProductID][i].ID == t.LotID {
							cands[it.ProductID][i].Balance = cands[it.ProductID][i].Balance.Sub(t.Quantity)
						}
					}
				}
				ln.Shortfall = short
			}
			out.Body.Lines = append(out.Body.Lines, ln)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
