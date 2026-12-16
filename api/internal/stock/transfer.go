package stock

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
	"github.com/RicoGama/ceasa-fruit/api/internal/unit"
)

// ---------------------------------------------------------------------------
// Transferência entre boxes.
//
// Enviar: o saldo sai na hora dos lotes do box de origem (movimentação
// transfer_out) e a transferência fica "em trânsito". Receber (conferência no
// destino): cada item vira um lote novo no box de destino, com o mesmo dia de
// entrada, validade e custo do lote de origem (a cor da etiqueta não muda), na
// quantidade que chegou; o que faltou fica registrado no item. Cancelar (só em
// trânsito): o saldo volta aos lotes de origem.
// ---------------------------------------------------------------------------

// Situações da transferência.
const (
	TransferInTransit = "in_transit"
	TransferReceived  = "received"
	TransferCancelled = "cancelled"
)

// TransferCode: o código da transferência (T12).
func TransferCode(id int64) string { return "T" + strconv.FormatInt(id, 10) }

// StockTransferItem: um lote (ou parte dele) que viajou.
type StockTransferItem struct {
	ID               int64              `json:"id"`
	LotID            int64              `json:"lotId" doc:"Lot it left from (origin box)"`
	LotCode          string             `json:"lotCode"`
	Product          StockRef           `json:"product"`
	StockUnit        string             `json:"stockUnit"`
	Line             string             `json:"line" enum:"conventional,select"`
	ReceivedOn       string             `json:"receivedOn" format:"date" doc:"Day of the original entry (the label color)"`
	Weekday          string             `json:"weekday"`
	ExpiresOn        *string            `json:"expiresOn" format:"date"`
	FromLocation     string             `json:"fromLocation"`
	Quantity         quantity.Quantity  `json:"quantity" doc:"Sent"`
	ReceivedQuantity *quantity.Quantity `json:"receivedQuantity" doc:"Arrived (after the check at the destination)"`
	Missing          *quantity.Quantity `json:"missing" doc:"Sent − arrived"`
	DestLotID        *int64             `json:"destLotId" doc:"The new lot in the destination box"`
	DestLotCode      *string            `json:"destLotCode"`
	DestLocation     *string            `json:"destLocation"`
}

// StockTransfer: a transferência inteira.
type StockTransfer struct {
	ID           int64               `json:"id"`
	Code         string              `json:"code" example:"T12"`
	FromUnit     StockRef            `json:"fromUnit"`
	ToUnit       StockRef            `json:"toUnit"`
	Status       string              `json:"status" enum:"in_transit,received,cancelled"`
	Notes        *string             `json:"notes"`
	CreatedBy    *string             `json:"createdBy"`
	CreatedAt    time.Time           `json:"createdAt"`
	ReceivedBy   *string             `json:"receivedBy"`
	ReceivedAt   *time.Time          `json:"receivedAt"`
	ReceiveNotes *string             `json:"receiveNotes"`
	CancelledBy  *string             `json:"cancelledBy"`
	CancelledAt  *time.Time          `json:"cancelledAt"`
	CancelReason *string             `json:"cancelReason"`
	Items        []StockTransferItem `json:"items"`
	Version      int32               `json:"version"`
}

// StockTransferSummary: uma transferência na lista.
type StockTransferSummary struct {
	ID          int64      `json:"id"`
	Code        string     `json:"code"`
	FromUnit    StockRef   `json:"fromUnit"`
	ToUnit      StockRef   `json:"toUnit"`
	Status      string     `json:"status" enum:"in_transit,received,cancelled"`
	Notes       *string    `json:"notes"`
	Items       int32      `json:"items"`
	Products    string     `json:"products" doc:"Product names, comma separated"`
	CreatedBy   *string    `json:"createdBy"`
	CreatedAt   time.Time  `json:"createdAt"`
	ReceivedAt  *time.Time `json:"receivedAt"`
	CancelledAt *time.Time `json:"cancelledAt"`
}

// TransferLineInput: o que vai. Um lote (lido na etiqueta) ou um produto (sai
// dos lotes que vencem primeiro).
type TransferLineInput struct {
	LotID     int64             `json:"lotId,omitempty" minimum:"0" doc:"The lot read on the label"`
	ProductID int64             `json:"productId,omitempty" minimum:"0" doc:"Or a product: leaves from its lots that expire first"`
	Line      string            `json:"line,omitempty" enum:"conventional,select," doc:"With productId: conventional (default) or Faisão Select"`
	Quantity  quantity.Quantity `json:"quantity" doc:"In stock units"`
}

