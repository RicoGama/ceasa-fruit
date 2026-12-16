package stock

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

// ---------------------------------------------------------------------------
// Tipos da API
// ---------------------------------------------------------------------------

// StockRef: um cadastro ligado (produto, fornecedor, local).
type StockRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Lot: um lote como a API devolve.
type Lot struct {
	ID              int64              `json:"id"`
	Code            string             `json:"code" example:"L123" doc:"Code on the label and in the QR Code"`
	EntryID         int64              `json:"entryId"`
	Product         StockRef           `json:"product"`
	StockUnit       string             `json:"stockUnit"`
	Supplier        StockRef           `json:"supplier"`
	Location        StockRef           `json:"location"`
	Unit            StockRef           `json:"unit" doc:"The box the lot is in (its location's box)"`
	TransferredFrom *string            `json:"transferredFrom" doc:"Lot it came from in another box (L123), when it arrived by a transfer"`
	PurchaseMode    string             `json:"purchaseMode" enum:"direct,consignment"`
	ReceivedOn      string             `json:"receivedOn" format:"date"`
	Weekday         string             `json:"weekday" enum:"sunday,monday,tuesday,wednesday,thursday,friday,saturday" doc:"Day of the entry: the label color"`
	AgeDays         int                `json:"ageDays"`
	ExpiresOn       *string            `json:"expiresOn" format:"date"`
	State           string             `json:"state" enum:"ok,attention,critical,expired"`
	Quantity        quantity.Quantity  `json:"quantity" doc:"Received"`
	Balance         quantity.Quantity  `json:"balance" doc:"Left in stock"`
	WeightKg        *quantity.Quantity `json:"weightKg" doc:"Total weight received"`
	AvgWeightKg     *quantity.Quantity `json:"avgWeightKg" doc:"Average weight of one stock unit of this lot"`
	UnitCost        *money.Money       `json:"unitCost"`
	Line            string             `json:"line" enum:"conventional,select" doc:"Faisão Select lots come from classifying part of a conventional lot"`
	ParentLotID     *int64             `json:"parentLotId" doc:"Select lot: the lot it was classified from"`
	ParentCode      *string            `json:"parentCode" doc:"Select lot: code of the lot it came from (L123)"`
	HoldReason      *string            `json:"holdReason" doc:"On hold (under evaluation): out of sales and transfers until released"`
	PriorityReason  *string            `json:"priorityReason" doc:"Marked to leave first (the fruit's condition)"`
	Photos          int32              `json:"photos"`
	Version         int32              `json:"version"`
}

// StockMovement: uma mudança no saldo do lote.
type StockMovement struct {
	ID         int64             `json:"id"`
	Kind       string            `json:"kind" enum:"entry,sale,sale_return,loss,adjustment,select_in,select_out,transfer_out,transfer_in,transfer_return"`
	Quantity   quantity.Quantity `json:"quantity" doc:"+ in, − out"`
	Reason     *string           `json:"reason" enum:"damaged,overripe,rotten,temperature,other"`
	SaleID     *int64            `json:"saleId"`
	SaleNumber *int64            `json:"saleNumber"`
	Notes      *string           `json:"notes"`
	RelatedLot *string           `json:"relatedLot" doc:"Select classification: the other lot (L123)"`
	Transfer   *string           `json:"transfer" doc:"Transfer between boxes (T12)"`
	TransferID *int64            `json:"transferId"`
	CreatedBy  *string           `json:"createdBy"`
	CreatedAt  time.Time         `json:"createdAt"`
}

// LotDetail: o lote, de onde veio e o caminho dele.
type LotDetail struct {
	Lot
	ConsignmentCommission *money.Percent  `json:"consignmentCommission"`
	DocumentNumber        *string         `json:"documentNumber"`
	Notes                 *string         `json:"notes"`
	Movements             []StockMovement `json:"movements"`
	// Faisão Select
	SelectEligible  bool                   `json:"selectEligible" doc:"The product can have Select lots"`
	SelectCriteria  []string               `json:"selectCriteria" doc:"The product's checklist for classifying"`
	SelectLot       *SelectLotRef          `json:"selectLot" doc:"Conventional lot: its Select lot, if any"`
	Classifications []SelectClassification `json:"classifications"`
	// Qualidade
	HeldAt     *time.Time `json:"heldAt"`
	HeldBy     *string    `json:"heldBy"`
	PriorityAt *time.Time `json:"priorityAt"`
	Events     []LotEvent `json:"events" doc:"Hold, release, priority and photos, oldest first"`
	PhotoList  []LotPhoto `json:"photoList"`
}

