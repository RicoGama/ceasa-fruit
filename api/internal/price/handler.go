package price

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// ---------------------------------------------------------------------------
// Tipos da API
// ---------------------------------------------------------------------------

// DailyPriceRow: uma linha da grade do preço do dia (produto × forma de vender).
type DailyPriceRow struct {
	ProductID   int64        `json:"productId"`
	ProductName string       `json:"productName" example:"Tomate Italiano (Extra AA)"`
	Category    string       `json:"category"`
	UnitKind    string       `json:"unitKind" enum:"stock,kg,packaging"`
	PackagingID *int64       `json:"packagingId"`
	UnitLabel   string       `json:"unitLabel" example:"caixa"`
	Price       *money.Money `json:"price" doc:"Price on the date (empty = not published yet)"`
	UpdatedAt   *time.Time   `json:"updatedAt"`
	UpdatedBy   *string      `json:"updatedBy"`
	LastPrice   *money.Money `json:"lastPrice" doc:"Last price before the date"`
	LastDate    *string      `json:"lastDate" format:"date"`
	// Faisão Select: só nos produtos elegíveis.
	SelectEligible  bool         `json:"selectEligible"`
	SelectPrice     *money.Money `json:"selectPrice" doc:"Faisão Select price on the date"`
	SelectLastPrice *money.Money `json:"selectLastPrice"`
	SelectLastDate  *string      `json:"selectLastDate" format:"date"`
}

// DailyPriceInput: um preço a gravar. Preço vazio apaga o preço do dia.
type DailyPriceInput struct {
	ProductID   int64        `json:"productId" minimum:"1"`
	UnitKind    string       `json:"unitKind" enum:"stock,kg,packaging"`
	PackagingID *int64       `json:"packagingId,omitempty" minimum:"1"`
	Line        string       `json:"line,omitempty" enum:"conventional,select" doc:"Empty = conventional"`
	Price       *money.Money `json:"price,omitempty" doc:"Empty = remove the price of this day"`
}

// PriceQuote: o preço sugerido de uma forma de vender, para um cliente.
type PriceQuote struct {
	UnitKind    string       `json:"unitKind" enum:"stock,kg,packaging"`
	PackagingID *int64       `json:"packagingId"`
	UnitLabel   string       `json:"unitLabel"`
	Price       *money.Money `json:"price" doc:"Price for this customer (empty = nobody published a price)"`
	DailyPrice  *money.Money `json:"dailyPrice"`
	DailyDate   *string      `json:"dailyDate" format:"date" doc:"Day of the daily price (may be an earlier day)"`
	Source      string       `json:"source" enum:"daily,table,table_daily,none"`
}

// PriceTableItem: preço próprio de um produto na tabela.
type PriceTableItem struct {
	ProductID   int64       `json:"productId"`
	ProductName string      `json:"productName"`
	UnitKind    string      `json:"unitKind" enum:"stock,kg,packaging"`
	PackagingID *int64      `json:"packagingId"`
	UnitLabel   string      `json:"unitLabel"`
	Price       money.Money `json:"price"`
}

// PriceTable: tabela de preço de clientes especiais.
type PriceTable struct {
	ID                int64            `json:"id"`
	Name              string           `json:"name"`
	AdjustmentPercent money.Percent    `json:"adjustmentPercent" doc:"% over the daily price: -5 = 5% below"`
	Notes             *string          `json:"notes"`
	Active            bool             `json:"active"`
	Items             []PriceTableItem `json:"items" doc:"Own prices, used instead of the daily price"`
	ItemCount         int32            `json:"itemCount"`
	Customers         int32            `json:"customers" doc:"Customers using this table"`
	Version           int32            `json:"version"`
	UpdatedAt         time.Time        `json:"updatedAt"`
}

// PriceTableItemInput: preço próprio como a tela manda.
type PriceTableItemInput struct {
	ProductID   int64       `json:"productId" minimum:"1"`
	UnitKind    string      `json:"unitKind" enum:"stock,kg,packaging"`
	PackagingID *int64      `json:"packagingId,omitempty" minimum:"1"`
	Price       money.Money `json:"price"`
}

