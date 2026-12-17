// Package weborder é o pedido pelo site (área do cliente, parte 3).
//
// O cliente monta o pedido com o que quiser: item sem preço ("a confirmar")
// e item sem estoque também; quem decide é o box. O pedido não mexe no
// estoque nem no contas a receber. O box confirma lançando a venda já
// preenchida a partir do pedido (POST /sales com webOrderId), e a venda fica
// ligada a ele (Accept, chamado na mesma transação). Ou recusa, com o motivo.
// Em ambos os casos o cliente recebe e-mail.
package weborder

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
	"github.com/RicoGama/ceasa-fruit/api/internal/mail"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/portal"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// WebOrder: um pedido do site.
type WebOrder struct {
	ID              int64          `json:"id"`
	CustomerID      int64          `json:"customerId"`
	CustomerName    string         `json:"customerName"`
	AccountName     *string        `json:"accountName" doc:"Who of the customer sent it"`
	Status          string         `json:"status" enum:"pending,accepted,rejected,cancelled"`
	DeliveryMode    string         `json:"deliveryMode" enum:"pickup,delivery"`
	DesiredDate     string         `json:"desiredDate" format:"date"`
	Notes           *string        `json:"notes"`
	RejectReason    *string        `json:"rejectReason"`
	DecidedAt       *time.Time     `json:"decidedAt"`
	DecidedBy       *string        `json:"decidedBy"`
	SaleID          *int64         `json:"saleId"`
	SaleNumber      *int64         `json:"saleNumber"`
	ItemCount       int32          `json:"itemCount"`
	UnpricedCount   int32          `json:"unpricedCount" doc:"Items with the price to be confirmed"`
	EstimatedTotal  money.Money    `json:"estimatedTotal" doc:"Sum of the items with a price"`
	CashOnly        bool           `json:"cashOnly" doc:"The customer has overdue installments: the order is paid in cash (answer 5.7)"`
	CustomerOverdue *money.Money   `json:"customerOverdue,omitempty" doc:"Staff only: how much the customer has overdue"`
	Items           []WebOrderItem `json:"items,omitempty"`
	Store           *WebOrderStore `json:"store" doc:"The customer's store it is for (chains with several stores)"`
	CreatedAt       time.Time      `json:"createdAt"`
	Version         int32          `json:"version"`
}

// WebOrderStore: a loja do cliente para a qual vai o pedido.
type WebOrderStore struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// WebOrderItem: um item pedido.
type WebOrderItem struct {
	ProductID   int64             `json:"productId"`
	ProductName string            `json:"productName"`
	Line        string            `json:"line" enum:"conventional,select" doc:"Faisão Select: confirmed only from Select stock"`
	UnitKind    string            `json:"unitKind" enum:"stock,kg,packaging"`
	PackagingID *int64            `json:"packagingId"`
	UnitLabel   string            `json:"unitLabel"`
	Quantity    quantity.Quantity `json:"quantity"`
	QuotedPrice *money.Money      `json:"quotedPrice" doc:"Price the customer saw; empty = to be confirmed"`
}

// WebOrderItemInput: um item que o cliente pede.
type WebOrderItemInput struct {
	ProductID   int64             `json:"productId" minimum:"1"`
	Line        string            `json:"line,omitempty" enum:"conventional,select" doc:"Faisão Select (eligible products only). Empty = conventional"`
	UnitKind    string            `json:"unitKind" enum:"stock,kg,packaging"`
	PackagingID *int64            `json:"packagingId,omitempty" minimum:"1"`
	Quantity    quantity.Quantity `json:"quantity"`
}

type orderOutput struct{ Body WebOrder }

type webOrdersOutput struct {
	Body struct {
		Items   []WebOrder `json:"items"`
		Pending int64      `json:"pending" doc:"Orders waiting for the company (staff list only)"`
	}
}

type idInput struct {
	ID int64 `path:"id"`
}

// Options: dependências.
type Options struct {
	DB     postgres.DB
	Emails auth.EmailQueue
	AppURL string
	// PortalURL: a área do cliente no site (VPS), para os links dos e-mails
	// das cotações que vieram de lá. Vazio = só a do box.
	PortalURL string
}

type handler struct {
	db        postgres.DB
	emails    auth.EmailQueue
	appURL    string
	portalURL string
}

