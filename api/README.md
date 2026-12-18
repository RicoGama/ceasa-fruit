# API — guia de estudo

Este README é um mapa para aprender Go pelo próprio projeto. Leia os arquivos
na ordem abaixo; os comentários no código explicam cada conceito.

## Ordem de leitura

| # | Arquivo | O que você aprende |
|---|---|---|
| 1 | `cmd/api/main.go` | `package main`, `func main`, tratamento de erro com `if err != nil`, `defer`, goroutines, channels, `select`, graceful shutdown |
| 2 | `internal/config/config.go` | structs, exportado vs. privado (maiúscula/minúscula), variáveis de ambiente |
| 3 | `internal/postgres/postgres.go`, `tx.go` | `context.Context`, pool de conexões, `//go:embed`, erros com `%w`, **transações** (a regra do projeto) |
| 4 | `internal/postgres/migrations/*.sql` | migrations com goose (`-- +goose Up/Down`), `CHECK`, índices parciais |
| 5 | `internal/db/queries/*.sql` | SQL que o sqlc transforma em Go |
| 6 | `internal/db/*.go` | código **gerado** — leia, mas nunca edite à mão |
| 7 | `internal/document/document.go` | pacote "puro", `rune`, `strings.Builder`, `range` |
| 7b | `internal/fixed`, `internal/money`, `internal/quantity` | tipos próprios (`type Money int64`), métodos, interfaces do JSON/Huma/pgx, `math/big` |
| 8 | `internal/server/server.go` | `net/http` cru (health check), middlewares, closures, chi, grupos de rotas do Huma |
| 9 | `internal/auth/password.go` | hash de senha (Argon2id), comparação em tempo constante, `sync.OnceValue` |
| 10 | `internal/auth/session.go` | tokens, cookies, valores no `context.Context`, middleware net/http |
| 11 | `internal/auth/middleware.go`, `roles.go` | middlewares do Huma (login e papéis) |
| 12 | `internal/auth/handlers.go` | transações (`pgx.BeginFunc`), login, recuperação de senha, cookies na resposta |
| 13 | `internal/user/user.go` | CRUD de usuários só para admin, convite por e-mail na mesma transação |
| 14 | `internal/party/party.go` | dados comuns de pessoa (endereço, contatos, PIX), normalização, structs aninhadas |
| 15 | `internal/supplier/supplier.go` | Huma: struct tags, validação, interfaces, embedding, closures, transação com várias tabelas |
| 15b | `internal/product/product.go` | cadastro com lista filha (embalagens): atualizar, criar e remover numa transação; papéis na rota |
| 15a | `internal/customer/customer.go` + `internal/party/save.go` | o mesmo desenho do fornecedor; um papel novo em cima de uma pessoa que já existe (`party.Existing`) |
| 15e | `internal/audit/audit.go` | histórico de alterações: gatilho no banco + context com o usuário + agrupamento por transação |
| 15d | `internal/fleet/` | frota: cliente HTTP de outro sistema (Traccar), goroutine de sincronização com o banco, generics (`deref[T]`) |
| 15c | `internal/supplierproduct/supplierproduct.go` | relação muitos-para-muitos com dados na ligação, rotas aninhadas (`/suppliers/{id}/products`), permissão dupla (`Protect` duas vezes = E) |
| 16 | `internal/city/city.go` | uma rota pequena de consulta (municípios do IBGE) |
| 17 | `internal/company/company.go` | registro único (singleton), `Resolve()` para validar, erro de chave estrangeira |
| 18 | `internal/mail/` | e-mail por SMTP, modelos com `html/template` e `text/template`, `//go:embed` |
| 19 | `internal/queue/queue.go` | fila de jobs com River: job, worker, enfileirar dentro da transação |
| 20 | `cmd/worker/main.go` | um segundo executável, só com os workers |
| 21 | `*_test.go` | testes table-driven, fakes, `httptest`, `humatest`, teste de integração |

## Conceitos-chave em 1 linha cada

- **Erros são valores**: funções retornam `(resultado, error)`; não existe try/catch.
- **Ponteiro (`*string`)**: aqui usado para "pode ser nulo" — `nil` vira `NULL` no banco e `null` no JSON.
- **Interface é implícita**: `*db.Queries` satisfaz `supplier.Store` só por ter os métodos certos, sem `implements`.
- **`internal/`**: pacotes aqui dentro não podem ser importados por outros módulos.
- **`context.Context`**: carrega cancelamento/timeout e o usuário logado de uma requisição até o banco.

## Um servidor por cliente (sem multi-tenant)

O sistema roda num **servidor Linux dentro do box**, porque a internet da
CEASA não é confiável. Cada cliente tem o seu servidor e o seu banco; por isso
não existe "organização" nas tabelas: o banco inteiro é de uma empresa só.

| Conceito | Tabela | Quem é |
|---|---|---|
| Empresa | `company` | a dona do servidor; uma linha só (`id = 1`, garantido por `CHECK`) |
| Usuário | `users` | quem faz login, com **um papel** e ativo/desativado |
| Papel | `roles`, `role_permissions` | conjunto de permissões, editável pela tela |
| Sessão | `sessions` | login ativo (só o hash do token) |
| Pessoa (física/jurídica) | `parties` | dados comuns: documento, nomes, endereço, PIX/banco |
| Contatos da pessoa | `party_contacts` | dono, gerente, motorista... |
| Fornecedor | `suppliers` | papel "fornecedor" de uma pessoa (consignação, prazo, box) |
| Produto | `products` | nome + variedade + classificação, unidade de estoque, peso médio, NCM |
| Embalagem | `product_packagings` | pilha, pallet, caixa de 30: quantas unidades cabem (vazio = varia) |
| Fornecedor × produto | `supplier_products` | o que cada fornecedor traz: nome na nota dele, safra (meses), modalidade própria, preferencial |
| Cliente | `customers` | papel "cliente" de uma pessoa (tipo, box na CEASA, situação) |
| Motorista | `drivers` | nome, CPF, CNH (categoria e validade) |
| Veículo | `vehicles` | placa, tipo, motorista habitual, IMEI do rastreador e a última posição |
| Posição | `vehicle_positions` | o que o rastreador mandou (via Traccar): hora do GPS, lugar, velocidade, ignição |
| Sincronização | `fleet_sync` | situação da conexão com o Traccar (o mapa avisa quando cai) |
| Municípios/UFs | `cities`, `states` | lista oficial do IBGE |

### Papéis e permissões

- **Permissões ficam no código** (`internal/auth/permissions.go`): uma permissão
  só tem efeito se alguma rota a conferir. O catálogo hoje:

  | Permissão | O que libera |
  |---|---|
  | `suppliers.view` / `suppliers.edit` | ver / cadastrar, editar e inativar fornecedores |
  | `customers.view` / `customers.edit` | ver / cadastrar, editar e inativar clientes |
  | `products.view` / `products.edit` | ver / cadastrar, editar e inativar produtos |
  | `fleet.view` / `fleet.edit` | ver o mapa da frota / cadastrar veículos e motoristas |
  | `users.manage` | usuários, papéis e permissões |
  | `company.edit` | alterar os dados da empresa |
  | `queues.view` | painel da fila de tarefas (River UI) |
  | `audit.view` | registro de acessos (nenhum papel tem por padrão: só o admin) |

- **Papéis ficam no banco** (`roles`, `role_permissions`) e o administrador cria
  e edita pela tela *Administração → Papéis e permissões*. Cada usuário tem
  **um** papel (`users.role_id`). Os seis papéis iniciais (Administrador,
  Gerente, Vendedor, Conferente, Financeiro, Motorista) vêm da migration `00006`.
- O **Administrador** (`key = 'admin'`) é do sistema: tem todas as permissões,
  não pode ser alterado nem excluído, e o sistema não deixa ficar sem nenhum ativo.
- Permissões são lidas **junto com a sessão, a cada requisição**: mudar um papel
  vale na hora para todos os usuários dele.
- `edit` implica `view` (quem edita fornecedores também os vê): `auth.Implies`.

Na rota:

```go
huma.Register(api, auth.Protect(api, huma.Operation{...}, auth.ProductsEdit), h.update)
```

`Protect` barra quem não tem (403) e anota `x-permissions` no OpenAPI. O teste
`TestEveryRouteHasPermission` reprova qualquer rota que exige login sem
declarar permissão (fora as poucas liberadas para todo usuário logado:
`/auth/me`, `/cities`, `GET /company`).

**Permissão nova:** constante + `All` em `permissions.go`, `auth.Protect` na
rota, e o texto em português em `web/app/utils/permissions.ts` (o TypeScript
não compila enquanto faltar).

### Login

- Senha com **Argon2id**; o banco guarda só o hash.
- Sessão em **cookie HttpOnly + SameSite=Lax**: o JavaScript não lê o token
  (protege de XSS) e outros sites não conseguem usá-lo (protege de CSRF).
- O banco guarda só o **SHA-256 do token**: se o banco vazar, as sessões não vazam junto.
- **Não há cadastro aberto**: quem cria usuários é o admin. Sem informar senha,
  o usuário recebe um **convite por e-mail** (link válido por 3 dias) para criar
  a própria senha.
- Desativar um usuário derruba as sessões dele na hora. O sistema não deixa o
  admin se desativar nem ficar sem nenhum admin ativo.

### Primeiro acesso (empresa + admin)

```bash
make seed                                   # empresa "Irmãos Faisão Frutícola" + admin@ceasafruit.test com senha aleatória
make seed email=voce@exemplo.com password=uma-senha-boa
```

O seed é idempotente: rodar de novo só redefine a senha e garante que o
usuário é admin ativo. Os dados completos da empresa (CNPJ, IE, endereço) são
preenchidos na tela *Administração → Dados da empresa*.

## Regra: transação para tudo

**Todo acesso ao banco acontece dentro de uma transação**, inclusive leituras.

```go
// gravação (READ COMMITTED): tudo ou nada
err := h.db.InTx(ctx, func(tx postgres.Tx) error {
    user, err := tx.CreateUser(ctx, ...)            // queries do sqlc
    ...
    return emails.EnqueueEmail(ctx, tx.Raw, msg)    // a fila entra junto
})

// leitura (REPEATABLE READ, só leitura): todas as consultas veem o mesmo instante
err := h.db.InReadTx(ctx, func(tx postgres.Tx) error { ... })
```

- Os pacotes de negócio recebem um `postgres.DB`, nunca o pool nem as queries
  soltas: sem transação, não há como chegar no banco.
- Devolver erro dentro da função = `ROLLBACK` de tudo; devolver `nil` = `COMMIT`.
- Disputa pela mesma linha (estoque, número da nota): `SELECT ... FOR UPDATE`
  na query, dentro do `InTx`.
- O teste `internal/postgres/rules_test.go` lê o código e reprova quem abrir
  transação por conta própria (`pgx.BeginFunc`, `.Begin`), criar queries
  soltas (`db.New`) ou receber o `pgxpool` num pacote de negócio.

## SQL injection

Texto digitado pelo usuário nunca vira comando SQL:

- **Consultas fixas, valores como parâmetro.** Toda consulta fica em
  `internal/db/queries/*.sql`; o sqlc gera o Go. O valor vai como parâmetro
  (`@search`, `$1`) e o pgx manda consulta e valores separados ao Postgres:
  `'; DROP TABLE ...` na busca é só um texto a procurar.
- **Regra no teste:** `TestSQLIsNeverBuiltAtRuntime` (`internal/postgres`)
  reprova qualquer `Exec`/`Query`/`QueryRow` cujo SQL não seja texto fixo
  ou constante (por exemplo, montado com `+` ou `fmt.Sprintf`).
- **Busca:** `%` e `_` digitados valem como texto, não como coringa do LIKE:
  use `like_escape(...)` em volta do parâmetro (migration `00015`). Ex.:
  `name ILIKE '%' || like_escape(unaccent(@search)) || '%'`. Teste:
  `internal/server/search_test.go`.

## Concorrência

Muita gente mexendo ao mesmo tempo (vendedores, conferentes, financeiro). As
ferramentas, de acordo com o problema:

