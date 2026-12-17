# Site institucional (VPS)

O site público da Irmãos Faisão: página inicial, a empresa (`/empresa`),
para supermercados (`/supermercados`), conteúdos (`/conteudos` e um guia por página em `/conteudos/<guia>`; texto
em `app/utils/guides.ts`),
catálogo (`/produtos`), a linha premium (`/faisao-select`, com os itens marcados com a opção Select) e
"Minha cotação" (`/cotacao`). É um app Nuxt **separado do sistema**: roda numa
VPS na internet, enquanto o sistema (API + painel) fica no servidor dentro do
box.

## Como o catálogo chega aqui

O site **não acessa o box**. É o box que envia:

```
box (api/internal/site)  ── PUT https://SITE/api/catalog ──►  VPS (este app)
   Authorization: Bearer SITE_TOKEN                            grava em .data/site/catalog.json
```

- O box envia **na hora** (em geral em menos de 1 segundo) quando muda algo
  que aparece no site: item do catálogo, produto (nome, inativar), preço do
  dia (ordem por preço) ou o estoque Select (`selectStatus`: "Faisão Select
  disponível hoje" ou "esgotado no momento"). Se o site estiver fora, tenta
  de novo em segundos.
  Para garantir, confere a cada minuto e reenvia tudo a cada 30 minutos.
- `GET /api/catalog` não fica guardado no navegador (`no-cache`, com ETag:
  sem mudança, a resposta é um 304 sem corpo). Com `/produtos` ou a página da
  Select abertas, a lista confere de novo ao voltar para a aba e a cada 30 s
  com a aba visível.
- Se o box ficar sem internet, o site continua mostrando a última versão
  recebida.
- O site guarda o catálogo no disco (`.data/site`, armazenamento do Nitro).
  Fazer backup dessa pasta não é necessário: o box reenvia sozinho.
- Rotas do servidor: `PUT /api/catalog` (só com o segredo) e
  `GET /api/catalog` (público).

A cotação do visitante (itens com quantidade e formato, e os dados do
formulário) fica no navegador (`localStorage`); `/cotacao` gera um resumo para
revisar e baixar (.txt). O
envio da solicitação para o comercial é a próxima etapa (o box vai buscar as
solicitações na VPS, sem abrir porta no box).

## Formulário "Minha cotação" (`/cotacao`)

Quem não tem login monta o mix no catálogo e envia o formulário. O envio
(`POST /api/quote`) guarda a solicitação em `.data/site/leads/` e devolve o
número de protocolo. O box busca junto com o inbox da área do cliente
(`GET /api/sync/inbox`, campo `leads`) e cada solicitação vira um pedido na
**Caixa de pedidos** do sistema, com origem "Site" e o texto do mix; depois
do ack, a solicitação é apagada daqui. Contra robôs: um campo escondido e no
máximo 5 envios por hora por IP.

## Pedido de cadastro (`/area/cadastro`)

Quem ainda não tem acesso pede aqui (CPF/CNPJ com dígito conferido, razão
social, nome, e-mail, telefone). `POST /api/area/signup` guarda em
`.data/site/signups/` e responde sempre igual: o site **não diz** se o
CPF/CNPJ ou o e-mail já existem (isso entregaria quem é cliente). O box busca
junto com o inbox (campo `signups`) e o pedido vai para a **moderação** no
sistema (Cadastros → Pedidos de acesso): nada é liberado sozinho, porque pode
ser um concorrente querendo ver os preços. Aprovado, chega o convite por
e-mail. Contra robôs: campo escondido e 3 pedidos válidos por hora por IP.

## Área do cliente (`/area`)

A área do cliente mora aqui, com login próprio, e não depende do box estar
no ar. O box é sempre quem abre a conexão (nenhuma porta aberta no box):

| O quê | Direção | Rota no site |
| --- | --- | --- |
| Contas de acesso (nome, e-mail, cliente, ativa, links de senha como hash sha256) | box → site | `PUT /api/sync/accounts` |
| Dados de cada cliente: cadastro, lojas, **preços do dia já com a tabela dele**, pedidos dos últimos 90 dias, total em aberto | box → site | `PUT /api/sync/customers/{id}`, `DELETE` ao desativar |
| Cotações enviadas, cancelamentos e pedidos de "esqueci a senha" | box busca | `GET /api/sync/inbox`, `POST /api/sync/inbox/ack` |
| Situação da cotação (virou o pedido nº X, ou recusada com o motivo) | box → site | `PUT /api/sync/quotes/{id}` |

Todas exigem `Authorization: Bearer NUXT_SITE_TOKEN`. O box confere a cada
20 s (e na hora, quando algo muda) e reenvia tudo a cada 30 min.

- **Senha só aqui.** O box cria o link do convite/troca de senha e manda o
  e-mail com `SITE_URL/area/criar-senha?token=…`; o site recebe só o hash do
  token, aceita uma vez e guarda a senha com scrypt. Sessão em cookie httpOnly
  (`faisao_area`, 30 dias). Login limitado a 8 erros em 15 min por e-mail e IP.
- **Preço só dentro da área.** O catálogo público (`/api/catalog`) não leva
  preço; o preço de cada cliente fica em `.data/site/area/customers/{id}`.
- **Box fora do ar:** o cliente vê os dados da última atualização (aviso
  "atualizado às …" depois de 30 min) e as cotações ficam guardadas aqui até
  o box buscar.
- **Onde fica:** `.data/site/area/` (contas, clientes, cotações, senhas,
  sessões). Faça backup dessa pasta junto com a VPS.
- Páginas: `/area/entrar`, `/area/criar-senha`, `/area/esqueci-senha`,
  `/area` (catálogo + Minha cotação), `/area/cotacao`, `/area/cotacoes`,
  `/area/pedidos`, `/area/dados`. Só no navegador (`ssr: false`), fora dos
  buscadores.

## Configuração

| Variável                 | Para quê                                                      |
| ------------------------ | ------------------------------------------------------------- |
| `NUXT_SITE_TOKEN`        | Segredo combinado com o box (o mesmo `SITE_TOKEN` do box). Sem ele o site recusa todo envio. |

No box, em `/etc/ceasa-fruit/ceasa.env`:

```
SITE_URL=https://irmaosfaisao.com.br
SITE_TOKEN=<o mesmo segredo>
```

Para gerar um segredo: `openssl rand -base64 36`.

## Rodando em desenvolvimento

```bash
npm install
NUXT_SITE_TOKEN=dev-site-token npm run dev   # http://localhost:3100
```

E a API do box com `SITE_URL=http://localhost:3100 SITE_TOKEN=dev-site-token`.
Ou, sem a API, mandando um catálogo na mão:

```bash
curl -X PUT localhost:3100/api/catalog -H 'Authorization: Bearer dev-site-token' \
  -H 'Content-Type: application/json' \
  -d '{"hash":"x","generatedAt":"2026-01-01T00:00:00Z","items":[{"id":1,"name":"Maçã","category":"fruit","description":null,"selectOption":true,"line":null}]}'
```

## Produção

`npm run build` gera `.output/`; rode com `node .output/server/index.mjs`
(porta em `PORT`, padrão 3000) atrás de um proxy com HTTPS (Caddy ou Nginx).
A página inicial sai pronta no build; `/produtos` é montada no servidor a
cada visita, com o catálogo mais recente.

As imagens em `public/site/` são provisórias, recortadas do layout (ver
`public/site/LEIAME.md`).