// PriceTableFields: os dados editáveis da tabela.
type PriceTableFields struct {
	Name              string                `json:"name" minLength:"2" maxLength:"60"`
	AdjustmentPercent money.Percent         `json:"adjustmentPercent,omitempty" doc:"-100 to 100; empty = 0"`
	Notes             *string               `json:"notes,omitempty" maxLength:"300"`
	Active            *bool                 `json:"active,omitempty" doc:"Empty = active"`
	Items             []PriceTableItemInput `json:"items,omitempty" maxItems:"500"`
}

// Resolve limpa e confere os campos.
func (f *PriceTableFields) Resolve(huma.Context) []error {
	var errs []error
	f.Name = strings.TrimSpace(f.Name)
	if !f.AdjustmentPercent.Between(money.PercentFromInt(-100), money.PercentFromInt(100)) {
		errs = append(errs, &huma.ErrorDetail{Location: "body.adjustmentPercent", Message: "must be between -100 and 100", Value: f.AdjustmentPercent})
	}
	if f.Notes != nil {
		if n := strings.TrimSpace(*f.Notes); n == "" {
			f.Notes = nil
		} else {
			f.Notes = &n
		}
	}
	seen := map[string]bool{}
	for i, it := range f.Items {
		loc := fmt.Sprintf("body.items[%d].", i)
		if it.Price.IsNegative() {
			errs = append(errs, &huma.ErrorDetail{Location: loc + "price", Message: "price cannot be negative", Value: it.Price})
		}
		k := fmt.Sprintf("%d/%s", it.ProductID, Key(it.UnitKind, it.PackagingID))
		if seen[k] {
			errs = append(errs, &huma.ErrorDetail{Location: loc + "productId", Message: "this product and unit are already in the table", Value: it.ProductID})
		}
		seen[k] = true
	}
	return errs
}

type dailyInput struct {
	Date   string `query:"date" format:"date" doc:"Day (YYYY-MM-DD); empty = today"`
	Search string `query:"search" maxLength:"60"`
}

type dailyOutput struct {
	Body struct {
		Date string          `json:"date" format:"date"`
		Rows []DailyPriceRow `json:"rows"`
	}
}

type saveDailyInput struct {
	Body struct {
		Date   string            `json:"date" format:"date"`
		Prices []DailyPriceInput `json:"prices" maxItems:"2000"`
	}
}

type quoteInput struct {
	ProductID  int64  `query:"productId" minimum:"1" required:"true"`
	CustomerID int64  `query:"customerId" minimum:"0"`
	Date       string `query:"date" format:"date" doc:"Empty = today"`
	Line       string `query:"line" enum:"conventional,select" default:"conventional" doc:"Faisão Select has its own daily price"`
}

type quoteOutput struct {
	Body struct {
		PriceTable *string      `json:"priceTable" doc:"Customer's price table, if any"`
		Items      []PriceQuote `json:"items"`
	}
}

type tablesInput struct {
	Active string `query:"active" enum:"true,false,all" default:"true"`
}

type tablesOutput struct {
	Body struct {
		Items []PriceTable `json:"items"`
	}
}

type tableIDInput struct {
	ID int64 `path:"id"`
}

type createTableInput struct{ Body PriceTableFields }

type updateTableInput struct {
	ID   int64 `path:"id"`
	Body struct {
		PriceTableFields
		Version int32 `json:"version" minimum:"1"`
	}
}

type tableOutput struct{ Body PriceTable }

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

type handler struct{ db postgres.DB }

