package sale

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
	"github.com/RicoGama/ceasa-fruit/api/internal/delivery"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/paymentterm"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
	"github.com/RicoGama/ceasa-fruit/api/internal/receivable"
	"github.com/RicoGama/ceasa-fruit/api/internal/stock"
	"github.com/RicoGama/ceasa-fruit/api/internal/unit"
)

// ---------------------------------------------------------------------------
// Tipos da API
// ---------------------------------------------------------------------------

// SaleCustomer: o cliente da venda.
type SaleCustomer struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Document *string `json:"document"`
}

// Sale como aparece na lista.
type Sale struct {
	ID           int64         `json:"id"`
	Number       int64         `json:"number"`
	Customer     *SaleCustomer `json:"customer" doc:"Empty = walk-in customer at the counter"`
	Channel      string        `json:"channel" enum:"counter,phone,whatsapp,email,salesperson,website"`
	Status       string        `json:"status" enum:"confirmed,separated,delivered,cancelled"`
	DeliveryMode string        `json:"deliveryMode" enum:"pickup,delivery"`
	DeliveryDate *string       `json:"deliveryDate" format:"date"`
	Salesperson  *string       `json:"salesperson"`
	Total        money.Money   `json:"total"`
	UnitID       int64         `json:"unitId" doc:"The box that sold"`
	UnitName     string        `json:"unitName"`
	Items        int32         `json:"items" doc:"Number of items"`
	SoldAt       time.Time     `json:"soldAt"`
}

// SaleItem: uma linha da venda.
type SaleItem struct {
	ID            int64              `json:"id"`
	ProductID     int64              `json:"productId"`
	ProductName   string             `json:"productName" example:"Banana prata (2ª)"`
	Line          string             `json:"line" enum:"conventional,select" doc:"Faisão Select leaves only from Select lots"`
	UnitKind      string             `json:"unitKind" enum:"stock,kg,packaging"`
	PackagingID   *int64             `json:"packagingId"`
	UnitLabel     string             `json:"unitLabel" example:"caixa"`
	Quantity      quantity.Quantity  `json:"quantity"`
	StockQuantity *quantity.Quantity `json:"stockQuantity" doc:"Quantity in stock units (empty = packaging that varies)"`
	UnitPrice     money.Money        `json:"unitPrice"`
	ListPrice     *money.Money       `json:"listPrice" doc:"Price list at the time of the sale (daily price with the customer's table)"`
	Gross         money.Money        `json:"gross" doc:"Quantity × unit price"`
	Discount      money.Money        `json:"discount"`
	Total         money.Money        `json:"total"`
	Lots          []SaleItemLot      `json:"lots" doc:"Lots it left from (after separating/delivering)"`
	Missing       *quantity.Quantity `json:"missing" doc:"Stock units that were not in stock when it left"`
}

// SaleItemLot: de que lote saiu (parte de) um item.
type SaleItemLot struct {
	LotID      int64             `json:"lotId"`
	Code       string            `json:"code"`
	Quantity   quantity.Quantity `json:"quantity"`
	ReceivedOn string            `json:"receivedOn" format:"date"`
	Weekday    string            `json:"weekday"`
	Location   string            `json:"location"`
}

// SaleInstallment: uma parcela do pagamento.
type SaleInstallment struct {
	ID         int64       `json:"id" doc:"Installment id (to receive it)"`
	Number     int16       `json:"number"`
	DueDate    string      `json:"dueDate" format:"date"`
	Amount     money.Money `json:"amount"`
	Method     string      `json:"method" enum:"cash,pix,card,boleto,check,credit"`
	PaidAmount money.Money `json:"paidAmount"`
	PaidAt     *time.Time  `json:"paidAt"`
}

// SalePaymentTerm: a condição de pagamento escolhida.
type SalePaymentTerm struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// SaleDetail: a venda inteira e o que dá para fazer com ela agora.
type SaleDetail struct {
	ID            int64             `json:"id"`
	Number        int64             `json:"number"`
	UnitID        int64             `json:"unitId" doc:"The box that sold (stock leaves only from its lots)"`
	UnitName      string            `json:"unitName"`
	Customer      *SaleCustomer     `json:"customer"`
	Channel       string            `json:"channel" enum:"counter,phone,whatsapp,email,salesperson,website"`
	SalespersonID *int64            `json:"salespersonId"`
	Salesperson   *string           `json:"salesperson"`
	Status        string            `json:"status" enum:"confirmed,separated,delivered,cancelled"`
	DeliveryMode  string            `json:"deliveryMode" enum:"pickup,delivery"`
	DeliveryDate  *string           `json:"deliveryDate" format:"date"`
	PaymentTerm   *SalePaymentTerm  `json:"paymentTerm"`
	Subtotal      money.Money       `json:"subtotal"`
	Discount      money.Money       `json:"discount"`
	Total         money.Money       `json:"total"`
	Notes         *string           `json:"notes"`
	CancelReason  *string           `json:"cancelReason"`
	CreatedBy     *string           `json:"createdBy"`
	SoldAt        time.Time         `json:"soldAt"`
	DeliveredAt   *time.Time        `json:"deliveredAt"`
	CancelledAt   *time.Time        `json:"cancelledAt"`
	Items         []SaleItem        `json:"items"`
	Installments  []SaleInstallment `json:"installments"`
	Actions       []string          `json:"actions" doc:"Status changes allowed now"`
	Editable      bool              `json:"editable" doc:"Items and data can still change (only while confirmed)"`
	InboxOrderID  *int64            `json:"inboxOrderId" doc:"The order received (orders inbox) this sale answers"`
	Freight       *SaleFreight      `json:"freight" doc:"Freight charged for the delivery (null = none)"`
	Version       int32             `json:"version"`
	UpdatedAt     time.Time         `json:"updatedAt"`
}

// ---------------------------------------------------------------------------
// Entradas
// ---------------------------------------------------------------------------