type createTransferInput struct {
	Body struct {
		FromUnitID int64               `json:"fromUnitId,omitempty" minimum:"0" doc:"Empty = the user's box, or the main one"`
		ToUnitID   int64               `json:"toUnitId" minimum:"1"`
		Notes      *string             `json:"notes,omitempty" maxLength:"500"`
		Lines      []TransferLineInput `json:"lines" minItems:"1" maxItems:"100"`
	}
}

// TransferReceiveItem: a conferência de um item.
type TransferReceiveItem struct {
	ItemID           int64             `json:"itemId" minimum:"1"`
	ReceivedQuantity quantity.Quantity `json:"receivedQuantity" doc:"What arrived (0 to what was sent)"`
	LocationID       int64             `json:"locationId,omitempty" minimum:"0" doc:"Where it goes in the destination box (empty = its default location)"`
}

type receiveTransferInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Items   []TransferReceiveItem `json:"items,omitempty" maxItems:"100" doc:"Items not listed arrived complete, to the default location"`
		Notes   *string               `json:"notes,omitempty" maxLength:"500"`
		Version int32                 `json:"version" minimum:"1"`
	}
}

type cancelTransferInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Reason  string `json:"reason" minLength:"3" maxLength:"300"`
		Version int32  `json:"version" minimum:"1"`
	}
}

