// Package legacy lê os relatórios do sistema antigo para o cadastro inicial.
// O sistema atual só exporta PDF (relatório de impressora, colunas de largura
// fixa); o texto sai com `pdftotext -layout`, e aqui cada linha vira dado.
//
// Relatório de mercadorias 1 ("ALIQUOTAS DE ICMS: COMPLETO - ATIVAS"):
//
//	0000010 - FRUTAS SECAS                                       (grupo)
//	0002231 000 AMEIXA SECA C/ CAROÇO (EMB.100G) #... PT   20,00   20,00
//	        010 AMENDOA TORRADA SALGADA.............. CX          (variação)
//
// Relatório 2 ("ALIQUOTAS DE ICMS: COMPLETO", ativos e inativos):
//
//	0002231 000 AMEIXA SECA C/ CAROÇO (EMB.100G) #    PT 08132010 06 0,00 73 0,00 06 0,00 73 0,00
//	            (NCM, PIS saída CST/alíquota, PIS entrada, COFINS saída, COFINS entrada)
package legacy

import (
	"bufio"
	"io"
	"regexp"
	"strings"
)

// Report1Product: um produto ativo com ICMS e variações.
type Report1Product struct {
	Line       int
	Code       string
	Name       string
	Unit       string
	ICMSOut    string // "ISENTO" ou "20,00"
	ICMSIn     string
	Section    string // "FRUTAS SECAS", "SETOR DIRCEU"...
	SectionID  string // "0000010"
	Variations []Variation
}

// Variation: outra embalagem do mesmo produto (subcódigo).
type Variation struct {
	Sub  string // "015"
	Name string
	Unit string
}

// Report2Product: NCM, PIS e COFINS de um produto.
type Report2Product struct {
	Line          int
	Code          string
	Name          string
	Unit          string
	NCM           string
	Section       string
	PISOutCST     string
	PISOutRate    string
	PISInCST      string
	COFINSOutCST  string
	COFINSOutRate string
	COFINSInCST   string
}

var (
	sectionRe = regexp.MustCompile(`^(\d{7}) - (.+?)\s*$`)
	r1Re      = regexp.MustCompile(`^([0-9A-Z\]]{7}) 000 (.*?)\.*\s+(\S+)\s+(ISENTO|[\d.,]+)\s+(ISENTO|[\d.,]+)\s*$`)
	r1NoTax   = regexp.MustCompile(`^([0-9A-Z\]]{7}) 000 (.*?)\.*\s+(\S+)\s*$`)
	varRe     = regexp.MustCompile(`^\s{4,}(\d{3}) (.*?)\.*\s+(\S+)\s*$`)
	r2Re      = regexp.MustCompile(`^([0-9A-Z\]]{7}) 000 (.*?)\s+(\S+) (\d{8}) (\d{2})\s+([\d,]+)\s+(\d{2})\s+([\d,]+)\s+(\d{2})\s+([\d,]+)\s+(\d{2})\s+([\d,]+)\s*$`)
)

// ParseReport1 lê o texto do relatório 1. Linhas que parecem produto mas não
// casam com o formato voltam em bad (vão para a conferência).
func ParseReport1(r io.Reader) (products []Report1Product, bad []string, err error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	var section, sectionID string
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimRight(sc.Text(), " \t")
		if m := sectionRe.FindStringSubmatch(line); m != nil {
			sectionID, section = m[1], m[2]
			continue
		}
		if m := r1Re.FindStringSubmatch(line); m != nil {
			products = append(products, Report1Product{Line: n, Code: m[1], Name: cleanName(m[2]), Unit: m[3], ICMSOut: m[4], ICMSIn: m[5], Section: section, SectionID: sectionID})
			continue
		}
		if m := varRe.FindStringSubmatch(line); m != nil && len(products) > 0 {
			p := &products[len(products)-1]
			p.Variations = append(p.Variations, Variation{Sub: m[1], Name: cleanName(m[2]), Unit: m[3]})
			continue
		}
		if m := r1NoTax.FindStringSubmatch(line); m != nil {
			// Produto sem a alíquota impressa: entra, a conferência acusa.
			products = append(products, Report1Product{Line: n, Code: m[1], Name: cleanName(m[2]), Unit: m[3], Section: section, SectionID: sectionID})
			continue
		}
		if looksLikeProduct(line) {
			bad = append(bad, line)
		}
	}
	return products, bad, sc.Err()
}

// ParseReport2 lê o texto do relatório 2.
func ParseReport2(r io.Reader) (map[string]Report2Product, []string, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	out := map[string]Report2Product{}
	var bad []string
	var section string
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimRight(sc.Text(), " \t")
		if m := sectionRe.FindStringSubmatch(line); m != nil {
			section = m[2]
			continue
		}
		if m := r2Re.FindStringSubmatch(line); m != nil {
			out[m[1]] = Report2Product{Line: n, Code: m[1], Name: cleanName(m[2]), Unit: m[3], NCM: m[4], Section: section,
				PISOutCST: m[5], PISOutRate: m[6], PISInCST: m[7], COFINSOutCST: m[9], COFINSOutRate: m[10], COFINSInCST: m[11]}
			continue
		}
		if looksLikeProduct(line) {
			bad = append(bad, line)
		}
	}
	return out, bad, sc.Err()
}

var productStart = regexp.MustCompile(`^[0-9A-Z\]]{7} 000 `)

func looksLikeProduct(line string) bool { return productStart.MatchString(line) }

// cleanName tira os pontos de preenchimento e as marcas do sistema antigo
// ("#", "_") do fim do nome.
func cleanName(s string) string {
	s = strings.TrimSpace(s)
	for {
		t := strings.TrimRight(s, ". #_")
		t = strings.TrimSpace(t)
		if t == s {
			return s
		}
		s = t
	}
}
