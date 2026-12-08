package danfe

import (
	"errors"
)

// code128 guarda a largura de barras e espaços (em módulos) de cada símbolo
// do Code 128, do valor 0 ao 106 (106 = parada, com a barra final).
var code128 = [...]string{
	"212222", "222122", "222221", "121223", "121322", "131222", "122213", "122312", "132212", "221213",
	"221312", "231212", "112232", "122132", "122231", "113222", "123122", "123221", "223211", "221132",
	"221231", "213212", "223112", "312131", "311222", "321122", "321221", "312212", "322112", "322211",
	"212123", "212321", "232121", "111323", "131123", "131321", "112313", "132113", "132311", "211313",
	"231113", "231311", "112133", "112331", "132131", "113123", "113321", "133121", "313121", "211331",
	"231131", "213113", "213311", "213131", "311123", "311321", "331121", "312113", "312311", "332111",
	"314111", "221411", "431111", "111224", "111422", "121124", "121421", "141122", "141221", "112214",
	"112412", "122114", "122411", "142112", "142211", "241211", "221114", "413111", "241112", "134111",
	"111242", "121142", "121241", "114212", "124112", "124211", "411212", "421112", "421211", "212141",
	"214121", "412121", "111143", "111341", "131141", "114113", "114311", "411113", "411311", "113141",
	"114131", "311141", "411131", "211412", "211214", "211232", "2331112",
}

const (
	code128StartC = 105
	code128Stop   = 106
)

// Code128C: os símbolos do código de barras (conjunto C, pares de dígitos),
// com início, dígito verificador e parada. É o código da chave no DANFE.
func Code128C(digits string) ([]int, error) {
	if len(digits) == 0 || len(digits)%2 != 0 {
		return nil, errors.New("code128C: needs an even number of digits")
	}
	symbols := []int{code128StartC}
	sum := code128StartC
	for i := 0; i < len(digits); i += 2 {
		a, b := digits[i]-'0', digits[i+1]-'0'
		if a > 9 || b > 9 {
			return nil, errors.New("code128C: digits only")
		}
		v := int(a)*10 + int(b)
		sum += v * (i/2 + 1)
		symbols = append(symbols, v)
	}
	return append(symbols, sum%103, code128Stop), nil
}

// Bars: larguras alternadas (barra, espaço, barra...) em módulos.
func Bars(symbols []int) []int {
	var out []int
	for _, s := range symbols {
		for _, c := range code128[s] {
			out = append(out, int(c-'0'))
		}
	}
	return out
}
