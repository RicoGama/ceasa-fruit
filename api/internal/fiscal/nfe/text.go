package nfe

import (
	"strings"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/fixed"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// Os textos da nota só aceitam caracteres até U+00FF (Latin-1), sem quebra
// de linha nem espaço sobrando. Os mais comuns fora disso viram o
// equivalente; o resto sai.
var replacer = strings.NewReplacer(
	"–", "-", "—", "-", "‘", "'", "’", "'", "“", `"`, "”", `"`, "…", "...", "•", "-", "º", "o", "ª", "a",
	"\r", " ", "\n", " ", "\t", " ",
)

// clean deixa o texto como a SEFAZ aceita, com no máximo max caracteres.
func clean(s string, max int) string {
	s = replacer.Replace(s)
	var b strings.Builder
	space := false
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if r > 0xFF || r < 0x20 || (r >= 0x7F && r < 0xA0) {
			continue
		}
		if r == ' ' || r == 0xA0 {
			if space {
				continue
			}
			space, r = true, ' '
		} else {
			space = false
		}
		if n == max {
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

// escape: só o que a forma canônica (C14N) escapa no texto. Assim o XML
// gerado já é a própria forma canônica e o resumo da assinatura bate.
var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// digits deixa só os dígitos (CNPJ, CEP, telefone...).
func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Formatos numéricos do leiaute.
func dec2(m money.Money) string      { return m.String() }                                             // TDec_1302: 2 casas
func rate(p money.Percent) string    { return fixed.Format(int64(p), money.PercentScale, ".", "", 2) } // TDec_0302a04
func qty(q quantity.Quantity) string { return q.String() }                                             // TDec_1104v
func unitPrice(m money.Money) string { return m.String() }                                             // TDec_1110v

// brazil: a hora da nota sai no fuso de Brasília (RJ não tem horário de verão).
var brazil = func() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("BRT", -3*3600)
}()

// dateTime: TDateTimeUTC (2026-12-01T10:00:00-03:00).
func dateTime(t time.Time) string { return t.In(brazil).Format("2006-01-02T15:04:05-07:00") }
