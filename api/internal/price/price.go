// Package price cuida dos preços de venda: o preço do dia (muda todo dia na
// CEASA) e as tabelas de preço dos clientes especiais (um ajuste em % sobre o
// preço do dia e/ou preços próprios de alguns produtos).
package price

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
)

// Linhas de produto: a convencional e a Faisão Select (preço do dia próprio).
const (
	LineConventional = "conventional"
	LineSelect       = "select"
)

// De onde veio o preço sugerido.
const (
	SourceDaily = "daily"       // preço do dia
	SourceTable = "table"       // preço próprio da tabela do cliente
	SourceAdj   = "table_daily" // preço do dia com o ajuste da tabela do cliente
	SourceNone  = "none"        // ninguém publicou preço
)

// unitNames: o nome da unidade de estoque como aparece na venda.
var unitNames = map[string]string{
	"box": "caixa", "kg": "kg", "unit": "unidade", "dozen": "dúzia",
	"bag": "saco", "bunch": "maço", "tray": "bandeja", "pack": "pacote",
}

// UnitName devolve o nome em português da unidade de estoque.
func UnitName(stockUnit string) string {
	if n, ok := unitNames[stockUnit]; ok {
		return n
	}
	return stockUnit
}

// Key identifica uma forma de vender um produto: "stock", "kg" ou "packaging:12".
func Key(kind string, packagingID *int64) string {
	if kind == "packaging" && packagingID != nil {
		return "packaging:" + strconv.FormatInt(*packagingID, 10)
	}
	return kind
}

// Adjust aplica o ajuste da tabela ao preço do dia (-5% de R$ 100,00 = R$ 95,00),
// arredondado no centavo; nunca abaixo de zero.
func Adjust(daily money.Money, pct money.Percent) (money.Money, error) {
	if pct == 0 {
		return daily, nil
	}
	delta, err := daily.Percent(pct)
	if err != nil {
		return 0, err
	}
	r := daily.Add(delta)
	if r.IsNegative() {
		return 0, nil
	}
	return r, nil
}

// Quote é o preço sugerido de uma forma de vender, para um cliente, num dia.
type Quote struct {
	Price     *money.Money // o que vale para o cliente (nil = sem preço)
	Daily     *money.Money // o preço do dia (ou do último dia que teve)
	DailyDate *time.Time   // de que dia é o preço do dia
	Source    string
}

// Store é o que ProductQuotes precisa do banco.
type Store interface {
	ListEffectiveDailyPrices(ctx context.Context, arg db.ListEffectiveDailyPricesParams) ([]db.ListEffectiveDailyPricesRow, error)
	ListPriceTableProductItems(ctx context.Context, arg db.ListPriceTableProductItemsParams) ([]db.ListPriceTableProductItemsRow, error)
	GetPriceTable(ctx context.Context, id int64) (db.PriceTable, error)
}

// LoadTable busca a tabela do cliente; nil se não tem ou se está inativa.
func LoadTable(ctx context.Context, s Store, id *int64) (*db.PriceTable, error) {
	if id == nil {
		return nil, nil
	}
	t, err := s.GetPriceTable(ctx, *id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !t.Active {
		return nil, nil
	}
	return &t, nil
}

// ProductQuotes: o preço sugerido de cada forma de vender o produto, por Key,
// numa linha (convencional ou Select). Ordem: preço próprio da tabela do
// cliente (só na linha convencional); senão o preço do dia da linha (o do
// próprio dia ou o do último dia que teve) com o ajuste da tabela.
func ProductQuotes(ctx context.Context, s Store, productID int64, table *db.PriceTable, date time.Time, line string) (map[string]Quote, error) {
	out := map[string]Quote{}
	daily, err := s.ListEffectiveDailyPrices(ctx, db.ListEffectiveDailyPricesParams{ProductID: productID, Line: line, PriceDate: date})
	if err != nil {
		return nil, err
	}
	for _, d := range daily {
		p, dd := d.Price, d.PriceDate
		q := Quote{Daily: &p, DailyDate: &dd, Source: SourceDaily}
		v := p
		if table != nil && table.AdjustmentPercent != 0 {
			if v, err = Adjust(p, table.AdjustmentPercent); err != nil {
				return nil, err
			}
			q.Source = SourceAdj
		}
		q.Price = &v
		out[Key(d.UnitKind, d.PackagingID)] = q
	}
	if table != nil && line == LineConventional {
		own, err := s.ListPriceTableProductItems(ctx, db.ListPriceTableProductItemsParams{PriceTableID: table.ID, ProductID: productID})
		if err != nil {
			return nil, err
		}
		for _, o := range own {
			k := Key(o.UnitKind, o.PackagingID)
			q := out[k]
			p := o.Price
			q.Price, q.Source = &p, SourceTable
			out[k] = q
		}
	}
	return out, nil
}
