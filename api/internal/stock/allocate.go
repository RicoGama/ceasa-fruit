package stock

import (
	"context"
	"fmt"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// StockShortfall: o que faltou no estoque para um item da venda.
type StockShortfall struct {
	SaleItemID int64             `json:"saleItemId"`
	ProductID  int64             `json:"productId"`
	Quantity   quantity.Quantity `json:"quantity" doc:"Stock units that were not in stock"`
}

// Allocate dá baixa no estoque dos itens da venda, na mesma transação da
// mudança de situação. picks: o lote lido na etiqueta para um item (id do
// item → id do lote); os outros saem do lote que vence primeiro. O item
// Select só sai de lote Select; o convencional, de lote convencional. Item sem
// quantidade em estoque (embalagem que varia) fica sem baixa. O que faltar
// volta em shortfall: a venda sem estoque é permitida, com aviso.
func Allocate(ctx context.Context, tx postgres.Tx, saleID int64, picks map[int64]int64, by *int64) ([]StockShortfall, error) {
	items, err := tx.ListSaleStockItems(ctx, saleID) // ordenados pelo produto
	if err != nil {
		return nil, err
	}
	unitID, err := tx.GetSaleUnit(ctx, saleID) // só sai de lote do box da venda
	if err != nil {
		return nil, err
	}
	var shortfalls []StockShortfall
	var lots map[int64]*Candidate // lotes travados do produto e da linha da vez
	var order []int64
	current, currentLine := int64(-1), ""
	for _, it := range items {
		if it.StockQuantity == nil || !it.StockQuantity.IsPositive() {
			continue
		}
		// Trava os lotes do produto (e da linha) uma vez, na ordem do id
		// (produtos em ordem crescente, convencional antes de Select): duas
		// separações ao mesmo tempo não se travam.
		if it.ProductID != current || it.Line != currentLine {
			current, currentLine = it.ProductID, it.Line
			rows, err := tx.LockProductLots(ctx, db.LockProductLotsParams{ProductID: it.ProductID, Line: it.Line, UnitID: unitID})
			if err != nil {
				return nil, err
			}
			lots, order = map[int64]*Candidate{}, nil
			for _, r := range rows {
				lots[r.ID] = &Candidate{ID: r.ID, Balance: r.Balance, ReceivedOn: r.ReceivedOn, ExpiresOn: r.ExpiresOn, Priority: r.Priority}
				order = append(order, r.ID)
			}
		}
		var preferred *int64
		if lot, ok := picks[it.ID]; ok {
			if _, has := lots[lot]; !has {
				if lu, err := tx.GetLot(ctx, lot); err == nil && lu.ProductID == it.ProductID && lu.HoldReason != nil && lu.Balance.IsPositive() {
					return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
						Location: "body.picks", Message: fmt.Sprintf("lot %s is on hold (under evaluation): %s", Code(lot), *lu.HoldReason), Value: lot,
					})
				}
				if lu, err := tx.GetLot(ctx, lot); err == nil && lu.ProductID == it.ProductID && lu.Line == it.Line && lu.UnitID != unitID &&
					lu.Balance.IsPositive() {
					return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
						Location: "body.picks", Message: fmt.Sprintf("lot %s is in another box (%s)", Code(lot), lu.UnitName), Value: lot,
					})
				}
				if l, err := tx.GetLotLine(ctx, lot); err == nil && l.ProductID == it.ProductID && l.Line != it.Line {
					return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
						Location: "body.picks", Message: wrongLine(lot, it.Line), Value: lot,
					})
				}
				return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
					Location: "body.picks", Message: fmt.Sprintf("lot %s is not of this product or has no balance", Code(lot)), Value: lot,
				})
			}
			preferred = &lot
		}
		cands := make([]Candidate, 0, len(order))
		for _, id := range order {
			cands = append(cands, *lots[id])
		}
		takes, short := Plan(cands, *it.StockQuantity, preferred)
		for _, t := range takes {
			lots[t.LotID].Balance = lots[t.LotID].Balance.Sub(t.Quantity)
			if err := tx.AddLotBalance(ctx, db.AddLotBalanceParams{ID: t.LotID, Delta: t.Quantity.Neg()}); err != nil {
				return nil, err
			}
			if err := tx.CreateSaleItemLot(ctx, db.CreateSaleItemLotParams{SaleItemID: it.ID, LotID: t.LotID, Quantity: t.Quantity}); err != nil {
				return nil, err
			}
			if err := tx.CreateStockMovement(ctx, db.CreateStockMovementParams{
				LotID: t.LotID, Kind: "sale", Quantity: t.Quantity.Neg(), SaleID: &saleID, CreatedBy: by,
			}); err != nil {
				return nil, err
			}
		}
		if short.IsPositive() {
			shortfalls = append(shortfalls, StockShortfall{SaleItemID: it.ID, ProductID: it.ProductID, Quantity: short})
		}
	}
	return shortfalls, nil
}

// Release devolve ao estoque o que a venda tirou (venda cancelada depois de
// separada): cada lote volta a ter o saldo, com uma movimentação de devolução.
func Release(ctx context.Context, tx postgres.Tx, saleID int64, by *int64) error {
	rows, err := tx.ListSaleLots(ctx, saleID)
	if err != nil || len(rows) == 0 {
		return err
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.LotID)
	}
	slices.Sort(ids)
	if _, err := tx.LockLots(ctx, slices.Compact(ids)); err != nil {
		return err
	}
	for _, r := range rows {
		if err := tx.AddLotBalance(ctx, db.AddLotBalanceParams{ID: r.LotID, Delta: r.Quantity}); err != nil {
			return err
		}
		if err := tx.CreateStockMovement(ctx, db.CreateStockMovementParams{
			LotID: r.LotID, Kind: "sale_return", Quantity: r.Quantity, SaleID: &saleID, CreatedBy: by,
		}); err != nil {
			return err
		}
	}
	return tx.DeleteSaleLots(ctx, saleID)
}

// wrongLine: o lote lido é da outra linha (Select no item convencional ou o
// contrário): a caixa Select não sai pelo preço normal.
func wrongLine(lot int64, itemLine string) string {
	if itemLine == "select" {
		return fmt.Sprintf("lot %s is conventional, but the item is Faisão Select", Code(lot))
	}
	return fmt.Sprintf("lot %s is Faisão Select, but the item is conventional", Code(lot))
}
