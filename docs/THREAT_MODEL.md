# Modelo de Ameaças — Delivery Bot WhatsApp (T0)

> **Status da auditoria:** 2026-12-05, working tree local sem Git.
> **Linha de base T0:** este documento foi escrito quando apenas a fase F0
> existia. Ele preserva o retrato histórico, os ativos e os invariantes.
> **Atualização pós-F1–F8:** a implementação foi concluída e a suíte T1–T7 foi
> executada contra o sistema real; definição, evidências e riscos residuais
> estão em [`SECURITY_AUDIT.md`](SECURITY_AUDIT.md).
> **Atualização de escopo:** F7 é uma Admin API JSON + front estático externo
> em `/admin`; não há `html/template` nem htmx. O front usa `textContent` e CSP.

## 1. Estado real do repositório e consequência para a suíte

**Retrato da F0:** `cmd/bot` (health check), `internal/config`,
`internal/logging`, `internal/store`, migração `0001_init` (`app_meta`), testes
de F0, Docker/compose.

**Estado após F1–F8:** WhatsApp (`whatsmeow`/fake/disabled), LLM offline/OpenAI,
domínio, orquestrador, guard, fila, debounce, pagamentos, comprovantes, Admin
API, SSE, auditoria e migrações `0001`–`0004`. Os invariantes I1–I10 foram
verificados por T1–T7; ver `SECURITY_AUDIT.md`.

**Consequência histórica:** na linha de base T0, os invariantes I1–I10 não
podiam ser verificados porque os componentes ainda não existiam. O maior risco
naquele momento era de escopo. A suíte só foi autorada depois que o sistema
completo passou a subir; testes contra APIs imaginárias produziriam falsa
confiança.

## 2. Ativos

| ID | Ativo | Impacto se comprometido |
|---|---|---|
| A1 | Telefone/JID, nome, endereço, referência, mensagens e comprovantes | Exposição de PII, fraude, assédio, LGPD |
| A2 | Cardápio, preços, carrinho, pedido, frete, estoque e reservas | Cobrança errada, venda sem estoque, prejuízo |
| A3 | Chave PIX, credenciais/sessão admin, CSRF/step-up, allowlist de saída, prompt e canário | Desvio de pagamento, tomada da conta administrativa, vazamento de instruções |
| A4 | Chave da LLM, sessão whatsmeow, segredos de ambiente | Custo, banimento, acesso à conta WhatsApp, vazamento |
| A5 | `audit_log`, aprovações humanas, tiers e bloqueios | Fraude não rastreável, bypass de controles |
| A6 | Disponibilidade, orçamento diário, fila e workers | Exaustão de custo e negação de atendimento |
| A7 | Banco SQLite/WAL, logs, backups, volume Docker, host | Vazamento ou perda de todos os dados acima |

## 3. Pontos de entrada e fronteiras de confiança

| Entrada | Confiança | Componente futuro | Ameaça principal |
|---|---|---|---|
| Texto/imagem/PDF no WhatsApp | Não confiável | messenger, debounce, guard, orchestrator | injeção, flood, mídia maliciosa |
| Nome de perfil, legenda, nome de arquivo | Não confiável | messenger, storage, adminapi | injeção indireta, path traversal, XSS |
| Resposta/tool call da LLM | Não confiável (assumir comprometida) | llm, orchestrator | tools maliciosas, preço/PIX inventados, loop |
| Admin API + front estático | Autenticado, mas conta pode ser comprometida | adminapi, domain | CSRF, XSS, IDOR, path traversal, SSE, transição proibida |
| Upload de comprovante | Não confiável | payment/storage | polyglot, executável renomeado, disco cheio |
| `.env`/variáveis de ambiente | Fronteira de segredo | config | injeção de config, exposição em logs/processo |
| SQLite/WAL e volume | Local | store | leitura/escrita indevida, permissões frouxas |
| Logs, `/metrics`, `/healthz` | Operacional | logging, metrics, main | PII, segredos, exposição de rede |
| Container/host/rede | Infra | Docker, proxy | escape, daemon, MITM, DDoS |

## 4. Atacantes e capacidades

1. **Cliente malicioso:** controla texto, mídia, nome, endereço e comprovante;
   tenta injeção, IDOR, fraude de PIX, estoque e preço.
