package paymentterm

import (
	"errors"
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/money"
)

func date(s string) time.Time {
	d, _ := time.Parse(time.DateOnly, s)
	return d
}

func TestScheduleSplitsExactly(t *testing.T) {
	got, err := Schedule(money.MustParse("100.00"), date("2026-11-29"), []int{7, 14, 21})
	if err != nil {
		t.Fatal(err)
	}
	want := []Installment{
		{1, 7, "2026-12-06", money.MustParse("33.34")},
		{2, 14, "2026-12-13", money.MustParse("33.33")},
		{3, 21, "2026-12-20", money.MustParse("33.33")},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("installment %d: got %+v, want %+v", i+1, got[i], want[i])
		}
	}
}

func TestScheduleCrossesMonthAndYear(t *testing.T) {
	// 31/01 + 30 dias = 02/03 (fevereiro de 2027 tem 28 dias); virada de ano.
	got, _ := Schedule(money.MustParse("10.00"), date("2027-01-31"), []int{30})
	if got[0].DueDate != "2027-03-02" {
		t.Fatalf("jan 31 + 30: %s", got[0].DueDate)
	}
	got, _ = Schedule(money.MustParse("10.00"), date("2026-12-15"), []int{0, 30})
	if got[0].DueDate != "2026-12-15" || got[1].DueDate != "2027-01-14" {
		t.Fatalf("down payment + 30: %+v", got)
	}
	// O horário da emissão não muda o dia (23h59 continua sendo o mesmo dia).
	late := time.Date(2026, 11, 29, 23, 59, 0, 0, time.FixedZone("BRT", -3*3600))
	got, _ = Schedule(money.MustParse("10.00"), late, []int{1})
	if got[0].DueDate != "2026-11-30" {
		t.Fatalf("late issue: %s", got[0].DueDate)
	}
}

func TestScheduleSumIsAlwaysTheTotal(t *testing.T) {
	for _, total := range []string{"0.01", "0.05", "99.99", "1000.00", "1234567.89"} {
		for n := 1; n <= MaxInstallments; n++ {
			days := make([]int, n)
			for i := range days {
				days[i] = (i + 1) * 7
			}
			got, err := Schedule(money.MustParse(total), date("2026-11-29"), days)
			if err != nil {
				t.Fatal(err)
			}
			var sum money.Money
			for _, p := range got {
				sum = sum.Add(p.Amount)
			}
			if sum != money.MustParse(total) {
				t.Fatalf("%s in %d: sum %s", total, n, sum)
			}
		}
	}
}

func TestCheckDays(t *testing.T) {
	cases := map[string]struct {
		days []int
		want error
	}{
		"empty":          {nil, ErrNoInstallments},
		"too many":       {make([]int, 25), ErrTooMany},
		"negative":       {[]int{-1}, ErrDaysOutOfRange},
		"over two years": {[]int{731}, ErrDaysOutOfRange},
		"out of order":   {[]int{30, 14}, ErrDaysNotAscending},
		"repeated":       {[]int{30, 30}, ErrDaysNotAscending},
	}
	for name, c := range cases {
		if err := CheckDays(c.days); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := CheckDays([]int{0, 30, 60}); err != nil {
		t.Fatalf("valid: %v", err)
	}
}

func TestDefaultName(t *testing.T) {
	cases := map[string][]int{
		"À vista":      {0},
		"30 dias":      {30},
		"7/14/21":      {7, 14, 21},
		"Entrada + 30": {0, 30},
	}
	for want, days := range cases {
		if got := DefaultName(days); got != want {
			t.Errorf("%v: %q, want %q", days, got, want)
		}
	}
}
