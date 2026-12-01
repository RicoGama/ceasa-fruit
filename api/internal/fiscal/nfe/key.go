// Package nfe monta o XML da NF-e (modelo 55) e da NFC-e (65) no leiaute
// 4.00, calcula a chave de acesso e assina com o certificado A1 (XMLDSig).
//
// Ele não sabe nada do banco: recebe um Document já preenchido (o pacote
// fiscal monta a partir da nota) e devolve o XML pronto para transmitir.
// Os XSD oficiais ficam em testdata/schemas e os testes validam o XML
// gerado contra eles.
package nfe

import (
	"fmt"
	"strconv"
	"time"
)

// AccessKey: os 44 dígitos que identificam a nota no país inteiro.
//
//	cUF(2) AAMM(4) CNPJ(14) mod(2) série(3) nNF(9) tpEmis(1) cNF(8) cDV(1)
type AccessKey struct {
	UF           int // código IBGE da UF do emitente (33 = RJ)
	Issued       time.Time
	CNPJ         string
	Model        int
	Series       int
	Number       int
	EmissionType int    // 1 = normal; 9 = contingência offline da NFC-e...
	Code         string // cNF: 8 dígitos aleatórios
}

// String devolve a chave com o dígito verificador.
func (k AccessKey) String() string {
	base := fmt.Sprintf("%02d%s%014s%02d%03d%09d%d%08s",
		k.UF, k.Issued.Format("0601"), k.CNPJ, k.Model, k.Series, k.Number, k.EmissionType, k.Code)
	return base + strconv.Itoa(CheckDigit(base))
}

// CheckDigit: dígito verificador da chave (módulo 11, pesos de 2 a 9 da
// direita para a esquerda; resto 0 ou 1 dá 0).
func CheckDigit(digits string) int {
	sum, weight := 0, 2
	for i := len(digits) - 1; i >= 0; i-- {
		sum += int(digits[i]-'0') * weight
		weight++
		if weight > 9 {
			weight = 2
		}
	}
	r := sum % 11
	if r < 2 {
		return 0
	}
	return 11 - r
}
