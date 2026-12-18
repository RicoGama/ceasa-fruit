// Package server monta o roteador HTTP, os middlewares e todas as rotas da API.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/jackc/pgx/v5"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RicoGama/ceasa-fruit/api/internal/access"
	"github.com/RicoGama/ceasa-fruit/api/internal/audit"
	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/bank"
	"github.com/RicoGama/ceasa-fruit/api/internal/cardfee"
	"github.com/RicoGama/ceasa-fruit/api/internal/certificate"
	"github.com/RicoGama/ceasa-fruit/api/internal/check"
	"github.com/RicoGama/ceasa-fruit/api/internal/city"
	"github.com/RicoGama/ceasa-fruit/api/internal/cnpj"
	"github.com/RicoGama/ceasa-fruit/api/internal/company"
	"github.com/RicoGama/ceasa-fruit/api/internal/customer"
	"github.com/RicoGama/ceasa-fruit/api/internal/dashboard"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/delivery"
	"github.com/RicoGama/ceasa-fruit/api/internal/fiscal"
	"github.com/RicoGama/ceasa-fruit/api/internal/fleet"
	"github.com/RicoGama/ceasa-fruit/api/internal/idempotency"
	"github.com/RicoGama/ceasa-fruit/api/internal/inbox"
	"github.com/RicoGama/ceasa-fruit/api/internal/pallet"
	"github.com/RicoGama/ceasa-fruit/api/internal/party"
	"github.com/RicoGama/ceasa-fruit/api/internal/paymentterm"
	"github.com/RicoGama/ceasa-fruit/api/internal/portal"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
	"github.com/RicoGama/ceasa-fruit/api/internal/product"
	"github.com/RicoGama/ceasa-fruit/api/internal/proposal"
	"github.com/RicoGama/ceasa-fruit/api/internal/purchase"
	"github.com/RicoGama/ceasa-fruit/api/internal/queue"
	"github.com/RicoGama/ceasa-fruit/api/internal/receivable"
	"github.com/RicoGama/ceasa-fruit/api/internal/role"
	"github.com/RicoGama/ceasa-fruit/api/internal/routing"
	"github.com/RicoGama/ceasa-fruit/api/internal/sale"
	"github.com/RicoGama/ceasa-fruit/api/internal/secrets"
	"github.com/RicoGama/ceasa-fruit/api/internal/signup"
	"github.com/RicoGama/ceasa-fruit/api/internal/site"
	"github.com/RicoGama/ceasa-fruit/api/internal/stock"
	"github.com/RicoGama/ceasa-fruit/api/internal/stocklocation"
	"github.com/RicoGama/ceasa-fruit/api/internal/storeorder"
	"github.com/RicoGama/ceasa-fruit/api/internal/supplier"
	"github.com/RicoGama/ceasa-fruit/api/internal/supplierproduct"
	"github.com/RicoGama/ceasa-fruit/api/internal/unit"
	"github.com/RicoGama/ceasa-fruit/api/internal/user"
	"github.com/RicoGama/ceasa-fruit/api/internal/weborder"
)

func init() {
	// Por padrão o Huma declara listas como "podem ser null" no OpenAPI, porque
	// um slice nil do Go vira null no JSON. Nossos handlers sempre criam a
	// lista com make(), então devolvem [] e nunca null: avisamos o OpenAPI
	// para o TypeScript do front não precisar tratar um null que nunca vem.
	huma.DefaultArrayNullable = false
}