// Register: quem vê as vendas vê os preços; publicar o preço do dia e mexer
// nas tabelas exige prices.edit. A lista de tabelas é de todos (o cadastro de
// cliente escolhe uma).
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	tags := []string{"Prices"}

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-daily-prices", Method: http.MethodGet, Path: "/prices/daily",
		Summary:     "Daily price grid: every active product and way of selling it",
		Description: "With the price of the day (if published) and the last price before it.",
		Tags:        tags,
	}, auth.SalesView), h.daily)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "save-daily-prices", Method: http.MethodPut, Path: "/prices/daily",
		Summary:     "Publish the prices of a day",
		Description: "Only the prices sent change; a price left empty is removed from that day.",
		Tags:        tags,
	}, auth.PricesEdit), h.saveDaily)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "quote-product-prices", Method: http.MethodGet, Path: "/prices/quote",
		Summary:     "Suggested prices of a product for a customer",
		Description: "The customer's price table (own price, or the daily price with its adjustment); otherwise the daily price.",
		Tags:        tags,
	}, auth.SalesView), h.quote)

	huma.Register(api, huma.Operation{
		OperationID: "list-price-tables", Method: http.MethodGet, Path: "/price-tables",
		Summary: "Price tables", Tags: tags,
	}, h.tables)
	huma.Register(api, huma.Operation{
		OperationID: "get-price-table", Method: http.MethodGet, Path: "/price-tables/{id}",
		Summary: "A price table with its own prices", Tags: tags,
	}, h.getTable)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-price-table", Method: http.MethodPost, Path: "/price-tables",
		Summary: "Create a price table", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.PricesEdit), h.createTable)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-price-table", Method: http.MethodPut, Path: "/price-tables/{id}",
		Summary: "Update a price table", Description: "The own prices are replaced by the list sent.", Tags: tags,
	}, auth.PricesEdit), h.updateTable)
}

func (h *handler) daily(ctx context.Context, in *dailyInput) (*dailyOutput, error) {
	date, err := parseDate(in.Date, "query.date")
	if err != nil {
		return nil, err
	}
	var search *string
	if s := strings.TrimSpace(in.Search); s != "" {
		search = &s
	}
	out := &dailyOutput{}
	err = h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out.Body.Rows, err = grid(ctx, tx, date, search)
		return err
	})
	if err != nil {
		return nil, err
	}
	out.Body.Date = date.Format(time.DateOnly)
	return out, nil
}

func (h *handler) saveDaily(ctx context.Context, in *saveDailyInput) (*dailyOutput, error) {
	date, err := parseDate(in.Body.Date, "body.date")
	if err != nil {
		return nil, err
	}
	out := &dailyOutput{}
	err = h.db.InTx(ctx, func(tx postgres.Tx) error {
		for i, p := range in.Body.Prices {
			loc := fmt.Sprintf("body.prices[%d].", i)
			if _, err := checkForm(ctx, tx, p.ProductID, p.UnitKind, p.PackagingID, loc); err != nil {
				return err
			}
			line := p.Line
			if line == "" {
				line = LineConventional
			}
			if line == LineSelect {
				prod, err := tx.GetSaleProduct(ctx, p.ProductID)
				if err != nil {
					return err
				}
				if !prod.SelectEligible {
					return fieldError(loc+"line", "this product is not Faisão Select eligible", p.ProductID)
				}
			}
			if p.Price == nil {
				if err := tx.DeleteDailyPrice(ctx, db.DeleteDailyPriceParams{
					PriceDate: date, ProductID: p.ProductID, Line: line, UnitKind: p.UnitKind, PackagingID: p.PackagingID,
				}); err != nil {
					return err
				}
				continue
			}
			if p.Price.IsNegative() {
				return fieldError(loc+"price", "price cannot be negative", *p.Price)
			}
			if err := tx.UpsertDailyPrice(ctx, db.UpsertDailyPriceParams{
				PriceDate: date, ProductID: p.ProductID, Line: line, UnitKind: p.UnitKind, PackagingID: p.PackagingID,
				Price: *p.Price, UpdatedBy: actor(ctx),
			}); err != nil {
				return err
			}
		}
		var err error
		out.Body.Rows, err = grid(ctx, tx, date, nil)
		return err
	})
	if err != nil {
		return nil, err
	}
	out.Body.Date = date.Format(time.DateOnly)
	return out, nil
}