// Register: rotas do cliente (grupo do portal) e do box (grupo interno).
func Register(portalAPI, staff huma.API, opts Options) {
	h := &handler{db: opts.DB, emails: opts.Emails, appURL: opts.AppURL, portalURL: opts.PortalURL}
	tags := []string{"Web orders"}

	huma.Register(portalAPI, huma.Operation{
		OperationID: "portal-create-order", Method: http.MethodPost, Path: "/portal/orders",
		Summary:     "Customer sends an order",
		Description: "Items without a price today or without stock are accepted: the company decides when confirming.",
		Tags:        tags, DefaultStatus: http.StatusCreated,
	}, h.create)
	huma.Register(portalAPI, huma.Operation{
		OperationID: "portal-list-orders", Method: http.MethodGet, Path: "/portal/orders",
		Summary: "The customer's orders", Tags: tags,
	}, h.portalList)
	huma.Register(portalAPI, huma.Operation{
		OperationID: "portal-get-order", Method: http.MethodGet, Path: "/portal/orders/{id}",
		Summary: "One of the customer's orders", Tags: tags,
	}, h.portalGet)
	huma.Register(portalAPI, huma.Operation{
		OperationID: "portal-cancel-order", Method: http.MethodPost, Path: "/portal/orders/{id}/cancel",
		Summary: "Customer cancels an order not confirmed yet", Tags: tags,
	}, h.cancel)

	huma.Register(staff, auth.Protect(staff, huma.Operation{
		OperationID: "list-web-orders", Method: http.MethodGet, Path: "/web-orders",
		Summary: "Orders sent by customers on the portal (pending first)", Tags: tags,
	}, auth.SalesView), h.staffList)
	huma.Register(staff, auth.Protect(staff, huma.Operation{
		OperationID: "get-web-order", Method: http.MethodGet, Path: "/web-orders/{id}",
		Summary: "A web order with items", Tags: tags,
	}, auth.SalesView), h.staffGet)
	huma.Register(staff, auth.Protect(staff, huma.Operation{
		OperationID: "reject-web-order", Method: http.MethodPost, Path: "/web-orders/{id}/reject",
		Summary:     "Refuse a web order",
		Description: "To confirm, create the sale with webOrderId (POST /sales).",
		Tags:        tags,
	}, auth.SalesEdit), h.reject)
}

// ---------------------------------------------------------------------------
// Cliente
// ---------------------------------------------------------------------------

type createInput struct {
	Body struct {
		DeliveryMode string              `json:"deliveryMode" enum:"pickup,delivery"`
		DesiredDate  string              `json:"desiredDate,omitempty" format:"date" doc:"Empty = today"`
		Notes        *string             `json:"notes,omitempty" maxLength:"500"`
		StoreID      int64               `json:"storeId,omitempty" minimum:"0" doc:"Which of the customer's stores it is for (chains)"`
		Items        []WebOrderItemInput `json:"items" minItems:"1" maxItems:"100"`
	}
}

