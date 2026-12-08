package receivable

import (
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/money"
)

func TestLateCharges(t *testing.T) {
	d := func(s string) time.Time { t, _ := time.Parse(time.DateOnly, s); return t }
	r := DefaultLateChargeRules
	for _, c := range []struct {
		principal, due, on, fee, interest string
	}{
		{"500.00", "2026-12-01", "2026-12-01", "0.00", "0.00"},  // no dia: nada
		{"500.00", "2026-12-01", "2026-11-28", "0.00", "0.00"},  // antes: nada
		{"500.00", "2026-12-01", "2026-12-02", "10.00", "2.21"}, // 1 dia
		{"500.00", "2026-12-01", "2026-12-11", "10.00", "22.10"},
		{"123.45", "2026-12-01", "2026-12-04", "2.47", "6.63"}, // 2% de 123,45 = 2,469 → 2,47
	} {
		fee, interest, err := r.For(money.MustParse(c.principal), d(c.due), d(c.on))
		if err != nil || fee.String() != c.fee || interest.String() != c.interest {
			t.Fatalf("%+v: fee %s interest %s err %v", c, fee, interest, err)
		}
	}
}
