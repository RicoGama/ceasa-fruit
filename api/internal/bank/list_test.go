package bank

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"
)

// testdata/ParticipantesSTR.csv é o arquivo real do Banco Central (29/11/2026).
func realList(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/ParticipantesSTR.csv")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func find(list []Institution, ispb string) *Institution {
	for i := range list {
		if list[i].ISPB == ispb {
			return &list[i]
		}
	}
	return nil
}

func TestParseRealList(t *testing.T) {
	list, err := ParseList(bytes.NewReader(realList(t)))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) < 400 {
		t.Fatalf("only %d institutions", len(list))
	}
	bb := find(list, "00000000")
	if bb == nil || bb.Code == nil || *bb.Code != "001" || bb.Name != "Banco do Brasil S.A." || !bb.InCompe {
		t.Fatalf("Banco do Brasil: %+v", bb)
	}
	itau := find(list, "60701190")
	if itau == nil || itau.Code == nil || *itau.Code != "341" {
		t.Fatalf("Itaú: %+v", itau)
	}
	// "n/a" (Banco Central) e "0" (câmaras da B3) não são código de banco.
	if bacen := find(list, "00038166"); bacen == nil || bacen.Code != nil {
		t.Fatalf("Bacen: %+v", bacen)
	}
	if b3 := find(list, "28719664"); b3 == nil || b3.Code != nil {
		t.Fatalf("B3: %+v", b3)
	}
}

func TestParseLatin1AndOtherColumnOrder(t *testing.T) {
	csvText := "Nome_Extenso,Número_Código,ISPB,Nome_Reduzido\n"
	for i := range 120 {
		csvText += "Banco Número " + pad8(i) + ",n/a," + pad8(i) + ",BCO " + pad8(i) + "\n"
	}
	csvText += "Banco do Brasil S.A.,001,00000000,BCO DO BRASIL S.A.\n"
	latin1, err := charmap.ISO8859_1.NewEncoder().String(csvText)
	if err != nil {
		t.Fatal(err)
	}
	list, err := ParseList(strings.NewReader(latin1))
	if err != nil {
		t.Fatal(err)
	}
	bb := find(list, "00000000")
	if bb == nil || *bb.Code != "001" || bb.ShortName != "BCO DO BRASIL S.A." {
		t.Fatalf("reordered: %+v", bb)
	}
	if !strings.HasPrefix(list[0].Name, "Banco Número") {
		t.Fatalf("latin-1 not decoded: %q", list[0].Name)
	}
}

func TestParseRejectsBrokenLists(t *testing.T) {
	cases := map[string]string{
		"html error page":   "<html><body>Erro 500</body></html>",
		"empty":             "",
		"missing column":    "ISPB,Nome\n00000000,BB\n",
		"too few (cut off)": "ISPB,Nome_Reduzido,Número_Código,Nome_Extenso\n00000000,BB,001,Banco do Brasil\n",
	}
	for name, body := range cases {
		if _, err := ParseList(strings.NewReader(body)); !errors.Is(err, ErrBadList) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func pad8(i int) string { return fmt.Sprintf("1%07d", i) }
