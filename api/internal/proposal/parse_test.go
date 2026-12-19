package proposal

import "testing"

func TestParseMix(t *testing.T) {
	body := "Empresa: Saltatio\nContato: Ricardo\n\nMix de interesse:\n- 1 caixa de Abacate 18 kg\n- 12 caixas de Abacaxi Pérola (Graúdo)\n- 2 quilos de Uva Thompson · Faisão Select\n- (nenhum produto escolhido)\n\nVolume e observações:\n- 5 caixas de Coisa que não é mix\n"
	got := ParseMix(body)
	if len(got) != 3 {
		t.Fatalf("lines: %+v", got)
	}
	if got[0].Quantity != 1 || got[0].Name != "Abacate 18 kg" || got[1].Quantity != 12 || got[1].Name != "Abacaxi Pérola (Graúdo)" {
		t.Fatalf("parse: %+v", got)
	}
	if !got[2].Kg || !got[2].Select || got[2].Name != "Uva Thompson" {
		t.Fatalf("kg/select: %+v", got[2])
	}
	if normName("Abacaxi  Pérola (Graúdo)") != normName("abacaxi perola graudo") {
		t.Fatal("normName")
	}
}
