package portal

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// ---------------------------------------------------------------------------
// Produtos e preços do dia
// ---------------------------------------------------------------------------

// PortalProduct: um produto com o preço de hoje para o cliente.
type PortalProduct struct {
	ID        int64              `json:"id"`
	Name      string             `json:"name"`
	Category  string             `json:"category"`
	Available bool               `json:"available" doc:"Has stock not promised to other orders"`
	Prices    []PortalPriceOffer `json:"prices"`
	Select    *PortalSelect      `json:"select,omitempty" doc:"Faisão Select line (only eligible products)"`
}

// PortalSelect: a linha Faisão Select de um produto.
type PortalSelect struct {
	Available bool               `json:"available" doc:"Has Select boxes not promised to other orders"`
	Prices    []PortalPriceOffer `json:"prices"`
}

// PortalPriceOffer: uma forma de comprar (caixa, kg, embalagem) e o preço.
type PortalPriceOffer struct {
	UnitKind    string       `json:"unitKind" enum:"stock,kg,packaging"`
	PackagingID *int64       `json:"packagingId"`
	UnitLabel   string       `json:"unitLabel"`
	Price       *money.Money `json:"price" doc:"Empty = price to be confirmed (not published today)"`
}

type productsInput struct {
	Search string `query:"search" maxLength:"80"`
}

type productsOutput struct {
	Body struct {
		Date  string          `json:"date" format:"date" doc:"Day of the prices"`
		Items []PortalProduct `json:"items"`
	}
}

