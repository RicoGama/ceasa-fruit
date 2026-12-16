// Command import-customers traz os clientes do sistema antigo a partir dos
// dois relatórios em PDF (o sistema atual não exporta planilha):
//
//	-r1 "RELAÇÃO DE CLIENTES" detalhada: CPF/CNPJ, IE, telefones e endereço
//	-r2 "PRAZOS DE VENCIMENTO": o mesmo cadastro, com a fantasia, uma coluna
//	    de código sem título (D, C, NF, V...) e o prazo em dias
//
// Entra só quem tem CPF/CNPJ válido; cadastros com o mesmo documento viram um
// só. Ficam fora as contas à vista do balcão, os sem documento e as contas
// internas (avaria, bonificação, acerto). Todos entram como clientes; quem
// parece fornecedor (fora do RJ, CNAE agrícola, nome de produtor) entra também
// como fornecedor.
//
// Sem -apply, só mostra o que vai fazer e grava a lista de conferência (CSV).
// Com -apply, grava tudo numa transação. Pode rodar de novo: quem já existe
// (mesmo CPF/CNPJ) não é duplicado; só completa o que estiver vazio.
//
// Uso: make import-customers r1=FORNECEDORES_E_CLIENTES.PDF r2=PRAZOS_DE_VENCIMENTO.PDF [apply=1]
//
// Lê PDF com o pdftotext (pacote poppler-utils).
package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/RicoGama/ceasa-fruit/api/internal/config"
	"github.com/RicoGama/ceasa-fruit/api/internal/legacy"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

