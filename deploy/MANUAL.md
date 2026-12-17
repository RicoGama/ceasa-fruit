# Servidor do CEASA Fruit — manual

Tudo o que é preciso para instalar, manter e recuperar o sistema no servidor
do box. Os comandos rodam no terminal do servidor (ou por SSH).

## Como o servidor funciona

```text
celulares e computadores do box
        │  https://<servidor>.local   (rede do box, não depende da internet)
        ▼
Caddy (HTTPS) ──► telas (Nuxt, Node) ──► API (Go) ──► PostgreSQL
                                                         │
                     ceasa-backup (4x por dia) ◄─────────┘
                        ├─► disco do servidor   (sempre)
                        ├─► HD externo USB      (se ligado)
                        └─► nuvem               (se configurada e com internet)
```

- Tudo sobe sozinho quando o servidor liga e reinicia sozinho se travar.
- A cada 5 minutos o servidor confere a própria saúde e manda e-mail se algo
  estiver errado (e outro quando se resolver).

## 1. Antes de instalar

1. **Ubuntu Server 26.04 LTS**, instalação mínima. Na tela de discos, com dois
   SSD/NVMe iguais, escolha **espelhamento (RAID 1)**: se um disco morrer, o
   outro segue com tudo.
2. **Nome do servidor**: por exemplo `ceasa-fruit`. O sistema fica em
   `https://ceasa-fruit.local`.
3. **IP fixo** no roteador (reserva de DHCP) ou no Ubuntu. Os aparelhos também
   podem usar o IP: `https://192.168.0.50`.
4. Na BIOS do servidor: **"ligar ao voltar a energia"** (*AC Power Recovery* /
   *Restore on AC Power Loss* = *On*).
5. No-break ligado no servidor pelo **cabo USB**.

## 2. Instalar

Copie o pacote da versão (`ceasa-fruit-<versão>.tar.gz`, gerado com
`deploy/build-release.sh`) para o servidor e rode:

```bash
tar xzf ceasa-fruit-*.tar.gz
```

```bash
sudo ./ceasa-fruit-*/deploy/install.sh --admin-email voce@empresa.com.br --alert-email ti@empresa.com.br --ups
```

- `--admin-email`: cria o primeiro administrador. A senha aparece na tela.
- `--alert-email`: quem recebe os avisos (backup, disco, falta de luz).
- `--ups`: configura o no-break (tire se ainda não houver).

No fim aparecem o endereço, o administrador e um aviso sobre a **senha dos
backups**. Anote essa senha num lugar seguro **fora do servidor** (cofre de
senhas, papel no cofre): sem ela nenhum backup pode ser restaurado.

```bash
sudo grep RESTIC_PASSWORD /etc/ceasa-fruit/ops.env
```

A instalação pode rodar de novo quantas vezes precisar: ela não apaga dados,
não troca senhas e mantém as configurações.

### Numa VPS (demonstração, antes do servidor do box)

O mesmo pacote instala numa VPS na internet. A diferença é a opção
`--public`, que:

- troca o certificado próprio pelo do **Let's Encrypt** nos endereços com
  nome (gratuito, aceito por qualquer navegador, renovado sozinho);
- liga o **firewall**: ficam abertas só a porta do SSH, a 80 e a 443. A API
  e o banco já escutam só dentro da máquina.

Antes: uma VPS com **Ubuntu Server 26.04 LTS ou 24.04 LTS** limpa (no 24.04, a
instalação traz o Node 24 da NodeSource, porque o do Ubuntu é antigo) (2 GB de memória
bastam para demonstração; 4 GB ficam folgados) e, se o provedor tiver
firewall próprio no painel, as portas **80 e 443 liberadas** lá também.

```bash
tar xzf ceasa-fruit-*.tar.gz
```

```bash
sudo ./ceasa-fruit-*/deploy/install.sh --public --admin-email voce@empresa.com.br
```

**Sem domínio**, o sistema fica em dois endereços:

| Endereço | HTTPS |
|---|---|
| `https://<IP>.sslip.io` (ex.: `https://203.0.113.10.sslip.io`) | certificado válido, sem aviso. O sslip.io é um serviço gratuito que responde qualquer `<IP>.sslip.io` com o próprio IP |
| `https://<IP>` | abre com aviso de segurança: IP puro não recebe certificado público. Para tirar o aviso num aparelho, instale `http://<IP>/certificado` (seção 3) |