func (h *handler) create(ctx context.Context, in *createInput) (*orderOutput, error) {
	s, _ := portal.FromContext(ctx)
	b := in.Body
	today := price.Today()
	desired := today
	if b.DesiredDate != "" {
		d, err := time.Parse(time.DateOnly, b.DesiredDate)
		if err != nil {
			return nil, fieldError("body.desiredDate", "invalid date", b.DesiredDate)
		}
		if d.Before(today) {
			return nil, fieldError("body.desiredDate", "the date cannot be in the past", b.DesiredDate)
		}
		desired = d
	}
	var notes *string
	if b.Notes != nil && strings.TrimSpace(*b.Notes) != "" {
		n := strings.TrimSpace(*b.Notes)
		notes = &n
	}
	var out WebOrder
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		id, err := Create(ctx, tx, s.CustomerID, &s.AccountID, CreateFields{
			DeliveryMode: b.DeliveryMode, DesiredDate: desired, Notes: notes, StoreID: b.StoreID, Items: b.Items,
		})
		if err != nil {
			return err
		}
		out, err = load(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &orderOutput{Body: forCustomer(out)}, nil
}

func (h *handler) portalList(ctx context.Context, _ *struct{}) (*webOrdersOutput, error) {
	s, _ := portal.FromContext(ctx)
	return h.list(ctx, &s.CustomerID, nil, false)
}

func (h *handler) portalGet(ctx context.Context, in *idInput) (*orderOutput, error) {
	s, _ := portal.FromContext(ctx)
	var out WebOrder
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = load(ctx, tx, in.ID)
		if err == nil && out.CustomerID != s.CustomerID {
			return huma.Error404NotFound("order not found") // de outro cliente: nem confirma que existe
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &orderOutput{Body: forCustomer(out)}, nil
}

func (h *handler) cancel(ctx context.Context, in *idInput) (*orderOutput, error) {
	s, _ := portal.FromContext(ctx)
	var out WebOrder
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.CancelWebOrder(ctx, db.CancelWebOrderParams{ID: in.ID, CustomerID: s.CustomerID})
		if err != nil {
			return err
		}
		if n == 0 {
			o, err := tx.LockWebOrder(ctx, in.ID)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.CustomerID != s.CustomerID) {
				return huma.Error404NotFound("order not found")
			}
			if err != nil {
				return err
			}
			return huma.Error409Conflict("the order was already " + o.Status)
		}
		out, err = load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &orderOutput{Body: forCustomer(out)}, nil
}

// forCustomer: o cliente não vê quem do box decidiu.
func forCustomer(o WebOrder) WebOrder {
	o.DecidedBy, o.CustomerOverdue = nil, nil
	return o
}

// ---------------------------------------------------------------------------
// Box
// ---------------------------------------------------------------------------

type staffListInput struct {
	Status string `query:"status" enum:"pending,accepted,rejected,cancelled"`
}

func (h *handler) staffList(ctx context.Context, in *staffListInput) (*webOrdersOutput, error) {
	var status *string
	if in.Status != "" {
		status = &in.Status
	}
	return h.list(ctx, nil, status, true)
}

func (h *handler) list(ctx context.Context, customerID *int64, status *string, staff bool) (*webOrdersOutput, error) {
	out := &webOrdersOutput{}
	out.Body.Items = []WebOrder{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListWebOrders(ctx, db.ListWebOrdersParams{CustomerID: customerID, Status: status, LimitRows: 200, Today: price.Today()})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, WebOrder{
				ID: r.ID, CustomerID: r.CustomerID, CustomerName: r.CustomerName, AccountName: r.AccountName, Status: r.Status,
				DeliveryMode: r.DeliveryMode, DesiredDate: r.DesiredDate.Format(time.DateOnly), DecidedAt: r.DecidedAt,
				SaleID: r.SaleID, SaleNumber: r.SaleNumber, ItemCount: r.ItemCount, UnpricedCount: r.UnpricedCount,
				EstimatedTotal: r.EstimatedTotal, CreatedAt: r.CreatedAt, Store: storeRef(r.CustomerStoreID, r.StoreCode, r.StoreName),
			})
			setOverdue(&out.Body.Items[len(out.Body.Items)-1], r.CustomerOverdue, staff)
		}
		if staff {
			out.Body.Pending, err = tx.CountPendingWebOrders(ctx)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) staffGet(ctx context.Context, in *idInput) (*orderOutput, error) {
	var out WebOrder
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &orderOutput{Body: out}, nil
}

type rejectInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Reason string `json:"reason" minLength:"3" maxLength:"300" doc:"Shown to the customer"`
	}
}

func (h *handler) reject(ctx context.Context, in *rejectInput) (*orderOutput, error) {
	var out WebOrder
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		o, err := tx.LockWebOrder(ctx, in.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return huma.Error404NotFound("order not found")
		}
		if err != nil {
			return err
		}
		if o.Status != "pending" {
			return huma.Error409Conflict("the order was already " + o.Status)
		}
		reason := strings.TrimSpace(in.Body.Reason)
		if _, err := tx.RejectWebOrder(ctx, db.RejectWebOrderParams{ID: in.ID, Reason: &reason, DecidedBy: actor(ctx)}); err != nil {
			return err
		}
		if out, err = load(ctx, tx, in.ID); err != nil {
			return err
		}
		return notify(ctx, tx, h.emails, h.appURL, h.portalURL, out)
	})
	if err != nil {
		return nil, err
	}
	return &orderOutput{Body: out}, nil
}

