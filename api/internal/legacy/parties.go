package legacy

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/RicoGama/ceasa-fruit/api/internal/document"
)

// Relatório de prazos ("RELACAO DE CLIENTES" com MARCA, RAZÃO SOCIAL,
// FANTASIA, uma coluna sem título e PRAZO), em colunas fixas:
//
//	MARCA           RAZÃO SOCIAL                             FANTASIA               PRAZO
//	10/16 (VISI) OK FRUTICOLA VISI LTDA                      10/16 (VISI) OK    D      30
//
// Relatório de clientes (o mesmo cadastro, na mesma ordem, com contato e
// endereço):
//
//	10 CATETE       SUPERMERCADO E PADARIA PALACIO DO CATETE 10 CATETE       10
//	TELEFONES: 2138902139
//	CNPJ: 01001950000101     INSC: 85643290       46.39-7-01
//	R DO CATETE                              112        LOJA A
//	CATETE               RIO DE JANEIRO      RJ 22220000

// TermRow: uma linha do relatório de prazos.
type TermRow struct {
	Marca, Razao, Fantasia, Code string
	Prazo                        int
}

// DetailRow: um cadastro do relatório de clientes.
type DetailRow struct {
	Line                       int
	Marca, Razao, Fantasia     string
	Prazo                      int
	Phones                     []string
	Document, IE, CNAE         string
	Street, Number, Complement string
	District, City, UF, CEP    string
}

var (
	trailingNum = regexp.MustCompile(`\s(\d{1,3})\s*$`)
	headerLine  = regexp.MustCompile(`(Pagina:\d+|^=+$|^-+$|^FRUTICOLA IRMAOS|^RELACAO DE|^MARCA\s+RAZÃO)`)
	ufCEP       = regexp.MustCompile(`^[A-Z]{2}(\s+\d{8})?$`)
	phoneRe     = regexp.MustCompile(`\d{8,13}`)
)

func isHeader(l string) bool { return headerLine.MatchString(strings.TrimSpace(l)) }

// ParseTerms lê o relatório de prazos.
func ParseTerms(lines []string) []TermRow {
	var out []TermRow
	for _, l := range lines {
		if strings.TrimSpace(l) == "" || isHeader(l) {
			continue
		}
		m := trailingNum.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		p, _ := strconv.Atoi(m[1])
		out = append(out, TermRow{
			Marca: cut(l, 0, 16), Razao: cut(l, 16, 57), Fantasia: cut(l, 57, 75), Code: cut(l, 75, 80), Prazo: p,
		})
	}
	return out
}

// ParseDetail lê o relatório de clientes. Um cadastro começa na linha
// seguida de "TELEFONES:"; as linhas até o próximo são contato e endereço.
func ParseDetail(lines []string) []DetailRow {
	var clean []string
	for _, l := range lines {
		if !isHeader(l) {
			clean = append(clean, l)
		}
	}
	var out []DetailRow
	for i := 0; i < len(clean); i++ {
		if i+1 >= len(clean) || !strings.HasPrefix(clean[i+1], "TELEFONES:") {
			continue
		}
		l := clean[i]
		d := DetailRow{Line: i + 1, Marca: cut(l, 0, 16), Razao: cut(l, 16, 57), Fantasia: cut(l, 57, 72)}
		if m := trailingNum.FindStringSubmatch(l); m != nil {
			d.Prazo, _ = strconv.Atoi(m[1])
		}
		d.Phones = phoneRe.FindAllString(strings.TrimPrefix(clean[i+1], "TELEFONES:"), -1)
		j := i + 2
		if j < len(clean) && strings.HasPrefix(clean[j], "CNPJ:") {
			c := clean[j]
			d.Document = cut(c, 5, 25)
			d.IE = cut(c, 31, 46)
			if f := strings.Fields(cut(c, 46, -1)); len(f) > 0 {
				d.CNAE = f[0]
			}
			j++
		}
		// Até duas linhas de endereço, antes do próximo cadastro.
		for k := 0; k < 2 && j < len(clean); k, j = k+1, j+1 {
			if j+1 < len(clean) && strings.HasPrefix(clean[j+1], "TELEFONES:") {
				break // é o próximo cadastro
			}
			a := clean[j]
			if strings.TrimSpace(a) == "" {
				continue
			}
			if ufCEP.MatchString(cut(a, 41, -1)) || (cut(a, 21, 41) != "" && cut(a, 41, 43) != "" && len(cut(a, 41, 43)) == 2) {
				d.District, d.City = cut(a, 0, 21), cut(a, 21, 41)
				d.UF, d.CEP = cut(a, 41, 43), cut(a, 44, 52)
				continue
			}
			d.Street, d.Number, d.Complement = cut(a, 0, 41), cut(a, 41, 52), cut(a, 52, -1)
		}
		out = append(out, d)
	}
	return out
}

