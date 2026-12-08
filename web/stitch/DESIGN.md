# Design System: Entregaí Ops

> Documento mestre para gerar telas no Google Stitch. Idioma da interface: português do Brasil. Produto: painel SaaS para operações de delivery, atendimento por WhatsApp e supervisão de um assistente de IA.

## 1. Tema visual e atmosfera

**Ops Mineral** combina a disciplina do Swiss International Style com a clareza de uma ferramenta usada durante um turno movimentado. Fundo marfim, tinta grafite, linhas finas e uma única cor de ação, azul cobalto. A interface é pragmática, confiável, atenta, direta e segura. Densidade **7/10**, variação **4/10**, movimento **2/10**: informação suficiente para decidir rapidamente, hierarquia estável e animação reservada a feedback útil. Evite decoração e alarmismo.

A primeira dobra da Visão geral deve deixar evidente, em menos de cinco segundos, quais conversas, pagamentos e incidentes pedem ação humana. Use títulos alinhados à esquerda, uma ação primária por contexto e composição assimétrica funcional: lista de conversas mais larga que a fila humana. Não há seção hero promocional, imagem inserida no título ou ilustração ornamental neste produto.

## 2. Paleta e papéis

| Token | Valor | Uso |
| --- | --- | --- |
| Marfim operacional | `#F7F6F2` | Fundo geral, consistente em todas as telas |
| Papel | `#FFFFFF` | Painéis, campos e áreas de leitura |
| Grafite | `#20252B` | Texto principal e painel escuro do Guardião |
| Ardósia | `#59636E` | Texto secundário, metadados e ícones discretos |
| Linha mineral | `#D9DDD9` | Divisórias e bordas de 1 px |
| Cobalto de ação | `#2457B8` | **Único acento**: ação primária, seleção e foco |
| Verde de confirmação | `#286B50` | Estado aprovado, entregue ou saudável; apenas semântico |
| Fundo verde | `#E8F3EC` | Superfície de status positivo |
| Âmbar de atenção | `#8B5B11` | Pendências e revisão; apenas semântico |
| Fundo âmbar | `#FBF1DB` | Superfície de pendência |
| Vermelho de bloqueio | `#A3483D` | Falha, cancelamento e bloqueio; apenas semântico |
| Fundo vermelho | `#F8E9E5` | Superfície de risco |

Os três tons de status nunca viram cores de botões principais ou ornamentos. Não depender somente de cor: todo status inclui texto e, quando útil, ícone. Mantenha contraste legível também no painel grafite, com texto `#F7F6F2` e metadados `#C5CED0`. Sem preto puro, neon, gradientes ou glows.

## 3. Tipografia e marca

- **Interface:** Geist, com fallback sans-serif. Pesos 400, 500, 600 e 700. Corpo de 16 px com entrelinha de 1,5; metadados de 14 px com 1,4. Não usar serifas.
- **Títulos:** 30–34 px na página, 20–24 px na seção e 16–18 px no painel. Entrelinha 1,15–1,3 e espaçamento de letras discretamente fechado (`-0.02em`). Hierarquia por peso e contraste, sem títulos gigantes.
- **Dados técnicos:** Geist Mono ou JetBrains Mono para IDs, horários, valores tabulares, regras, limites e métricas. Números alinhados por coluna; nunca misture fontes nos valores de uma mesma tabela.
- **Leitura:** mensagens e textos explicativos com largura de até 65 caracteres por linha quando houver espaço. Rótulos sempre explícitos; frase curta, em português claro.
- **Marca:** logotipo tipográfico “entregaí”, com o “í” em cobalto e um símbolo pequeno de rota, seta ou marcador, desenhado com traço simples. No produto, “Ops” identifica o contexto operacional.

Tom de voz direto e humano: “Pagamento aguardando seu olhar.”, “Pedido liberado para preparo.”, “Mensagem bloqueada antes de chegar ao modelo.” Não atribuir autoridade final ao chatbot. Evitar promessas vagas e termos promocionais.

## 4. Componentes e estados

