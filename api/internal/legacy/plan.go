package legacy

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// Grupos do sistema antigo que não são produto: quebra de mercado é a
// contabilização da perda (aqui a perda é uma movimentação do lote) e
// despesa são caixas e materiais.
var skipSections = map[string]string{
	"0000005": "quebra de mercado (a perda aqui é movimentação do lote)",
	"0000100": "despesa (caixas e materiais, não é mercadoria)",
}

// Planned: um produto como vai entrar.
type Planned struct {
	Code         string
	LegacyName   string
	Name         string
	Section      string
	Category     string // fruit, vegetable, leafy, egg, other
	StockUnit    string // box, kg, unit, dozen, bag, bunch, tray, pack
	WeightKg     *quantity.Quantity
	NCM          *string
	Tax          TaxKey
	Variations   []Variation
	Notes        string
	SellsByWeigh bool
}

// TaxKey: o tratamento fiscal de saída como o sistema antigo informa.
type TaxKey struct {
	ICMS       string // "ISENTO" ou a alíquota ("20,00")
	PISCST     string
	PISRate    string
	COFINSCST  string
	COFINSRate string
}

// Label: o nome do grupo fiscal deste tratamento.
func (k TaxKey) Label() string {
	icms := "ICMS isento"
	if k.ICMS != "ISENTO" {
		icms = "ICMS " + strings.TrimSuffix(strings.TrimSuffix(k.ICMS, "0"), ",0") + "%"
	}
	pc := fmt.Sprintf("PIS/COFINS CST %s", k.PISCST)
	if k.PISCST == "06" && k.COFINSCST == "06" {
		pc = "PIS/COFINS alíquota zero"
	} else if k.PISRate != "0,00" || k.COFINSRate != "0,00" {
		pc = fmt.Sprintf("PIS %s%% / COFINS %s%%", k.PISRate, k.COFINSRate)
	}
	return icms + " · " + pc
}

// Issue: algo para alguém conferir.
type Issue struct {
	Code    string
	Name    string
	Problem string
}

// Plan: o que o importador vai fazer.
type Plan struct {
	Products  []Planned
	Skipped   []Issue // fora de propósito (quebra, despesa)
	Issues    []Issue // entram, mas precisam de conferência
	OnlyIn2   []Issue // estão só no relatório 2 (provavelmente desativados)
	TaxCombos map[TaxKey]int
}

var unitMap = map[string]string{
	"CX": "box", "KG": "kg", "UN": "unit", "UNI": "unit", "UND": "unit", "UN1": "unit",
	"PT": "pack", "PCT": "pack", "PQ": "pack", "BJ": "tray", "BJA": "tray", "BDJ": "tray",
	"SC": "bag", "DZ": "dozen", "MÇ": "bunch", "MC": "bunch", "MO": "bunch",
}

// BuildPlan cruza os dois relatórios: os ativos do 1, com NCM e PIS/COFINS do 2.
func BuildPlan(r1 []Report1Product, r2 map[string]Report2Product) *Plan {
	p := &Plan{TaxCombos: map[TaxKey]int{}}
	seen := map[string]bool{}
	for _, a := range r1 {
		seen[a.Code] = true
		if why, ok := skipSections[a.SectionID]; ok {
			p.Skipped = append(p.Skipped, Issue{a.Code, a.Name, why})
			continue
		}
		issue := func(msg string) { p.Issues = append(p.Issues, Issue{a.Code, a.Name, msg}) }
		pl := Planned{Code: a.Code, LegacyName: a.Name, Name: PrettyName(a.Name), Section: titleSection(a.Section), Variations: a.Variations}
		if !regexp.MustCompile(`^[0-9A-Z]{7}$`).MatchString(a.Code) {
			issue("código com caractere estranho no relatório (" + a.Code + "); confira o código")
		}
		unit, ok := unitMap[strings.ToUpper(a.Unit)]
		if !ok {
			unit = "unit"
			issue(fmt.Sprintf("unidade %q não tem equivalente: entrou como unidade", a.Unit))
		}
		pl.StockUnit = unit
		pl.Category = categoryOf(a.SectionID, a.Section, a.Name)
		if w := weightKg(a.Name); w != nil && unit != "kg" && unit != "unit" {
			pl.WeightKg = w
		}
		if unit == "kg" {
			pl.SellsByWeigh = true
		}
		b, ok := r2[a.Code]
		switch {
		case !ok:
			issue("não está no relatório com NCM: sem NCM e sem PIS/COFINS")
		default:
			if b.NCM != "00000000" {
				ncm := b.NCM
				pl.NCM = &ncm
			} else {
				issue("NCM 00000000 no sistema antigo")
			}
			if !strings.EqualFold(b.Unit, a.Unit) {
				issue(fmt.Sprintf("unidade diferente nos relatórios (%s × %s)", a.Unit, b.Unit))
			}
		}
		if a.ICMSOut != "" && ok {
			pl.Tax = TaxKey{ICMS: a.ICMSOut, PISCST: b.PISOutCST, PISRate: b.PISOutRate, COFINSCST: b.COFINSOutCST, COFINSRate: b.COFINSOutRate}
			p.TaxCombos[pl.Tax]++
		} else if a.ICMSOut == "" {
			issue("sem alíquota de ICMS no relatório")
		}
		if len([]rune(a.Name)) >= 37 {
			issue("nome possivelmente cortado no sistema antigo: confira")
		}
		var notes []string
		notes = append(notes, fmt.Sprintf("Sistema antigo: %s %s (%s).", a.Code, a.Name, titleSection(a.Section)))
		if len(a.Variations) > 0 {
			var vs []string
			for _, v := range a.Variations {
				vs = append(vs, v.Sub+" "+v.Name)
			}
			notes = append(notes, "Variações no sistema antigo: "+strings.Join(vs, "; ")+".")
		}
		pl.Notes = strings.Join(notes, " ")
		p.Products = append(p.Products, pl)
	}
	for code, b := range r2 {
		if !seen[code] {
			p.OnlyIn2 = append(p.OnlyIn2, Issue{code, b.Name, "só no relatório completo (provavelmente desativado): não entra"})
		}
	}
	sort.Slice(p.OnlyIn2, func(i, j int) bool { return p.OnlyIn2[i].Code < p.OnlyIn2[j].Code })
	return p
}