Se o IP que a instalação detectou não for o público (alguns provedores usam
IP interno), informe os endereços: `--hosts "203.0.113.10.sslip.io 203.0.113.10"`.

**Quando houver domínio**: aponte o domínio (registro DNS tipo A) para o IP
da VPS e rode a instalação de novo com ele na frente:

```bash
sudo /opt/ceasa-fruit/current/deploy/install.sh --public --hosts "sistema.empresa.com.br 203.0.113.10.sslip.io"
```

**Dados de exemplo** (5 fornecedores, 5 clientes e 50 produtos fictícios):

```bash
sudo ceasa-demo-data
```

Na demonstração, deixe a nota fiscal em **homologação** (o padrão) e use os
dados de exemplo: os cadastros do sistema antigo têm dados reais de pessoas
(LGPD). Nada da VPS precisa ir para o servidor do box: lá se instala do zero.

**O site institucional na mesma VPS**: cada site ganha um arquivo em
`/etc/caddy/sites.d/` (por exemplo `site.caddy`). A instalação e as
atualizações do sistema refazem a configuração principal do Caddy, mas não
mexem nessa pasta. Depois de mudar: `sudo systemctl reload caddy`.

## 3. Certificado nos aparelhos (uma vez por aparelho)

O HTTPS usa um certificado próprio do servidor (a rede do box não tem domínio
na internet). Cada aparelho instala esse certificado uma vez:

1. No aparelho, abra `http://<servidor>.local/certificado` (ou pelo IP). O
   arquivo `ceasa-fruit-ca.crt` é baixado.
2. Instale:
   - **Android**: Configurações → Segurança → Criptografia e credenciais →
     Instalar certificado → Certificado CA.
   - **iPhone**: abra o arquivo baixado → Ajustes → Perfil baixado → Instalar.
     Depois: Ajustes → Geral → Sobre → Ajustes de confiança de certificados →
     ligar o "Caddy Local Authority".
   - **Windows**: dois cliques no arquivo → Instalar certificado → Máquina
     local → "Autoridades de Certificação Raiz Confiáveis".
3. Abra `https://<servidor>.local`: o cadeado aparece sem aviso.

## 4. E-mail

O sistema manda e-mails (convites, troca de senha) e o servidor manda os
avisos, pelo SMTP do provedor de e-mail da empresa. Preencha em
`/etc/ceasa-fruit/ceasa.env`:

```text
SMTP_HOST=smtp.provedor.com.br
SMTP_PORT=587
SMTP_TLS=starttls
SMTP_USERNAME=nao-responda@empresa.com.br
SMTP_PASSWORD=...
SMTP_FROM=CEASA Fruit <nao-responda@empresa.com.br>
```

Depois rode a instalação de novo (ela aplica o e-mail nos avisos e reinicia o
sistema).

### Pedidos por e-mail (pedidos@)

A **Caixa de pedidos** lê uma caixa de e-mail (ex.: `pedidos@empresa.com.br`)
a cada minuto, e cada e-mail vira um pedido, com os anexos. O sistema **só
lê**: os e-mails continuam na caixa, como estavam. Preencha em
`/etc/ceasa-fruit/ceasa.env` e reinicie a API (`sudo systemctl restart
ceasa-api`). Para trocar o endereço depois, é só mudar estas linhas.

```text
ORDERS_EMAIL_ADDRESS=pedidos@empresa.com.br
ORDERS_IMAP_HOST=imap.provedor.com.br
ORDERS_IMAP_PORT=993
ORDERS_IMAP_TLS=tls
ORDERS_IMAP_PASSWORD=...
# ORDERS_IMAP_USERNAME=   (vazio = o próprio endereço)
# ORDERS_IMAP_MAILBOX=INBOX
```

- **Gmail / Google Workspace**: `imap.gmail.com`, porta 993. A senha é uma
  **senha de app** (Conta Google → Segurança → Senhas de app), não a senha
  normal.
- **Hospedagem (Locaweb, HostGator, KingHost...)**: o servidor IMAP que o
  painel da hospedagem informa, porta 993.
- **Microsoft 365 / Outlook**: ainda não funciona. A Microsoft só aceita o
  login moderno (OAuth), que precisa de um cadastro no portal dela.

Na primeira leitura entram os e-mails do último dia (`ORDERS_IMAP_SINCE_DAYS`).
A tela da Caixa de pedidos mostra quando a caixa foi lida pela última vez e,
se a senha estiver errada ou o servidor fora do ar, o motivo. Quem trabalha
com e-mail pessoal pode simplesmente **encaminhar** o pedido para o pedidos@:
o sistema reconhece o encaminhamento e acha o cliente pelo remetente original.

