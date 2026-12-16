package legacy

import (
	"strings"
	"testing"
)

// Linhas como o BBoxLines remonta (colunas fixas), com quebra de página no meio.
var detailSample = strings.Split(`14/12/2026                                                 Pagina:1
FRUTICOLA IRMAOS FAISAO LTDA
RELACAO DE CLIENTES
10 CATETE       SUPERMERCADO E PADARIA PALACIO DO CATETE 10 CATETE       10
TELEFONES: 2138902139 27019980
CNPJ: 01001950000101     INSC: 85643290       47.12-1-00
R DO CATETE                              00112      LOJA A
CATETE               RIO DE JANEIRO      RJ 22220000
007 A VISTA     A VISTA                                  007 A VISTA      0
TELEFONES:
CATETE INATIVO  SUPERMERCADO E PADARIA PALACIO DO CATETE CATETE           30
TELEFONES:
CNPJ: 01001950000101     INSC: ISENTO
14/12/2026                                                 Pagina:2
AVARIA          AVARIA                                   AVARIA           0
TELEFONES:
CNPJ: 11144477735        INSC:
JOSE DA SILVA   JOSE DA SILVA                            ZE               7
TELEFONES: 21999998888
CNPJ: 11144477735        INSC: ISENTO
RUA A                                    S/N
CENTRO               S. GONCALO          RJ 24440000`, "\n")

var termsSample = strings.Split(`MARCA           RAZÃO SOCIAL                             FANTASIA                PRAZO
10 CATETE       SUPERMERCADO E PADARIA PALACIO DO CATETE 10 CATETE         D      10
007 A VISTA     A VISTA                                  007 A VISTA              0
CATETE INATIVO  SUPERMERCADO E PADARIA PALACIO DO CATETE CATETE            D      30
AVARIA          AVARIA                                   AVARIA            Q       0
JOSE DA SILVA   JOSE DA SILVA                            ZE DA FEIRA       NF      7`, "\n")

func TestPartyPlan(t *testing.T) {
	d := ParseDetail(detailSample)
	if len(d) != 5 {
		t.Fatalf("detail: %d records", len(d))
	}
	if d[0].Document != "01001950000101" || d[0].CEP != "22220000" || d[0].City != "RIO DE JANEIRO" || d[0].Number != "00112" || d[0].Complement != "LOJA A" {
		t.Errorf("record 0: %+v", d[0])
	}
	tr := ParseTerms(termsSample)
	if len(tr) != 5 || tr[4].Code != "NF" || tr[4].Prazo != 7 || tr[4].Fantasia != "ZE DA FEIRA" {
		t.Fatalf("terms: %+v", tr)
	}
	p := BuildPartyPlan(d, tr)
	if len(p.Parties) != 2 || len(p.Skipped) != 2 {
		t.Fatalf("parties %d skipped %v", len(p.Parties), p.Skipped)
	}
	c := p.Parties[0]
	// Os dois cadastros do mesmo CNPJ viram um; a base é o mais completo (ativo, com endereço).
	if c.Number != "112" || c.Prazo != 10 || c.Inactive || c.Phone != "2138902139" || c.Taxpayer != "taxpayer" ||
		c.CustomerType != "supermarket" || !strings.Contains(c.Notes, "CATETE INATIVO") || !strings.Contains(c.Notes, "Código (coluna sem título): D") ||
		!strings.Contains(c.Notes, "27019980") {
		t.Errorf("merged: %+v", c)
	}
	z := p.Parties[1]
	if z.PersonType != "individual" || z.TradeName != "ZE DA FEIRA" || z.Taxpayer != "exempt" || z.City != "S. GONCALO" || z.Number != "S/N" {
		t.Errorf("individual: %+v", z)
	}
	if p.Prazos[10] != 1 || p.Prazos[7] != 1 {
		t.Errorf("prazos: %v", p.Prazos)
	}
}

func TestSupplierOf(t *testing.T) {
	for _, c := range []struct {
		pp           PartyPlanned
		cnae, reason string
		kind         string
	}{
		{PartyPlanned{LegalName: "SUPERMERCADO X", UF: "RJ", PersonType: "company"}, "47.12-1-00", "", ""},
		{PartyPlanned{LegalName: "VICENTE BALLARDIN", UF: "RS", PersonType: "individual"}, "", "fora do RJ (RS)", "producer"},
		{PartyPlanned{LegalName: "DISTRIBUIDORA DE FRUTAS UNIAO LTDA", UF: "SP", PersonType: "company"}, "46.33-8-01", "fora do RJ (SP)", "wholesaler"},
		{PartyPlanned{LegalName: "JOAO DA ROCA", UF: "RJ", PersonType: "individual"}, "01.32-6-00", "CNAE agrícola", "producer"},
		{PartyPlanned{LegalName: "COOPERATIVA SERRANA", UF: "RJ", PersonType: "company"}, "", "nome de produtor", "cooperative"},
	} {
		r, k := supplierOf(c.pp, c.cnae)
		if r != c.reason || k != c.kind {
			t.Errorf("%s: %q %q", c.pp.LegalName, r, k)
		}
	}
}
