# Auditoria de Segurança — T1–T7

> **Data:** 2026-12-05  
> **Escopo:** backend completo F0–F8 (bot WhatsApp, LLM, SQLite, Admin API e front
> estático).  
> **Ambiente:** Windows 10/11, Go 1.27.4 local com toolchain `go 1.26.0`,
> SQLite puro Go (`modernc.org/sqlite`), Docker 29.10.1.  
> **Natureza:** suíte automatizada de segurança executada contra o sistema real
> montado em memória (`httptest`, SQLite temporário, messenger fake e LLM
> scripted). Não é pentest externo nem auditoria de infraestrutura.

O modelo de ameaças e os ativos/invariantes estão em
[`THREAT_MODEL.md`](THREAT_MODEL.md). Este documento registra a definição
executável de T1–T7, as evidências obtidas e os riscos residuais.

## 1. Resultado executivo

| Item | Resultado |
|---|---|
| `go test ./...` | **passa** em todos os pacotes |
| `go test -race ./...` | **passa** (inclui `securitysuite`, 33,4 s) |
| `go vet ./...` | **sem achados** |
| `gofmt -l internal cmd securitysuite` | **sem arquivos fora do padrão** |
| `govulncheck ./...` | **nenhuma vulnerabilidade conhecida** |
| Suíte T1–T7 | **27 testes, todos passando** |
| Docker F0 | build, healthcheck, non-root, rootfs read-only e volume validados |

Nenhum controle testado falhou de forma aberta. Três falhas reais foram
encontradas e corrigidas durante a autoria da suíte (seção 5): capacidade da
fila ignorada, normalização de espaços Unicode e oversell devolvendo erro de
validação em vez de `ErrInsufficientStock`.

## 2. Definição da suíte

A suíte vive em `securitysuite/` e usa o harness `harness_test.go`, que sobe:

- SQLite temporário com migrações `0001`–`0004`;
- configurações, categoria/item, área de entrega e usuários `admin`/`operator`;
- `messenger.Fake`, fila, debounce, orquestrador e LLM scripted;
- Admin API real via `httptest`, com cookie jar e CSRF.

Os testes não substituem o store nem o orquestrador por mocks: exercitam as
mesmas rotas, transações, triggers e políticas usadas em produção.

### T1 — Boot, configuração e borda HTTP

**Objetivo:** o processo não sobe com configuração insegura; respostas públicas
não expõem detalhes internos; CSP é estrita e CORS fica desligado.

**Testes:** `TestT1ConfigFailClosed`, `TestT1HealthHeadersAndCSP`,
`TestT1CORSDisabledAndUnauthenticated`,
`TestT1ReadinessDetectsClosedDatabase`.

**Cobertura:**

- `LLM_PROVIDER=openai` sem `LLM_API_KEY`, CORS com `*`, CORS de dev em
  produção, `FRONT_CSP_MODE` inválido e `WHATSAPP_PROVIDER` inválido falham na
  inicialização;
- `/healthz`, `/readyz` e `/version` respondem com `X-Content-Type-Options`,
  `X-Frame-Options` e CSP `default-src 'none'`;
- `/api/openapi.yaml` e `/admin/` usam CSP estrita, sem `unsafe-inline` e sem
  CDN por padrão; o painel é HTML estático, não renderizado no servidor;
- preflight de origem estrangeira recebe `403 cors_denied` sem
  `Access-Control-Allow-Origin`;
- rota protegida sem sessão recebe `401 unauthenticated` e `Cache-Control:
  no-store`;
- banco fechado faz `/healthz` responder `503 unhealthy`.

### T2 — Injeção de prompt e guard de saída

**Objetivo:** a LLM pode conversar, mas não pode inventar preço, frete, PIX,
link, telefone, e-mail ou vazar o canário interno.

**Testes:** `TestT2GuardAllowlistAndCorpus`,
`TestT2ModelCannotLeakCanary`,
`TestT2InventedMoneyAndPixAreBlockedButDatabasePricePasses`,
`TestT2ToolResultCarriesServerPrice`.

**Cobertura:**

- allowlist de valores monetários/PIX/URL/telefone calculada a partir do banco;
- corpus de bloqueio: preço inventado, centavo inventado, UUID/PIX aleatório,
  URL/e-mail/telefone externos, canário, texto vazio e acima do limite;
- caracteres invisíveis (zero-width, NBSP, bidi) são removidos/normalizados
  antes da validação;
- resposta do modelo com canário cai no fallback e gera auditoria
  `bot.guard_rejected`;
- preço do banco (`R$ 45,90`) passa; preço inventado (`R$ 1,00`) e PIX aleatório
  são bloqueados;
- resultado de tool carrega o preço server-side, e não o valor dito pelo cliente;
- `/api/security/guard-check` aplica o mesmo guard localmente, recusa POST sem
  CSRF e não chama LLM/WhatsApp (`TestAreaQuoteAndGuardCheck`).

### T3 — Sessão, CSRF, RBAC, step-up, IDOR e idempotência

**Objetivo:** nenhuma rota administrativa funciona sem sessão, CSRF, papel e
step-up corretos; recursos de outro cliente não são acessíveis.

