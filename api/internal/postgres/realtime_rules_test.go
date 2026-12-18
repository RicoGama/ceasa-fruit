package postgres_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// REGRA DO PROJETO: tempo real em tudo. Toda tabela tem um gatilho que avisa
// as telas (migration 00007) na criação, na alteração e na exclusão. A
// inativação (exclusão lógica) é um UPDATE, então já está coberta.
//
// Este teste lê o banco depois das migrations e reprova tabela nova sem
// gatilho. Se a tabela realmente não precisa (não aparece em tela nenhuma),
// ponha-a em notRealtime com o motivo.
var notRealtime = map[string]string{
	"cities":                 "lista fixa do IBGE (migration 00001)",
	"states":                 "lista fixa do IBGE (migration 00001)",
	"sessions":               "sessões de login; quem vê os acessos é o access_log",
	"password_reset_tokens":  "links de troca de senha, nunca aparecem em tela",
	"portal_sessions":        "sessões da área do cliente; o access_log cobre",
	"portal_password_tokens": "links de senha da área do cliente, nunca aparecem em tela",
	"goose_db_version":       "controle das migrations",
	"idempotency_keys":       "controle de pedidos repetidos, nunca aparece em tela",
	// Lista do Banco Central: atualizada em lote (centenas de linhas de uma vez)
	// pela sincronização semanal; avisar linha a linha inundaria as telas.
	"financial_institutions":      "lista do Banco Central, atualizada em lote pela sincronização",
	"financial_institutions_sync": "situação da sincronização da lista de bancos",
	// itens e parcelas mudam junto com a venda, que avisa (sales_notify)
	"sale_items":   "gravados na mesma transação da venda, que já avisa",
	"sale_numbers": "contador da numeração",
	// itens da proposta: gravados com ela, que avisa (proposals_notify)
	"proposal_items": "gravados na mesma transação da proposta, que já avisa",
	// cada movimentação muda o saldo do lote na mesma transação, e o lote avisa
	"stock_movements": "gravadas junto com o saldo do lote, que já avisa",
	"invoice_items":   "gravados junto com a nota, que já avisa",
	"web_order_items": "gravados junto com o pedido do site, que já avisa",
	// anexos e linha do tempo da caixa de entrada: gravados junto com o
	// pedido recebido, que já avisa (inbox_orders_notify)
	"inbox_attachments":     "gravados junto com o pedido recebido, que já avisa",
	"inbox_mail_state":      "situação da leitura do pedidos@; a tela lê junto com os contadores",
	"portal_sync":           "situação da troca de dados com a área do cliente no site; só o servidor lê",
	"portal_sync_customers": "hash do último envio de cada cliente ao site; uso interno do envio",
	// linhas e células do mapa: gravadas junto com o mapa, que já avisa
	"store_order_lines": "gravadas junto com o mapa, que já avisa",
	"store_order_cells": "gravadas junto com o mapa, que já avisa",
}

// Tabelas que avisam só em parte das operações, de propósito.
var partialRealtime = map[string]struct{ ops, why string }{
	"company":      {"IU", "registro único: nunca é apagado"},
	"access_log":   {"IU", "histórico: nunca é apagado"},
	"fleet_sync":   {"IU", "registro único da situação da sincronização"},
	"site_sync":    {"IU", "registro único da situação do envio ao site"},
	"audit_log":    {"I", "o histórico só recebe linhas novas"},
	"inbox_events": {"I", "a linha do tempo só recebe linhas novas"},
	// A pessoa nasce junto com o papel (o INSERT de suppliers/customers avisa)
	// e, se apagada, a cascata apaga o papel, que avisa o DELETE.
	"parties": {"U", "avisa pelo papel (fornecedor/cliente)"},
}

