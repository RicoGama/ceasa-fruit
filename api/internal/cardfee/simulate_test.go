package cardfee

import (
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/money"
)

func TestSimulate(t *testing.T) {
	day := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	amount := money.MustParse("1000.00")
	cases := []struct {
		name       string
		rate       Rate
		anticipate bool
		fee, net   string
		dates      []string
		parts      []string
	}{
		{"débito D+1", Rate{Debit, 1, money.MustParsePercent("1.19"), 1}, false, "11.90", "988.10", []string{"2026-12-05"}, []string{"988.10"}},
		{"crédito à vista D+30", Rate{Credit, 1, money.MustParsePercent("3.15"), 30}, false, "31.50", "968.50", []string{"2027-01-03"}, []string{"968.50"}},
		{"parcelado 3x sem antecipar", Rate{Credit, 3, money.MustParsePercent("4.99"), 30}, false, "49.90", "950.10",
			[]string{"2027-01-03", "2027-02-02", "2027-03-04"}, []string{"316.70", "316.70", "316.70"}},
		{"parcelado 3x antecipado D+2", Rate{Credit, 3, money.MustParsePercent("6.5"), 2}, true, "65.00", "935.00", []string{"2026-12-06"}, []string{"935.00"}},
		{"Pix sem taxa", Rate{Pix, 1, 0, 0}, false, "0.00", "1000.00", []string{"2026-12-04"}, []string{"1000.00"}},
		{"arredonda a taxa", Rate{Debit, 1, money.MustParsePercent("1.375"), 1}, false, "13.75", "986.25", []string{"2026-12-05"}, []string{"986.25"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := Simulate(amount, c.rate, c.anticipate, day)
			if err != nil {
				t.Fatal(err)
			}
			if r.Fee.String() != c.fee || r.Net.String() != c.net || len(r.Settlements) != len(c.dates) {
				t.Fatalf("got fee %s net %s, %d settlements", r.Fee, r.Net, len(r.Settlements))
			}
			for i, s := range r.Settlements {
				if s.Date.Format(time.DateOnly) != c.dates[i] || s.Amount.String() != c.parts[i] {
					t.Fatalf("settlement %d: %s %s", i+1, s.Date.Format(time.DateOnly), s.Amount)
				}
			}
		})
	}
	// Parcelas que não dividem certo: os centavos vão nas primeiras.
	r, _ := Simulate(money.MustParse("100.00"), Rate{Credit, 3, 0, 30}, false, day)
	if r.Settlements[0].Amount.String() != "33.34" || r.Settlements[2].Amount.String() != "33.33" {
		t.Fatalf("allocation: %+v", r.Settlements)
	}
}
