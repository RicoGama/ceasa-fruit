// Command seed-demo insere dados de exemplo para testar e demonstrar o
// sistema: fornecedores, clientes e produtos de hortifrúti (LFV: legumes,
// frutas e verduras). Os nomes, documentos, e-mails e telefones são
// fictícios (CPF e CNPJ com dígito verificador válido, gerados aqui).
//
// Pode rodar quantas vezes quiser: o que já existe (mesmo CPF/CNPJ, ou mesmo
// produto + variedade + classificação) é pulado, nada é duplicado nem
// alterado.
//
// Uso: make seed-demo                       (tudo)
//
//	make seed-demo only=suppliers      (só fornecedores)
//	make seed-demo only=customers      (só clientes)
//	make seed-demo only=products       (só produtos)
//
// NÃO use em produção: os cadastros são de mentira.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/config"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/queue"
)

func main() {
	only := flag.String("only", "", "suppliers, customers or products (empty = all)")
	flag.Parse()
	if err := run(context.Background(), *only); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, only string) error {
	switch only {
	case "", "suppliers", "customers", "products":
	default:
		return fmt.Errorf("only=%q: use suppliers, customers ou products", only)
	}
	pool, err := postgres.Connect(ctx, config.Load().DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}
	if err := queue.Migrate(ctx, pool); err != nil {
		return err
	}
	steps := []struct {
		name string
		fn   func(context.Context, pgx.Tx) (int, int, error)
	}{
		{"suppliers", seedSuppliers},
		{"customers", seedCustomers},
		{"products", seedProducts},
	}
	labels := map[string]string{"suppliers": "Fornecedores", "customers": "Clientes", "products": "Produtos"}
	for _, s := range steps {
		if only != "" && only != s.name {
			continue
		}
		var created, skipped int
		err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
			var err error
			created, skipped, err = s.fn(ctx, tx)
			return err
		})
		if err != nil {
			return fmt.Errorf("%s: %w", labels[s.name], err)
		}
		fmt.Printf("%-13s %2d criados, %2d já existiam\n", labels[s.name]+":", created, skipped)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Pessoas (fornecedores e clientes)
// ---------------------------------------------------------------------------

type person struct {
	personType   string // individual | company
	docBase      string // CNPJ: 12 dígitos; CPF: 9 dígitos (os verificadores são calculados)
	legalName    string
	tradeName    string
	ie           string // inscrição estadual (vazio = não contribuinte)
	email, phone string
	cep, street  string
	number       string
	district     string
	city, uf     string
	kind         string // supplier_type ou customer_type
	consignment  string // fornecedor em consignação: a comissão (%); vazio = compra direta
	pavilion     string
	box          string
}

var suppliers = []person{
	{personType: "company", docBase: "452187630001", legalName: "Sítio Boa Esperança Hortaliças Ltda", tradeName: "Sítio Boa Esperança",
		ie: "79153842", email: "contato@sitioboaesperanca.exemplo", phone: "21987654321", cep: "25960000", street: "Estrada Teresópolis-Friburgo",
		number: "km 12", district: "Vargem Grande", city: "Teresópolis", uf: "RJ", kind: "producer", consignment: "10"},
	{personType: "company", docBase: "318264570001", legalName: "Fazenda Vale Verde Hortifrútis Ltda", tradeName: "Fazenda Vale Verde",
		ie: "79264153", email: "vendas@valeverde.exemplo", phone: "22998123456", cep: "28600000", street: "Estrada do Cônego",
		number: "s/n", district: "Conselheiro Paulino", city: "Nova Friburgo", uf: "RJ", kind: "producer"},
	{personType: "company", docBase: "274915380001", legalName: "Cooperativa Agrícola Serrana", tradeName: "Coop Serrana",
		ie: "79375264", email: "comercial@coopserrana.exemplo", phone: "24992345678", cep: "25750000", street: "Rua dos Produtores",
		number: "250", district: "Itaipava", city: "Petrópolis", uf: "RJ", kind: "cooperative"},
	{personType: "company", docBase: "193846250001", legalName: "Frutas do Vale do São Francisco Comércio Ltda", tradeName: "Frutas do Vale",
		ie: "054321987", email: "pedidos@frutasdovale.exemplo", phone: "87991234567", cep: "56300000", street: "Avenida das Nações",
		number: "1800", district: "Distrito Industrial", city: "Petrolina", uf: "PE", kind: "wholesaler", pavilion: "11", box: "28"},
	{personType: "company", docBase: "386172540001", legalName: "Bananicultura Ribeira Ltda", tradeName: "Banana Ribeira",
		ie: "386172540119", email: "contato@bananaribeira.exemplo", phone: "13997654321", cep: "11900000", street: "Rodovia Régis Bittencourt",
		number: "km 449", district: "Zona Rural", city: "Registro", uf: "SP", kind: "producer", consignment: "12"},
}

