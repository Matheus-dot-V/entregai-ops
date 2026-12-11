# Contrato do front — Entregaí Ops

Este documento descreve o contrato entre o painel (front Stitch/HTML) e a
Admin API. A fonte normativa é `api/openapi.yaml`, servida em
`GET /api/openapi.yaml`. Em caso de divergência, vale a especificação.

## 1. Origem e hospedagem

- API e painel são servidos **na mesma origem** pelo binário `cmd/bot`.
- O painel fica em `/admin/`; `/admin` redireciona para `/admin/`.
- A API fica sob `/api`; health checks públicos em `/healthz`, `/readyz` e
  `/version`.
- CORS fica **desligado** por padrão. Em desenvolvimento, defina
  `DEV_CORS_ORIGIN=https://origem-exata` para liberar exatamente uma origem.
- O front deve usar caminhos relativos (`/api/...`), nunca uma origem fixa.
- `WEB_DIR` aponta para os arquivos em desenvolvimento; `WEB_EMBED=true` usa os
  arquivos embutidos no binário.

### CSP

O modo `FRONT_CSP_MODE=strict` (padrão) envia:

```text
default-src 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'none';
form-action 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:;
font-src 'self'; connect-src 'self'
```

O modo `stitch-dev` libera apenas Tailwind e Google Fonts por CDN, para o HTML
exportado do Stitch. Ele **não** libera scripts inline, `unsafe-eval` nem
imagens externas. O front de produção deve ser gerado com CSS local e sem
`<script>` inline.

## 2. Autenticação

1. `POST /api/auth/login` com `{ "email": "...", "password": "..." }`.
2. A resposta define um cookie de sessão `HttpOnly`, `SameSite=Strict` e
   `Secure` conforme `COOKIE_SECURE`.
3. O corpo devolve `data.user` e `data.csrf_token`. Guarde o token **em
   memória** (não em `localStorage`).
4. Toda mutação (`POST`, `PUT`, `PATCH`, `DELETE`) exige
   `X-CSRF-Token: <token>`.
5. `GET /api/auth/me` reidrata a sessão após recarregar a página e devolve um
   token CSRF atual, `step_up_until` e `permissions`.
6. `POST /api/auth/logout` encerra a sessão.
7. `POST /api/auth/step-up` com a senha atual libera operações sensíveis por
   `ADMIN_STEPUP_TTL` (padrão 5 min).
8. `POST /api/auth/password` troca a senha e invalida outras sessões.

Papéis:

- `operator`: leitura e operação do dia a dia (pedidos, pagamentos,
  conversas).
- `admin`: tudo do operador + catálogo, configurações, usuários, auditoria,
  bloqueios, tier e ações de WhatsApp.

Operações marcadas como **admin + step-up** exigem `role=admin` **e**
`step_up_until` no futuro. A API responde `403` com
`code=step_up_required` ou `code=forbidden` quando faltar algo.

## 3. Formato das respostas

Sucesso:

```json
{ "data": { } }
```

Listas paginadas:

```json
{
  "data": [],
  "page": { "next_cursor": "123", "has_more": true }
}
```

Erro (sempre o mesmo formato):

```json
{ "code": "validation_failed", "message": "texto para o operador", "details": null }
```

Códigos mais comuns: `validation_failed`, `unauthenticated`, `forbidden`,
`csrf_invalid`, `step_up_required`, `not_found`, `conflict`,
`version_conflict`, `rate_limited`, `internal_error`.

- `details` pode ser objeto ou lista; o front deve exibi-lo apenas como texto
  ou campos conhecidos, nunca como HTML.
- `429` inclui `Retry-After` em segundos.

### Dinheiro e datas

- Todo dinheiro aparece duas vezes: `*_cents` (inteiro) e `*_brl` (texto
  `R$ 1.234,56`). **Use `*_cents` para cálculos e `*_brl` apenas para exibir.**
