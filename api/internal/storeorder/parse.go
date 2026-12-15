package storeorder

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// ParsedMap: o que a planilha do mapa traz.
type ParsedMap struct {
	Stores   []ParsedStore
	Lines    []ParsedLine
	Warnings []string
}

// ParsedStore: uma coluna de loja.
type ParsedStore struct {
	Code string // o número da loja na rede (linha acima do nome), ou o nome
	Name string
}

// ParsedLine: uma linha de produto.
type ParsedLine struct {
	Row         int // linha na planilha (para mensagens)
	Code        string
	Description string
	Pack        string            // como veio ("20", "24X1")
	Factor      quantity.Quantity // unidades do cliente por embalagem (20, 24); 1 sem embalagem
	Price       money.Money       // por unidade do cliente
	Quantities  []quantity.Quantity
}

// ErrLayout: não achou o cabeçalho do mapa.
var ErrLayout = errors.New("map header not found")

var (
	packRe   = regexp.MustCompile(`^\s*(\d+(?:[.,]\d+)?)\s*(?:[xX]\s*\d+)?\s*$`)
	headerRe = regexp.MustCompile(`^(c[oó]d(igo)?\.?|cod\.? ?prod(uto)?)$`)
)

// ParseMap entende a grade "produto × loja" no formato mais comum dos mapas
// de rede: uma linha de cabeçalho com COD, a descrição, a embalagem, o preço
// (CUSTO/PREÇO/VALOR), as lojas e TOTAL; o número de cada loja na linha de
// cima; depois uma linha por produto.
func ParseMap(rows [][]string) (*ParsedMap, error) {
	cell := func(r, c int) string {
		if r < 0 || r >= len(rows) || c < 0 || c >= len(rows[r]) {
			return ""
		}
		return strings.TrimSpace(rows[r][c])
	}
	// Cabeçalho: a linha com "COD".
	head, codeCol := -1, -1
	for r := 0; r < len(rows) && r < 50 && head < 0; r++ {
		for c := range rows[r] {
			if headerRe.MatchString(strings.ToLower(cell(r, c))) {
				head, codeCol = r, c
				break
			}
		}
	}
	if head < 0 {
		return nil, ErrLayout
	}
	// Preço e lojas: a coluna de preço é a primeira depois do código com
	// CUSTO/PREÇO/VALOR; as lojas vêm depois dela até TOTAL.
	width := 0
	for r := head - 1; r <= head+40 && r < len(rows); r++ {
		if r >= 0 && len(rows[r]) > width {
			width = len(rows[r])
		}
	}
	priceCol := -1
	for c := codeCol + 1; c < width; c++ {
		h := strings.ToLower(fold(cell(head, c)))
		if strings.Contains(h, "custo") || strings.Contains(h, "preco") || strings.Contains(h, "valor") || h == "vlr" || h == "r$" {
			priceCol = c
			break
		}
	}
	if priceCol < 0 {
		return nil, ErrLayout
	}
	var storeCols []int
	out := &ParsedMap{}
	for c := priceCol + 1; c < width; c++ {
		name := cell(head, c)
		if name == "" {
			continue
		}
		if strings.EqualFold(fold(name), "total") {
			break
		}
		code := cell(head-1, c)
		if code == "" {
			code = name
		}
		storeCols = append(storeCols, c)
		out.Stores = append(out.Stores, ParsedStore{Code: trimNumber(code), Name: name})
	}
	if len(storeCols) == 0 {
		return nil, ErrLayout
	}

	// Descrição e embalagem: entre o código e o preço. Descrição = a coluna
	// com mais texto; embalagem = a com mais valores do tipo "20" / "24X1".
	first := head + 1
	last := min(len(rows), first+500)
	descCol, packCol := -1, -1
	bestText, bestPack := 0, 0
	for c := codeCol + 1; c < priceCol; c++ {
		text, pack := 0, 0
		for r := first; r < last; r++ {
			v := cell(r, c)
			if v == "" {
				continue
			}
			if packRe.MatchString(v) {
				pack++
			} else {
				text++
			}
		}
		if text > bestText {
			descCol, bestText = c, text
		}
		if pack > bestPack {
			packCol, bestPack = c, pack
		}
	}

	blank := 0
	for r := first; r < len(rows); r++ {
		code := cell(r, codeCol)
		desc := ""
		if descCol >= 0 {
			desc = cell(r, descCol)
		}
		if code == "" && desc == "" {
			blank++
			if blank >= 5 {
				break
			}
			continue
		}
		blank = 0
		ln := ParsedLine{Row: r + 1, Code: trimNumber(code), Description: strings.Join(strings.Fields(desc), " "),
			Factor: quantity.FromInt(1), Quantities: make([]quantity.Quantity, len(storeCols))}
		if packCol >= 0 {
			ln.Pack = cell(r, packCol)
			if m := packRe.FindStringSubmatch(ln.Pack); m != nil {
				if f, err := quantity.Parse(strings.ReplaceAll(m[1], ",", ".")); err == nil && f.IsPositive() {
					ln.Factor = f
				}
			}
		}
		if p := cell(r, priceCol); p != "" {
			if m, ok := parseMoney(p); ok {
				ln.Price = m
			} else {
				out.Warnings = append(out.Warnings, "linha "+strconv.Itoa(r+1)+": preço ilegível ("+p+")")
			}
		}
		any := false
		for i, c := range storeCols {
			v := cell(r, c)
			if v == "" {
				continue
			}
			q, ok := parseQty(v)
			if !ok {
				out.Warnings = append(out.Warnings, "linha "+strconv.Itoa(r+1)+", "+out.Stores[i].Name+": quantidade ilegível ("+v+")")
				continue
			}
			if q.IsPositive() {
				ln.Quantities[i] = q
				any = true
			}
		}
		if !any {
			continue // linha sem pedido em loja nenhuma
		}
		out.Lines = append(out.Lines, ln)
	}
	if len(out.Lines) == 0 {
		return nil, errors.New("no products with quantities")
	}
	// Loja sem nada pedido em linha nenhuma sai do mapa.
	keep := make([]bool, len(out.Stores))
	for _, ln := range out.Lines {
		for i, q := range ln.Quantities {
			if q.IsPositive() {
				keep[i] = true
			}
		}
	}
	var stores []ParsedStore
	idx := map[int]int{}
	for i, s := range out.Stores {
		if keep[i] {
			idx[i] = len(stores)
			stores = append(stores, s)
		}
	}
	for li := range out.Lines {
		q := make([]quantity.Quantity, len(stores))
		for i, v := range out.Lines[li].Quantities {
			if j, ok := idx[i]; ok {
				q[j] = v
			}
		}
		out.Lines[li].Quantities = q
	}
	out.Stores = stores
	return out, nil
}

