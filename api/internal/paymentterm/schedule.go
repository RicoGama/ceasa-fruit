// Package paymentterm cuida das condições de pagamento ("à vista", "30 dias",
// "7/14/21") e do cálculo das parcelas: quanto e quando vence cada uma.
package paymentterm

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/money"
)

// Limites de uma condição.
const (
	MaxInstallments = 24
	MaxDays         = 730
)

// Installment é uma parcela calculada.
type Installment struct {
	Number  int         `json:"number" doc:"1, 2, 3..."`
	Days    int         `json:"days" doc:"Days after the issue date"`
	DueDate string      `json:"dueDate" format:"date" doc:"Due date (YYYY-MM-DD)"`
	Amount  money.Money `json:"amount"`
}

// Erros de prazos inválidos.
var (
	ErrNoInstallments   = errors.New("at least one installment")
	ErrTooMany          = fmt.Errorf("at most %d installments", MaxInstallments)
	ErrDaysOutOfRange   = fmt.Errorf("days must be between 0 and %d", MaxDays)
	ErrDaysNotAscending = errors.New("each installment must be due after the previous one")
)

// CheckDays confere os prazos: 1 a 24 parcelas, de 0 a 730 dias, cada uma
// depois da anterior ({0, 30} = entrada + 30 dias).
func CheckDays(days []int) error {
	switch {
	case len(days) == 0:
		return ErrNoInstallments
	case len(days) > MaxInstallments:
		return ErrTooMany
	}
	for i, d := range days {
		if d < 0 || d > MaxDays {
			return ErrDaysOutOfRange
		}
		if i > 0 && d <= days[i-1] {
			return ErrDaysNotAscending
		}
	}
	return nil
}

// Schedule divide o total pelas parcelas e calcula os vencimentos, contados
// da data de emissão. As parcelas somam EXATAMENTE o total: os centavos que
// sobram vão para as primeiras (R$ 100,00 em 3 = 33,34 + 33,33 + 33,33).
//
// Vencimento em fim de semana ou feriado não é mudado aqui: no boleto, o
// banco aceita o pagamento no dia útil seguinte sem juros.
func Schedule(total money.Money, issued time.Time, days []int) ([]Installment, error) {
	if err := CheckDays(days); err != nil {
		return nil, err
	}
	parts, err := total.Allocate(len(days))
	if err != nil {
		return nil, err
	}
	base := time.Date(issued.Year(), issued.Month(), issued.Day(), 0, 0, 0, 0, time.UTC)
	out := make([]Installment, len(days))
	for i, d := range days {
		out[i] = Installment{
			Number:  i + 1,
			Days:    d,
			DueDate: base.AddDate(0, 0, d).Format(time.DateOnly),
			Amount:  parts[i],
		}
	}
	return out, nil
}

// DefaultName: o nome que a condição ganha quando ninguém dá um.
//
//	{0} -> "À vista"; {30} -> "30 dias"; {7,14,21} -> "7/14/21"; {0,30} -> "Entrada + 30"
func DefaultName(days []int) string {
	switch {
	case len(days) == 1 && days[0] == 0:
		return "À vista"
	case len(days) == 1:
		return strconv.Itoa(days[0]) + " dias"
	case days[0] == 0:
		return "Entrada + " + joinDays(days[1:])
	}
	return joinDays(days)
}

func joinDays(days []int) string {
	s := make([]string, len(days))
	for i, d := range days {
		s[i] = strconv.Itoa(d)
	}
	return strings.Join(s, "/")
}

// toInts / toInt16s: o banco guarda SMALLINT[].
func toInts(d []int16) []int {
	out := make([]int, len(d))
	for i, v := range d {
		out[i] = int(v)
	}
	return out
}

func toInt16s(d []int) []int16 {
	out := make([]int16, len(d))
	for i, v := range d {
		out[i] = int16(v)
	}
	return out
}
