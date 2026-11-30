package sale

import (
	"slices"
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

func q(s string) quantity.Quantity { return quantity.MustParse(s) }

func TestStockQuantity(t *testing.T) {
	w := q("20") // caixa de 20 kg
	six := q("6")
	cases := []struct {
		name, kind, unit string
		qty              quantity.Quantity
		nominal, pack    *quantity.Quantity
		want             string // "" = nil
		err              error
	}{
		{"na unidade de estoque", "stock", "box", q("3"), nil, nil, "3", nil},
		{"kg de caixa de 20 kg", "kg", "box", q("50"), &w, nil, "2.5", nil},
		{"kg de produto em kg", "kg", "kg", q("7.5"), nil, nil, "7.5", nil},
		{"kg sem peso médio", "kg", "box", q("10"), nil, nil, "", ErrNoWeight},
		{"embalagem de 6", "packaging", "unit", q("2"), nil, &six, "12", nil},
		{"embalagem que varia", "packaging", "unit", q("2"), nil, nil, "", nil},
	}
	for _, c := range cases {
		got, err := StockQuantity(c.kind, c.qty, c.unit, c.nominal, c.pack)
		if err != c.err {
			t.Fatalf("%s: err %v", c.name, err)
		}
		if (got == nil) != (c.want == "") || (got != nil && *got != q(c.want)) {
			t.Fatalf("%s: got %v want %q", c.name, got, c.want)
		}
	}
}

func TestItemTotals(t *testing.T) {
	gross, total, err := ItemTotals(q("2.5"), money.MustParse("45.90"), money.MustParse("4.75"))
	if err != nil || gross != money.MustParse("114.75") || total != money.MustParse("110.00") {
		t.Fatalf("got %s %s %v", gross, total, err)
	}
	if _, _, err := ItemTotals(q("1"), money.MustParse("10.00"), money.MustParse("10.01")); err != ErrDiscountTooHigh {
		t.Fatalf("discount above value: %v", err)
	}
}

func TestDiscountAllowed(t *testing.T) {
	five := money.PercentFromInt(5)
	for _, c := range []struct {
		discount string
		limit    *money.Percent
		want     bool
	}{
		{"50.00", &five, true}, {"50.01", &five, false}, {"999.00", nil, true}, {"0.00", &five, true},
	} {
		ok, err := DiscountAllowed(money.MustParse("1000.00"), money.MustParse(c.discount), c.limit)
		if err != nil || ok != c.want {
			t.Fatalf("%s: %v %v", c.discount, ok, err)
		}
	}
}

func TestTransitions(t *testing.T) {
	if !slices.Equal(Allowed(StatusConfirmed), []string{"separate", "deliver", "cancel"}) ||
		!slices.Equal(Allowed(StatusSeparated), []string{"deliver", "cancel"}) ||
		len(Allowed(StatusDelivered)) != 0 || len(Allowed(StatusCancelled)) != 0 {
		t.Fatal("allowed actions")
	}
	if _, ok := Next(StatusDelivered, ActionCancel); ok {
		t.Fatal("delivered sale cannot be cancelled")
	}
}