// ProductStock: o estoque de um produto.
type ProductStock struct {
	Product        StockRef          `json:"product"`
	Category       string            `json:"category"`
	StockUnit      string            `json:"stockUnit"`
	ShelfLifeDays  *int16            `json:"shelfLifeDays"`
	Balance        quantity.Quantity `json:"balance" doc:"Conventional (what sales take from)"`
	SelectBalance  quantity.Quantity `json:"selectBalance" doc:"In Faisão Select lots"`
	SelectEligible bool              `json:"selectEligible"`
	Reserved       quantity.Quantity `json:"reserved" doc:"In confirmed orders, not separated yet"`
	Held           quantity.Quantity `json:"held" doc:"Conventional balance in lots on hold (under evaluation)"`
	Available      quantity.Quantity `json:"available" doc:"Balance − on hold − reserved (can be negative)"`
	Lots           int32             `json:"lots"`
	OldestReceived *string           `json:"oldestReceived" format:"date"`
	OldestWeekday  *string           `json:"oldestWeekday"`
	NextExpiry     *string           `json:"nextExpiry" format:"date"`
	State          string            `json:"state" enum:"ok,attention,critical,expired,empty" doc:"Of the lot that expires first"`
}

// StockEntry: uma entrada de mercadoria.
type StockEntry struct {
	ID                    int64          `json:"id"`
	Supplier              StockRef       `json:"supplier"`
	ReceivedOn            string         `json:"receivedOn" format:"date"`
	PurchaseMode          string         `json:"purchaseMode" enum:"direct,consignment"`
	ConsignmentCommission *money.Percent `json:"consignmentCommission"`
	DocumentNumber        *string        `json:"documentNumber"`
	Notes                 *string        `json:"notes"`
	CreatedBy             *string        `json:"createdBy"`
	CreatedAt             time.Time      `json:"createdAt"`
	PurchaseOrderID       *int64         `json:"purchaseOrderId" doc:"The purchase order it received (PC12)"`
	Lots                  []Lot          `json:"lots"`
}

// StockEntrySummary: uma entrada na lista.
type StockEntrySummary struct {
	ID             int64     `json:"id"`
	Supplier       string    `json:"supplier"`
	ReceivedOn     string    `json:"receivedOn" format:"date"`
	PurchaseMode   string    `json:"purchaseMode" enum:"direct,consignment"`
	DocumentNumber *string   `json:"documentNumber"`
	Lots           int32     `json:"lots"`
	CreatedAt      time.Time `json:"createdAt"`
}

// StockEntryLineInput: um produto que chegou (vira um lote).
type StockEntryLineInput struct {
	ProductID  int64              `json:"productId" minimum:"1"`
	Quantity   quantity.Quantity  `json:"quantity" doc:"In stock units (boxes...)"`
	WeightKg   *quantity.Quantity `json:"weightKg,omitempty" doc:"Total weight, if known (from the supplier's invoice or the scale)"`
	UnitCost   *money.Money       `json:"unitCost,omitempty" doc:"Cost per stock unit (direct purchase)"`
	LocationID *int64             `json:"locationId,omitempty" minimum:"1" doc:"Empty = the default location"`
	Notes      *string            `json:"notes,omitempty" maxLength:"300"`
	HoldReason *string            `json:"holdReason,omitempty" maxLength:"300" doc:"The lot arrives on hold (under evaluation), out of sales until released"`
	// Linha do pedido de compra que este lote recebe. Com o pedido e sem a
	// linha, vale a linha do pedido com o mesmo produto (se houver).
	PurchaseOrderLineID int64 `json:"purchaseOrderLineId,omitempty" minimum:"0"`
}