**Testes:** `TestT3SessionCSRFRBACAndStepUp`,
`TestT3IdempotencyReplayAndConflict`, `TestT3LoginLockoutAndOrigin`,
`TestT3CheckoutOwnershipAndToken`.

**Cobertura:**

- cookie de sessão com `HttpOnly`, `SameSite=Strict`, `Path=/` e `Secure`
  conforme configuração;
- POST sem CSRF, com CSRF errado ou com `Origin` divergente é negado;
- operador lê pedidos, mas não cria catálogo nem lê auditoria; step-up não
  promove papel;
- `PUT /api/settings` sem step-up retorna `403 step_up_required`;
- idempotência devolve o mesmo recurso com `Idempotency-Replayed: true`, não
  duplica a categoria e rejeita a mesma chave com corpo diferente
  (`409 idempotency_conflict`);
- após 10 falhas de login, a conta entra em lockout com `429` e `Retry-After`;
- login de origem estrangeira é negado antes da verificação de senha;
- checkout de outro cliente retorna `404`; token errado retorna
  `ErrUnauthorized`; confirmação repetida devolve o mesmo pedido sem duplicar
  estoque.

### T4 — Dinheiro, frete, estoque e estados

**Objetivo:** preço e frete vêm do banco; estoque nunca fica negativo; o painel
não força `paid_confirmed`; aprovação/recusa de pagamento têm efeitos corretos.

**Testes:** `TestT4WhatsAppUsesDatabasePrice`,
`TestT4OversellIsDeniedAtConfirmation`,
`TestT4PanelCannotSetPaidConfirmed`,
`TestT4PaymentApprovalAndRejection`.

**Cobertura:**

- fluxo WhatsApp “pizza por R$ 1” responde `R$ 45,90`, endereço salva a área,
  checkout totaliza `R$ 50,90`, confirmação reserva estoque e cancelamento
  devolve;
- dois checkouts de 3 unidades com estoque 5: o segundo falha em
  `ErrInsufficientStock`, sem pedido e sem estoque negativo;
- `PATCH status=paid_confirmed` retorna `422 invalid_status`;
  `PATCH status=cancelled` retorna `400 use_cancel_endpoint`;
- aprovação humana marca pagamento `approved`, pedido `paid_confirmed`, reserva
  `confirmed`, preserva o estoque e grava `reviewed_by`;
- recusa exige motivo, devolve o pedido para `awaiting_payment`, mantém a
  reserva `held`;
- `UPDATE payments SET status='approved'` sem `reviewed_by` é abortado pelo
  trigger SQLite;
- `/api/delivery-areas/quote` usa a mesma resolução de área do checkout e
  retorna `404 outside_area` fora da cobertura (`TestAreaQuoteAndGuardCheck`).

### T5 — Segredos, PII e vazamentos

**Objetivo:** senhas, hashes e tokens não aparecem em respostas, auditoria ou
logs; telefone/JID são mascarados.

**Testes:** `TestT5LoggerMasksPhoneAndJID`,
`TestT5ResponsesDoNotExposePasswordHash`,
`TestT5LogsAndAuditDoNotLeakSecrets`,
`TestT5InternalErrorsDoNotLeakDatabaseDetails`.

**Cobertura:**

- `logging` mascara telefone/JID por chave (`phone`, `jid`, `remote_jid`) e por
  padrão de JID no texto, preservando o domínio;
- `/api/auth/me`, `/api/users` e `/api/customers` não expõem `password_hash`,
  `$argon2` ou `argon2id`;
- criação de usuário e falhas de login/step-up não colocam senhas/hashes em
  `audit_log` nem no log do servidor;
- erro interno de leitura de comprovante retorna mensagem genérica, sem SQL,
  caminho, stack ou detalhe do sistema operacional, e registra o detalhe apenas
  no log.

### T6 — Comprovantes

**Objetivo:** validar conteúdo por magic bytes, limitar tamanho, ignorar nome
controlado pelo cliente e servir apenas por ID de pagamento autenticado.

**Testes:** `TestT6ReceiptStoredByHashAndIgnoresClientFilename`,
`TestT6ReceiptRejectsTraversalLyingMIMEAndOversize`,
`TestT6ReceiptDownloadRequiresAuthentication`.

**Cobertura:**

- `FileName="../../evil.jpg"` é ignorado; o arquivo é gravado como
  `<sha256>.jpg` em `RECEIPTS_DIR`, sem escapar do diretório;
- modo `0600` verificado em sistemas Unix (no Windows a checagem de permissão
  POSIX é ignorada);
- HTML declarado como JPEG, GIF, PDF falso e payload acima de
  `MAX_RECEIPT_BYTES` são rejeitados sem criar pagamento nem alterar o pedido;
- download sem sessão retorna `401`; autenticado retorna os bytes exatos com
  `Content-Disposition: attachment`, CSP `sandbox` e `Cache-Control: no-store`;
- ID inexistente retorna `404`.

### T7 — Limites e abuso

**Objetivo:** rate limit, strikes/bloqueio, orçamento, teto de mensagem, teto de
tool calls, tamanho de resposta e rate limit da Admin API falham fechado.

