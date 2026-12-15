package storeorder

import (
	"os"
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/sheet"
)

// Lê a planilha real (só na máquina de quem tem o arquivo): REAL_MAP=caminho.
func TestRealMap(t *testing.T) {
	p := os.Getenv("REAL_MAP")
	if p == "" {
		t.Skip("REAL_MAP not set")
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := f.Stat()
	start := time.Now()
	rows, err := sheet.ReadXLSX(f, st.Size(), sheet.Options{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseMap(rows)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%v: %d rows, %d stores, %d lines, warnings %v", time.Since(start), len(rows), len(m.Stores), len(m.Lines), m.Warnings)
	t.Logf("stores %+v", m.Stores)
	for _, l := range m.Lines[:5] {
		t.Logf("%+v", l)
	}
	t.Logf("%+v", m.Lines[len(m.Lines)-1])
}