// SaleItemInput: um item como a tela manda.
type SaleItemInput struct {
	ProductID   int64             `json:"productId" minimum:"1"`
	Line        string            `json:"line,omitempty" enum:"conventional,select" doc:"Faisão Select (only eligible products; leaves only from Select lots). Empty = conventional"`
	UnitKind    string            `json:"unitKind" enum:"stock,kg,packaging" doc:"stock = the product's stock unit; kg = by weight (average weight); packaging = one of the product's packagings"`
	PackagingID *int64            `json:"packagingId,omitempty" minimum:"1" doc:"Required when unitKind = packaging"`
	Quantity    quantity.Quantity `json:"quantity"`
	UnitPrice   money.Money       `json:"unitPrice"`
	Discount    money.Money       `json:"discount,omitempty" doc:"Discount on this item (R$)"`
}

// SaleInstallmentInput: uma parcela informada à mão.
type SaleInstallmentInput struct {
	DueDate string      `json:"dueDate" format:"date"`
	Amount  money.Money `json:"amount"`
	Method  string      `json:"method" enum:"cash,pix,card,boleto,check,credit"`
}

// SaleFields: os dados da venda (criar e alterar).
type SaleFields struct {
	UnitID        int64                  `json:"unitId,omitempty" minimum:"0" doc:"The box selling (stock leaves from its lots). Empty = the user's box, or the main one; on update, keep"`
	CustomerID    *int64                 `json:"customerId,omitempty" minimum:"1" doc:"Empty = walk-in customer (counter only)"`
	Channel       string                 `json:"channel" enum:"counter,phone,whatsapp,email,salesperson,website"`
	SalespersonID *int64                 `json:"salespersonId,omitempty" minimum:"1" doc:"Empty = the logged user"`
	DeliveryMode  string                 `json:"deliveryMode" enum:"pickup,delivery"`
	DeliveryDate  string                 `json:"deliveryDate,omitempty" format:"date" doc:"Empty = today"`
	PaymentTermID *int64                 `json:"paymentTermId,omitempty" minimum:"1" doc:"Empty = the customer's default, or cash"`
	PaymentMethod string                 `json:"paymentMethod,omitempty" enum:"cash,pix,card,boleto,check,credit" doc:"Method of the generated installments; empty = cash for à vista, credit otherwise"`
	Installments  []SaleInstallmentInput `json:"installments,omitempty" maxItems:"24" doc:"Empty = generated from the payment term"`
	Items         []SaleItemInput        `json:"items" minItems:"1" maxItems:"200"`
	Notes         *string                `json:"notes,omitempty" maxLength:"500"`
	Freight       *FreightInput          `json:"freight,omitempty" doc:"Delivery by the company: freight per km. Empty = no freight"`

	deliveryDate time.Time
}

// FreightInput: o frete da entrega (frete por km, pacote delivery).
type FreightInput struct {
	Km         quantity.Quantity `json:"km" doc:"Distance from the box to the customer (one way)"`
	Amount     *money.Money      `json:"amount,omitempty" doc:"Charged freight; empty = the rule (km × price, minimum, free above). Below the rule counts as discount"`
	FromUnitID *int64            `json:"fromUnitId,omitempty" minimum:"1" doc:"The box the truck leaves from; empty = the sale\'s box"`
}

// SaleFreight: o frete cobrado na venda.
type SaleFreight struct {
	Amount     money.Money        `json:"amount"`
	Km         *quantity.Quantity `json:"km"`
	PricePerKm *money.Money       `json:"pricePerKm"`
	RoundTrip  bool               `json:"roundTrip"`
	Suggested  *money.Money       `json:"suggested" doc:"What the rule calculated"`
	FromUnitID *int64             `json:"fromUnitId" doc:"The box the delivery leaves from (null = the sale\'s box)"`
	FromUnit   *string            `json:"fromUnit"`
}

// Resolve confere o que as tags não expressam.
func (f *SaleFields) Resolve(huma.Context) []error {
	var errs []error
	fail := func(field, msg string, v any) {
		errs = append(errs, &huma.ErrorDetail{Location: "body." + field, Message: msg, Value: v})
	}
	f.deliveryDate = today()
	if f.DeliveryDate != "" {
		d, err := time.Parse(time.DateOnly, f.DeliveryDate)
		if err != nil {
			fail("deliveryDate", "invalid date", f.DeliveryDate)
		} else {
			f.deliveryDate = d
		}
	}
	if f.CustomerID == nil && f.Channel != "counter" {
		fail("customerId", "choose the customer (only counter sales can be without one)", nil)
	}
	if f.CustomerID == nil && f.DeliveryMode == "delivery" {
		fail("customerId", "a delivery needs a registered customer", nil)
	}
	for i, it := range f.Items {
		loc := fmt.Sprintf("items[%d].", i)
		if !it.Quantity.IsPositive() {
			fail(loc+"quantity", "quantity must be positive", it.Quantity)
		}
		if it.UnitPrice.IsNegative() {
			fail(loc+"unitPrice", "price cannot be negative", it.UnitPrice)
		}
		if it.Discount.IsNegative() {
			fail(loc+"discount", "discount cannot be negative", it.Discount)
		}
		if (it.UnitKind == "packaging") != (it.PackagingID != nil) {
			fail(loc+"packagingId", "packaging is required only when selling by packaging", it.PackagingID)
		}
	}
	for i, p := range f.Installments {
		if _, err := time.Parse(time.DateOnly, p.DueDate); err != nil {
			fail(fmt.Sprintf("installments[%d].dueDate", i), "invalid date", p.DueDate)
		}
		if !p.Amount.IsPositive() {
			fail(fmt.Sprintf("installments[%d].amount", i), "amount must be positive", p.Amount)
		}
	}
	if f.Notes != nil {
		if n := strings.TrimSpace(*f.Notes); n == "" {
			f.Notes = nil
		} else {
			f.Notes = &n
		}
	}
	return errs
}

