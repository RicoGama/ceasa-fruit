package main

import "testing"

func TestFindCity(t *testing.T) {
	exact := map[string]int32{"SAO GONCALO|RJ": 1, "TERESOPOLIS|RJ": 2, "CAMPOS DOS GOYTACAZES|RJ": 3, "PARATY|RJ": 4}
	byUF := map[string][]cityRow{"RJ": {{"SAO GONCALO", 1}, {"TERESOPOLIS", 2}, {"CAMPOS DOS GOYTACAZES", 3}, {"PARATY", 4}}}
	for name, want := range map[string]int32{
		"SÃO GONÇALO": 1, "S. GONCALO": 1, "SAO GONSALO": 1, "TERESSOPOLIS": 2,
		"CAMPOS DOS GOYTACAZ": 3, "CAMPOS": 3, "PARATI": 4,
	} {
		if got, ok := findCity(exact, byUF, name, "RJ"); !ok || got != want {
			t.Errorf("%s: %d %v", name, got, ok)
		}
	}
	if _, ok := findCity(exact, byUF, "NITEROI", "RJ"); ok {
		t.Error("NITEROI should not match")
	}
}
