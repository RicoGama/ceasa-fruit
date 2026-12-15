package storeorder

import (
	"strings"
	"unicode"

	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// Palavras da descrição do cliente que não ajudam a achar o produto.
var noise = map[string]bool{
	"hf": true, "kg": true, "und": true, "un": true, "unid": true, "unidades": true, "cx": true, "caixa": true, "bdj": true,
	"bandeja": true, "pct": true, "pacote": true, "com": true, "c": true, "de": true, "da": true, "do": true, "p": true,
	"pvc": true, "gd": true, "g": true, "nacional": false,
}

// tokens: palavras sem acento, minúsculas, sem números e sem o que está entre
// parênteses (o código antigo do cliente: "MAÇÃ FUJI CX (1827-148)").
func tokens(s string) []string {
	s = strings.ToLower(fold(s))
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch {
		case r == '(':
			depth++
		case r == ')':
			if depth > 0 {
				depth--
			}
		case depth > 0:
		case unicode.IsLetter(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	var out []string
	for _, w := range strings.Fields(b.String()) {
		if len(w) < 3 || noise[w] {
			continue
		}
		out = append(out, w)
	}
	return out
}

// suggest: o produto nosso que mais se parece com a descrição do cliente.
// Só sugere; quem importa confere.
func suggest(desc string, products []db.ListProductsForMatchRow) *db.ListProductsForMatchRow {
	want := tokens(desc)
	if len(want) == 0 {
		return nil
	}
	var best *db.ListProductsForMatchRow
	bestScore := 0.0
	for i := range products {
		p := &products[i]
		full := p.Name
		if p.Variety != nil {
			full += " " + *p.Variety
		}
		if p.Grade != nil {
			full += " " + *p.Grade
		}
		have := tokens(full)
		// A palavra principal (a fruta: ABACATE, AMEIXA) tem de bater com a
		// primeira do nome do produto; senão é outro produto que só divide uma
		// palavra (AMEIXA NACIONAL x Cebola Nacional, MILHO VERDE x Cheiro-verde).
		if len(have) == 0 || !same(want[0], have[0]) {
			continue
		}
		score := 0.0
		for wi, w := range want {
			for hi, h := range have {
				if same(w, h) {
					s := 1.0
					if wi == 0 && hi == 0 {
						s = 2 // a primeira palavra (a fruta) pesa mais
					}
					score += s
					break
				}
			}
		}
		if score == 0 {
			continue
		}
		// Entre empates, o de nome mais curto (o mais genérico).
		score -= float64(len(have)) * 0.01
		if score > bestScore {
			best, bestScore = p, score
		}
	}
	return best
}

// same: a mesma palavra, ou uma é o começo da outra (MACA x MACAS, PIMENT x PIMENTAO).
func same(a, b string) bool {
	return a == b || (len(a) >= 4 && len(b) >= 4 && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a)))
}

// startFactor: o fator inicial de uma sugestão. Produto vendido por kg ou por
// unidade: a quantidade do cliente já está na nossa unidade (fator 1); por
// caixa, saco, bandeja: a embalagem da planilha.
func startFactor(stockUnit string, pack quantity.Quantity) quantity.Quantity {
	if stockUnit == "kg" || stockUnit == "unit" {
		return quantity.FromInt(1)
	}
	return pack
}