type createInput struct {
	Body struct {
		SaleFields
		DeliverNow   bool   `json:"deliverNow,omitempty" doc:"Counter sale: the customer takes the goods now (created as delivered)"`
		WebOrderID   *int64 `json:"webOrderId,omitempty" minimum:"1" doc:"The customer's web order this sale confirms"`
		InboxOrderID *int64 `json:"inboxOrderId,omitempty" minimum:"1" doc:"The order received (orders inbox) this sale answers"`
	}
}

type updateInput struct {
	ID   int64 `path:"id"`
	Body struct {
		SaleFields
		Version int32 `json:"version" minimum:"1"`
	}
}

type idInput struct {
	ID int64 `path:"id"`
}

type statusInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Action  string  `json:"action" enum:"separate,deliver,cancel"`
		Reason  *string `json:"reason,omitempty" maxLength:"300" doc:"Cancel: why"`
		Picks   []Pick  `json:"picks,omitempty" maxItems:"200" doc:"Separate/deliver: the lot read on the label for some items; the others leave from the lot that expires first"`
		Version int32   `json:"version" minimum:"1"`
	}
}

// Pick: o lote lido na etiqueta para um item.
type Pick struct {
	SaleItemID int64 `json:"saleItemId" minimum:"1"`
	LotID      int64 `json:"lotId" minimum:"1"`
}

type listInput struct {
	UnitID     int64  `query:"unitId" minimum:"0" doc:"Only this box (empty = all)"`
	Status     string `query:"status" enum:"confirmed,separated,delivered,cancelled"`
	CustomerID int64  `query:"customerId" minimum:"0"`
	SoldFrom   string `query:"soldFrom" format:"date"`
	SoldTo     string `query:"soldTo" format:"date"`
	Search     string `query:"search" maxLength:"60" doc:"Sale number or customer name"`
	Page       int32  `query:"page" minimum:"1" default:"1"`
	PageSize   int32  `query:"pageSize" minimum:"1" maximum:"100" default:"50"`
}

type listOutput struct {
	Body struct {
		Items []Sale      `json:"items"`
		Total int64       `json:"total"`
		Sum   money.Money `json:"sum" doc:"Sum of the filtered sales, cancelled ones excluded"`
	}
}

type detailOutput struct{ Body SaleDetail }

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

type handler struct {
	db       postgres.DB
	webOrder WebOrderAccepter
	inbox    InboxConverter
}

// InboxConverter liga a venda ao pedido da caixa de entrada que ela atende
// (pacote inbox), na mesma transação.
type InboxConverter func(ctx context.Context, tx postgres.Tx, orderID int64, customerID *int64, saleID int64) error

// WebOrderAccepter liga a venda ao pedido do site que ela confirma (pacote
// weborder), na mesma transação.
type WebOrderAccepter func(ctx context.Context, tx postgres.Tx, orderID int64, customerID *int64, saleID int64) error

// Register adiciona as rotas: ver exige sales.view; vender e mudar a situação, sales.edit.
func Register(api huma.API, database postgres.DB, webOrder WebOrderAccepter, inbox InboxConverter) {
	h := &handler{db: database, webOrder: webOrder, inbox: inbox}
	tags := []string{"Sales"}

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-sales", Method: http.MethodGet, Path: "/sales",
		Summary: "Sales and orders, newest first", Tags: tags,
	}, auth.SalesView), h.list)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-sale", Method: http.MethodGet, Path: "/sales/{id}",
		Summary: "A sale with its items and installments", Tags: tags,
	}, auth.SalesView), h.get)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-sale", Method: http.MethodPost, Path: "/sales",
		Summary:     "Register a sale or order",
		Description: "Installments are generated from the payment term when not given. The discount is limited by the seller's role.",
		Tags:        tags, DefaultStatus: http.StatusCreated,
	}, auth.SalesEdit), h.create)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-sale", Method: http.MethodPut, Path: "/sales/{id}",
		Summary:     "Change a sale",
		Description: "Only while confirmed (before separating). Items and installments are replaced.",
		Tags:        tags,
	}, auth.SalesEdit), h.update)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "set-sale-status", Method: http.MethodPost, Path: "/sales/{id}/status",
		Summary:     "Separate, deliver or cancel a sale",
		Description: "Only the actions in `actions` are accepted. A delivered sale is not cancelled: it is undone by a return.",
		Tags:        tags,
	}, auth.SalesEdit), h.setStatus)
	registerPicking(api, h)
}

func (h *handler) list(ctx context.Context, in *listInput) (*listOutput, error) {
	var from, to *time.Time
	for _, p := range []struct {
		s   string
		dst **time.Time
		loc string
	}{{in.SoldFrom, &from, "query.soldFrom"}, {in.SoldTo, &to, "query.soldTo"}} {
		if p.s == "" {
			continue
		}
		d, err := time.Parse(time.DateOnly, p.s)
		if err != nil {
			return nil, fieldError(p.loc, "invalid date", p.s)
		}
		*p.dst = &d
	}
	var status, search *string
	var customer, unitFilter *int64
	if in.UnitID > 0 {
		unitFilter = &in.UnitID
	}
	if in.Status != "" {
		status = &in.Status
	}
	if s := strings.TrimSpace(in.Search); s != "" {
		search = &s
	}
	if in.CustomerID > 0 {
		customer = &in.CustomerID
	}
	out := &listOutput{}
	out.Body.Items = []Sale{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListSales(ctx, db.ListSalesParams{
			Status: status, CustomerID: customer, SoldFrom: from, SoldTo: to, Search: search, UnitID: unitFilter,
			MaxRows: in.PageSize, Skip: (in.Page - 1) * in.PageSize,
		})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, Sale{
				ID: r.ID, Number: r.Number, Customer: customerRef(r.CustomerID, r.CustomerTradeName, r.CustomerLegalName, nil),
				Channel: r.Channel, Status: r.Status, DeliveryMode: r.DeliveryMode, DeliveryDate: dateStr(r.DeliveryDate),
				Salesperson: r.SalespersonName, Total: r.Total, Items: r.Items, SoldAt: r.SoldAt, UnitID: r.UnitID, UnitName: r.UnitName,
			})
		}
		c, err := tx.CountSales(ctx, db.CountSalesParams{Status: status, CustomerID: customer, SoldFrom: from, SoldTo: to, Search: search, UnitID: unitFilter})
		out.Body.Total, out.Body.Sum = c.Count, c.Total
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) get(ctx context.Context, in *idInput) (*detailOutput, error) {
	var out SaleDetail
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &detailOutput{Body: out}, nil
}

