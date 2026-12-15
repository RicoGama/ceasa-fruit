// Package fiscal cuida da nota fiscal (vendas, etapa 5): a configuração da
// emissão, os grupos e as regras de imposto e a nota gerada a partir da
// venda. A transmissão à SEFAZ (XML, assinatura, autorização) vem nas
// próximas partes.
package fiscal

import (
	"fmt"
	"sort"
	"strings"

	"github.com/RicoGama/ceasa-fruit/api/internal/money"
)

// Modelos de documento.
const (
	ModelNFe  = 55 // nota de mercadoria
	ModelNFCe = 65 // nota de consumidor (balcão)
)

// Gravidade de uma pendência: erro impede emitir; aviso não.
const (
	Error   = "error"
	Warning = "warning"
)

// Issue: algo que falta (ou está errado) para emitir a nota. Where diz onde
// corrigir: company, settings, certificate, customer, product:12, tax_group:3.
type Issue struct {
	Severity string `json:"severity" enum:"error,warning"`
	Where    string `json:"where" example:"product:12"`
	Message  string `json:"message"`
}

// SaleKind: o que decide o modelo da nota.
type SaleKind struct {
	HasCustomer bool
	Individual  bool // cliente pessoa física (CPF)
	Counter     bool // venda de balcão
	Pickup      bool // retira no box
	SameState   bool // cliente no mesmo estado da empresa
}

// ChooseModel: NFC-e para consumidor no balcão (sem cadastro, ou pessoa
// física que leva na hora, no mesmo estado); NF-e para o resto.
func ChooseModel(k SaleKind) int16 {
	if k.Counter && k.Pickup && (!k.HasCustomer || (k.Individual && k.SameState)) {
		return ModelNFCe
	}
	return ModelNFe
}

// CheckModel: a NFC-e só serve para consumidor final presencial no estado.
func CheckModel(model int16, k SaleKind) error {
	if model == ModelNFCe && (!k.Pickup || (k.HasCustomer && (!k.Individual || !k.SameState))) {
		return fmt.Errorf("NFC-e is only for a consumer buying in person, in the same state")
	}
	if model == ModelNFe && !k.HasCustomer {
		return fmt.Errorf("NF-e needs a registered customer")
	}
	return nil
}

// Destination: dentro do estado ou interestadual.
func Destination(model int16, sameState bool) string {
	if model == ModelNFCe || sameState {
		return "internal"
	}
	return "interstate"
}

// CheckCST: no Simples Nacional o ICMS usa CSOSN (3 dígitos); nos outros
// regimes, CST (2 dígitos).
func CheckCST(regime, cst string) error {
	simples := regime == "simples"
	switch {
	case simples && len(cst) != 3:
		return fmt.Errorf("no Simples Nacional o ICMS usa CSOSN (3 dígitos), e a regra tem CST %s", cst)
	case !simples && len(cst) != 2:
		return fmt.Errorf("fora do Simples o ICMS usa CST (2 dígitos), e a regra tem CSOSN %s", cst)
	}
	return nil
}

// Tax: o imposto de um item, com base no valor do item.
type Tax struct {
	Base  money.Money
	Value money.Money
}

// Compute: base = valor do item quando há alíquota; valor = base × alíquota.
func Compute(total money.Money, rate money.Percent) (Tax, error) {
	if rate == 0 {
		return Tax{}, nil
	}
	v, err := total.Percent(rate)
	if err != nil {
		return Tax{}, err
	}
	return Tax{Base: total, Value: v}, nil
}

var units = map[string]string{
	"box": "CX", "kg": "KG", "unit": "UN", "dozen": "DZ", "bag": "SC", "bunch": "MC", "tray": "BJ", "pack": "PCT",
}

// Unit: a unidade comercial da nota (até 6 caracteres). Venda a quilo é KG;
// embalagem usa o nome dela.
func Unit(unitKind, stockUnit, label string) string {
	switch unitKind {
	case "kg":
		return "KG"
	case "packaging":
		u := strings.ToUpper(strings.TrimSpace(label))
		if r := []rune(u); len(r) > 6 {
			u = string(r[:6])
		}
		return u
	}
	if u, ok := units[stockUnit]; ok {
		return u
	}
	return "UN"
}

// Apportion reparte total entre os itens na proporção dos pesos (o valor de
// cada item), centavo por centavo: a soma das partes é exatamente o total.
// Sobras de arredondamento vão para os itens de maior resto.
func Apportion(total money.Money, weights []money.Money) []money.Money {
	out := make([]money.Money, len(weights))
	if total.IsZero() || len(weights) == 0 {
		return out
	}
	var sum int64
	for _, w := range weights {
		if w.IsPositive() {
			sum += w.Cents()
		}
	}
	if sum == 0 { // tudo de graça: reparte por igual
		parts, _ := total.Allocate(len(weights))
		return parts
	}
	type rest struct {
		i int
		r int64
	}
	rests := make([]rest, 0, len(weights))
	var given int64
	for i, w := range weights {
		if !w.IsPositive() {
			continue
		}
		num := total.Cents() * w.Cents()
		out[i] = money.FromCents(num / sum)
		given += num / sum
		rests = append(rests, rest{i, num % sum})
	}
	sort.SliceStable(rests, func(a, b int) bool { return rests[a].r > rests[b].r })
	for k := int64(0); k < total.Cents()-given; k++ {
		j := rests[k%int64(len(rests))].i
		out[j] = out[j].Add(money.FromCents(1))
	}
	return out
}