- **Botões:** altura mínima 44 px, raio de 8 px, texto 600. Primário cobalto com texto branco; secundário de borda mineral; ação destrutiva com texto vermelho e confirmação. Hover escurece levemente; pressionar desloca 1 px; foco tem contorno cobalto visível de 2 px. No máximo uma ação primária por grupo.
- **Painéis:** superfícies planas com borda de 1 px, raio de 10 px e sombra mínima somente onde a elevação esclarece hierarquia. Prefira divisórias e espaço negativo a caixas repetidas. O painel Guardião usa grafite sem efeitos especiais.
- **Indicadores:** valor grande, rótulo curto, contexto em linha separada. Quatro indicadores da Visão geral podem ocupar uma grade 2 × 2 em telas médias e uma linha de quatro em telas largas; evitar uma fileira genérica de três cartões iguais.
- **Status:** pequenas etiquetas com texto e fundo semântico; “Aguardando pagamento” âmbar, “Em preparo” neutro ou azul, “Saiu para entrega” azul, “Entregue” verde, “Cancelado” vermelho. “Proteção ativa” deve ser visível sem pulsar como alerta.
- **Formulários:** rótulo acima do campo, ajuda opcional abaixo, erro específico junto ao campo. Campos com 44 px de altura, raio de 8 px e foco claro. Valores de dinheiro em R$ e vírgula decimal; horários e distâncias em formatos locais.
- **Tabelas:** cabeçalho persistente quando útil, linhas de cerca de 52 px, divisórias finas, alinhamento de valores à direita e ação contextual ao fim. No celular, cada linha vira bloco empilhado com ID, cliente, status e ação legíveis.
- **Mensagens:** diferenciar cliente, IA e operador por alinhamento, etiqueta de origem e superfície, sem depender apenas de cor. Exibir horário e estado de envio. O aviso “Conversa protegida · mensagens do cliente são tratadas como dados não confiáveis.” é discreto e persistente.
- **Carregamento, vazio e erro:** esqueletos com dimensões da lista ou tabela; estado vazio com explicação e ação relevante; erro inline com causa e próximo passo. Evitar spinner circular genérico e modais em cascata.
- **Ações críticas:** aprovação e recusa de pagamento, cancelamento e alterações de regras pedem confirmação contextual ou feedback inequívoco. Após aprovar, mostrar “Pagamento aprovado · Em preparo”. A intervenção humana pausa a IA e mostra “IA pausada ao intervir”. A confirmação pode vir de um operador ou de uma notificação PIX validada pelo sistema. Um comprovante enviado pelo cliente indica recebimento e continua pendente de verificação. A IA explica o estado e encaminha exceções para revisão humana.

## 5. Estrutura e páginas

Use grade de 12 colunas, largura máxima de 1440 px, espaçamento base de 8 px, margens de 24–32 px no desktop e 16 px no celular. A navegação lateral fixa mede aproximadamente 240 px no desktop; cabeçalho contém breadcrumb, “Loja aberta”, notificações e operador. A navegação recolhe no celular. Nenhum conteúdo se sobrepõe a outro.

| Tela | Composição e prioridades |
| --- | --- |
| **Visão geral** | “Bom trabalho, equipe.” e “Abrir conversa”; quatro indicadores (12 conversas abertas, 28 pedidos em andamento, 03 pagamentos pendentes, 07 mensagens bloqueadas); abaixo, conversas ao vivo em coluna larga e “Ações exigindo olhar” em coluna estreita. Mostrar validação de #DEL-1048 e intervenção no cancelamento. Painel “Guardião ativo” com disponibilidade 99,2%, limite vigente por perfil e 07 bloqueios hoje. |
| **Conversas** | Lista com busca, status, canal e clientes; detalhe com cabeçalho, ID, telefone, histórico e composer. Bloco de pagamento pendente para #DEL-1048, R$ 84,70, com Aprovar pagamento, Recusar e Assumir conversa. Indicar WhatsApp · Z-API ou whatsmeow. |
| **Pedidos** | Tabela de ID, cliente, itens, valor, logística, pagamento, horário e ações. Aprovar no estado pendente; “Sincronizar” secundário. Após aprovação, atualização explícita do estado. |
| **Área & frete** | Simulador de CEP e distância, resultado disponível ou fora da área, mapa **esquemático** de três raios com loja central, e regras editáveis de 3, 6 e 9 km com taxas R$ 5,90, R$ 9,90 e R$ 14,90. “Nova regra” e salvar alteração com feedback. Não insinuar precisão cartográfica real. |
| **Central de segurança** | Indicadores de sinais, bloqueios e disponibilidade; atividade recente com severidade e ação; painel escuro “Teste do guardião” com entrada e resultado “BLOQUEADO · score 92/100”; política com os limites efetivamente configurados por perfil, deduplicação e prazo de bloqueio. Teste nunca envia mensagem ao cliente ou ao modelo. |
| **Configurações** | Integrações Z-API e whatsmeow, webhook, conexão e teste; configuração do atendente virtual e política de segurança. Credenciais nunca aparecem na interface. |