type entryInput struct {
	Body struct {
		SupplierID            int64                 `json:"supplierId" minimum:"1"`
		ReceivedOn            string                `json:"receivedOn,omitempty" format:"date" doc:"Empty = today"`
		PurchaseMode          string                `json:"purchaseMode,omitempty" enum:"direct,consignment" doc:"Empty = the supplier's default"`
		ConsignmentCommission *money.Percent        `json:"consignmentCommission,omitempty" doc:"Consignment: empty = the supplier's"`
		DocumentNumber        *string               `json:"documentNumber,omitempty" maxLength:"60"`
		Notes                 *string               `json:"notes,omitempty" maxLength:"500"`
		UnitID                int64                 `json:"unitId,omitempty" minimum:"0" doc:"The box receiving the goods (empty = the user's box, or the main one); lines without a location go to its default location"`
		PurchaseOrderID       int64                 `json:"purchaseOrderId,omitempty" minimum:"0" doc:"The purchase order these goods arrive for (same supplier and box)"`
		Lines                 []StockEntryLineInput `json:"lines" minItems:"1" maxItems:"100"`
	}
}

type entryOutput struct{ Body StockEntry }

type idInput struct {
	ID int64 `path:"id"`
}

type entriesInput struct {
	Limit int32 `query:"limit" minimum:"1" maximum:"100" default:"30"`
}

type entriesOutput struct {
	Body struct {
		Items []StockEntrySummary `json:"items"`
	}
}

type lotsInput struct {
	UnitID     int64  `query:"unitId" minimum:"0" doc:"Only lots in this box (empty = all)"`
	ProductID  int64  `query:"productId" minimum:"0"`
	LocationID int64  `query:"locationId" minimum:"0"`
	EntryID    int64  `query:"entryId" minimum:"0"`
	All        bool   `query:"all" doc:"Also lots with no balance"`
	Line       string `query:"line" enum:"conventional,select," doc:"Only conventional or only Faisão Select lots"`
	Search     string `query:"search" maxLength:"60" doc:"Lot code (L123), product or supplier"`
	Limit      int32  `query:"limit" minimum:"1" maximum:"500" default:"200"`
}

type lotsOutput struct {
	Body struct {
		Items []Lot `json:"items"`
	}
}

type lotOutput struct{ Body LotDetail }

type productsInput struct {
	Search string `query:"search" maxLength:"60"`
	UnitID int64  `query:"unitId" minimum:"0" doc:"Only this box (empty = all boxes added up)"`
}

type productsOutput struct {
	Body struct {
		Items []ProductStock `json:"items"`
	}
}

type availabilityInput struct {
	ID            int64  `path:"id"`
	ExcludeSaleID int64  `query:"excludeSaleId" minimum:"0" doc:"The sale being edited (its items do not count as reserved)"`
	UnitID        int64  `query:"unitId" minimum:"0" doc:"Only this box (empty = all boxes added up)"`
	Line          string `query:"line" enum:"conventional,select" default:"conventional" doc:"Conventional or Faisão Select stock"`
}

type availabilityOutput struct {
	Body struct {
		Balance   quantity.Quantity `json:"balance"`
		Reserved  quantity.Quantity `json:"reserved"`
		Available quantity.Quantity `json:"available"`
	}
}

type lossInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Quantity quantity.Quantity `json:"quantity"`
		Reason   string            `json:"reason" enum:"damaged,overripe,rotten,temperature,other"`
		Notes    *string           `json:"notes,omitempty" maxLength:"300"`
	}
}

type countInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Counted quantity.Quantity `json:"counted" doc:"What was counted in the lot now"`
		Notes   *string           `json:"notes,omitempty" maxLength:"300"`
	}
}

type locationInput struct {
	ID   int64 `path:"id"`
	Body struct {
		LocationID int64 `json:"locationId" minimum:"1"`
		Version    int32 `json:"version" minimum:"1"`
	}
}

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

type handler struct{ db postgres.DB }

