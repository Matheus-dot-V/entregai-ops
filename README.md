# Entregaí Ops — delivery por WhatsApp com IA

> **Licença:** software proprietário. Todos os direitos reservados. Consulte o
> arquivo [LICENSE](LICENSE).

Backend completo de delivery por WhatsApp: atendimento com IA, cardápio e
estoque, carrinho, frete por bairro/CEP e localização, PIX com comprovante, aprovação humana
de pagamento, painel operacional e API JSON. O front do cliente é o WhatsApp;
o painel é uma SPA estática servida pelo próprio binário em `/admin/`.

**Status: F0–F8 concluídas no backend; painel Ops integrado ao Admin API; suíte de segurança T1–T7 executada.**
Inclui:

- WhatsApp via `whatsmeow` (não oficial), transporte `fake` para testes e modo
  `disabled`;
- LLM com configuração de provedor no painel, chave cifrada em repouso,
  tool calling e orçamento por cliente/turno;
- SQLite WAL sem CGO, migrações embutidas e transações imediatas;
- autenticação argon2id, sessão por cookie, CSRF, RBAC e step-up;
- Admin API JSON, OpenAPI, SSE, idempotência, ETag/versão otimista;
- PIX, comprovante por hash, aprovação/recusa humana auditada;
- catálogo, áreas de entrega versionadas, configurações, clientes, tiers,
  bloqueios, métricas e auditoria;
- painel Ops v2 em `web/` com sete destinos (visão geral, atendimento,
  conversas, pedidos, área e frete, configurações e segurança, testes do chat),
  login, dados reais da Admin API, visual Ops Mineral exportado do Stitch e CSP
  estrita sem CDN;
- contrato completo em `docs/FRONTEND_CONTRACT.md`;
- seed de demonstração e Docker non-root com rootfs read-only;
- suíte T1–T7 contra o sistema real, registrada em
  `docs/SECURITY_AUDIT.md`.

> **Aviso:** `whatsmeow` é um cliente **não oficial** do WhatsApp. Isso viola os
> termos de uso e pode resultar em banimento do número. Jitter e limites
> reduzem, mas não eliminam o risco. Use um número dedicado e avalie a migração
> para a API oficial. A interface `messenger.Messenger` isola o transporte.

## Requisitos

- Go **1.26** ou superior (`go.mod` declara `go 1.26.0` por causa do whatsmeow).
- Nenhum compilador C para o build normal: `modernc.org/sqlite` é SQLite puro
  em Go. Apenas `go test -race` no Windows exige GCC/CGO.
- Docker + Compose (opcional).
- Make (opcional; os comandos também funcionam direto com `go`).

## Início rápido local

```bash
cp .env.example .env
# Edite o .env se quiser outro admin, Pix ou provider de WhatsApp.
make dev-seed     # cria banco, admin, cardápio, áreas e configurações
make dev          # inicia o bot e a Admin API
```

Abra `http://127.0.0.1:8080/admin/` e entre com:

```text
admin@entrega.local
Entregai!Demo2026
```

O seed é idempotente. Para recriar do zero em desenvolvimento, pare o processo e
apague `./data/` (nunca em produção). O login e a senha podem ser trocados por
`SEED_ADMIN_EMAIL` e `SEED_ADMIN_PASSWORD`.

Health check:

```bash
curl -i http://127.0.0.1:8080/healthz
# HTTP/1.1 200 OK
# ok
```

## Docker Compose

```bash
cp .env.example .env
docker compose up -d --build
docker compose logs -f bot
```

O container roda como usuário `bot` (UID 10001), com rootfs somente leitura,
`no-new-privileges`, todas as capabilities descartadas e volume nomeado em
`/data`. A porta é publicada apenas em `127.0.0.1`; coloque Caddy, Tailscale ou
Cloudflare Access na frente para acesso externo.

Para popular um volume novo:

```bash
docker compose run --rm --entrypoint /usr/local/bin/seed bot
```

Em produção real, use TLS e `COOKIE_SECURE=true`. O Compose de exemplo usa
`COOKIE_SECURE=false` apenas para acesso local via HTTP.

### Compartilhar temporariamente o painel (Windows)