// "63" / "63.0" / "1632-147" ficam como vieram (sem o ".0" do Excel).
func trimNumber(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, ".0") {
		if _, err := strconv.ParseFloat(s, 64); err == nil {
			return strings.TrimSuffix(s, ".0")
		}
	}
	return s
}

// parseMoney: "7.5" (Excel), "7,50", "R$ 7,50", "1.234,56".
func parseMoney(s string) (money.Money, bool) {
	s = normalizeNumber(s)
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0, false
	}
	m, err := money.Parse(strconv.FormatFloat(f, 'f', 2, 64))
	return m, err == nil
}

func parseQty(s string) (quantity.Quantity, bool) {
	s = normalizeNumber(s)
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0, false
	}
	q, err := quantity.Parse(strconv.FormatFloat(f, 'f', 3, 64))
	return q, err == nil
}

func normalizeNumber(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "R$"))
	s = strings.ReplaceAll(s, " ", "")
	if strings.Contains(s, ",") { // formato brasileiro digitado: 1.234,56
		s = strings.ReplaceAll(s, ".", "")
		s = strings.ReplaceAll(s, ",", ".")
	}
	return s
}

// fold tira acentos (para comparar cabeçalhos).
func fold(s string) string {
	r := strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o",
		"ú", "u", "ç", "c", "Á", "A", "À", "A", "Â", "A", "Ã", "A", "É", "E", "Ê", "E", "Í", "I", "Ó", "O", "Ô", "O", "Õ", "O",
		"Ú", "U", "Ç", "C")
	return r.Replace(s)
}
