// Package purchase: os pedidos aos fornecedores e a sugestão de reposição.
//
// O pedido diz o que se pediu, a quem, para qual box e para quando. A
// mercadoria chega pela entrada de mercadoria de sempre, ligada ao pedido
// (internal/stock): cada lote aponta para a linha do pedido, e o recebido da
// linha é a soma dos lotes. A situação sai daí: aberto, parcial, recebido;
// "fechar com pendência" encerra o que não vai mais chegar; cancelar, o
// pedido que não vale mais.
//
// A reposição sugere quanto pedir de cada produto num box: o giro (o que saiu
// por dia nos últimos dias) vezes os dias a cobrir, mais o que já está
// vendido e não saiu, menos o saldo livre e o que já foi pedido e não chegou.
package purchase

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
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
	"github.com/RicoGama/ceasa-fruit/api/internal/unit"
)

// Code: como o pedido aparece para as pessoas (PC12).
func Code(id int64) string { return fmt.Sprintf("PC%d", id) }

// Ref: um cadastro ligado.
type PurchaseRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Line: uma linha do pedido.
type PurchaseLine struct {
	ID        int64             `json:"id"`
	Product   PurchaseRef       `json:"product"`
	StockUnit string            `json:"stockUnit"`
	Quantity  quantity.Quantity `json:"quantity" doc:"Ordered, in stock units"`
	Received  quantity.Quantity `json:"received" doc:"Sum of the lots received for this line"`
	Pending   quantity.Quantity `json:"pending" doc:"Ordered − received (0 when it arrived in full or more)"`
	UnitCost  *money.Money      `json:"unitCost"`
	Notes     *string           `json:"notes"`
}

// Entry: uma entrada de mercadoria que recebeu parte do pedido.
type PurchaseEntry struct {
	ID             int64     `json:"id"`
	ReceivedOn     string    `json:"receivedOn" format:"date"`
	DocumentNumber *string   `json:"documentNumber"`
	Lots           int32     `json:"lots"`
	CreatedBy      *string   `json:"createdBy"`
	CreatedAt      time.Time `json:"createdAt"`
}

// Order: um pedido de compra.
type PurchaseOrder struct {
	ID                    int64           `json:"id"`
	Code                  string          `json:"code" example:"PC12"`
	Supplier              PurchaseRef     `json:"supplier"`
	Unit                  PurchaseRef     `json:"unit" doc:"The box that receives"`
	ExpectedOn            *string         `json:"expectedOn" format:"date"`
	Late                  bool            `json:"late" doc:"Expected date passed and not everything arrived"`
	PurchaseMode          string          `json:"purchaseMode" enum:"direct,consignment"`
	ConsignmentCommission *money.Percent  `json:"consignmentCommission"`
	Notes                 *string         `json:"notes"`
	Status                string          `json:"status" enum:"open,partial,received,closed,cancelled"`
	ClosedAt              *time.Time      `json:"closedAt"`
	ClosedReason          *string         `json:"closedReason"`
	Total                 money.Money     `json:"total" doc:"Sum of quantity × agreed cost (lines without cost count zero)"`
	Lines                 []PurchaseLine  `json:"lines"`
	Entries               []PurchaseEntry `json:"entries"`
	Editable              bool            `json:"editable" doc:"Nothing received and not closed: lines can still change"`
	CreatedBy             *string         `json:"createdBy"`
	CreatedAt             time.Time       `json:"createdAt"`
	Version               int32           `json:"version"`
}

// Summary: o pedido na lista.
type PurchaseSummary struct {
	ID           int64       `json:"id"`
	Code         string      `json:"code"`
	Supplier     PurchaseRef `json:"supplier"`
	Unit         PurchaseRef `json:"unit"`
	ExpectedOn   *string     `json:"expectedOn" format:"date"`
	Late         bool        `json:"late"`
	PurchaseMode string      `json:"purchaseMode" enum:"direct,consignment"`
	Status       string      `json:"status" enum:"open,partial,received,closed,cancelled"`
	Lines        int32       `json:"lines"`
	PendingLines int32       `json:"pendingLines"`
	Total        money.Money `json:"total"`
	CreatedAt    time.Time   `json:"createdAt"`
}

