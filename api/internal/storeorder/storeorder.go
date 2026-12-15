// Package storeorder é o mapa de pedido por lojas: a rede de supermercados
// pede, numa grade, quanto de cada produto vai para cada loja.
//
//   - Lojas do cliente (customer_stores): o código da loja na rede, o nome e,
//     se a loja tem CNPJ próprio, o cadastro dela (a venda e a nota saem no
//     nome dela; senão no do cliente do mapa).
//   - Produto como o cliente chama (customer_products): código e descrição dele
//     → nosso produto, e o fator (unidades dele por unidade nossa de estoque:
//     a caixa de 20 kg = 20). O preço do mapa é por unidade dele.
//   - Importar: lê a planilha que o cliente manda (POST /store-orders/import),
//     reconhece lojas e produtos já conhecidos e sugere os outros. A pessoa
//     confere e grava o mapa (rascunho); o que ela ligou fica aprendido.
//   - Confirmar: uma venda por loja, todas ou nenhuma (mesmas regras do POST
//     /sales: preço, desconto, crédito, parcelas). Cada venda segue a vida dela
//     (separação, entrega, nota). O mapa guarda as vendas.
package storeorder

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/fixed"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
	"github.com/RicoGama/ceasa-fruit/api/internal/sale"
	"github.com/RicoGama/ceasa-fruit/api/internal/sheet"
	"github.com/RicoGama/ceasa-fruit/api/internal/unit"
)

// Situações do mapa.
const (
	StatusDraft     = "draft"
	StatusConfirmed = "confirmed"
	StatusCancelled = "cancelled"
)

const maxFileBytes = 60 << 20 // as planilhas "formatadas até a linha 1 milhão" passam de 30 MB

// ---------------------------------------------------------------------------
// Tipos
// ---------------------------------------------------------------------------

// Store: uma loja do cliente.
type Store struct {
	ID                int64   `json:"id"`
	Code              string  `json:"code" doc:"The store number in the chain"`
	Name              string  `json:"name"`
	BillingCustomerID *int64  `json:"billingCustomerId" doc:"The store's own customer record (branch with its own CNPJ): sales and invoices go in its name"`
	BillingName       *string `json:"billingName"`
	Address           *string `json:"address"`
	Notes             *string `json:"notes"`
	Active            bool    `json:"active"`
	Version           int32   `json:"version"`
}

// CustomerProduct: o produto como o cliente chama.
type CustomerProduct struct {
	ID                  int64             `json:"id"`
	CustomerCode        string            `json:"customerCode"`
	CustomerDescription *string           `json:"customerDescription"`
	ProductID           int64             `json:"productId"`
	ProductName         string            `json:"productName"`
	StockUnit           string            `json:"stockUnit"`
	Factor              quantity.Quantity `json:"factor" doc:"Customer units (kg, unit) per one stock unit of ours (the 20 kg box = 20)"`
}

// Preview: o que a planilha trouxe, com o que o sistema já reconhece.
type Preview struct {
	SourceFile string         `json:"sourceFile"`
	Stores     []PreviewStore `json:"stores"`
	Lines      []PreviewLine  `json:"lines"`
	Warnings   []string       `json:"warnings"`
}

// PreviewStore: uma coluna de loja.
type PreviewStore struct {
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	StoreID *int64  `json:"storeId" doc:"Known store (by code or name); null = new"`
	Known   *string `json:"knownName,omitempty" doc:"Name in our records"`
}

// PreviewLine: uma linha de produto.
type PreviewLine struct {
	Row          int                 `json:"row"`
	CustomerCode string              `json:"customerCode"`
	Description  string              `json:"description"`
	Pack         string              `json:"pack"`
	Factor       quantity.Quantity   `json:"factor"`
	UnitPrice    money.Money         `json:"unitPrice" doc:"Per customer unit"`
	ProductID    *int64              `json:"productId" doc:"Our product (known code or a suggestion)"`
	ProductName  *string             `json:"productName"`
	StockUnit    *string             `json:"stockUnit" doc:"Our product's stock unit"`
	Known        bool                `json:"known" doc:"true = linked before (customer code); false = suggestion or nothing: check"`
	Quantities   []quantity.Quantity `json:"quantities" doc:"Aligned with stores"`
}

// StoreRef: uma coluna do mapa (loja conhecida, ou nova: cria).
type StoreRef struct {
	StoreID *int64 `json:"storeId,omitempty" minimum:"1"`
	Code    string `json:"code,omitempty" maxLength:"30"`
	Name    string `json:"name,omitempty" maxLength:"100"`
}

// LineInput: uma linha do mapa.
type LineInput struct {
	ProductID           int64               `json:"productId" minimum:"1"`
	CustomerCode        *string             `json:"customerCode,omitempty" maxLength:"60"`
	CustomerDescription *string             `json:"customerDescription,omitempty" maxLength:"200"`
	Factor              quantity.Quantity   `json:"factor"`
	UnitPrice           money.Money         `json:"unitPrice"`
	Quantities          []quantity.Quantity `json:"quantities" maxItems:"200" doc:"Aligned with stores; 0 = none"`
}

// MapFields: o mapa inteiro (criar ou substituir o rascunho).
type MapFields struct {
	UnitID       int64       `json:"unitId,omitempty" minimum:"0" doc:"The box that serves; empty = the user's box or the main one"`
	DeliveryDate string      `json:"deliveryDate" format:"date"`
	Notes        *string     `json:"notes,omitempty" maxLength:"500"`
	Stores       []StoreRef  `json:"stores" minItems:"1" maxItems:"200"`
	Lines        []LineInput `json:"lines" minItems:"1" maxItems:"500"`
	Learn        *bool       `json:"learn,omitempty" doc:"Remember the stores and product codes for the next map (default true)"`
}

