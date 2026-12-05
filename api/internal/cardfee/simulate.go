// Package cardfee cuida das maquininhas de cartão (credenciadoras) e das
// taxas: quanto a credenciadora desconta de cada venda e quando o dinheiro
// cai na conta.
package cardfee

import (
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/money"
)

// Modalidades de pagamento na maquininha.
const (
	Debit  = "debit"
	Credit = "credit"
	Pix    = "pix"
)

// Rate: a taxa de uma modalidade (crédito parcelado: por número de parcelas).
type Rate struct {
	Modality       string
	Installments   int
	FeePercent     money.Percent
	SettlementDays int // D+N: dias corridos até o dinheiro cair
}

// Settlement: um repasse previsto da credenciadora.
type Settlement struct {
	Number int
	Date   time.Time
	Amount money.Money
}

// Result: o que a taxa faz com um valor.
type Result struct {
	Fee         money.Money
	Net         money.Money
	Settlements []Settlement
}

// Simulate aplica a taxa a um valor cobrado no dia `on`:
//   - taxa = valor × percentual, arredondado para o centavo; líquido = valor − taxa;
//   - à vista (débito, Pix, crédito 1x) ou parcelado com antecipação: o
//     líquido cai todo em D+N;
//   - parcelado sem antecipação: o líquido dividido em parcelas (os centavos
//     que sobram vão nas primeiras), a 1ª em D+N e cada uma 30 dias depois.
func Simulate(amount money.Money, r Rate, anticipate bool, on time.Time) (Result, error) {
	fee, err := amount.Percent(r.FeePercent)
	if err != nil {
		return Result{}, err
	}
	res := Result{Fee: fee, Net: amount.Sub(fee)}
	first := on.AddDate(0, 0, r.SettlementDays)
	n := r.Installments
	if n < 1 || anticipate || r.Modality != Credit {
		n = 1
	}
	parts, err := res.Net.Allocate(n)
	if err != nil {
		return Result{}, err
	}
	for i, p := range parts {
		res.Settlements = append(res.Settlements, Settlement{Number: i + 1, Date: first.AddDate(0, 0, 30*i), Amount: p})
	}
	return res, nil
}
