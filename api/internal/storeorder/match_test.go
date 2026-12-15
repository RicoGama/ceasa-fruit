package storeorder

import (
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/db"
)

func TestSuggest(t *testing.T) {
	p := func(id int64, name, variety string) db.ListProductsForMatchRow {
		r := db.ListProductsForMatchRow{ID: id, Name: name, StockUnit: "box"}
		if variety != "" {
			r.Variety = &variety
		}
		return r
	}
	products := []db.ListProductsForMatchRow{
		p(1, "Abacate", "Breda"), p(2, "Cebola", "Nacional"), p(3, "Cheiro-verde", ""), p(4, "Maçã", "Fuji"), p(5, "Maçã", "Gala"),
		p(6, "Manga", "Palmer"), p(7, "Manga", "Tommy"), p(8, "Pimentão", "Amarelo"), p(9, "Pimentão", "Vermelho"),
	}
	cases := map[string]int64{
		"HF.ABACATE KG":                    1,
		"HF.AMEIXA NACIONAL KG":            0, // não temos ameixa: nada de Cebola Nacional
		"HF.MILHO VERDE BDJ":               0, // nada de Cheiro-verde
		"HF.MAÇÃ FUJI CX (1827-148)":       4,
		"HF.MAÇA GALA T135 CX (1825-129)":  5,
		"HF.MANGA TOMMY KG (1975-111)":     7,
		"HF.PIMENTÃO VERM. KG (15595-195)": 9,
		"HF.PIMENTÃO AMAR. KG (15596-154)": 8,
	}
	for desc, want := range cases {
		got := suggest(desc, products)
		var id int64
		if got != nil {
			id = got.ID
		}
		if id != want {
			t.Errorf("%s: got %d, want %d", desc, id, want)
		}
	}
}
