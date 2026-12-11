# Catálogo técnico do projeto Entregaí Ops

**Pasta analisada:** `C:\Users\Admin\Documents\Projeto Padrão`  
**Data da análise:** 9 de dezembro de 2026  
**Escopo:** arquivos do projeto, documentação, configuração, histórico Git, resultados locais de testes e estrutura do painel web. Valores do `.env` não foram lidos nem reproduzidos.

## Identidade e finalidade

O projeto se chama **Entregaí Ops**. É um backend de delivery por WhatsApp com atendimento assistido por IA, catálogo, estoque, carrinho, cálculo de frete, checkout PIX com análise humana, painel operacional e Admin API JSON.

O cliente final usa o WhatsApp. O operador usa uma SPA estática em `/admin/`, servida pelo próprio binário Go. O backend calcula preços, fretes, estoque, estados e pagamentos. A LLM conversa e escolhe ferramentas, mas não é a fonte de verdade comercial.

A implementação é um monólito Go com SQLite em modo WAL. O transporte de mensagens pode ser `whatsmeow`, `fake` ou `disabled`. O provedor de IA pode operar offline ou em modo compatível com OpenAI.

## Inventário físico

Fora do diretório `.git`, o projeto contém **221 arquivos**, somando aproximadamente **8,1 MB**. O diretório `.git` contém cerca de 410 arquivos internos do Git. Os principais volumes são:

| Área | Arquivos | Tamanho aproximado | Conteúdo |
|---|---:|---:|---|
| `internal/` | 105 | 706 KB | regras de negócio, API, persistência e integrações |
| `web/` | 66 | 6,75 MB | painel, protótipos, scripts, CSS, imagens e fontes |
| `securitysuite/` | 9 | 71 KB | suíte de segurança T1–T7 |
| `testresults/` | 14 | 335 KB | relatórios gerados da suíte de chat |
| `cmd/` | 5 | 25 KB | executáveis `bot` e `seed` |
| `docs/` | 4 | 42 KB | contrato do front, ameaças, auditoria e exemplos HTTP |
| `api/` | 2 | 69 KB | OpenAPI embutido e código de embed |
| `chatsuite/` | 2 | 39 KB | suíte funcional do chat |
| `internal/store/migrations/` | 8 | 24 KB | migrações SQL numeradas |

As extensões mais frequentes são `.go` com 116 arquivos, `.html` com 22, `.png` com 15, `.json` com 14, `.js` com 12, `.md` com 9 e `.sql` com 8.

## Arquivos de raiz

- `README.md`: documentação principal, operação, configuração, API, segurança e limitações.
- `go.mod` e `go.sum`: módulo Go `deliverybot`, com Go 1.26.0 declarado.
- `Makefile`: build, seed, execução local, testes, vet, formatação, OpenAPI e Docker.
- `Dockerfile`: build multiestágio, binários estáticos sem CGO, runtime Alpine e usuário não privilegiado.
- `docker-compose.yml`: serviço único `bot`, volume nomeado para `/data`, rootfs somente leitura e porta local `127.0.0.1:8080`.
- `.env.example`: modelo de configuração.
- `.env`: configuração local presente e ignorada pelo Git. Contém chaves de configuração sensíveis; seus valores não foram incluídos neste catálogo.
- `.gitignore`: exclui segredos, bancos, sessão WhatsApp, uploads, relatórios, binários e artefatos de ferramentas.
- `.dockerignore`: reduz o contexto enviado ao build Docker.
- `LICENSE`: licença proprietária, com todos os direitos reservados.
- `Start-Tunnel.ps1` e `Stop-Tunnel.ps1`: scripts Windows para abrir e fechar um Cloudflare Quick Tunnel.

## Organização do backend

### Pontos de entrada

