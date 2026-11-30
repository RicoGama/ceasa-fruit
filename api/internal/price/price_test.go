package price

import (
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/money"
)

func TestAdjust(t *testing.T) {
	for _, c := range []struct{ daily, pct, want string }{
		{"100.00", "-5", "95.00"},
		{"100.00", "10", "110.00"},
		{"33.33", "-10", "30.00"}, // 3,333 arredonda para 3,33
		{"50.00", "0", "50.00"},
		{"10.00", "-100", "0.00"},
	} {
		got, err := Adjust(money.MustParse(c.daily), money.MustParsePercent(c.pct))
		if err != nil || got != money.MustParse(c.want) {
			t.Fatalf("%s %s%%: %s %v", c.daily, c.pct, got, err)
		}
	}
}

func TestKey(t *testing.T) {
	id := int64(12)
	if Key("stock", nil) != "stock" || Key("kg", nil) != "kg" || Key("packaging", &id) != "packaging:12" {
		t.Fatal("key")
	}
}
