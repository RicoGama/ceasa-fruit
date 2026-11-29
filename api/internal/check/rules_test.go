package check

import (
	"slices"
	"testing"
)

func TestTransitions(t *testing.T) {
	// O caminho mais comum: carteira -> depósito -> devolvido (11) ->
	// reapresentado -> compensado.
	steps := []struct{ kind, want string }{
		{KindDeposit, StatusDeposited},
		{KindReturn, StatusReturned},
		{KindDeposit, StatusDeposited},
		{KindClear, StatusCleared},
	}
	status := StatusInHand
	for _, s := range steps {
		next, ok := Next("received", status, s.kind)
		if !ok || next != s.want {
			t.Fatalf("%s from %s: %s %v", s.kind, status, next, ok)
		}
		status = next
	}
	// Compensado é o fim: nada mais acontece.
	if got := Allowed("received", StatusCleared); len(got) != 0 {
		t.Fatalf("after cleared: %v", got)
	}
	// O que não pode: compensar um cheque ainda em carteira; repassar um
	// depositado; cancelar um devolvido recebido.
	for _, c := range []struct{ status, kind string }{
		{StatusInHand, KindClear}, {StatusDeposited, KindPassOn}, {StatusReturned, KindCancel},
	} {
		if _, ok := Next("received", c.status, c.kind); ok {
			t.Errorf("%s from %s allowed", c.kind, c.status)
		}
	}
	// Emitido: sustado (cancelado) ou compensado; não se deposita.
	if got := Allowed("issued", StatusIssued); !slices.Equal(got, []string{KindClear, KindReturn, KindCancel}) {
		t.Fatalf("issued: %v", got)
	}
	if _, ok := Next("issued", StatusIssued, KindDeposit); ok {
		t.Fatal("deposit of an issued check")
	}
}