// --- Categorias --------------------------------------------------------------------

var (
	vegetables = words("ABOBORA ABÓBORA ABOBRINHA AIPIM ALHO BATATA BERINJELA BETERRABA CEBOLA CENOURA CHUCHU ERVILHA INHAME JILO JILÓ " +
		"MANDIOCA MANDIOQUINHA MAXIXE MILHO PEPINO PIMENTAO PIMENTÃO PIMENTA QUIABO TOMATE VAGEM GENGIBRE CARA CARÁ NABO RABANETE " +
		"COGUMELO CHAMPIGNON ASPARGO ALCACHOFRA")
	leafy = words("ALFACE COUVE RUCULA RÚCULA AGRIAO AGRIÃO ESPINAFRE REPOLHO BROCOLIS BRÓCOLIS SALSA CEBOLINHA CHEIRO HORTELA HORTELÃ " +
		"MANJERICAO MANJERICÃO ACELGA ESCAROLA CHICORIA CHICÓRIA ALHO-PORO ALHO-PORÓ COENTRO")
	otherSections = map[string]bool{"0000010": true, "0000016": true, "0000017": true, "0000015": true} // frutas secas, flores, caixinha, laticínios
)

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

func categoryOf(sectionID, section, name string) string {
	if sectionID == "0000006" || strings.HasPrefix(strings.ToUpper(name), "OVO") {
		return "egg"
	}
	if otherSections[sectionID] {
		return "other"
	}
	first := strings.ToUpper(strings.Fields(name + " x")[0])
	switch {
	case leafy[first]:
		return "leafy"
	case vegetables[first]:
		return "vegetable"
	}
	return "fruit"
}

// --- Peso da embalagem pelo nome ------------------------------------------------------

var (
	kgRe = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*KG\b`)
	gRe  = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(?:G|GR|GRS)\b`)
)

// weightKg: o peso da embalagem escrito no nome ("TOMATE 18 KG" = 18;
// "AVELA 12.500G" = 12,5; "AMENDOA 22.680 KG" = 22,68). nil se não tiver.
func weightKg(name string) *quantity.Quantity {
	if m := kgRe.FindStringSubmatch(name); m != nil {
		return parseWeight(m[1], 1)
	}
	if m := gRe.FindStringSubmatch(name); m != nil {
		return parseWeight(m[1], 1000)
	}
	return nil
}

func parseWeight(s string, div float64) *quantity.Quantity {
	s = strings.ReplaceAll(s, ",", ".")
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 {
		return nil
	}
	// "22.680 KG" é 22,68 (o ponto é decimal); "12.500G" é 12.500 g.
	f /= div
	if f <= 0 || f > 1000 {
		return nil
	}
	q, err := quantity.Parse(strconv.FormatFloat(f, 'f', 3, 64))
	if err != nil {
		return nil
	}
	return &q
}

// --- Nomes ----------------------------------------------------------------------------

var lowerWords = words("de da do das dos e com sem p/ c/ s/ c/c s/c em para kg g gr un cx")

// PrettyName: "AMEIXA SECA C/ CAROÇO (EMB.100G)" → "Ameixa Seca c/ Caroço (Emb.100g)".
// Medidas ficam como "10 kg", "200 g".
func PrettyName(s string) string {
	fields := strings.Fields(s)
	for i, w := range fields {
		lw := strings.ToLower(w)
		switch {
		case i > 0 && lowerWords[lw]:
			fields[i] = lw
		case hasDigit(w):
			fields[i] = strings.ToLower(w)
		default:
			fields[i] = capitalize(lw)
		}
	}
	return strings.Join(fields, " ")
}

func capitalize(s string) string {
	r := []rune(s)
	for i, c := range r {
		if unicode.IsLetter(c) {
			r[i] = unicode.ToUpper(c)
			break
		}
	}
	return string(r)
}

func hasDigit(s string) bool {
	return strings.IndexFunc(s, unicode.IsDigit) >= 0
}

func titleSection(s string) string {
	if s == "" {
		return "sem grupo"
	}
	return PrettyName(s)
}