- `cmd/bot/main.go`: inicializa configuração, logging, SQLite, migrações, messenger, LLM, orquestrador, API HTTP, tarefas periódicas e encerramento gracioso.
- `cmd/bot/llm_runtime.go`: seleção da configuração dinâmica de LLM armazenada no banco.
- `cmd/seed/main.go`: cria o banco e popula dados de demonstração.
- `api/embed.go`: embute `openapi.yaml` no binário.
- `web/embed.go`: embute HTML e assets do painel quando `WEB_EMBED=true`.

### Pacotes internos

- `internal/adminapi/`: rotas JSON, autenticação, RBAC, CSRF, step-up, SSE, idempotência, ETag, auditoria, métricas, arquivos estáticos e OpenAPI.
- `internal/auth/`: Argon2id, tokens, sessões e validação de e-mail.
- `internal/config/`: parser de ambiente e `.env`, validação fail-closed e limites operacionais.
- `internal/debounce/`: agrupamento de mensagens rápidas do mesmo número.
- `internal/domain/`: tipos, dinheiro, estados, horários, sanitização e regras de entrega.
- `internal/geocoding/`: consulta limitada ao Nominatim/OpenStreetMap.
- `internal/guard/`: rate limit, strikes, bloqueios, orçamento, anti-injection e validação de saída.
- `internal/llm/`: interface de provider, provider offline, provider compatível com OpenAI e seleção dinâmica.
- `internal/logging/`: logging com `slog` e mascaramento de telefone/JID.
- `internal/messenger/`: interface do transporte, implementação `whatsmeow`, transporte fake e modo desabilitado.
- `internal/metrics/`: documentação do agregado de métricas.
- `internal/notify/`: eventos internos publicados no hub SSE.
- `internal/orchestrator/`: ciclo de atendimento, intents, tools, checkout, recibos e notificações.
- `internal/queue/`: fila prioritária com workers e capacidade limitada.
- `internal/secrets/`: cofre local para cifragem de configurações sensíveis.
- `internal/store/`: conexão SQLite, migrações, repositórios de clientes, catálogo, carrinho, pedidos, entrega, usuários e estatísticas.
- `internal/testreport/`: formato e gravação dos relatórios da suíte de chat.
- `internal/text/`: normalização e fuzzy matching.

## Persistência e modelo de dados

O banco é SQLite puro em Go por meio de `modernc.org/sqlite`. As migrações são embutidas, numeradas e verificadas por checksum.

As tabelas observadas nas oito migrações incluem:

- `app_meta` para metadados e controle de migração.
- `users`, `sessions` e `login_attempts` para acesso administrativo.
- `customers`, `conversations`, `messages` e `processed_messages` para atendimento.
- `blocks`, `audit_log`, `llm_usage` e `daily_budget` para controle e auditoria.
- `categories`, `items`, `item_aliases`, `item_extras` e `stock_movements` para catálogo.
- `delivery_areas`, `delivery_area_versions`, `delivery_bands`, `delivery_polygons` e `delivery_config` para cobertura e frete.
- `store_settings` e `llm_provider_config` para configurações da loja e da IA.
- `carts`, `cart_items`, `checkout_sessions`, `orders`, `order_items`, `reservations`, `receipts` e `payments` para compra e pagamento.

Há índices para consultas por cliente, estado, data, estoque, conversa, pagamentos, áreas e auditoria. A migração de pagamentos também cria um trigger que impede aprovação sem revisor humano.

## API e integrações

A especificação normativa está em `api/openapi.yaml`. O contrato detalhado do painel está em `docs/FRONTEND_CONTRACT.md`.

As famílias de rotas observadas são:

- saúde e versão: `/healthz`, `/readyz`, `/version`;
- autenticação: `/api/auth/*`;
- sistema e WhatsApp: `/api/system/*`;
- eventos em tempo real: `/api/events` via SSE;
- pedidos: `/api/orders`;
- pagamentos e comprovantes: `/api/payments`;
- conversas e mensagens: `/api/conversations`;
- catálogo e estoque: `/api/catalog/*`;
- áreas, faixas, polígonos e cotação de entrega: `/api/delivery-*`;
- configurações: `/api/settings`;
- clientes, tiers e bloqueios: `/api/customers` e `/api/blocks`;
- métricas: `/api/metrics/*`;
- resultados de testes: `/api/tests/runs`;
- segurança: `/api/security/guard-check`;
- auditoria: `/api/audit`;
- usuários: `/api/users`.