// StoreOrder: o mapa.
type StoreOrder struct {
	ID           int64       `json:"id"`
	CustomerID   int64       `json:"customerId"`
	CustomerName string      `json:"customerName"`
	UnitID       int64       `json:"unitId"`
	UnitName     string      `json:"unitName"`
	Status       string      `json:"status" enum:"draft,confirmed,cancelled"`
	DeliveryDate string      `json:"deliveryDate" format:"date"`
	Notes        *string     `json:"notes"`
	SourceFile   *string     `json:"sourceFile"`
	InboxOrderID *int64      `json:"inboxOrderId"`
	CreatedBy    *string     `json:"createdBy"`
	CreatedAt    time.Time   `json:"createdAt"`
	ConfirmedBy  *string     `json:"confirmedBy"`
	ConfirmedAt  *time.Time  `json:"confirmedAt"`
	CancelReason *string     `json:"cancelReason"`
	Stores       []MapStore  `json:"stores"`
	Lines        []MapLine   `json:"lines"`
	Total        money.Money `json:"total"`
	Version      int32       `json:"version"`
}

// MapStore: uma coluna do mapa, com o total e a venda (depois de confirmado).
type MapStore struct {
	ID          int64       `json:"id"`
	Code        string      `json:"code"`
	Name        string      `json:"name"`
	BillingName *string     `json:"billingName" doc:"Invoice in the store's own record"`
	Address     *string     `json:"address"`
	Total       money.Money `json:"total"`
	SaleID      *int64      `json:"saleId"`
	SaleNumber  *int64      `json:"saleNumber"`
	SaleStatus  *string     `json:"saleStatus"`
}

// MapLine: uma linha do mapa.
type MapLine struct {
	ID                  int64               `json:"id"`
	ProductID           int64               `json:"productId"`
	ProductName         string              `json:"productName"`
	StockUnit           string              `json:"stockUnit"`
	CustomerCode        *string             `json:"customerCode"`
	CustomerDescription *string             `json:"customerDescription"`
	Factor              quantity.Quantity   `json:"factor"`
	UnitPrice           money.Money         `json:"unitPrice"`
	Quantities          []quantity.Quantity `json:"quantities" doc:"Aligned with stores (customer units)"`
	TotalQuantity       quantity.Quantity   `json:"totalQuantity" doc:"Customer units"`
	StockQuantity       quantity.Quantity   `json:"stockQuantity" doc:"In our stock units (total ÷ factor)"`
	Total               money.Money         `json:"total"`
	NotMultiple         []int               `json:"notMultiple" doc:"Store indexes whose quantity does not close the package"`
	Available           *quantity.Quantity  `json:"available" doc:"Available in the box now (stock units), for drafts"`
}

// ---------------------------------------------------------------------------
// Entradas e saídas
// ---------------------------------------------------------------------------

type mapaCustomerInput struct {
	ID int64 `path:"id"`
}

type mapaStoresOutput struct {
	Body struct {
		Items []Store `json:"items"`
	}
}

// StoreBody: os dados de uma loja.
type StoreBody struct {
	Code              string  `json:"code" minLength:"1" maxLength:"30"`
	Name              string  `json:"name" minLength:"1" maxLength:"100"`
	BillingCustomerID *int64  `json:"billingCustomerId,omitempty" minimum:"1"`
	Address           *string `json:"address,omitempty" maxLength:"300"`
	Notes             *string `json:"notes,omitempty" maxLength:"500"`
}

type mapaCreateStoreInput struct {
	ID   int64 `path:"id"`
	Body StoreBody
}

type mapaUpdateStoreInput struct {
	ID      int64 `path:"id"`
	StoreID int64 `path:"storeId"`
	Body    struct {
		StoreBody
		Active  bool  `json:"active"`
		Version int32 `json:"version" minimum:"1"`
	}
}

type mapaProductsOutput struct {
	Body struct {
		Items []CustomerProduct `json:"items"`
	}
}

type mapaProductInput struct {
	ID   int64 `path:"id"`
	Body struct {
		CustomerCode        string            `json:"customerCode" minLength:"1" maxLength:"60"`
		CustomerDescription *string           `json:"customerDescription,omitempty" maxLength:"200"`
		ProductID           int64             `json:"productId" minimum:"1"`
		Factor              quantity.Quantity `json:"factor"`
	}
}

type mapaDeleteProductInput struct {
	ID        int64 `path:"id"`
	ProductID int64 `path:"productLinkId"`
}

type mapaImportInput struct {
	RawBody huma.MultipartFormFiles[struct {
		CustomerID   string        `form:"customerId" required:"true"`
		File         huma.FormFile `form:"file" required:"false" doc:"The map spreadsheet (.xlsx/.xlsm)"`
		InboxOrderID string        `form:"inboxOrderId" required:"false" doc:"Or: an attachment of an order received"`
		AttachmentID string        `form:"attachmentId" required:"false"`
	}]
}

type mapaPreviewOutput struct{ Body Preview }

type mapaCreateInput struct {
	Body struct {
		MapFields
		CustomerID   int64   `json:"customerId" minimum:"1"`
		SourceFile   *string `json:"sourceFile,omitempty" maxLength:"200"`
		InboxOrderID *int64  `json:"inboxOrderId,omitempty" minimum:"1"`
	}
}

type mapaUpdateInput struct {
	ID   int64 `path:"id"`
	Body struct {
		MapFields
		Version int32 `json:"version" minimum:"1"`
	}
}

type mapaIdInput struct {
	ID int64 `path:"id"`
}

type mapaOrderOutput struct{ Body StoreOrder }