type transfersInput struct {
	Status string `query:"status" enum:"in_transit,received,cancelled,"`
	UnitID int64  `query:"unitId" minimum:"0" doc:"Leaving or arriving at this box (empty = all)"`
	Limit  int32  `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

type transfersOutput struct {
	Body struct {
		Items    []StockTransferSummary `json:"items"`
		Arriving int32                  `json:"arriving" doc:"In transit to unitId (or to any box)"`
	}
}

type transferOutput struct{ Body StockTransfer }

func registerTransfers(api huma.API, h *handler, tags []string) {
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-stock-transfers", Method: http.MethodGet, Path: "/stock/transfers",
		Summary: "Transfers between boxes, newest first", Tags: tags,
	}, auth.StockView), h.transfers)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-stock-transfer", Method: http.MethodGet, Path: "/stock/transfers/{id}",
		Summary: "A transfer with its items", Tags: tags,
	}, auth.StockView), h.transfer)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-stock-transfer", Method: http.MethodPost, Path: "/stock/transfers",
		Summary:     "Send goods to another box",
		Description: "The stock leaves the origin lots now and stays in transit until the destination checks it.",
		Tags:        tags, DefaultStatus: http.StatusCreated,
	}, auth.StockEdit), h.createTransfer)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "receive-stock-transfer", Method: http.MethodPost, Path: "/stock/transfers/{id}/receive",
		Summary:     "Check the goods at the destination box",
		Description: "Each item becomes a new lot in the destination box with what arrived (same entry day, expiry and cost as the origin lot).",
		Tags:        tags,
	}, auth.StockEdit), h.receiveTransfer)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "cancel-stock-transfer", Method: http.MethodPost, Path: "/stock/transfers/{id}/cancel",
		Summary: "Cancel a transfer in transit (the stock goes back to the origin lots)", Tags: tags,
	}, auth.StockEdit), h.cancelTransfer)
}

func (h *handler) transfers(ctx context.Context, in *transfersInput) (*transfersOutput, error) {
	var status *string
	if in.Status != "" {
		status = &in.Status
	}
	out := &transfersOutput{}
	out.Body.Items = []StockTransferSummary{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListStockTransfers(ctx, db.ListStockTransfersParams{Status: status, UnitID: optID(in.UnitID), MaxRows: in.Limit})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, StockTransferSummary{
				ID: r.ID, Code: TransferCode(r.ID), FromUnit: StockRef{ID: r.FromUnitID, Name: r.FromUnitName},
				ToUnit: StockRef{ID: r.ToUnitID, Name: r.ToUnitName}, Status: r.Status, Notes: r.Notes, Items: r.Items,
				Products: r.Products, CreatedBy: r.CreatedByName, CreatedAt: r.CreatedAt, ReceivedAt: r.ReceivedAt, CancelledAt: r.CancelledAt,
			})
		}
		out.Body.Arriving, err = tx.CountArrivingTransfers(ctx, optID(in.UnitID))
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) transfer(ctx context.Context, in *idInput) (*transferOutput, error) {
	var out StockTransfer
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = loadTransfer(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, transferError(err)
	}
	return &transferOutput{Body: out}, nil
}

// take: quanto sai de um lote.
type take struct {
	lot int64
	qty quantity.Quantity
}

func (h *handler) createTransfer(ctx context.Context, in *createTransferInput) (*transferOutput, error) {
	b := in.Body
	var out StockTransfer
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		from, err := unit.Resolve(ctx, tx, &b.FromUnitID)
		if errors.Is(err, unit.ErrUnknown) {
			return unit.FieldError("body.fromUnitId", b.FromUnitID)
		}
		if err != nil {
			return err
		}
		to, err := unit.Resolve(ctx, tx, &b.ToUnitID)
		if errors.Is(err, unit.ErrUnknown) {
			return unit.FieldError("body.toUnitId", b.ToUnitID)
		}
		if err != nil {
			return err
		}
		if from == to {
			return fieldError("body.toUnitId", "the destination must be another box", b.ToUnitID)
		}
		// O que sai de cada lote (somando linhas que repetem o lote).
		var takes []take
		left := map[int64]quantity.Quantity{} // saldo que ainda sobra em cada lote travado
		for i, ln := range b.Lines {
			loc := fmt.Sprintf("body.lines[%d].", i)
			if !ln.Quantity.IsPositive() {
				return fieldError(loc+"quantity", "quantity must be positive", ln.Quantity)
			}
			switch {
			case ln.LotID > 0:
				l, err := tx.LockLot(ctx, ln.LotID)
				if errors.Is(err, pgx.ErrNoRows) {
					return fieldError(loc+"lotId", "lot not found", ln.LotID)
				}
				if err != nil {
					return err
				}
				info, err := tx.GetLot(ctx, ln.LotID)
				if err != nil {
					return err
				}
				if info.HoldReason != nil {
					return fieldError(loc+"lotId", fmt.Sprintf("lot %s is on hold (under evaluation): release it first", Code(ln.LotID)), ln.LotID)
				}
				if info.UnitID != from {
					return fieldError(loc+"lotId", fmt.Sprintf("lot %s is in another box (%s)", Code(ln.LotID), info.UnitName), ln.LotID)
				}
				bal, ok := left[l.ID]
				if !ok {
					bal = l.Balance
				}
				if ln.Quantity > bal {
					return fieldError(loc+"quantity", fmt.Sprintf("lot %s has only %s", Code(l.ID), bal.Format()), ln.Quantity)
				}
				left[l.ID] = bal.Sub(ln.Quantity)
				takes = append(takes, take{l.ID, ln.Quantity})
			case ln.ProductID > 0:
				line := ln.Line
				if line == "" {
					line = LineConventional
				}
				rows, err := tx.LockProductLots(ctx, db.LockProductLotsParams{ProductID: ln.ProductID, Line: line, UnitID: from})
				if err != nil {
					return err
				}
				cands := make([]Candidate, 0, len(rows))
				for _, r := range rows {
					bal, ok := left[r.ID]
					if !ok {
						bal = r.Balance
					}
					if bal.IsPositive() {
						cands = append(cands, Candidate{ID: r.ID, Balance: bal, ReceivedOn: r.ReceivedOn, ExpiresOn: r.ExpiresOn, Priority: r.Priority})
					}
				}
				plan, short := Plan(cands, ln.Quantity, nil)
				if short.IsPositive() {
					has := ln.Quantity.Sub(short)
					return fieldError(loc+"quantity", fmt.Sprintf("this box has only %s of this product", has.Format()), ln.Quantity)
				}
				for _, t := range plan {
					bal, ok := left[t.LotID]
					if !ok {
						for _, c := range cands {
							if c.ID == t.LotID {
								bal = c.Balance
							}
						}
					}
					left[t.LotID] = bal.Sub(t.Quantity)
					takes = append(takes, take{t.LotID, t.Quantity})
				}
			default:
				return fieldError(loc+"lotId", "inform the lot or the product", nil)
			}
		}
		by := actor(ctx)
		id, err := tx.CreateStockTransfer(ctx, db.CreateStockTransferParams{FromUnitID: from, ToUnitID: to, Notes: trim(b.Notes), CreatedBy: by})
		if err != nil {
			return err
		}
		for i, t := range takes {
			if _, err := tx.CreateStockTransferItem(ctx, db.CreateStockTransferItemParams{
				TransferID: id, Position: int16(i + 1), LotID: t.lot, Quantity: t.qty,
			}); err != nil {
				return err
			}
			if err := tx.AddLotBalance(ctx, db.AddLotBalanceParams{ID: t.lot, Delta: t.qty.Neg()}); err != nil {
				return err
			}
			if err := tx.CreateStockMovement(ctx, db.CreateStockMovementParams{
				LotID: t.lot, Kind: "transfer_out", Quantity: t.qty.Neg(), CreatedBy: by, TransferID: &id,
			}); err != nil {
				return err
			}
		}
		out, err = loadTransfer(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, transferError(err)
	}
	return &transferOutput{Body: out}, nil
}

func (h *handler) receiveTransfer(ctx context.Context, in *receiveTransferInput) (*transferOutput, error) {
	b := in.Body
	var out StockTransfer
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		t, err := tx.LockStockTransfer(ctx, in.ID)
		if err != nil {
			return err
		}
		if t.Version != b.Version {
			return postgres.StaleError()
		}
		if t.Status != TransferInTransit {
			return huma.Error409Conflict("the transfer is no longer in transit")
		}
		// Locais do box de destino; o padrão recebe o que não disser outro.
		locs, err := tx.ListStockLocations(ctx, db.ListStockLocationsParams{UnitID: &t.ToUnitID})
		if err != nil {
			return err
		}
		var defaultLoc int64
		active := map[int64]bool{}
		for _, l := range locs {
			active[l.ID] = true
			if l.IsDefault {
				defaultLoc = l.ID
			}
		}
		items, err := tx.ListStockTransferItems(ctx, in.ID)
		if err != nil {
			return err
		}
		given := map[int64]TransferReceiveItem{}
		for i, r := range b.Items {
			loc := fmt.Sprintf("body.items[%d].", i)
			if !slices.ContainsFunc(items, func(it db.ListStockTransferItemsRow) bool { return it.ID == r.ItemID }) {
				return fieldError(loc+"itemId", "item not in this transfer", r.ItemID)
			}
			if r.LocationID > 0 && !active[r.LocationID] {
				return fieldError(loc+"locationId", "stock location not found in the destination box", r.LocationID)
			}
			given[r.ItemID] = r
		}
		by := actor(ctx)
		for i, it := range items {
			got, location := it.Quantity, defaultLoc
			if r, ok := given[it.ID]; ok {
				got = r.ReceivedQuantity
				if r.LocationID > 0 {
					location = r.LocationID
				}
			}
			if got.IsNegative() || got > it.Quantity {
				return fieldError(fmt.Sprintf("body.items[%d].receivedQuantity", i), fmt.Sprintf("between 0 and %s (what was sent)", it.Quantity.Format()), got)
			}
			if location == 0 {
				return huma.Error409Conflict("the destination box has no default location")
			}
			var dest *int64
			if got.IsPositive() {
				lotID, err := tx.CreateTransferredLot(ctx, db.CreateTransferredLotParams{LocationID: location, Quantity: got, SourceLotID: it.LotID})
				if err != nil {
					return err
				}
				dest = &lotID
				if err := tx.CreateStockMovement(ctx, db.CreateStockMovementParams{
					LotID: lotID, Kind: "transfer_in", Quantity: got, CreatedBy: by, TransferID: &in.ID,
				}); err != nil {
					return err
				}
			}
			if err := tx.SetStockTransferItemReceived(ctx, db.SetStockTransferItemReceivedParams{ID: it.ID, ReceivedQuantity: &got, DestLotID: dest}); err != nil {
				return err
			}
		}
		n, err := tx.SetStockTransferReceived(ctx, db.SetStockTransferReceivedParams{ID: in.ID, Version: b.Version, ReceivedBy: by, ReceiveNotes: trim(b.Notes)})
		if err != nil {
			return err
		}
		if n == 0 {
			return postgres.StaleError()
		}
		out, err = loadTransfer(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, transferError(err)
	}
	return &transferOutput{Body: out}, nil
}

func (h *handler) cancelTransfer(ctx context.Context, in *cancelTransferInput) (*transferOutput, error) {
	b := in.Body
	reason := strings.TrimSpace(b.Reason)
	if len([]rune(reason)) < 3 {
		return nil, fieldError("body.reason", "tell why the transfer is cancelled", b.Reason)
	}
	var out StockTransfer
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		t, err := tx.LockStockTransfer(ctx, in.ID)
		if err != nil {
			return err
		}
		if t.Version != b.Version {
			return postgres.StaleError()
		}
		if t.Status != TransferInTransit {
			return huma.Error409Conflict("the transfer is no longer in transit")
		}
		items, err := tx.ListStockTransferItems(ctx, in.ID)
		if err != nil {
			return err
		}
		ids := make([]int64, 0, len(items))
		for _, it := range items {
			ids = append(ids, it.LotID)
		}
		slices.Sort(ids)
		if _, err := tx.LockLots(ctx, slices.Compact(ids)); err != nil {
			return err
		}
		by := actor(ctx)
		for _, it := range items {
			if err := tx.AddLotBalance(ctx, db.AddLotBalanceParams{ID: it.LotID, Delta: it.Quantity}); err != nil {
				return err
			}
			if err := tx.CreateStockMovement(ctx, db.CreateStockMovementParams{
				LotID: it.LotID, Kind: "transfer_return", Quantity: it.Quantity, CreatedBy: by, TransferID: &in.ID,
			}); err != nil {
				return err
			}
		}
		n, err := tx.SetStockTransferCancelled(ctx, db.SetStockTransferCancelledParams{ID: in.ID, Version: b.Version, CancelledBy: by, CancelReason: &reason})
		if err != nil {
			return err
		}
		if n == 0 {
			return postgres.StaleError()
		}
		out, err = loadTransfer(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, transferError(err)
	}
	return &transferOutput{Body: out}, nil
}

func loadTransfer(ctx context.Context, tx postgres.Tx, id int64) (StockTransfer, error) {
	t, err := tx.GetStockTransfer(ctx, id)
	if err != nil {
		return StockTransfer{}, err
	}
	out := StockTransfer{
		ID: t.ID, Code: TransferCode(t.ID), FromUnit: StockRef{ID: t.FromUnitID, Name: t.FromUnitName},
		ToUnit: StockRef{ID: t.ToUnitID, Name: t.ToUnitName}, Status: t.Status, Notes: t.Notes, CreatedBy: t.CreatedByName,
		CreatedAt: t.CreatedAt, ReceivedBy: t.ReceivedByName, ReceivedAt: t.ReceivedAt, ReceiveNotes: t.ReceiveNotes,
		CancelledBy: t.CancelledByName, CancelledAt: t.CancelledAt, CancelReason: t.CancelReason, Version: t.Version,
		Items: []StockTransferItem{},
	}
	items, err := tx.ListStockTransferItems(ctx, id)
	if err != nil {
		return StockTransfer{}, err
	}
	for _, it := range items {
		item := StockTransferItem{
			ID: it.ID, LotID: it.LotID, LotCode: Code(it.LotID),
			Product:   StockRef{ID: it.ProductID, Name: productName(it.ProductName, it.ProductVariety, it.ProductGrade)},
			StockUnit: it.StockUnit, Line: it.Line, ReceivedOn: it.ReceivedOn.Format(time.DateOnly), Weekday: Weekday(it.ReceivedOn),
			FromLocation: it.FromLocationName, Quantity: it.Quantity, ReceivedQuantity: it.ReceivedQuantity,
			DestLotID: it.DestLotID, DestLotCode: codePtr(it.DestLotID), DestLocation: it.DestLocationName,
		}
		if it.ExpiresOn != nil {
			s := it.ExpiresOn.Format(time.DateOnly)
			item.ExpiresOn = &s
		}
		if it.ReceivedQuantity != nil {
			m := it.Quantity.Sub(*it.ReceivedQuantity)
			item.Missing = &m
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func transferError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return huma.Error404NotFound("transfer not found")
	}
	return err
}
