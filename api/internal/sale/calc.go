// Package sale cuida das vendas: o pedido/venda com itens, entrega e
// pagamento (etapa 1). Baixa no estoque, nota fiscal e contas a receber vêm
// nas próximas etapas.
package sale

import (
	"errors"

	"github.com/RicoGama/ceasa-fruit/api/internal/fixed"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// Situações.
const (
	StatusConfirmed = "confirmed"
	StatusSeparated = "separated"
	StatusDelivered = "delivered"
	StatusCancelled = "cancelled"
)

// Ações sobre a situação.
const (
	ActionSeparate = "separate"
	ActionDeliver  = "deliver"
	ActionCancel   = "cancel"
)

var transitions = map[string]map[string]string{
	StatusConfirmed: {ActionSeparate: StatusSeparated, ActionDeliver: StatusDelivered, ActionCancel: StatusCancelled},
	StatusSeparated: {ActionDeliver: StatusDelivered, ActionCancel: StatusCancelled},
	// Entregue não se cancela: vai ser desfeita por devolução (próximas etapas).
}

// Next: para que situação a venda vai com a ação (ok = permitida).
func Next(status, action string) (string, bool) {
	next, ok := transitions[status][action]
	return next, ok
}

// Allowed: as ações possíveis agora (a tela mostra só esses botões).
func Allowed(status string) []string {
	out := []string{}
	for _, a := range []string{ActionSeparate, ActionDeliver, ActionCancel} {
		if _, ok := transitions[status][a]; ok {
			out = append(out, a)
		}
	}
	return out
}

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

// Erros de cálculo dos itens.
var (
	ErrNoWeight        = errors.New("this product has no average weight: it cannot be sold by kg")
	ErrNotByWeight     = errors.New("this product is not sold by kg")
	ErrDiscountTooHigh = errors.New("item discount is higher than the item value")
)

// StockQuantity converte a quantidade vendida para unidades de estoque (o
// que sai do estoque depois):
//   - na unidade de estoque: a própria quantidade;
//   - a quilo: kg ÷ peso médio da unidade (sem balança, o peso é o médio);
//   - numa embalagem: quantidade × unidades da embalagem; nil se a
//     embalagem varia (pilha sem quantidade fixa).
func StockQuantity(kind string, q quantity.Quantity, stockUnit string, nominalKg *quantity.Quantity, packQty *quantity.Quantity) (*quantity.Quantity, error) {
	switch kind {
	case "stock":
		return &q, nil
	case "kg":
		if stockUnit == "kg" {
			return &q, nil
		}
		if nominalKg == nil || !nominalKg.IsPositive() {
			return nil, ErrNoWeight
		}
		v, err := fixed.MulDiv(q.Thousandths(), quantity.One.Thousandths(), nominalKg.Thousandths())
		if err != nil {
			return nil, err
		}
		r := quantity.FromThousandths(v)
		return &r, nil
	case "packaging":
		if packQty == nil {
			return nil, nil
		}
		r, err := q.Mul(*packQty)
		if err != nil {
			return nil, err
		}
		return &r, nil
	}
	return nil, errors.New("unknown unit kind")
}

// ItemTotals: valor bruto (quantidade × preço, no centavo) e total com desconto.
func ItemTotals(q quantity.Quantity, unitPrice, discount money.Money) (gross, total money.Money, err error) {
	gross, err = unitPrice.Times(q)
	if err != nil {
		return 0, 0, err
	}
	if discount.IsNegative() || discount > gross {
		return 0, 0, ErrDiscountTooHigh
	}
	return gross, gross.Sub(discount), nil
}

// DiscountAllowed: o desconto total cabe no máximo do papel? (nil = sem limite)
func DiscountAllowed(subtotal, discount money.Money, maxPercent *money.Percent) (bool, error) {
	if maxPercent == nil || discount.IsZero() {
		return true, nil
	}
	limit, err := subtotal.Percent(*maxPercent)
	if err != nil {
		return false, err
	}
	return discount <= limit, nil
}
