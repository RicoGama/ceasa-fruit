package fiscal

import (
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/money"
)

func TestApportion(t *testing.T) {
	m := money.MustParse
	cases := []struct {
		total   string
		weights []string
		want    []string
	}{
		{"63.70", []string{"179.00", "90.00"}, []string{"42.39", "21.31"}},
		{"10.00", []string{"1.00", "1.00", "1.00"}, []string{"3.34", "3.33", "3.33"}},
		{"0.00", []string{"5.00"}, []string{"0.00"}},
		{"30.00", []string{"0.00", "100.00"}, []string{"0.00", "30.00"}},
		{"0.05", []string{"0.00", "0.00"}, []string{"0.03", "0.02"}},
	}
	for _, c := range cases {
		w := make([]money.Money, len(c.weights))
		for i, s := range c.weights {
			w[i] = m(s)
		}
		got := Apportion(m(c.total), w)
		var sum money.Money
		for i := range got {
			sum = sum.Add(got[i])
			if got[i] != m(c.want[i]) {
				t.Errorf("%s %v: got %v, want %v", c.total, c.weights, got, c.want)
				break
			}
		}
		if sum != m(c.total) {
			t.Errorf("%s: parts add up to %s", c.total, sum)
		}
	}
}
