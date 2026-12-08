# Stitch v2 — referência visual

Telas exportadas do projeto Stitch **Entregaí Ops Delivery System (v2 Fork)** —
`projects/696457225125733983`.

Cada tela tem o HTML original (`*.html`, protótipo com Tailwind CDN e dados de
demonstração em `localStorage`) e o screenshot (`*.png`, 1440 × 1024).

| Arquivo | Tela | Screen ID |
| --- | --- | --- |
| `07-visao-geral.html` | Visão geral (v2) | `de0d42f37cf04b6e83a852f745bde933` |
| `05-conversas.html` | Conversas (v2) | `ea7caeeeeaed4e9097e3131f98ef865d` |
| `03-pedidos.html` | Pedidos (v2) | `b8144611bd884b73b898c5a8795aeb25` |
| `06-areas-raios-km.html` | Área & frete · 1. Raios (km) | `bd5482fd6a4244f98ff6fbd79a434350` |
| `04-areas-desenhar-bloquear.html` | Área & frete · 2. Desenhar & Bloquear | `3987c1cee76a4ccfb11dab8403596c07` |
| `01-areas-bairros-cep-3.html` | Área & frete · 3. Bairros / CEP | `9cdaf23cf6f04151a95b099d077bbfe8` |
| `02-configuracoes-seguranca.html` | Configurações & Segurança (v2) | `ac95c73d4d504009b7757a98f2c0e821` |
| `DESIGN.md` | DESIGN.md — Ops Mineral v2 | `1964424272031910092` |

## O que muda em relação ao painel atual

- Navegação consolidada em **5 destinos**: `Visão geral`, `Conversas`, `Pedidos`,
  `Área & frete`, `Configurações` (Segurança passa a ser uma aba).
- **Visão geral** deixa de duplicar a lista de conversas: fila única
  `Ações exigindo olhar` + `Andamento da cozinha` + `Guardião ativo`.
- **Conversas** ganha painel de contexto em três colunas e ações
  `Assumir conversa` / `Resolver`.
- **Pedidos** ganha barra com abas rápidas (`Todos`, `A conferir`, `Em preparo`),
  busca, sincronização e filtros de pagamento/entrega.
- **Configurações** absorve `Integração WhatsApp`, `Atendente virtual & Cardápio`
  e `Segurança & Guardião`.
- **Área & frete** propõe um simulador com mapa esquemático e três modos:
  raios, desenho de polígonos e bairros/CEP.

> O HTML desta pasta é um protótipo visual exportado do Stitch (usa Tailwind CDN,
> `<style>`/`<script>` inline e `localStorage`). Não deve ser servido diretamente
> em produção — as páginas reais em `web/*.html` e `web/assets/*.js` consomem a Admin API
> sob CSP estrita.