// Pinger é qualquer coisa capaz de testar a conexão com o banco.
// *pgxpool.Pool implementa; os testes podem usar um falso.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Deps agrupa o que o servidor precisa. Passar dependências explicitamente
// (em vez de variáveis globais) deixa o código mais fácil de seguir e testar.
type Deps struct {
	Logger      *slog.Logger
	Pool        *pgxpool.Pool
	CORSOrigins []string
	// TrustedProxies: CIDRs dos proxies confiáveis (ver config). Vazio =
	// só a própria máquina.
	TrustedProxies []string
	CookieSecure   bool // true em produção (HTTPS)
	AppURL         string
	// PortalURL: a área do cliente no site (VPS), quando ela fica lá (SITE_URL
	// + "/area"). Vazio = no próprio box.
	PortalURL string
	// Queue é a fila de jobs (e-mails etc.).
	Queue *queue.Queue
	// QueueUI é o painel do River (como o Horizon do Laravel), servido em
	// /admin/queues só para o administrador da plataforma. Opcional.
	QueueUI http.Handler
	// Realtime entrega as mudanças do banco às telas (GET /events). Opcional.
	Realtime http.Handler
	// TraccarConfigured: há servidor de rastreamento (o mapa explica se não houver).
	TraccarConfigured bool
	// CNPJProviders: serviços de consulta de CNPJ, em ordem. Vazio = os
	// padrões (BrasilAPI e CNPJá).
	CNPJProviders []cnpj.Provider
	// Secrets criptografa o certificado digital no banco (SECRETS_KEY).
	// nil: o servidor não aceita certificado (a tela explica).
	Secrets *secrets.Box
	// BankSyncer atualiza a lista de bancos do Banco Central (botão da tela).
	// nil: a tela mostra a lista que veio na instalação, sem o botão.
	BankSyncer *bank.Syncer
	// SitePusher envia o catálogo para o site na VPS (nil = não configurado).
	SitePusher *site.Pusher
	// Routing: serviço de rotas do frete por km (nil = quem vende digita a distância).
	Routing routing.Service
	// InboxMail lê a caixa pedidos@ (nil = não configurada; o "verificar
	// agora" da tela explica).
	InboxMail *inbox.MailPoller
	// Fiscal conversa com a SEFAZ (o mesmo que o worker da fila usa). nil =
	// os endereços oficiais, com o banco e o Secrets daqui.
	Fiscal *fiscal.Service
}

// New devolve o http.Handler raiz da aplicação.
func New(d Deps) http.Handler {
	h, _ := build(d)
	return h
}

// OpenAPISpec devolve a especificação OpenAPI em JSON, sem subir servidor nem
// conectar no banco. Usada pelo cmd/openapi para gerar o arquivo que o front lê.
func OpenAPISpec() ([]byte, error) {
	_, api := build(Deps{Logger: slog.New(slog.DiscardHandler)})
	return json.MarshalIndent(api.OpenAPI(), "", "  ")
}