// Accept liga a venda recém-criada ao pedido (chamado por POST /sales com
// webOrderId, na mesma transação): o pedido tem de estar aguardando e ser
// do mesmo cliente da venda. Avisa o cliente por e-mail.
func Accept(ctx context.Context, tx postgres.Tx, emails auth.EmailQueue, appURL, portalURL string, orderID int64, customerID *int64, saleID int64) error {
	o, err := tx.LockWebOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return fieldError("body.webOrderId", "web order not found", orderID)
	}
	if err != nil {
		return err
	}
	if o.Status != "pending" {
		return huma.Error409Conflict("the order was already " + o.Status)
	}
	if customerID == nil || *customerID != o.CustomerID {
		return fieldError("body.customerId", "the sale must be for the customer of the web order", customerID)
	}
	if err := tx.AcceptWebOrder(ctx, db.AcceptWebOrderParams{ID: orderID, SaleID: &saleID, DecidedBy: actor(ctx)}); err != nil {
		return err
	}
	out, err := load(ctx, tx, orderID)
	if err != nil {
		return err
	}
	return notify(ctx, tx, emails, appURL, portalURL, out)
}

// notify: e-mail para quem fez o pedido (se o envio de e-mail estiver ligado).
func notify(ctx context.Context, tx postgres.Tx, emails auth.EmailQueue, appURL, portalURL string, o WebOrder) error {
	if emails == nil {
		return nil
	}
	row, err := tx.GetWebOrder(ctx, db.GetWebOrderParams{ID: o.ID, Today: price.Today()})
	if err != nil || row.AccountEmail == nil {
		return err
	}
	company := "CEASA Fruit"
	if c, err := tx.GetCompany(ctx); err == nil {
		company = c.Name
		if c.TradeName != nil && *c.TradeName != "" {
			company = *c.TradeName
		}
	}
	var sale int64
	if o.SaleNumber != nil {
		sale = *o.SaleNumber
	}
	template := "portal_order_rejected"
	link := fmt.Sprintf("%s/portal/pedidos/%d", appURL, o.ID)
	if o.Status == "accepted" {
		template = "portal_order_accepted"
		link = fmt.Sprintf("%s/portal/compras/%d", appURL, *o.SaleID)
	}
	// Cotação que veio da área do cliente no site: o link é para lá.
	if row.PortalQuoteID != nil && portalURL != "" {
		link = portalURL + "/cotacoes/" + *row.PortalQuoteID
		if o.Status == "accepted" {
			link = fmt.Sprintf("%s/pedidos/%d", portalURL, *o.SaleID)
		}
	}
	msg, err := mail.Render(template, *row.AccountEmail, deref(row.AccountName), map[string]any{
		"Name": deref(row.AccountName), "Company": company, "Order": o.ID, "Sale": sale, "Reason": deref(o.RejectReason), "URL": link,
	})
	if err != nil {
		return err
	}
	return emails.EnqueueEmail(ctx, tx.Raw, msg)
}

// ---------------------------------------------------------------------------
// Auxiliares
// ---------------------------------------------------------------------------

func load(ctx context.Context, tx postgres.Tx, id int64) (WebOrder, error) {
	r, err := tx.GetWebOrder(ctx, db.GetWebOrderParams{ID: id, Today: price.Today()})
	if errors.Is(err, pgx.ErrNoRows) {
		return WebOrder{}, huma.Error404NotFound("order not found")
	}
	if err != nil {
		return WebOrder{}, err
	}
	o := WebOrder{
		ID: r.ID, CustomerID: r.CustomerID, CustomerName: r.CustomerName, AccountName: r.AccountName, Status: r.Status,
		DeliveryMode: r.DeliveryMode, DesiredDate: r.DesiredDate.Format(time.DateOnly), Notes: r.Notes, RejectReason: r.RejectReason,
		DecidedAt: r.DecidedAt, DecidedBy: r.DecidedByName, SaleID: r.SaleID, SaleNumber: r.SaleNumber, CreatedAt: r.CreatedAt,
		Version: r.Version, Items: []WebOrderItem{}, Store: storeRef(r.CustomerStoreID, r.StoreCode, r.StoreName),
	}
	setOverdue(&o, r.CustomerOverdue, true)
	items, err := tx.ListWebOrderItems(ctx, id)
	if err != nil {
		return o, err
	}
	for _, it := range items {
		o.Items = append(o.Items, WebOrderItem{
			ProductID: it.ProductID, Line: it.Line, ProductName: price.ProductName(it.ProductName, it.ProductVariety, it.ProductGrade),
			UnitKind: it.UnitKind, PackagingID: it.PackagingID, UnitLabel: it.UnitLabel, Quantity: it.Quantity, QuotedPrice: it.QuotedPrice,
		})
		if it.QuotedPrice == nil {
			o.UnpricedCount++
		} else {
			v, err := it.QuotedPrice.Times(it.Quantity)
			if err != nil {
				return o, err
			}
			o.EstimatedTotal = o.EstimatedTotal.Add(v)
		}
	}
	o.ItemCount = int32(len(items))
	return o, nil
}

