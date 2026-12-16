// Command import-products traz os produtos do sistema antigo a partir dos
// dois relatórios de mercadorias em PDF (o sistema atual não exporta planilha):
//
//	relatório 1 "ALIQUOTAS DE ICMS: COMPLETO - ATIVAS": ativos, ICMS e variações
//	relatório 2 "ALIQUOTAS DE ICMS: COMPLETO": NCM, PIS e COFINS
//
// Sem -apply, só mostra o que vai fazer e grava a lista de conferência (CSV).
// Com -apply, grava tudo numa transação: grupos fiscais (não validados pelo
// contador) e os produtos com o código antigo. Pode rodar de novo: o produto
// que já existe (mesmo código) não é duplicado; só completa o que estiver
// vazio (NCM, grupo fiscal, observações).
//
// Uso: make import-products r1=MERCADORIAS.PDF r2=MERCADORIAS_2.PDF [apply=1]
//
// Lê PDF com o pdftotext (pacote poppler-utils) ou o texto já extraído (.txt).
package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/config"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/legacy"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

func main() {
	r1 := flag.String("r1", "", "report 1 (ICMS, active products): .pdf or .txt")
	r2 := flag.String("r2", "", "report 2 (NCM, PIS, COFINS): .pdf or .txt")
	apply := flag.Bool("apply", false, "write to the database (without it: preview only)")
	report := flag.String("report", "importacao-produtos-conferencia.csv", "where to write the review list (CSV)")
	flag.Parse()
	if err := run(*r1, *r2, *apply, *report); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run(r1Path, r2Path string, apply bool, reportPath string) error {
	if r1Path == "" || r2Path == "" {
		return errors.New("informe os dois relatórios: -r1 MERCADORIAS.PDF -r2 MERCADORIAS_2.PDF")
	}
	t1, err := readText(r1Path)
	if err != nil {
		return err
	}
	t2, err := readText(r2Path)
	if err != nil {
		return err
	}
	rep1, bad1, err := legacy.ParseReport1(bytes.NewReader(t1))
	if err != nil {
		return err
	}
	rep2, bad2, err := legacy.ParseReport2(bytes.NewReader(t2))
	if err != nil {
		return err
	}
	if len(rep1) == 0 || len(rep2) == 0 {
		return errors.New("nenhum produto lido: confira se -r1 é o relatório de ICMS (ativas) e -r2 o de NCM/PIS/COFINS")
	}
	plan := legacy.BuildPlan(rep1, rep2)
	for _, l := range bad1 {
		plan.Issues = append(plan.Issues, legacy.Issue{Problem: "linha do relatório 1 não entendida (não entrou): " + strings.TrimSpace(l)})
	}
	for _, l := range bad2 {
		plan.Issues = append(plan.Issues, legacy.Issue{Problem: "linha do relatório 2 não entendida: " + strings.TrimSpace(l)})
	}

	// Resumo.
	cats := map[string]int{}
	vars := 0
	for _, p := range plan.Products {
		cats[p.Category]++
		vars += len(p.Variations)
	}
	fmt.Printf("Relatório 1: %d produtos ativos · Relatório 2: %d produtos\n", len(rep1), len(rep2))
	fmt.Printf("Entram:      %d produtos (frutas %d, legumes %d, verduras %d, ovos %d, outros %d)\n",
		len(plan.Products), cats["fruit"], cats["vegetable"], cats["leafy"], cats["egg"], cats["other"])
	fmt.Printf("Ficam fora:  %d (quebra de mercado e despesas) + %d só no relatório completo (desativados)\n", len(plan.Skipped), len(plan.OnlyIn2))
	fmt.Printf("Variações:   %d (guardadas nas observações de cada produto)\n", vars)
	fmt.Println("Tratamento fiscal (vira grupo fiscal, NÃO validado pelo contador):")
	keys := make([]legacy.TaxKey, 0, len(plan.TaxCombos))
	for k := range plan.TaxCombos {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return plan.TaxCombos[keys[i]] > plan.TaxCombos[keys[j]] })
	for _, k := range keys {
		fmt.Printf("  %4d  %s\n", plan.TaxCombos[k], k.Label())
	}
	fmt.Printf("Conferir:    %d itens → %s\n", len(plan.Issues), reportPath)
	if err := writeReport(reportPath, plan); err != nil {
		return err
	}
	if !apply {
		fmt.Println("\nPrévia: nada foi gravado. Para gravar, rode de novo com apply=1 (make) ou -apply.")
		return nil
	}

	ctx := context.Background()
	pool, err := postgres.Connect(ctx, config.Load().DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}
	var created, filled, kept, groupsCreated int
	err = postgres.NewDB(pool).InTx(ctx, func(tx postgres.Tx) error {
		groups, n, err := ensureGroups(ctx, tx, plan)
		if err != nil {
			return err
		}
		groupsCreated = n
		for _, p := range plan.Products {
			gid := groupFor(groups, p)
			notes := p.Notes
			cur, err := tx.GetProductByCode(ctx, p.Code)
			if err == nil {
				// Só completa o que está vazio (o que alguém ajustou na tela fica).
				missing := (cur.Ncm == nil && p.NCM != nil) || (cur.TaxGroupID == nil && gid != nil) || cur.Notes == nil
				if !missing {
					kept++
					continue
				}
				if err := tx.FillImportedProduct(ctx, db.FillImportedProductParams{ID: cur.ID, Ncm: p.NCM, TaxGroupID: gid, Notes: &notes}); err != nil {
					return err
				}
				filled++
				continue
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			code := p.Code
			if _, err := tx.CreateProduct(ctx, db.CreateProductParams{
				Code: &code, Name: p.Name, Category: p.Category, StockUnit: p.StockUnit, NominalWeightKg: p.WeightKg,
				SellsByWeight: p.SellsByWeigh, Ncm: p.NCM, Active: true, Notes: &notes, TaxGroupID: gid, SelectCriteria: []string{},
			}); err != nil {
				return fmt.Errorf("%s %s: %w", p.Code, p.Name, err)
			}
			created++
		}
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("\nGravado: %d produtos novos, %d completados, %d já estavam completos; %d grupos fiscais novos.\n", created, filled, kept, groupsCreated)
	fmt.Println("Próximo passo: o contador confere os grupos fiscais (Configuração fiscal → Grupos).")
	return nil
}

// Grupos fiscais: hortifrúti fresco isento usa o "Hortifrúti in natura" que já
// existe; ovos, o "Ovos"; o resto, um grupo por tratamento ("Sistema antigo: ...").
const (
	hortiName = "Hortifrúti in natura"
	eggsName  = "Ovos"
)

func groupName(p legacy.Planned) string {
	exempt := p.Tax.ICMS == "ISENTO" && p.Tax.PISCST == "06" && p.Tax.COFINSCST == "06"
	switch {
	case p.Tax.ICMS == "":
		return ""
	case p.Category == "egg" && exempt:
		return eggsName
	case exempt && (p.Category == "fruit" || p.Category == "vegetable" || p.Category == "leafy"):
		return hortiName
	}
	return "Sistema antigo: " + p.Tax.Label()
}

func groupFor(groups map[string]int64, p legacy.Planned) *int64 {
	if id, ok := groups[groupName(p)]; ok {
		return &id
	}
	return nil
}

func ensureGroups(ctx context.Context, tx postgres.Tx, plan *legacy.Plan) (map[string]int64, int, error) {
	existing, err := tx.ListTaxGroups(ctx)
	if err != nil {
		return nil, 0, err
	}
	out := map[string]int64{}
	for _, g := range existing {
		out[g.Name] = g.ID
	}
	created := 0
	keyOf := map[string]legacy.TaxKey{}
	for _, p := range plan.Products {
		if n := groupName(p); n != "" {
			keyOf[n] = p.Tax
		}
	}
	names := make([]string, 0, len(keyOf))
	for n := range keyOf {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		k := keyOf[name]
		id, ok := out[name]
		if !ok {
			desc := fmt.Sprintf("Criado pela importação do sistema antigo (%s). Confira com o contador antes de emitir nota.", k.Label())
			id, err = tx.CreateTaxGroup(ctx, db.CreateTaxGroupParams{Name: name, Description: &desc})
			if err != nil {
				return nil, 0, err
			}
			out[name] = id
			created++
		}
		// Regras só se o grupo ainda não tiver (não mexe no que alguém já ajustou).
		rules, err := tx.ListTaxRules(ctx, []int64{id})
		if err != nil {
			return nil, 0, err
		}
		if len(rules) > 0 {
			continue
		}
		icmsCST, icmsRate := "40", money.Percent(0)
		if k.ICMS != "ISENTO" {
			icmsCST = "00"
			if icmsRate, err = money.ParsePercent(strings.ReplaceAll(k.ICMS, ",", ".")); err != nil {
				return nil, 0, err
			}
		}
		pis, err := money.ParsePercent(strings.ReplaceAll(k.PISRate, ",", "."))
		if err != nil {
			return nil, 0, err
		}
		cofins, err := money.ParsePercent(strings.ReplaceAll(k.COFINSRate, ",", "."))
		if err != nil {
			return nil, 0, err
		}
		// Só a venda dentro do estado: a interestadual o contador define.
		if err := tx.CreateTaxRule(ctx, db.CreateTaxRuleParams{
			TaxGroupID: id, Destination: "internal", Cfop: "5102", IcmsCst: icmsCST, IcmsRate: icmsRate,
			PisCst: k.PISCST, PisRate: pis, CofinsCst: k.COFINSCST, CofinsRate: cofins,
		}); err != nil {
			return nil, 0, err
		}
	}
	return out, created, nil
}

// readText: o texto do relatório (PDF pelo pdftotext -layout, ou .txt).
func readText(path string) ([]byte, error) {
	if !strings.EqualFold(filepath.Ext(path), ".pdf") {
		return os.ReadFile(path)
	}
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return nil, errors.New("para ler PDF, instale o pdftotext: sudo apt install poppler-utils")
	}
	var out, stderr bytes.Buffer
	cmd := exec.Command(bin, "-layout", "-enc", "UTF-8", path, "-")
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("lendo %s: %v %s", path, err, stderr.String())
	}
	return out.Bytes(), nil
}

// writeReport: a lista de conferência (abre no Excel/LibreOffice).
func writeReport(path string, plan *legacy.Plan) error {
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF") // BOM: o Excel abre com acentos
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	_ = w.Write([]string{"situação", "código", "nome no sistema antigo", "o que conferir"})
	write := func(kind string, list []legacy.Issue) {
		for _, i := range list {
			_ = w.Write([]string{kind, i.Code, i.Name, i.Problem})
		}
	}
	write("entra, conferir", plan.Issues)
	write("fica fora", plan.Skipped)
	write("fica fora", plan.OnlyIn2)
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	return writeFile(path, buf.Bytes())
}

func writeFile(path string, b []byte) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, bytes.NewReader(b)); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