func main() {
	r1 := flag.String("r1", "", "customer report with address (FORNECEDORES_E_CLIENTES.PDF)")
	r2 := flag.String("r2", "", "payment terms report (PRAZOS_DE_VENCIMENTO...PDF)")
	apply := flag.Bool("apply", false, "write to the database (without it: preview only)")
	report := flag.String("report", "importacao-clientes-conferencia.csv", "where to write the review list (CSV)")
	flag.Parse()
	if err := run(*r1, *r2, *apply, *report); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run(r1, r2 string, apply bool, reportPath string) error {
	if r1 == "" || r2 == "" {
		return errors.New("informe os dois relatórios: -r1 FORNECEDORES_E_CLIENTES.PDF -r2 PRAZOS_DE_VENCIMENTO...PDF")
	}
	fmt.Println("Lendo os PDFs (pode levar um minuto)...")
	l1, err := legacy.PDFLines(r1)
	if err != nil {
		return err
	}
	l2, err := legacy.PDFLines(r2)
	if err != nil {
		return err
	}
	detail, terms := legacy.ParseDetail(l1), legacy.ParseTerms(l2)
	if len(detail) == 0 {
		return errors.New("nenhum cadastro lido no -r1: confira se é o relatório de clientes com endereço")
	}
	if len(terms) == 0 {
		return errors.New("nenhum cadastro lido no -r2: confira se é o relatório de prazos")
	}
	plan := legacy.BuildPartyPlan(detail, terms)

	ctx := context.Background()
	pool, err := postgres.Connect(ctx, config.Load().DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}
	dbx := postgres.NewDB(pool)

	// Municípios: o relatório traz o nome sem acento e às vezes cortado.
	var cities map[string]int32
	var byUF map[string][]cityRow
	if err := dbx.InReadTx(ctx, func(tx postgres.Tx) error {
		cities, byUF, err = loadCities(ctx, tx.Raw)
		return err
	}); err != nil {
		return err
	}
	cityOf := map[int]*int32{}
	for i, p := range plan.Parties {
		if p.City == "" || p.UF == "" {
			continue
		}
		if id, ok := findCity(cities, byUF, p.City, p.UF); ok {
			cityOf[i] = &id
		} else {
			plan.Issues = append(plan.Issues, legacy.Issue{Code: p.Document, Name: p.LegalName,
				Problem: fmt.Sprintf("município não encontrado (%s/%s): entra sem município", p.City, p.UF)})
		}
	}

	printSummary(plan, len(cityOf))
	fmt.Printf("Conferir:     %d itens → %s\n", len(plan.Issues)+len(plan.Skipped), reportPath)
	if err := writeReport(reportPath, plan); err != nil {
		return err
	}
	if !apply {
		fmt.Println("\nPrévia: nada foi gravado. Para gravar, rode de novo com apply=1 (make) ou -apply.")
		return nil
	}

	var created, filled, kept, termsCreated, suppliers int
	err = dbx.InTx(ctx, func(tx postgres.Tx) error {
		termIDs, n, err := ensureTerms(ctx, tx.Raw, plan)
		if err != nil {
			return err
		}
		termsCreated = n
		for i, p := range plan.Parties {
			c, f, err := upsert(ctx, tx.Raw, p, cityOf[i], termIDs[p.Prazo])
			if err != nil {
				return fmt.Errorf("%s %s: %w", p.Document, p.LegalName, err)
			}
			added, err := ensureSupplier(ctx, tx.Raw, p)
			if err != nil {
				return fmt.Errorf("%s %s (fornecedor): %w", p.Document, p.LegalName, err)
			}
			if added {
				suppliers++
				if !c {
					f = true
				}
			}
			switch {
			case c:
				created++
			case f:
				filled++
			default:
				kept++
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("\nGravado: %d clientes novos, %d completados, %d já estavam completos; %d condições de pagamento novas; %d marcados como fornecedor.\n",
		created, filled, kept, termsCreated, suppliers)
	fmt.Println("Próximo passo: conferir a lista. Fornecedor marcado por engano se desmarca na tela do cadastro.")
	return nil
}

func printSummary(plan *legacy.PartyPlan, withCity int) {
	inactive, types := 0, map[string]int{}
	for _, p := range plan.Parties {
		if p.Inactive {
			inactive++
		}
		types[p.CustomerType]++
	}
	why := map[string]int{}
	for _, s := range plan.Skipped {
		k := s.Problem
		if strings.HasPrefix(k, "CPF/CNPJ inválido") {
			k = "CPF/CNPJ inválido"
		}
		why[k]++
	}
	fmt.Printf("\nCadastros no relatório: %d\n", plan.Total)
	fmt.Printf("Clientes (CPF/CNPJ único): %d (%d inativos, %d com município)\n", len(plan.Parties), inactive, withCity)
	fmt.Printf("  tipo (pelo nome): %d varejo, %d supermercado, %d atacado/distribuidora, %d restaurante\n",
		types["retailer"], types["supermarket"], types["wholesaler"], types["restaurant"])
	fmt.Printf("  redes (matriz e filiais, mesma raiz de CNPJ): %d\n", plan.Chains)
	sup := 0
	for _, n := range plan.Suppliers {
		sup += n
	}
	fmt.Printf("Também fornecedores: %d\n", sup)
	byKind := map[string]int{}
	for k, n := range plan.Suppliers {
		if strings.HasPrefix(k, "fora do RJ") {
			k = "fora do RJ"
		}
		byKind[k] += n
	}
	fmt.Printf("  %d fora do RJ, %d CNAE agrícola, %d nome de produtor (sítio, fazenda, cooperativa...)\n",
		byKind["fora do RJ"], byKind["CNAE agrícola"], byKind["nome de produtor"])
	fmt.Printf("Ficam fora: %d\n", len(plan.Skipped))
	keys := make([]string, 0, len(why))
	for k := range why {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool { return why[keys[a]] > why[keys[b]] })
	for _, k := range keys {
		fmt.Printf("  %6d  %s\n", why[k], k)
	}
	days := make([]int, 0, len(plan.Prazos))
	for d := range plan.Prazos {
		days = append(days, d)
	}
	sort.Slice(days, func(a, b int) bool { return plan.Prazos[days[a]] > plan.Prazos[days[b]] })
	var top []string
	for _, d := range days[:min(6, len(days))] {
		top = append(top, fmt.Sprintf("%s: %d", termName(d), plan.Prazos[d]))
	}
	fmt.Printf("Prazos mais comuns: %s (%d prazos diferentes)\n", strings.Join(top, ", "), len(days))
}

// --- Municípios ----------------------------------------------------------------------

type cityRow struct {
	key string
	id  int32
}

func fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, _ := transform.String(t, s)
	out = strings.ToUpper(strings.Join(strings.Fields(strings.NewReplacer("'", " ", "-", " ").Replace(out)), " "))
	return out
}

func loadCities(ctx context.Context, tx pgx.Tx) (map[string]int32, map[string][]cityRow, error) {
	rows, err := tx.Query(ctx, `SELECT id, name, state_code FROM cities`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	exact, byUF := map[string]int32{}, map[string][]cityRow{}
	for rows.Next() {
		var id int32
		var name, uf string
		if err := rows.Scan(&id, &name, &uf); err != nil {
			return nil, nil, err
		}
		k := fold(name)
		exact[k+"|"+uf] = id
		byUF[uf] = append(byUF[uf], cityRow{k, id})
	}
	return exact, byUF, rows.Err()
}

// findCity: nome exato (sem acento) ou, se o relatório cortou o nome, o único
// município da UF que começa com ele. "S." e "STA" viram "SAO" e "SANTA".
func findCity(exact map[string]int32, byUF map[string][]cityRow, name, uf string) (int32, bool) {
	k := fold(name)
	for _, cand := range []string{k, expand(k)} {
		if id, ok := exact[cand+"|"+uf]; ok {
			return id, true
		}
	}
	for _, cand := range []string{k, expand(k)} {
		if len(cand) < 12 {
			continue
		}
		var found []int32
		for _, c := range byUF[uf] {
			if strings.HasPrefix(c.key, cand) {
				found = append(found, c.id)
			}
		}
		if len(found) == 1 {
			return found[0], true
		}
	}
	// Erro de digitação ("SAO GONSALO", "TERESSOPOLIS"): uma letra de diferença.
	if len(k) >= 8 {
		var found []int32
		for _, c := range byUF[uf] {
			if editDistance(k, c.key) <= 1 {
				found = append(found, c.id)
			}
		}
		if len(found) == 1 {
			return found[0], true
		}
	}
	return 0, false
}

// editDistance: quantas letras trocar, pôr ou tirar (Levenshtein; troca de
// duas letras vizinhas conta como uma).
func editDistance(a, b string) int {
	x, y := []rune(a), []rune(b)
	if d := len(x) - len(y); d > 2 || d < -2 {
		return 3
	}
	prev2 := make([]int, len(y)+1)
	prev := make([]int, len(y)+1)
	cur := make([]int, len(y)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(x); i++ {
		cur[0] = i
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(y)]
}

// Nomes antigos ou apelidos comuns nos cadastros do Rio.
var cityAlias = map[string]string{
	"PARATI": "PARATY", "MOJI MIRIM": "MOGI MIRIM", "MOJI GUACU": "MOGI GUACU", "MOJI DAS CRUZES": "MOGI DAS CRUZES",
	"CAMPOS": "CAMPOS DOS GOYTACAZES", "B.ROXO": "BELFORD ROXO", "B. ROXO": "BELFORD ROXO", "CAXIAS": "DUQUE DE CAXIAS",
	"RJ": "RIO DE JANEIRO", "RIO": "RIO DE JANEIRO", "S.J. MERITI": "SAO JOAO DE MERITI", "SJ MERITI": "SAO JOAO DE MERITI",
}

func expand(k string) string {
	if a, ok := cityAlias[k]; ok {
		return a
	}
	k = strings.NewReplacer("VISC.", "VISCONDE ", "B.JES.", "BOM JESUS ", "B.", "BOM ").Replace(k)
	w := strings.Fields(k)
	for i, x := range w {
		switch x {
		case "S.", "S":
			w[i] = "SAO"
		case "STA", "STA.":
			w[i] = "SANTA"
		case "STO", "STO.":
			w[i] = "SANTO"
		case "N.", "NSA":
			w[i] = "NOVA"
		}
	}
	return strings.Join(w, " ")
}

// --- Condições de pagamento ----------------------------------------------------------

func termName(days int) string {
	if days == 0 {
		return "À vista"
	}
	return fmt.Sprintf("%d dias", days)
}

// ensureTerms acha (ou cria) a condição de um prazo só para cada prazo do plano.
func ensureTerms(ctx context.Context, tx pgx.Tx, plan *legacy.PartyPlan) (map[int]int64, int, error) {
	out, created := map[int]int64{}, 0
	for days := range plan.Prazos {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM payment_terms WHERE days = ARRAY[$1]::smallint[] AND active`, days).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			name := termName(days)
			var taken bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payment_terms WHERE lower(name) = lower($1))`, name).Scan(&taken); err != nil {
				return nil, 0, err
			}
			if taken {
				name += " (sistema antigo)"
			}
			err = tx.QueryRow(ctx, `INSERT INTO payment_terms (name, days) VALUES ($1, ARRAY[$2]::smallint[]) RETURNING id`, name, days).Scan(&id)
			created++
		}
		if err != nil {
			return nil, 0, fmt.Errorf("condição de %d dias: %w", days, err)
		}
		out[days] = id
	}
	return out, created, nil
}

// --- Gravação ------------------------------------------------------------------------

func nz(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// upsert cria a pessoa e o papel de cliente. Se o CPF/CNPJ já existe, só
// completa os campos vazios (o que alguém ajustou na tela fica como está) e
// acrescenta o papel de cliente se faltar.
func upsert(ctx context.Context, tx pgx.Tx, p legacy.PartyPlanned, cityID *int32, termID int64) (created, filled bool, err error) {
	status := "active"
	if p.Inactive {
		status = "inactive"
	}
	var id int64
	err = tx.QueryRow(ctx, `SELECT id FROM parties WHERE document = $1`, p.Document).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO parties (person_type, document, legal_name, trade_name, state_registration,
				taxpayer_type, phone, postal_code, street, number, complement, district, city_id, notes)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING id`,
			p.PersonType, p.Document, p.LegalName, nz(p.TradeName), nz(p.IE), p.Taxpayer, nz(p.Phone), nz(p.CEP),
			nz(p.Street), nz(p.Number), nz(p.Complement), nz(p.District), cityID, p.Notes).Scan(&id)
		if err != nil {
			return false, false, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO customers (party_id, customer_type, status, default_payment_term_id)
			VALUES ($1, $2, $3, $4)`, id, p.CustomerType, status, termID)
		return err == nil, false, err
	}
	if err != nil {
		return false, false, err
	}
	tag, err := tx.Exec(ctx, `UPDATE parties SET
			trade_name = coalesce(trade_name, $2),
			state_registration = coalesce(state_registration, $3),
			taxpayer_type = CASE WHEN state_registration IS NULL AND $3::text IS NOT NULL THEN $4 ELSE taxpayer_type END,
			phone = coalesce(phone, $5),
			postal_code = coalesce(postal_code, $6),
			street = coalesce(street, $7),
			number = coalesce(number, $8),
			complement = coalesce(complement, $9),
			district = coalesce(district, $10),
			city_id = coalesce(city_id, $11),
			notes = coalesce(notes, $12)
		WHERE id = $1 AND (
			(trade_name IS NULL AND $2::text IS NOT NULL) OR (state_registration IS NULL AND $3::text IS NOT NULL) OR
			(phone IS NULL AND $5::text IS NOT NULL) OR (postal_code IS NULL AND $6::text IS NOT NULL) OR
			(street IS NULL AND $7::text IS NOT NULL) OR (number IS NULL AND $8::text IS NOT NULL) OR
			(complement IS NULL AND $9::text IS NOT NULL) OR (district IS NULL AND $10::text IS NOT NULL) OR
			(city_id IS NULL AND $11::int IS NOT NULL) OR notes IS NULL)`,
		id, nz(p.TradeName), nz(p.IE), p.Taxpayer, nz(p.Phone), nz(p.CEP), nz(p.Street), nz(p.Number),
		nz(p.Complement), nz(p.District), cityID, p.Notes)
	if err != nil {
		return false, false, err
	}
	filled = tag.RowsAffected() > 0
	tag, err = tx.Exec(ctx, `INSERT INTO customers (party_id, customer_type, status, default_payment_term_id)
		VALUES ($1, $2, $3, $4) ON CONFLICT (party_id) DO NOTHING`, id, p.CustomerType, status, termID)
	if err != nil {
		return false, false, err
	}
	if tag.RowsAffected() > 0 {
		filled = true
	}
	tag, err = tx.Exec(ctx, `UPDATE customers SET default_payment_term_id = $2
		WHERE party_id = $1 AND default_payment_term_id IS NULL`, id, termID)
	if err != nil {
		return false, false, err
	}
	return false, filled || tag.RowsAffected() > 0, nil
}

// ensureSupplier acrescenta o papel de fornecedor a quem o plano marcou (o
// cadastro continua cliente). Quem já é fornecedor fica como está. O prazo de
// compra fica em branco: o relatório só tem o prazo de venda.
func ensureSupplier(ctx context.Context, tx pgx.Tx, p legacy.PartyPlanned) (bool, error) {
	if p.SupplierReason == "" {
		return false, nil
	}
	status := "active"
	if p.Inactive {
		status = "inactive"
	}
	tag, err := tx.Exec(ctx, `INSERT INTO suppliers (party_id, supplier_type, status)
		SELECT id, $2, $3 FROM parties WHERE document = $1
		ON CONFLICT (party_id) DO NOTHING`, p.Document, p.SupplierType, status)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// --- Lista de conferência ------------------------------------------------------------

func writeReport(path string, plan *legacy.PartyPlan) error {
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF") // BOM: o Excel abre com acentos
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	_ = w.Write([]string{"situação", "CPF/CNPJ ou apelido", "nome no sistema antigo", "o que conferir"})
	for _, i := range plan.Issues {
		_ = w.Write([]string{"entra, conferir", i.Code, i.Name, i.Problem})
	}
	for _, i := range plan.Skipped {
		_ = w.Write([]string{"fica fora", i.Code, i.Name, i.Problem})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}