func (h *handler) create(ctx context.Context, in *createInput) (*detailOutput, error) {
	f := in.Body.SaleFields
	status := StatusConfirmed
	if in.Body.DeliverNow {
		if f.Channel != "counter" || f.DeliveryMode != "pickup" {
			return nil, fieldError("body.deliverNow", "only a counter sale picked up now can be created as delivered", true)
		}
		status = StatusDelivered
	}
	if in.Body.WebOrderID != nil && in.Body.InboxOrderID != nil {
		return nil, fieldError("body.inboxOrderId", "a site order is confirmed with webOrderId only", *in.Body.InboxOrderID)
	}
	var out SaleDetail
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		id, err := insert(ctx, tx, &f, status)
		if err != nil {
			return err
		}
		if in.Body.WebOrderID != nil {
			if h.webOrder == nil {
				return huma.Error503ServiceUnavailable("web orders are not enabled")
			}
			if err := h.webOrder(ctx, tx, *in.Body.WebOrderID, f.CustomerID, id); err != nil {
				return err
			}
		}
		if in.Body.InboxOrderID != nil {
			if h.inbox == nil {
				return huma.Error503ServiceUnavailable("orders inbox is not enabled")
			}
			if err := h.inbox(ctx, tx, *in.Body.InboxOrderID, f.CustomerID, id); err != nil {
				return err
			}
		}
		if status == StatusDelivered { // balcão: o cliente leva agora, o estoque sai agora
			if _, err := stock.Allocate(ctx, tx, id, nil, actor(ctx)); err != nil {
				return err
			}
		}
		out, err = load(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &detailOutput{Body: out}, nil
}

// insert grava uma venda nova (sem os ganchos de pedido do site/caixa de entrada).
func insert(ctx context.Context, tx postgres.Tx, f *SaleFields, status string) (int64, error) {
	unitID, err := unit.Resolve(ctx, tx, &f.UnitID)
	if errors.Is(err, unit.ErrUnknown) {
		return 0, unit.FieldError("body.unitId", f.UnitID)
	}
	if err != nil {
		return 0, err
	}
	p, err := prepare(ctx, tx, f, nil)
	if err != nil {
		return 0, err
	}
	// O número sai do contador dentro da transação: se ela desfizer, o
	// número volta e não fica buraco na sequência.
	number, err := tx.NextSaleNumber(ctx)
	if err != nil {
		return 0, err
	}
	id, err := tx.CreateSale(ctx, db.CreateSaleParams{
		UnitID: unitID, Number: number, CustomerID: f.CustomerID, Channel: f.Channel, SalespersonID: p.salesperson,
		Status: status, DeliveryMode: f.DeliveryMode, DeliveryDate: &f.deliveryDate, PaymentTermID: p.term,
		Subtotal: p.subtotal, Discount: p.discount, Total: p.total, Notes: f.Notes, CreatedBy: actor(ctx),
		Freight: p.freight, FreightKm: p.freightKm, FreightPricePerKm: p.freightPrice, FreightRoundTrip: p.freightRoundTrip,
		FreightSuggested: p.freightSuggested, FreightFromUnitID: p.freightFrom,
	})
	if err != nil {
		return 0, err
	}
	if err := p.save(ctx, tx, id); err != nil {
		return 0, err
	}
	if err := tx.SetSaleCreditOverride(ctx, db.SetSaleCreditOverrideParams{ID: id, CreditOverrideBy: p.creditOverrideBy}); err != nil {
		return 0, err
	}
	return id, nil
}

// Create grava uma venda confirmada dentro da transação de outro módulo (o
// mapa de pedido por lojas gera uma venda por loja, todas ou nenhuma). As
// mesmas regras do POST /sales: preço, desconto do papel, crédito, parcelas.
func Create(ctx context.Context, tx postgres.Tx, f SaleFields) (int64, error) {
	if errs := f.Resolve(nil); len(errs) > 0 {
		return 0, huma.Error422UnprocessableEntity("validation failed", errs...)
	}
	return insert(ctx, tx, &f, StatusConfirmed)
}

// MapError: os erros da venda como a API devolve (para quem chama Create).
func MapError(err error) error { return mapError(err) }

func (h *handler) update(ctx context.Context, in *updateInput) (*detailOutput, error) {
	f := in.Body.SaleFields
	var out SaleDetail
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		cur, err := tx.GetSale(ctx, in.ID)
		if err != nil {
			return err
		}
		if cur.Version != in.Body.Version {
			return postgres.StaleError()
		}
		if cur.Status != StatusConfirmed {
			return huma.Error409Conflict("the sale was already separated, delivered or cancelled; it can no longer be changed")
		}
		if err := noReceipts(ctx, tx, in.ID, "changed"); err != nil {
			return err
		}
		if err := invoiceAllows(ctx, tx, in.ID, false); err != nil {
			return err
		}
		unitID := cur.UnitID
		if f.UnitID > 0 && f.UnitID != cur.UnitID {
			if unitID, err = unit.Resolve(ctx, tx, &f.UnitID); err != nil {
				if errors.Is(err, unit.ErrUnknown) {
					return unit.FieldError("body.unitId", f.UnitID)
				}
				return err
			}
		}
		p, err := prepare(ctx, tx, &f, &cur)
		if err != nil {
			return err
		}
		rows, err := tx.UpdateSale(ctx, db.UpdateSaleParams{
			ID: in.ID, UnitID: unitID, Version: in.Body.Version, CustomerID: f.CustomerID, Channel: f.Channel,
			SalespersonID: p.salesperson, DeliveryMode: f.DeliveryMode, DeliveryDate: &f.deliveryDate,
			PaymentTermID: p.term, Subtotal: p.subtotal, Discount: p.discount, Total: p.total, Notes: f.Notes,
			Freight: p.freight, FreightKm: p.freightKm, FreightPricePerKm: p.freightPrice, FreightRoundTrip: p.freightRoundTrip,
			FreightSuggested: p.freightSuggested, FreightFromUnitID: p.freightFrom,
		})
		if err != nil {
			return err
		}
		if rows == 0 {
			return postgres.StaleError()
		}
		if err := tx.DeleteSaleItems(ctx, in.ID); err != nil {
			return err
		}
		if err := tx.DeleteSaleInstallments(ctx, in.ID); err != nil {
			return err
		}
		if err := p.save(ctx, tx, in.ID); err != nil {
			return err
		}
		if err := tx.SetSaleCreditOverride(ctx, db.SetSaleCreditOverrideParams{ID: in.ID, CreditOverrideBy: p.creditOverrideBy}); err != nil {
			return err
		}
		out, err = load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &detailOutput{Body: out}, nil
}

func (h *handler) setStatus(ctx context.Context, in *statusInput) (*detailOutput, error) {
	b := in.Body
	var reason *string
	if b.Reason != nil {
		if r := strings.TrimSpace(*b.Reason); r != "" {
			reason = &r
		}
	}
	if b.Action == ActionCancel && reason == nil {
		return nil, fieldError("body.reason", "tell why the sale is being cancelled", nil)
	}
	if b.Action != ActionCancel {
		reason = nil
	}
	var out SaleDetail
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		cur, err := tx.GetSale(ctx, in.ID)
		if err != nil {
			return err
		}
		if cur.Version != b.Version {
			return postgres.StaleError()
		}
		if b.Action == ActionCancel {
			if err := noReceipts(ctx, tx, in.ID, "cancelled"); err != nil {
				return err
			}
			if err := invoiceAllows(ctx, tx, in.ID, true); err != nil {
				return err
			}
		}
		next, ok := Next(cur.Status, b.Action)
		if ok {
			// Estoque: sai na separação (ou na entrega direta) e volta se a
			// venda separada for cancelada.
			switch {
			case cur.Status == StatusConfirmed && (next == StatusSeparated || next == StatusDelivered):
				picks := map[int64]int64{}
				for _, p := range b.Picks {
					picks[p.SaleItemID] = p.LotID
				}
				if _, err := stock.Allocate(ctx, tx, in.ID, picks, actor(ctx)); err != nil {
					return err
				}
			case cur.Status == StatusSeparated && next == StatusCancelled:
				if err := stock.Release(ctx, tx, in.ID, actor(ctx)); err != nil {
					return err
				}
			}
		}
		if !ok {
			if cur.Status == StatusDelivered && b.Action == ActionCancel {
				return huma.Error409Conflict("a delivered sale cannot be cancelled; register a return instead")
			}
			return huma.Error409Conflict("this action is not possible in the sale's current status")
		}
		rows, err := tx.SetSaleStatus(ctx, db.SetSaleStatusParams{ID: in.ID, Version: b.Version, Status: next, CancelReason: reason})
		if err != nil {
			return err
		}
		if rows == 0 {
			return postgres.StaleError()
		}
		out, err = load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &detailOutput{Body: out}, nil
}

// ---------------------------------------------------------------------------
// Regras: itens, desconto, parcelas
// ---------------------------------------------------------------------------

// prepared: a venda conferida e calculada, pronta para gravar.
type prepared struct {
	items                     []db.CreateSaleItemParams
	installments              []db.CreateSaleInstallmentParams
	subtotal, discount, total money.Money
	listBase                  money.Money // soma pelo preço de tabela (ou pelo preço vendido, sem tabela)
	// frete (entrega pelo Faisão): somado no total
	freight                        money.Money
	freightKm                      *quantity.Quantity
	freightPrice, freightSuggested *money.Money
	freightRoundTrip               *bool
	freightFrom                    *int64
	creditOverrideBy               *int64 // vendeu acima do limite de crédito
	salesperson, term              *int64
}

func (p *prepared) save(ctx context.Context, tx postgres.Tx, id int64) error {
	for _, it := range p.items {
		it.SaleID = id
		if err := tx.CreateSaleItem(ctx, it); err != nil {
			return err
		}
	}
	for _, in := range p.installments {
		in.SaleID = id
		if err := tx.CreateSaleInstallment(ctx, in); err != nil {
			return err
		}
	}
	return nil
}

// prepare confere cliente, produtos, desconto e parcelas e calcula os
// totais. cur é a venda atual na alteração (nil ao criar).
func prepare(ctx context.Context, tx postgres.Tx, f *SaleFields, cur *db.GetSaleRow) (*prepared, error) {
	p, err := prepareItems(ctx, tx, f, cur)
	if err != nil {
		return nil, err
	}
	sold := today()
	var saleID *int64
	if cur != nil {
		sold, saleID = dateOf(cur.SoldAt), &cur.ID
	}
	if err := checkCredit(ctx, tx, p, f.CustomerID, saleID, sold); err != nil {
		return nil, err
	}
	return p, nil
}

// prepareItems confere e calcula itens, desconto e parcelas.
func prepareItems(ctx context.Context, tx postgres.Tx, f *SaleFields, cur *db.GetSaleRow) (*prepared, error) {
	p := &prepared{}

	// Cliente: bloqueado ou inativo não compra.
	var custTerm, custTable *int64
	if f.CustomerID != nil {
		c, err := tx.GetSaleCustomer(ctx, *f.CustomerID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fieldError("body.customerId", "customer not found", *f.CustomerID)
		}
		if err != nil {
			return nil, err
		}
		switch c.Status {
		case "blocked":
			return nil, fieldError("body.customerId", "this customer is blocked", *f.CustomerID)
		case "inactive":
			return nil, fieldError("body.customerId", "this customer is inactive", *f.CustomerID)
		}
		custTerm, custTable = c.DefaultPaymentTermID, c.PriceTableID
	}

	// Vendedor: quem está logado, se não disserem outro.
	p.salesperson = f.SalespersonID
	if p.salesperson == nil {
		p.salesperson = actor(ctx)
	}

	// Preço de tabela: o do dia da venda, com a tabela do cliente.
	sold := today()
	if cur != nil {
		sold = dateOf(cur.SoldAt)
	}
	table, err := price.LoadTable(ctx, tx, custTable)
	if err != nil {
		return nil, err
	}
	quotes := map[string]map[string]price.Quote{} // por produto e linha

	// Itens.
	for i, in := range f.Items {
		loc := fmt.Sprintf("body.items[%d].", i)
		prod, err := tx.GetSaleProduct(ctx, in.ProductID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fieldError(loc+"productId", "product not found", in.ProductID)
		}
		if err != nil {
			return nil, err
		}
		if !prod.Active {
			return nil, fieldError(loc+"productId", "this product is inactive", in.ProductID)
		}
		line := in.Line
		if line == "" {
			line = price.LineConventional
		}
		if line == price.LineSelect && !prod.SelectEligible {
			return nil, fieldError(loc+"line", "this product is not Faisão Select eligible", in.ProductID)
		}
		var packQty *quantity.Quantity
		label := price.UnitName(prod.StockUnit)
		switch in.UnitKind {
		case "kg":
			if !prod.SellsByWeight && prod.StockUnit != "kg" {
				return nil, fieldError(loc+"unitKind", ErrNotByWeight.Error(), in.UnitKind)
			}
			label = "kg"
		case "packaging":
			pk, err := tx.GetSalePackaging(ctx, *in.PackagingID)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && pk.ProductID != prod.ID) {
				return nil, fieldError(loc+"packagingId", "packaging not found for this product", *in.PackagingID)
			}
			if err != nil {
				return nil, err
			}
			packQty, label = pk.Quantity, pk.Name
		}
		stockQty, err := StockQuantity(in.UnitKind, in.Quantity, prod.StockUnit, prod.NominalWeightKg, packQty)
		if err != nil {
			return nil, fieldError(loc+"unitKind", err.Error(), in.UnitKind)
		}
		gross, total, err := ItemTotals(in.Quantity, in.UnitPrice, in.Discount)
		if err != nil {
			return nil, fieldError(loc+"discount", err.Error(), in.Discount)
		}
		qk := fmt.Sprintf("%d/%s", prod.ID, line)
		if _, ok := quotes[qk]; !ok {
			if quotes[qk], err = price.ProductQuotes(ctx, tx, prod.ID, table, sold, line); err != nil {
				return nil, err
			}
		}
		listPrice := quotes[qk][price.Key(in.UnitKind, in.PackagingID)].Price
		listGross := gross
		if listPrice != nil {
			if listGross, err = listPrice.Times(in.Quantity); err != nil {
				return nil, err
			}
		}
		p.listBase = p.listBase.Add(max(listGross, gross))
		p.items = append(p.items, db.CreateSaleItemParams{
			Position: int16(i + 1), ProductID: prod.ID, Line: line, UnitKind: in.UnitKind, PackagingID: in.PackagingID,
			UnitLabel: label, Quantity: in.Quantity, StockQuantity: stockQty, UnitPrice: in.UnitPrice,
			Gross: gross, Discount: in.Discount, Total: total, ListPrice: listPrice,
		})
		p.subtotal = p.subtotal.Add(gross)
		p.discount = p.discount.Add(in.Discount)
		p.total = p.total.Add(total)
	}

	// Desconto: no máximo o do papel de quem está vendendo. Conta o desconto
	// dado e o preço digitado abaixo da tabela (por item; preço acima da
	// tabela não compensa o desconto de outro item).
	if reduction := p.listBase.Sub(p.total); reduction.IsPositive() {
		limit, err := maxDiscount(ctx, tx)
		if err != nil {
			return nil, err
		}
		ok, err := DiscountAllowed(p.listBase, reduction, limit)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fieldError("body.items", fmt.Sprintf("discount above your limit of %s", limit.Format()), reduction)
		}
	}

	// Frete por km: só na entrega. Abaixo da regra conta como desconto (limite
	// do papel); acima vale (pedágio, entrega difícil).
	if fr := f.Freight; fr != nil {
		if f.DeliveryMode != "delivery" {
			return nil, fieldError("body.freight", "freight only on delivery", nil)
		}
		if fr.Km.IsNegative() {
			return nil, fieldError("body.freight.km", "must not be negative", fr.Km)
		}
		s, err := tx.GetDeliverySettings(ctx)
		if err != nil {
			return nil, err
		}
		if s.PricePerKm == nil {
			return nil, fieldError("body.freight", "freight per km is not configured", nil)
		}
		suggested, _, _, _, err := delivery.Fee(s, fr.Km, p.total)
		if err != nil {
			return nil, err
		}
		amount := suggested
		if fr.Amount != nil {
			if fr.Amount.IsNegative() {
				return nil, fieldError("body.freight.amount", "must not be negative", *fr.Amount)
			}
			amount = *fr.Amount
		}
		if reduction := suggested.Sub(amount); reduction.IsPositive() {
			limit, err := maxDiscount(ctx, tx)
			if err != nil {
				return nil, err
			}
			ok, err := DiscountAllowed(suggested, reduction, limit)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, fieldError("body.freight.amount", fmt.Sprintf("freight discount above your limit of %s", limit.Format()), amount)
			}
		}
		if fr.FromUnitID != nil {
			u, err := tx.GetUnit(ctx, *fr.FromUnitID)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && !u.Active) {
				return nil, fieldError("body.freight.fromUnitId", "box not found", *fr.FromUnitID)
			}
			if err != nil {
				return nil, err
			}
			p.freightFrom = fr.FromUnitID
		}
		km, rt := fr.Km, s.RoundTrip
		p.freight, p.freightKm, p.freightPrice, p.freightSuggested, p.freightRoundTrip = amount, &km, s.PricePerKm, &suggested, &rt
		p.total = p.total.Add(amount)
	}

	// Condição de pagamento: a escolhida, senão a do cliente, senão à vista.
	p.term = f.PaymentTermID
	var current *int64
	if cur != nil {
		current = cur.PaymentTermID
	}
	if err := paymentterm.Check(ctx, tx, p.term, current, "body.paymentTermId"); err != nil {
		return nil, err
	}
	if p.term == nil {
		p.term = custTerm
	}
	days := []int{0}
	if p.term != nil {
		t, err := tx.GetPaymentTerm(ctx, *p.term)
		if err != nil {
			return nil, err
		}
		days = make([]int, len(t.Days))
		for i, d := range t.Days {
			days[i] = int(d)
		}
	}

	// Parcelas: as informadas (somando o total) ou as da condição.
	if p.total.IsZero() {
		if len(f.Installments) > 0 {
			return nil, fieldError("body.installments", "a sale with zero total has no installments", nil)
		}
		return p, nil
	}
	if len(f.Installments) > 0 {
		var sum money.Money
		for i, in := range f.Installments {
			due, _ := time.Parse(time.DateOnly, in.DueDate)
			if i > 0 && due.Before(p.installmentsDue(i-1)) {
				return nil, fieldError(fmt.Sprintf("body.installments[%d].dueDate", i), "installments must be in date order", in.DueDate)
			}
			sum = sum.Add(in.Amount)
			p.installments = append(p.installments, db.CreateSaleInstallmentParams{
				Number: int16(i + 1), DueDate: due, Amount: in.Amount, Method: in.Method,
			})
		}
		if sum != p.total {
			return nil, fieldError("body.installments", fmt.Sprintf("installments add up to %s but the sale total is %s", sum, p.total), sum)
		}
		return p, nil
	}
	sched, err := paymentterm.Schedule(p.total, sold, days)
	if err != nil {
		return nil, err
	}
	method := f.PaymentMethod
	if method == "" {
		method = "credit"
		if len(days) == 1 && days[0] == 0 {
			method = "cash"
		}
	}
	for _, s := range sched {
		due, _ := time.Parse(time.DateOnly, s.DueDate)
		p.installments = append(p.installments, db.CreateSaleInstallmentParams{
			Number: int16(s.Number), DueDate: due, Amount: s.Amount, Method: method,
		})
	}
	return p, nil
}

