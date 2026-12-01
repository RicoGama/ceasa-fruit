package fiscal

import (
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/money"
)

func TestChooseModel(t *testing.T) {
	for name, c := range map[string]struct {
		k    SaleKind
		want int16
	}{
		"balcão sem cliente":          {SaleKind{Counter: true, Pickup: true}, ModelNFCe},
		"balcão, pessoa física do RJ": {SaleKind{HasCustomer: true, Individual: true, Counter: true, Pickup: true, SameState: true}, ModelNFCe},
		"balcão, empresa":             {SaleKind{HasCustomer: true, Counter: true, Pickup: true, SameState: true}, ModelNFe},
		"telefone, entrega":           {SaleKind{HasCustomer: true, SameState: true}, ModelNFe},
		"balcão, pessoa física de SP": {SaleKind{HasCustomer: true, Individual: true, Counter: true, Pickup: true}, ModelNFe},
	} {
		if got := ChooseModel(c.k); got != c.want {
			t.Fatalf("%s: %d", name, got)
		}
	}
	if CheckModel(ModelNFCe, SaleKind{HasCustomer: true, Pickup: true, SameState: true}) == nil {
		t.Fatal("NFC-e para empresa deveria ser recusada")
	}
	if CheckModel(ModelNFe, SaleKind{Counter: true, Pickup: true}) == nil {
		t.Fatal("NF-e sem cliente deveria ser recusada")
	}
}

func TestCSTAndTaxes(t *testing.T) {
	if CheckCST("simples", "40") == nil || CheckCST("presumido", "102") == nil || CheckCST("simples", "102") != nil || CheckCST("real", "00") != nil {
		t.Fatal("cst")
	}
	tax, _ := Compute(money.MustParse("200.00"), money.MustParsePercent("18"))
	if tax.Base != money.MustParse("200.00") || tax.Value != money.MustParse("36.00") {
		t.Fatalf("icms: %+v", tax)
	}
	if tax, _ := Compute(money.MustParse("200.00"), 0); tax.Base != 0 || tax.Value != 0 {
		t.Fatal("isento")
	}
	if Unit("stock", "box", "caixa") != "CX" || Unit("kg", "box", "kg") != "KG" || Unit("packaging", "unit", "Bandeja 30 ovos") != "BANDEJ" {
		t.Fatal("unit")
	}
	if Destination(ModelNFe, false) != "interstate" || Destination(ModelNFCe, false) != "internal" {
		t.Fatal("destination")
	}
}