// build monta o roteador e devolve também a API do Huma (para o OpenAPISpec).
func build(d Deps) (http.Handler, huma.API) {
	r := chi.NewRouter()
	// Todo acesso ao banco passa por transação (ver internal/postgres/tx.go).
	database := postgres.NewDB(d.Pool)

	// Middlewares envolvem cada requisição, na ordem em que são adicionados.
	r.Use(middleware.RequestID) // adiciona um X-Request-Id em cada requisição
	// IP real do cliente (para log e auditoria), lido com GetClientIP.
	// O X-Forwarded-For só vale quando a conexão vem de um proxy confiável
	// (o Nuxt, na mesma máquina); vindo de qualquer outro lugar, o cabeçalho
	// é ignorado e vale o IP da conexão. Assim ninguém na rede do box
	// consegue se passar por outro IP mandando o cabeçalho na mão.
	// (Substitui o middleware.RealIP, que confiava no cabeçalho de qualquer um.)
	trusted := d.TrustedProxies
	if len(trusted) == 0 {
		trusted = []string{"127.0.0.1/32", "::1/128"}
	}
	r.Use(middleware.ClientIPFromXFF(trusted...))
	r.Use(requestLogger(d.Logger))
	r.Use(middleware.Recoverer) // transforma um panic em 500 em vez de derrubar o servidor
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins: d.CORSOrigins,
		AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Accept", "Content-Type", idempotency.Header},
		ExposedHeaders: []string{idempotency.ReplayedHeader, "Retry-After"},
		// Necessário para o navegador enviar o cookie de sessão em requisições
		// vindas do front (outra porta/subdomínio).
		AllowCredentials: true,
		MaxAge:           300,
	}))
	// Lê o cookie de sessão (se houver) e coloca o usuário no context.
	// A sessão é lida a cada requisição, numa transação só de leitura.
	loadSession := func(ctx context.Context, tokenHash []byte) (db.GetSessionRow, error) {
		var row db.GetSessionRow
		err := database.InReadTx(ctx, func(tx postgres.Tx) error {
			var err error
			row, err = tx.GetSession(ctx, tokenHash)
			return err
		})
		// Última atividade no registro de acessos: no máximo 1x por minuto
		// por sessão (gravar a cada requisição seria desperdício).
		if err == nil && row.AccessLogID != nil && (row.LastSeenAt == nil || time.Since(*row.LastSeenAt) > time.Minute) {
			if err := auth.Touch(ctx, database, *row.AccessLogID); err != nil {
				d.Logger.Warn("touching session", "error", err)
			}
		}
		return row, err
	}
	r.Use(auth.LoadSession(loadSession, d.Logger))
	// Área do cliente: sessão própria (outro cookie), só nas rotas /portal/.
	r.Use(portal.LoadSession(func(ctx context.Context, tokenHash []byte) (db.GetPortalSessionRow, error) {
		var row db.GetPortalSessionRow
		err := database.InReadTx(ctx, func(tx postgres.Tx) error {
			var err error
			row, err = tx.GetPortalSession(ctx, tokenHash)
			return err
		})
		if err == nil && row.AccessLogID != nil && (row.LastSeenAt == nil || time.Since(*row.LastSeenAt) > time.Minute) {
			if err := auth.Touch(ctx, database, *row.AccessLogID); err != nil {
				d.Logger.Warn("touching portal session", "error", err)
			}
		}
		return row, err
	}, d.Logger))
	// Pedido repetido (resposta perdida no Wi-Fi) não grava duas vezes.
	r.Use(idempotency.Middleware(database, d.Logger))

	// Tempo real (Server-Sent Events). Exige login; cada pessoa só recebe os
	// avisos dos assuntos que pode ver (ver internal/realtime).
	if d.Realtime != nil {
		r.Get("/events", d.Realtime.ServeHTTP)
	}

	// Rota com chi + net/http puro, escrita à mão de propósito (ver healthHandler).
	r.Get("/health", healthHandler(d.Pool))

	// Painel das filas. É um http.Handler pronto (do River UI); só colocamos
	// a proteção na frente: apenas o administrador entra.
	if d.QueueUI != nil {
		ui := auth.RequirePermissionHTTP(auth.QueuesView, d.QueueUI)
		r.Handle("/admin/queues", ui)
		r.Handle("/admin/queues/*", ui)
	}

	// O Huma fica por cima do mesmo roteador chi. Ele também serve:
	//   /docs          -> documentação interativa da API
	//   /openapi.json  -> a especificação OpenAPI (usada para gerar o cliente do Nuxt)
	config := huma.DefaultConfig("CEASA Fruit API", "0.1.0")
	config.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		auth.SecuritySchemeName:   auth.SecurityScheme,
		portal.SecuritySchemeName: portal.SecurityScheme,
	}
	api := humachi.New(r, config)

	// Grupos de rotas: cada grupo aplica um middleware de acesso a todas as
	// rotas registradas nele. Esquecer a proteção numa rota fica bem difícil,
	// porque a rota é registrada já dentro do grupo certo.
	public := huma.NewGroup(api)

	authed := huma.NewGroup(api) // exige login (qualquer papel)
	authed.UseMiddleware(auth.RequireUser(api))
	authed.UseSimpleModifier(auth.RequireSecurity)

	// As permissões de cada rota (papéis configuráveis) ficam junto da rota,
	// com auth.Protect, dentro de cada pacote. O teste TestEveryRouteHasPermission
	// confere que nenhuma rota de negócio ficou sem.

	// Cuidado com uma pegadinha do Go: um *queue.Queue nil guardado numa
	// interface NÃO é uma interface nil. Por isso só atribuímos se existir.
	var emails auth.EmailQueue
	if d.Queue != nil {
		emails = d.Queue
	}
	auth.Register(public, authed, auth.Options{
		DB: database, Cookies: auth.Cookies{Secure: d.CookieSecure}, Emails: emails, AppURL: d.AppURL,
	})
	user.Register(authed, user.Options{DB: database, Emails: emails, AppURL: d.AppURL})
	// Área do cliente: login separado; o grupo devolvido exige o cliente logado.
	portalAPI := portal.Register(api, public, authed, portal.Options{
		DB: database, Emails: emails, AppURL: d.AppURL, PortalURL: d.PortalURL, CookieSecure: d.CookieSecure,
	})
	city.RegisterPortal(portalAPI, database)
	role.Register(authed, database)
	access.Register(authed, database)
	company.Register(authed, database)
	city.Register(authed, database)
	product.Register(authed, database)

	// O pacote supplier recebe o Store (uma interface) para os testes usarem
	// um banco falso; aqui ligamos esse Store às transações de verdade.
	inTx := func(ctx context.Context, fn func(supplier.Store) error) error {
		return database.InTx(ctx, func(tx postgres.Tx) error { return fn(tx) })
	}
	supplier.Register(authed, inTx)
	supplierproduct.Register(authed, database)
	customer.Register(authed, func(ctx context.Context, fn func(customer.Store) error) error {
		return database.InTx(ctx, func(tx postgres.Tx) error { return fn(tx) })
	})
	fleet.Register(authed, database, fleet.Options{TraccarConfigured: d.TraccarConfigured})
	audit.Register(authed, database)
	certificate.Register(authed, database, d.Secrets)
	bank.Register(authed, database, d.BankSyncer)
	paymentterm.Register(authed, database)
	cardfee.Register(authed, database)
	stocklocation.Register(authed, database)
	unit.Register(authed, database)
	pallet.Register(authed, database)
	check.Register(authed, database)
	sale.Register(authed, database, func(ctx context.Context, tx postgres.Tx, orderID int64, customerID *int64, saleID int64) error {
		return weborder.Accept(ctx, tx, emails, d.AppURL, d.PortalURL, orderID, customerID, saleID)
	}, inbox.Convert)
	inbox.Register(authed, inbox.Options{DB: database, Mail: d.InboxMail})
	delivery.Register(authed, delivery.Options{DB: database, Routing: d.Routing})
	storeorder.Register(authed, database)
	weborder.Register(portalAPI, authed, weborder.Options{DB: database, Emails: emails, AppURL: d.AppURL, PortalURL: d.PortalURL})
	signupURL := d.PortalURL
	if signupURL == "" {
		signupURL = strings.TrimRight(d.AppURL, "/") + "/portal"
	}
	signup.Register(authed, signup.Options{DB: database, Emails: emails, PortalURL: signupURL})
	proposal.Register(authed, proposal.Options{DB: database, Emails: emails})
	price.Register(authed, database)
	receivable.Register(authed, database)
	stock.Register(authed, database)
	purchase.Register(authed, database)
	dashboard.Register(authed, database)
	fiscalSvc := d.Fiscal
	if fiscalSvc == nil {
		fiscalSvc = &fiscal.Service{DB: database, Box: d.Secrets, Logger: d.Logger}
	}
	var fiscalQueue fiscal.Enqueuer
	if d.Queue != nil {
		fiscalQueue = d.Queue
	}
	fiscal.Register(authed, fiscalSvc, fiscalQueue)
	site.Register(authed, database, d.SitePusher)
	providers := d.CNPJProviders
	if len(providers) == 0 {
		providers = []cnpj.Provider{cnpj.BrasilAPI{}, cnpj.CNPJa{}}
	}
	cnpj.Register(authed, &cnpj.Service{Providers: providers, Logger: d.Logger, Cities: cityResolver(database)})
	// "Este CNPJ já está cadastrado?": usado pelos cadastros de fornecedor e cliente.
	party.RegisterLookup(authed, func(ctx context.Context, fn func(party.LookupStore) error) error {
		return database.InReadTx(ctx, func(tx postgres.Tx) error { return fn(tx) })
	})

	return r, api
}