// Suggestion: quanto pedir de um produto.
type PurchaseSuggestion struct {
	Product   PurchaseRef       `json:"product"`
	StockUnit string            `json:"stockUnit"`
	Sold      quantity.Quantity `json:"sold" doc:"Left in sales during the lookback days"`
	PerDay    quantity.Quantity `json:"perDay" doc:"Sold ÷ lookback days"`
	Free      quantity.Quantity `json:"free" doc:"Free balance (without lots on hold)"`
	Reserved  quantity.Quantity `json:"reserved" doc:"In confirmed sales, not separated yet"`
	Ordered   quantity.Quantity `json:"ordered" doc:"Ordered from suppliers and not arrived"`
	Suggested quantity.Quantity `json:"suggested" doc:"Per day × days + reserved − free − ordered, rounded up to whole units; 0 = enough"`
	Supplier  *PurchaseRef      `json:"supplier" doc:"The preferred supplier of the product, or the one of the last entry"`
}

// LineInput: uma linha ao fazer ou alterar o pedido.
type PurchaseLineInput struct {
	ProductID int64             `json:"productId" minimum:"1"`
	Quantity  quantity.Quantity `json:"quantity" doc:"In stock units (boxes...)"`
	UnitCost  *money.Money      `json:"unitCost,omitempty" doc:"Agreed cost per stock unit (direct purchase)"`
	Notes     *string           `json:"notes,omitempty" maxLength:"300"`
}

// OrderFields: o que se informa ao fazer ou alterar o pedido.
type PurchaseOrderFields struct {
	SupplierID            int64               `json:"supplierId" minimum:"1"`
	UnitID                int64               `json:"unitId,omitempty" minimum:"0" doc:"Empty = the user's box, or the main one"`
	ExpectedOn            string              `json:"expectedOn,omitempty" format:"date" doc:"When the supplier delivers"`
	PurchaseMode          string              `json:"purchaseMode,omitempty" enum:"direct,consignment" doc:"Empty = the supplier's default"`
	ConsignmentCommission *money.Percent      `json:"consignmentCommission,omitempty" doc:"Consignment: empty = the supplier's"`
	Notes                 *string             `json:"notes,omitempty" maxLength:"1000"`
	Lines                 []PurchaseLineInput `json:"lines" minItems:"1" maxItems:"200"`
}

type purchaseListInput struct {
	Status     string `query:"status" enum:"pending,open,partial,received,closed,cancelled," doc:"pending = open + partial; empty = all"`
	UnitID     int64  `query:"unitId" minimum:"0"`
	SupplierID int64  `query:"supplierId" minimum:"0"`
	Limit      int32  `query:"limit" minimum:"1" maximum:"500" default:"100"`
}

type purchaseListOutput struct {
	Body struct {
		Items []PurchaseSummary `json:"items"`
	}
}

type purchaseIDInput struct {
	ID int64 `path:"id"`
}

type purchaseOrderOutput struct{ Body PurchaseOrder }

type purchaseCreateInput struct{ Body PurchaseOrderFields }

type purchaseUpdateInput struct {
	ID   int64 `path:"id"`
	Body struct {
		PurchaseOrderFields
		Version int32 `json:"version" minimum:"1"`
	}
}

type purchaseCloseInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Reason  string `json:"reason" minLength:"1" maxLength:"300"`
		Cancel  bool   `json:"cancel,omitempty" doc:"true = cancel (nothing arrived and nothing will); false = close with what is missing"`
		Version int32  `json:"version" minimum:"1"`
	}
}

type purchaseVersionInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Version int32 `json:"version" minimum:"1"`
	}
}

type purchaseReplenishmentInput struct {
	UnitID   int64 `query:"unitId" minimum:"0" doc:"Empty = the user's box, or the main one"`
	Days     int32 `query:"days" minimum:"1" maximum:"30" default:"2" doc:"Days of sales to cover"`
	Lookback int32 `query:"lookback" minimum:"1" maximum:"90" default:"14" doc:"Days of sales history to measure"`
}

type purchaseReplenishmentOutput struct {
	Body struct {
		Unit  PurchaseRef          `json:"unit"`
		Items []PurchaseSuggestion `json:"items"`
	}
}

type handler struct{ db postgres.DB }

