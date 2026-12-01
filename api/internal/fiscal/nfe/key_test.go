package nfe

import (
	"testing"
	"time"
)

func TestCheckDigit(t *testing.T) {
	// Exemplo do Manual de Orientação do Contribuinte.
	if d := CheckDigit("5206043300991100250655012000000780026730161"); d != 5 {
		t.Fatalf("manual example: %d", d)
	}
}

func TestAccessKey(t *testing.T) {
	k := AccessKey{
		UF: 33, Issued: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), CNPJ: "11222333000181",
		Model: 55, Series: 1, Number: 123, EmissionType: 1, Code: "00004567",
	}
	s := k.String()
	if len(s) != 44 || s[:43] != "3326121122233300018155001000000123100004567" {
		t.Fatalf("key: %s", s)
	}
	if CheckDigit(s[:43]) != int(s[43]-'0') {
		t.Fatal("check digit")
	}
}