// healthHandler mostra como é um handler SEM o Huma:
// você recebe o ResponseWriter e o Request crus e faz tudo sozinho.
//
// Ele devolve uma função (uma closure) que "captura" a variável p.
func healthHandler(p Pinger) http.HandlerFunc {
	type response struct {
		Status   string `json:"status"`
		Database string `json:"database"`
	}

	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		resp := response{Status: "ok", Database: "ok"}
		status := http.StatusOK
		if err := p.Ping(ctx); err != nil {
			resp = response{Status: "degraded", Database: "unreachable"}
			status = http.StatusServiceUnavailable
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status) // headers precisam ser definidos ANTES do WriteHeader
		_ = json.NewEncoder(w).Encode(resp)
	}
}

// requestLogger é um middleware: uma função que recebe o próximo handler e
// devolve um novo handler que faz algo antes/depois de chamá-lo.
func requestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			// Envolve o writer para conseguirmos ler o status code depois.
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			next.ServeHTTP(ww, r)

			logger.Info("request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"bytes", ww.BytesWritten(),
				"duration", time.Since(start),
				"request_id", middleware.GetReqID(r.Context()),
				"client_ip", middleware.GetClientIP(r.Context()),
			)
		})
	}
}

// cityResolver acha o município do CNPJ no cadastro do IBGE: pelo código
// (quando o serviço informa) ou pelo nome + UF.
func cityResolver(database postgres.DB) cnpj.CityResolver {
	return func(ctx context.Context, ibge int32, name, state string) (*party.City, error) {
		var out *party.City
		err := database.InReadTx(ctx, func(tx postgres.Tx) error {
			if ibge != 0 {
				c, err := tx.GetCity(ctx, ibge)
				if err == nil {
					out = &party.City{ID: c.ID, Name: c.Name, State: c.StateCode}
					return nil
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			if name == "" || state == "" {
				return nil
			}
			c, err := tx.FindCityByName(ctx, db.FindCityByNameParams{State: strings.ToUpper(state), Name: name})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err == nil {
				out = &party.City{ID: c.ID, Name: c.Name, State: c.StateCode}
			}
			return err
		})
		return out, err
	}
}
