// Command db-fresh apaga TUDO do banco e recria do zero com as migrations
// (como o "migrate:fresh" do Laravel). Só para desenvolvimento.
//
// Uso: make db-fresh               (pergunta antes, digitando o nome do banco)
//
//	make db-fresh force=1        (sem perguntar)
//	make db-fresh seed=1         (depois cria o admin e os dados de exemplo)
//
// Travas, porque não tem volta:
//   - só em banco desta máquina (localhost), a não ser com -allow-remote;
//   - nunca num banco com nota fiscal autorizada: nota é documento fiscal e
//     tem de ser guardada por 5 anos; isso é sinal de banco de produção.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RicoGama/ceasa-fruit/api/internal/config"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/queue"
)

func main() {
	yes := flag.Bool("yes", false, "do not ask for confirmation")
	remote := flag.Bool("allow-remote", false, "allow a database that is not on this machine")
	flag.Parse()
	if err := run(*yes, *remote); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run(yes, allowRemote bool) error {
	ctx := context.Background()
	dsn := config.Load().DatabaseURL
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return err
	}
	host, name := cfg.ConnConfig.Host, cfg.ConnConfig.Database
	if !allowRemote && !isLocal(host) {
		return fmt.Errorf("o banco %q fica em %s, não nesta máquina; para apagar mesmo assim use -allow-remote", name, host)
	}

	pool, err := postgres.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()

	if n, err := authorizedInvoices(ctx, pool); err != nil {
		return err
	} else if n > 0 {
		return fmt.Errorf("o banco %q tem %d nota(s) fiscal(is) autorizada(s): parece um banco de produção, não apago", name, n)
	}

	if !yes {
		fmt.Printf("Isto APAGA TUDO do banco %q em %s e recria do zero.\nDigite o nome do banco para confirmar: ", name, host)
		answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if strings.TrimSpace(answer) != name {
			return errors.New("cancelado: nada foi apagado")
		}
	}

	// O esquema public guarda tudo: tabelas, funções, a extensão unaccent, o
	// controle das migrations (goose) e a fila (River).
	if _, err := pool.Exec(ctx, "DROP SCHEMA public CASCADE; CREATE SCHEMA public; GRANT ALL ON SCHEMA public TO public"); err != nil {
		return fmt.Errorf("apagando: %w", err)
	}
	if err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}
	if err := queue.Migrate(ctx, pool); err != nil {
		return err
	}
	fmt.Printf("Banco %q recriado do zero.\n", name)
	return nil
}

func isLocal(host string) bool {
	switch host {
	case "localhost", "127.0.0.1", "::1", "":
		return true
	}
	return strings.HasPrefix(host, "/") // socket do Postgres nesta máquina
}

// authorizedInvoices: notas autorizadas (0 se o banco ainda não tem a tabela).
func authorizedInvoices(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	var exists bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('public.invoices') IS NOT NULL").Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		return 0, nil
	}
	var n int
	err := pool.QueryRow(ctx, "SELECT count(*) FROM invoices WHERE authorized_at IS NOT NULL").Scan(&n)
	return n, err
}