var customers = []person{
	{personType: "company", docBase: "521846370001", legalName: "Supermercado Bom Preço Ltda", tradeName: "Bom Preço",
		ie: "86123457", email: "compras@bompreco.exemplo", phone: "2133334455", cep: "21040000", street: "Avenida Brasil",
		number: "4500", district: "Bonsucesso", city: "Rio de Janeiro", uf: "RJ", kind: "supermarket"},
	{personType: "company", docBase: "437261850001", legalName: "Hortifruti Quitanda da Praça Ltda", tradeName: "Quitanda da Praça",
		ie: "86234568", email: "quitandadapraca@exemplo.test", phone: "21976543210", cep: "24220000", street: "Rua Moreira César",
		number: "120", district: "Icaraí", city: "Niterói", uf: "RJ", kind: "retailer"},
	{personType: "company", docBase: "628415730001", legalName: "Restaurante Sabor Carioca Ltda", tradeName: "Sabor Carioca",
		email: "cozinha@saborcarioca.exemplo", phone: "2125556677", cep: "20031000", street: "Rua da Assembleia",
		number: "35", district: "Centro", city: "Rio de Janeiro", uf: "RJ", kind: "restaurant"},
	{personType: "company", docBase: "715382640001", legalName: "Mercadinho São Jorge Ltda", tradeName: "Mercadinho São Jorge",
		ie: "86345679", email: "mercadinhosaojorge@exemplo.test", phone: "21965432109", cep: "25010000", street: "Rua José de Alvarenga",
		number: "410", district: "Centro", city: "Duque de Caxias", uf: "RJ", kind: "retailer"},
	{personType: "individual", docBase: "418526397", legalName: "Maria das Graças Souza", tradeName: "Graça da Feira",
		email: "gracadafeira@exemplo.test", phone: "21954321098", cep: "21310000", street: "Rua Carolina Machado",
		number: "88", district: "Madureira", city: "Rio de Janeiro", uf: "RJ", kind: "street_vendor"},
}

func seedSuppliers(ctx context.Context, tx pgx.Tx) (int, int, error) {
	return seedPeople(ctx, tx, suppliers, func(id int64, p person) error {
		mode, commission := "direct", any(nil)
		if p.consignment != "" {
			mode, commission = "consignment", p.consignment
		}
		_, err := tx.Exec(ctx, `INSERT INTO suppliers (party_id, supplier_type, default_purchase_mode, consignment_commission, ceasa_pavilion, ceasa_box)
			VALUES ($1, $2, $3, $4, nullif($5, ''), nullif($6, '')) ON CONFLICT DO NOTHING`, id, p.kind, mode, commission, p.pavilion, p.box)
		return err
	})
}

func seedCustomers(ctx context.Context, tx pgx.Tx) (int, int, error) {
	return seedPeople(ctx, tx, customers, func(id int64, p person) error {
		_, err := tx.Exec(ctx, `INSERT INTO customers (party_id, customer_type, ceasa_pavilion, ceasa_box)
			VALUES ($1, $2, nullif($3, ''), nullif($4, '')) ON CONFLICT DO NOTHING`, id, p.kind, p.pavilion, p.box)
		return err
	})
}

