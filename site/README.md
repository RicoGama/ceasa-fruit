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

## Configuração

| Variável                 | Para quê                                                      |
| ------------------------ | ------------------------------------------------------------- |
| `NUXT_SITE_TOKEN`        | Segredo combinado com o box (o mesmo `SITE_TOKEN` do box). Sem ele o site recusa todo envio. |
| `NUXT_PUBLIC_PORTAL_URL` | Endereço da área do cliente (link "Área do cliente"). Padrão `https://cliente.irmaosfaisao.com.br`. |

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