O contrato usa respostas `{data: ...}` para sucesso e `{code, message, details}` para erros. Dinheiro é representado em centavos e em texto BRL. Listas usam cursor. Mutações suportam `Idempotency-Key`; recursos versionados usam ETag e `If-Match`.

O SSE mantém buffer de eventos, heartbeat e reconexão por `Last-Event-ID`. O painel deve ressincronizar os dados via REST após reconectar.

Integrações externas observadas:

- WhatsApp por `go.mau.fi/whatsmeow`, com aviso explícito de risco de banimento por uso de cliente não oficial.
- LLM offline ou API compatível com OpenAI.
- Nominatim/OpenStreetMap para geocodificação, com cache e limite de consultas.
- Cloudflare Quick Tunnel nos scripts Windows de compartilhamento temporário.

## Painel web

A aplicação real fica em `web/` e é servida na mesma origem da API. O painel usa HTML, JavaScript e CSS locais, sem Node obrigatório e sem CDN em produção.

Páginas reais:

- `login.html`: login, sessão, CSRF e retorno seguro.
- `index.html`: visão geral, KPIs, fila, cozinha e Guardião.
- `atendimento.html`: dashboard de mensagens, IA, equipe, pedidos, receita, itens e consumo de IA.
- `conversas.html`: fila, chat, contexto, modo IA/humano, resolução e pagamentos.
- `pedidos.html`: lista, filtros, abas, busca e detalhes.
- `area-frete.html`: mapa, bairros/CEP, raios, polígonos e simulador.
- `configuracoes.html`: WhatsApp, atendente virtual, cardápio e segurança.
- `testes.html`: resultados da suíte de chat.
- `seguranca.html`: redirecionamento para a aba de segurança.

`assets/core.js` centraliza sessão, CSRF, step-up, fetch, SSE, toasts, modais e formatação. Os módulos `page-*.js` inicializam cada página. O mapa usa Leaflet local e assets de mapa locais. Fontes Geist, Geist Mono e Material Symbols estão em `web/assets/fonts/`.

`web/stitch/` e `web/stitch-v2/` são referências visuais exportadas do Stitch. Os HTMLs de Stitch usam Tailwind CDN, estilos ou scripts inline e `localStorage`; não devem ser servidos diretamente em produção. As páginas reais usam CSS local, dados da Admin API e CSP estrita.

## Segurança implementada

Os controles documentados e visíveis no código incluem:

- Argon2id para senhas.
- Cookie de sessão HttpOnly e SameSite Strict.
- CSRF obrigatório em mutações.
- RBAC com `operator` e `admin`.
- Step-up para ações sensíveis.
- Rate limit de login e API.
- Lockout após falhas de login.
- Auditoria de ações sensíveis com ator, IP, user agent e antes/depois.
- Idempotência para impedir duplicação de mutações.
- ETag e controle otimista de versão.
- CSP estrita, sem CDN e sem scripts inline no painel de produção.
- Validação de comprovantes por magic bytes, tamanho, hash e ID de pagamento.
- Bloqueio de path traversal no armazenamento de comprovantes.
- Preços, fretes, estoque e estados calculados server-side.
- Trigger SQLite para impedir pagamento aprovado sem revisor.
- Fila, debounce, strikes, bloqueios e limites de tools, mensagens e respostas.
- Container non-root, rootfs read-only, `no-new-privileges` e `cap_drop: ALL`.

A auditoria `docs/SECURITY_AUDIT.md` registra 27 testes T1–T7 como aprovados em sua execução documentada de 5 de dezembro de 2026. Essa auditoria é automatizada e local; não é pentest externo nem auditoria de infraestrutura.