func TestEveryTableNotifiesChanges(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := postgres.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}

	// Para cada tabela: quais operações (I, U, D) têm um gatilho que chama
	// uma função notify_* (notify_change, notify_party_change...).
	rows, err := pool.Query(ctx, `
		SELECT c.relname,
		       coalesce(bool_or(tg.tgtype & 4 > 0), false)  AS on_insert,
		       coalesce(bool_or(tg.tgtype & 16 > 0), false) AS on_update,
		       coalesce(bool_or(tg.tgtype & 8 > 0), false)  AS on_delete
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = 'public'
		LEFT JOIN pg_trigger tg ON tg.tgrelid = c.oid AND NOT tg.tgisinternal
		     AND tg.tgfoid IN (SELECT oid FROM pg_proc WHERE proname LIKE 'notify\_%')
		WHERE c.relkind = 'r'
		  AND c.relname NOT LIKE 'river\_%'   -- tabelas da fila (biblioteca River)
		  AND c.relname NOT LIKE 'tx\_test%'  -- tabela temporária de outro teste
		GROUP BY c.relname
		ORDER BY c.relname`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var seen []string
	for rows.Next() {
		var name string
		var ins, upd, del bool
		if err := rows.Scan(&name, &ins, &upd, &del); err != nil {
			t.Fatal(err)
		}
		seen = append(seen, name)
		var ops strings.Builder
		for _, o := range []struct {
			on bool
			c  string
		}{{ins, "I"}, {upd, "U"}, {del, "D"}} {
			if o.on {
				ops.WriteString(o.c)
			}
		}
		want := "IUD"
		if p, ok := partialRealtime[name]; ok {
			want = p.ops
		}
		if _, skip := notRealtime[name]; skip {
			want = ""
		}
		if ops.String() != want {
			t.Errorf("table %s notifies %q, want %q: add a trigger like "+
				"`CREATE TRIGGER %s_notify AFTER INSERT OR UPDATE OR DELETE ON %s FOR EACH ROW EXECUTE FUNCTION notify_change('<topic>', 'id')` "+
				"(or list it in notRealtime/partialRealtime with the reason)", name, ops.String(), want, name, name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	// As listas não podem citar tabelas que não existem mais.
	for name := range notRealtime {
		if !slices.Contains(seen, name) {
			t.Errorf("notRealtime lists %s, which does not exist", name)
		}
	}
	for name := range partialRealtime {
		if !slices.Contains(seen, name) {
			t.Errorf("partialRealtime lists %s, which does not exist", name)
		}
	}
}

// REGRA DO PROJETO: toda tabela de cadastro tem histórico de alterações
// (gatilho audit_row, migration 00013). Tabela nova sem histórico reprova,
// a não ser que esteja aqui com o motivo.
var notAudited = map[string]string{
	"cities":                      "lista fixa do IBGE",
	"states":                      "lista fixa do IBGE",
	"sessions":                    "sessões de login; o registro de acessos cobre",
	"password_reset_tokens":       "links de troca de senha",
	"portal_sessions":             "sessões da área do cliente; o registro de acessos cobre",
	"portal_password_tokens":      "links de senha da área do cliente",
	"proposal_items":              "gravados com a proposta (uma versão nunca muda; mudar é enviar outra)",
	"goose_db_version":            "controle das migrations",
	"access_log":                  "já é um registro (de acessos)",
	"vehicle_positions":           "posições do GPS, não são alterações de cadastro",
	"fleet_sync":                  "situação da sincronização, muda a cada rodada",
	"site_sync":                   "situação do envio do catálogo ao site, muda a cada envio",
	"audit_log":                   "é o próprio histórico",
	"idempotency_keys":            "controle de pedidos repetidos",
	"financial_institutions":      "lista do Banco Central, não é editada pela tela",
	"financial_institutions_sync": "situação da sincronização, muda a cada rodada",
	"sale_numbers":                "contador da numeração",
	"sale_item_lots":              "de que lote saiu cada item: o histórico do lote já tem a movimentação de venda",
	"card_settlements":            "repasses previstos, calculados do recebimento em cartão (que já entra no histórico da venda)",
	"invoice_items":               "cópia dos itens da venda na nota; o histórico fica na nota e na venda",
	"inbox_events":                "é a própria linha do tempo do pedido recebido",
	"inbox_attachments":           "arquivos recebidos, nunca editados; a chegada fica na linha do tempo",
	"inbox_mail_state":            "situação da leitura do pedidos@, muda a cada verificação",
	"portal_sync":                 "situação da troca de dados com o site, muda a cada rodada",
	"portal_sync_customers":       "hash do último envio de cada cliente ao site, muda a cada envio",
	"store_order_cells":           "as quantidades do mapa: o mapa todo é regravado junto com as linhas (que entram no histórico)",
	"lot_events":                  "é o próprio histórico de qualidade do lote",
	"lot_photos":                  "fotos, nunca editadas; incluir e tirar ficam em lot_events",
}

func TestEveryTableIsAudited(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := postgres.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `
		SELECT c.relname,
		       -- inclusão (4), exclusão (8) e alteração (16): cada uma em algum
		       -- gatilho de histórico (uma tabela pode dividir por dono, como
		       -- bank_accounts: um gatilho para a pessoa, outro para a empresa)
		       coalesce(bool_or(tg.tgtype & 4 > 0) AND bool_or(tg.tgtype & 8 > 0) AND bool_or(tg.tgtype & 16 > 0), false)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = 'public'
		LEFT JOIN pg_trigger tg ON tg.tgrelid = c.oid AND NOT tg.tgisinternal
		     AND tg.tgfoid = 'audit_row'::regproc
		WHERE c.relkind = 'r' AND c.relname NOT LIKE 'river\_%' AND c.relname NOT LIKE 'tx\_test%'
		GROUP BY c.relname ORDER BY c.relname`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var name string
		var audited bool
		if err := rows.Scan(&name, &audited); err != nil {
			t.Fatal(err)
		}
		seen[name] = true
		_, skip := notAudited[name]
		switch {
		case !skip && !audited:
			t.Errorf("table %s has no change history: add `CREATE TRIGGER %s_audit AFTER INSERT OR UPDATE OR DELETE ON %s "+
				"FOR EACH ROW EXECUTE FUNCTION audit_row('<entity>', '<entity id column>', '<ignored columns>')` "+
				"(or list it in notAudited with the reason)", name, name, name)
		case skip && audited:
			t.Errorf("table %s is audited but listed in notAudited", name)
		}
	}
	for name := range notAudited {
		if !seen[name] {
			t.Errorf("notAudited lists %s, which does not exist", name)
		}
	}
}
