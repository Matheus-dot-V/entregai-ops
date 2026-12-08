---
version: v2-fork
name: Entregaí Ops
description: Ops Mineral v2 — Sistema unificado e simplificado para equipes de delivery no WhatsApp.
colors:
  canvas: "#F7F6F2"
  surface: "#FFFFFF"
  ink: "#20252B"
  muted: "#59636E"
  divider: "#D9DDD9"
  outline: "#748087"
  primary: "#2457B8"
  primary-hover: "#1E499D"
  primary-pressed: "#1B4087"
  primary-soft: "#EAF0FB"
  success: "#286B50"
  success-soft: "#E8F3EC"
  attention: "#8B5B11"
  attention-soft: "#FBF1DB"
  danger: "#A3483D"
  danger-soft: "#F8E9E5"
  inverse-muted: "#C5CED0"
  inverse-accent: "#B5CCFF"
---

# Entregaí Ops · Ops Mineral (v2 Simplificado)

## Overview

Durante o turno, o operador precisa localizar uma pendência, entender o motivo e agir sobre o pedido certo em até cinco segundos. No v2, a arquitetura foi simplificada de 6 páginas desktop + 3 mobile duplicadas para **5 telas 100% responsivas** (`Visão geral`, `Conversas`, `Pedidos`, `Área & frete`, `Configurações & Segurança`), eliminando sobreposição entre listas e centralizando os controles de demonstração no chip **Demonstração** do cabeçalho.

A identidade Ops Mineral mantém o fundo marfim (`#F7F6F2`), superfícies em papel branco (`#FFFFFF`), tipografia grafite (`#20252B`), cobalto (`#2457B8`) reservado para a ação principal de cada grupo e `Geist Mono` para IDs, horários e valores tabulares.

## Architecture & Simplifications (v2)

1. **Fonte única responsiva (1440 px → 390 px):** Cada tela adapta-se nativamente para mobile sem duplicar HTMLs ou quebrar paridade de filtros e ações.
2. **Navegação enxuta em 5 destinos:** `Visão geral`, `Conversas`, `Pedidos`, `Área & frete` e `Configurações` (que reúne `WhatsApp`, `Atendente virtual` e `Segurança / Guardião` em abas, evitando fragmentar a operação).
3. **Visão geral sem duplicidade:** Exibe a fila única `Ações exigindo olhar` (priorizada por espera humana) junto à saúde do turno (`Loja`, `WhatsApp`, `Guardião`) e aos 4 KPIs clicáveis.
4. **Modo Demonstração centralizado:** Simulações (`Nova msg de João`, `Cozinha: iniciar preparo`, `WhatsApp desconectado`, `Erro de sincronização`, `Orçamento IA esgotado`, `Reiniciar turno`) ficam acessíveis pelo chip **Demonstração** no cabeçalho, sem poluir a barra de operação.
5. **Fluxos operacionais completos:** Conferência de Pix com prévia de comprovante e recusa/complemento para todos os pedidos pendentes; modal compartilhado de decisão de cancelamento (`#DEL-1045`); avanço logístico de pedidos; simulador de frete funcional tanto em `Raio da loja` quanto em `CEP ou bairro`; e revisão/desbloqueio de incidentes do Guardião com deduplicação e lista de permissões configuráveis.

## Colors & Typography

- `canvas`: `#F7F6F2` | `surface`: `#FFFFFF` | `ink`: `#20252B` | `muted`: `#59636E` | `divider`: `#D9DDD9` | `outline`: `#748087`
- `primary`: `#2457B8` | `success`: `#286B50` (`#E8F3EC`) | `attention`: `#8B5B11` (`#FBF1DB`) | `danger`: `#A3483D` (`#F8E9E5`)
- Fontes: `Geist` para interface e `Geist Mono` para códigos, valores (`R$ 84,70`), horários (`19h42`) e contadores. Tamanho mínimo de leitura `14px` em metadados e etiquetas, área de toque mínima `44 × 44 px` e contraste mínimo 4,5:1.
