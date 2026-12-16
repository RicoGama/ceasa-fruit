package stock

import (
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

func d(s string) time.Time         { t, _ := time.Parse(time.DateOnly, s); return t }
func dp(s string) *time.Time       { t := d(s); return &t }
func q(s string) quantity.Quantity { return quantity.MustParse(s) }

func TestState(t *testing.T) {
	today := d("2026-12-01")
	for exp, want := range map[string]string{
		"2026-11-30": StateExpired, "2026-12-01": StateCritical, "2026-12-02": StateCritical,
		"2026-12-03": StateAttention, "2026-12-08": StateAttention, "2026-12-09": StateOK,
	} {
		if got := State(dp(exp), today); got != want {
			t.Fatalf("%s: %s want %s", exp, got, want)
		}
	}
	if State(nil, today) != StateOK || Weekday(d("2026-11-30")) != "monday" || Code(42) != "L42" {
		t.Fatal("helpers")
	}
}

func TestPlan(t *testing.T) {
	lots := []Candidate{
		{ID: 1, Balance: q("5"), ReceivedOn: d("2026-11-28"), ExpiresOn: dp("2026-12-05")},
		{ID: 2, Balance: q("10"), ReceivedOn: d("2026-11-27"), ExpiresOn: dp("2026-12-02")}, // vence antes
		{ID: 3, Balance: q("4"), ReceivedOn: d("2026-11-25")},                               // sem validade: por último
	}
	takes, short := Plan(lots, q("12"), nil)
	if len(takes) != 2 || takes[0] != (Take{2, q("10")}) || takes[1] != (Take{1, q("2")}) || !short.IsZero() {
		t.Fatalf("fefo: %+v %s", takes, short)
	}
	// O lote lido na etiqueta sai primeiro.
	pref := int64(3)
	takes, _ = Plan(lots, q("6"), &pref)
	if takes[0] != (Take{3, q("4")}) || takes[1] != (Take{2, q("2")}) {
		t.Fatalf("preferred: %+v", takes)
	}
	// Marcado para sair antes passa na frente da validade (mas não do lote lido).
	prio := append([]Candidate(nil), lots...)
	prio[0].Priority = true
	takes, _ = Plan(prio, q("7"), nil)
	if takes[0] != (Take{1, q("5")}) || takes[1] != (Take{2, q("2")}) {
		t.Fatalf("priority: %+v", takes)
	}
	takes, _ = Plan(prio, q("6"), &pref)
	if takes[0] != (Take{3, q("4")}) || takes[1] != (Take{1, q("2")}) {
		t.Fatalf("preferred over priority: %+v", takes)
	}
	// Faltou estoque.
	_, short = Plan(lots, q("25"), nil)
	if short != q("6") {
		t.Fatalf("shortfall: %s", short)
	}
}