// Register: ver o estoque exige stock.view (ou sales.view, para a separação e
// o aviso de estoque na venda); entrada, perda, contagem e troca de local,
// stock.edit.
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	tags := []string{"Stock"}
	registerDayColors(api, h)
	registerSelect(api, h, tags)
	registerTransfers(api, h, tags)
	registerQuality(api, h, tags)

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "stock-by-product", Method: http.MethodGet, Path: "/stock/products",
		Summary: "Stock of each active product: balance, reserved, oldest lot, next expiry", Tags: tags,
	}, auth.StockView), h.products)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "product-availability", Method: http.MethodGet, Path: "/stock/products/{id}/availability",
		Summary: "How much of a product is available (balance − confirmed orders)", Tags: tags,
	}, auth.StockView, auth.SalesView), h.availability)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-lots", Method: http.MethodGet, Path: "/stock/lots",
		Summary: "Lots, the ones that expire first first", Tags: tags,
	}, auth.StockView, auth.SalesView), h.lots)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-lot", Method: http.MethodGet, Path: "/stock/lots/{id}",
		Summary: "A lot with its movements", Tags: tags,
	}, auth.StockView), h.lot)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "register-loss", Method: http.MethodPost, Path: "/stock/lots/{id}/loss",
		Summary: "Register a loss (damaged, overripe...)", Tags: tags,
	}, auth.StockEdit), h.loss)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "count-lot", Method: http.MethodPost, Path: "/stock/lots/{id}/count",
		Summary: "Inventory: set the counted quantity (the difference becomes an adjustment)", Tags: tags,
	}, auth.StockEdit), h.count)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "move-lot", Method: http.MethodPut, Path: "/stock/lots/{id}/location",
		Summary: "Move a lot to another location (box, cold room...)", Tags: tags,
	}, auth.StockEdit), h.move)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-stock-entries", Method: http.MethodGet, Path: "/stock/entries",
		Summary: "Goods entries, newest first", Tags: tags,
	}, auth.StockView), h.entries)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-stock-entry", Method: http.MethodGet, Path: "/stock/entries/{id}",
		Summary: "A goods entry with its lots", Tags: tags,
	}, auth.StockView), h.entry)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-stock-entry", Method: http.MethodPost, Path: "/stock/entries",
		Summary:     "Register goods received: each line becomes a lot",
		Description: "The lot expires after the product's shelf life, counted from the entry. Purchase mode and commission default to the supplier's.",
		Tags:        tags, DefaultStatus: http.StatusCreated,
	}, auth.StockEdit), h.createEntry)
}