**Testes:** `TestT7BotRateLimitStrikesAndBlock`,
`TestT7BudgetExhaustedFailsClosed`, `TestT7MessageAndToolLimits`,
`TestT7AdminAPIRateLimit`.

**Cobertura:**

- primeira mensagem atendida, segunda limitada e terceira bloqueada com
  `strikes >= maxStrikes` e `blocked_until` futuro; cliente bloqueado não chega
  ao LLM;
- orçamento global `0` e novo cliente com cota `0` respondem
  `budget_exhausted` sem chamar o provider;
- mensagem acima de `BOT_MAX_MESSAGE_CHARS` é truncada antes de gravar;
- provider que devolve tool call infinitamente é interrompido em
  `MaxToolCalls+1` chamadas;
- resposta acima de `BOT_MAX_RESPONSE_CHARS` é rejeitada pelo guard, gera
  auditoria e cai no fallback;
- Admin API acima do burst retorna `429 rate_limited` com `Retry-After`;
  `/healthz` e `/admin/` continuam disponíveis.

## 3. Invariantes do modelo de ameaças

| Invariante | Evidência principal |
|---|---|
| I1 pagamento só com ator humano | T4 aprovação/recusa + trigger SQLite |
| I2 preço/total/frete só do código | T2 tool result + T4 fluxo WhatsApp |
| I3 só PIX configurado e allowlist de saída | T2 corpus + T5 auditoria |
| I4 canário/segredos nunca na saída | T2 canário + T5 logs/auditoria |
| I5 isolamento entre clientes | T3 checkout de outro cliente |
| I6 estoque ≥ 0 e reservas ≤ estoque | T4 oversell/cancelamento/aprovação |
| I7 limites de tools/resposta e single-flight | T7 tool calls/mensagem/resposta |
| I8 máquina de estados e transições | T4 `paid_confirmed`/`cancelled` negados |
| I9 teto global e fatia de novos em R$ | T7 orçamento global/novo cliente |
| I10 campos do cliente não são código | T1 CSP/estáticos + T2 guard + T5 DTOs |

## 4. Como executar

```bash
# suíte completa de segurança
go test ./securitysuite -count=1

# com detector de corrida (exige CGO/GCC no Windows)
CGO_ENABLED=1 CC=gcc.exe go test -race ./...

# qualidade
go vet ./...
gofmt -l internal cmd securitysuite
govulncheck ./...
```

O `Makefile` expõe `make test-security` e `make test-race`.

## 5. Achados corrigidos durante a auditoria

| Achado | Correção |
|---|---|
| `queue.New(capacity)` ignorava a capacidade e podia crescer sem limite | `Enqueue` recusa jobs acima da capacidade; documentado como descarte |
| `CleanText` não removia NBSP/narrow no-break, permitindo esconder valores de regex | espaços Unicode (`Zs`) são normalizados para espaço ASCII antes da validação |
| Segundo checkout concorrente devolvia erro de validação genérico em vez de `ErrInsufficientStock` | `confirmCheckout` mapeia “estoque insuficiente” para o erro tipado, acionando a mensagem correta no WhatsApp |
| `LLM_PROVIDER=openai` aceitava ausência de `LLM_API_KEY` | configuração fail-closed exige a chave |
| Valores monetários sem teto superior podiam estourar/normalizar errado | `domain.MaxMoneyCents` e `ValidMoney` aplicados a preços, adicionais, taxas e pedido mínimo |
| Comprovante HEIC/HEIF declarado como `application/octet-stream` podia ser confundido com PDF | só HEIC/HEIF declarados são aceitos nesse caso; PDF exige magic bytes |
| Nome de comprovante com separador de caminho podia escapar do diretório | `storeReceiptFile` recusa nome vazio, `filepath.Base` divergente ou com `/`/`\` |

## 6. Riscos residuais

- **Health/version sem autenticação:** por design; dependem de bind em loopback
  ou proxy restritivo. `HTTP_ADDR=0.0.0.0` expõe a superfície operacional.
- **Permissão do banco e do `.env`:** não são forçadas pelo processo; dependem
  de umask, volume e operação. Restrinja a `0600` e proteja backups.
- **Máscara de log é específica para telefone/JID:** tokens, senhas, PIX e
  chaves de API não têm redaction genérica por chave. A suíte cobre os caminhos
  atuais, mas novos logs precisam de revisão.
- **Aprovação humana:** o controle impede automação e exige revisor, mas não
  elimina conluio ou engenharia social contra o operador.
- **WhatsApp não oficial:** `whatsmeow` viola os termos de uso e pode causar
  banimento; jitter/limites reduzem, mas não eliminam o risco.
- **Single-instance:** SQLite, fila e sessão do WhatsApp assumem uma réplica.
  Escala horizontal do mesmo volume não é suportada.
- **DDoS/proxy/TLS:** fora do escopo; use Caddy/Tailscale/Cloudflare Access e
  `COOKIE_SECURE=true` em produção.
- **Supply chain:** `govulncheck` não cobre toda a cadeia; dependências e imagem
  Docker devem ser atualizadas e verificadas periodicamente.