Com Docker Desktop instalado, use estes comandos na pasta do projeto:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\Start-Tunnel.ps1
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\Stop-Tunnel.ps1
```

O primeiro inicia o app e um Cloudflare Quick Tunnel e mostra o link para
compartilhar. O segundo fecha somente o acesso publico; o app continua
disponivel localmente. O link temporario muda a cada ativacao. Compartilhe
tambem uma conta de operador, nunca a conta de administrador.

## Configuração

Todas as variáveis e faixas estão em `.env.example`. As principais:

| Grupo | Variáveis |
|---|---|
| Aplicação | `APP_ENV`, `HTTP_ADDR`, `SHUTDOWN_TIMEOUT`, `APP_TIMEZONE` |
| Banco | `DB_PATH`, `DB_BUSY_TIMEOUT` |
| Log | `LOG_LEVEL`, `LOG_FORMAT` |
| Sessão/admin | `ADMIN_SESSION_TTL`, `ADMIN_STEPUP_TTL`, `ADMIN_LOGIN_*`, `ADMIN_API_RATE_PER_MIN`, `ADMIN_API_BURST`, `ADMIN_COOKIE_NAME`, `COOKIE_SECURE`, `TRUSTED_PROXIES`, `DEV_CORS_ORIGIN` |
| Atendimento | `BOT_DEBOUNCE_*`, `BOT_SEND_JITTER_*`, `BOT_QUEUE_*`, `BOT_MAX_*`, `BOT_RATE_*`, `BOT_STRIKE_*`, `CHECKOUT_TTL`, `ORDER_TTL`, `RECEIPTS_DIR`, `MAX_RECEIPT_BYTES` |
| LLM | `LLM_PROVIDER`, `LLM_BASE_URL`, `LLM_API_KEY`, `LLM_MODEL`, `LLM_TIMEOUT`, `LLM_MAX_TOKENS`, `LLM_TEMPERATURE`, `LLM_DAILY_BUDGET_BRL`, `LLM_NEW_CUSTOMER_SHARE_PCT`, `LLM_CUSTOMER_DAILY_BUDGET_BRL`, `LLM_*_CENTS_PER_MTOK` |
| WhatsApp | `WHATSAPP_PROVIDER` (`disabled`, `fake`, `whatsmeow`), `WHATSAPP_SESSION_DB`, `WHATSAPP_MAX_MEDIA_BYTES` |
| Front | `WEB_DIR`, `WEB_EMBED`, `FRONT_CSP_MODE` (`strict` ou `stitch-dev`) |
| Seed | `SEED_ADMIN_EMAIL`, `SEED_ADMIN_PASSWORD`, `SEED_STORE_NAME`, `SEED_PIX_KEY`, `SEED_PIX_HOLDER` |

Regras:

- Variáveis reais do processo **vencem** o `.env`.
- O `.env` aceita `KEY=valor`, `export KEY=valor`, aspas e comentários; não há
  interpolação nem múltiplas linhas.
- `APP_ENV=production` com `COOKIE_SECURE=false` só é aceito quando o HTTP está
  em loopback; fora disso a inicialização falha.
- `DEV_CORS_ORIGIN` aceita **uma** origem exata e é recusado em produção.
- `TRUSTED_PROXIES` é uma lista CIDR; só então `X-Forwarded-For/Proto` são
  considerados.
- Segredos não devem ser versionados. Restrinja o `.env` a `chmod 600`.

## Admin API

- Especificação: `api/openapi.yaml`, servida em `GET /api/openapi.yaml`.
- Contrato do front: `docs/FRONTEND_CONTRACT.md`.
- Exemplos executáveis: `docs/api-examples.http`.
- Autenticação: cookie `HttpOnly` + `SameSite=Strict`; mutações exigem
  `X-CSRF-Token`.
- Erros uniformes: `{code, message, details}`.
- Dinheiro em centavos (`*_cents`) e texto BRL (`*_brl`); datas ISO 8601 UTC.
- Listas com paginação por cursor (`page.next_cursor`).
- Mutações aceitam `Idempotency-Key`; recursos com versão aceitam `If-Match:
  "vN"` ou `expected_version` e devolvem `412` em conflito.
- SSE em `GET /api/events` para pedidos, pagamentos, conversas, mensagens e
  WhatsApp.

Rotas principais: `/api/auth/*`, `/api/system/*`, `/api/orders`,
`/api/payments`, `/api/conversations`, `/api/catalog/*`, `/api/delivery-areas`,
`/api/settings`, `/api/customers`, `/api/blocks`, `/api/metrics/*`,
`/api/audit` e `/api/users`.

### Segurança da API

- Senhas com Argon2id (64 MiB, 3 iterações, 2 threads) e política mínima de 12
  caracteres.
- Sessões guardam apenas SHA-256 do token; logout e troca de senha invalidam
  sessões.
- Rate limit por IP e por sessão; login tem janela e lockout.
- Toda ação sensível é auditada em `audit_log` com ator, IP, user agent e
  antes/depois.
- `paid_confirmed` só é atingido por aprovação humana com `reviewed_by`; um
  trigger SQLite bloqueia aprovação sem revisor.
- Comprovantes são gravados por conteúdo (`<sha256>.<ext>`, modo `0600`) e
  servidos apenas por ID de pagamento, com validação contra traversal.
- CSP estrito por padrão; `stitch-dev` libera somente Tailwind e Google Fonts.
- CORS desligado por padrão.

O modelo de ameaças T0 está em `docs/THREAT_MODEL.md`; a definição executável e
os resultados de T1–T7 estão em `docs/SECURITY_AUDIT.md`.

## Como o bot funciona

1. O cliente manda mensagem; o transporte entrega o evento ao orquestrador.
2. O número é normalizado, deduplicado e passa por rate limit, strikes e
   bloqueios. O bot **nunca** inicia conversa.
3. Mensagens rápidas são agrupadas por debounce; a fila prioriza clientes
   `trusted`/`known`.
4. O orquestrador monta o contexto (cardápio, carrinho, pedido, configurações)
   e chama a LLM. A LLM só conversa e escolhe tools; preços, frete, estoque,
   estados e pagamento são calculados pelo código.
5. Tools executam operações reais: buscar itens, adicionar/remover carrinho,
   definir endereço, criar checkout, confirmar pedido, consultar status e
   registrar comprovante.
6. O guard de saída valida valores monetários, PIX, canário, URLs, telefones,
   e-mails e tamanho antes de enviar.
7. Pagamentos ficam em `payment_review` até aprovação/recusa humana no painel.
8. A IA é pausada quando a conversa entra em modo humano; o operador responde
   pelo painel.

## Cotação de entrega por WhatsApp

Localizações compartilhadas são verificadas contra as faixas e polígonos do
mapa; a taxa e o prazo calculados seguem no carrinho, checkout e pedido.
Endereços digitados são comparados com os bairros/CEPs cadastrados quando o
modo por área está ativo. Se não houver correspondência, ou quando o modo por
distância precisar das coordenadas, o endereço é consultado no serviço público
Nominatim/OpenStreetMap. O bot informa quando essa consulta externa foi usada.

Somente o endereço enviado é consultado: a resposta fica em cache na memória
por até 30 dias, as consultas são limitadas a uma por segundo e o conteúdo do
endereço não é gravado em logs. Informe os clientes sobre essa transferência
externa na política de privacidade. Para maior volume ou disponibilidade, considere substituir o serviço público
por uma instância própria do Nominatim.

## Estrutura

```text
api/                     OpenAPI embutido
cmd/bot/                 processo principal (bot + HTTP + Admin API)
cmd/seed/                seed idempotente de demonstração
docs/                    contrato do front, exemplos e threat model
internal/adminapi/       rotas JSON, auth, SSE, estáticos, OpenAPI
internal/auth/           Argon2id, tokens, e-mail
internal/config/         configuração fail-closed + .env
internal/debounce/       agrupamento de mensagens por número
internal/domain/         tipos, estados, dinheiro, horários, sanitização
internal/geocoding/      consulta segura e limitada ao Nominatim
internal/guard/          rate limit, custo, strikes, anti-injection
internal/llm/            provider offline e OpenAI compatível
internal/logging/        slog com máscara de dados sensíveis
internal/messenger/      interface, whatsmeow, fake e disabled
internal/metrics/        agregações
internal/notify/         eventos para SSE
internal/orchestrator/   loop de turno, tools, checkout e notificações
internal/queue/          fila prioritária com workers
internal/store/          SQLite, migrações e repositórios
internal/text/           normalização e fuzzy matching
web/                     painel Ops embutido (HTML, CSS, JS e fontes locais)
```

## Testes e qualidade

```bash
make test          # go test ./...
make test-race     # requer CGO/GCC
make test-security # suíte T1–T7 contra o sistema real
make vet
make fmt-check
make build
make openapi-check
```

### Dashboard de atendimento

Abra `/admin/atendimento.html` (requer sessão de operador ou admin) para ver o
volume de mensagens, a divisão entre IA e equipe, a autoria das mensagens,
pedidos, receita, itens mais vendidos, bloqueios do Guardião e o consumo de IA.
O período pode ser alternado entre 7, 14, 30 e 90 dias; os gráficos são SVG
gerados no navegador a partir de `/api/metrics/*`, sem CDN e sem dados mock.

### Suíte de chat e painel de testes

```bash
go test ./chatsuite -count=1   # mocks locais, sem credenciais
```

O suíte usa banco temporário, transporte fake e servidores LLM locais para
validar saudação, cardápio, item inexistente, contexto, tool calling, guard de
preço/frete, prompt injection, orçamento e handoff humano. Ele grava um JSON em
`TEST_RESULTS_DIR` (padrão `./testresults`, ignorado pelo git). Abra
`/admin/testes.html` para ver passou/falhou/não executado por cenário.

Cenários com provedor real ficam **não executados** por padrão. Para autorizar
uma chamada externa (com custo), configure `LLM_PROVIDER`/`LLM_API_KEY` e rode:

```bash
CHATSUITE_REAL_PROVIDER=1 go test ./chatsuite -run TestChatAISuite -count=1
```

Quando a chamada real roda, o relatório registra o modo `mock+real`, o provedor,
o modelo e o consumo devolvido pelo provedor — nunca a chave. O preset `nvidia`
usa um modelo de raciocínio; mantenha `LLM_MAX_TOKENS` alto o bastante (o padrão
700 atende) para sobrar conteúdo depois dos tokens de raciocínio.

Os relatórios não guardam prompts, respostas completas, chaves ou telefones.

Cobertura atual:

- configuração e parser do `.env`;
- logging com redação;
- domínio: máquina de estados, dinheiro, horários, sanitização e mensagens;
- auth: Argon2id, política de senha, tokens e e-mails;
- store: WAL/pragmas, migrações imutáveis, transações, concorrência de estoque,
  cancelamento com devolução única, expiração e checkout idempotente;
- Admin API: CSRF, RBAC, step-up, idempotência, ETag, fluxo pedido→pagamento,
  download de comprovante, SSE, CSP, estáticos e contrato OpenAPI;
- segurança T1–T7: boot fail-closed, injeção/guard, sessão/RBAC/IDOR,
  dinheiro/estoque/estados, segredos/logs, comprovantes e limites/orçamento;
- health check e 404/405.

No Windows, para `make test-race`, use um GCC no `PATH` e
`CGO_ENABLED=1 CC=gcc.exe`. O build normal continua `CGO_ENABLED=0`.

## Operação

- **Single-instance:** SQLite, sessão do WhatsApp e fila assumem uma única
  réplica. Não escale o mesmo volume/sessão horizontalmente.
- **Backups:** copie o arquivo SQLite com a API parada ou use `.backup` do
  SQLite; inclua `RECEIPTS_DIR` e a sessão do WhatsApp.
- **Shutdown:** SIGINT/SIGTERM encerram HTTP, debounce, fila e banco com
  `SHUTDOWN_TIMEOUT`.
- **Manutenção:** pedidos vencidos são expirados a cada 30 s; sessões,
  tentativas de login e deduplicação são limpas periodicamente.
- **Observabilidade:** logs em texto ou JSON; `/healthz`, `/readyz` e
  `/version`; métricas de operação e LLM no painel.
- **WhatsApp:** o primeiro pareamento exige QR em
  `GET /api/system/whatsapp/qr`. A sessão fica em `WHATSAPP_SESSION_DB`; faça
  backup e restrinja o acesso.
- **LLM:** provedores, URL, modelo e chave podem ser configurados na aba
  “Atendente virtual & Cardápio”; a chave é cifrada no banco e não é devolvida
  pela API. A configuração salva no painel prevalece sobre `LLM_PROVIDER`,
  `LLM_BASE_URL`, `LLM_API_KEY` e `LLM_MODEL` no reinício. Restrinja o acesso
  ao volume de dados, que também contém a chave local de cifragem. Orçamentos
  continuam definidos pelo ambiente e são aplicados antes de cada chamada.

## Limitações conhecidas

- WhatsApp não oficial: risco de banimento e mudanças de protocolo.
- Uma instância por banco/sessão.
- O painel cobre a operação interna; o cliente continua usando o WhatsApp, sem
  portal web próprio.
- Sem integração com gateway de pagamento: PIX é manual, com comprovante e
  aprovação humana.
- `-race` e Docker devem ser revalidados na arquitetura/CI de destino.