## 6. Responsividade, acessibilidade e movimento

- **Até 767 px:** uma coluna, menu recolhível, listas no lugar de tabelas largas e detalhe de conversa em tela dedicada. Sem rolagem horizontal. Ações críticas ficam acessíveis sem disputar espaço com o campo de resposta.
- **768–1199 px:** navegação compactável e grade adaptada; listas e painel lateral podem virar sequência vertical. **1200 px ou mais:** priorizar visão simultânea da fila e do contexto.
- Alvos de toque de pelo menos 44 × 44 px; foco visível, ordem de tabulação previsível, rótulos acessíveis e feedback anunciado para alterações importantes. Texto de corpo preferencialmente 16 px, nunca menor que 14 px.
- Transições rápidas de 120–180 ms em opacidade e transformação. Entrada de listas pode usar atraso discreto de 20–30 ms por item, limitada para não atrasar a leitura. Sem movimento contínuo em alertas, métricas ou status. Respeitar `prefers-reduced-motion`; atualização de dados não deve deslocar o foco ou a posição da leitura.
- Para feedback tátil, um deslocamento de 1 px no pressionar basta. Animar apenas `transform` e `opacity`; evitar animações de dimensões ou posição de layout.

## 7. Regras proibidas

Não usar emojis, Inter, serifa genérica, preto puro, roxo/neon, glows, gradientes exuberantes, glassmorphism, 3D, sombras fortes, cursor personalizado, cards excessivos, hero centralizado, três cards iguais como padrão, gráficos complexos, fotos decorativas, nomes genéricos de exemplo, números fictícios excessivamente perfeitos, texto de preenchimento ou frases como “Eleve sua operação”. Não sobrepor conteúdo. Não mostrar credenciais, afirmar que uma mensagem suspeita chegou ao modelo, nem apresentar o assistente de IA como aprovador final de pagamentos.

## 8. Estados operacionais derivados da arquitetura

Use estes estados quando o serviço correspondente estiver integrado. O documento descreve a interface do produto completo. Na fase de fundação, o gateway e o handler de teste são os únicos fluxos operacionais previstos. Identifique as telas e estados futuros como demonstração em protótipos.

| Contexto | Informação para o operador |
| --- | --- |
| **Pagamento PIX** | Mostrar “Aguardando pagamento”, “Comprovante recebido”, “Pagamento confirmado” e, separadamente, o estado logístico “Em preparo”. Identificar a origem da confirmação como “PIX verificado” ou “Aprovado por operador”. Valor divergente ou pagamento duplicado entra na fila humana. Na aprovação manual, registrar operador, horário e pedido. |
| **Área & frete** | Aceitar consulta por bairro ou CEP conforme as regras cadastradas. Exibir regra aplicada, taxa e prazo. Quando a loja adotar regras por raio, manter o mapa esquemático como referência visual. Mostrar o registro de edição e o estado ativo de cada regra. |
| **WhatsApp** | Distinguir “Conectado”, “Aguardando pareamento” e “Desconectado”, com horário da última atualização. Usar a grafia **whatsmeow** e manter Z-API como opção quando disponível. |
| **Fila e orçamento** | Distinguir fila sob pressão, orçamento perto do teto e atendimento em modo degradado. Quando o sistema usar uma resposta estática, mostrar “Atendimento automático temporariamente limitado” e indicar o encaminhamento humano. Exibir o horário da última leitura das métricas. |
| **Proteção de entrada** | Diferenciar duplicatas ignoradas, rajadas agrupadas, mensagens limitadas e bloqueios temporários. Em eventos de segurança, mascarar o remetente e exibir motivo, ação e prazo quando houver. Mostrar os limites vigentes para Novo, Conhecido e Lista de permissões conforme os dados do serviço. |

Valores e decisões de preço, frete, pagamento e elegibilidade vêm das regras do sistema ou das ações autorizadas de operadores. Na conversa, diferencie fatos confirmados de mensagens redigidas pela IA. Em telas de demonstração, use dados fictícios claramente identificados.

## 9. Instrução para geração no Stitch

Gere as seis páginas em alta fidelidade usando este sistema como fonte única. Reaproveite navegação, cabeçalho, status, tipografia e espaçamentos. Preserve os exemplos e microtextos operacionais acima, inclusive estados de atenção, sucesso, erro, vazio e tela pequena. Priorize decisões rápidas, legibilidade e segurança visível em vez de decoração.