| Problema | Ferramenta | Onde já está |
|---|---|---|
| Duas pessoas editam o mesmo cadastro; a segunda apaga a alteração da primeira | **Versão da linha** (concorrência otimista): a tela manda a `version` que leu; o `UPDATE ... WHERE version = @version` só passa se ninguém salvou no meio. Senão, **409** e o front oferece recarregar | fornecedor, empresa, usuários |
| Duas transações disputam a mesma linha (estoque, próximo número da nota, último admin) | **`SELECT ... FOR UPDATE`**: a segunda espera a primeira terminar e enxerga o valor novo. Travar sempre na mesma ordem (por id) | último admin (`LockActiveAdmins`) |
| Deadlock / falha de serialização | `InTx` **repete a transação sozinho** (até 3 vezes). Por isso a função dentro do `InTx` só mexe no banco: SEFAZ, banco e e-mail vão pela fila | todas as transações |
| Trava presa por muito tempo | `lock_timeout` 5s → **503** "tente de novo"; `statement_timeout` 30s; transação esquecida aberta cai em 60s | conexão (`postgres.Connect`) |
| Mesmo documento cadastrado duas vezes ao mesmo tempo | **índice único** no banco: a segunda recebe 409 | CPF/CNPJ, e-mail |
| Resposta perdida no Wi-Fi: a pessoa clica de novo e grava duas vezes | **`Idempotency-Key`**: a mesma chave grava uma vez só (ver "Pedido repetido") | todo POST/PUT/PATCH/DELETE das telas |
| Disputa de memória dentro do Go | testes com **`-race`** (`make test`, `make test-integration`) | sempre |

Testes que provam cada caso: `internal/user/concurrency_test.go` (corrida do
último admin, forçada de forma determinística), `internal/server/concurrency_test.go`
(10 pessoas salvando o mesmo fornecedor: exatamente 1 vence) e
`internal/postgres/tx_test.go` (deadlock repetido sozinho, trava demorada vira 503).

Ao criar uma tela de edição nova: devolva `version` no GET, exija no PUT e use
`ClaimPartyVersion` (pessoas) ou `WHERE version = @version` na query.

## Pedido repetido (idempotência)

O Wi-Fi do box falha. A pessoa salva, a gravação acontece, mas a resposta se
perde: a tela mostra "sem conexão" e a pessoa tenta de novo. Sem proteção,
isso vira duas vendas, dois pagamentos, duas baixas no estoque.

```
tela: Idempotency-Key: <chave aleatória>  ──►  middleware (internal/idempotency)
  já vi a chave?  sim, terminou ──► devolve a MESMA resposta (Idempotent-Replayed: true)
                  sim, rodando  ──► 409 + Retry-After: 1 ("aguarde")
                  não           ──► executa; a chave é gravada DENTRO da
                                    transação da gravação (postgres.run)
```

- **A chave entra na mesma transação da gravação**: ou ficam as duas, ou
  nenhuma. Dois pedidos iguais ao mesmo tempo: o `INSERT ... ON CONFLICT DO
  NOTHING` deixa só um gravar; o outro recebe 409 "em andamento".
- **Erro antes de gravar não gasta a chave** (validação, permissão): a tela
  corrige e manda de novo com a mesma chave.
- **A chave vale por usuário, rota e conteúdo**: mesma chave com outro
  conteúdo = 422 (erro de programa). Chave inválida = 400.
- **API caiu entre gravar e responder** (chave sem resposta há mais de 1 min):
  409 "já registrado, recarregue". Nada é gravado de novo.
- Chaves ficam 7 dias (`idempotency.Cleanup`, de hora em hora).
- Fora da regra: `/auth/*` (a resposta traz o cookie da sessão), `/admin/*`
  (painel da fila) e `/events`. Pedido **sem** o cabeçalho funciona como antes
  (scripts, testes).
- **No front** (`web/app/plugins/api.ts`, `utils/idempotency.ts`): toda
  gravação leva uma chave nova. Só quando o resultado ficou **incerto**
  (sem conexão, 502/503/504, ou "em andamento") a próxima tentativa do mesmo
  pedido reaproveita a chave. Assim uma edição repetida devolve o sucesso,
  e não um falso "outra pessoa alterou".
- Testes: `internal/server/idempotency_test.go` (repetição, 10 pedidos
  simultâneos gravam 1, chave de outro usuário, chave presa, validação).

## Registro de acessos

Tabela `access_log` (migration `00009`): uma linha por sessão e uma por
tentativa de login que falhou. Tela: *Administração → Acessos* (permissão
`audit.view`).

- **Entrou**: hora, e-mail, IP real (ver "IP do cliente") e navegador.
- **Última atividade**: gravada no máximo 1x por minuto por sessão, a cada
  requisição e enquanto a tela está aberta (pelo canal de tempo real). Daí sai
  "Online agora" (atividade há menos de 3 min) e "Sem atividade desde...".
- **Saiu**: `logout`, `password_changed` ou `deactivated`. As sessões só
  terminam por `EndSession` / `EndUserSessions`, que exigem o motivo: o
  compilador não deixa encerrar sessão sem registrar.
- **Falhas**: `wrong_password`, `unknown_email`, `inactive_user`
  (e `too_many_attempts` durante o bloqueio).
- **Limite de tentativas** (`internal/auth/ratelimit.go`): 5 falhas em 15 min
  bloqueiam o e-mail (mesmo inexistente; um login certo zera) e 20 falhas em
  15 min bloqueiam o IP. Resposta 429 com `Retry-After` e os minutos restantes.
  Tentativas durante o bloqueio são registradas (`too_many_attempts`) mas não
  renovam o bloqueio. Rajadas não furam o limite: as tentativas do mesmo e-mail
  passam por uma trava no banco (`pg_advisory_xact_lock`), e a falha é gravada
  na mesma transação da contagem (teste: 30 tentativas simultâneas, 5 contam).
- Quem só fecha o navegador não tem hora de saída (não há como saber): a tela
  mostra a última atividade, ou "Sessão expirou" quando a sessão venceu.

## Tempo real

Tudo o que alguém grava aparece na hora para quem está com a tela aberta.

```
gravação -> gatilho no Postgres -> NOTIFY app_events (só depois do COMMIT)
  -> internal/realtime (uma conexão com LISTEN) -> GET /events (Server-Sent Events)
  -> o front recarrega a lista ou o cadastro aberto
```

- **Os avisos vêm de gatilhos no banco** (migration `00007`), não do código Go:
  nenhuma gravação escapa (tela, seed, script), um ROLLBACK não avisa nada, e
  avisos iguais na mesma transação viram um só.
- **Tudo é tempo real: criar, alterar, inativar e excluir.** A inativação
  (exclusão lógica) é um UPDATE, e a exclusão de verdade tem gatilho de DELETE.
  O teste `TestEveryTableNotifiesChanges` (`internal/postgres`) reprova tabela
  nova sem gatilho; exceções ficam listadas no próprio teste, com o motivo.
- Na tela: a lista recarrega sozinha; o cadastro aberto recarrega sozinho se
  você não mexeu nele, avisa "alterado por outra pessoa" se você tem algo não
  salvo, e avisa "excluído" se ele sumiu. Inativar também muda a versão, então
  ninguém reativa sem perceber ao salvar uma tela antiga.
- O aviso é só `{"topic": "suppliers", "id": 42}`; os dados o front busca pela
  API, com as permissões de sempre. Mesmo assim, cada pessoa só recebe os
  assuntos que pode ver (`topicPermission` em `realtime.go`).
- Mudança no próprio usuário ou no papel dele chega como `"me"`: o front relê
  as permissões (menus e botões mudam na hora).
- Se a API perder a conexão com o banco, ao voltar manda `"resync"` e as telas
  recarregam tudo.

**Tabela nova que deve aparecer em tempo real:** um `CREATE TRIGGER ... EXECUTE
FUNCTION notify_change('<assunto>', '<coluna do id>')` numa migration (tabela
filha avisa com o id do pai), a permissão do assunto em `topicPermission`, e
`useLiveRefresh` / `useLiveRecord` na tela.

## IP do cliente

O IP de quem usa o sistema vai para o log (`client_ip`) e servirá para
auditoria. Ele vem do cabeçalho `X-Forwarded-For`, que **só é aceito quando a
conexão chega de um proxy confiável** (`TRUSTED_PROXIES`, padrão: a própria
máquina, onde roda o Nuxt). Vindo de qualquer outro lugar, o cabeçalho é
ignorado e vale o IP da conexão (`middleware.ClientIPFromXFF` do chi; o antigo
`middleware.RealIP` confiava em qualquer um e foi descontinuado por isso).

Do outro lado, o Nuxt nunca repassa o cabeçalho que o navegador mandou: ele o
troca pelo IP real da conexão (`web/server/utils/api-proxy.ts`). No
`npm run dev` isso não é garantido (o servidor de desenvolvimento tem um
salto interno); em produção é.

## Dinheiro, quantidade e percentual

**Nunca `float64` para valores.** Em float, `0.1 + 0.2` dá `0.30000000000000004`;
em nota fiscal isso vira rejeição na SEFAZ, e no caixa, centavo sobrando.

| Tipo Go | Guarda | Coluna no banco | JSON da API |
|---|---|---|---|
| `money.Money` | centavos (`int64`): R$ 12,34 = 1234 | `money_amount` (NUMERIC(14,2)) | `"12.34"` |
| `quantity.Quantity` | milésimos: 1,5 kg = 1500 | `quantity_amount` (NUMERIC(14,3)) | `"1.5"` |
| `money.Percent` | 4 casas: 12,5% = 125000 | `percent_rate` (NUMERIC(7,4)) | `"12.5"` |

- As colunas usam esses **domains** (migration `00003`) e o sqlc gera o tipo Go
  certo sozinho. `NUMERIC` sem domain vira `pgtype.Numeric`: sinal de que a
  coluna deveria usar um dos três.
- No JSON o valor vai como **texto** com ponto decimal, porque o JavaScript
  também usa float. O front só formata (`app/utils/decimal.ts`); contas de
  dinheiro são feitas aqui.
- Soma e subtração são exatas. Só multiplicação arredonda, sempre "meio para
  cima", num lugar só (`fixed.MulDiv`):
  `preço.Times(quantidade)` (o valor do item na NF-e), `valor.Percent(p)`.
- `valor.Allocate(n)` divide em parcelas que somam exatamente o total
  (R$ 100 em 3 = 33,34 + 33,33 + 33,33).
- Mais casas que a escala é **erro**, não arredondamento escondido
  (`"1.005"` em reais é recusado).

## Fila de jobs (River) e e-mail