// seedPeople cria a pessoa (se o CPF/CNPJ ainda não existe) e o papel dela.
func seedPeople(ctx context.Context, tx pgx.Tx, list []person, role func(int64, person) error) (int, int, error) {
	created, skipped := 0, 0
	for _, p := range list {
		doc := withCheckDigits(p.docBase)
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM parties WHERE document = $1`, doc).Scan(&id)
		if err == nil {
			skipped++
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, 0, err
		}
		taxpayer := "non_taxpayer"
		if p.ie != "" {
			taxpayer = "taxpayer"
		}
		pixType := "cnpj"
		if p.personType == "individual" {
			pixType = "cpf"
		}
		err = tx.QueryRow(ctx, `INSERT INTO parties (person_type, document, legal_name, trade_name, state_registration, taxpayer_type,
				email, phone, whatsapp, postal_code, street, number, district, city_id, pix_key_type, pix_key, notes)
			VALUES ($1, $2, $3, $4, nullif($5, ''), $6, $7, $8, $8, $9, $10, $11, $12,
				(SELECT id FROM cities WHERE unaccent(lower(name)) = unaccent(lower($13)) AND state_code = $14 LIMIT 1),
				$15, $16, 'Cadastro de exemplo (seed-demo)')
			RETURNING id`,
			p.personType, doc, p.legalName, p.tradeName, p.ie, taxpayer, p.email, p.phone, p.cep, p.street, p.number, p.district,
			p.city, p.uf, pixType, doc).Scan(&id)
		if err != nil {
			return 0, 0, fmt.Errorf("%s: %w", p.legalName, err)
		}
		if err := role(id, p); err != nil {
			return 0, 0, fmt.Errorf("%s: %w", p.legalName, err)
		}
		created++
	}
	return created, skipped, nil
}

// withCheckDigits completa um CNPJ (12 dígitos) ou CPF (9 dígitos) com os dois
// dígitos verificadores (módulo 11).
func withCheckDigits(base string) string {
	weights := func(n int, cnpj bool) []int {
		var w []int
		if cnpj {
			w = []int{6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}[13-n:]
		} else {
			for i := n + 1; i >= 2; i-- {
				w = append(w, i)
			}
		}
		return w
	}
	cnpj := len(base) == 12
	doc := base
	for range 2 {
		w := weights(len(doc), cnpj)
		sum := 0
		for i, c := range doc {
			sum += int(c-'0') * w[i]
		}
		d := 11 - sum%11
		if d >= 10 {
			d = 0
		}
		doc += strconv.Itoa(d)
	}
	return doc
}

// ---------------------------------------------------------------------------
// Produtos (LFV)
// ---------------------------------------------------------------------------

type product struct {
	code, name, variety, grade string
	category                   string // fruit | vegetable | leafy
	unit                       string // box | kg | unit | bag | bunch | tray
	weight                     string // peso médio (kg) de uma unidade de estoque; vazio = não informado
	byWeight                   bool   // também vende a quilo
	ncm                        string
	shelfLife                  int // validade em dias, a partir da entrada
}

// NCM: o código usual de cada produto in natura. Confira com o contador antes
// de usar em nota fiscal de verdade.
var products = []product{
	// Legumes
	{"TOM-ITA", "Tomate", "Italiano", "Extra AA", "vegetable", "box", "20", true, "07020000", 7},
	{"TOM-CAR", "Tomate", "Carmem", "Extra A", "vegetable", "box", "20", true, "07020000", 7},
	{"BAT-ING", "Batata", "Inglesa", "Especial", "vegetable", "bag", "25", true, "07019000", 20},
	{"BAT-DOC", "Batata-doce", "Rosada", "", "vegetable", "box", "20", true, "07142000", 20},
	{"CEB-NAC", "Cebola", "Nacional", "Caixa 3", "vegetable", "bag", "20", true, "07031019", 30},
	{"ALH-ROX", "Alho", "Roxo", "Classe 6", "vegetable", "box", "10", true, "07032090", 60},
	{"CEN-NAC", "Cenoura", "", "Extra A", "vegetable", "box", "20", true, "07061000", 15},
	{"BET-NAC", "Beterraba", "", "Extra A", "vegetable", "box", "20", true, "07069000", 15},
	{"PEP-JAP", "Pepino", "Japonês", "", "vegetable", "box", "20", true, "07070000", 7},
	{"PIM-VER", "Pimentão", "Verde", "Extra", "vegetable", "box", "12", true, "07096000", 10},
	{"ABO-ITA", "Abobrinha", "Italiana", "Extra", "vegetable", "box", "18", true, "07099300", 7},
	{"ABO-JAP", "Abóbora", "Japonesa (cabotiá)", "", "vegetable", "kg", "", false, "07099300", 30},
	{"BER-NAC", "Berinjela", "", "Extra", "vegetable", "box", "12", true, "07093000", 7},
	{"CHU-NAC", "Chuchu", "", "Extra", "vegetable", "box", "20", true, "07099990", 10},
	{"QUI-NAC", "Quiabo", "", "", "vegetable", "box", "12", true, "07099990", 5},
	{"VAG-MAN", "Vagem", "Manteiga", "", "vegetable", "box", "10", true, "07082000", 5},
	{"MAN-AIP", "Aipim", "Amarelo", "", "vegetable", "box", "20", true, "07141000", 5},
	{"INH-NAC", "Inhame", "", "", "vegetable", "box", "20", true, "07144000", 20},
	{"GEN-NAC", "Gengibre", "", "", "vegetable", "kg", "", false, "09101100", 30},
	// Verduras
	{"ALF-CRE", "Alface", "Crespa", "", "leafy", "box", "4", false, "07051900", 3},
	{"ALF-AME", "Alface", "Americana", "", "leafy", "box", "6", false, "07051100", 5},
	{"REP-VER", "Repolho", "Verde", "", "leafy", "bag", "20", true, "07049000", 15},
	{"COU-MAN", "Couve", "Manteiga", "", "leafy", "bunch", "0.3", false, "07049000", 3},
	{"BRO-NIN", "Brócolis", "Ninja", "", "leafy", "box", "8", false, "07041000", 5},
	{"CFL-NAC", "Couve-flor", "", "", "leafy", "box", "10", false, "07041000", 5},
	{"RUC-NAC", "Rúcula", "", "", "leafy", "bunch", "0.25", false, "07099990", 3},
	{"ESP-NAC", "Espinafre", "", "", "leafy", "bunch", "0.3", false, "07097000", 3},
	{"CHV-NAC", "Cheiro-verde", "", "", "leafy", "bunch", "0.15", false, "07099990", 3},
	// Frutas
	{"BAN-PRA", "Banana", "Prata", "Primeira", "fruit", "box", "20", true, "08039000", 6},
	{"BAN-NAN", "Banana", "Nanica", "Primeira", "fruit", "box", "20", true, "08039000", 6},
	{"LAR-PER", "Laranja", "Pera", "", "fruit", "box", "22", true, "08051000", 15},
	{"LAR-LIM", "Laranja", "Lima", "", "fruit", "box", "22", true, "08051000", 15},
	{"TAN-PON", "Tangerina", "Ponkan", "", "fruit", "box", "20", true, "08052100", 12},
	{"LIM-TAH", "Limão", "Tahiti", "", "fruit", "box", "20", true, "08055000", 15},
	{"MAC-GAL", "Maçã", "Gala", "Cat. 1 cal. 110", "fruit", "box", "18", true, "08081000", 30},
	{"MAC-FUJ", "Maçã", "Fuji", "Cat. 1 cal. 120", "fruit", "box", "18", true, "08081000", 30},
	{"PER-WIL", "Pera", "Williams", "", "fruit", "box", "18", true, "08083000", 20},
	{"UVA-THO", "Uva", "Thompson (sem semente)", "", "fruit", "box", "8", false, "08061000", 7},
	{"UVA-NIA", "Uva", "Niágara", "", "fruit", "box", "6", false, "08061000", 5},
	{"MAN-PAL", "Manga", "Palmer", "", "fruit", "box", "6", true, "08045020", 7},
	{"MAM-FOR", "Mamão", "Formosa", "", "fruit", "box", "15", true, "08072000", 5},
	{"MAM-PAP", "Mamão", "Papaya", "", "fruit", "box", "10", true, "08072000", 5},
	{"MEL-ROM", "Melancia", "", "", "fruit", "kg", "", false, "08071100", 10},
	{"MLO-AMA", "Melão", "Amarelo", "Tipo 6", "fruit", "box", "13", true, "08071900", 15},
	{"ABX-PER", "Abacaxi", "Pérola", "Graúdo", "fruit", "unit", "1.6", false, "08043000", 7},
	{"ABA-NAC", "Abacate", "Breda", "", "fruit", "box", "20", true, "08044000", 7},
	{"MOR-NAC", "Morango", "", "", "fruit", "tray", "0.25", false, "08101000", 3},
	{"MAR-AZE", "Maracujá", "Azedo", "", "fruit", "box", "12", true, "08109000", 10},
	{"GOI-VER", "Goiaba", "Vermelha", "", "fruit", "box", "12", true, "08045010", 5},
	{"COC-VER", "Coco", "Verde", "", "fruit", "unit", "2", false, "08011900", 10},
}

func seedProducts(ctx context.Context, tx pgx.Tx) (int, int, error) {
	var taxGroup *int64
	if err := tx.QueryRow(ctx, `SELECT id FROM tax_groups WHERE name = 'Hortifrúti in natura'`).Scan(&taxGroup); err != nil &&
		!errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, err
	}
	created, skipped := 0, 0
	for _, p := range products {
		var weight any
		if p.weight != "" {
			weight = p.weight
		}
		tag, err := tx.Exec(ctx, `INSERT INTO products (code, name, variety, grade, category, stock_unit, nominal_weight_kg, sells_by_weight,
				ncm, origin, shelf_life_days, tax_group_id, notes)
			SELECT $1, $2, nullif($3, ''), nullif($4, ''), $5, $6, $7, $8, $9, 0, $10, $11, 'Cadastro de exemplo (seed-demo)'
			WHERE NOT EXISTS (
				SELECT 1 FROM products
				WHERE (lower(name), lower(coalesce(variety, '')), lower(coalesce(grade, ''))) = (lower($2), lower($3), lower($4))
				   OR upper(code) = upper($1))`,
			p.code, p.name, p.variety, p.grade, p.category, p.unit, weight, p.byWeight, p.ncm, p.shelfLife, taxGroup)
		if err != nil {
			return 0, 0, fmt.Errorf("%s %s: %w", p.name, p.variety, err)
		}
		if tag.RowsAffected() == 0 {
			skipped++
			continue
		}
		created++
	}
	return created, skipped, nil
}
