# Painel Ops

Painel operacional estático servido pelo próprio binário em `/admin/`. O visual
segue os tokens Ops Mineral exportados do Stitch (originais em `stitch/`), mas
todo o conteúdo é preenchido pela Admin API — não há dados mock embutidos.

## Páginas

O painel v2 tem sete destinos na navegação. Segurança virou uma aba de
Configurações; `seguranca.html` existe apenas como redirecionamento.

| Arquivo | Módulo | Conteúdo |
| --- | --- | --- |
| `login.html` | `assets/core.js` | login, sessão e retorno seguro |
| `index.html` | `assets/page-overview.js` | KPIs, fila de ações, andamento da cozinha e Guardião |
| `atendimento.html` | `assets/page-atendimento.js` | dashboard de atendimento com gráficos SVG de mensagens, modos, pedidos, receita, itens e IA |
| `conversas.html` | `assets/page-conversations.js` | fila, chat, contexto, modo IA/humano, resolver e pagamentos |
| `pedidos.html` | `assets/page-orders.js` | abas, busca, filtros de pagamento/entrega, tabela/lista e detalhe |
| `area-frete.html` | `assets/page-areas.js` | raios por distância, desenho de polígonos, bairros/CEP, simulador e mapa |
| `configuracoes.html` | `assets/page-settings.js` | abas WhatsApp, atendente virtual/cardápio e segurança embutida |
| `testes.html` | `assets/page-tests.js` | relatórios do suíte do chat (passou/falhou/não executado) |
| `seguranca.html` | — | redireciona para `configuracoes.html?aba=seguranca` |

`assets/core.js` concentra sessão, CSRF, step-up, fetch, SSE, toasts, modais,
formatação e preenchimento do shell. Cada página registra `window.OpsPage.init`;
o painel de segurança embutido registra `window.OpsSecurityPanel.init`.

## CSS

O CSS é compilado localmente com Tailwind 3.4.17 standalone (sem CDN e sem
Node). A entrada e os tokens ficam em `tailwind.input.css` e
`tailwind.config.js`:

```bash
cd web
tailwindcss -c tailwind.config.js -i tailwind.input.css -o assets/app.css --minify
```

As fontes Geist, Geist Mono e Material Symbols estão em `assets/fonts/` e são
declaradas em `assets/fonts.css`. O mapa usa tiles oficiais do OpenStreetMap e
Nominatim para geocodificação. `assets/map.css` isola a camada do Leaflet para
que seus panes não ultrapassem os modais da interface.

## CSP e segurança

As páginas não usam `<style>`, `style=`, `<script>` inline nem handlers `on*`.
A CSP padrão (`strict`) bloqueia `<style>`, `script` inline e CDNs, liberando
apenas tiles do OpenStreetMap e geocodificação Nominatim para o mapa de
`Área & frete`. Nessa página, `Referrer-Policy` permite enviar somente a origem
ao servidor de tiles, conforme a política de uso do OpenStreetMap:

```text
default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none';
object-src 'none'; img-src 'self' data: https://tile.openstreetmap.org;
style-src 'self'; script-src 'self'; font-src 'self';
connect-src 'self' https://nominatim.openstreetmap.org; manifest-src 'self'; worker-src 'self'
```

`FRONT_CSP_MODE=stitch-dev` existe apenas para comparar os HTMLs originais do
Stitch durante o desenvolvimento; em produção use `strict`.

## Desenvolvimento

Com `WEB_EMBED=false`, o binário serve os arquivos de `WEB_DIR` (padrão `./web`)
sem precisar recompilar. Com `WEB_EMBED=true`, `web/embed.go` embute `*.html` e
`assets/` no binário; nesse caso, rebuild da imagem após alterar o painel.