Equivalente às Jobs/Queues do Laravel, com o [River](https://riverqueue.com),
que guarda a fila no próprio PostgreSQL (sem Redis).

| Laravel | Aqui |
|---|---|
| classe Job + `handle()` | `EmailArgs` (dados) + `EmailWorker.Work()` em `internal/queue` |
| `dispatch()` | `queue.EnqueueEmail(ctx, tx, msg)` — **dentro da transação** |
| `queue:work` | os workers sobem junto com a API (`WORKERS_ENABLED=true`) ou `make worker` |
| `$tries` / backoff | `MaxAttempts: 10`, espera crescente entre tentativas |
| Horizon | River UI em `/admin/queues` (só papel admin) |

Regras do projeto:

- **Todo e-mail sai por SMTP** (`internal/mail`, biblioteca go-mail) e **sempre
  pela fila**: nenhuma rota espera o servidor de e-mail.
- **Enfileire dentro da transação** do que gerou o e-mail. Se der rollback, o
  job some junto; se gravar, o e-mail com certeza sai (mesmo que o SMTP esteja
  fora do ar: ele é tentado de novo).
- Modelos de e-mail em `internal/mail/templates/`: `<nome>.html.tmpl` (usa o
  layout) e `<nome>.txt.tmpl` (assunto + texto puro).

### Novo tipo de job

1. Em `internal/queue`, crie `XxxArgs` com `Kind()` (nome fixo, não mude depois)
   e `InsertOpts()` (fila, tentativas).
2. Crie `XxxWorker` com `Work(ctx, job)`; devolver erro = tentar de novo.
3. Registre em `queue.New` com `river.AddWorker(workers, &XxxWorker{...})`.
4. Enfileire com `q.Client.InsertTx(ctx, tx, XxxArgs{...}, nil)`.

## Fluxo de uma requisição

```
HTTP → chi (request id, log, recover, CORS, LoadSession: cookie → sessão no context)
     → Huma (grupo: Require* barra quem não pode → valida tags → Resolve())
     → handler (supplier.go) → DB.InTx / DB.InReadTx (transação) → sqlc → PostgreSQL
     ← Huma serializa a resposta (ou o erro no formato RFC 9457)
```

## Comandos

```bash
make help
```

| Comando | O que faz |
|---|---|
| `make run` | sobe a API (migrations aplicadas no start) |
| `make test` | testes unitários (não precisam de banco), com detector de corridas |
| `make test-integration` | todos os testes, incluindo integração e concorrência no banco `ceasa_test` |
| `make sqlc` | regenera `internal/db` depois de mexer em `queries/*.sql` ou migrations |
| `make migration name=create_customers` | cria um novo arquivo de migration |
| `make db-fresh [force=1] [seed=1]` | **apaga tudo** e recria o banco do zero com as migrations (como o `migrate:fresh` do Laravel); pede para digitar o nome do banco, a não ser com `force=1`. `seed=1` cria em seguida o admin (`email=`/`password=` opcionais) e os dados de exemplo. Recusa banco fora desta máquina e banco com nota fiscal autorizada (sinal de produção) |
| `make seed [email=...] [password=...]` | cria a empresa e cria/atualiza um admin (senha aleatória se não informar) |
| `make seed-demo [only=suppliers\|customers\|products]` | dados de exemplo: 5 fornecedores, 5 clientes e 50 produtos de hortifrúti (fictícios, CPF/CNPJ válidos); rodar de novo não duplica. Não usar em produção |
| `make import-products r1=MERCADORIAS.PDF r2=MERCADORIAS_2.PDF [apply=1]` | produtos do sistema antigo a partir dos dois relatórios de mercadorias em PDF (veja "Importação do sistema antigo"); sem `apply` só mostra a prévia e grava a lista de conferência (CSV) |
| `make import-customers r1=FORNECEDORES_E_CLIENTES.PDF r2=PRAZOS_DE_VENCIMENTO.PDF [apply=1]` | clientes do sistema antigo a partir dos dois relatórios de clientes em PDF; mesma prévia e lista de conferência |
| `make set-password email=... [password=...]` | redefine a senha de um usuário pelo servidor, sem e-mail |
| `make mailpit` | SMTP de desenvolvimento (e-mails em http://localhost:8025) |
| `make worker` | só os workers da fila (opcional; a API já executa os jobs) |

## Adicionando um novo recurso de negócio (ex.: clientes)

1. `make migration name=create_customers`: `CREATE TABLE customers (...)`
   (veja `suppliers` na migration `00002` como modelo).
2. Queries em `internal/db/queries/customers.sql`.
3. `make sqlc`.
4. `internal/customer/customer.go` recebendo um `postgres.DB` e acessando o banco só por `InTx`/`InReadTx`
   (ou, como `supplier`, um `Store` + `TxFunc` quando quiser testar com banco falso).
5. Crie as permissões do módulo (`internal/auth/permissions.go`), proteja cada
   rota com `auth.Protect` e registre no grupo `authed` em `internal/server/server.go`.
6. Testes em `internal/customer/customer_test.go` e um caso no teste de integração.

## Decisões

- **Cadastro único de pessoas** (`parties`): na CEASA o mesmo CNPJ costuma ser
  fornecedor e cliente. Os dados comuns ficam uma vez só; cada papel tem sua tabela.
  - Ao cadastrar, a tela consulta `GET /parties/by-document/{doc}`; se o CPF/CNPJ
    já existe, oferece "usar este cadastro" e manda `partyId` + `partyVersion`
    no `POST /customers` (ou `/suppliers`). A versão evita sobrescrever quem
    editou a pessoa no meio tempo (409).
  - Editar nome, endereço ou contatos pelo cliente muda o fornecedor também (é
    a mesma linha). O gatilho `notify_party_change` (migration `00011`) avisa as
    duas telas em tempo real. Inativar o cliente **não** inativa o fornecedor.
  - Quem pode cadastrar fornecedor **ou** cliente pode consultar o documento, e
    vê os dados da pessoa (inclusive banco/PIX): é o mesmo cadastro.
- **Município pelo código IBGE** (`cities.id`): é o código que a nota fiscal exige.
  A lista vem da migration `00001`, gerada por `scripts/gen-cities-migration.py`.
- **Consignação ou compra direta** por fornecedor (padrão), com comissão em %
  obrigatória na consignação. Cada compra poderá mudar a modalidade.
- **Documento opcional**: produtor pequeno pode ser cadastrado antes de informar
  o CPF; quando informado, é único e precisa combinar com o tipo de pessoa.

- **Fornecedor nunca é apagado**: `DELETE /suppliers/{id}` só inativa (`active = false`), porque estoque e compras vão referenciá-lo.
- **CPF ou CNPJ**: produtor rural costuma ter só CPF. O CNPJ alfanumérico (julho/2026) já é aceito.
- **Documento salvo sem máscara**: a API aceita `11.222.333/0001-81` e grava `11222333000181`.
- **Busca ignora acentos** (`unaccent` do PostgreSQL): "sitio" encontra "Sítio".
- **Recuperação de senha**: link por e-mail com token de uso único (1h), só o
  hash fica no banco; ao trocar a senha, todas as sessões do usuário caem. A rota
  "esqueci a senha" responde igual exista o e-mail ou não.
- **Sem multi-tenant**: um servidor e um banco por cliente, dentro do box.
  Novo cliente = nova instalação (mesmo código, outro servidor).

## Cheques

`internal/check`: os recebidos de clientes (a carteira) e os emitidos pela
empresa (migration `00021`). O que importa é ONDE cada cheque está.

- **Situação** (`checks.status`) e **caminho** (`check_movements`): cada passo
  é uma movimentação, gravada junto com a nova situação na mesma transação.
  ```
  Recebido:  em carteira -> depositado -> compensado | devolvido
             devolvido -> depositado (reapresentação) | resgatado pelo cliente
             em carteira -> repassado ao fornecedor -> compensado | devolvido
             em carteira -> resgatado | cancelado (cadastro errado)
  Emitido:   emitido -> compensado | devolvido | cancelado (sustado)
  ```
  As regras ficam em `check/rules.go` (`Next`, `Allowed`); a API devolve em
  `actions` o que pode acontecer agora, e a tela só mostra esses botões.
- **Devolução** exige a alínea (11, 12, 13, 21...; "other" com o motivo nas
  observações) e conta quantas vezes o cheque voltou.
- **Depósito** exige a conta da empresa (`GET /checks/company-accounts`);
  **repasse**, um fornecedor. Datas: não no futuro nem antes da emissão.
- **Dados do cheque** só mudam antes de qualquer movimentação. O mesmo cheque
  (banco, agência, conta e número) não entra duas vezes.
- **Emitido** pela empresa: exige a conta de onde sai; o emitente é a empresa.
- **Totais por situação** na listagem (o topo da tela) e filtro "bom para até hoje".
- **Permissões:** `checks.view` e `checks.edit` (gerente e financeiro).
- **Ainda não:** leitura do CMC7 (a linha do leitor de cheques). Cada banco usa
  algumas posições de um jeito; fica para quando houver o leitor e cheques
  reais para validar.

## Vendas (etapa 1)

`internal/sale`: o pedido e a venda (migration `00022`). Etapa 1: registrar,
alterar, separar, entregar e cancelar. Baixa no estoque, nota fiscal, contas a
receber e a tabela de preços do dia vêm nas próximas etapas.

- **Número** sem buracos: sai do contador `sale_numbers` dentro da transação
  (se a venda não grava, o número volta).
- **Canal:** balcão, telefone, WhatsApp, vendedor externo, site. Só o balcão
  pode ser sem cliente (consumidor). Cliente **bloqueado ou inativo** é recusado.
- **Itens** (`sale_items`), cada um vendido:
  - na **unidade de estoque** (caixa, unidade...);
  - **a quilo** (`kg`), se o produto vende por peso: sem balança, a quantidade
    em estoque é `kg ÷ peso médio` (37 kg de tomate de 18,5 kg = 2 cx);
  - numa **embalagem** do produto (bandeja de 30): `quantidade × unidades da
    embalagem`, ou vazio quando a embalagem varia.
  Cada item guarda a unidade em texto (`unit_label`) e a quantidade em estoque
  (`stock_quantity`), já prontas para a baixa no estoque da próxima etapa.
- **Valores:** `bruto = quantidade × preço` (no centavo), `total = bruto −
  desconto`. A venda soma os itens (`subtotal − discount = total`, conferido
  também pelo banco).
- **Desconto máximo** fica no papel (`roles.max_discount_percent`, Vendedor =
  5%; vazio = sem limite; o Administrador não tem limite). A conta é sobre o
  desconto total da venda em relação ao subtotal.
- **Parcelas** (`sale_installments`): se a tela não manda, saem da condição
  escolhida, senão da condição padrão do cliente, senão à vista
  (`paymentterm.Schedule`, contadas do dia da venda). Forma: a escolhida, ou
  dinheiro à vista / "a prazo" nas demais. Se a tela manda, a soma tem que
  bater com o total.
- **Situação:**
  ```
  confirmada -> separada -> entregue
  confirmada | separada -> cancelada (com motivo)
  ```
  Venda de balcão com `deliverNow` já nasce entregue. **Entregue não se
  cancela**: vai ser desfeita por devolução (próximas etapas). Itens e dados só
  mudam enquanto confirmada (`PUT /sales/{id}` troca os itens e as parcelas).
- **Permissões:** `sales.view` e `sales.edit` (gerente e vendedor vendem;
  financeiro e conferente só veem).

## Catálogo do site (`internal/site`)

O site institucional roda numa **VPS** (app `site/`), fora do box. O box não
recebe conexões da internet para isso: é ele que **envia** o catálogo.

- `site_items`: quais **produtos do cadastro** aparecem em `/produtos` no
  site (um item por produto, `product_id` único) e o que só o site precisa:
  categoria no site (frutas/exóticas/ovos), descrição curta, opção Faisão
  Select, linha própria, ordem e visível ou não. O nome é o do produto
  (nome, variedade e classificação) e acompanha o cadastro; `name` é um nome
  próprio opcional para o site ("Maçã" em vez de "Maçã Gala Extra"). Produto
  inativo sai do site sozinho. O `id` enviado ao site é o do **produto**.
- `Pusher` (sobe com a API quando `SITE_URL` e `SITE_TOKEN` estão
  configurados): **envia na hora** quando muda algo que aparece no site. Ele
  ouve os mesmos avisos do banco que atualizam as telas (`Hub.Subscribe`;
  tópicos `site`, `products`, `daily_prices` e `resync`), espera 300 ms para
  juntar mudanças seguidas e envia (em geral < 1 s). Se o site não responder,
  tenta de novo em 5 s, 10 s, 20 s... Além disso, a cada minuto calcula o hash
  dos itens visíveis e, se mudou
  (ou passaram 30 min), faz `PUT {SITE_URL}/api/catalog` com
  `Authorization: Bearer SITE_TOKEN`. Salvar um item chama `Kick()` e envia
  logo. Resultado em `site_sync` (uma linha: último envio, último erro), que
  a tela mostra; o erro é gravado numa transação própria para não se perder.
- Rotas (permissão `site.edit`, do gerente): `GET /site/items` (itens, os
  produtos ativos que ainda não estão no site e a situação do envio),
  `POST /site/items` (com `productId`), `POST /site/items-bulk` (vários
  produtos de uma vez, no fim da lista em ordem alfabética; categoria no site
  única ou automática: ovos em Ovos, o resto em Frutas), `PUT /site/items/{id}` (com
  `version`), `PUT /site/items-order` (todos os ids na nova ordem) e
  `POST /site/push` (envia já; 409 se não configurado, 502 com o motivo se o
  site não respondeu).
- **Ordem no site** (`site_sync.sort_mode`, `PUT /site/sort`): `manual` (as
  setas, `position`) ou `name` (A a Z, ordem do português). Não há ordem por
  preço: o site público não mostra preço (concorrência); o preço de cada
  cliente aparece só dentro da área do cliente.
- Sem `SITE_URL`/`SITE_TOKEN` o cadastro funciona normalmente; só não envia.

## Área do cliente no site (`internal/portalsync`)

Com `SITE_URL` e `SITE_TOKEN` configurados, a área do cliente passa a morar no
site (VPS), com login próprio; o `/portal` do box fica sem uso e os e-mails
(convite, senha, pedido confirmado/recusado) apontam para `SITE_URL/area`.
O `Syncer` roda a cada 20 s (e quando o realtime avisa) e faz, nesta ordem:
busca o inbox do site (cotações viram `web_orders` com `portal_quote_id`
único, então buscar duas vezes não duplica; cancelamentos; "esqueci a senha"
vira o e-mail com o link), envia as contas, envia os dados de cada cliente
que mudaram (hash em `portal_sync_customers`) e envia a situação das cotações
que mudaram (`web_orders.portal_pushed_status`). O inbox também traz as
solicitações do formulário público "Minha cotação" (`leads`), que viram
pedido na caixa de entrada (`inbox.SaveSiteLead`: origem `site`, sem
`web_order_id`, `message_id = site-lead:N`, cliente achado pelo e-mail ou
telefone). O estado aparece em
`portal_sync`. Detalhes do lado do site: [site/README.md](../site/README.md).

## Área do cliente (portal), parte 1: acesso

O cliente entra com login próprio para ver preços do dia e compras (parte 2)
e cuidar dos dados de contato. O acesso é **separado** do dos funcionários:

- tabelas próprias (`portal_accounts`, `portal_sessions`,
  `portal_password_tokens`), cookie próprio (`ceasa_portal`) e rotas em
  `/portal/...` com outro esquema de segurança no OpenAPI (`portalCookie`);
- a sessão do portal só é lida nas rotas `/portal/` (`portal.LoadSession`), e
  `portal.Require` barra quem não tem; o `RequireUser` das rotas internas não
  conhece a sessão do cliente. O teste `TestEveryRouteHasPermission` confere
  que nada do portal fica fora de `/portal/` e vice-versa;
- tudo o que o cliente lê e grava usa o cliente **da conta logada**, nunca um
  id vindo do navegador.

Fluxo: o box dá acesso (`POST /customers/{id}/portal-accounts`, permissão
`customers.edit`, também direto no cadastro de cliente novo) → e-mail com o
login e o link `/portal/criar-senha?token=` (vale 3 dias, uso único) → o
cliente cria a senha e entra. "Esqueci a senha" manda link de 1 hora e
responde igual exista o e-mail ou não. Login com o mesmo hash (Argon2id) e o
mesmo limite de tentativas dos funcionários; as entradas vão para o registro
de acessos com `area = 'portal'`. Desativar a conta (ou inativar o cliente)
derruba as sessões abertas.

"Meus dados" (`GET/PUT /portal/profile`) muda só contato e endereço; CPF/CNPJ,
razão social e IE ficam com o box (saem na nota). O histórico registra o
autor como a conta do cliente (`audit_log.actor_portal_account_id`, lido de
`app.portal_actor_id`), e a tela mostra "Fulano (área do cliente)".

### Parte 2: produtos e compras

- `GET /portal/products`: os produtos ativos com o preço que vale **hoje**
  para o cliente (`price.Catalog`): o preço próprio da tabela dele; senão o
  preço do dia publicado **na data**, com o ajuste da tabela; senão vazio
  ("preço a confirmar"). Diferente da venda no balcão, o preço de um dia
  anterior não aparece. `available` = tem saldo livre (o que não está
  prometido em pedidos confirmados); a quantidade não é mostrada.
- `GET /portal/purchases` e `/portal/purchases/{id}`: as vendas do cliente da
  conta logada, com itens, parcelas (em aberto, vencida, paga), o que falta
  pagar e o que já venceu. A compra de outro cliente responde 404.
- A tela de produtos se atualiza a cada 2 minutos e ao voltar para a aba (o
  tempo real por SSE é só do sistema interno).

### Parte 3: pedido pelo site (`internal/weborder`)

O pedido do cliente é **separado da venda**: pode ter item com "preço a
confirmar" e item sem estoque (quem decide é o box), e não mexe no estoque
nem no contas a receber.

- Cliente: `POST /portal/orders` (itens, retirar/entregar, data desejada,
  observação). Cada item guarda o preço que o cliente viu (`quoted_price`,
  vazio = a confirmar). Ele lista, abre e cancela enquanto está aguardando.
- Box (`sales.view` para ver, `sales.edit` para decidir): `GET /web-orders`
  (aguardando primeiro, com a contagem para o selo do menu, em tempo real
  pelo assunto `web_orders`), `GET /web-orders/{id}`,
  `POST /web-orders/{id}/reject` (motivo para o cliente).
- **Confirmar = lançar a venda**: a tela abre a venda já preenchida
  (`/app/sales/new?pedidoSite=ID`) e manda `webOrderId` no `POST /sales`. Na
  mesma transação, `weborder.Accept` trava o pedido, confere que está
  aguardando e que a venda é do mesmo cliente, e liga a venda ao pedido. Se
  algo falha, nem a venda é gravada. Um pedido confirma uma venda só.
- E-mail ao cliente quando confirma (com o link da compra) ou recusa (com o
  motivo).

## Caixa de entrada de pedidos (`internal/inbox`)

Todo pedido nasce em `inbox_orders`, venha de onde vier, e tem uma linha do
tempo (`inbox_events`) até a entrega.

- **Canais**: `email` (lido do pedidos@), `site` (o pedido da área do cliente
  entra sozinho, pelo gatilho `web_orders_inbox`, e acompanha a confirmação
  ou a recusa feitas na tela do pedido do site), `phone`, `counter`,
  `whatsapp`, `salesperson`, `other` (registrados na tela, com texto e fotos:
  `POST /inbox` em multipart).
- **Situação**: `new` → `in_progress` (alguém pegou: `assigned_to`) →
  `converted` (virou venda) ou `discarded` (com o motivo). Reabre o
  descartado, ou o que virou venda e a venda foi cancelada.
- **Virar venda**: `POST /sales` com `inboxOrderId`. Na mesma transação,
  `inbox.Convert` trava o pedido, confere que está aberto e liga a venda. O
  mesmo pedido não vira duas vendas; se falhar, nem a venda é gravada. A venda
  mostra de volta `inboxOrderId`.
- **Linha do tempo**: os eventos do pedido mais, depois da venda, as mudanças
  de situação dela (do `audit_log`) e as notas fiscais.
- **Anexos** ficam no banco (`inbox_attachments`, bytea): entram no backup.
  `GET /inbox/{id}/attachments/{aid}` abre imagem e PDF no navegador; o resto
  baixa (HTML nunca é servido como página).
- **Leitura do e-mail** (`MailPoller`, sobe com a API quando há
  `ORDERS_IMAP_HOST`): IMAP só leitura (`EXAMINE`), a cada
  `ORDERS_IMAP_POLL_SECONDS`. Guarda a posição (UIDVALIDITY + último UID) em
  `inbox_mail_state` e o `Message-ID` é único: ler de novo nunca duplica
  (idempotente). Remetente → cliente pelo e-mail da pessoa ou de um contato;
  e-mail vindo de um usuário do sistema é tratado como encaminhado (acha o
  remetente original nas linhas "De:"/"From:"). Texto puro preferido; HTML vira
  texto; imagem pequena no corpo (logo de assinatura) é ignorada; anexo acima
  de 15 MB e e-mail acima de 40 MB ficam só na caixa, com aviso.
  `POST /inbox/mail/check` lê na hora ("Verificar agora").
- **Permissões**: ver = `sales.view`; atender = `sales.edit`.
- **Teste** (`internal/server/inbox_test.go`): um servidor IMAP de verdade em
  memória (go-imap), com e-mail com PDF, encaminhado e só HTML.

## Frete por km (`internal/delivery`, `internal/routing`)

Quando o Faisão entrega, a venda cobra a distância de carro do box até o
cliente × o preço do km.

- **Configuração** (`delivery_settings`, uma linha; `prices.edit`): preço do
  km (vazio = não cobra), ida e volta (km × 2), frete mínimo, frete grátis a
  partir de um valor de pedido. `Fee` aplica a regra (a tela repete a conta só
  para mostrar).
- **Onde fica o box**: `units.address/latitude/longitude`
  (`PUT /delivery/units/{id}`; só com endereço, localiza no mapa).
- **Distância do cliente** (`customer_distances`, por box): `GET
  /delivery/quote` usa a guardada; senão localiza o endereço do cliente e
  calcula a rota (OpenRouteService, `ROUTING_ORS_KEY`), **fora da
  transação**, e guarda. Endereço mudou = calcula de novo. Correção manual
  (`PUT /customers/{id}/distances/{unitId}`, `sales.edit`) vale e não
  recalcula; sem `km` esquece a correção. Sem serviço ou sem como calcular, a
  resposta traz `problem` e a tela pede o km.
- **Venda**: `freight {km, amount?}` só na entrega. A API recalcula a regra;
  `amount` abaixo dela conta como desconto (limite do papel, como os itens);
  acima vale (pedágio). Guarda km, preço, ida e volta e o sugerido; `total =
  subtotal − desconto + frete` (CHECK no banco).
- **Nota**: o frete é rateado nos itens pelo valor de cada um (`Apportion`,
  soma exata ao centavo), entra na base do ICMS/PIS/COFINS, em `vFrete` (item e
  total) e no `vNF`; `modFrete` 0 (por conta do remetente) quando há frete
  cobrado. **A tributação do frete precisa ser conferida pelo contador.**
- **Testes**: `internal/server/delivery_test.go` (serviço de rotas falso no
  formato do ORS), `fiscal_test.go` (nota com frete, XML no XSD),
  `nfe_test.go` (`nfe-frete`).

## Mapa de pedido por lojas (`internal/storeorder`, `internal/sheet`)

A rede de supermercados pede numa grade produto × loja; o mapa vira uma venda
por loja.

- **Lojas do cliente** (`customer_stores`): código da loja na rede, nome e,
  se a loja tem CNPJ próprio, o cadastro dela (`billing_customer_id`: a venda
  e a nota saem no nome dela; senão no do cliente do mapa).
- **Código do cliente** (`customer_products`): código e descrição dele → nosso
  produto, com o **fator** (unidades dele por unidade nossa de estoque: caixa
  de 20 kg = 20). O preço do mapa é por unidade dele.
- **Planilha** (`internal/sheet`): lê .xlsx/.xlsm por streaming (encoding/xml
  direto do zip) e para depois de 300 linhas vazias seguidas: a planilha real
  vem "formatada até a linha 1 milhão" (35 MB) e é lida em 0,2 s. Só valores
  (o resultado das fórmulas); macro nunca roda.
- **Layout** (`ParseMap`): a linha com COD; preço = primeira coluna depois do
  código com CUSTO/PREÇO/VALOR; lojas = as colunas depois do preço até TOTAL,
  com o número da loja na linha de cima; descrição = a coluna com mais texto
  entre código e preço; embalagem = a com mais "20"/"24X1".
- **Importar** (`POST /store-orders/import`, nada é gravado): reconhece lojas
  (código ou nome) e códigos já conhecidos; sugere o produto pelo nome (a
  palavra principal tem de bater: `suggest`), com fator 1 para produto vendido
  por kg ou unidade. Também lê um anexo da caixa de pedidos.
- **Mapa** (`store_orders` + linhas + células): rascunho editável; gravar cria
  as lojas novas e aprende os códigos (`learn`). O detalhe traz totais, as
  células que não fecham a embalagem e o disponível no box.
- **Confirmar**: `sale.Create` uma venda por loja na mesma transação (todas ou
  nenhuma; erro diz a loja), quantidade ÷ fator e preço × fator; liga
  `sales.store_order_id/customer_store_id` e o pedido da caixa de entrada.
- **Impressão** (tela): separação geral (total por produto + quebra por loja)
  e romaneio por loja (uma página por loja, com assinatura).
- **Idempotência com arquivo grande**: a impressão digital usa os primeiros
  10 MB do corpo + o tamanho; o resto segue intacto (antes cortava o envio).

## Importação do sistema antigo (`internal/legacy`, `cmd/import-products`)

O sistema atual só exporta PDF (relatório de impressora, colunas de largura
fixa). O texto sai com `pdftotext -layout` (pacote `poppler-utils`, que a
instalação já põe) e cada linha vira dado por expressão regular.

- **Relatório 1** ("Alíquotas de ICMS: completo – ativas"): os produtos
  ativos, com unidade, ICMS de saída/entrada e as **variações** (subcódigos com
  outros pesos de caixa).
- **Relatório 2** ("Alíquotas de ICMS: completo", ativos e inativos): NCM,
  PIS e COFINS (CST e alíquota).
- **Plano** (`BuildPlan`): os ativos do 1, completados pelo 2 (pelo código).
  Ficam fora a quebra de mercado (a perda aqui é movimentação do lote), as
  despesas e o que só está no 2 (desativados). Unidade mapeada (CX→caixa,
  PT→pacote, BJ→bandeja...), categoria pelo grupo e pelo nome, peso da
  embalagem tirado do nome, variações guardadas nas observações.
- **Grupos fiscais** por tratamento (ICMS + PIS/COFINS), **não validados**:
  hortifrúti isento usa o "Hortifrúti in natura", ovos o "Ovos", o resto
  "Sistema antigo: ICMS 20% · PIS/COFINS alíquota zero" etc. Só a regra
  dentro do estado; a interestadual o contador define.
- **Pode rodar de novo**: o produto com o mesmo código não duplica; só completa
  o que estiver vazio. Sem `apply`, nada é gravado.
- **Conferência** (CSV com `;`, abre no Excel): sem NCM, nome cortado, unidade
  sem equivalente, linha não entendida, o que ficou fora e por quê.

### Clientes (`cmd/import-customers`)

Dois relatórios com os mesmos cadastros, na mesma ordem: a **relação de
clientes** detalhada (CPF/CNPJ, IE, CNAE, telefones, endereço) e a de **prazos
de vencimento** (fantasia, uma coluna de código sem título e o prazo). Aqui o
`pdftotext -layout` muda o espaçamento de página para página, então as linhas
são remontadas pela posição de cada palavra (`pdftotext -bbox`, `BBoxLines`):
coluna = (x − margem) / largura média do caractere.

- **Entra** só quem tem CPF/CNPJ válido. Cadastros com o mesmo documento viram
  um só (a base é o mais completo; os outros apelidos vão para as observações).
- **Fica fora**: contas à vista do balcão, sem documento, documento inválido e
  contas internas (código Q, avaria, bonificação, acerto, devolução, comissão,
  desconto).
- **Prazo** vira a condição de pagamento padrão ("À vista", "N dias"; cria a
  que faltar). **IE** define o contribuinte (número → contribuinte, ISENTO →
  isento). **Município** pelo nome sem acento + UF, aceitando nome cortado,
  "S."/"STA", apelidos (Parati, Campos, Caxias) e uma letra de diferença.
- **Tipo** do cliente pelo nome (supermercado, restaurante, distribuidora);
  "INATIVO" no nome entra inativo. O código da coluna sem título (D, C, NF,
  V...) vai para as observações: ninguém sabe o que significa.
- Todos entram como **clientes**. O relatório não diz quem é fornecedor, então
  quem tem sinal forte entra **também como fornecedor** (`supplierOf`): fora do
  RJ (a empresa vende para o Rio e compra de fora), CNAE agrícola (01–03) ou
  nome de produtor (sítio, fazenda, agrícola, cooperativa...). O tipo sai do
  nome (cooperativa, produtor ou atacadista) e o prazo de compra fica em branco.
  Cada um aparece na lista de conferência; marcado por engano se desmarca na tela.
- **Pode rodar de novo**: mesmo CPF/CNPJ não duplica; só completa o vazio.

## Nota fiscal (etapa 5a: base fiscal)

A empresa emite direto com a SEFAZ (sem API de terceiros). A 5a prepara tudo
o que a nota precisa; assinar, transmitir e imprimir vêm nas partes seguintes.

- **Configuração** (`fiscal_settings`, uma linha): ambiente (homologação ou
  produção), séries da NF-e e da NFC-e, natureza da operação, informações
  complementares e o CSC da NFC-e. O CSC é selado com a `SECRETS_KEY` (como o
  certificado) e nunca volta na API: só `hasNfceCsc` e o id.
- **Grupos fiscais** (`tax_groups` + `tax_rules`): cada produto aponta para um
  grupo (`products.tax_group_id`, mais o CEST). O grupo tem até duas regras,
  dentro do estado (CFOP 5xxx) e para outro estado (6xxx), com CST/CSOSN do
  ICMS, PIS, COFINS, alíquotas e os campos do IBS/CBS. As regras semeadas
  (hortifrúti in natura: 5102/6102, CST 40, PIS/COFINS 06) são só ponto de
  partida e vêm **não validadas**; o contador confere e o nome dele marca o
  grupo como validado. Mudar regras sem informar o nome tira a validação. Em
  produção, grupo não validado impede a nota; em homologação é só aviso.
- **Modelo** (`fiscal.ChooseModel`): NFC-e (65) para balcão com retirada e sem
  cliente, ou pessoa física do mesmo estado; NF-e (55) no resto. Dá para
  forçar o modelo, e a API recusa o que não cabe (`CheckModel`).
- **A nota nasce da venda** (`POST /sales/{id}/invoice`): monta um rascunho com
  o destinatário, os itens (cópia com CFOP, CST e impostos calculados) e os
  totais, e devolve `issues`: o que impede (`error`) ou merece atenção
  (`warning`), cada um com `where` (`company`, `certificate`, `customer`,
  `settings`, `product:ID`, `tax_group:ID`) para a tela levar ao lugar de
  corrigir. Gerar de novo apaga o rascunho e refaz (uma nota ativa por venda).
  O número só é tomado na transmissão, para não deixar buraco na numeração.

| Rota | Permissão |
|---|---|
| `GET /fiscal/settings` | `invoices.view` ou `fiscal.edit` |
| `PUT /fiscal/settings` | `fiscal.edit` |
| `GET /fiscal/tax-groups` | qualquer usuário (o cadastro de produto usa) |
| `POST/PUT /fiscal/tax-groups` | `fiscal.edit` |
| `GET/POST /sales/{id}/invoice` | `invoices.view` / `invoices.edit` |
| `GET /invoices`, `GET /invoices/{id}` | `invoices.view` |

### Etapa 5b: XML, chave de acesso e assinatura

O pacote `internal/fiscal/nfe` não conhece o banco: recebe um `Document` e
devolve a `<NFe>` assinada.

- **XML 4.00** montado já na forma canônica (C14N: sem espaços entre os
  elementos, nada vazio, texto escapado como o C14N escapa). Assim o resumo
  assinado é o próprio `<infNFe>`. Textos passam por `clean` (só Latin-1, sem
  quebra de linha, tamanho máximo do leiaute). Em homologação, o nome do
  destinatário e o 1º item da NFC-e saem com os textos que a SEFAZ exige.
- **Chave de acesso** (`AccessKey`): 43 dígitos + DV módulo 11 (conferido com
  o exemplo do Manual de Orientação). O `cNF` é aleatório e diferente do número.
- **Assinatura** XMLDSig envelopada, RSA-SHA1, C14N, com o certificado A1
  (`certificate.Load`). `nfe.Verify` confere resumo e assinatura.
- **NFC-e**: `infNFeSupl` com o QR Code versão 2 (hash SHA-1 com o CSC) e o
  endereço de consulta. Os endereços vêm da configuração (padrão: RJ).
- **Impostos montados**: ICMS 00, 40, 41, 50, 90 e CSOSN 102, 103, 300, 400,
  900; PIS/COFINS por alíquota (01, 02), não tributados (04–09) e outros
  (49–99). O resto (ST, redução de base, PIS por quantidade) aparece como
  pendência na nota.
- **Testes**: cada caso (NF-e no estado, interestadual, NFC-e com e sem CPF) é
  validado contra os XSD oficiais (`testdata/schemas`) e conferido com o
  `xmllint --c14n` (o XML gerado tem de ser igual à sua forma canônica).

Na API, `fiscal.assemble` monta o `Document` a partir do rascunho, da venda
(canal → `indPres`, retirada/entrega → `modFrete`, parcelas → `pag` e
duplicatas) e da empresa. `GET /invoices/{id}/xml-preview` (`invoices.edit`)
devolve o XML assinado com o **próximo número, sem tomá-lo**: serve para o
contador conferir e para testar no validador público da SEFAZ antes do
credenciamento. Se a venda mudou depois do rascunho, a resposta pede para
refazer.

**Numeração** (`invoice_sequences`): o próximo número por ambiente, modelo e
série. A configuração deixa começar de onde o sistema antigo parou, nunca
para trás de um número já usado. O número só será tomado na transmissão.
A configuração também guarda o responsável técnico (`infRespTec`, exigido por
algumas UFs).

### Etapa 5c: web services da SEFAZ

`internal/fiscal/sefaz` conversa com a SEFAZ (SOAP 1.2, NF-e 4.00) com o
certificado A1 na conexão. O RJ autoriza NF-e e NFC-e na SVRS; os endereços
ficam numa tabela (`svrs`) por modelo e ambiente. **Conferir no portal da SVRS
antes de ligar a produção.** `SEFAZ_BASE_URL` troca todos (testes);
`SEFAZ_CA_FILE` soma as autoridades da ICP-Brasil às do sistema.

- **Transmitir** (`POST /invoices/{id}/transmit`): na mesma transação, toma o
  número (`TakeInvoiceNumber`, trava a sequência), monta e assina a nota, grava
  `processing` e põe o job `transmit_invoice` na fila `fiscal` (River). O job
  manda o `enviNFe` síncrono (lote assíncrono: espera o recibo), e grava
  `authorized` (xml = `nfeProc`), `rejected` (motivo em `status_reason`) ou
  `denied`. SEFAZ fora do ar ou sem resposta: `last_error` na nota e a fila
  tenta de novo (10s, 30s, 1min... até 30 vezes). **Antes de reenviar, consulta
  a chave**: se a primeira tentativa foi autorizada e a resposta se perdeu, não
  manda de novo. Duplicidade (204) também consulta.
- **Rejeitada**: o número fica com a venda. Refazer o rascunho (`POST
  /sales/{id}/invoice`) reaproveita o mesmo número. Se a nota não vai sair,
  inutiliza-se o número.
- **Cancelar** (`/invoices/{id}/cancel`, evento 110111) e **carta de correção**
  (`/invoices/{id}/corrections`, 110110, só NF-e, até 20): na hora, fora da
  transação (a rede não segura o banco). Só o registrado (135/136/155) fica em
  `invoice_events`, com o `procEventoNFe`.
  **Resposta perdida:** se a SEFAZ registrou o evento mas a resposta não
  chegou (ou o servidor caiu antes de gravar), o reenvio recebe
  "duplicidade" (573, ou 580 no cancelamento); o sistema consulta a nota e
  grava o evento que a SEFAZ tem (protocolo e `procEventoNFe` da consulta),
  em vez de mostrar erro.
- **Inutilizar** (`/fiscal/inutilizations`): números pulados ou de notas
  rejeitadas; recusa número que já foi para a SEFAZ. Fica em
  `invoice_inutilizations` com o `procInutNFe`, e a nota rejeitada do número
  passa a `inutilized`. A mesma faixa já inutilizada (563, resposta perdida
  no primeiro envio) é gravada com o retorno que veio.
- **Status do serviço** (`/fiscal/sefaz-status`) e **XML autorizado**
  (`/invoices/{id}/xml`).
- **Venda com nota**: na fila ou autorizada, a venda não muda nem cancela
  (cancele a nota antes); rascunho sem número sai junto com a venda cancelada.
- **Testes**: `sefaz_test.go` (cliente, TLS com certificado do cliente) e
  `server/sefaz_test.go` com uma SEFAZ falsa: autorização, carta de correção,
  cancelamento, rejeição com o mesmo número, resposta perdida (consulta em vez
  de reenviar) e inutilização.

### Etapa 5d: DANFE, cupom, e-mail, contingência e guarda dos XML

Tudo o que se imprime ou envia sai do XML autorizado (`internal/fiscal/danfe`
lê o `nfeProc`), não do banco: é o que a SEFAZ autorizou.

- **DANFE da NF-e** (`GET /invoices/{id}/danfe`, `?print=true` = as vias da
  configuração): PDF A4 retrato gerado no Go (`go-pdf/fpdf`), com canhoto,
  código de barras Code 128C da chave, duplicatas, impostos, produtos em
  quantas folhas precisar e dados adicionais. Homologação sai com "SEM VALOR
  FISCAL"; cancelada, com "CANCELADA".
- **Cupom da NFC-e** (`GET /invoices/{id}/receipt`): os dados já formatados;
  a tela `/app/fiscal/cupom/{id}` monta o cupom de 80 mm com o QR Code e
  imprime. Com a tela da nota aberta, o cupom sai sozinho quando a NFC-e é
  autorizada (configurável).
- **E-mail ao cliente**: ao autorizar, se a configuração manda e o cliente tem
  e-mail, o job `email_invoice` manda o XML (e o DANFE, na NF-e). Também pelo
  botão (`POST /invoices/{id}/email`, com outro endereço se quiser). A
  mensagem é montada na hora do envio, não fica guardada na fila.
- **Contingência** (`POST /invoices/{id}/contingency`, nota na fila com a
  SEFAZ sem responder): a nota é assinada de novo com outra chave (o tpEmis
  faz parte dela), o mesmo número e `dhCont`/`xJust`.
  - NFC-e **offline** (tpEmis 9): o cupom sai na hora com "EMITIDA EM
    CONTINGÊNCIA" e o QR Code offline (dia, valor e DigestValue); a fila manda
    quando a SEFAZ voltar. As tentativas cobrem ~25 horas (o prazo é 24).
  - NF-e na **SVC-AN** (tpEmis 6): vai para `svc.fazenda.gov.br`.
  - A tentativa normal fica em `replaced_key`/`replaced_xml`. Se ela tinha
    sido autorizada (a resposta é que se perdeu), a SEFAZ recusa a de
    contingência com 539 e o sistema volta para a normal.
- **Guarda dos XML (5 anos)**: os XML ficam no banco (e no backup). Gatilhos
  impedem apagar nota que passou pela SEFAZ, eventos e inutilizações.
  `GET /fiscal/xml-export?from=&to=` baixa um ZIP do período para o contador
  (notas, eventos e inutilizações).
- **Testes**: `danfe` (leitura do XML, PDF conferido com `pdftotext`, Code
  128), `nfe` (contingência validada no XSD, QR Code offline) e
  `server/sefaz_test.go` (SVC-AN, 539 volta para a normal, NFC-e offline com
  cupom antes da SEFAZ, e-mail com anexos, ZIP, gatilhos).

## Faisão Select (classificação no estoque, venda, site e área do cliente)

A linha premium sai do mesmo estoque: parte das caixas de um lote passa nos
critérios e vira Select.

- **Ficha no produto:** `products.select_eligible` e `select_criteria` (até 12
  critérios, ex.: "Calibre 100 a 120"). É o checklist da classificação.
- **Classificar** (`POST /stock/lots/{id}/select`, permissão
  `select.classify`): só lote convencional de produto elegível, com **todos**
  os critérios da ficha marcados e quantidade ≤ saldo. As caixas saem do lote
  e vão para o **lote Select dele** (`lots.line = 'select'`,
  `parent_lot_id` = origem; um por lote de origem, criado na primeira vez,
  com a mesma entrada, fornecedor, local, validade e custo; o peso acompanha a
  proporção). Movimentações `select_out` / `select_in` (com `related_lot_id`)
  e o registro em `select_classifications` (quem, quando, critérios).
- **Desclassificar** (`POST /stock/lots/{id}/unselect`, no lote Select): as
  caixas voltam ao lote de origem, também registrado. As duas operações travam
  os lotes na mesma ordem (origem, depois Select).
- **Venda (parte 2, migration `00041`):** cada item tem a linha
  (`sale_items.line`: `conventional` ou `select`, só para produto elegível).
  A baixa (`LockProductLots` por produto e linha), a sugestão de separação e a
  disponibilidade (`?line=select`) usam só os lotes da linha do item; ler na
  separação a etiqueta de um lote da outra linha é recusado com a mensagem
  certa. Na nota, o item Select sai como "… - Faisão Select". O resumo por
  produto mostra `balance` (convencional) e `selectBalance`.
- **Preço do dia Select:** `daily_prices.line`; na grade, o produto elegível
  tem `selectPrice` (e o último antes do dia). A cotação (`/prices/quote?line=select`)
  usa o preço do dia Select com o ajuste % da tabela do cliente; os preços
  próprios da tabela valem só para o convencional.
- **Etiqueta:** o lote Select sai com a faixa "FAISÃO SELECT" e o lote de
  origem (`/app/stock/labels?lots=ID&copies=N`, até 200 cópias: uma por caixa).
- **Site e área do cliente (parte 3, migration `00042`):** a área do cliente
  mostra, no produto elegível, o bloco "Faisão Select" com o preço do dia
  Select (com o ajuste % da tabela do cliente) e se há caixa Select livre
  (lotes Select − pedidos Select confirmados). O pedido do site guarda a
  linha do item (`web_order_items.line`); ao confirmar, a venda já vem em
  Select. O catálogo enviado ao site leva `selectStatus` (`available`,
  `sold_out` ou vazio) nos itens cotados na linha Select de produto
  elegível; o envio acontece também quando muda o estoque ou uma venda (só se
  o catálogo mudou).

## Estoque por lote (vendas, etapa 4)

`internal/stock` (migration `00025`).

- **Entrada de mercadoria** (`stock_entries`): fornecedor, data, modalidade
  (compra direta ou consignação, com a comissão; o padrão vem do fornecedor) e
  nota/romaneio. **Cada linha vira um lote** (`lots`): produto, local (padrão:
  o local padrão), quantidade em unidades de estoque, peso total (dá o peso
  médio do lote) e custo por unidade (compra direta).
- **Validade:** `products.shelf_life_days`; o lote vence na entrada + validade.
  Estado: vencido, crítico (vence hoje ou amanhã), atenção (em até 7 dias), ok.
- **Cor do dia:** o dia da semana da entrada. A cor (e o nome do rolo) de
  cada dia fica em `day_colors` (migration `00026`), editável em
  Administração → Cores do dia (`stock.edit`); o padrão é segunda vermelho,
  terça azul, quarta amarelo, quinta verde, sexta laranja, sábado roxo,
  domingo cinza. Mudar vale também para os lotes que já entraram.
  A etiqueta (`/app/stock/labels`, 100 × 60 mm) traz o dia em letra grande, o
  produto, o fornecedor, a validade e o **QR Code com o código do lote
  (`L123`)**; a cor vem do rolo colorido do dia. Uma etiqueta por pilha ou pallet.
- **Saldo** (`lots.balance`, nunca negativo) e **movimentações**
  (`stock_movements`): entrada, venda, volta de venda cancelada, perda (com
  motivo: amassado, passou do ponto, podre, temperatura, outro) e ajuste de
  contagem (contou X: a diferença vira ajuste).
- **Baixa da venda** (`stock.Allocate`), na mesma transação da mudança de
  situação: ao **separar**, ao **entregar sem separar** e na venda de balcão
  entregue na hora. Sai primeiro do **lote lido na etiqueta** (`picks`), depois
  do que **vence primeiro** (sem validade: o que chegou antes). Os lotes do
  produto são travados (`FOR UPDATE`) sempre na ordem do id, e os produtos em
  ordem crescente: duas separações ao mesmo tempo não se travam. **Sem estoque
  suficiente, a venda sai assim mesmo** e o item mostra quanto faltou.
  `sale_item_lots` guarda de que lote saiu cada item.
- **Cancelar a venda separada** devolve ao lote de onde saiu
  (`stock.Release`). Entregue não cancela (vai ser devolução).
- **Lista de separação** (`GET /sales/{id}/picking`): de que pilha tirar cada
  item, com a cor do dia, e os outros lotes para escolher (sem reservar nada).
- **Disponível** = saldo − o que está em pedidos confirmados (ainda sem baixa);
  a tela da venda avisa quando passa do disponível.
- **Permissões:** `stock.view` (gerente, conferente, vendedor, financeiro) e
  `stock.edit` (gerente, conferente): entrada, perda, contagem, troca de local.
- **Ainda não:** acerto da consignação com o produtor, transformação
  (desmembrar caixa, reembalar), pallet com etiqueta própria e a balança
  (perguntas 7.10 a 7.14).

### Qualidade do lote (`internal/stock/quality.go`)

- **Em avaliação** (`lots.hold_reason`): o lote fica fora da venda, da lista de
  separação e da transferência, e o saldo dele não conta como disponível (nem
  no site). Pode chegar assim na entrada (`holdReason` na linha) ou ser posto
  depois; liberar volta ao normal. Ler a etiqueta de um lote em avaliação na
  separação é recusado.
- **Sai antes** (`lots.priority_reason`): vai na frente da ordem normal (o que
  vence primeiro), atrás só do lote lido na etiqueta (`stock.Plan`).
- **Fotos** (`lot_photos`, até 20 por lote): a tela reduz para JPEG de até
  1600 px antes de enviar; o tipo é lido do conteúdo (só JPEG, PNG, WebP).
- **Histórico** (`lot_events`): avaliação, liberação, prioridade e fotos, além
  das movimentações de saldo.
- **Pedidos com falta** (`GET /stock/shortages`): calculado na hora. O saldo
  livre de cada produto, linha e box (sem lote em avaliação) vai para os pedidos
  confirmados na ordem da entrega; o que passa do saldo é a falta. "Aguardar
  reposição" fica na venda (`shortage_ack_*`); chegou mercadoria, o pedido sai
  da lista sozinho.

## Compras (`internal/purchase`)

- **Pedido de compra** (`purchase_orders` + linhas): fornecedor, box que
  recebe, entrega prevista, modalidade (a do fornecedor, se não informar) e o
  que se pede de cada produto, com o custo combinado. Código `PC12`.
- **Receber**: a entrada de mercadoria com `purchaseOrderId` (mesmo fornecedor
  e box). Cada lote aponta para a linha do pedido (`lots.purchase_order_line_id`;
  sem a linha, vale a do mesmo produto) e o recebido da linha é a soma dos lotes.
- **Situação**, calculada: aberto (nada chegou), parcial, recebido; "fechar com
  o que faltou" (`close`) e cancelar (só antes de chegar algo). Alterar só antes
  de chegar algo. Fechado com pendência pode reabrir; cancelado, não.
- **Reposição** (`GET /purchases/replenishment`): por produto no box, vendas
  por dia (movimentações de venda menos devoluções nos últimos `lookback`
  dias) × `days` + vendido e não separado − saldo livre (sem lote em
  avaliação) − pedido e não chegou, arredondado para cima. Fornecedor sugerido:
  o preferido no cadastro, senão o da última entrada.
- Permissões `purchases.view` / `purchases.edit` (gerente faz; conferente e
  financeiro veem).

## Contas a receber e caixa (vendas, etapa 3)

`internal/receivable` (migration `00024`).

- **Conta a receber = a parcela da venda** (`sale_installments`), sem cópia:
  ganhou `paid_amount` e `paid_at` (quitada). Entram as parcelas das vendas
  não canceladas. Totais: vencido, vence hoje, próximos 7 dias, em aberto.
- **Recebimento** (`receipts`): parcial ou total, nunca acima do que falta;
  a parcela fica travada (`FOR UPDATE`) para dois recebimentos ao mesmo tempo
  não passarem do valor. Formas: dinheiro, pix, cartão, cheque, boleto,
  transferência. **Nunca é apagado: é estornado** (com motivo), e a parcela
  reabre. Venda com recebimento não muda nem cancela (estorne antes).
- **Cheque no recebimento:** o cheque é cadastrado na mesma transação
  (`check.CreateReceived`), ou um já cadastrado paga mais de uma parcela (até
  o valor dele). **Cheque devolvido ou resgatado pelo cliente estorna sozinho
  os recebimentos feitos com ele** e as parcelas reabrem; cancelar um cheque
  usado num recebimento é recusado.
- **Caixa do turno** (`cash_sessions`, `cash_movements`): cada pessoa tem no
  máximo um aberto (índice único parcial). Abre com o troco; dinheiro recebido
  entra no caixa aberto de quem recebeu (sem caixa aberto, não recebe em
  dinheiro); sangria (não mais que o que há na gaveta) e suprimento; fecha com
  o valor contado → esperado = troco + dinheiro recebido + suprimentos −
  sangrias, e a diferença fica gravada. Os outros meios aparecem no resumo do
  turno, para conferência.
- **Balcões** (`cash_registers`, migration `00039`; resposta 4.10: são dois
  balcões de faturamento): o caixa abre num balcão, e cada balcão tem no
  máximo um caixa aberto (`cash_sessions_open_register_idx`). Vêm "Balcão 1" e
  "Balcão 2"; `receivables.edit` cria, renomeia e desativa
  (`/cash/registers`). Com balcão ativo, abrir o caixa sem escolher é recusado.
- **Limite de crédito** (`customers.credit_limit`, vazio = sem limite): o que o
  cliente deve (parcelas em aberto das vendas não canceladas) + a parte a prazo
  da venda (vence depois do dia, ou boleto, cheque, fiado) não pode passar do
  limite. Quem tem `credit.override` libera, e fica gravado em
  `sales.credit_override_by`.
- **Parcela vencida bloqueia a venda a prazo** (resposta 4.9): cliente com
  parcela vencida só compra à vista; `credit.override` libera (e fica gravado).
  Pedido do site desse cliente vem marcado `cashOnly` (resposta 5.7): o cliente
  vê o aviso ao fechar o pedido, e a venda que confirma o pedido começa à vista.
- **Multa e juros** (migration `00038`; resposta 4.7: multa de 2% e juros de
  R$ 2,21 ao dia): a regra fica na empresa (`/late-charge-rules`, muda quem tem
  `receivables.edit`). A lista sugere multa e juros nas parcelas de boleto
  vencidas (`lateFee`, `interest`, se pagar hoje); o recebimento grava os dois
  à parte (`receipts.late_fee`, `receipts.interest`): a parcela conta só o
  principal, e o caixa, o cartão (taxa) e o cheque contam o total. Só depois
  do vencimento; o caixa pode mudar ou dispensar.
- **Permissões:** `receivables.view` / `receivables.edit` (financeiro,
  gerente): ver e receber/estornar qualquer parcela, em qualquer data;
  `cash.operate` (vendedor, financeiro, gerente): o próprio caixa, recebendo
  só no dia e só nele, estornando só o que recebeu no caixa ainda aberto;
  `credit.override` (gerente): vender acima do limite e mudar o limite (o
  financeiro também muda o limite).
- **Ainda não:** desconto no recebimento e o boleto pela API do Itaú (emissão
  e baixa automática): esperam a carteira, o convênio e o acesso (4.4).

## Controle de pallets

`internal/pallet` (migration `00040`; resposta 1.12 do box: hoje é uma planilha
do líder da logística). Cada movimentação é uma linha em `pallet_movements`:

- cliente: `lent` (saiu com o cliente, pode apontar a venda) e `returned` (voltou);
- fornecedor: `received` (veio do fornecedor) e `given_back` (devolvemos).

O saldo é a soma das não canceladas: quantos pallets nossos estão com cada
cliente e quantos devemos a cada fornecedor (`GET /pallets/balances`).
Lançamento errado é cancelado com o motivo, nunca apagado. Ver: `stock.view`
(as movimentações de uma venda, também `sales.view`); lançar e cancelar:
`stock.edit`. Na tela: Comercial → Pallets, e "Lançar pallets" na venda.

## Preços (vendas, etapa 2)

`internal/price` (migration `00023`): o preço do dia e as tabelas de preço.

- **Preço do dia** (`daily_prices`): um preço por produto, por forma de vender
  (unidade de estoque, quilo, cada embalagem) e por dia. Quando o dia não tem
  preço, vale o do **último dia que teve** (`ListEffectiveDailyPrices`). A tela
  mostra o preço anterior e a variação, e "repetir o último preço" preenche o
  que está vazio. Publicar = `PUT /prices/daily` só com o que mudou; preço
  vazio apaga o daquele dia. Cada mudança entra no histórico do produto.
- **Tabela de preço** (`price_tables`, `price_table_items`): para clientes
  especiais. Um **ajuste em %** sobre o preço do dia (-5 = 5% abaixo) e/ou
  **preços próprios** de alguns produtos, que valem no lugar do preço do dia
  (sem o ajuste). O cliente escolhe a tabela no cadastro
  (`customers.price_table_id`). Tabela inativa = os clientes dela voltam ao
  preço do dia.
- **Preço sugerido** (`GET /prices/quote?productId&customerId`): preço próprio
  da tabela; senão o preço do dia com o ajuste da tabela; senão o preço do dia.
  A tela da venda preenche o preço sozinha enquanto a pessoa não digita outro.
- **Na venda**, a API calcula o mesmo preço (não confia na tela) e guarda em
  `sale_items.list_price`. **Vender abaixo dele conta como desconto** para o
  limite do papel: `(soma pela tabela − total) ÷ soma pela tabela`. Preço acima
  da tabela num item não compensa o desconto de outro.
- **Permissões:** ver os preços, quem tem `sales.view`; publicar e mudar
  tabelas, `prices.edit` (gerente). A lista de tabelas é de todos (o cadastro
  de cliente escolhe uma).
- **Em aberto (pergunta ao cliente):** quem publica o preço e a que horas; se a
  tabela especial é sempre "% sobre o dia" ou preço combinado. As duas formas
  já funcionam.

## Boxes (unidades)

`internal/unit` (migration `00045`). A empresa opera em mais de um box da
CEASA, cada um no seu pavilhão. **Um servidor só**, no box principal; o outro
box acessa pela internet (como já era com o sistema antigo).

- **Cada box tem os seus locais de estoque, balcões e vendas.** O lote está
  num local e o local é de um box: o saldo do box é a soma dos lotes dos
  locais dele (`stock_locations.unit_id`; o lote não guarda o box).
- **A venda é de um box** (`sales.unit_id`) e **só baixa lotes do box dela**
  (`LockProductLots` filtra pelo box; o lote lido na etiqueta de outro box é
  recusado). A reserva (disponível = saldo − pedidos confirmados) também é por
  box. O gestor vê cada box ou todos somados (`unitId` vazio nas consultas).
- **Mudar o lote de local** só dentro do box; de um box para outro é
  transferência (próxima parte). Local com estoque não muda de box.
- **Box de trabalho** do usuário (`users.unit_id`, vai na sessão e no
  `/auth/me`): o padrão das telas dele. `unit.Resolve`: o box pedido, senão o
  de trabalho, senão o principal.
- **Box novo** nasce com o local "Box" (o padrão dele). Um local padrão por
  box; nomes de local e de balcão se repetem entre boxes. Sempre há um box
  principal; desativar só box vazio (sem lote com saldo, venda em andamento
  ou caixa aberto).
- **Telas:** o cartão da empresa no topo do menu mostra o box atual e, com
  mais de um, troca de box (a escolha fica no navegador). Estoque, entrada,
  venda, lista de vendas e caixa abrem no box atual; com um box só, a escolha
  some e tudo funciona como antes.
- **Transferência entre boxes** (`internal/stock/transfer.go`, migration
  `00046`, rotas `/stock/transfers`): cada linha é um lote lido na etiqueta
  ou um produto (sai dos lotes que vencem primeiro no box de origem).
  - **Enviar:** o saldo sai na hora dos lotes de origem (movimentação
    `transfer_out`) e a transferência fica `in_transit`: não está disponível
    em nenhum box enquanto viaja.
  - **Receber** (conferência no destino): cada item vira um **lote novo** no
    box de destino com o que chegou (`transfer_in`), no local escolhido (ou
    no padrão). O lote novo copia a entrada de mercadoria, o dia de entrada,
    a validade e o custo do de origem (`transferred_from_lot_id`): **a cor do
    dia e a idade da fruta não mudam**. O que faltou fica no item
    (`received_quantity` menor que `quantity`).
  - **Cancelar** (só em trânsito): o saldo volta aos lotes de origem
    (`transfer_return`).
  - Box com transferência em trânsito não desativa. O lote Select que muda de
    box continua Select (a classificação só se desfaz no box onde foi feita).
  - **Telas:** Transferências (no menu com mais de um box, com o selo do que
    está chegando no box atual), nova transferência pelo produto ou pela
    etiqueta, botão "Mandar para outro box" no lote, conferência item a item
    e impressão das etiquetas dos lotes novos.
- **Ainda não:** nota fiscal da transferência (se as inscrições estaduais dos
  boxes forem diferentes), pallets por box e o que faltou na conferência
  entrar nos relatórios de perdas.


`internal/stocklocation`: o box, as câmaras frias, um depósito (migration `00020`).

- **Tipos:** `box`, `cold_room`, `warehouse`, `other`. Só a câmara fria tem
  faixa de temperatura (`minTemp`, `maxTemp`); nos outros é ignorada.
- **Temperatura:** tipo `temperature.Celsius` (décimos de grau, ponto fixo,
  como dinheiro e quantidade), domain `temperature_c` (NUMERIC(4,1), de -50 a
  60 °C). Na API: texto `"-1.5"`. O monitoramento das câmaras vai usar o mesmo tipo.
- **Local padrão:** para onde a mercadoria vai quando ninguém escolhe. Sempre
  existe um (a instalação cria o "Box"): ele só deixa de ser quando outro é
  marcado, e não pode ser inativado. Uma trava no banco
  (`pg_advisory_xact_lock`) impede dois padrões quando duas pessoas marcam ao
  mesmo tempo.
- **Permissões:** ver, todos; cadastrar e alterar, `stock_locations.edit`
  (gerente por padrão).

## Maquininhas e taxas de cartão (`internal/cardfee`)

Parte A: o cadastro. Cada maquininha (`card_acquirers`: nome, conta da
empresa onde cai, "antecipa o parcelado") tem as taxas (`card_fee_rates`) por
modalidade: débito, Pix na maquininha e crédito de 1x a 12x, cada uma com o
percentual e o prazo (D+N, dias corridos).

- `Simulate` (puro, com teste): taxa = valor × % (arredondada no centavo),
  líquido = valor − taxa. À vista ou parcelado antecipado: cai tudo em D+N;
  parcelado sem antecipação: o líquido dividido nas parcelas (centavos nas
  primeiras), a 1ª em D+N e cada uma 30 dias depois.
- Rotas: `GET /card-acquirers` (e `/{id}/simulate?amount=&modality=&installments=`)
  para quem cadastra, recebe (caixa, contas a receber) ou vende;
  `POST`/`PUT` com `card_fees.edit` (gerente e financeiro). O `PUT` manda a
  lista inteira de taxas: as que saíram são apagadas, as outras atualizadas
  no lugar (o histórico só mostra o que mudou).
- **Parte B: o recebimento.** `POST /receivables/{id}/receipts` aceita
  `card` (maquininha, modalidade, parcelas, NSU). Forma `card`: débito ou
  crédito, **obrigatória quando há maquininha ativa** (sem nenhuma, recebe como
  antes). Forma `pix` com `card`: Pix pela maquininha (modalidade `pix`); Pix
  sem `card` é o direto na conta. O recebimento grava a taxa **da hora**
  (`card_fee_percent`, `card_fee`, `card_net`: mudar a taxa depois não muda o
  passado) e os repasses previstos em `card_settlements`.
- **Cartões a receber** (`GET /card-settlements?from=&to=&acquirerId=`): os
  repasses previstos no período, por dia, só de recebimentos não estornados
  (estornar tira da previsão).
- **Conciliação**: `POST /card-settlements/settle` (itens, dia que caiu e,
  por item, o valor que caiu; vazio = o previsto) e `/unsettle` (desfaz), com
  `receivables.edit`. Cada repasse guarda `settled_on`, `settled_amount`, quem
  e quando. Situação: `pending`, `overdue` (passou a data e não caiu),
  `settled` ou `divergent` (caiu valor diferente). A lista aceita
  `status=pending|overdue|settled|all` (`overdue` traz todos os atrasados, de
  qualquer data) e devolve os totais do topo (atrasados, a receber, recebidos
  e diferenças no período). Marcar de novo um já marcado não muda nada.

## Condições de pagamento

`internal/paymentterm`: "à vista", "30 dias", "7/14/21"... (migration `00019`).

- **Uma condição é a lista de dias** até o vencimento de cada parcela, contados
  da data de emissão: `{0}` à vista, `{30}`, `{7,14,21}`, `{0,30}` (entrada +
  30). De 1 a 24 parcelas, de 0 a 730 dias, em ordem crescente.
- **Parcelas** (`paymentterm.Schedule`): partes iguais que somam EXATAMENTE o
  total; os centavos que sobram vão para as primeiras (R$ 100,00 em 3 = 33,34 +
  33,33 + 33,33). Vencimento = emissão + dias (fim de semana não muda: o banco
  recebe o boleto no dia útil seguinte). `GET /payment-terms/schedule?days=7&days=14&amount=100.00&date=2026-11-29`
  (um `days` por parcela; com vírgula dá erro, em vez de pegar só o primeiro).
- **Nome** automático quando vazio ("À vista", "30 dias", "7/14/21", "Entrada + 30").
  Nome e prazos não se repetem entre as ativas.
- **Padrão do fornecedor e do cliente** (`defaultPaymentTermId`): cada compra ou
  venda pode usar outra. O antigo `payment_term_days` do fornecedor virou a
  condição equivalente. Inativar não tira de quem já usa; só não deixa escolher.
- **Permissões:** ver e calcular, todos; cadastrar e alterar, `payment_terms.edit`
  (gerente e financeiro por padrão).

## Contas bancárias

`internal/bankaccount`: as contas da empresa e das pessoas (fornecedor,
cliente), na tabela `bank_accounts` (migration `00018`).

- **Dono:** `party_id` (pessoa) ou `company_id` (a empresa), nunca os dois.
  Várias contas por dono, uma principal (se nenhuma vier marcada, a primeira).
- **Banco:** o ISPB da lista do Banco Central (`internal/bank`). Conta nova só
  com banco que está na lista; banco que saiu dela continua valendo na conta
  que já era dele.
- **Empresa:** só nela os campos de boleto (`issuesBoleto`, carteira, convênio).
  `GET /company` devolve as contas só para quem tem `company.edit`.
- **Gravação:** vai junto com o dono, na mesma transação, pela diferença e
  pelo `id` de cada conta (a que não vier é removida, a igual não é regravada).
  Fornecedor e cliente: campo `bankAccounts` do cadastro. Empresa:
  `bankAccounts` no `PUT /company` (ausente = não mexe).
- **Conversão:** as contas digitadas antes (banco em texto livre) vieram para
  a tabela nova. Banco reconhecido pelo número ("001 - ...") ou pelo nome igual
  ao da lista já fica ligado; senão fica em `legacy_bank` e a tela pede para
  escolher. Agência ou conta grande demais não é cortada: vai para o apelido
  com "Conferir".
- **Histórico e tempo real:** gatilhos por dono (pessoa ou empresa); o histórico
  mostra o banco pelo nome ("341 · ITAÚ UNIBANCO S.A.").

## Bancos (instituições financeiras)

`internal/bank`: a lista de bancos, cooperativas e instituições de pagamento
que as contas bancárias e os cheques usam.

- **Fonte:** Lista de Participantes do STR, do Banco Central
  (`ParticipantesSTR.csv`, atualizada todo dia). A chave é o **ISPB** (8
  dígitos, nunca muda); o **código** (001, 341...) pode faltar ("n/a", e "0"
  nas câmaras da B3, viram vazio).
- **Sem internet também funciona:** a migration `00017` traz a lista de
  29/11/2026. O `bank.Syncer` confere a cada 6 h e baixa a lista nova quando a
  última tem mais de 7 dias; o botão "Atualizar agora" da tela (`company.edit`)
  força. `BANK_LIST_URL=off` desliga.
- **Atualizar nunca estraga:** tudo numa transação; arquivo estranho (página de
  erro, lista cortada com menos de 100 instituições) é recusado e só anota o
  erro. Quem sai da lista não é apagado (`listed = false`): contas e cheques
  antigos continuam apontando para ela. Código que passou para outra
  instituição sai da antiga. Linha que não mudou não é regravada.
- **Leitura do CSV:** UTF-8 (com ou sem BOM) ou Latin-1; colunas achadas pelo
  nome, em qualquer ordem. Teste com o arquivo real em `internal/bank/testdata`.
- **Rotas:** `GET /financial-institutions?search=341` (código, ISPB ou nome sem
  acento; o código exato vem primeiro), `GET /financial-institutions/{ispb}`,
  `GET|POST /financial-institutions-sync`.

## Certificado digital (A1)

`internal/certificate`: a tela envia o `.pfx` e a senha
(`POST /company/certificate`, multipart, permissão `certificate.manage`).

- **Conferência** (`certificate.Parse`): senha, chave privada (e se é a do
  certificado), validade e CNPJ. O CNPJ sai do campo próprio da ICP-Brasil
  (OID 2.16.76.1.3.3) ou do fim do nome ("RAZÃO:CNPJ"). A raiz do CNPJ (8
  primeiros dígitos) tem que ser a da empresa: a matriz assina pelas filiais.
- **Onde fica:** tabela `digital_certificates` (migration `00016`), com o
  arquivo e a senha **criptografados** (`internal/secrets`, AES-256-GCM, chave
  em `SECRETS_KEY`). Só um ativo por vez; ao trocar, o antigo vira histórico e
  perde o arquivo e a senha. O histórico de alterações registra o envio, nunca
  o arquivo nem a senha.
- **Para assinar** (notas fiscais, SEFAZ): `certificate.Load(ctx, tx, box, now)`
  devolve o certificado, a cadeia e a chave (`crypto.Signer`). Recusa se a
  chave do servidor não for a que criptografou (`ErrOtherKey`) ou se venceu.
- **Sem `SECRETS_KEY`** o sistema sobe, mas a tela avisa e não aceita o envio.
  Desenvolvimento: `export SECRETS_KEY=$(openssl rand -base64 36)`.
- **Certificado de teste:** `go run ./cmd/dev-certificate -days 12 -o teste.pfx`
  gera um `.pfx` no formato da ICP-Brasil (senha `senha-teste`). Não entra no
  pacote do servidor.
- **Vencimento:** a tela mostra os dias que faltam (aviso com menos de 30) e o
  `ceasa-status` manda e-mail (deploy/MANUAL.md, item 9).

## Frota (rastreamento)

```text
caminhão (FMC130) -> Traccar na nuvem -> fleet.Syncer (a cada 15 s) -> vehicle_positions -> tempo real -> mapa
```

- **Por que o Traccar fica na nuvem**: o rastreador precisa de um endereço
  fixo no ar 24 h; o box não tem. Como subir: `deploy/traccar/LEIAME.md`.
- **Configuração**: `TRACCAR_URL`, `TRACCAR_TOKEN` (sem eles, frota só como
  cadastro), `FLEET_SYNC_SECONDS` (15), `FLEET_RETENTION_DAYS` (180).
- **O sincronizador (`internal/fleet/sync.go`)**:
  - cadastra no Traccar o aparelho de cada veículo com IMEI (nome = placa);
  - só pede posições de quem tem novidade (`lastUpdate` do aparelho);
  - busca **a partir da última posição gravada**: posições guardadas sem sinal
    chegam depois, com o horário antigo; com a internet do box fora, o
    Traccar acumula e a primeira rodada boa traz tudo;
  - continua conferindo por 30 s depois de cada novidade, porque o Traccar
    marca o aparelho como atualizado um instante antes de gravar a posição;
  - posição repetida não duplica (`UNIQUE (vehicle_id, traccar_position_id)`).
- **Testes**: `internal/server/fleet_test.go` usa um Traccar falso (posições
  atrasadas, internet caindo, token errado). O teste de ponta a ponta usou um
  Traccar 6.17 de verdade com o rastreador simulado pelo protocolo OsmAnd.

## Histórico de alterações

"Quem mudou o preço, quando, de quanto para quanto", em todo cadastro.

- **Gatilho `audit_row`** (migration `00013`) em cada tabela de cadastro grava
  em `audit_log`, na mesma transação, só os campos que mudaram:
  `{"phone": ["21999990000", "21988887777"]}`. Salvar sem mudar nada não grava.
  Senha, `version`, `updated_at` e a última posição dos veículos ficam de fora.
- **Quem fez**: o middleware de sessão põe o usuário no `context`
  (`postgres.WithActor`) e toda transação de escrita faz
  `set_config('app.actor_id', ...)`. Sem usuário (sincronização da frota, seed,
  script) aparece como "Sistema".
- **Um "salvar" = um evento**: tudo o que a transação gravou (pessoa +
  fornecedor + contatos) tem o mesmo `tx_id` e a API junta.
- **Contatos e permissões são salvos pela diferença** (`party.SaveContacts`,
  `role.savePermissions`): o histórico mostra "trocou o telefone do Seu
  Jorge", e não "apagou e criou todos".
- **Rotas**: `GET /audit/{tipo}/{id}` (quem vê o cadastro vê o histórico) e
  `GET /audit` (geral, `audit.view`). Ids de outros cadastros (produto,
  papel, município) vêm com o nome em `refs`.
- **Regra**: `TestEveryTableIsAudited` reprova tabela nova sem o gatilho;
  exceções listadas no teste com o motivo.

## Consulta de CNPJ (Receita)

`GET /cnpj/{cnpj}` (`internal/cnpj`) devolve razão social, nome fantasia,
situação, endereço com o município do IBGE, telefone e e-mail públicos.

- **Quem consulta é a API do box**, não o navegador: o resultado fica 24 h em
  memória (os serviços gratuitos limitam consultas) e, sem internet, a tela
  recebe 503 e pede o preenchimento à mão.
- **Dois serviços, um de reserva do outro**: BrasilAPI e CNPJá (aberta). 404
  = CNPJ não existe; erro de rede, limite (429) ou 5xx = tenta o próximo.
  Endereços trocáveis por `CNPJ_BRASILAPI_URL` e `CNPJ_CNPJA_URL`.
- **Município**: pelo código do IBGE quando vem; senão pelo nome + UF, sem acento.
- **A tela nunca preenche sozinha**: mostra o que achou (com aviso se o CNPJ
  estiver BAIXADO/INAPTO) e a pessoa clica em "Preencher". Telefone e e-mail
  já digitados não são trocados.
- **Testes** (`internal/server/cnpj_test.go`) usam servidores falsos no formato
  documentado de cada serviço; os serviços de verdade não estavam acessíveis
  do ambiente de desenvolvimento.

## Proposta de preços (`internal/proposal`)

A resposta do comercial a um pedido da caixa, inclusive de quem ainda não é
cliente (e não vê preço nenhum no site). Ver: `sales.view`; fazer: `sales.edit`.

- `GET /inbox/{id}/proposal-draft`: ponto de partida — a última proposta (para
  revisar) ou o mix pedido no formulário do site (`inbox_orders.requested`,
  gravado por `inbox.SaveSiteLead`), com o preço de hoje sugerido (preço do
  dia ou a tabela do cliente, `price.ProductQuotes`). Validade padrão: amanhã.
- `POST /inbox/{id}/proposals`: grava uma versão nova (a aberta vira
  `superseded`), com os mesmos rótulos e cálculos da venda; com `email`, manda
  na hora (template `proposal`); sem, só registra e o texto (`text`) vai para
  o WhatsApp. Quem responde fica com o pedido.
- `POST /proposals/{id}/accept` e `/lose` (`reason`: price, delivery,
  no_answer, bought_elsewhere, no_stock, other): só a versão aberta. Perdida
  descarta o pedido com o motivo.
- Lançar a venda do pedido marca a proposta ainda "enviada" como aceita; a
  tela da venda nasce com os itens e preços da proposta aceita.
- Cada passo entra na linha do tempo do pedido (`proposal_sent`,
  `proposal_accepted`, `proposal_lost`); o painel do gestor mostra enviadas,
  aceitas, perdidas (com os motivos) e vencidas sem resposta.

## Pedidos de acesso do site (`internal/signup`)

O pedido de cadastro feito no site (`/area/cadastro`) chega pelo inbox do
`portalsync` e vira uma linha em `portal_signups` (o mesmo `site_id` não
entra duas vezes), já com o que o cadastro tem do CPF/CNPJ: cliente, só
fornecedor ou novo. Nada é liberado sozinho. Rotas (ver: `customers.view`;
decidir: `portal_signups.approve`, "Acesso à área do cliente → Liberar
acessos" em Papéis e permissões; começa com o gerente, e o administrador pode
tudo). A mesma permissão vale para dar, alterar e desativar acesso direto no
cadastro do cliente (`/customers/{id}/portal-accounts`, `/portal-accounts/*`):

- `GET /portal-signups?status=` (pendentes primeiro, com o total pendente) e
  `GET /portal-signups/{id}`: mostram se o e-mail confere com o do cadastro
  do cliente (ou de um contato), se já existe acesso com o e-mail e quantos
  outros pedidos o mesmo CPF/CNPJ tem.
- `POST /portal-signups/{id}/approve`: cliente conhecido → só o acesso;
  só fornecedor → a mesma pessoa vira cliente; novo → cria o cliente com os
  dados do pedido (`customerType` à escolha). Em todos, cria o acesso e manda
  o convite com o link do site.
- `POST /portal-signups/{id}/reject` (`reason`, `notify`): o motivo fica só no
  sistema; a pessoa recebe um aviso genérico (`portal_signup_rejected`).

## Painel do gestor (`internal/dashboard`)

`GET /dashboard?month=YYYY-MM&unitId=N` (permissão `dashboard.view`, do
gerente) alimenta a Visão geral. Tudo é calculado na hora
(`internal/db/queries/dashboard.sql`), no dia do Rio:

- **Período:** o mês até hoje, comparado com os mesmos dias do mês anterior;
  mês passado inteiro contra o anterior inteiro (`dashboard.PeriodOf`).
- **Pedidos:** a caixa de pedidos (abertos, sem ninguém atendendo, chegados,
  viraram venda, descartados).
- **Vendas:** sem as canceladas; total, quantidade, ticket médio, clientes e
  os 5 que mais compraram.
- **Compras:** entradas de fornecedor (`lots` com `entry_id`, sem lote que
  veio de outro box nem caixa Select), quantidade × custo.
- **Perdas:** movimentos `loss` dos lotes, ao custo, por motivo.
- **Estoque:** lotes com saldo por idade (até 2 dias, 3 a 5, mais de 5), em
  avaliação, "sai antes" e vencendo em 2 dias.
- **Por fruta:** vendas, compras e perdas do período e o estoque de agora.
  Os kg usam o peso médio do produto (`nominal_weight_kg`; vendido por kg =
  1); produto sem peso médio conta 0 kg e aparece marcado.
- **Pede ação:** pedidos novos na caixa, pedidos da área do cliente, pedidos
  com falta, lotes em avaliação ou vencendo, compras atrasadas e
  transferências chegando.

`unitId` filtra vendas, compras, perdas, estoque e transferências pelo box;
a caixa de pedidos é da empresa toda.
