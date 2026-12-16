package legacy

import (
	"strings"
	"testing"
)

const r1Sample = `                                                       15/12/26 - 14:16:34  - Pagina:1
===============================================================================
FRUTICOLA IRMAOS FAISAO LTDA #
CÓDIGO      MERCADORIA                            UN          SAIDA       ENTRADA
0000100 - DESPESA
0071355 000 CAIXA PLASTICA VERDE................. UNI        ISENTO        ISENTO
0000010 - FRUTAS SECAS
0002231 000 AMEIXA SECA C/ CAROÇO (EMB.100G) #... PT          20,00         20,00
0001418 000 AMENDOA DE CAST. CAJU CARAM. CHOCOLAT CX          20,00         20,00
0000014 - SETOR ROÇA
0000388 000 TOMATE 20 KG #_...................... CX         ISENTO        ISENTO
        015 TOMATE 15 KG #_...................... CX
        180 TOMATE ITALIANO 18 KG #_............. CX
0000069 000 ALHO DE SEGUNDA 10KG................. CX           7,00        ISENTO
0002602 000 CEREJA MARRASQUINA(LATA 2,200 KG).... LT          20,00         20,00
0001216 000 INHAME 19KG #_....................... CX         ISENTO        ISENTO
`

const r2Sample = `CÓDIGO      MERCADORIA                            UN NCM        PIS SAIDA      PIS ENTRADA    COFINS SAIDA COFINS ENTRADA
0000100 - DESPESA
0071355 000 CAIXA PLASTICA VERDE                  UNI 39249000 06      0,00    73     0,00    06     0,00    73     0,00
0002231 000 AMEIXA SECA C/ CAROÇO (EMB.100G) #    PT 08132010 06       0,00    73     0,00    06     0,00    73     0,00
0001418 000 AMENDOA DE CAST. CAJU CARAM. CHOCOLAT CX 20060000 06       0,00    73     0,00    06     0,00    73     0,00
0000388 000 TOMATE 20 KG #_                       CX 07020000 06       0,00    56     0,00    06     0,00    56     0,00
0000069 000 ALHO DE SEGUNDA 10KG                  CX 07032090 06       0,00    56     0,00    06     0,00    56     0,00
0002602 000 CEREJA MARRASQUINA(LATA 2,200 KG)     LT 20086010 01       1,65    73     0,00    01     7,60    73     0,00
0000003 000 UVA (KG)                              KG 08061000 06       0,00    56     0,00    06     0,00    56     0,00
`

func TestParseAndPlan(t *testing.T) {
	r1, bad1, err := ParseReport1(strings.NewReader(r1Sample))
	if err != nil || len(bad1) != 0 || len(r1) != 7 {
		t.Fatalf("r1: %d %v %v", len(r1), bad1, err)
	}
	tom := r1[3]
	if tom.Code != "0000388" || tom.Name != "TOMATE 20 KG" || tom.Unit != "CX" || tom.ICMSOut != "ISENTO" || tom.Section != "SETOR ROÇA" ||
		len(tom.Variations) != 2 || tom.Variations[1].Sub != "180" || tom.Variations[1].Name != "TOMATE ITALIANO 18 KG" {
		t.Fatalf("tomate: %+v", tom)
	}
	if r1[2].Name != "AMENDOA DE CAST. CAJU CARAM. CHOCOLAT" || r1[2].Unit != "CX" {
		t.Fatalf("full-width name: %+v", r1[2])
	}
	r2, bad2, err := ParseReport2(strings.NewReader(r2Sample))
	if err != nil || len(bad2) != 0 || len(r2) != 7 || r2["0002602"].PISOutCST != "01" || r2["0002602"].COFINSOutRate != "7,60" {
		t.Fatalf("r2: %+v %v %v", r2, bad2, err)
	}

	p := BuildPlan(r1, r2)
	if len(p.Products) != 6 || len(p.Skipped) != 1 || len(p.OnlyIn2) != 1 {
		t.Fatalf("plan: %d products, %d skipped, %d only in 2", len(p.Products), len(p.Skipped), len(p.OnlyIn2))
	}
	by := map[string]Planned{}
	for _, x := range p.Products {
		by[x.Code] = x
	}
	if x := by["0000388"]; x.Name != "Tomate 20 kg" || x.Category != "vegetable" || x.StockUnit != "box" || x.WeightKg == nil ||
		x.WeightKg.String() != "20" || x.NCM == nil || *x.NCM != "07020000" || !strings.Contains(x.Notes, "180 TOMATE ITALIANO 18 KG") {
		t.Fatalf("tomate planned: %+v", x)
	}
	if x := by["0002231"]; x.Category != "other" || x.StockUnit != "pack" || x.WeightKg.String() != "0.1" || x.Tax.ICMS != "20,00" {
		t.Fatalf("ameixa: %+v", x)
	}
	if x := by["0002602"]; x.Tax.Label() != "ICMS 20% · PIS 1,65% / COFINS 7,60%" || x.StockUnit != "unit" {
		t.Fatalf("cereja: %+v %s", x, x.Tax.Label())
	}
	if x := by["0000069"]; x.Tax.Label() != "ICMS 7% · PIS/COFINS alíquota zero" {
		t.Fatalf("alho: %s", x.Tax.Label())
	}
	issues := map[string]string{}
	for _, i := range p.Issues {
		issues[i.Code] += i.Problem + "|"
	}
	if !strings.Contains(issues["0001216"], "NCM") || !strings.Contains(issues["0002602"], "LT") || !strings.Contains(issues["0001418"], "cortado") {
		t.Fatalf("issues: %v", issues)
	}
}

func TestPrettyName(t *testing.T) {
	cases := map[string]string{
		"AMEIXA SECA C/ CAROÇO (EMB.100G)": "Ameixa Seca c/ Caroço (emb.100g)",
		"TOMATE ITALIANO 18 KG":            "Tomate Italiano 18 kg",
		"OVO BRANCO 30 DUZIA EMBALADO":     "Ovo Branco 30 Duzia Embalado",
		"AMEIXA SECA C/C 10KG":             "Ameixa Seca c/c 10kg",
	}
	for in, want := range cases {
		if got := PrettyName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