// --- Plano ---------------------------------------------------------------------------

// PartyPlanned: um cliente como vai entrar (CPF/CNPJ único).
type PartyPlanned struct {
	Document     string
	PersonType   string // individual, company
	LegalName    string
	TradeName    string
	IE           string
	Taxpayer     string // taxpayer, exempt, non_taxpayer
	Phone        string
	Street       string
	Number       string
	Complement   string
	District     string
	City, UF     string
	CEP          string
	Prazo        int
	Inactive     bool
	CustomerType string
	// Fornecedor: o relatório não diz; marca quem tem sinal forte (fora do RJ,
	// CNAE agrícola, nome de produtor). Vazio = só cliente.
	SupplierReason string
	SupplierType   string
	Notes          string
	Marcas         []string
}

// PartyPlan: o que o importador de clientes vai fazer.
type PartyPlan struct {
	Parties []PartyPlanned
	Skipped []Issue
	Issues  []Issue
	Total   int
	Prazos  map[int]int
	Chains  int // redes: grupos de CNPJs com a mesma raiz
	// Suppliers: quantos foram marcados também como fornecedor, por motivo.
	Suppliers map[string]int
}

var internalAccount = regexp.MustCompile(`\b(AVARIA|BONIFIC\w*|ACERTO|DEVOLU\w*|DESCONTO|COMISS\w*|QUEBRA|DOACAO|DOAÇÃO|PERDA)\b`)

