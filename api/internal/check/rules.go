// Package check cuida dos cheques: os recebidos de clientes (a carteira) e os
// emitidos pela empresa. O que importa no dia a dia é ONDE cada cheque está:
// em carteira, depositado, devolvido (e por qual alínea), repassado a um
// fornecedor... Cada passo vira uma movimentação (check_movements) e muda a
// situação do cheque, na mesma transação.
package check

// Situações.
const (
	StatusInHand    = "in_hand"   // recebido, em carteira
	StatusDeposited = "deposited" // depositado, esperando compensar
	StatusCleared   = "cleared"   // compensado (fim)
	StatusReturned  = "returned"  // devolvido pelo banco
	StatusPassedOn  = "passed_on" // repassado a um fornecedor
	StatusRedeemed  = "redeemed"  // devolvido ao cliente, que pagou de outro jeito (fim)
	StatusCancelled = "cancelled" // cadastro errado / emitido e sustado (fim)
	StatusIssued    = "issued"    // emitido pela empresa, esperando compensar
)

// Movimentações.
const (
	KindRegister = "register"
	KindDeposit  = "deposit"
	KindClear    = "clear"
	KindReturn   = "return"
	KindPassOn   = "pass_on"
	KindRedeem   = "redeem"
	KindCancel   = "cancel"
)

// transitions: por direção e situação atual, o que pode acontecer e para que
// situação o cheque vai.
var transitions = map[string]map[string]map[string]string{
	"received": {
		StatusInHand:    {KindDeposit: StatusDeposited, KindPassOn: StatusPassedOn, KindRedeem: StatusRedeemed, KindCancel: StatusCancelled},
		StatusDeposited: {KindClear: StatusCleared, KindReturn: StatusReturned},
		// Devolvido: reapresenta (deposita de novo) ou o cliente resgata.
		StatusReturned: {KindDeposit: StatusDeposited, KindRedeem: StatusRedeemed},
		// Repassado: o fornecedor avisa que compensou, ou devolve o cheque.
		StatusPassedOn: {KindClear: StatusCleared, KindReturn: StatusReturned},
	},
	"issued": {
		StatusIssued:   {KindClear: StatusCleared, KindReturn: StatusReturned, KindCancel: StatusCancelled},
		StatusReturned: {KindClear: StatusCleared, KindCancel: StatusCancelled},
	},
}

// Next diz para que situação o cheque vai com a movimentação (ok = permitida).
func Next(direction, status, kind string) (string, bool) {
	next, ok := transitions[direction][status][kind]
	return next, ok
}

// Allowed: as movimentações possíveis a partir da situação (a tela mostra
// só esses botões).
func Allowed(direction, status string) []string {
	order := []string{KindDeposit, KindClear, KindReturn, KindPassOn, KindRedeem, KindCancel}
	out := []string{}
	for _, k := range order {
		if _, ok := transitions[direction][status][k]; ok {
			out = append(out, k)
		}
	}
	return out
}

// ReturnReasons: as alíneas de devolução mais comuns (Banco Central). "other"
// para as demais, com o motivo nas observações.
var ReturnReasons = []string{"11", "12", "13", "14", "20", "21", "22", "25", "28", "31", "35", "44", "48", "49", "other"}