### Frete por km (mapa)

Para a distância do box até o cliente ser calculada sozinha, o sistema usa o
**OpenRouteService** (gratuito até um limite diário que sobra: a distância de
cada cliente é calculada uma vez e guardada).

1. Crie uma conta em openrouteservice.org e copie a chave (Dashboard → API key).
2. Coloque em `/etc/ceasa-fruit/ceasa.env`: `ROUTING_ORS_KEY=a-chave` e
   reinicie a API (`sudo systemctl restart ceasa-api`).
3. Em **Administração → Entrega e frete**, ligue a cobrança, informe o preço
   do km e localize cada box (endereço, ou as coordenadas copiadas do Google
   Maps).

Sem a chave o frete funciona do mesmo jeito: quem vende digita os km, e pode
guardar no cadastro do cliente para a próxima venda.

## 5. Backup

| Onde | Quando | Guarda |
|---|---|---|
| Disco do servidor (`/var/backups/ceasa-fruit`) | 05:30, 11:30, 17:30 e 23:30 | últimos 8, 1 por dia por 7 dias, 1 por semana por 4 semanas, 1 por mês por 12 meses |
| HD externo USB | junto, se estiver ligado | a mesma regra |
| Nuvem | junto, se houver internet | a mesma regra |

- O backup **não para o sistema**: dá para rodar com gente trabalhando.
- Os backups são **criptografados** (restic) com a senha do item 2.
- **Todo domingo**, o servidor restaura o último backup num banco à parte e
  confere tabela por tabela que tudo voltou igual. Se não voltar, manda e-mail.
- Os horários ficam em `ceasa-backup.timer`. Para mudar:
  `sudo systemctl edit ceasa-backup.timer`.

### HD externo

Ligue o HD e prepare-o (isto **apaga** o HD):

```bash
sudo ceasa-usb-setup
```

```bash
sudo ceasa-usb-setup /dev/sdX
```

O primeiro comando lista os discos USB; o segundo prepara o escolhido. Dá
para preparar **dois HDs e revezar**: um fica no box, o outro sai (em casa).
O servidor usa o que estiver ligado. Se o HD ficar mais de 36 horas sem
backup, chega um e-mail.

### Nuvem

Qualquer destino que o restic aceite (Backblaze B2, Amazon S3, Wasabi...).
Preencha em `/etc/ceasa-fruit/ops.env`:

```text
RESTIC_REMOTE_REPOSITORY=s3:https://s3.us-west-004.backblazeb2.com/nome-do-bucket/ceasa
AWS_ACCESS_KEY_ID=...
AWS_SECRET_ACCESS_KEY=...
```

Sem internet, a cópia para a nuvem espera o próximo horário. O e-mail só
chega se a nuvem ficar mais de 72 horas sem backup.

### Restaurar

```bash
sudo ceasa-restore --list
```

```bash
sudo ceasa-restore
```

- `--list` mostra os backups com data e hora.
- Sem opções, restaura o **mais recente**. Para outro: `--snapshot <id>`. Do
  HD externo: `--from usb`. Da nuvem: `--from remote`.
- Antes de trocar o banco, o banco atual é guardado em
  `/var/backups/ceasa-fruit/before-restore-<data>.dump`. Para desfazer:
  `sudo ceasa-restore --file <esse arquivo>`.
- Pede para digitar `RESTAURAR`. O sistema fica fora do ar por alguns minutos.

**Servidor novo (o antigo queimou ou foi roubado):**

1. Instale como no item 2.
2. Troque a `RESTIC_PASSWORD` em `/etc/ceasa-fruit/ops.env` pela senha anotada
   e apague o backup local que a instalação criou com a senha nova:
   `sudo rm -rf /var/backups/ceasa-fruit/restic`.
3. Ligue o HD externo (ou configure a nuvem) e rode
   `sudo ceasa-restore --from usb` (ou `--from remote`).

## 6. Atualizar o sistema

```bash
sudo ceasa-update ceasa-fruit-<versão>.tar.gz
```

1. Faz um backup antes. Se o backup falhar, não atualiza.
2. Para o sistema. As telas mostram "o sistema está reiniciando" e voltam
   sozinhas.
3. Troca a versão e aplica as mudanças do banco.
4. Confere se tudo responde.

Se algo der errado, **volta sozinho** para a versão anterior. Se o banco já
tinha sido mudado, volta também o banco de antes. Chega um e-mail explicando.