// BuildPartyPlan junta os dois relatórios (pela ordem, conferindo a marca) e
// monta os clientes: só CPF/CNPJ válido, um cadastro por documento.
func BuildPartyPlan(detail []DetailRow, terms []TermRow) *PartyPlan {
	p := &PartyPlan{Total: len(detail), Prazos: map[int]int{}, Suppliers: map[string]int{}}
	aligned := len(terms) == len(detail)
	if !aligned && len(terms) > 0 {
		p.Issues = append(p.Issues, Issue{Problem: fmt.Sprintf("os relatórios têm quantidades diferentes (%d × %d): a fantasia e o código vêm só do relatório de clientes", len(detail), len(terms))})
	}
	byDoc := map[string][]int{}
	var order []string
	for i, d := range detail {
		name := d.Marca + " " + d.Razao
		code := ""
		if aligned {
			t := terms[i]
			if t.Marca != d.Marca {
				p.Issues = append(p.Issues, Issue{Code: d.Marca, Name: d.Razao, Problem: fmt.Sprintf("marca diferente entre os relatórios (%s × %s)", d.Marca, t.Marca)})
			} else {
				if t.Fantasia != "" {
					detail[i].Fantasia = t.Fantasia
				}
				code = t.Code
			}
		}
		skip := func(why string) { p.Skipped = append(p.Skipped, Issue{Code: d.Marca, Name: d.Razao, Problem: why}) }
		switch {
		case code == "Q" || internalAccount.MatchString(strings.ToUpper(name)):
			skip("conta interna (avaria, bonificação, acerto, devolução...)")
			continue
		}
		doc := document.Normalize(d.Document)
		if doc == "" {
			why := "sem CPF/CNPJ"
			if strings.Contains(strings.ToUpper(name), "VISTA") {
				why = "conta à vista do balcão (sem CPF/CNPJ)"
			}
			skip(why)
			continue
		}
		if !document.IsValid(doc) {
			skip(fmt.Sprintf("CPF/CNPJ inválido (%s)", d.Document))
			continue
		}
		if _, ok := byDoc[doc]; !ok {
			order = append(order, doc)
		}
		byDoc[doc] = append(byDoc[doc], i)
	}

	codes := map[int]string{}
	if aligned {
		for i, t := range terms {
			codes[i] = t.Code
		}
	}
	for _, doc := range order {
		idx := byDoc[doc]
		// O cadastro mais completo (endereço, telefone) é a base.
		best := idx[0]
		score := func(d DetailRow) int {
			s := 0
			if d.CEP != "" {
				s += 4
			}
			if d.Street != "" {
				s += 2
			}
			if len(d.Phones) > 0 {
				s++
			}
			if !strings.Contains(strings.ToUpper(d.Marca+d.Razao), "INATIVO") {
				s += 8
			}
			return s
		}
		for _, i := range idx[1:] {
			if score(detail[i]) > score(detail[best]) {
				best = i
			}
		}
		d := detail[best]
		pp := PartyPlanned{Document: doc, LegalName: strings.Join(strings.Fields(d.Razao), " "), Prazo: d.Prazo}
		if pp.LegalName == "" {
			pp.LegalName = d.Marca
		}
		pp.PersonType = "company"
		if len(doc) == 11 {
			pp.PersonType = "individual"
		}
		trade := d.Fantasia
		if trade == "" || strings.EqualFold(trade, pp.LegalName) {
			trade = d.Marca
		}
		if !strings.EqualFold(trade, pp.LegalName) {
			pp.TradeName = trade
		}
		ie := strings.ToUpper(strings.TrimSpace(d.IE))
		switch {
		case ie == "ISENTO":
			pp.Taxpayer = "exempt"
		case regexp.MustCompile(`\d`).MatchString(ie):
			pp.IE = regexp.MustCompile(`[^0-9A-Z]`).ReplaceAllString(ie, "")
			pp.Taxpayer = "taxpayer"
		default:
			pp.Taxpayer = "non_taxpayer"
		}
		var extraPhones []string
		for _, ph := range d.Phones {
			if (len(ph) == 10 || len(ph) == 11) && pp.Phone == "" {
				pp.Phone = ph
			} else {
				extraPhones = append(extraPhones, ph)
			}
		}
		pp.Street, pp.Number, pp.Complement = d.Street, strings.TrimLeft(d.Number, "0"), d.Complement
		if pp.Number == "" && d.Number != "" {
			pp.Number = d.Number
		}
		pp.District, pp.City, pp.UF = d.District, d.City, d.UF
		if regexp.MustCompile(`^\d{8}$`).MatchString(d.CEP) {
			pp.CEP = d.CEP
		}
		pp.CustomerType = customerType(pp.LegalName + " " + pp.TradeName)

		// Apelidos, prazos e códigos de todos os cadastros com o mesmo documento.
		var marcas, codesSeen []string
		prazos := map[int]bool{}
		inactive := true
		for _, i := range idx {
			x := detail[i]
			marcas = append(marcas, x.Marca)
			prazos[x.Prazo] = true
			if c := codes[i]; c != "" {
				codesSeen = append(codesSeen, c)
			}
			if !strings.Contains(strings.ToUpper(x.Marca+" "+x.Razao), "INATIVO") {
				inactive = false
			}
		}
		pp.Inactive = inactive
		pp.Marcas = uniq(marcas)
		if len(idx) > 1 {
			p.Issues = append(p.Issues, Issue{Code: doc, Name: pp.LegalName, Problem: fmt.Sprintf("%d cadastros com o mesmo CPF/CNPJ juntados: %s", len(idx), strings.Join(pp.Marcas, ", "))})
			if len(prazos) > 1 {
				p.Issues = append(p.Issues, Issue{Code: doc, Name: pp.LegalName, Problem: fmt.Sprintf("prazos diferentes entre os cadastros juntados (ficou %d dias, do mais completo)", pp.Prazo)})
			}
		}
		if pp.CEP == "" {
			p.Issues = append(p.Issues, Issue{Code: doc, Name: pp.LegalName, Problem: "sem endereço com CEP"})
		}

		var notes []string
		notes = append(notes, "Sistema antigo: "+strings.Join(pp.Marcas, ", ")+".")
		if cs := uniq(codesSeen); len(cs) > 0 {
			notes = append(notes, "Código (coluna sem título): "+strings.Join(cs, ", ")+".")
		}
		if d.CNAE != "" {
			notes = append(notes, "CNAE: "+d.CNAE+".")
		}
		if len(extraPhones) > 0 {
			notes = append(notes, "Outros telefones: "+strings.Join(extraPhones, ", ")+".")
		}
		pp.Notes = strings.Join(notes, " ")
		pp.SupplierReason, pp.SupplierType = supplierOf(pp, d.CNAE)
		if pp.SupplierReason != "" {
			p.Suppliers[pp.SupplierReason]++
			p.Issues = append(p.Issues, Issue{Code: doc, Name: pp.LegalName,
				Problem: "marcado também como fornecedor (" + pp.SupplierReason + "): desmarcar na tela se for só cliente"})
		}
		p.Prazos[pp.Prazo]++
		p.Parties = append(p.Parties, pp)
	}
	// Redes: CNPJs com a mesma raiz (8 primeiros dígitos) são matriz e filiais.
	roots := map[string][]int{}
	for i, x := range p.Parties {
		if x.PersonType == "company" {
			roots[x.Document[:8]] = append(roots[x.Document[:8]], i)
		}
	}
	for root, idx := range roots {
		if len(idx) < 2 {
			continue
		}
		p.Chains++
		for _, i := range idx {
			x := p.Parties[i]
			p.Issues = append(p.Issues, Issue{Code: x.Document, Name: x.LegalName + " (" + strings.Join(x.Marcas, ", ") + ")",
				Problem: fmt.Sprintf("loja de uma rede: %d CNPJs com a raiz %s; se pedem por mapa, ligar as lojas à rede (aba Lojas do cliente)", len(idx), root)})
		}
	}
	sort.SliceStable(p.Issues, func(a, b int) bool { return p.Issues[a].Name < p.Issues[b].Name })
	return p
}