func (h *handler) products(ctx context.Context, in *productsInput) (*productsOutput, error) {
	s, _ := FromContext(ctx)
	var search *string
	if v := strings.TrimSpace(in.Search); v != "" {
		search = &v
	}
	today := price.Today()
	out := &productsOutput{}
	out.Body.Date = today.Format(time.DateOnly)
	out.Body.Items = []PortalProduct{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) (err error) {
		out.Body.Items, err = CatalogFor(ctx, tx, s.CustomerID, today, search)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CatalogFor: os produtos com o preço do dia para o cliente (a tabela dele
// aplicada). Usado pela área do cliente no box e pelo envio à VPS.
func CatalogFor(ctx context.Context, tx postgres.Tx, customerID int64, today time.Time, search *string) ([]PortalProduct, error) {
	out := []PortalProduct{}
	tableID, err := tx.GetPortalPriceTableID(ctx, customerID)
	if err != nil {
		return nil, err
	}
	items, err := price.Catalog(ctx, tx, tableID, today, search)
	for _, p := range items {
		pp := PortalProduct{ID: p.ID, Name: p.Name, Category: p.Category, Available: p.Available, Prices: []PortalPriceOffer{}}
		for _, f := range p.Forms {
			pp.Prices = append(pp.Prices, PortalPriceOffer{UnitKind: f.UnitKind, PackagingID: f.PackagingID, UnitLabel: f.UnitLabel, Price: f.Price})
		}
		if p.SelectEligible {
			pp.Select = &PortalSelect{Available: p.SelectAvailable, Prices: []PortalPriceOffer{}}
			for _, f := range p.SelectForms {
				pp.Select.Prices = append(pp.Select.Prices, PortalPriceOffer{UnitKind: f.UnitKind, PackagingID: f.PackagingID, UnitLabel: f.UnitLabel, Price: f.Price})
			}
		}
		out = append(out, pp)
	}
	return out, err
}

// ---------------------------------------------------------------------------
// Minhas compras
// ---------------------------------------------------------------------------

// PortalPurchase: uma compra na lista.
type PortalPurchase struct {
	ID           int64       `json:"id"`
	Number       int64       `json:"number"`
	Status       string      `json:"status" enum:"confirmed,separated,delivered,cancelled"`
	Channel      string      `json:"channel"`
	DeliveryMode string      `json:"deliveryMode" enum:"pickup,delivery"`
	DeliveryDate *string     `json:"deliveryDate" format:"date"`
	SoldAt       time.Time   `json:"soldAt"`
	Total        money.Money `json:"total"`
	ItemCount    int32       `json:"itemCount"`
	OpenAmount   money.Money `json:"openAmount" doc:"What is left to pay"`
	NextDue      *string     `json:"nextDue" format:"date" doc:"Next installment not paid"`
}

// PortalPurchaseDetail: a compra com itens e parcelas.
type PortalPurchaseDetail struct {
	PortalPurchase
	Subtotal     money.Money                 `json:"subtotal"`
	Discount     money.Money                 `json:"discount"`
	PaymentTerm  *string                     `json:"paymentTerm"`
	DeliveredAt  *time.Time                  `json:"deliveredAt"`
	Items        []PortalPurchaseItem        `json:"items"`
	Installments []PortalPurchaseInstallment `json:"installments"`
}

// PortalPurchaseItem: um item comprado.
type PortalPurchaseItem struct {
	ProductName string            `json:"productName"`
	UnitLabel   string            `json:"unitLabel"`
	Quantity    quantity.Quantity `json:"quantity"`
	UnitPrice   money.Money       `json:"unitPrice"`
	Discount    money.Money       `json:"discount"`
	Total       money.Money       `json:"total"`
}

// PortalPurchaseInstallment: uma parcela.
type PortalPurchaseInstallment struct {
	Number     int16       `json:"number"`
	DueDate    string      `json:"dueDate" format:"date"`
	Amount     money.Money `json:"amount"`
	Method     string      `json:"method"`
	PaidAmount money.Money `json:"paidAmount"`
	Remaining  money.Money `json:"remaining"`
	State      string      `json:"state" enum:"open,overdue,paid,cancelled"`
}

type purchasesInput struct {
	Status   string `query:"status" enum:"confirmed,separated,delivered,cancelled"`
	Page     int32  `query:"page" minimum:"1" default:"1"`
	PageSize int32  `query:"pageSize" minimum:"1" maximum:"100" default:"20"`
}

type purchasesOutput struct {
	Body struct {
		Items        []PortalPurchase `json:"items"`
		Total        int64            `json:"total"`
		OpenTotal    money.Money      `json:"openTotal" doc:"What is left to pay, all purchases"`
		OverdueTotal money.Money      `json:"overdueTotal"`
	}
}

type purchaseInput struct {
	ID int64 `path:"id"`
}

type purchaseOutput struct{ Body PortalPurchaseDetail }

func (h *handler) purchases(ctx context.Context, in *purchasesInput) (*purchasesOutput, error) {
	s, _ := FromContext(ctx)
	var status *string
	if in.Status != "" {
		status = &in.Status
	}
	out := &purchasesOutput{}
	out.Body.Items = []PortalPurchase{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListPortalPurchases(ctx, db.ListPortalPurchasesParams{
			CustomerID: &s.CustomerID, Status: status, LimitRows: in.PageSize, OffsetRows: (in.Page - 1) * in.PageSize,
		})
		if err != nil {
			return err
		}
		for _, r := range rows {
			p := PortalPurchase{
				ID: r.ID, Number: r.Number, Status: r.Status, Channel: r.Channel, DeliveryMode: r.DeliveryMode,
				DeliveryDate: date(r.DeliveryDate), SoldAt: r.SoldAt, Total: r.Total, ItemCount: r.ItemCount, OpenAmount: r.OpenAmount,
			}
			if r.NextDue.Year() > 1 {
				p.NextDue = date(&r.NextDue)
			}
			out.Body.Items = append(out.Body.Items, p)
		}
		if out.Body.Total, err = tx.CountPortalPurchases(ctx, db.CountPortalPurchasesParams{CustomerID: &s.CustomerID, Status: status}); err != nil {
			return err
		}
		t, err := tx.PortalOpenTotals(ctx, db.PortalOpenTotalsParams{CustomerID: &s.CustomerID, Today: price.Today()})
		out.Body.OpenTotal, out.Body.OverdueTotal = t.OpenTotal, t.OverdueTotal
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// purchase: só abre compra do próprio cliente (de outro, 404: nem confirma que existe).
func (h *handler) purchase(ctx context.Context, in *purchaseInput) (*purchaseOutput, error) {
	s, _ := FromContext(ctx)
	var out PortalPurchaseDetail
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) (err error) {
		out, err = LoadPurchase(ctx, tx, s.CustomerID, in.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return huma.Error404NotFound("purchase not found")
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &purchaseOutput{Body: out}, nil
}

// LoadPurchase: a compra do cliente com itens e parcelas (de outro cliente:
// pgx.ErrNoRows).
func LoadPurchase(ctx context.Context, tx postgres.Tx, customerID, saleID int64) (PortalPurchaseDetail, error) {
	var out PortalPurchaseDetail
	err := func() error {
		r, err := tx.GetPortalPurchase(ctx, db.GetPortalPurchaseParams{ID: saleID, CustomerID: &customerID})
		if err != nil {
			return err
		}
		out = PortalPurchaseDetail{
			PortalPurchase: PortalPurchase{
				ID: r.ID, Number: r.Number, Status: r.Status, Channel: r.Channel, DeliveryMode: r.DeliveryMode,
				DeliveryDate: date(r.DeliveryDate), SoldAt: r.SoldAt, Total: r.Total,
			},
			Subtotal: r.Subtotal, Discount: r.Discount, PaymentTerm: r.PaymentTermName, DeliveredAt: r.DeliveredAt,
			Items: []PortalPurchaseItem{}, Installments: []PortalPurchaseInstallment{},
		}
		items, err := tx.ListSaleItems(ctx, r.ID)
		if err != nil {
			return err
		}
		for _, it := range items {
			out.Items = append(out.Items, PortalPurchaseItem{
				ProductName: price.ProductName(it.ProductName, it.ProductVariety, it.ProductGrade), UnitLabel: it.UnitLabel, Quantity: it.Quantity, UnitPrice: it.UnitPrice, Discount: it.Discount, Total: it.Total,
			})
		}
		out.ItemCount = int32(len(items))
		inst, err := tx.ListSaleInstallments(ctx, r.ID)
		if err != nil {
			return err
		}
		today := price.Today()
		for _, i := range inst {
			pi := PortalPurchaseInstallment{
				Number: i.Number, DueDate: i.DueDate.Format(time.DateOnly), Amount: i.Amount, Method: i.Method,
				PaidAmount: i.PaidAmount, Remaining: i.Amount.Sub(i.PaidAmount), State: "open",
			}
			switch {
			case r.Status == "cancelled":
				pi.State, pi.Remaining = "cancelled", 0
			case i.PaidAt != nil:
				pi.State = "paid"
			case i.DueDate.Before(today):
				pi.State = "overdue"
			}
			out.OpenAmount = out.OpenAmount.Add(pi.Remaining)
			out.Installments = append(out.Installments, pi)
		}
		return nil
	}()
	return out, err
}

func date(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.DateOnly)
	return &s
}

func (h *handler) registerShop(portal huma.API) {
	tags := []string{"Customer portal"}
	huma.Register(portal, huma.Operation{
		OperationID: "portal-list-products", Method: http.MethodGet, Path: "/portal/products",
		Summary:     "Products with today's price for the customer",
		Description: "Own price of the customer's price table, else today's daily price with the table adjustment, else empty (to be confirmed).",
		Tags:        tags,
	}, h.products)
	huma.Register(portal, huma.Operation{
		OperationID: "portal-list-purchases", Method: http.MethodGet, Path: "/portal/purchases",
		Summary: "The customer's purchases, newest first", Tags: tags,
	}, h.purchases)
	huma.Register(portal, huma.Operation{
		OperationID: "portal-get-purchase", Method: http.MethodGet, Path: "/portal/purchases/{id}",
		Summary: "A purchase with items and installments", Tags: tags,
	}, h.purchase)
}