func (p *prepared) installmentsDue(i int) time.Time { return p.installments[i].DueDate }

// invoiceAllows: venda com nota na SEFAZ (na fila ou autorizada) não muda nem
// cancela: cancele a nota antes. Rascunho sem número sai junto (cancel);
// nota rejeitada já tomou um número, que precisa ser inutilizado.
func invoiceAllows(ctx context.Context, tx postgres.Tx, saleID int64, cancel bool) error {
	inv, err := tx.GetActiveInvoiceBySale(ctx, saleID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case inv.Status == "processing" || inv.Status == "authorized":
		return huma.Error409Conflict("the sale has an invoice at SEFAZ; cancel the invoice first")
	case cancel && inv.Number != nil:
		return huma.Error409Conflict(fmt.Sprintf("the sale's rejected invoice took number %d; inutilize it first", *inv.Number))
	case cancel:
		return tx.DeleteDraftInvoice(ctx, inv.ID)
	}
	return nil
}

// noReceipts: venda com recebimento não muda nem cancela (estorne antes).
func noReceipts(ctx context.Context, tx postgres.Tx, saleID int64, what string) error {
	n, err := tx.CountSaleActiveReceipts(ctx, saleID)
	if err != nil {
		return err
	}
	if n > 0 {
		return huma.Error409Conflict(fmt.Sprintf("the sale already has receipts; reverse them before it can be %s", what))
	}
	return nil
}