Para voltar à versão anterior depois de uma atualização que deu certo:

```bash
sudo ceasa-update --rollback
```

## 7. Dia a dia

```bash
sudo ceasa-status
```

Mostra serviços, backups, teste de restauração, disco, espelhamento, saúde
dos discos e no-break. Os mesmos itens geram os e-mails de aviso.

| Aviso por e-mail | O que fazer |
|---|---|
| Serviço parado / telas não abrem | `sudo ceasa-status`; se continuar, `sudo systemctl restart ceasa-api ceasa-web caddy` |
| Backup FALHOU | `sudo ceasa-backup` e leia a mensagem; geralmente é disco cheio |
| Backup no HD externo atrasado | ligue o HD externo |
| Backup na nuvem atrasado | confira a internet do box |
| Disco com mais de 85% | apague arquivos que não são do sistema ou troque o disco por um maior |
| Espelhamento DEGRADADO / disco com defeito (SMART) | troque o disco com defeito **logo**: o servidor está sem cópia |
| SEM ENERGIA no box | nada: o no-break segura e, se a bateria acabar, o servidor desliga sozinho com segurança |
| E-mails do sistema NÃO foram enviados | convites ou trocas de senha não chegaram: confira o `SMTP_*` em `/etc/ceasa-fruit/ceasa.env` (senha trocada no provedor?) e reenvie em **Administração → Filas** |
| E-mails presos tentando de novo | o servidor de e-mail está recusando ou fora do ar: mesma conferência acima |
| Certificado digital vence em N dias / VENCIDO | renove com a certificadora e envie o novo arquivo em **Administração → Certificado digital** |
| Teste de restauração FALHOU | `sudo ceasa-restore-test` e leia a mensagem; os backups podem não estar servindo |

## 8. Frota (rastreamento)

As posições dos caminhões chegam por um Traccar na nuvem. Como montar, como
ligar no servidor do box (`TRACCAR_URL` e `TRACCAR_TOKEN` em
`/etc/ceasa-fruit/ceasa.env`) e como configurar os rastreadores:
[traccar/LEIAME.md](traccar/LEIAME.md).

Se as posições pararem de chegar por mais de 6 horas (internet do box fora
muito tempo, token trocado, Traccar fora do ar), chega um e-mail. Nada se
perde: quando a conexão volta, o box busca tudo o que faltou.

### Site institucional

O site fica numa VPS e recebe o catálogo do box. Para ligar, preencha
`SITE_URL` (ex.: `https://irmaosfaisao.com.br`) e `SITE_TOKEN` (o mesmo
segredo configurado no site) em `/etc/ceasa-fruit/ceasa.env` e reinicie a API
(`sudo systemctl restart ceasa-api`). A tela **Administração → Catálogo do
site** mostra se o site está em dia. Com isso ligado, a **área do cliente**
também passa a funcionar no site (`SITE_URL/area`), com login próprio: os
convites e e-mails de senha já saem com o link do site, e o cliente acessa
mesmo que a internet do box caia (vê a última atualização). Detalhes: [site/README.md](../site/README.md).

## 9. Certificado digital

O certificado A1 (arquivo `.pfx`/`.p12` + senha) é enviado pela tela, em
**Administração → Certificado digital** (permissão "Certificado digital").
Ao enviar, o sistema confere a senha, a validade e se o CNPJ é o da empresa.

- **Onde fica:** no banco do sistema, **criptografado**. A chave fica em
  `SECRETS_KEY`, no `/etc/ceasa-fruit/ceasa.env` (a instalação gera). Quem
  copiar só o banco não consegue usar o certificado.
- **Backup:** vai junto com o banco, e a chave também (dentro do backup, que é
  criptografado pela senha do item 2). Restaurando num servidor novo, o
  certificado volta funcionando.
- **Não troque a `SECRETS_KEY`.** Se ela for perdida ou trocada, o certificado
  já enviado deixa de abrir: basta enviar o arquivo de novo pela tela.
- **Vencimento:** 30 dias antes chega um e-mail (e outro por dia até a troca),
  e quem gerencia o certificado vê o aviso ao entrar no sistema. Para mudar o
  prazo: `ALERT_CERTIFICATE_DAYS` em `/etc/ceasa-fruit/ops.env`.
- **Trocar:** envie o novo pela mesma tela. O antigo fica só como histórico
  (titular, validade, quem enviou); o arquivo e a senha dele são apagados.

### Conexão com a SEFAZ