var (
	producerName = regexp.MustCompile(`\b(SITIO|SÍTIO|FAZENDA|CHACARA|CHÁCARA|PRODUTOR\w*|AGRICOLA|AGRÍCOLA|AGROPECUARIA|AGROPECUÁRIA|AGRO|COOPERATIVA|COOP)\b`)
	coopName     = regexp.MustCompile(`\b(COOPERATIVA|COOP)\b`)
	agroCNAE     = regexp.MustCompile(`^0[123]`)
)

// supplierOf: por que este cadastro parece fornecedor (vazio = não parece) e
// o tipo. A empresa vende para o Rio e compra de fora: quem é de outro estado
// quase sempre é fornecedor.
func supplierOf(pp PartyPlanned, cnae string) (reason, kind string) {
	name := strings.ToUpper(pp.LegalName + " " + pp.TradeName)
	agro := agroCNAE.MatchString(cnae)
	switch {
	case agro:
		reason = "CNAE agrícola"
	case producerName.MatchString(name):
		reason = "nome de produtor"
	case pp.UF != "" && pp.UF != "RJ":
		reason = "fora do RJ (" + pp.UF + ")"
	default:
		return "", ""
	}
	switch {
	case coopName.MatchString(name):
		kind = "cooperative"
	case agro || pp.PersonType == "individual" || producerName.MatchString(name):
		kind = "producer"
	default:
		kind = "wholesaler"
	}
	return reason, kind
}

func customerType(name string) string {
	n := strings.ToUpper(name)
	switch {
	case regexp.MustCompile(`\b(SUPERMERCADO|SUPERMERCADOS|SUPERMARKET|HIPERMERCADO|ATACAD\w*|MERCADO|MINIMERCADO|MINI MERCADO)\b`).MatchString(n):
		return "supermarket"
	case regexp.MustCompile(`\b(RESTAURANTE|LANCHONETE|BAR|PIZZARIA|CHURRASCARIA|BUFFET|PADARIA|HOTEL|COZINHA)\b`).MatchString(n):
		return "restaurant"
	case regexp.MustCompile(`\b(DISTRIBUIDORA|ATACADISTA|FRUTICOLA|COMERCIO DE FRUTAS)\b`).MatchString(n):
		return "wholesaler"
	case regexp.MustCompile(`\b(HORTIFRUTI|HORTIFRUTIGRANJEIRO\w*|SACOLAO|SACOLÃO|QUITANDA|FRUTAS|LEGUMES|VERDURAS)\b`).MatchString(n):
		return "retailer"
	}
	return "retailer"
}

func uniq(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range s {
		x = strings.TrimSpace(x)
		if x == "" || seen[x] {
			continue
		}
		seen[x] = true
		out = append(out, x)
	}
	sort.Strings(out)
	return out
}