// checkCredit: venda a prazo para cliente com parcela vencida é bloqueada
// (resposta 4.9 do box), e o que o cliente já deve + a parte a prazo desta
// venda não pode passar do limite dele. Quem tem credit.override libera (e
// fica gravado).
func checkCredit(ctx context.Context, tx postgres.Tx, p *prepared, customerID *int64, saleID *int64, sold time.Time) error {
	if customerID == nil {
		return nil
	}
	// A prazo: o que vence depois do dia da venda, ou vai em boleto, cheque ou fiado.
	var onCredit money.Money
	for _, in := range p.installments {
		if in.DueDate.After(sold) || in.Method == "credit" || in.Method == "boleto" || in.Method == "check" {
			onCredit = onCredit.Add(in.Amount)
		}
	}
	if !onCredit.IsPositive() {
		return nil
	}
	c, err := receivable.Credit(ctx, tx, *customerID, saleID)
	if err != nil {
		return err
	}
	overdue := c.Overdue.IsPositive()
	overLimit := c.CreditLimit != nil && c.OpenBalance.Add(onCredit) > *c.CreditLimit
	if !overdue && !overLimit {
		return nil
	}
	if s, ok := auth.FromContext(ctx); ok && s.Can(auth.CreditOverride) {
		p.creditOverrideBy = &s.UserID
		return nil
	}
	if overdue {
		return fieldError("body.customerId", fmt.Sprintf("the customer has overdue installments (%s): sell for cash or ask a manager", c.Overdue), c.Overdue)
	}
	return fieldError("body.customerId", fmt.Sprintf("over the customer's credit limit: available %s, this sale on credit %s", *c.Available, onCredit), onCredit)
}