As notas vão para a SEFAZ (no RJ, a SVRS) usando o certificado acima. O
servidor precisa alcançar `nfe.svrs.rs.gov.br` e `nfce.svrs.rs.gov.br` (e os
`-homologacao` correspondentes, enquanto se testa). Para conferir:
**Administração → Configuração fiscal → SEFAZ → Verificar**.

- **Homologação ou produção:** é o ambiente da configuração fiscal. Comece em
  homologação (notas sem valor) e só passe para produção depois de testar.
- **Erro de certificado do servidor da SEFAZ:** os servidores da SEFAZ usam
  certificados da ICP-Brasil, que nem todo sistema conhece. Baixe a cadeia da
  ICP-Brasil (arquivo `.pem`, no site do ITI), salve em
  `/etc/ceasa-fruit/icp-brasil.pem`, ponha
  `SEFAZ_CA_FILE=/etc/ceasa-fruit/icp-brasil.pem` em
  `/etc/ceasa-fruit/ceasa.env` e reinicie a API
  (`sudo systemctl restart ceasa-api`).
- **`SEFAZ_BASE_URL`:** deixe vazio. Só serve para apontar para uma SEFAZ de
  teste.
- **SEFAZ fora do ar:** a nota fica "Na SEFAZ" e o sistema tenta de novo
  sozinho (por pouco mais de 24 horas). Nada é enviado duas vezes. Se o
  cliente não pode esperar, o botão **Emitir em contingência** na nota:
  NFC-e sai na hora (offline) e vai para a SEFAZ quando ela voltar; NF-e vai
  para a SEFAZ de contingência (SVC-AN), quando ela estiver ativada.

### Impressão das notas

- **DANFE da NF-e:** botão **DANFE (PDF)** na nota; abre o PDF (A4) com as
  vias da configuração para imprimir na impressora comum.
- **Cupom da NFC-e (térmica de 80 mm):** no computador do balcão, deixe a
  térmica como impressora padrão, com papel de 80 mm e margens zero. Para o
  cupom sair sem a janela de impressão, abra o Chrome com
  `--kiosk-printing` (ex.: no atalho do Chrome: `chrome.exe --kiosk-printing`).
  Vias e "imprimir sozinho" ficam em **Configuração fiscal → Emissão**.
- **XML para o contador:** **Configuração fiscal → SEFAZ → XML para o
  contador** baixa o ZIP do período. Os XML ficam guardados no sistema e no
  backup por pelo menos 5 anos (não podem ser apagados).

### Lista de bancos

A lista de bancos (Administração → Bancos) vem do Banco Central e o servidor
atualiza sozinho toda semana, quando há internet. Sem internet, segue com a
que tem. Precisa que o servidor alcance `www.bcb.gov.br`.

## 10. Comandos

| Comando | Para quê |
|---|---|
| `sudo ceasa-status` | situação de tudo |
| `sudo ceasa-backup` | backup agora |
| `sudo ceasa-restore-test` | testa o último backup agora |
| `sudo ceasa-restore` | restaura um backup (veja o item 5) |
| `sudo ceasa-update <pacote>` | atualiza o sistema (veja o item 6) |
| `sudo ceasa-usb-setup` | prepara um HD externo |
| `sudo ceasa-demo-data` | dados de exemplo (só na VPS de demonstração) |
| `journalctl -u ceasa-api -f` | log da API, ao vivo |
| `journalctl -t ceasa-fruit` | registro das rotinas (backup, avisos, atualizações) |

Senha de um usuário esquecida, sem e-mail funcionando:

```bash
sudo -u ceasa env $(sudo grep ^DATABASE_URL /etc/ceasa-fruit/ceasa.env) /opt/ceasa-fruit/current/bin/ceasa-set-password -email pessoa@empresa.com.br
```

## 11. Onde fica cada coisa

| Caminho | O que é |
|---|---|
| `/opt/ceasa-fruit/current` | versão em uso (as anteriores ficam em `releases/`) |
| `/etc/ceasa-fruit/ceasa.env` | configuração do sistema (banco, e-mail, endereço, chave do certificado) |
| `/etc/ceasa-fruit/ops.env` | backup, avisos e no-break (só o administrador lê) |
| `/var/backups/ceasa-fruit` | backups no disco do servidor |
| `/var/lib/ceasa-fruit` | situação das rotinas, avisos enviados, certificado |
| `/etc/postgresql/18/main/conf.d/ceasa-fruit.conf` | ajustes do PostgreSQL (calculados pela memória) |
