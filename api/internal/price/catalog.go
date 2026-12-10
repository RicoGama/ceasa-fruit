package price

import (
	"context"
	"fmt"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// CatalogProduct: um produto como o cliente vê na área do cliente.
type CatalogProduct struct {
	ID        int64
	Name      string
	Category  string
	StockUnit string
	Available bool // tem saldo livre (o que não está prometido em pedidos)
	Forms     []CatalogForm
	// Faisão Select (só produto elegível): preço do dia Select com o ajuste
	// da tabela (o preço próprio da tabela é do convencional) e se tem caixa
	// Select livre.
	SelectEligible  bool
	SelectAvailable bool
	SelectForms     []CatalogForm
}

// CatalogForm: uma forma de comprar o produto e o preço para o cliente.
type CatalogForm struct {
	UnitKind    string
	PackagingID *int64
	UnitLabel   string
	Price       *money.Money // nil = preço a confirmar
}

// Catalog monta os produtos ativos com o preço que vale HOJE para o cliente:
//   - o preço próprio da tabela dele, se tiver (é negociado, vale todo dia);
//   - senão o preço do dia publicado na data, com o ajuste da tabela;
//   - senão nenhum ("preço a confirmar"). Diferente da venda no balcão, o
//     preço de um dia anterior não aparece: o cliente veria preço velho.
func Catalog(ctx context.Context, tx postgres.Tx, tableID *int64, date time.Time, search *string) ([]CatalogProduct, error) {
	table, err := LoadTable(ctx, tx, tableID)
	if err != nil {
		return nil, err
	}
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
	packsBy := map[int64][]db.ListPricePackagingsRow{}
	for _, p := range packs {
		packsBy[p.ProductID] = append(packsBy[p.ProductID], p)
	}
	key := func(product int64, kind string, pack *int64) string {
		return fmt.Sprintf("%d/%s", product, Key(kind, pack))
	}
	daily, err := tx.ListDailyPricesOn(ctx, date)
	if err != nil {
		return nil, err
	}
	dailyBy := map[string]money.Money{}
	selectBy := map[string]money.Money{}
	for _, d := range daily {
		if d.Line == LineSelect {
			selectBy[key(d.ProductID, d.UnitKind, d.PackagingID)] = d.Price
			continue
		}
		dailyBy[key(d.ProductID, d.UnitKind, d.PackagingID)] = d.Price
	}
	adjust := func(v money.Money) (money.Money, error) {
		if table != nil && table.AdjustmentPercent != 0 {
			return Adjust(v, table.AdjustmentPercent)
		}
		return v, nil
	}
	own := map[string]money.Money{}
	if table != nil {
		items, err := tx.ListPriceTableItems(ctx, table.ID)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			own[key(it.ProductID, it.UnitKind, it.PackagingID)] = it.Price
		}
	}
	stock, err := tx.StockByProduct(ctx, db.StockByProductParams{Search: search}) // todos os boxes
	if err != nil {
		return nil, err
	}
	available, selectAvailable := map[int64]bool{}, map[int64]bool{}
	for _, s := range stock {
		available[s.ID] = s.Balance.Sub(s.Reserved).IsPositive()
		selectAvailable[s.ID] = s.SelectBalance.Sub(s.SelectReserved).IsPositive()
	}

	out := make([]CatalogProduct, 0, len(products))
	for _, p := range products {
		cp := CatalogProduct{
			ID: p.ID, Name: productName(p.Name, p.Variety, p.Grade), Category: p.Category, StockUnit: p.StockUnit,
			Available: available[p.ID], SelectEligible: p.SelectEligible, SelectAvailable: p.SelectEligible && selectAvailable[p.ID],
		}
		for _, f := range forms(p.StockUnit, p.SellsByWeight, packsBy[p.ID]) {
			cf := CatalogForm{UnitKind: f.kind, PackagingID: f.packagingID, UnitLabel: f.label}
			k := key(p.ID, f.kind, f.packagingID)
			if v, ok := own[k]; ok {
				cf.Price = &v
			} else if d, ok := dailyBy[k]; ok {
				v, err := adjust(d)
				if err != nil {
					return nil, err
				}
				cf.Price = &v
			}
			cp.Forms = append(cp.Forms, cf)
			if p.SelectEligible {
				sf := CatalogForm{UnitKind: f.kind, PackagingID: f.packagingID, UnitLabel: f.label}
				if d, ok := selectBy[k]; ok {
					v, err := adjust(d)
					if err != nil {
						return nil, err
					}
					sf.Price = &v
				}
				cp.SelectForms = append(cp.SelectForms, sf)
			}
		}
		out = append(out, cp)
	}
	return out, nil
}

// ProductName: o nome do produto como aparece para o cliente
// ("Tomate Italiano (Extra AA)").
func ProductName(name string, variety, grade *string) string {
	return productName(name, variety, grade)
}