// maxDiscount: o desconto máximo do papel de quem está logado (nil = sem limite).
func maxDiscount(ctx context.Context, tx postgres.Tx) (*money.Percent, error) {
	s, ok := auth.FromContext(ctx)
	if !ok {
		return nil, nil
	}
	r, err := tx.GetRoleMaxDiscount(ctx, s.RoleID)
	if err != nil {
		return nil, err
	}
	if r.Key != nil && *r.Key == "admin" {
		return nil, nil
	}
	return r.MaxDiscountPercent, nil
}

// ---------------------------------------------------------------------------
// Auxiliares
// ---------------------------------------------------------------------------

func load(ctx context.Context, tx postgres.Tx, id int64) (SaleDetail, error) {
	r, err := tx.GetSale(ctx, id)
	if err != nil {
		return SaleDetail{}, err
	}
	out := SaleDetail{
		ID: r.ID, Number: r.Number, UnitID: r.UnitID, UnitName: r.UnitName,
		Customer: customerRef(r.CustomerID, r.CustomerTradeName, r.CustomerLegalName, r.CustomerDocument),
		Channel:  r.Channel, SalespersonID: r.SalespersonID, Salesperson: r.SalespersonName, Status: r.Status,
		DeliveryMode: r.DeliveryMode, DeliveryDate: dateStr(r.DeliveryDate), Subtotal: r.Subtotal, Discount: r.Discount,
		Total: r.Total, Notes: r.Notes, CancelReason: r.CancelReason, CreatedBy: r.CreatedByName, SoldAt: r.SoldAt,
		DeliveredAt: r.DeliveredAt, CancelledAt: r.CancelledAt, Actions: Allowed(r.Status),
		Editable: r.Status == StatusConfirmed, Version: r.Version, UpdatedAt: r.UpdatedAt,
		Items: []SaleItem{}, Installments: []SaleInstallment{},
	}
	if r.PaymentTermID != nil && r.PaymentTermName != nil {
		out.PaymentTerm = &SalePaymentTerm{ID: *r.PaymentTermID, Name: *r.PaymentTermName}
	}
	items, err := tx.ListSaleItems(ctx, id)
	if err != nil {
		return SaleDetail{}, err
	}
	for _, it := range items {
		out.Items = append(out.Items, SaleItem{
			ID: it.ID, ProductID: it.ProductID, Line: it.Line, Lots: []SaleItemLot{}, ProductName: productName(it.ProductName, it.ProductVariety, it.ProductGrade),
			UnitKind: it.UnitKind, PackagingID: it.PackagingID, UnitLabel: it.UnitLabel, Quantity: it.Quantity,
			StockQuantity: it.StockQuantity, UnitPrice: it.UnitPrice, ListPrice: it.ListPrice, Gross: it.Gross, Discount: it.Discount, Total: it.Total,
		})
	}
	// De que lotes saiu (depois de separada ou entregue) e o que faltou.
	lots, err := tx.ListSaleLots(ctx, id)
	if err != nil {
		return SaleDetail{}, err
	}
	for i := range out.Items {
		it := &out.Items[i]
		var got quantity.Quantity
		for _, l := range lots {
			if l.SaleItemID == it.ID {
				it.Lots = append(it.Lots, SaleItemLot{
					LotID: l.LotID, Code: stock.Code(l.LotID), Quantity: l.Quantity, ReceivedOn: l.ReceivedOn.Format(time.DateOnly),
					Weekday: stock.Weekday(l.ReceivedOn), Location: l.LocationName,
				})
				got = got.Add(l.Quantity)
			}
		}
		if (r.Status == StatusSeparated || r.Status == StatusDelivered) && it.StockQuantity != nil && *it.StockQuantity > got {
			m := it.StockQuantity.Sub(got)
			it.Missing = &m
		}
	}
	inst, err := tx.ListSaleInstallments(ctx, id)
	if err != nil {
		return SaleDetail{}, err
	}
	if r.FreightKm != nil || r.Freight.IsPositive() {
		out.Freight = &SaleFreight{Amount: r.Freight, Km: r.FreightKm, PricePerKm: r.FreightPricePerKm, Suggested: r.FreightSuggested, FromUnitID: r.FreightFromUnitID}
		if r.FreightFromUnitID != nil {
			if u, err := tx.GetUnit(ctx, *r.FreightFromUnitID); err == nil {
				out.Freight.FromUnit = &u.Name
			}
		}
		if r.FreightRoundTrip != nil {
			out.Freight.RoundTrip = *r.FreightRoundTrip
		}
	}
	// O pedido recebido que deu origem à venda (caixa de entrada).
	if inboxID, err := tx.InboxOrderForSale(ctx, &id); err == nil {
		out.InboxOrderID = &inboxID
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return SaleDetail{}, err
	}
	for _, in := range inst {
		out.Installments = append(out.Installments, SaleInstallment{
			ID: in.ID, Number: in.Number, DueDate: in.DueDate.Format(time.DateOnly), Amount: in.Amount, Method: in.Method,
			PaidAmount: in.PaidAmount, PaidAt: in.PaidAt,
		})
	}
	return out, nil
}

// productName: "Banana prata (2ª)".
func productName(name string, variety, grade *string) string {
	if variety != nil && *variety != "" {
		name += " " + *variety
	}
	if grade != nil && *grade != "" {
		name += " (" + *grade + ")"
	}
	return name
}

func customerRef(id *int64, trade, legal, document *string) *SaleCustomer {
	if id == nil {
		return nil
	}
	name := ""
	if legal != nil {
		name = *legal
	}
	if trade != nil && *trade != "" {
		name = *trade
	}
	return &SaleCustomer{ID: *id, Name: name, Document: document}
}

func dateStr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.DateOnly)
	return &s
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

var rio = func() *time.Location {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.FixedZone("BRT", -3*3600)
	}
	return loc
}()

// dateOf: o dia (no Rio) de um instante.
func dateOf(t time.Time) time.Time {
	n := t.In(rio)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// today: o dia de hoje no Rio.
func today() time.Time { return dateOf(time.Now()) }

func mapError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return huma.Error404NotFound("sale not found")
	}
	return err
}