func (h *handler) quote(ctx context.Context, in *quoteInput) (*quoteOutput, error) {
	date, err := parseDate(in.Date, "query.date")
	if err != nil {
		return nil, err
	}
	out := &quoteOutput{}
	out.Body.Items = []PriceQuote{}
	err = h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		prod, err := tx.GetSaleProduct(ctx, in.ProductID)
		if err != nil {
			return err
		}
		var tableID *int64
		if in.CustomerID > 0 {
			c, err := tx.GetSaleCustomer(ctx, in.CustomerID)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			tableID = c.PriceTableID
		}
		table, err := LoadTable(ctx, tx, tableID)
		if err != nil {
			return err
		}
		if table != nil {
			out.Body.PriceTable = &table.Name
		}
		if in.Line == LineSelect && !prod.SelectEligible {
			return fieldError("query.line", "this product is not Faisão Select eligible", prod.ID)
		}
		quotes, err := ProductQuotes(ctx, tx, prod.ID, table, date, in.Line)
		if err != nil {
			return err
		}
		packs, err := tx.ListPricePackagings(ctx, []int64{prod.ID})
		if err != nil {
			return err
		}
		for _, f := range forms(prod.StockUnit, prod.SellsByWeight, packs) {
			q := quotes[Key(f.kind, f.packagingID)]
			pq := PriceQuote{UnitKind: f.kind, PackagingID: f.packagingID, UnitLabel: f.label, Price: q.Price, DailyPrice: q.Daily, Source: q.Source}
			if pq.Source == "" {
				pq.Source = SourceNone
			}
			if q.DailyDate != nil {
				s := q.DailyDate.Format(time.DateOnly)
				pq.DailyDate = &s
			}
			out.Body.Items = append(out.Body.Items, pq)
		}
		return nil
	})
	if err != nil {
		return nil, mapError(err)
	}
	return out, nil
}

