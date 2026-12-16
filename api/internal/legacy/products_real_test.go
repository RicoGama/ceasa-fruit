package legacy

import (
	"os"
	"testing"
)

// LEGACY_R1 / LEGACY_R2: os textos reais (pdftotext -layout), só na máquina de quem tem.
func TestRealReports(t *testing.T) {
	p1, p2 := os.Getenv("LEGACY_R1"), os.Getenv("LEGACY_R2")
	if p1 == "" || p2 == "" {
		t.Skip("LEGACY_R1/LEGACY_R2 not set")
	}
	f1, _ := os.Open(p1)
	f2, _ := os.Open(p2)
	r1, bad1, err := ParseReport1(f1)
	if err != nil {
		t.Fatal(err)
	}
	r2, bad2, err := ParseReport2(f2)
	if err != nil {
		t.Fatal(err)
	}
	vars := 0
	noTax := 0
	for _, p := range r1 {
		vars += len(p.Variations)
		if p.ICMSOut == "" {
			noTax++
		}
	}
	t.Logf("r1: %d products, %d variations, %d without tax, bad %d %q", len(r1), vars, noTax, len(bad1), bad1)
	t.Logf("r2: %d products, bad %d %q", len(r2), len(bad2), bad2)
	units := map[string]int{}
	for _, p := range r1 {
		units[p.Unit]++
	}
	t.Logf("units %v", units)
}

func TestRealPlan(t *testing.T) {
	p1, p2 := os.Getenv("LEGACY_R1"), os.Getenv("LEGACY_R2")
	if p1 == "" || p2 == "" {
		t.Skip("LEGACY_R1/LEGACY_R2 not set")
	}
	f1, _ := os.Open(p1)
	f2, _ := os.Open(p2)
	r1, _, _ := ParseReport1(f1)
	r2, _, _ := ParseReport2(f2)
	p := BuildPlan(r1, r2)
	cats := map[string]int{}
	weights := 0
	for _, x := range p.Products {
		cats[x.Category]++
		if x.WeightKg != nil {
			weights++
		}
	}
	t.Logf("import %d, skipped %d, issues %d, only in r2 %d, cats %v, with weight %d", len(p.Products), len(p.Skipped), len(p.Issues), len(p.OnlyIn2), cats, weights)
	for k, n := range p.TaxCombos {
		t.Logf("tax %-50s %d", k.Label(), n)
	}
	probs := map[string]int{}
	for _, i := range p.Issues {
		probs[i.Problem[:min(30, len(i.Problem))]]++
	}
	t.Logf("issues %v", probs)
	for _, x := range p.Products[:8] {
		w := ""
		if x.WeightKg != nil {
			w = x.WeightKg.String()
		}
		t.Logf("%s | %s | %s | %s | %s kg", x.Code, x.Name, x.Category, x.StockUnit, w)
	}
}

func TestRealParties(t *testing.T) {
	p1, p2 := os.Getenv("LEGACY_C1"), os.Getenv("LEGACY_C2")
	if p1 == "" || p2 == "" {
		t.Skip("LEGACY_C1/LEGACY_C2 not set")
	}
	l1, err := PDFLines(p1)
	if err != nil {
		t.Fatal(err)
	}
	l2, err := PDFLines(p2)
	if err != nil {
		t.Fatal(err)
	}
	d := ParseDetail(l1)
	tr := ParseTerms(l2)
	p := BuildPartyPlan(d, tr)
	why := map[string]int{}
	for _, s := range p.Skipped {
		why[s.Problem[:min(25, len(s.Problem))]]++
	}
	iss := map[string]int{}
	for _, s := range p.Issues {
		iss[s.Problem[:min(25, len(s.Problem))]]++
	}
	t.Logf("detail %d, terms %d, parties %d, skipped %v, issues %v", len(d), len(tr), len(p.Parties), why, iss)
	cities := 0
	inactive := 0
	types := map[string]int{}
	for _, x := range p.Parties {
		if x.City != "" {
			cities++
		}
		if x.Inactive {
			inactive++
		}
		types[x.CustomerType]++
	}
	t.Logf("with city %d, inactive %d, types %v, prazos %v", cities, inactive, types, p.Prazos)
	for _, x := range p.Parties[:6] {
		t.Logf("%+v", x)
	}
}