## Testes e resultados locais

Suítes presentes:

- testes unitários e de integração espalhados pelos pacotes Go;
- `chatsuite/`: fluxo de saudação, catálogo, carrinho, contexto, tools, guard, orçamento, prompt injection e handoff humano;
- `securitysuite/`: boot, configuração, injeção, autenticação, dinheiro, estoque, segredos, comprovantes e limites.

`testresults/index.json` registra como execução mais recente o modo mock de 9 de dezembro de 2026, com **17 cenários: 16 aprovados, 0 falhos e 1 não executado**. Há também uma execução anterior em modo `mock+real` com **16 aprovados e 1 falha**.

A verificação foi tentada com `go test ./...`, mas este ambiente não possui o executável `go` disponível no PATH. Portanto, os resultados acima são históricos e armazenados no projeto; não foram reexecutados nesta análise.

## Estado do Git

O repositório está na branch `main`, alinhado com `origin/main`, cujo remoto é `https://github.com/Matheus-dot-V/entregai-ops.git`.

O histórico visível tem dois commits principais:

- `bcfa0bb`: adição da licença proprietária.
- `eff37ad`: commit inicial do Entregaí Ops.

O working tree possui alterações locais e arquivos não rastreados. Entre os itens modificados estão `README.md`, `Makefile`, `docker-compose.yml`, `api/openapi.yaml`, `cmd/bot/main.go`, partes de `internal/adminapi`, `internal/config`, `internal/store` e várias páginas do painel. Entre os novos estão `Start-Tunnel.ps1`, `Stop-Tunnel.ps1`, `chatsuite/`, `internal/testreport/`, arquivos da página de atendimento e da página de testes.

O `.env` não aparece no status por estar ignorado, como esperado. Antes de um commit ou compartilhamento, vale revisar se nenhum segredo foi incluído em arquivos rastreados.

## Pontos de atenção

1. **Go ausente no ambiente atual.** A análise estática foi concluída, mas build, testes, vet, formatação e execução local precisam de uma máquina com Go 1.26 ou superior.
2. **Diferença entre documentação e estado verificável.** O README e a auditoria afirmam que `go test`, `go test -race`, `go vet` e outras verificações passaram; essa análise não conseguiu repetir esses comandos.
3. **`.env` contém configuração sensível local.** Ele está ignorado pelo Git, mas deve permanecer protegido no host e nos backups.
4. **Credenciais de demonstração aparecem na documentação de início rápido.** Elas devem ser trocadas antes de qualquer exposição do painel.
5. **WhatsApp não oficial.** O uso de `whatsmeow` pode violar os termos da plataforma e causar banimento do número.
6. **Health checks e versão são públicos.** A exposição deve ficar limitada a loopback ou a um proxy restritivo.
7. **Permissões de banco e `.env`.** O processo documenta a necessidade de proteção, mas a aplicação depende do sistema de arquivos e do volume para aplicar permissões.
8. **Single-instance.** SQLite, fila e sessão do WhatsApp não suportam escala horizontal compartilhando o mesmo volume.
9. **Produção exige TLS.** O Compose local usa `COOKIE_SECURE=false`; em produção deve haver TLS e `COOKIE_SECURE=true`.
10. **Dependências e imagem Docker.** A auditoria registra `govulncheck` sem vulnerabilidades conhecidas, mas dependências, imagem base e cadeia de supply chain precisam de revisão periódica.

## Conclusão técnica

O projeto está organizado como um produto vertical completo, com backend, painel, contrato de API, persistência, segurança, dados de teste e operação Docker no mesmo repositório. A arquitetura privilegia uma única instância, SQLite e regras de negócio server-side. O principal trabalho pendente para uma validação operacional independente é disponibilizar Go 1.26+ neste ambiente e executar `go test ./...`, `go vet ./...`, `gofmt -l` e, quando houver GCC, `go test -race ./...`.
