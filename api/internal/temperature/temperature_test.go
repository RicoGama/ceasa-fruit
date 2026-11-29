package temperature

import (
	"encoding/json"
	"testing"
)

func TestParseAndFormat(t *testing.T) {
	cases := map[string]string{"2.5": "2,5 °C", "-1": "-1 °C", "0": "0 °C", "-0.5": "-0,5 °C", "12": "12 °C"}
	for in, want := range cases {
		c, err := Parse(in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if c.Format() != want {
			t.Errorf("%s: %q, want %q", in, c.Format(), want)
		}
		if c.String() != in {
			t.Errorf("round trip %s: %q", in, c.String())
		}
	}
	for _, bad := range []string{"2.55", "abc", "", "61", "-50.1", "2,5"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestJSON(t *testing.T) {
	var v struct {
		T *Celsius `json:"t"`
	}
	if err := json.Unmarshal([]byte(`{"t":"-1.5"}`), &v); err != nil || *v.T != -15 {
		t.Fatalf("unmarshal: %v %v", err, v.T)
	}
	b, _ := json.Marshal(v)
	if string(b) != `{"t":"-1.5"}` {
		t.Fatalf("marshal: %s", b)
	}
}