// Register adiciona as rotas: ver exige purchases.view; fazer, purchases.edit.
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	tags := []string{"Purchases"}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-purchase-orders", Method: http.MethodGet, Path: "/purchases",
		Summary: "Purchase orders: what is still to arrive first", Tags: tags,
	}, auth.PurchasesView), h.list)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "purchase-replenishment", Method: http.MethodGet, Path: "/purchases/replenishment",
		Summary:     "How much to order of each product in a box",
		Description: "Sales per day (last `lookback` days) × `days`, plus confirmed sales not separated, minus the free balance and what was ordered and did not arrive.",
		Tags:        tags,
	}, auth.PurchasesView), h.replenishment)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-purchase-order", Method: http.MethodGet, Path: "/purchases/{id}",
		Summary: "A purchase order with what arrived of each line", Tags: tags,
	}, auth.PurchasesView, auth.StockEdit), h.get)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-purchase-order", Method: http.MethodPost, Path: "/purchases",
		Summary: "PurchaseOrder from a supplier", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.PurchasesEdit), h.create)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-purchase-order", Method: http.MethodPut, Path: "/purchases/{id}",
		Summary: "Change an order (only before anything arrives)", Tags: tags,
	}, auth.PurchasesEdit), h.update)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "close-purchase-order", Method: http.MethodPost, Path: "/purchases/{id}/close",
		Summary: "Close with what is missing, or cancel", Tags: tags,
	}, auth.PurchasesEdit), h.close)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "reopen-purchase-order", Method: http.MethodPost, Path: "/purchases/{id}/reopen",
		Summary: "Reopen an order closed with what was missing (not a cancelled one)", Tags: tags,
	}, auth.PurchasesEdit), h.reopen)
}

