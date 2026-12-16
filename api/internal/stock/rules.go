// Package stock cuida do estoque por lote (vendas, etapa 4): as entradas de
// mercadoria, os lotes com saldo, validade e cor do dia, a baixa da venda
// (do lote que vence primeiro, ou do lote lido na etiqueta), as perdas e os
// ajustes de inventário.
package stock

import (
	"fmt"
	"sort"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// AttentionDays: a partir de quantos dias antes de vencer o lote fica em atenção.
const AttentionDays = 7

// Estado do lote pela validade.
const (
	StateOK        = "ok"        // longe de vencer
	StateAttention = "attention" // vence em até 7 dias (resposta 1.14 do box)
	StateCritical  = "critical"  // vence hoje ou amanhã: vender primeiro, pensar em promoção
	StateExpired   = "expired"   // passou da validade
)

// State: o estado do lote num dia. Sem validade, fica ok.
func State(expiresOn *time.Time, today time.Time) string {
	if expiresOn == nil {
		return StateOK
	}
	days := int(expiresOn.Sub(today).Hours() / 24)
	switch {
	case days < 0:
		return StateExpired
	case days <= 1:
		return StateCritical
	case days <= AttentionDays:
		return StateAttention
	}
	return StateOK
}

// AgeDays: há quantos dias o lote chegou.
func AgeDays(receivedOn, today time.Time) int {
	return int(today.Sub(receivedOn).Hours() / 24)
}

var weekdays = [...]string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}

// Weekday: o dia da semana da entrada, que dá a cor da etiqueta ("monday"...).
func Weekday(receivedOn time.Time) string { return weekdays[receivedOn.Weekday()] }

// Code: o código do lote na etiqueta e no QR Code ("L123").
func Code(id int64) string { return fmt.Sprintf("L%d", id) }

// Candidate: um lote que pode atender um item.
type Candidate struct {
	ID         int64
	Balance    quantity.Quantity
	ReceivedOn time.Time
	ExpiresOn  *time.Time
	Priority   bool // "sai antes": marcado pela condição da fruta
}

// Take: quanto sai de cada lote.
type Take struct {
	LotID    int64
	Quantity quantity.Quantity
}

// Plan escolhe de que lotes sai a quantidade: primeiro o lote lido na
// etiqueta (preferred), depois o que vence antes; sem validade, o que chegou
// antes. O que faltar volta em shortfall (a venda sem estoque é permitida,
// com aviso).
func Plan(lots []Candidate, need quantity.Quantity, preferred *int64) (takes []Take, shortfall quantity.Quantity) {
	ordered := append([]Candidate(nil), lots...)
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if preferred != nil && (a.ID == *preferred) != (b.ID == *preferred) {
			return a.ID == *preferred
		}
		if a.Priority != b.Priority {
			return a.Priority // marcado para sair antes vem na frente da validade
		}
		switch {
		case a.ExpiresOn != nil && b.ExpiresOn != nil && !a.ExpiresOn.Equal(*b.ExpiresOn):
			return a.ExpiresOn.Before(*b.ExpiresOn)
		case (a.ExpiresOn == nil) != (b.ExpiresOn == nil):
			return a.ExpiresOn != nil // o que tem validade sai antes
		case !a.ReceivedOn.Equal(b.ReceivedOn):
			return a.ReceivedOn.Before(b.ReceivedOn)
		}
		return a.ID < b.ID
	})
	left := need
	for _, l := range ordered {
		if !left.IsPositive() {
			break
		}
		if !l.Balance.IsPositive() {
			continue
		}
		q := min(l.Balance, left)
		takes = append(takes, Take{LotID: l.ID, Quantity: q})
		left = left.Sub(q)
	}
	return takes, left
}
