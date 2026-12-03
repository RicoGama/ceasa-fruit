# CEASA Fruit

Sistema de controle de vendas de LFV (Legumes, Frutas e Verduras) e ovos
para atacadistas da CEASA-RJ. Primeiro cliente: **Irmãos Faisão Frutícola**.

Roda num **servidor local dentro do box** (a internet da CEASA não é
confiável): um servidor e um banco por cliente, sem multi-tenant.

## Escopo

0. Login, papéis configuráveis com permissões (o admin cria papéis e marca o que cada um acessa), usuários com convite por e-mail, dados da empresa ✅ (API + telas)
1. Controle de vendas de LFV
2. Cadastro de fornecedores ✅ (API + tela)
2b. Cadastro de produtos com embalagens ✅ (API + tela; gerente e admin editam)
2d. Produtos de cada fornecedor (safra, nome na nota dele, modalidade, preferencial), "quem fornece" no produto e filtro por produto na lista ✅
2e. Registro de acessos (só admin): quem entrou, quando, de qual aparelho, se está online e como saiu, inclusive tentativas que falharam ✅
2f. Histórico de alterações em todos os cadastros: quem mudou o quê, quando, de quanto para quanto (botão "Histórico" em cada cadastro e página geral para o administrador) ✅
2c. Tempo real em todas as telas: cadastros e alterações aparecem na hora para todo mundo ✅
2m. Cheques recebidos e emitidos: carteira, depósito, devolução por alínea, reapresentação, repasse a fornecedor, totais por situação ✅
2l. Locais de estoque (box, câmaras frias com faixa de temperatura, depósitos) e local padrão ✅
2k. Condições de pagamento (à vista, 30 dias, 7/14/21...) com cálculo das parcelas, e condição padrão de cada fornecedor e cliente ✅
2j. Contas bancárias da empresa (com dados de boleto), dos fornecedores e dos clientes: várias por cadastro, banco escolhido da lista do Banco Central ✅
2i. Lista de bancos do Banco Central (código, nome, ISPB), atualizada sozinha toda semana, para contas bancárias e cheques ✅
2h. Certificado digital A1: envio pela tela, guardado criptografado no servidor, aviso de vencimento na tela e por e-mail ✅
2g. Salvar duas vezes por causa do Wi-Fi não duplica nada: se a resposta se perdeu e a pessoa tenta de novo, o sistema reconhece o mesmo pedido e não grava outra vez ✅
3. Cadastro de clientes ✅ · Consulta de CNPJ na Receita (preenche razão social, nome fantasia, endereço e avisa se o CNPJ não está ativo) ✅ · (API + tela; mesmo CNPJ de um fornecedor aproveita o cadastro. Crédito, prazo, tabela de preço e entrega esperam as respostas da reunião)
4. Controle de estoque com aviso de perda ✅ (estoque por lote: entrada de mercadoria em compra direta ou consignação, validade por produto, cor do dia, etiqueta com QR Code, alerta de lotes vencendo, perda com motivo, contagem, troca de local)
5. Venda — etapa 1 ✅ (pedido e venda de balcão, itens por unidade de estoque, a quilo ou por embalagem, desconto limitado pelo papel, parcelas pela condição de pagamento, confirmada → separada → entregue ou cancelada) · etapa 2 ✅ (preço do dia por produto e forma de vender, tabelas de preço dos clientes com ajuste em % e preços próprios, preço sugerido na venda, preço abaixo da tabela conta no limite de desconto) · etapa 3 ✅ (contas a receber com recebimento parcial e estorno, caixa do turno com sangria, suprimento e fechamento, cheque cadastrado no recebimento e devolvido reabrindo a parcela, limite de crédito do cliente) · etapa 4 ✅ (baixa no estoque na separação ou na entrega, do lote que vence primeiro ou do lote lido na etiqueta; venda sem estoque sai com aviso; cancelar a venda separada devolve ao lote). etapa 5a ✅ (base da nota fiscal, emitida direto com a SEFAZ: configuração de emissão com ambiente, séries e CSC da NFC-e guardado criptografado; grupos fiscais com CFOP, CST e alíquotas por destino, validados pelo contador; a nota nasce da venda, NF-e ou NFC-e escolhida pela venda, com a lista do que falta no cadastro e o atalho para corrigir). etapa 5b ✅ (XML da NF-e e da NFC-e no leiaute 4.00 validado nos XSD oficiais, chave de acesso, assinatura com o certificado A1, QR Code da NFC-e, numeração que continua a do sistema antigo e XML de conferência para o contador). Área do cliente — parte 3 ✅ (pedido pelo site: carrinho com itens a confirmar e sem estoque, retirar ou entregar, "Pedidos do site" no sistema com selo em tempo real, confirmar lançando a venda já preenchida ou recusar com motivo, e-mail ao cliente) · Área do cliente — parte 2 ✅ (produtos com o preço do dia da tabela do cliente ou "preço a confirmar", disponível/esgotado, minhas compras com itens, parcelas e o que falta pagar) · Área do cliente — parte 1 ✅ (login próprio e separado do sistema interno, convite por e-mail com link para criar a senha, esqueci a senha, vários logins por cliente, "Meus dados" com contato e endereço, histórico e registro de acessos identificando o cliente). Próximas etapas: nota fiscal 5c–5d (transmissão à SEFAZ, DANFE), rotas e comissão, acerto da consignação, balança
6. Rota de venda
7. Frota ✅ (veículos, motoristas com validade da CNH, mapa ao vivo com os caminhões pelo rastreador Teltonika + Traccar na nuvem, trajeto do dia; rotas de entrega esperam a reunião)

## Stack