func (h *handler) list(ctx context.Context, in *purchaseListInput) (*purchaseListOutput, error) {
	out := &purchaseListOutput{}
	out.Body.Items = []PurchaseSummary{}
	today := price.Today()
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListPurchaseOrders(ctx, db.ListPurchaseOrdersParams{
			Status: optText(in.Status), UnitID: optID(in.UnitID), SupplierID: optID(in.SupplierID), MaxRows: in.Limit,
		})
		for _, r := range rows {
			s := PurchaseSummary{
				ID: r.ID, Code: Code(r.ID), Supplier: PurchaseRef{ID: r.SupplierID, Name: r.SupplierName}, Unit: PurchaseRef{ID: r.UnitID, Name: r.UnitName},
				PurchaseMode: r.PurchaseMode, Status: r.Status, Lines: r.LineCount, PendingLines: r.PendingLines, Total: r.Total, CreatedAt: r.CreatedAt,
			}
			s.ExpectedOn, s.Late = dateAndLate(r.ExpectedOn, r.Status, today)
			out.Body.Items = append(out.Body.Items, s)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) get(ctx context.Context, in *purchaseIDInput) (*purchaseOrderOutput, error) {
	var out PurchaseOrder
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) (err error) {
		out, err = Load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &purchaseOrderOutput{Body: out}, nil
}

func (h *handler) create(ctx context.Context, in *purchaseCreateInput) (*purchaseOrderOutput, error) {
	var out PurchaseOrder
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		f, err := prepare(ctx, tx, in.Body)
		if err != nil {
			return err
		}
		id, err := tx.CreatePurchaseOrder(ctx, db.CreatePurchaseOrderParams{
			SupplierID: f.supplierID, UnitID: f.unitID, ExpectedOn: f.expectedOn, PurchaseMode: f.mode,
			ConsignmentCommission: f.commission, Notes: f.notes, CreatedBy: actor(ctx),
		})
		if err != nil {
			return err
		}
		if err := writeLines(ctx, tx, id, in.Body.Lines); err != nil {
			return err
		}
		out, err = Load(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &purchaseOrderOutput{Body: out}, nil
}

func (h *handler) update(ctx context.Context, in *purchaseUpdateInput) (*purchaseOrderOutput, error) {
	var out PurchaseOrder
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		cur, err := tx.LockPurchaseOrder(ctx, in.ID)
		if err != nil {
			return err
		}
		if cur.Version != in.Body.Version {
			return postgres.StaleError()
		}
		if cur.ClosedAt != nil {
			return huma.Error409Conflict("the order is closed")
		}
		lines, err := tx.ListPurchaseOrderLines(ctx, in.ID)
		if err != nil {
			return err
		}
		for _, l := range lines {
			if l.Received.IsPositive() {
				return huma.Error409Conflict("goods of this order already arrived: it cannot change anymore")
			}
		}
		f, err := prepare(ctx, tx, in.Body.PurchaseOrderFields)
		if err != nil {
			return err
		}
		n, err := tx.UpdatePurchaseOrder(ctx, db.UpdatePurchaseOrderParams{
			ID: in.ID, Version: in.Body.Version, SupplierID: f.supplierID, UnitID: f.unitID, ExpectedOn: f.expectedOn,
			PurchaseMode: f.mode, ConsignmentCommission: f.commission, Notes: f.notes,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return postgres.StaleError()
		}
		if err := tx.DeletePurchaseOrderLines(ctx, in.ID); err != nil {
			return err
		}
		if err := writeLines(ctx, tx, in.ID, in.Body.Lines); err != nil {
			return err
		}
		out, err = Load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &purchaseOrderOutput{Body: out}, nil
}

func (h *handler) close(ctx context.Context, in *purchaseCloseInput) (*purchaseOrderOutput, error) {
	reason := strings.TrimSpace(in.Body.Reason)
	if reason == "" {
		return nil, fieldError("body.reason", "inform the reason", in.Body.Reason)
	}
	var out PurchaseOrder
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		cur, err := tx.LockPurchaseOrder(ctx, in.ID)
		if err != nil {
			return err
		}
		if cur.ClosedAt != nil {
			return huma.Error409Conflict("the order is already closed")
		}
		if in.Body.Cancel {
			lines, err := tx.ListPurchaseOrderLines(ctx, in.ID)
			if err != nil {
				return err
			}
			for _, l := range lines {
				if l.Received.IsPositive() {
					return huma.Error409Conflict("goods of this order already arrived: close it with what is missing instead of cancelling")
				}
			}
		}
		n, err := tx.ClosePurchaseOrder(ctx, db.ClosePurchaseOrderParams{ID: in.ID, Version: in.Body.Version, Reason: &reason, Cancelled: in.Body.Cancel})
		if err != nil {
			return err
		}
		if n == 0 {
			return postgres.StaleError()
		}
		out, err = Load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &purchaseOrderOutput{Body: out}, nil
}

func (h *handler) reopen(ctx context.Context, in *purchaseVersionInput) (*purchaseOrderOutput, error) {
	var out PurchaseOrder
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		cur, err := tx.LockPurchaseOrder(ctx, in.ID)
		if err != nil {
			return err
		}
		if cur.Cancelled {
			return huma.Error409Conflict("a cancelled order cannot be reopened")
		}
		if cur.ClosedAt == nil {
			return huma.Error409Conflict("the order is not closed")
		}
		n, err := tx.ReopenPurchaseOrder(ctx, db.ReopenPurchaseOrderParams{ID: in.ID, Version: in.Body.Version})
		if err != nil {
			return err
		}
		if n == 0 {
			return postgres.StaleError()
		}
		out, err = Load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &purchaseOrderOutput{Body: out}, nil
}

func (h *handler) replenishment(ctx context.Context, in *purchaseReplenishmentInput) (*purchaseReplenishmentOutput, error) {
	out := &purchaseReplenishmentOutput{}
	out.Body.Items = []PurchaseSuggestion{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		unitID, err := unit.Resolve(ctx, tx, &in.UnitID)
		if errors.Is(err, unit.ErrUnknown) {
			return unit.FieldError("query.unitId", in.UnitID)
		}
		if err != nil {
			return err
		}
		u, err := tx.GetUnit(ctx, unitID)
		if err != nil {
			return err
		}
		out.Body.Unit = PurchaseRef{ID: u.ID, Name: u.Name}
		rows, err := tx.Replenishment(ctx, db.ReplenishmentParams{UnitID: unitID, LookbackDays: in.Lookback})
		for _, r := range rows {
			s := PurchaseSuggestion{
				Product: PurchaseRef{ID: r.ID, Name: productName(r.Name, r.Variety, r.Grade)}, StockUnit: r.StockUnit,
				Sold: r.Sold, Free: r.Free, Reserved: r.Reserved, Ordered: r.Ordered,
			}
			s.PerDay, s.Suggested = Suggest(r.Sold, r.Free, r.Reserved, r.Ordered, in.Lookback, in.Days)
			if r.SupplierID > 0 {
				s.Supplier = &PurchaseRef{ID: r.SupplierID, Name: r.SupplierName}
			}
			out.Body.Items = append(out.Body.Items, s)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Suggest: o giro por dia e quanto pedir (arredondado para cima, em unidades
// inteiras). Sem saída nem pedido de venda, não sugere nada.
func Suggest(sold, free, reserved, ordered quantity.Quantity, lookback, days int32) (perDay, suggested quantity.Quantity) {
	if lookback < 1 {
		lookback = 1
	}
	if sold.IsPositive() {
		perDay = quantity.FromThousandths(sold.Thousandths() / int64(lookback))
	}
	need := perDay.MulInt(int64(days)).Add(reserved).Sub(free).Sub(ordered)
	if !need.IsPositive() {
		return perDay, 0
	}
	one := quantity.One.Thousandths()
	whole := (need.Thousandths() + one - 1) / one
	return perDay, quantity.FromThousandths(whole * one)
}

// --- Carregar e validar ---------------------------------------------------------------

// Load: o pedido com as linhas, o recebido e as entradas.
func Load(ctx context.Context, tx postgres.Tx, id int64) (PurchaseOrder, error) {
	o, err := tx.GetPurchaseOrder(ctx, id)
	if err != nil {
		return PurchaseOrder{}, err
	}
	out := PurchaseOrder{
		ID: o.ID, Code: Code(o.ID), Supplier: PurchaseRef{ID: o.SupplierID, Name: o.SupplierName}, Unit: PurchaseRef{ID: o.UnitID, Name: o.UnitName},
		PurchaseMode: o.PurchaseMode, ConsignmentCommission: o.ConsignmentCommission, Notes: o.Notes, ClosedAt: o.ClosedAt,
		ClosedReason: o.ClosedReason, CreatedBy: o.CreatedByName, CreatedAt: o.CreatedAt, Version: o.Version,
		Lines: []PurchaseLine{}, Entries: []PurchaseEntry{},
	}
	lines, err := tx.ListPurchaseOrderLines(ctx, id)
	if err != nil {
		return PurchaseOrder{}, err
	}
	allIn, someIn := len(lines) > 0, false
	for _, l := range lines {
		ln := PurchaseLine{
			ID: l.ID, Product: PurchaseRef{ID: l.ProductID, Name: productName(l.ProductName, l.ProductVariety, l.ProductGrade)}, StockUnit: l.StockUnit,
			Quantity: l.Quantity, Received: l.Received, UnitCost: l.UnitCost, Notes: l.Notes,
		}
		if p := l.Quantity.Sub(l.Received); p.IsPositive() {
			ln.Pending = p
			allIn = false
		}
		if l.Received.IsPositive() {
			someIn = true
		}
		if l.UnitCost != nil {
			if t, err := l.UnitCost.Times(l.Quantity); err == nil {
				out.Total = out.Total.Add(t)
			}
		}
		out.Lines = append(out.Lines, ln)
	}
	switch {
	case o.Cancelled:
		out.Status = "cancelled"
	case o.ClosedAt != nil:
		out.Status = "closed"
	case allIn:
		out.Status = "received"
	case someIn:
		out.Status = "partial"
	default:
		out.Status = "open"
	}
	out.Editable = o.ClosedAt == nil && !someIn
	out.ExpectedOn, out.Late = dateAndLate(o.ExpectedOn, out.Status, price.Today())
	entries, err := tx.ListPurchaseOrderEntries(ctx, &id)
	if err != nil {
		return PurchaseOrder{}, err
	}
	for _, e := range entries {
		out.Entries = append(out.Entries, PurchaseEntry{ID: e.ID, ReceivedOn: e.ReceivedOn.Format(time.DateOnly), DocumentNumber: e.DocumentNumber,
			Lots: e.Lots, CreatedBy: e.CreatedByName, CreatedAt: e.CreatedAt})
	}
	return out, nil
}

type prepared struct {
	supplierID, unitID int64
	expectedOn         *time.Time
	mode               string
	commission         *money.Percent
	notes              *string
}

func prepare(ctx context.Context, tx postgres.Tx, b PurchaseOrderFields) (prepared, error) {
	var f prepared
	sup, err := tx.GetEntrySupplier(ctx, b.SupplierID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && sup.Status != "active") {
		return f, fieldError("body.supplierId", "supplier not found", b.SupplierID)
	}
	if err != nil {
		return f, err
	}
	f.supplierID = sup.PartyID
	unitID, err := unit.Resolve(ctx, tx, &b.UnitID)
	if errors.Is(err, unit.ErrUnknown) {
		return f, unit.FieldError("body.unitId", b.UnitID)
	}
	if err != nil {
		return f, err
	}
	f.unitID = unitID
	if b.ExpectedOn != "" {
		d, err := time.Parse(time.DateOnly, b.ExpectedOn)
		if err != nil {
			return f, fieldError("body.expectedOn", "invalid date", b.ExpectedOn)
		}
		f.expectedOn = &d
	}
	f.mode, f.commission = b.PurchaseMode, b.ConsignmentCommission
	if f.mode == "" {
		f.mode = sup.DefaultPurchaseMode
	}
	if f.mode == "consignment" && f.commission == nil {
		f.commission = sup.ConsignmentCommission
	}
	if f.mode != "consignment" {
		f.commission = nil
	}
	if f.mode == "consignment" && f.commission == nil {
		return f, fieldError("body.consignmentCommission", "inform the consignment commission", nil)
	}
	if f.commission != nil && !f.commission.Between(0, money.PercentFromInt(100)) {
		return f, fieldError("body.consignmentCommission", "must be between 0 and 100", *f.commission)
	}
	f.notes = trim(b.Notes)
	seen := map[int64]bool{}
	for i, ln := range b.Lines {
		loc := fmt.Sprintf("body.lines[%d].", i)
		if !ln.Quantity.IsPositive() {
			return f, fieldError(loc+"quantity", "quantity must be positive", ln.Quantity)
		}
		if ln.UnitCost != nil && ln.UnitCost.IsNegative() {
			return f, fieldError(loc+"unitCost", "cost cannot be negative", *ln.UnitCost)
		}
		if seen[ln.ProductID] {
			return f, fieldError(loc+"productId", "product repeated in the order", ln.ProductID)
		}
		seen[ln.ProductID] = true
		p, err := tx.GetStockProduct(ctx, ln.ProductID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !p.Active) {
			return f, fieldError(loc+"productId", "product not found", ln.ProductID)
		}
		if err != nil {
			return f, err
		}
	}
	return f, nil
}

func writeLines(ctx context.Context, tx postgres.Tx, orderID int64, lines []PurchaseLineInput) error {
	for i, ln := range lines {
		if err := tx.CreatePurchaseOrderLine(ctx, db.CreatePurchaseOrderLineParams{
			OrderID: orderID, Position: int16(i + 1), ProductID: ln.ProductID, Quantity: ln.Quantity, UnitCost: ln.UnitCost, Notes: trim(ln.Notes),
		}); err != nil {
			return err
		}
	}
	return nil
}

// --- Auxiliares ---------------------------------------------------------------------------

func dateAndLate(d *time.Time, status string, today time.Time) (*string, bool) {
	if d == nil {
		return nil, false
	}
	s := d.Format(time.DateOnly)
	return &s, d.Before(today) && (status == "open" || status == "partial")
}

func productName(name string, variety, grade *string) string {
	if variety != nil && *variety != "" {
		name += " " + *variety
	}
	if grade != nil && *grade != "" {
		name += " (" + *grade + ")"
	}
	return name
}

func optID(v int64) *int64 {
	if v > 0 {
		return &v
	}
	return nil
}

func optText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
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

func actor(ctx context.Context) *int64 {
	if s, ok := auth.FromContext(ctx); ok {
		return &s.UserID
	}
	return nil
}

func fieldError(location, msg string, v any) error {
	return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: location, Message: msg, Value: v})
}

func mapError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return huma.Error404NotFound("not found")
	}
	return err
}
