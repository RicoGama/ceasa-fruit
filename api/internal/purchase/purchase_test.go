package purchase

import (
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

func q(s string) quantity.Quantity { return quantity.MustParse(s) }

func TestSuggest(t *testing.T) {
	// 28 cx em 14 dias = 2/dia; cobrir 3 dias = 6; + 4 vendidas − 5 livres − 0 pedidas = 5
	per, sug := Suggest(q("28"), q("5"), q("4"), q("0"), 14, 3)
	if per != q("2") || sug != q("5") {
		t.Fatalf("basic: %s %s", per, sug)
	}
	// Arredonda para cima: 1,5/dia × 1 dia = 1,5 → 2
	if _, sug = Suggest(q("21"), q("0"), q("0"), q("0"), 14, 1); sug != q("2") {
		t.Fatalf("round up: %s", sug)
	}
	// O que já foi pedido conta: nada a pedir.
	if _, sug = Suggest(q("28"), q("0"), q("0"), q("10"), 14, 3); !sug.IsZero() {
		t.Fatalf("ordered covers: %s", sug)
	}
	// Sem giro, só o vendido e não separado.
	if per, sug = Suggest(q("0"), q("1"), q("3"), q("0"), 14, 2); !per.IsZero() || sug != q("2") {
		t.Fatalf("only reserved: %s %s", per, sug)
	}
}