func (h *handler) products(ctx context.Context, in *productsInput) (*productsOutput, error) {
	var search *string
	if s := strings.TrimSpace(in.Search); s != "" {
		search = &s
	}
	today := price.Today()
	out := &productsOutput{}
	out.Body.Items = []ProductStock{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.StockByProduct(ctx, db.StockByProductParams{Search: search, UnitID: optID(in.UnitID)})
		for _, r := range rows {
			ps := ProductStock{
				Product: StockRef{ID: r.ID, Name: productName(r.Name, r.Variety, r.Grade)}, Category: r.Category, StockUnit: r.StockUnit,
				ShelfLifeDays: r.ShelfLifeDays, Balance: r.Balance, SelectBalance: r.SelectBalance, SelectEligible: r.SelectEligible,
				Reserved: r.Reserved, Held: r.Held, Available: r.Balance.Sub(r.Held).Sub(r.Reserved),
				Lots: r.Lots, State: "empty",
			}
			if r.Lots > 0 {
				s, w := r.OldestReceived.Format(time.DateOnly), Weekday(r.OldestReceived)
				ps.OldestReceived, ps.OldestWeekday, ps.State = &s, &w, StateOK
				if r.NextExpiry.Year() > 1 {
					e := r.NextExpiry
					es := e.Format(time.DateOnly)
					ps.NextExpiry, ps.State = &es, State(&e, today)
				}
			}
			out.Body.Items = append(out.Body.Items, ps)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) availability(ctx context.Context, in *availabilityInput) (*availabilityOutput, error) {
	var exclude *int64
	if in.ExcludeSaleID > 0 {
		exclude = &in.ExcludeSaleID
	}
	out := &availabilityOutput{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		a, err := tx.ProductAvailability(ctx, db.ProductAvailabilityParams{ProductID: in.ID, Line: in.Line, ExcludeSaleID: exclude,
			UnitID: optID(in.UnitID)})
		out.Body.Balance, out.Body.Reserved, out.Body.Available = a.Balance, a.Reserved, a.Balance.Sub(a.Reserved)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) lots(ctx context.Context, in *lotsInput) (*lotsOutput, error) {
	opt := func(v int64) *int64 {
		if v > 0 {
			return &v
		}
		return nil
	}
	var search *string
	if s := strings.TrimSpace(in.Search); s != "" {
		search = &s
	}
	today := price.Today()
	out := &lotsOutput{}
	out.Body.Items = []Lot{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListLots(ctx, db.ListLotsParams{
			OnlyAvailable: !in.All, ProductID: opt(in.ProductID), LocationID: opt(in.LocationID), EntryID: opt(in.EntryID),
			Search: search, MaxRows: in.Limit, Line: optLine(in.Line), UnitID: opt(in.UnitID),
		})
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, fromListRow(r, today))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) lot(ctx context.Context, in *idInput) (*lotOutput, error) {
	var out LotDetail
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = loadLot(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &lotOutput{Body: out}, nil
}

func (h *handler) loss(ctx context.Context, in *lossInput) (*lotOutput, error) {
	b := in.Body
	if !b.Quantity.IsPositive() {
		return nil, fieldError("body.quantity", "quantity must be positive", b.Quantity)
	}
	return h.change(ctx, in.ID, func(tx postgres.Tx, balance quantity.Quantity) error {
		if b.Quantity > balance {
			return fieldError("body.quantity", fmt.Sprintf("the lot has only %s left", balance.Format()), b.Quantity)
		}
		reason := b.Reason
		return applyMovement(ctx, tx, in.ID, "loss", b.Quantity.Neg(), &reason, trim(b.Notes))
	})
}

func (h *handler) count(ctx context.Context, in *countInput) (*lotOutput, error) {
	b := in.Body
	if b.Counted.IsNegative() {
		return nil, fieldError("body.counted", "quantity cannot be negative", b.Counted)
	}
	return h.change(ctx, in.ID, func(tx postgres.Tx, balance quantity.Quantity) error {
		diff := b.Counted.Sub(balance)
		if diff.IsZero() {
			return nil // bateu: nada a ajustar
		}
		return applyMovement(ctx, tx, in.ID, "adjustment", diff, nil, trim(b.Notes))
	})
}

func (h *handler) move(ctx context.Context, in *locationInput) (*lotOutput, error) {
	var out LotDetail
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		loc, err := tx.GetStockLocation(ctx, in.Body.LocationID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !loc.Active) {
			return fieldError("body.locationId", "stock location not found", in.Body.LocationID)
		}
		if err != nil {
			return err
		}
		cur, err := tx.GetLot(ctx, in.ID)
		if err != nil {
			return err
		}
		if cur.UnitID != loc.UnitID {
			return huma.Error409Conflict("the location is in another box: goods change box by a transfer")
		}
		n, err := tx.SetLotLocation(ctx, db.SetLotLocationParams{ID: in.ID, LocationID: loc.ID, Version: in.Body.Version})
		if err != nil {
			return err
		}
		if n == 0 {
			if _, err := tx.LockLot(ctx, in.ID); err != nil {
				return err
			}
			return postgres.StaleError()
		}
		out, err = loadLot(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &lotOutput{Body: out}, nil
}

// change trava o lote, aplica fn e devolve o lote como ficou.
func (h *handler) change(ctx context.Context, id int64, fn func(tx postgres.Tx, balance quantity.Quantity) error) (*lotOutput, error) {
	var out LotDetail
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		l, err := tx.LockLot(ctx, id)
		if err != nil {
			return err
		}
		if err := fn(tx, l.Balance); err != nil {
			return err
		}
		out, err = loadLot(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &lotOutput{Body: out}, nil
}

func applyMovement(ctx context.Context, tx postgres.Tx, lotID int64, kind string, qty quantity.Quantity, reason, notes *string) error {
	if err := tx.AddLotBalance(ctx, db.AddLotBalanceParams{ID: lotID, Delta: qty}); err != nil {
		return err
	}
	return tx.CreateStockMovement(ctx, db.CreateStockMovementParams{
		LotID: lotID, Kind: kind, Quantity: qty, Reason: reason, Notes: notes, CreatedBy: actor(ctx),
	})
}

func (h *handler) entries(ctx context.Context, in *entriesInput) (*entriesOutput, error) {
	out := &entriesOutput{}
	out.Body.Items = []StockEntrySummary{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListStockEntries(ctx, in.Limit)
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, StockEntrySummary{
				ID: r.ID, Supplier: partyName(r.SupplierTradeName, r.SupplierLegalName), ReceivedOn: r.ReceivedOn.Format(time.DateOnly),
				PurchaseMode: r.PurchaseMode, DocumentNumber: r.DocumentNumber, Lots: r.Lots, CreatedAt: r.CreatedAt,
			})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) entry(ctx context.Context, in *idInput) (*entryOutput, error) {
	var out StockEntry
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = loadEntry(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &entryOutput{Body: out}, nil
}

func (h *handler) createEntry(ctx context.Context, in *entryInput) (*entryOutput, error) {
	b := in.Body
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
	var out StockEntry
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		sup, err := tx.GetEntrySupplier(ctx, b.SupplierID)
		if errors.Is(err, pgx.ErrNoRows) {
			return fieldError("body.supplierId", "supplier not found", b.SupplierID)
		}
		if err != nil {
			return err
		}
		// Pedido de compra: mesmo fornecedor; o box e a modalidade vêm dele.
		var po *db.LockPurchaseOrderRow
		poLines := map[int64]int64{}   // produto → linha do pedido
		poLineIDs := map[int64]int64{} // linha → produto
		if b.PurchaseOrderID > 0 {
			o, err := tx.LockPurchaseOrder(ctx, b.PurchaseOrderID)
			if errors.Is(err, pgx.ErrNoRows) {
				return fieldError("body.purchaseOrderId", "purchase order not found", b.PurchaseOrderID)
			}
			if err != nil {
				return err
			}
			if o.ClosedAt != nil {
				return fieldError("body.purchaseOrderId", "the purchase order is closed", b.PurchaseOrderID)
			}
			if o.SupplierID != sup.PartyID {
				return fieldError("body.supplierId", "the purchase order is from another supplier", b.SupplierID)
			}
			if b.UnitID == 0 {
				b.UnitID = o.UnitID
			}
			if b.PurchaseMode == "" {
				b.PurchaseMode, b.ConsignmentCommission = o.PurchaseMode, o.ConsignmentCommission
			}
			lines, err := tx.ListPurchaseOrderLines(ctx, o.ID)
			if err != nil {
				return err
			}
			for _, l := range lines {
				poLines[l.ProductID] = l.ID
				poLineIDs[l.ID] = l.ProductID
			}
			po = &o
		}
		// Modalidade: a informada, senão a do fornecedor.
		mode, commission := b.PurchaseMode, b.ConsignmentCommission
		if mode == "" {
			mode = sup.DefaultPurchaseMode
		}
		if mode == "consignment" && commission == nil {
			commission = sup.ConsignmentCommission
		}
		if mode != "consignment" {
			commission = nil
		}
		if mode == "consignment" && commission == nil {
			return fieldError("body.consignmentCommission", "inform the consignment commission", nil)
		}
		if commission != nil && !commission.Between(0, money.PercentFromInt(100)) {
			return fieldError("body.consignmentCommission", "must be between 0 and 100", *commission)
		}
		// O box que recebe e o local padrão dele para as linhas sem local.
		unitID, err := unit.Resolve(ctx, tx, &b.UnitID)
		if errors.Is(err, unit.ErrUnknown) {
			return unit.FieldError("body.unitId", b.UnitID)
		}
		if err != nil {
			return err
		}
		if po != nil && po.UnitID != unitID {
			return fieldError("body.unitId", "the purchase order is for another box", b.UnitID)
		}
		var defaultLoc *int64
		locs, err := tx.ListStockLocations(ctx, db.ListStockLocationsParams{UnitID: &unitID})
		if err != nil {
			return err
		}
		active := map[int64]bool{} // só os locais deste box
		for _, l := range locs {
			active[l.ID] = true
			if l.IsDefault {
				id := l.ID
				defaultLoc = &id
			}
		}
		entryID, err := tx.CreateStockEntry(ctx, db.CreateStockEntryParams{
			SupplierID: sup.PartyID, ReceivedOn: on, PurchaseMode: mode, ConsignmentCommission: commission,
			DocumentNumber: trim(b.DocumentNumber), Notes: trim(b.Notes), CreatedBy: actor(ctx),
		})
		if err != nil {
			return err
		}
		if po != nil {
			if err := tx.SetEntryPurchaseOrder(ctx, db.SetEntryPurchaseOrderParams{ID: entryID, PurchaseOrderID: &po.ID}); err != nil {
				return err
			}
		}
		for i, ln := range b.Lines {
			loc := fmt.Sprintf("body.lines[%d].", i)
			if !ln.Quantity.IsPositive() {
				return fieldError(loc+"quantity", "quantity must be positive", ln.Quantity)
			}
			if ln.WeightKg != nil && !ln.WeightKg.IsPositive() {
				return fieldError(loc+"weightKg", "weight must be positive", *ln.WeightKg)
			}
			if ln.UnitCost != nil && ln.UnitCost.IsNegative() {
				return fieldError(loc+"unitCost", "cost cannot be negative", *ln.UnitCost)
			}
			p, err := tx.GetStockProduct(ctx, ln.ProductID)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && !p.Active) {
				return fieldError(loc+"productId", "product not found", ln.ProductID)
			}
			if err != nil {
				return err
			}
			location := ln.LocationID
			if location == nil {
				location = defaultLoc
			}
			if location == nil || !active[*location] {
				return fieldError(loc+"locationId", "stock location not found in this box", location)
			}
			var expires *time.Time
			if p.ShelfLifeDays != nil {
				e := on.AddDate(0, 0, int(*p.ShelfLifeDays))
				expires = &e
			}
			lotID, err := tx.CreateLot(ctx, db.CreateLotParams{
				EntryID: entryID, ProductID: p.ID, LocationID: *location, ReceivedOn: on, ExpiresOn: expires,
				Quantity: ln.Quantity, WeightKg: ln.WeightKg, UnitCost: ln.UnitCost, Notes: trim(ln.Notes),
			})
			if err != nil {
				return err
			}
			if err := tx.CreateStockMovement(ctx, db.CreateStockMovementParams{
				LotID: lotID, Kind: "entry", Quantity: ln.Quantity, CreatedBy: actor(ctx),
			}); err != nil {
				return err
			}
			if ln.PurchaseOrderLineID > 0 || po != nil {
				lineID := ln.PurchaseOrderLineID
				if lineID > 0 {
					if pid, ok := poLineIDs[lineID]; !ok || pid != p.ID {
						return fieldError(loc+"purchaseOrderLineId", "this line is not of the purchase order or of this product", lineID)
					}
				} else {
					lineID = poLines[p.ID] // produto fora do pedido: entra sem linha
				}
				if lineID > 0 {
					if err := tx.SetLotPurchaseLine(ctx, db.SetLotPurchaseLineParams{ID: lotID, LineID: &lineID}); err != nil {
						return err
					}
				}
			}
			if reason := trim(ln.HoldReason); reason != nil {
				if err := holdLot(ctx, tx, lotID, *reason); err != nil {
					return err
				}
			}
		}
		out, err = loadEntry(ctx, tx, entryID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &entryOutput{Body: out}, nil
}

// ---------------------------------------------------------------------------
// Auxiliares
// ---------------------------------------------------------------------------

func loadEntry(ctx context.Context, tx postgres.Tx, id int64) (StockEntry, error) {
	e, err := tx.GetStockEntry(ctx, id)
	if err != nil {
		return StockEntry{}, err
	}
	out := StockEntry{
		ID: e.ID, Supplier: StockRef{ID: e.SupplierID, Name: partyName(e.SupplierTradeName, e.SupplierLegalName)},
		ReceivedOn: e.ReceivedOn.Format(time.DateOnly), PurchaseMode: e.PurchaseMode, ConsignmentCommission: e.ConsignmentCommission,
		DocumentNumber: e.DocumentNumber, Notes: e.Notes, CreatedBy: e.CreatedByName, CreatedAt: e.CreatedAt, Lots: []Lot{},
		PurchaseOrderID: e.PurchaseOrderID,
	}
	rows, err := tx.ListLots(ctx, db.ListLotsParams{EntryID: &id, MaxRows: 500})
	if err != nil {
		return StockEntry{}, err
	}
	today := price.Today()
	for _, r := range rows {
		out.Lots = append(out.Lots, fromListRow(r, today))
	}
	return out, nil
}

func loadLot(ctx context.Context, tx postgres.Tx, id int64) (LotDetail, error) {
	r, err := tx.GetLot(ctx, id)
	if err != nil {
		return LotDetail{}, err
	}
	lot := buildLot(r.ID, r.EntryID, r.ProductID, productName(r.ProductName, r.ProductVariety, r.ProductGrade), r.StockUnit,
		r.SupplierID, partyName(r.SupplierTradeName, r.SupplierLegalName), r.LocationID, r.LocationName, r.PurchaseMode,
		r.ReceivedOn, r.ExpiresOn, r.Quantity, r.Balance, r.WeightKg, r.UnitCost, r.Version, price.Today())
	setLine(&lot, r.Line, r.ParentLotID)
	lot.Unit = StockRef{ID: r.UnitID, Name: r.UnitName}
	lot.TransferredFrom = codePtr(r.TransferredFromLotID)
	lot.HoldReason, lot.PriorityReason = r.HoldReason, r.PriorityReason
	out := LotDetail{Lot: lot, ConsignmentCommission: r.ConsignmentCommission, DocumentNumber: r.DocumentNumber, Notes: r.Notes, Movements: []StockMovement{},
		HeldAt: r.HeldAt, HeldBy: r.HeldByName, PriorityAt: r.PriorityAt}
	if err := loadQuality(ctx, tx, &out); err != nil {
		return LotDetail{}, err
	}
	if err := loadSelect(ctx, tx, &out); err != nil {
		return LotDetail{}, err
	}
	moves, err := tx.ListLotMovements(ctx, id)
	if err != nil {
		return LotDetail{}, err
	}
	for _, m := range moves {
		out.Movements = append(out.Movements, StockMovement{
			ID: m.ID, Kind: m.Kind, Quantity: m.Quantity, Reason: m.Reason, SaleID: m.SaleID, SaleNumber: m.SaleNumber,
			Notes: m.Notes, CreatedBy: m.CreatedByName, CreatedAt: m.CreatedAt, RelatedLot: codePtr(m.RelatedLotID),
			Transfer: transferCodePtr(m.TransferID), TransferID: m.TransferID,
		})
	}
	return out, nil
}

func fromListRow(r db.ListLotsRow, today time.Time) Lot {
	l := buildLot(r.ID, r.EntryID, r.ProductID, productName(r.ProductName, r.ProductVariety, r.ProductGrade), r.StockUnit,
		r.SupplierID, partyName(r.SupplierTradeName, r.SupplierLegalName), r.LocationID, r.LocationName, r.PurchaseMode,
		r.ReceivedOn, r.ExpiresOn, r.Quantity, r.Balance, r.WeightKg, r.UnitCost, r.Version, today)
	setLine(&l, r.Line, r.ParentLotID)
	l.Unit = StockRef{ID: r.UnitID, Name: r.UnitName}
	l.HoldReason, l.PriorityReason, l.Photos = r.HoldReason, r.PriorityReason, r.Photos
	return l
}

func transferCodePtr(id *int64) *string {
	if id == nil {
		return nil
	}
	s := TransferCode(*id)
	return &s
}

// optID: 0 = sem filtro.
func optID(v int64) *int64 {
	if v > 0 {
		return &v
	}
	return nil
}

func buildLot(id, entryID, productID int64, product, stockUnit string, supplierID int64, supplier string, locationID int64,
	location, mode string, received time.Time, expires *time.Time, qty, balance quantity.Quantity, weight *quantity.Quantity,
	cost *money.Money, version int32, today time.Time) Lot {
	l := Lot{
		ID: id, Code: Code(id), EntryID: entryID, Product: StockRef{ID: productID, Name: product}, StockUnit: stockUnit,
		Supplier: StockRef{ID: supplierID, Name: supplier}, Location: StockRef{ID: locationID, Name: location}, PurchaseMode: mode,
		ReceivedOn: received.Format(time.DateOnly), Weekday: Weekday(received), AgeDays: AgeDays(received, today),
		State: State(expires, today), Quantity: qty, Balance: balance, WeightKg: weight, UnitCost: cost, Version: version,
	}
	if expires != nil {
		s := expires.Format(time.DateOnly)
		l.ExpiresOn = &s
	}
	if weight != nil && qty.IsPositive() {
		// peso médio = peso total ÷ quantidade (em milésimos)
		avg := quantity.FromThousandths(weight.Thousandths() * quantity.One.Thousandths() / qty.Thousandths())
		l.AvgWeightKg = &avg
	}
	return l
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

func partyName(trade *string, legal string) string {
	if trade != nil && *trade != "" {
		return *trade
	}
	return legal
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