- Datas são strings ISO 8601 em UTC (`2026-12-05T22:00:00Z`). Converta para o
  fuso da loja apenas na apresentação.
- Status de pedido: `awaiting_payment`, `payment_review`, `paid_confirmed`,
  `preparing`, `out_for_delivery`, `delivered`, `cancelled`, `expired`.
- Status de pagamento: `pending`, `approved`, `rejected`.

## 4. Idempotência, versão e cache

- Mutações aceitam `Idempotency-Key` (8–128 caracteres). Repetir a mesma chave
  com o mesmo corpo devolve a resposta original com
  `Idempotency-Replayed: true`. Use uma chave nova por ação do usuário.
- Respostas de erro não entram no cache de idempotência.
- `GET /api/orders/{id}` e `GET /api/settings` devolvem `ETag: "vN"`. Envie
  `If-None-Match` para receber `304`.
- Mutações de pedido, configurações, catálogo e usuários aceitam `If-Match:
  "vN"` ou `expected_version` no corpo. Versão divergente devolve `412` com
  `code=version_conflict`. O front deve recarregar e pedir confirmação.
- Nunca reenvie uma mutação com `If-Match` antigo após `412`.

## 5. Endpoints

### Sistema

| Método | Rota | Observação |
|---|---|---|
| GET | `/healthz` | público, texto `ok` |
| GET | `/readyz` | público |
| GET | `/version` | público |
| GET | `/api/system/status` | consolidado: loja, fila, pedidos, pagamentos, WhatsApp |
| GET | `/api/system/whatsapp` | estado da conexão |
| GET | `/api/system/whatsapp/qr` | QR pendente (quando houver) |
| POST | `/api/system/whatsapp/reconnect` | admin + step-up |
| POST | `/api/system/whatsapp/logout` | admin + step-up |
| GET | `/api/events` | SSE (ver seção 7) |

### Pedidos

| Método | Rota | Observação |
|---|---|---|
| GET | `/api/orders` | filtros `status` (aceita `open`), `search`, `from`, `to`, `limit`, `cursor`, `oldest` |
| GET | `/api/orders/{id}` | detalhe + itens + pagamento + cliente; `ETag` |
| PATCH | `/api/orders/{id}/status` | apenas `preparing`, `out_for_delivery`, `delivered` |
| POST | `/api/orders/{id}/cancel` | motivo obrigatório; devolve estoque quando aplicável |

`paid_confirmed` **nunca** é definido pelo painel: só a aprovação humana de um
pagamento o produz.

### Pagamentos

| Método | Rota | Observação |
|---|---|---|
| GET | `/api/payments` | filtro `status`, paginação |
| GET | `/api/payments/{id}` | detalhe |
| GET | `/api/payments/{id}/receipt` | binário do comprovante; `Content-Disposition` |
| POST | `/api/payments/{id}/approve` | admin + step-up; leva o pedido a `paid_confirmed` |
| POST | `/api/payments/{id}/reject` | admin + step-up; motivo obrigatório; pedido volta a `awaiting_payment` |

O comprovante é servido somente por ID de pagamento; não existe rota por hash ou
caminho.

### Conversas

| Método | Rota | Observação |
|---|---|---|
| GET | `/api/conversations` | filtro `mode=ai|human` |
| GET | `/api/conversations/{id}` | conversa + cliente + mensagens recentes + pedidos |
| GET | `/api/conversations/{id}/messages` | `before_id` e `limit` |
| POST | `/api/conversations/{id}/messages` | só em modo humano e WhatsApp conectado |
| PATCH | `/api/conversations/{id}/mode` | alterna `ai`/`human` |
| POST | `/api/conversations/{id}/read` | zera não lidas |

Assumir uma conversa (modo humano) impede a IA de responder. Devolver para `ai`
reativa o bot.

### Catálogo