2. **Enxame de números:** muitos tiers NOVOS para esgotar orçamento, fila e LLM.
3. **LLM comprometida ou alucinada:** obedece ao cliente, inventa valores,
   escolhe tools proibidas, vaza prompt e entra em loop.
4. **Operador comprometido/insider:** aprova pagamento indevido, altera preço,
   estoque ou área de entrega; precisa ser limitado e auditado.
5. **Atacante de rede:** alcança Admin API/health expostos, faz brute force, CSRF,
   MITM ou DDoS.
6. **Atacante de arquivo:** envia executável/polyglot, nome com `../`, NUL ou
   tamanho excessivo.
7. **Supply chain:** dependência Go, imagem Docker ou provedor LLM malicioso.
8. **Atacante local/host:** lê `.env`, banco, logs, volume ou sessão WhatsApp.

## 5. Invariantes × componentes × status real

| Invariante | Componente responsável | Status na linha de base T0 | Verificação pós-F1–F8 |
|---|---|---|---|
| I1 pagamento só com ator `human` | domain/order, payment, adminapi, audit_log | Sem implementação | **T4** |
| I2 preço/total/frete só do código | orchestrator, guard, domain | Sem implementação | **T2/T4** |
| I3 só PIX configurado e allowlist de saída | orchestrator, guard, config | Sem implementação | **T2/T5** |
| I4 canário/segredos nunca na saída | prompt builder, output guard, logging | Parcial (máscara de telefone/JID) | **T2/T5** |
| I5 isolamento entre clientes | domain, store, tools, adminapi | Sem tabelas ou tools de cliente | **T3** |
| I6 estoque ≥ 0 e reservas ≤ estoque | domain/stock, store (BEGIN IMMEDIATE) | Só primitivas de transação | **T4** |
| I7 limites de tools/resposta e single-flight | orchestrator, debounce, queue | Sem LLM, tools, fila ou debounce | **T7** |
| I8 máquina de estados e transições | domain/order, adminapi | Sem estados ou rotas | **T4** |
| I9 teto global e fatia NOVOS em R$ | guard/budget, queue | Sem orçamento ou preços | **T7** |
| I10 campos do cliente não são código | adminapi/front (textContent), storage, store, guard | Sem Admin API/uploads | **T1/T2/T5** |

**Controles reais da F0:** validação fail-closed de config; `.env` opcional com
ambiente prevalecendo; SQLite em WAL, `foreign_keys=ON`, uma conexão, transações
`BEGIN IMMEDIATE`; SQL de `app_meta` parametrizado; migrações com checksum e
rollback; máscara de telefone/JID nos logs; HTTP em loopback com somente
`/healthz`; container non-root, rootfs read-only, `cap_drop: ALL`.

**Riscos residuais já observáveis na F0 (a testar em T6/T5):**
- o arquivo do banco não é forçado a `0600`; depende de umask/volume;
- `.env` é lido do diretório atual, sem checar dono/permissões;
- não há redaction genérica de segredos/PIX/chaves, só telefone/JID;
- o health check não tem autenticação (por design) e `HTTP_ADDR` aceita
  `0.0.0.0`; a exposição depende do deploy;
- ainda não há CSP, cabeçalhos de segurança, rate limit HTTP ou auditoria;
- uma conexão SQLite serializa tudo; consulta longa pode atrasar o health check.

## 6. Riscos fora do escopo da suíte

Banimento/ToS do WhatsApp, SIM swap e takeover da conta; comprometimento da VPS,
Docker daemon, proxy ou rede; DDoS volumétrico; retenção/treino da LLM no
provedor; fraude/chargeback depois da aprovação humana; conluio do operador;
backup sem criptografia, acesso físico e LGPD/legal; mudanças do protocolo
WhatsApp; supply chain além de `govulncheck`/`staticcheck`/`gosec`.

## 7. Pré-requisitos para T1–T7

É necessário concluir F1–F8 (ou pelo menos expor os seams): `Messenger` e
FakeMessenger, `LLMClient` e FakeLLM, relógio injetável, domínio/schema
completo, estoque/reservas, guardas/orçamento/fila, orquestrador/tools,
pagamento/upload, Admin API/router/estáticos e audit_log. Sem isso, T1 não “sobe o
sistema inteiro” e T2–T6 não têm alvo legítimo.

**Estado:** pré-requisitos atendidos por F1–F8. A suíte T1–T7 foi autorada em
`securitysuite/` e executada contra o sistema real; resultados em
`SECURITY_AUDIT.md`.