type mapaListInput struct {
	Status     string `query:"status" enum:"draft,confirmed,cancelled"`
	CustomerID int64  `query:"customerId" minimum:"0"`
	Limit      int32  `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

// StoreOrderSummary: um mapa na lista.
type StoreOrderSummary struct {
	ID           int64       `json:"id"`
	CustomerID   int64       `json:"customerId"`
	CustomerName string      `json:"customerName"`
	UnitName     string      `json:"unitName"`
	Status       string      `json:"status" enum:"draft,confirmed,cancelled"`
	DeliveryDate string      `json:"deliveryDate" format:"date"`
	SourceFile   *string     `json:"sourceFile"`
	Lines        int32       `json:"lines"`
	Stores       int32       `json:"stores"`
	Total        money.Money `json:"total"`
	CreatedAt    time.Time   `json:"createdAt"`
}

type mapaListOutput struct {
	Body struct {
		Items []StoreOrderSummary `json:"items"`
	}
}

type mapaConfirmInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Channel       string `json:"channel,omitempty" enum:"phone,whatsapp,email,salesperson,website" doc:"Channel of the generated sales; empty = e-mail if it came from the orders inbox, else phone"`
		PaymentTermID *int64 `json:"paymentTermId,omitempty" minimum:"1" doc:"Empty = each customer's default"`
		Version       int32  `json:"version" minimum:"1"`
	}
}

type mapaCancelInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Reason  string `json:"reason" minLength:"1" maxLength:"300"`
		Version int32  `json:"version" minimum:"1"`
	}
}

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

type handler struct{ db postgres.DB }

// Register: lojas e códigos do cliente = customers.view/edit (também quem
// vende, ao gravar o mapa, ensina); mapas = sales.view/edit.
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	tags := []string{"Store orders"}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-customer-stores", Method: http.MethodGet, Path: "/customers/{id}/stores",
		Summary: "The customer's stores (delivery points)", Tags: tags,
	}, auth.CustomersView), h.listStores)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-customer-store", Method: http.MethodPost, Path: "/customers/{id}/stores",
		Summary: "Add a store", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.CustomersEdit), h.createStore)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-customer-store", Method: http.MethodPut, Path: "/customers/{id}/stores/{storeId}",
		Summary: "Change a store (or deactivate it)", Tags: tags,
	}, auth.CustomersEdit), h.updateStore)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-customer-products", Method: http.MethodGet, Path: "/customers/{id}/product-codes",
		Summary: "The customer's codes for our products", Tags: tags,
	}, auth.CustomersView), h.listProducts)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "save-customer-product", Method: http.MethodPost, Path: "/customers/{id}/product-codes",
		Summary: "Link a customer code to our product (creates or replaces)", Tags: tags,
	}, auth.CustomersEdit), h.saveProduct)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "delete-customer-product", Method: http.MethodDelete, Path: "/customers/{id}/product-codes/{productLinkId}",
		Summary: "Forget a customer code", Tags: tags, DefaultStatus: http.StatusNoContent,
	}, auth.CustomersEdit), h.deleteProduct)

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "import-store-order", Method: http.MethodPost, Path: "/store-orders/import",
		Summary:     "Read a map spreadsheet (nothing is saved)",
		Description: "Multipart: customerId and the file, or customerId + inboxOrderId + attachmentId. Returns the stores and lines found, with what is already known.",
		Tags:        tags, MaxBodyBytes: maxFileBytes + (1 << 20),
	}, auth.SalesEdit), h.importMap)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-store-orders", Method: http.MethodGet, Path: "/store-orders",
		Summary: "Store order maps, newest delivery first", Tags: tags,
	}, auth.SalesView), h.list)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-store-order", Method: http.MethodGet, Path: "/store-orders/{id}",
		Summary: "A map: stores × products, totals, warnings and the sales", Tags: tags,
	}, auth.SalesView), h.get)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-store-order", Method: http.MethodPost, Path: "/store-orders",
		Summary: "Save a map (draft)", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.SalesEdit), h.create)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-store-order", Method: http.MethodPut, Path: "/store-orders/{id}",
		Summary: "Replace a draft map", Tags: tags,
	}, auth.SalesEdit), h.update)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "confirm-store-order", Method: http.MethodPost, Path: "/store-orders/{id}/confirm",
		Summary:     "Confirm: one sale per store",
		Description: "All sales or none, with the same rules as POST /sales (price, discount, credit, installments).",
		Tags:        tags,
	}, auth.SalesEdit), h.confirm)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "cancel-store-order", Method: http.MethodPost, Path: "/store-orders/{id}/cancel",
		Summary: "Cancel a draft map", Tags: tags,
	}, auth.SalesEdit), h.cancel)
}

// ---------------------------------------------------------------------------
// Lojas e códigos
// ---------------------------------------------------------------------------

func (h *handler) listStores(ctx context.Context, in *mapaCustomerInput) (*mapaStoresOutput, error) {
	out := &mapaStoresOutput{}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := customerExists(ctx, tx, in.ID); err != nil {
			return err
		}
		rows, err := tx.ListCustomerStores(ctx, db.ListCustomerStoresParams{CustomerID: in.ID, IncludeInactive: true})
		if err != nil {
			return err
		}
		out.Body.Items = make([]Store, 0, len(rows))
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, Store{ID: r.ID, Code: r.Code, Name: r.Name, BillingCustomerID: r.BillingCustomerID,
				BillingName: nameOf(r.BillingTradeName, r.BillingLegalName), Address: r.Address, Notes: r.Notes, Active: r.Active, Version: r.Version})
		}
		return nil
	})
	if err != nil {
		return nil, mapError(err)
	}
	return out, nil
}

func (h *handler) createStore(ctx context.Context, in *mapaCreateStoreInput) (*mapaStoresOutput, error) {
	b := in.Body
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := customerExists(ctx, tx, in.ID); err != nil {
			return err
		}
		if err := checkBilling(ctx, tx, in.ID, b.BillingCustomerID); err != nil {
			return err
		}
		_, err := tx.CreateCustomerStore(ctx, db.CreateCustomerStoreParams{
			CustomerID: in.ID, Code: strings.TrimSpace(b.Code), Name: strings.TrimSpace(b.Name),
			BillingCustomerID: b.BillingCustomerID, Address: trimPtr(b.Address), Notes: trimPtr(b.Notes),
		})
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return h.listStores(ctx, &mapaCustomerInput{ID: in.ID})
}

func (h *handler) updateStore(ctx context.Context, in *mapaUpdateStoreInput) (*mapaStoresOutput, error) {
	b := in.Body
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := checkBilling(ctx, tx, in.ID, b.BillingCustomerID); err != nil {
			return err
		}
		n, err := tx.UpdateCustomerStore(ctx, db.UpdateCustomerStoreParams{
			ID: in.StoreID, CustomerID: in.ID, Code: strings.TrimSpace(b.Code), Name: strings.TrimSpace(b.Name),
			BillingCustomerID: b.BillingCustomerID, Address: trimPtr(b.Address), Notes: trimPtr(b.Notes),
			Active: b.Active, Version: b.Version,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			if _, err := tx.GetCustomerStore(ctx, db.GetCustomerStoreParams{ID: in.StoreID, CustomerID: in.ID}); err != nil {
				return err
			}
			return postgres.StaleError()
		}
		return nil
	})
	if err != nil {
		return nil, mapError(err)
	}
	return h.listStores(ctx, &mapaCustomerInput{ID: in.ID})
}

// checkBilling: o cadastro próprio da loja é de outro cliente (não o mesmo).
func checkBilling(ctx context.Context, tx postgres.Tx, customerID int64, billing *int64) error {
	if billing == nil {
		return nil
	}
	if *billing == customerID {
		return fieldError("body.billingCustomerId", "leave empty to invoice the customer itself", *billing)
	}
	if err := customerExists(ctx, tx, *billing); err != nil {
		return fieldError("body.billingCustomerId", "customer not found", *billing)
	}
	return nil
}

func (h *handler) listProducts(ctx context.Context, in *mapaCustomerInput) (*mapaProductsOutput, error) {
	out := &mapaProductsOutput{}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := customerExists(ctx, tx, in.ID); err != nil {
			return err
		}
		rows, err := tx.ListCustomerProducts(ctx, in.ID)
		if err != nil {
			return err
		}
		out.Body.Items = make([]CustomerProduct, 0, len(rows))
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, CustomerProduct{ID: r.ID, CustomerCode: r.CustomerCode, CustomerDescription: r.CustomerDescription,
				ProductID: r.ProductID, ProductName: productName(r.ProductName, r.ProductVariety, r.ProductGrade), StockUnit: r.StockUnit, Factor: r.Factor})
		}
		return nil
	})
	if err != nil {
		return nil, mapError(err)
	}
	return out, nil
}

func (h *handler) saveProduct(ctx context.Context, in *mapaProductInput) (*mapaProductsOutput, error) {
	b := in.Body
	if !b.Factor.IsPositive() {
		return nil, fieldError("body.factor", "must be above zero", b.Factor)
	}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := customerExists(ctx, tx, in.ID); err != nil {
			return err
		}
		if err := productExists(ctx, tx, b.ProductID, "body.productId"); err != nil {
			return err
		}
		_, err := tx.UpsertCustomerProduct(ctx, db.UpsertCustomerProductParams{
			CustomerID: in.ID, CustomerCode: strings.TrimSpace(b.CustomerCode), CustomerDescription: trimPtr(b.CustomerDescription),
			ProductID: b.ProductID, Factor: b.Factor,
		})
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return h.listProducts(ctx, &mapaCustomerInput{ID: in.ID})
}

func (h *handler) deleteProduct(ctx context.Context, in *mapaDeleteProductInput) (*struct{}, error) {
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.DeleteCustomerProduct(ctx, db.DeleteCustomerProductParams{ID: in.ProductID, CustomerID: in.ID})
		if err == nil && n == 0 {
			return pgx.ErrNoRows
		}
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return nil, nil
}

// ---------------------------------------------------------------------------
// Importar a planilha
// ---------------------------------------------------------------------------

func (h *handler) importMap(ctx context.Context, in *mapaImportInput) (*mapaPreviewOutput, error) {
	form := in.RawBody.Data()
	// O Huma só preenche os campos de texto obrigatórios do multipart.
	get := func(k, cur string) string {
		if f := in.RawBody.Form; cur == "" && f != nil && len(f.Value[k]) > 0 {
			return f.Value[k][0]
		}
		return cur
	}
	customerID, ok := parseID(form.CustomerID)
	if !ok {
		return nil, fieldError("body.customerId", "customer not found", form.CustomerID)
	}
	var data []byte
	var name string
	if form.File.File != nil {
		b, err := io.ReadAll(io.LimitReader(form.File, maxFileBytes+1))
		if err != nil {
			return nil, huma.Error400BadRequest("could not read the file")
		}
		if len(b) > maxFileBytes {
			return nil, fieldError("body.file", "file too large", form.File.Filename)
		}
		data, name = b, form.File.Filename
	} else {
		inboxID, ok1 := parseID(get("inboxOrderId", form.InboxOrderID))
		attID, ok2 := parseID(get("attachmentId", form.AttachmentID))
		if !ok1 || !ok2 {
			return nil, fieldError("body.file", "send the spreadsheet", nil)
		}
		err := h.db.InTx(ctx, func(tx postgres.Tx) error {
			a, err := tx.GetInboxAttachment(ctx, db.GetInboxAttachmentParams{ID: attID, OrderID: inboxID})
			if err != nil {
				return err
			}
			data, name = a.Data, a.Filename
			return nil
		})
		if err != nil {
			return nil, mapError(err)
		}
	}
	rows, err := sheet.ReadXLSX(bytes.NewReader(data), int64(len(data)), sheet.Options{})
	if errors.Is(err, sheet.ErrNotXLSX) {
		return nil, fieldError("body.file", "not an xlsx spreadsheet (save it as .xlsx)", name)
	}
	if err != nil {
		return nil, fieldError("body.file", "could not read the spreadsheet: "+err.Error(), name)
	}
	parsed, err := ParseMap(rows)
	if errors.Is(err, ErrLayout) {
		return nil, fieldError("body.file", "map header not found (a row with COD, the price column and the stores)", name)
	}
	if err != nil {
		return nil, fieldError("body.file", err.Error(), name)
	}

	out := Preview{SourceFile: name, Warnings: parsed.Warnings, Stores: []PreviewStore{}, Lines: []PreviewLine{}}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	err = h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := customerExists(ctx, tx, customerID); err != nil {
			return err
		}
		stores, err := tx.ListCustomerStores(ctx, db.ListCustomerStoresParams{CustomerID: customerID, IncludeInactive: true})
		if err != nil {
			return err
		}
		for _, ps := range parsed.Stores {
			p := PreviewStore{Code: ps.Code, Name: ps.Name}
			for _, s := range stores {
				if strings.EqualFold(s.Code, ps.Code) || strings.EqualFold(fold(s.Name), fold(ps.Name)) {
					id, n := s.ID, s.Name
					p.StoreID, p.Known = &id, &n
					break
				}
			}
			out.Stores = append(out.Stores, p)
		}
		known, err := tx.ListCustomerProducts(ctx, customerID)
		if err != nil {
			return err
		}
		byCode := map[string]db.ListCustomerProductsRow{}
		for _, k := range known {
			byCode[strings.ToLower(k.CustomerCode)] = k
		}
		products, err := tx.ListProductsForMatch(ctx)
		if err != nil {
			return err
		}
		for _, ln := range parsed.Lines {
			pl := PreviewLine{Row: ln.Row, CustomerCode: ln.Code, Description: ln.Description, Pack: ln.Pack, Factor: ln.Factor,
				UnitPrice: ln.Price, Quantities: ln.Quantities}
			if k, ok := byCode[strings.ToLower(ln.Code)]; ok && ln.Code != "" {
				id, n, u := k.ProductID, productName(k.ProductName, k.ProductVariety, k.ProductGrade), k.StockUnit
				pl.ProductID, pl.ProductName, pl.StockUnit, pl.Known, pl.Factor = &id, &n, &u, true, k.Factor
			} else if best := suggest(ln.Description, products); best != nil {
				id, n, u := best.ID, productName(best.Name, best.Variety, best.Grade), best.StockUnit
				pl.ProductID, pl.ProductName, pl.StockUnit = &id, &n, &u
				pl.Factor = startFactor(best.StockUnit, ln.Factor)
			}
			out.Lines = append(out.Lines, pl)
		}
		return nil
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &mapaPreviewOutput{Body: out}, nil
}

// ---------------------------------------------------------------------------
// Mapas
// ---------------------------------------------------------------------------

func (h *handler) list(ctx context.Context, in *mapaListInput) (*mapaListOutput, error) {
	out := &mapaListOutput{}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		var status *string
		if in.Status != "" {
			status = &in.Status
		}
		var cust *int64
		if in.CustomerID > 0 {
			cust = &in.CustomerID
		}
		rows, err := tx.ListStoreOrders(ctx, db.ListStoreOrdersParams{Status: status, CustomerID: cust, MaxRows: in.Limit})
		if err != nil {
			return err
		}
		out.Body.Items = make([]StoreOrderSummary, 0, len(rows))
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, StoreOrderSummary{
				ID: r.ID, CustomerID: r.CustomerID, CustomerName: r.CustomerName, UnitName: r.UnitName, Status: r.Status,
				DeliveryDate: r.DeliveryDate.Format(time.DateOnly), SourceFile: r.SourceFile, Lines: r.Lines, Stores: r.Stores,
				Total: r.Total, CreatedAt: r.CreatedAt,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) get(ctx context.Context, in *mapaIdInput) (*mapaOrderOutput, error) {
	var out StoreOrder
	err := h.db.InTx(ctx, func(tx postgres.Tx) (err error) {
		out, err = Load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &mapaOrderOutput{Body: out}, nil
}

func (h *handler) create(ctx context.Context, in *mapaCreateInput) (*mapaOrderOutput, error) {
	b := in.Body
	var out StoreOrder
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := customerExists(ctx, tx, b.CustomerID); err != nil {
			return fieldError("body.customerId", "customer not found", b.CustomerID)
		}
		unitID, date, err := checkFields(ctx, tx, &b.MapFields)
		if err != nil {
			return err
		}
		if b.InboxOrderID != nil {
			if _, err := tx.GetInboxOrder(ctx, *b.InboxOrderID); err != nil {
				return fieldError("body.inboxOrderId", "inbox order not found", *b.InboxOrderID)
			}
		}
		id, err := tx.CreateStoreOrder(ctx, db.CreateStoreOrderParams{
			CustomerID: b.CustomerID, UnitID: unitID, DeliveryDate: date, Notes: trimPtr(b.Notes),
			SourceFile: trimPtr(b.SourceFile), InboxOrderID: b.InboxOrderID, CreatedBy: actor(ctx),
		})
		if err != nil {
			return err
		}
		if err := saveContent(ctx, tx, id, b.CustomerID, &b.MapFields); err != nil {
			return err
		}
		out, err = Load(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &mapaOrderOutput{Body: out}, nil
}

func (h *handler) update(ctx context.Context, in *mapaUpdateInput) (*mapaOrderOutput, error) {
	b := in.Body
	var out StoreOrder
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		o, err := tx.LockStoreOrder(ctx, in.ID)
		if err != nil {
			return err
		}
		if o.Version != b.Version {
			return postgres.StaleError()
		}
		if o.Status != StatusDraft {
			return huma.Error409Conflict("the map is no longer a draft")
		}
		if b.UnitID == 0 {
			b.UnitID = o.UnitID
		}
		unitID, date, err := checkFields(ctx, tx, &b.MapFields)
		if err != nil {
			return err
		}
		if _, err := tx.UpdateStoreOrder(ctx, db.UpdateStoreOrderParams{ID: in.ID, Version: b.Version, UnitID: unitID, DeliveryDate: date, Notes: trimPtr(b.Notes)}); err != nil {
			return err
		}
		if err := tx.DeleteStoreOrderLines(ctx, in.ID); err != nil {
			return err
		}
		if err := saveContent(ctx, tx, in.ID, o.CustomerID, &b.MapFields); err != nil {
			return err
		}
		out, err = Load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &mapaOrderOutput{Body: out}, nil
}

func checkFields(ctx context.Context, tx postgres.Tx, f *MapFields) (int64, time.Time, error) {
	unitID, err := unit.Resolve(ctx, tx, &f.UnitID)
	if errors.Is(err, unit.ErrUnknown) {
		return 0, time.Time{}, unit.FieldError("body.unitId", f.UnitID)
	}
	if err != nil {
		return 0, time.Time{}, err
	}
	date, err := time.Parse(time.DateOnly, f.DeliveryDate)
	if err != nil {
		return 0, time.Time{}, fieldError("body.deliveryDate", "invalid date", f.DeliveryDate)
	}
	for i, ln := range f.Lines {
		if len(ln.Quantities) != len(f.Stores) {
			return 0, time.Time{}, fieldError(fmt.Sprintf("body.lines[%d].quantities", i), "one quantity per store", len(ln.Quantities))
		}
		if !ln.Factor.IsPositive() {
			return 0, time.Time{}, fieldError(fmt.Sprintf("body.lines[%d].factor", i), "must be above zero", ln.Factor)
		}
		if ln.UnitPrice.IsNegative() {
			return 0, time.Time{}, fieldError(fmt.Sprintf("body.lines[%d].unitPrice", i), "must not be negative", ln.UnitPrice)
		}
		for j, q := range ln.Quantities {
			if q.IsNegative() {
				return 0, time.Time{}, fieldError(fmt.Sprintf("body.lines[%d].quantities[%d]", i, j), "must not be negative", q)
			}
		}
	}
	return unitID, date, nil
}

// saveContent grava lojas (criando as novas), linhas e células; com learn,
// guarda o código do cliente de cada produto.
func saveContent(ctx context.Context, tx postgres.Tx, orderID, customerID int64, f *MapFields) error {
	learn := f.Learn == nil || *f.Learn
	existing, err := tx.ListCustomerStores(ctx, db.ListCustomerStoresParams{CustomerID: customerID, IncludeInactive: true})
	if err != nil {
		return err
	}
	storeIDs := make([]int64, len(f.Stores))
	seen := map[int64]bool{}
	for i, s := range f.Stores {
		loc := fmt.Sprintf("body.stores[%d]", i)
		switch {
		case s.StoreID != nil:
			found := false
			for _, e := range existing {
				if e.ID == *s.StoreID {
					found = true
				}
			}
			if !found {
				return fieldError(loc+".storeId", "store not found", *s.StoreID)
			}
			storeIDs[i] = *s.StoreID
		default:
			code, name := strings.TrimSpace(s.Code), strings.TrimSpace(s.Name)
			if code == "" && name == "" {
				return fieldError(loc, "choose the store or give its code and name", nil)
			}
			if code == "" {
				code = name
			}
			if name == "" {
				name = code
			}
			// Já existe com este código (a tela não ligou): usa.
			var id int64
			for _, e := range existing {
				if strings.EqualFold(e.Code, code) {
					id = e.ID
				}
			}
			if id == 0 {
				id, err = tx.CreateCustomerStore(ctx, db.CreateCustomerStoreParams{CustomerID: customerID, Code: code, Name: name})
				if err != nil {
					return err
				}
				existing = append(existing, db.ListCustomerStoresRow{ID: id, Code: code, Name: name})
			}
			storeIDs[i] = id
		}
		if seen[storeIDs[i]] {
			return fieldError(loc, "store repeated in the map", storeIDs[i])
		}
		seen[storeIDs[i]] = true
	}
	for i, ln := range f.Lines {
		if err := productExists(ctx, tx, ln.ProductID, fmt.Sprintf("body.lines[%d].productId", i)); err != nil {
			return err
		}
		lineID, err := tx.CreateStoreOrderLine(ctx, db.CreateStoreOrderLineParams{
			StoreOrderID: orderID, Position: int32(i + 1), ProductID: ln.ProductID, CustomerCode: trimPtr(ln.CustomerCode),
			CustomerDescription: trimPtr(ln.CustomerDescription), Factor: ln.Factor, UnitPrice: ln.UnitPrice,
		})
		if err != nil {
			return err
		}
		for j, q := range ln.Quantities {
			if !q.IsPositive() {
				continue
			}
			if err := tx.CreateStoreOrderCell(ctx, db.CreateStoreOrderCellParams{LineID: lineID, StoreID: storeIDs[j], Quantity: q}); err != nil {
				return err
			}
		}
		if learn && ln.CustomerCode != nil && strings.TrimSpace(*ln.CustomerCode) != "" {
			if _, err := tx.UpsertCustomerProduct(ctx, db.UpsertCustomerProductParams{
				CustomerID: customerID, CustomerCode: strings.TrimSpace(*ln.CustomerCode),
				CustomerDescription: trimPtr(ln.CustomerDescription), ProductID: ln.ProductID, Factor: ln.Factor,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (h *handler) confirm(ctx context.Context, in *mapaConfirmInput) (*mapaOrderOutput, error) {
	var out StoreOrder
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		o, err := tx.LockStoreOrder(ctx, in.ID)
		if err != nil {
			return err
		}
		if o.Version != in.Body.Version {
			return postgres.StaleError()
		}
		if o.Status != StatusDraft {
			return huma.Error409Conflict("the map is no longer a draft")
		}
		m, err := Load(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		channel := in.Body.Channel
		if channel == "" {
			channel = "phone"
			if o.InboxOrderID != nil {
				if io, err := tx.GetInboxOrder(ctx, *o.InboxOrderID); err == nil && io.Source == "email" {
					channel = "email"
				}
			}
		}
		date := o.DeliveryDate.Format(time.DateOnly)
		stores, err := loadStores(ctx, tx, o.ID) // na mesma ordem das colunas de m
		if err != nil {
			return err
		}
		for si, st := range stores {
			var items []sale.SaleItemInput
			for _, ln := range m.Lines {
				q := ln.Quantities[si]
				if !q.IsPositive() {
					continue
				}
				// A venda é na nossa unidade de estoque: quantidade ÷ fator, preço × fator.
				stockQty, err := divide(q, ln.Factor)
				if err != nil {
					return err
				}
				price, err := ln.UnitPrice.Times(ln.Factor)
				if err != nil {
					return err
				}
				items = append(items, sale.SaleItemInput{ProductID: ln.ProductID, UnitKind: "stock", Quantity: stockQty, UnitPrice: price})
			}
			if len(items) == 0 {
				continue
			}
			customer := o.CustomerID
			if st.billingID != nil {
				customer = *st.billingID
			}
			note := fmt.Sprintf("Mapa nº %d · loja %s %s", o.ID, st.Code, st.Name)
			unitID := o.UnitID
			id, err := sale.Create(ctx, tx, sale.SaleFields{
				UnitID: unitID, CustomerID: &customer, Channel: channel, DeliveryMode: "delivery", DeliveryDate: date,
				PaymentTermID: in.Body.PaymentTermID, Items: items, Notes: &note,
			})
			if err != nil {
				return storeError(st, err)
			}
			if err := tx.SetSaleStoreOrder(ctx, db.SetSaleStoreOrderParams{ID: id, StoreOrderID: &o.ID, CustomerStoreID: &st.ID}); err != nil {
				return err
			}
		}
		if err := tx.ConfirmStoreOrder(ctx, db.ConfirmStoreOrderParams{ID: o.ID, ConfirmedBy: actor(ctx)}); err != nil {
			return err
		}
		// O pedido recebido (caixa de entrada) que virou este mapa.
		if o.InboxOrderID != nil {
			io, err := tx.LockInboxOrder(ctx, *o.InboxOrderID)
			if err != nil {
				return err
			}
			if io.Status == "new" || io.Status == "in_progress" {
				if err := tx.SetInboxStoreOrder(ctx, db.SetInboxStoreOrderParams{ID: io.ID, StoreOrderID: &o.ID, CustomerID: &o.CustomerID, UserID: actor(ctx)}); err != nil {
					return err
				}
				note := fmt.Sprintf("Virou o mapa nº %d (%d lojas)", o.ID, len(m.Stores))
				if err := tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: io.ID, Kind: "converted", Note: &note, UserID: actor(ctx)}); err != nil {
					return err
				}
			}
		}
		out, err = Load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &mapaOrderOutput{Body: out}, nil
}

// storeError: o erro da venda de uma loja, dizendo qual loja.
func storeError(st mapStore, err error) error {
	err = sale.MapError(err)
	var se huma.StatusError
	if errors.As(err, &se) {
		msg := err.Error()
		var details []error
		if em, ok := err.(*huma.ErrorModel); ok {
			msg = em.Detail
			for _, d := range em.Errors {
				details = append(details, &huma.ErrorDetail{Location: d.Location, Message: d.Message, Value: d.Value})
				if msg == "validation failed" {
					msg = d.Message
				}
			}
		}
		return huma.NewError(se.GetStatus(), fmt.Sprintf("store %s %s: %s", st.Code, st.Name, msg), details...)
	}
	return err
}

func (h *handler) cancel(ctx context.Context, in *mapaCancelInput) (*mapaOrderOutput, error) {
	reason := strings.TrimSpace(in.Body.Reason)
	if reason == "" {
		return nil, fieldError("body.reason", "say why", "")
	}
	var out StoreOrder
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		o, err := tx.LockStoreOrder(ctx, in.ID)
		if err != nil {
			return err
		}
		if o.Version != in.Body.Version {
			return postgres.StaleError()
		}
		if o.Status != StatusDraft {
			return huma.Error409Conflict("only a draft map is cancelled; a confirmed map: cancel each sale")
		}
		if _, err := tx.CancelStoreOrder(ctx, db.CancelStoreOrderParams{ID: in.ID, Version: in.Body.Version, Reason: &reason}); err != nil {
			return err
		}
		out, err = Load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &mapaOrderOutput{Body: out}, nil
}

// mapStore: a loja com o cadastro de faturamento (interno).
type mapStore struct {
	MapStore
	billingID *int64
}

// Load monta o mapa: lojas, linhas (alinhadas às lojas), totais e avisos.
func Load(ctx context.Context, tx postgres.Tx, id int64) (StoreOrder, error) {
	r, err := tx.GetStoreOrder(ctx, id)
	if err != nil {
		return StoreOrder{}, err
	}
	out := StoreOrder{
		ID: r.ID, CustomerID: r.CustomerID, CustomerName: r.CustomerName, UnitID: r.UnitID, UnitName: r.UnitName, Status: r.Status,
		DeliveryDate: r.DeliveryDate.Format(time.DateOnly), Notes: r.Notes, SourceFile: r.SourceFile, InboxOrderID: r.InboxOrderID,
		CreatedBy: r.CreatedByName, CreatedAt: r.CreatedAt, ConfirmedBy: r.ConfirmedByName, ConfirmedAt: r.ConfirmedAt,
		CancelReason: r.CancelReason, Version: r.Version, Stores: []MapStore{}, Lines: []MapLine{},
	}
	stores, err := loadStores(ctx, tx, id)
	if err != nil {
		return out, err
	}
	idx := map[int64]int{}
	for i, s := range stores {
		idx[s.ID] = i
		out.Stores = append(out.Stores, s.MapStore)
	}
	cells, err := tx.ListStoreOrderCells(ctx, id)
	if err != nil {
		return out, err
	}
	byLine := map[int64][]db.StoreOrderCell{}
	for _, c := range cells {
		byLine[c.LineID] = append(byLine[c.LineID], c)
	}
	lines, err := tx.ListStoreOrderLines(ctx, id)
	if err != nil {
		return out, err
	}
	for _, l := range lines {
		ml := MapLine{
			ID: l.ID, ProductID: l.ProductID, ProductName: productName(l.ProductName, l.ProductVariety, l.ProductGrade), StockUnit: l.StockUnit,
			CustomerCode: l.CustomerCode, CustomerDescription: l.CustomerDescription, Factor: l.Factor, UnitPrice: l.UnitPrice,
			Quantities: make([]quantity.Quantity, len(stores)), NotMultiple: []int{},
		}
		for _, c := range byLine[l.ID] {
			i, ok := idx[c.StoreID]
			if !ok {
				continue
			}
			ml.Quantities[i] = c.Quantity
			ml.TotalQuantity = ml.TotalQuantity.Add(c.Quantity)
			v, err := l.UnitPrice.Times(c.Quantity)
			if err != nil {
				return out, err
			}
			ml.Total = ml.Total.Add(v)
			out.Stores[i].Total = out.Stores[i].Total.Add(v)
			if c.Quantity.Thousandths()%l.Factor.Thousandths() != 0 {
				ml.NotMultiple = append(ml.NotMultiple, i)
			}
		}
		if ml.StockQuantity, err = divide(ml.TotalQuantity, l.Factor); err != nil {
			return out, err
		}
		if r.Status == StatusDraft {
			a, err := tx.ProductAvailability(ctx, db.ProductAvailabilityParams{ProductID: l.ProductID, Line: "conventional", UnitID: &r.UnitID})
			if err != nil {
				return out, err
			}
			av := a.Balance.Sub(a.Reserved)
			ml.Available = &av
		}
		out.Total = out.Total.Add(ml.Total)
		out.Lines = append(out.Lines, ml)
	}
	// As vendas geradas (depois de confirmado).
	sales, err := tx.ListStoreOrderSales(ctx, &id)
	if err != nil {
		return out, err
	}
	for _, s := range sales {
		if s.CustomerStoreID == nil {
			continue
		}
		if i, ok := idx[*s.CustomerStoreID]; ok && (out.Stores[i].SaleStatus == nil || *out.Stores[i].SaleStatus == "cancelled") {
			sid, num, st := s.ID, s.Number, s.Status
			out.Stores[i].SaleID, out.Stores[i].SaleNumber, out.Stores[i].SaleStatus = &sid, &num, &st
		}
	}
	return out, nil
}

func loadStores(ctx context.Context, tx postgres.Tx, orderID int64) ([]mapStore, error) {
	rows, err := tx.ListStoreOrderStores(ctx, orderID)
	if err != nil {
		return nil, err
	}
	out := make([]mapStore, 0, len(rows))
	for _, r := range rows {
		out = append(out, mapStore{MapStore: MapStore{ID: r.ID, Code: r.Code, Name: r.Name, BillingName: nameOf(r.BillingTradeName, r.BillingLegalName), Address: r.Address}, billingID: r.BillingCustomerID})
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Auxiliares
// ---------------------------------------------------------------------------

// divide: quantidade ÷ fator, com 3 casas.
func divide(q, factor quantity.Quantity) (quantity.Quantity, error) {
	v, err := fixed.MulDiv(q.Thousandths(), int64(quantity.One), factor.Thousandths())
	return quantity.FromThousandths(v), err
}

func customerExists(ctx context.Context, tx postgres.Tx, id int64) error {
	_, err := tx.InboxCustomerName(ctx, id)
	return err
}

func productExists(ctx context.Context, tx postgres.Tx, id int64, loc string) error {
	p, err := tx.GetProductForMap(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return fieldError(loc, "product not found", id)
	}
	if err != nil {
		return err
	}
	if !p.Active {
		return fieldError(loc, "product is inactive", id)
	}
	return nil
}

func parseID(s string) (int64, bool) {
	var n int64
	_, err := fmt.Sscan(strings.TrimSpace(s), &n)
	return n, err == nil && n > 0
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

// nameOf: o nome fantasia, senão a razão social (nil sem cadastro).
func nameOf(trade, legal *string) *string {
	if trade != nil && *trade != "" {
		return trade
	}
	return legal
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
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
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && strings.Contains(pg.ConstraintName, "customer_stores_code") {
		return fieldError("body.code", "another store of this customer has this code", nil)
	}
	return err
}