| Camada | Tecnologia |
|---|---|
| API | Go + [chi](https://github.com/go-chi/chi) (roteador) + [Huma](https://huma.rocks) (OpenAPI, validação) |
| Banco | PostgreSQL + [sqlc](https://sqlc.dev) (SQL → Go tipado) + [goose](https://github.com/pressly/goose) (migrations) |
| Front | [Nuxt 4](https://nuxt.com) + [Nuxt UI 4](https://ui.nuxt.com) (Tailwind CSS 4) + cliente tipado gerado do OpenAPI |

Convenção: **código em inglês** (identificadores, banco, rotas, JSON); **comentários e documentação em português**.

## Estrutura

```
ceasa-fruit/
├── api/                # API em Go (ver api/README.md)
├── web/                # front em Nuxt (ver web/README.md)
├── site/               # site institucional, roda numa VPS; recebe o catálogo do box (ver site/README.md)
├── deploy/             # instalação no servidor do box, backup e avisos (ver deploy/MANUAL.md)
├── docker/             # inicialização do Postgres no Docker
├── scripts/            # db-setup-local.sql (Postgres sem Docker)
├── Caddyfile           # vhosts locais: ceasa-fruit.test:6240 e api.ceasa-fruit.test:6240
└── docker-compose.yml  # PostgreSQL de desenvolvimento (+ banco ceasa_test)
```

## Rodando

Pré-requisitos: Go 1.26+ e PostgreSQL 14+ (instalado na máquina **ou** via Docker).

```bash
cd api
```

```bash
make tools   # instala sqlc e goose (uma vez)
```

### Banco: Postgres instalado na máquina

Cria o usuário `ceasa` (senha `ceasa`) e os bancos `ceasa` e `ceasa_test`. Pode rodar de novo sem problema.

```bash
make db-setup-local
```

A busca sem acento usa a extensão `unaccent`, que vem no pacote *contrib* do
Postgres. No Ubuntu/Debian ela já vem junto; no Fedora instale `postgresql-contrib`.

### Banco: via Docker (alternativa)

```bash
make db-up
```

### E-mail em desenvolvimento (Mailpit)

Todo e-mail do sistema sai por **SMTP**. Em desenvolvimento usamos o
[Mailpit](https://mailpit.axllent.org): um SMTP de mentira que captura os
e-mails e mostra numa página, sem enviar nada para a internet.
Instale o binário oficial (uma vez). Não use `go install`: essa versão vem sem a
interface web e a página fica em branco.

```bash
sudo bash < <(curl -sL https://raw.githubusercontent.com/axllent/mailpit/develop/install.sh)
```

Para rodar (em outro terminal, dentro de `api/`):

```bash
make mailpit
```

Os e-mails aparecem em http://localhost:8025. (Com Docker, o `make db-up` já sobe o Mailpit.)

### Subindo a API

```bash
make run     # aplica migrations e sobe a API em :8080
```

No primeiro acesso, crie a empresa e o admin (em outro terminal):

```bash
make seed    # mostra o e-mail e a senha gerada
```

Se o seu Postgres não estiver em `localhost:5432`, copie `.env.example` para `.env` e ajuste `DATABASE_URL`.

### Subindo o front (em outro terminal)

Pré-requisito: Node.js 22+.

```bash
cd web && npm install && npm run dev
```

Abra http://localhost:3000, crie uma conta e use o sistema.

### URL local com vhost (opcional): http://ceasa-fruit.test:6240

Em vez de `localhost:3000`, dá para usar `http://ceasa-fruit.test:6240` (front) e
`http://api.ceasa-fruit.test:6240/docs` (API). Um proxy, o [Caddy](https://caddyserver.com),
atende na porta 6240 e repassa para o Nuxt e para o Go (veja o `Caddyfile` na raiz).
A porta 6240 convive com um Nginx/Apache na porta 80 e não precisa de `sudo`.

**1. Apontar os nomes para a sua máquina** (uma vez):

```bash
echo "127.0.0.1 ceasa-fruit.test api.ceasa-fruit.test" | sudo tee -a /etc/hosts
```

**2. Instalar o Caddy** (uma vez). No Ubuntu/Debian:

```bash
sudo apt install caddy
```

O pacote do Ubuntu sobe um Caddy como serviço do sistema. Não precisamos dele
(usamos o do projeto), então pode desligar:

```bash
sudo systemctl disable --now caddy
```

**3. Rodar** (na raiz do projeto, com API e front já rodando em outros terminais):

```bash
caddy run
```

Abra http://ceasa-fruit.test:6240. O hot reload do Nuxt funciona pelo vhost também.

> Por que `.test` e não `.local`? O `.local` é reservado para descoberta de
> dispositivos na rede (mDNS) e pode demorar ou falhar para resolver. O `.test`
> é reservado para testes e nunca vai existir na internet.

### Endereços da API

- http://localhost:3000/admin/queues — painel das filas (River UI), só para o papel admin

- http://localhost:8080/docs — documentação interativa (dá para testar os endpoints)
- http://localhost:8080/health — health check
- http://localhost:8080/openapi.json — contrato OpenAPI (vai gerar o cliente do Nuxt)

## Servidor do box (produção)

Instalação num Ubuntu Server 26.04 com um comando, atualização com volta
automática, backup 4x por dia (disco do servidor, HD externo e nuvem) com
teste semanal de restauração, e avisos por e-mail. Tudo em
[deploy/MANUAL.md](deploy/MANUAL.md).

```bash
./deploy/build-release.sh
```

Gera `dist/ceasa-fruit-<versão>.tar.gz`, o pacote que vai para o servidor.
Os scripts de `deploy/` passam no `shellcheck` (`deploy/.shellcheckrc`).