| Método | Rota | Observação |
|---|---|---|
| GET | `/api/catalog/categories` | `include_inactive` |
| POST | `/api/catalog/categories` | admin + step-up |
| PATCH | `/api/catalog/categories/{id}` | admin |
| DELETE | `/api/catalog/categories/{id}` | admin; desativa |
| GET | `/api/catalog/items` | `category_id`, `search`, `active_only`, `low_stock` |
| GET | `/api/catalog/items/{id}` | detalhe com sinônimos e adicionais |
| POST | `/api/catalog/items` | admin |
| PATCH | `/api/catalog/items/{id}` | admin |
| DELETE | `/api/catalog/items/{id}` | admin; desativa |
| POST | `/api/catalog/items/{id}/aliases` | admin |
| DELETE | `/api/catalog/aliases/{id}` | admin |
| POST | `/api/catalog/items/{id}/extras` | admin |
| PATCH | `/api/catalog/extras/{id}` | admin |
| DELETE | `/api/catalog/extras/{id}` | admin |
| GET | `/api/catalog/stock` | estoque de todos os itens |
| POST | `/api/catalog/items/{id}/stock` | admin + step-up; ajuste absoluto com motivo |

### Entrega e configurações

| Método | Rota | Observação |
|---|---|---|
| GET | `/api/delivery-areas` | `include_inactive` |
| GET | `/api/delivery-areas/quote` | simula cobertura com `cep` e/ou `address`; 404 `outside_area` |
| GET | `/api/delivery-areas/{id}` | detalhe |
| POST | `/api/delivery-areas` | admin |
| PATCH | `/api/delivery-areas/{id}` | admin; cria versão histórica |
| DELETE | `/api/delivery-areas/{id}` | admin; desativa |
| GET | `/api/delivery-areas/{id}/versions` | histórico |
| POST | `/api/delivery-areas/{id}/versions/{version}/restore` | admin |
| GET | `/api/settings` | `ETag` |
| PUT | `/api/settings` | admin + step-up; `If-Match` |

`cep_prefixes` é uma lista de prefixos numéricos separados por vírgula (ex.:
`01000,20000`). Não use faixas com hífen. A simulação usa a mesma resolução do
checkout e do bot (prefixo de CEP mais específico e nome do bairro).

### Segurança

| Método | Rota | Observação |
|---|---|---|
| POST | `/api/security/guard-check` | testa o guard de saída localmente; não chama LLM nem WhatsApp |

O corpo aceita `text` (até 4000 caracteres) e `allowed_money_cents`. A resposta
traz `allowed`, `violations`, `cleaned`, `max_chars`, `latency_ms` e
`checked_at`. Use apenas para diagnóstico; a validação real acontece antes de
cada envio ao cliente.

### Clientes, bloqueios e tiers

| Método | Rota | Observação |
|---|---|---|
| GET | `/api/customers` | `search`, `tier` |
| GET | `/api/customers/{id}` | detalhe + pedidos |
| PATCH | `/api/customers/{id}/tier` | admin + step-up |
| GET | `/api/blocks` | `active_only` |
| POST | `/api/blocks` | admin + step-up; `duration_hours=0` = permanente |
| DELETE | `/api/blocks/{id}` | admin + step-up; revoga |

Tiers: `new`, `known`, `trusted`. O tier controla prioridade e limites de IA,
não permissões de compra.

### Métricas, auditoria e usuários

| Método | Rota | Observação |
|---|---|---|
| GET | `/api/metrics/overview` | hoje, semana, mês; LLM e operação |
| GET | `/api/metrics/daily` | `days` ou `from`/`to` |
| GET | `/api/metrics/attendance` | conversas por modo, autores e bloqueios do Guardião no período |
| GET | `/api/metrics/top-items` | `days`, `limit` |
| GET | `/api/metrics/llm` | consumo e orçamento de IA |
| GET | `/api/tests/runs` | execuções locais do suíte do chat; `limit`; somente leitura |
| GET | `/api/tests/runs/{id}` | relatório completo; 404 se não existir |
| GET | `/api/audit` | admin; filtros por ator, ação, entidade e período |
| GET | `/api/users` | admin |
| POST | `/api/users` | admin + step-up |
| PATCH | `/api/users/{id}` | admin + step-up |
| DELETE | `/api/users/{id}` | admin + step-up; desativa |