func (h *handler) tables(ctx context.Context, in *tablesInput) (*tablesOutput, error) {
	var active *bool
	switch in.Active {
	case "true":
		t := true
		active = &t
	case "false":
		f := false
		active = &f
	}
	out := &tablesOutput{}
	out.Body.Items = []PriceTable{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListPriceTables(ctx, active)
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, PriceTable{
				ID: r.ID, Name: r.Name, AdjustmentPercent: r.AdjustmentPercent, Notes: r.Notes, Active: r.Active,
				Items: []PriceTableItem{}, ItemCount: r.Items, Customers: r.Customers, Version: r.Version, UpdatedAt: r.UpdatedAt,
			})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) getTable(ctx context.Context, in *tableIDInput) (*tableOutput, error) {
	var out PriceTable
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = loadTable(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &tableOutput{Body: out}, nil
}

func (h *handler) createTable(ctx context.Context, in *createTableInput) (*tableOutput, error) {
	f := in.Body
	var out PriceTable
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		id, err := tx.CreatePriceTable(ctx, db.CreatePriceTableParams{
			Name: f.Name, AdjustmentPercent: f.AdjustmentPercent, Notes: f.Notes, Active: f.Active == nil || *f.Active,
		})
		if err != nil {
			return err
		}
		if err := saveItems(ctx, tx, id, f.Items); err != nil {
			return err
		}
		out, err = loadTable(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &tableOutput{Body: out}, nil
}

func (h *handler) updateTable(ctx context.Context, in *updateTableInput) (*tableOutput, error) {
	f := in.Body.PriceTableFields
	var out PriceTable
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.UpdatePriceTable(ctx, db.UpdatePriceTableParams{
			ID: in.ID, Version: in.Body.Version, Name: f.Name, AdjustmentPercent: f.AdjustmentPercent,
			Notes: f.Notes, Active: f.Active == nil || *f.Active,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			if _, err := tx.GetPriceTable(ctx, in.ID); err != nil {
				return err
			}
			return postgres.StaleError()
		}
		if err := tx.DeletePriceTableItems(ctx, in.ID); err != nil {
			return err
		}
		if err := saveItems(ctx, tx, in.ID, f.Items); err != nil {
			return err
		}
		out, err = loadTable(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &tableOutput{Body: out}, nil
}

// ---------------------------------------------------------------------------
// Auxiliares
// ---------------------------------------------------------------------------

// form: uma forma de vender um produto.
type form struct {
	kind        string
	packagingID *int64
	label       string
}

// forms: as formas de vender um produto, na ordem da tela: a unidade de
// estoque, o quilo (se vende por peso) e cada embalagem.
func forms(stockUnit string, byWeight bool, packs []db.ListPricePackagingsRow) []form {
	out := []form{{kind: "stock", label: UnitName(stockUnit)}}
	if byWeight && stockUnit != "kg" {
		out = append(out, form{kind: "kg", label: "kg"})
	}
	for _, p := range packs {
		id := p.ID
		out = append(out, form{kind: "packaging", packagingID: &id, label: p.Name})
	}
	return out
}

// checkForm confere que o produto pode ser vendido dessa forma; devolve o nome da unidade.
func checkForm(ctx context.Context, tx postgres.Tx, productID int64, kind string, packagingID *int64, loc string) (string, error) {
	prod, err := tx.GetSaleProduct(ctx, productID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fieldError(loc+"productId", "product not found", productID)
	}
	if err != nil {
		return "", err
	}
	switch kind {
	case "stock":
		return UnitName(prod.StockUnit), nil
	case "kg":
		if !prod.SellsByWeight && prod.StockUnit != "kg" {
			return "", fieldError(loc+"unitKind", "this product is not sold by kg", kind)
		}
		return "kg", nil
	case "packaging":
		if packagingID == nil {
			return "", fieldError(loc+"packagingId", "packaging is required only when selling by packaging", nil)
		}
		pk, err := tx.GetSalePackaging(ctx, *packagingID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && pk.ProductID != productID) {
			return "", fieldError(loc+"packagingId", "packaging not found for this product", *packagingID)
		}
		if err != nil {
			return "", err
		}
		return pk.Name, nil
	}
	return "", fieldError(loc+"unitKind", "unknown unit kind", kind)
}

func grid(ctx context.Context, tx postgres.Tx, date time.Time, search *string) ([]DailyPriceRow, error) {
	products, err := tx.ListPriceProducts(ctx, search)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(products))
	for i, p := range products {
		ids[i] = p.ID
	}
	packs, err := tx.ListPricePackagings(ctx, ids)
	if err != nil {
		return nil, err
	}
	byProduct := map[int64][]db.ListPricePackagingsRow{}
	for _, p := range packs {
		byProduct[p.ProductID] = append(byProduct[p.ProductID], p)
	}
	today, err := tx.ListDailyPricesOn(ctx, date)
	if err != nil {
		return nil, err
	}
	todayBy := map[string]db.ListDailyPricesOnRow{}
	for _, d := range today {
		todayBy[fmt.Sprintf("%s/%d/%s", d.Line, d.ProductID, Key(d.UnitKind, d.PackagingID))] = d
	}
	last, err := tx.ListLatestPricesBefore(ctx, date)
	if err != nil {
		return nil, err
	}
	lastBy := map[string]db.ListLatestPricesBeforeRow{}
	for _, d := range last {
		lastBy[fmt.Sprintf("%s/%d/%s", d.Line, d.ProductID, Key(d.UnitKind, d.PackagingID))] = d
	}
	rows := []DailyPriceRow{}
	for _, p := range products {
		name := productName(p.Name, p.Variety, p.Grade)
		for _, f := range forms(p.StockUnit, p.SellsByWeight, byProduct[p.ID]) {
			r := DailyPriceRow{ProductID: p.ID, ProductName: name, Category: p.Category, UnitKind: f.kind, PackagingID: f.packagingID, UnitLabel: f.label,
				SelectEligible: p.SelectEligible}
			k := fmt.Sprintf("%d/%s", p.ID, Key(f.kind, f.packagingID))
			if d, ok := todayBy[LineConventional+"/"+k]; ok {
				pr, at := d.Price, d.UpdatedAt
				r.Price, r.UpdatedAt, r.UpdatedBy = &pr, &at, d.UpdatedByName
			}
			if d, ok := lastBy[LineConventional+"/"+k]; ok {
				pr, s := d.Price, d.PriceDate.Format(time.DateOnly)
				r.LastPrice, r.LastDate = &pr, &s
			}
			if d, ok := todayBy[LineSelect+"/"+k]; ok {
				pr := d.Price
				r.SelectPrice = &pr
			}
			if d, ok := lastBy[LineSelect+"/"+k]; ok {
				pr, s := d.Price, d.PriceDate.Format(time.DateOnly)
				r.SelectLastPrice, r.SelectLastDate = &pr, &s
			}
			rows = append(rows, r)
		}
	}
	return rows, nil
}

func loadTable(ctx context.Context, tx postgres.Tx, id int64) (PriceTable, error) {
	t, err := tx.GetPriceTable(ctx, id)
	if err != nil {
		return PriceTable{}, err
	}
	out := PriceTable{
		ID: t.ID, Name: t.Name, AdjustmentPercent: t.AdjustmentPercent, Notes: t.Notes, Active: t.Active,
		Items: []PriceTableItem{}, Version: t.Version, UpdatedAt: t.UpdatedAt,
	}
	items, err := tx.ListPriceTableItems(ctx, id)
	if err != nil {
		return PriceTable{}, err
	}
	for _, it := range items {
		label := UnitName(it.StockUnit)
		switch it.UnitKind {
		case "kg":
			label = "kg"
		case "packaging":
			if it.PackagingName != nil {
				label = *it.PackagingName
			}
		}
		out.Items = append(out.Items, PriceTableItem{
			ProductID: it.ProductID, ProductName: productName(it.ProductName, it.ProductVariety, it.ProductGrade),
			UnitKind: it.UnitKind, PackagingID: it.PackagingID, UnitLabel: label, Price: it.Price,
		})
	}
	out.ItemCount = int32(len(out.Items))
	all, err := tx.ListPriceTables(ctx, nil)
	if err != nil {
		return PriceTable{}, err
	}
	for _, r := range all {
		if r.ID == id {
			out.Customers = r.Customers
		}
	}
	return out, nil
}

func saveItems(ctx context.Context, tx postgres.Tx, tableID int64, items []PriceTableItemInput) error {
	for i, it := range items {
		if _, err := checkForm(ctx, tx, it.ProductID, it.UnitKind, it.PackagingID, fmt.Sprintf("body.items[%d].", i)); err != nil {
			return err
		}
		if err := tx.CreatePriceTableItem(ctx, db.CreatePriceTableItemParams{
			PriceTableID: tableID, ProductID: it.ProductID, UnitKind: it.UnitKind, PackagingID: it.PackagingID, Price: it.Price,
		}); err != nil {
			return err
		}
	}
	return nil
}

// productName: "Tomate Italiano (Extra AA)".
func productName(name string, variety, grade *string) string {
	if variety != nil && *variety != "" {
		name += " " + *variety
	}
	if grade != nil && *grade != "" {
		name += " (" + *grade + ")"
	}
	return name
}

func parseDate(s, loc string) (time.Time, error) {
	if s == "" {
		return Today(), nil
	}
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, fieldError(loc, "invalid date", s)
	}
	return d, nil
}

var rio = func() *time.Location {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.FixedZone("BRT", -3*3600)
	}
	return loc
}()

// DateOf: o dia (no Rio) de um instante.
func DateOf(t time.Time) time.Time {
	n := t.In(rio)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// Today: o dia de hoje no Rio.
func Today() time.Time { return DateOf(time.Now()) }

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
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return huma.Error404NotFound("not found")
	case errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "price_tables_name_idx":
		return huma.Error409Conflict("a price table with this name already exists")
	}
	return err
}