// setOverdue: cliente com parcela vencida só compra pelo site à vista
// (resposta 5.7 do box). Só vale para o pedido em aberto; o valor vencido só o
// box vê.
func setOverdue(o *WebOrder, overdue money.Money, staff bool) {
	if o.Status != "pending" || !overdue.IsPositive() {
		return
	}
	o.CashOnly = true
	if staff {
		o.CustomerOverdue = &overdue
	}
}

func storeRef(id *int64, code, name *string) *WebOrderStore {
	if id == nil {
		return nil
	}
	return &WebOrderStore{ID: *id, Code: deref(code), Name: deref(name)}
}

func actor(ctx context.Context) *int64 {
	if s, ok := auth.FromContext(ctx); ok {
		return &s.UserID
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func fieldError(location, msg string, v any) error {
	return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: location, Message: msg, Value: v})
}

// CreateFields: o que o cliente manda numa cotação (pela área do cliente no
// box ou pela VPS).
type CreateFields struct {
	DeliveryMode string
	DesiredDate  time.Time
	Notes        *string
	StoreID      int64
	Items        []WebOrderItemInput
}

// Create grava o pedido do site do cliente: cada item precisa ser uma forma de
// comprar do catálogo dele, e o preço é o que ele vê hoje (a tabela dele).
func Create(ctx context.Context, tx postgres.Tx, customerID int64, accountID *int64, f CreateFields) (int64, error) {
	today := price.Today()
	tableID, err := tx.GetPortalPriceTableID(ctx, customerID)
	if err != nil {
		return 0, err
	}
	// O preço de cada item é o que o cliente vê agora (a tabela dele aplicada).
	catalog, err := price.Catalog(ctx, tx, tableID, today, nil)
	if err != nil {
		return 0, err
	}
	// Forma de comprar por linha: "select/12/stock".
	forms := map[string]price.CatalogForm{}
	for _, p := range catalog {
		for _, pf := range p.Forms {
			forms[fmt.Sprintf("%s/%d/%s", price.LineConventional, p.ID, price.Key(pf.UnitKind, pf.PackagingID))] = pf
		}
		for _, pf := range p.SelectForms {
			forms[fmt.Sprintf("%s/%d/%s", price.LineSelect, p.ID, price.Key(pf.UnitKind, pf.PackagingID))] = pf
		}
	}
	var storeID *int64
	if f.StoreID > 0 {
		st, err := tx.GetCustomerStore(ctx, db.GetCustomerStoreParams{ID: f.StoreID, CustomerID: customerID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !st.Active) {
			return 0, fieldError("body.storeId", "store not found", f.StoreID)
		}
		if err != nil {
			return 0, err
		}
		storeID = &st.ID
	}
	id, err := tx.CreateWebOrder(ctx, db.CreateWebOrderParams{
		CustomerID: customerID, AccountID: accountID, DeliveryMode: f.DeliveryMode, DesiredDate: f.DesiredDate, Notes: f.Notes,
		CustomerStoreID: storeID,
	})
	if err != nil {
		return 0, err
	}
	for i, it := range f.Items {
		loc := fmt.Sprintf("body.items[%d].", i)
		if !it.Quantity.IsPositive() {
			return 0, fieldError(loc+"quantity", "quantity must be positive", it.Quantity)
		}
		line := it.Line
		if line == "" {
			line = price.LineConventional
		}
		form, ok := forms[fmt.Sprintf("%s/%d/%s", line, it.ProductID, price.Key(it.UnitKind, it.PackagingID))]
		if !ok {
			if line == price.LineSelect {
				return 0, fieldError(loc+"line", "this product is not Faisão Select eligible", it.ProductID)
			}
			return 0, fieldError(loc+"productId", "product not available for orders", it.ProductID)
		}
		if err := tx.CreateWebOrderItem(ctx, db.CreateWebOrderItemParams{
			OrderID: id, Position: int16(i + 1), ProductID: it.ProductID, Line: line, UnitKind: it.UnitKind, PackagingID: it.PackagingID,
			UnitLabel: form.UnitLabel, Quantity: it.Quantity, QuotedPrice: form.Price,
		}); err != nil {
			return 0, err
		}
	}
	return id, nil
}