O painel `/admin/atendimento.html` combina `/api/metrics/daily`,
`/api/metrics/attendance`, `/api/metrics/overview`, `/api/metrics/llm` e
`/api/metrics/top-items` em gráficos SVG locais. `attendance` devolve um retrato
atual das conversas por modo (`ai`/`human`), a autoria das mensagens e as séries
diárias de bot, equipe e bloqueios do Guardião no período consultado.

O painel `/admin/testes.html` lê esses relatórios e é isolado das métricas
operacionais. Os JSON ficam em `TEST_RESULTS_DIR` (padrão `./testresults`,
ignorado pelo git) e são produzidos por `go test ./chatsuite`. Por padrão o
suíte usa banco temporário, transporte fake e servidores LLM locais; provedor
real só roda com `CHATSUITE_REAL_PROVIDER=1`. Relatórios não guardam prompts,
respostas completas, chaves ou telefones.

## 6. Regras de negócio que o front deve respeitar

- O bot só responde a quem enviou mensagem primeiro. Não existe disparo em
  massa.
- A IA conversa; preços, frete, estoque, estados e pagamento são calculados
  pelo código. O front não deve recalcular totais.
- Pedido aguardando pagamento expira em `ORDER_TTL`.
- Aprovar pagamento é ação humana e auditada. Recusar devolve o pedido para
  `awaiting_payment` e o cliente pode enviar novo comprovante.
- Cancelar um pedido em `out_for_delivery` é negado.
- Bloqueios impedem novas mensagens; revogar restaura o atendimento.
- Webhooks não existem: o painel usa SSE + recarregamento REST.

## 7. SSE

`GET /api/events` mantém um stream `text/event-stream`. Formato:

```text
id: 42
event: order.updated
data: {"order_id":12,"status":"paid_confirmed"}
```

- Reconecte com `Last-Event-ID` para receber o que perdeu (buffer de 512
  eventos).
- Heartbeat a cada 20 s (`: keep-alive`).
- Eventos: `order.created`, `order.updated`, `payment.receipt`,
  `payment.updated`, `message.inbound`, `message.outbound`,
  `conversation.updated`, `whatsapp.qr`, `whatsapp.status`, `customer.blocked`,
  `customer.unblocked`.
- Em reconexão, ressincronize via REST; o SSE não substitui a API.
- Não use `EventSource` se precisar enviar cabeçalhos CSRF; `EventSource` só
  faz GET e envia o cookie de sessão automaticamente, o que é suficiente.

## 8. Tratamento de erros no front

- `401`: redirecionar para login.
- `403` com `csrf_invalid`: renovar o token via `/api/auth/me` e repetir uma vez.
- `403` com `step_up_required`: abrir diálogo de senha e chamar `/api/auth/step-up`.
- `409`: conflito de estado; recarregar o recurso e mostrar a mensagem.
- `412`: versão desatualizada; recarregar, mostrar diferenças e pedir confirmação.
- `422`: erro de validação; destacar `details.field` quando existir.
- `429`: respeitar `Retry-After` e desabilitar o botão temporariamente.
- `5xx`: mensagem genérica; registrar o horário e o `code` para suporte.

## 9. Segurança no front

- Nunca use `innerHTML` com dados da API sem escape. O painel centraliza o
  escape em um helper e só interpola campos já escapados.
- Não guarde CSRF, senha ou tokens em `localStorage`.
- Não embuta segredos no HTML/JS.
- Formulários devem ter `autocomplete` adequado e `type=password`.
- O cookie é `SameSite=Strict`; não tente compartilhar sessão entre origens.
- Para downloads de comprovante, use `fetch` autenticado e `Blob`, não um
  `<a href>` público.
