package delivery

import (
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

func TestFee(t *testing.T) {
	price, min, free := money.MustParse("3.50"), money.MustParse("30.00"), money.MustParse("500.00")
	base := db.DeliverySetting{PricePerKm: &price, MinimumFee: min}
	km := quantity.MustParse("18.2")

	fee, charged, isFree, minimum, _ := Fee(base, km, money.MustParse("100.00"))
	if fee != money.MustParse("63.70") || charged != km || isFree || minimum {
		t.Errorf("one way: %s %s %v %v", fee, charged, isFree, minimum)
	}
	rt := base
	rt.RoundTrip = true
	if fee, charged, _, _, _ := Fee(rt, km, 0); fee != money.MustParse("127.40") || charged != quantity.MustParse("36.4") {
		t.Errorf("round trip: %s %s", fee, charged)
	}
	if fee, _, _, minimum, _ := Fee(base, quantity.MustParse("3"), 0); fee != min || !minimum {
		t.Errorf("minimum: %s %v", fee, minimum)
	}
	fa := base
	fa.FreeAbove = &free
	if fee, _, isFree, _, _ := Fee(fa, km, money.MustParse("500.00")); !fee.IsZero() || !isFree {
		t.Errorf("free above: %s %v", fee, isFree)
	}
	if fee, _, _, _, _ := Fee(db.DeliverySetting{}, km, 0); !fee.IsZero() {
		t.Errorf("not configured: %s", fee)
	}
	if got := roundKm(quantity.MustParse("18.249")); got != quantity.MustParse("18.2") {
		t.Errorf("round: %s", got)
	}
	if got := roundKm(quantity.MustParse("18.25")); got != quantity.MustParse("18.3") {
		t.Errorf("round up: %s", got)
	}
}
