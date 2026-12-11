"use strict";

/* Dashboard de atendimento: lê as métricas da operação e desenha gráficos SVG. */
window.OpsPage = (() => {
  const { $, $$, esc, api, dateTime, relative, timeOnly, toast, errorText, money, initials, phoneBR } = Ops;

  const C = {
    primary: "#2457B8",
    success: "#286B50",
    attention: "#8B5B11",
    danger: "#A3483D",
    muted: "#59636E",
    soft: "#B5CCFF",
    grid: "#E7E5DF",
    ink: "#20252B",
  };

  const state = { days: 30, loading: false };

  const fmtInt = (n) => Number(n || 0).toLocaleString("pt-BR");
  const sum = (values) => (values || []).reduce((acc, v) => acc + Number(v || 0), 0);

  function shortNum(value) {
    const v = Number(value || 0);
    const abs = Math.abs(v);
    if (abs >= 1e6) return `${(v / 1e6).toLocaleString("pt-BR", { maximumFractionDigits: 1 })} mi`;
    if (abs >= 1e3) return `${(v / 1e3).toLocaleString("pt-BR", { maximumFractionDigits: 1 })} mil`;
    return fmtInt(Math.round(v));
  }

  function niceMax(value) {
    if (!Number.isFinite(value) || value <= 0) return 1;
    const exp = 10 ** Math.floor(Math.log10(value));
    const factor = value / exp;
    const nice = factor <= 1 ? 1 : factor <= 2 ? 2 : factor <= 5 ? 5 : 10;
    return nice * exp;
  }

  function utcDays(fromISO, toISO) {
    const start = new Date(fromISO || Date.now());
    const end = new Date(toISO || Date.now());
    if (Number.isNaN(start.getTime()) || Number.isNaN(end.getTime())) return [];
    start.setUTCHours(0, 0, 0, 0);
    end.setUTCHours(0, 0, 0, 0);
    const out = [];
    for (let cursor = start.getTime(); cursor <= end.getTime(); cursor += 86400000) {
      out.push(new Date(cursor).toISOString().slice(0, 10));
    }
    return out;
  }

  function valuesFor(days, points) {
    const map = new Map((points || []).map((p) => [p.day, Number(p.value || 0)]));
    return days.map((day) => map.get(day) || 0);
  }

  const dayLabel = (day) => `${day.slice(8, 10)}/${day.slice(5, 7)}`;

  function text(x, y, content, opts = {}) {
    const anchor = opts.anchor || "start";
    const size = opts.size || 10;
    const fill = opts.fill || C.muted;
    const weight = opts.weight ? ` font-weight="${opts.weight}"` : "";
    const cls = opts.mono ? ' class="font-data"' : "";
    return `<text x="${x}" y="${y}" text-anchor="${anchor}" font-size="${size}" fill="${fill}"${weight}${cls}>${esc(content)}</text>`;
  }

  function frame(w, h, body, label) {
    return `<svg viewBox="0 0 ${w} ${h}" width="100%" role="img" aria-label="${esc(label)}" preserveAspectRatio="xMidYMid meet">${body}</svg>`;
  }

  function lineChart(days, series, label) {
    const W = 760;
    const H = 230;
    const m = { l: 44, r: 14, t: 12, b: 28 };
    const plotW = W - m.l - m.r;
    const plotH = H - m.t - m.b;
    const max = niceMax(Math.max(1, ...series.flatMap((s) => s.values)));
    const n = days.length;
    const x = (i) => m.l + (n <= 1 ? plotW / 2 : (i / (n - 1)) * plotW);
    const y = (v) => m.t + (1 - v / max) * plotH;

    let body = "";
    for (let t = 0; t <= 4; t += 1) {
      const value = (max * t) / 4;
      const yy = y(value);
      body += `<line x1="${m.l}" y1="${yy}" x2="${W - m.r}" y2="${yy}" stroke="${C.grid}" stroke-width="1"/>`;
      body += text(m.l - 8, yy + 3, shortNum(value), { anchor: "end", mono: true });
    }

    const step = Math.max(1, Math.ceil(n / 7));
    days.forEach((day, i) => {
      if (i % step !== 0 && i !== n - 1) return;
      body += text(x(i), H - 8, dayLabel(day), { anchor: "middle", mono: true });
    });

    series.forEach((s) => {
      const points = s.values.map((v, i) => [x(i), y(v)]);
      const path = points.map((p, i) => `${i === 0 ? "M" : "L"}${p[0].toFixed(1)} ${p[1].toFixed(1)}`).join(" ");
      const area = `${path} L${x(n - 1).toFixed(1)} ${y(0).toFixed(1)} L${x(0).toFixed(1)} ${y(0).toFixed(1)} Z`;
      body += `<path d="${area}" fill="${s.color}" fill-opacity="0.10"/>`;
      body += `<path d="${path}" fill="none" stroke="${s.color}" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"/>`;
      if (n <= 31) {
        points.forEach((p, i) => {
          body += `<circle cx="${p[0].toFixed(1)}" cy="${p[1].toFixed(1)}" r="2.4" fill="${s.color}"><title>${esc(`${dayLabel(days[i])}: ${fmtInt(s.values[i])} ${s.name.toLowerCase()}`)}</title></circle>`;
        });
      }
    });

    return frame(W, H, body, label);
  }

  function barLineChart(days, bars, line, label) {
    const W = 760;
    const H = 250;
    const m = { l: 44, r: 62, t: 12, b: 28 };
    const plotW = W - m.l - m.r;
    const plotH = H - m.t - m.b;
    const maxBars = niceMax(Math.max(1, ...bars.values));
    const maxLine = niceMax(Math.max(1, ...line.values));
    const n = days.length;
    const band = plotW / Math.max(1, n);
    const barW = Math.max(3, Math.min(26, band * 0.48));
    const yBars = (v) => m.t + (1 - v / maxBars) * plotH;
    const yLine = (v) => m.t + (1 - v / maxLine) * plotH;

    let body = "";
    for (let t = 0; t <= 4; t += 1) {
      const value = (maxBars * t) / 4;
      const yy = yBars(value);
      body += `<line x1="${m.l}" y1="${yy}" x2="${W - m.r}" y2="${yy}" stroke="${C.grid}" stroke-width="1"/>`;
      body += text(m.l - 8, yy + 3, shortNum(value), { anchor: "end", mono: true });
      body += text(W - m.r + 8, yy + 3, `R$ ${shortNum((maxLine * t) / 4 / 100)}`, { anchor: "start", mono: true });
    }

    days.forEach((day, i) => {
      const value = bars.values[i];
      const bx = m.l + band * i + (band - barW) / 2;
      const by = yBars(value);
      const height = Math.max(value > 0 ? 2 : 0, yBars(0) - by);
      body += `<rect x="${bx.toFixed(1)}" y="${by.toFixed(1)}" width="${barW.toFixed(1)}" height="${height.toFixed(1)}" rx="2" fill="${bars.color}"><title>${esc(`${dayLabel(day)}: ${fmtInt(value)} pedidos`)}</title></rect>`;
    });

    const points = line.values.map((v, i) => [m.l + band * i + band / 2, yLine(v)]);
    const path = points.map((p, i) => `${i === 0 ? "M" : "L"}${p[0].toFixed(1)} ${p[1].toFixed(1)}`).join(" ");
    body += `<path d="${path}" fill="none" stroke="${line.color}" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"/>`;
    if (n <= 31) {
      points.forEach((p, i) => {
        body += `<circle cx="${p[0].toFixed(1)}" cy="${p[1].toFixed(1)}" r="2.4" fill="${line.color}"><title>${esc(`${dayLabel(days[i])}: ${money(line.values[i])} confirmados`)}</title></circle>`;
      });
    }

    const step = Math.max(1, Math.ceil(n / 7));
    days.forEach((day, i) => {
      if (i % step !== 0 && i !== n - 1) return;
      body += text(m.l + band * i + band / 2, H - 8, dayLabel(day), { anchor: "middle", mono: true });
    });

    return frame(W, H, body, label);
  }

  function barChart(days, values, color, label) {
    const W = 520;
    const H = 160;
    const m = { l: 34, r: 10, t: 10, b: 26 };
    const plotW = W - m.l - m.r;
    const plotH = H - m.t - m.b;
    const max = niceMax(Math.max(1, ...values));
    const n = days.length;
    const band = plotW / Math.max(1, n);
    const barW = Math.max(2, Math.min(22, band * 0.55));
    const y = (v) => m.t + (1 - v / max) * plotH;

    let body = "";
    for (let t = 0; t <= 2; t += 1) {
      const value = (max * t) / 2;
      const yy = y(value);
      body += `<line x1="${m.l}" y1="${yy}" x2="${W - m.r}" y2="${yy}" stroke="${C.grid}" stroke-width="1"/>`;
      body += text(m.l - 6, yy + 3, shortNum(value), { anchor: "end", mono: true, size: 9 });
    }

    values.forEach((value, i) => {
      const bx = m.l + band * i + (band - barW) / 2;
      const by = y(value);
      const height = Math.max(value > 0 ? 2 : 0, y(0) - by);
      body += `<rect x="${bx.toFixed(1)}" y="${by.toFixed(1)}" width="${barW.toFixed(1)}" height="${height.toFixed(1)}" rx="2" fill="${color}"><title>${esc(`${dayLabel(days[i])}: ${fmtInt(value)} bloqueios`)}</title></rect>`;
    });

    const step = Math.max(1, Math.ceil(n / 6));
    days.forEach((day, i) => {
      if (i % step !== 0 && i !== n - 1) return;
      body += text(m.l + band * i + band / 2, H - 8, dayLabel(day), { anchor: "middle", mono: true, size: 9 });
    });

    return frame(W, H, body, label);
  }

  function donut(items, label) {
    const W = 180;
    const H = 180;
    const total = items.reduce((acc, item) => acc + Number(item.value || 0), 0);
    const radius = 58;
    const stroke = 18;

    let body = "";
    if (total <= 0) {
      body += `<circle cx="90" cy="90" r="${radius}" fill="none" stroke="${C.grid}" stroke-width="${stroke}"/>`;
      body += text(90, 88, "Sem conversas", { anchor: "middle", size: 11 });
      body += text(90, 104, "no momento", { anchor: "middle", size: 10 });
      return frame(W, H, body, label);
    }

    let offset = 0;
    items.forEach((item) => {
      const pct = (Number(item.value || 0) / total) * 100;
      const segment = Math.max(0, pct - 0.8);
      body += `<circle cx="90" cy="90" r="${radius}" fill="none" stroke="${item.color}" stroke-width="${stroke}" pathLength="100" stroke-dasharray="${segment.toFixed(2)} 100" stroke-dashoffset="${(-offset).toFixed(2)}" transform="rotate(-90 90 90)"><title>${esc(`${item.name}: ${fmtInt(item.value)} (${Math.round(pct)}%)`)}</title></circle>`;
      offset += pct;
    });
    body += text(90, 86, fmtInt(total), { anchor: "middle", size: 26, fill: C.ink, mono: true, weight: 600 });
    body += text(90, 104, "conversas", { anchor: "middle", size: 11 });
    return frame(W, H, body, label);
  }

  function hBars(items, label, opts = {}) {
    const rows = items.filter((item) => Number(item.value || 0) > 0);
    const W = 560;
    const rowH = opts.rowH || 34;
    const H = Math.max(46, rows.length * rowH + 8);
    const labelW = opts.labelW || 168;
    const valueW = opts.valueW || 96;
    const trackW = W - labelW - valueW - 16;
    const max = Math.max(1, ...rows.map((item) => Number(item.value || 0)));

    if (!rows.length) {
      return frame(W, 52, text(W / 2, 30, opts.empty || "Sem dados no período", { anchor: "middle", size: 11 }), label);
    }

    let body = "";
    rows.forEach((item, i) => {
      const y = 8 + i * rowH;
      const name = item.name.length > 24 ? `${item.name.slice(0, 23)}…` : item.name;
      const width = (Number(item.value || 0) / max) * trackW;
      body += text(0, y + 14, name, { size: 11, fill: C.ink });
      body += `<rect x="${labelW}" y="${y + 4}" width="${trackW}" height="12" rx="3" fill="#EFEEEA"/>`;
      body += `<rect x="${labelW}" y="${y + 4}" width="${Math.max(2, width).toFixed(1)}" height="12" rx="3" fill="${item.color || opts.color || C.primary}"><title>${esc(`${item.name}: ${fmtInt(item.value)}${item.hint ? ` · ${item.hint}` : ""}`)}</title></rect>`;
      body += text(W - 2, y + 14, opts.formatValue ? opts.formatValue(item) : fmtInt(item.value), { anchor: "end", size: 11, fill: C.ink, mono: true });
    });

    return frame(W, H, body, label);
  }

  function legendDot(color) {
    return `<svg width="14" height="8" viewBox="0 0 14 8" aria-hidden="true"><line x1="1" y1="4" x2="13" y2="4" stroke="${color}" stroke-width="2" stroke-linecap="round"/><circle cx="7" cy="4" r="2.4" fill="${color}"/></svg>`;
  }

  function legendBar(color) {
    return `<svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><rect width="10" height="10" rx="2" fill="${color}"/></svg>`;
  }

  function renderKpis(model) {
    const { attendance, overview, daily, llm, totals } = model;
    const conversations = attendance.conversations || {};
    const budget = (llm && llm.budget) || {};
    const cap = Number(budget.cap_cents || 0);
    const spent = Number(budget.spent_cents || 0);

    $("#kpi-ai").textContent = fmtInt(conversations.ai);
    $("#kpi-ai-sub").textContent = `${fmtInt(conversations.total)} conversas no total`;
    $("#kpi-human").textContent = fmtInt(conversations.human);
    $("#kpi-human-sub").textContent = `${fmtInt(conversations.unread)} mensagens não lidas`;
    $("#kpi-in").textContent = fmtInt(totals.messagesIn);
    $("#kpi-in-sub").textContent = `${fmtInt(overview.today.messages_in)} hoje`;
    $("#kpi-out").textContent = fmtInt(totals.messagesOut);
    $("#kpi-out-sub").textContent = `${fmtInt(overview.today.messages_out)} hoje`;
    $("#kpi-orders").textContent = fmtInt(totals.orders);
    $("#kpi-orders-sub").textContent = `${fmtInt(overview.open_orders)} em andamento`;
    $("#kpi-revenue").textContent = money(totals.revenue);
    $("#kpi-revenue-sub").textContent = `${money(overview.today.revenue_cents)} hoje`;
    $("#kpi-blocked").textContent = fmtInt(attendance.guard_blocked);
    $("#kpi-blocked-sub").textContent = `${fmtInt(overview.today.guard_blocked)} hoje`;
    $("#kpi-budget").textContent = cap > 0 ? money(spent) : "Sem limite";
    $("#kpi-budget-sub").textContent = cap > 0 ? `de ${money(cap)} por dia` : "provedor sem orçamento";

    const pct = cap > 0 ? Math.min(100, (spent / cap) * 100) : 0;
    const bar = $("#ai-bar");
    const gauge = $("#ai-gauge");
    bar.setAttribute("width", pct.toFixed(1));
    bar.setAttribute("fill", pct >= 90 ? C.danger : pct >= 70 ? C.attention : C.primary);
    gauge.setAttribute("aria-valuenow", String(Math.round(pct)));
    $("#ai-percent").textContent = cap > 0 ? `${Math.round(pct)}%` : "—";
    $("#ai-spent").textContent = cap > 0 ? money(spent) : "—";
    $("#ai-cap").textContent = cap > 0 ? money(cap) : "sem limite";
    const cfg = (llm && llm.config) || {};
    $("#ai-provider").textContent = cfg.provider ? `${cfg.provider} / ${cfg.model || "—"}` : "—";
  }

  function renderCharts(model) {
    const { days, daily, attendance, overview, top, totals } = model;

    $("#chart-messages").innerHTML = lineChart(days, [
      { name: "Recebidas", values: daily.messages_in, color: C.primary },
      { name: "Enviadas", values: daily.messages_out, color: C.success },
    ], "Mensagens recebidas e enviadas por dia");

    $("#legend-messages").innerHTML = [
      ["Recebidas", daily.messages_in, C.primary],
      ["Enviadas", daily.messages_out, C.success],
    ].map(([name, values, color]) => `<span class="inline-flex items-center gap-xs">${legendDot(color)} ${esc(name)} <span class="font-data text-ink tabular-nums">${fmtInt(sum(values))}</span></span>`).join("");
    $("#messages-total").textContent = `${fmtInt(totals.messagesIn + totals.messagesOut)} no período`;

    const conversations = attendance.conversations || {};
    $("#chart-modes").innerHTML = donut([
      { name: "IA", value: conversations.ai, color: C.primary },
      { name: "Humano", value: conversations.human, color: C.attention },
    ], "Distribuição das conversas entre IA e humano");

    const totalConv = Number(conversations.total || 0);
    $("#mode-legend").innerHTML = [
      { name: "IA conduzindo", value: conversations.ai, color: C.primary },
      { name: "Equipe conduzindo", value: conversations.human, color: C.attention },
    ].map((item) => {
      const pct = totalConv > 0 ? Math.round((Number(item.value || 0) / totalConv) * 100) : 0;
      return `<div class="flex items-center justify-between gap-sm">
<span class="inline-flex items-center gap-xs font-label text-label text-ink">${legendDot(item.color)} ${esc(item.name)}</span>
<span class="font-meta text-meta text-muted"><span class="font-data text-ink tabular-nums">${fmtInt(item.value)}</span> · ${pct}%</span>
</div>`;
    }).join("");

    const authors = attendance.authors || {};
    const authorItems = [
      { key: "customer", name: "Clientes", color: C.muted },
      { key: "bot", name: "Bot (IA)", color: C.primary },
      { key: "human", name: "Equipe", color: C.attention },
      { key: "system", name: "Sistema", color: C.soft },
    ].filter((item) => Number(authors[item.key] || 0) > 0).map((item) => ({ ...item, value: Number(authors[item.key] || 0) }));
    $("#chart-authors").innerHTML = hBars(authorItems, "Autoria das mensagens no período", {
      color: C.primary,
      rowH: 30,
      labelW: 92,
      valueW: 52,
      empty: "Sem mensagens no período",
      formatValue: (item) => fmtInt(item.value),
    });

    $("#chart-orders").innerHTML = barLineChart(days,
      { values: daily.orders, color: C.primary },
      { values: daily.revenue, color: C.success },
      "Pedidos criados e receita confirmada por dia");
    $("#legend-orders").innerHTML = `<span class="inline-flex items-center gap-xs">${legendBar(C.primary)} Pedidos <span class="font-data text-ink tabular-nums">${fmtInt(totals.orders)}</span></span><span class="inline-flex items-center gap-xs">${legendDot(C.success)} Receita <span class="font-data text-ink tabular-nums">${money(totals.revenue)}</span></span>`;

    const guardDaily = (attendance.daily && attendance.daily.guard_blocked) || [];
    $("#chart-guard").innerHTML = barChart(days, valuesFor(days, guardDaily), C.danger, "Bloqueios do Guardião por dia");
    $("#guard-total").textContent = fmtInt(attendance.guard_blocked);

    const statusItems = (overview.orders_by_status || [])
      .filter((row) => Number(row.count || 0) > 0)
      .sort((a, b) => Number(b.count) - Number(a.count))
      .map((row) => ({ name: row.label || row.status, value: Number(row.count || 0), color: C.primary }));
    $("#chart-order-status").innerHTML = hBars(statusItems, "Pedidos por status", {
      color: C.primary,
      empty: "Nenhum pedido registrado",
    });

    const topItems = ((top && top.items) || []).slice(0, 8).map((item) => ({
      name: item.name,
      value: Number(item.qty || 0),
      hint: money(item.revenue_cents),
      color: C.success,
    }));
    $("#chart-top-items").innerHTML = hBars(topItems, "Itens mais vendidos no período", {
      color: C.success,
      empty: "Nenhum item vendido no período",
      formatValue: (item) => `${fmtInt(item.value)} un`,
    });
    $("#top-items-period").textContent = `Últimos ${state.days} dias`;
  }

  function renderHumanList(rows) {
    const list = $("#human-list");
    const items = rows || [];
    if (!items.length) {
      list.innerHTML = '<li class="px-lg py-md font-meta text-meta text-muted">Nenhuma conversa em modo humano agora. A IA está conduzindo o atendimento.</li>';
      return;
    }
    list.innerHTML = items.map((conv) => {
      const customer = conv.customer || {};
      const name = customer.push_name || phoneBR(customer.phone) || `Conversa #${conv.id}`;
      const last = conv.last_message ? conv.last_message.slice(0, 90) : "Sem mensagem registrada";
      const unread = Number(conv.unread_count || 0);
      const when = conv.last_message_at || conv.last_inbound_at || conv.updated_at;
      return `<li><a href="conversas.html?conversation=${Number(conv.id)}" class="px-lg py-md flex items-center gap-md hover:bg-canvas">
<span class="w-8 h-8 rounded-full bg-attention-soft text-attention font-label text-label flex items-center justify-center shrink-0">${esc(initials(name))}</span>
<span class="min-w-0 flex-1">
<span class="block font-label text-label text-ink truncate">${esc(name)}</span>
<span class="block font-meta text-meta text-muted truncate">${esc(last)}</span>
</span>
<span class="text-right shrink-0">
<span class="block font-meta text-meta text-muted">${esc(relative(when))}</span>
${unread > 0 ? `<span class="inline-flex mt-xs px-sm py-xs rounded-badge bg-attention-soft text-attention font-data text-data tabular-nums">${fmtInt(unread)} nova(s)</span>` : ""}
</span>
</a></li>`;
    }).join("");
  }

  function renderAttention(model) {
    const { overview, attendance, llm } = model;
    const conversations = attendance.conversations || {};
    const budget = (llm && llm.budget) || {};
    const cap = Number(budget.cap_cents || 0);
    const pct = cap > 0 ? Math.round((Number(budget.spent_cents || 0) / cap) * 100) : 0;

    const items = [
      { label: "Pagamentos em revisão", value: overview.today.pending_review, hint: "Conferir comprovantes recebidos", href: "pedidos.html?status=payment_review", tone: "attention", icon: "receipt_long" },
      { label: "Pedidos expirados hoje", value: overview.today.expired_orders, hint: "Carrinhos sem pagamento no prazo", href: "pedidos.html?status=expired", tone: "danger", icon: "timer_off" },
      { label: "Bloqueios do Guardião hoje", value: overview.today.guard_blocked, hint: "Saídas recusadas pela proteção", href: "configuracoes.html?aba=seguranca", tone: "danger", icon: "shield" },
      { label: "Mensagens não lidas", value: conversations.unread, hint: "Clientes aguardando leitura da equipe", href: "conversas.html?filter=human", tone: "attention", icon: "mark_chat_unread" },
      { label: "Fila de mensagens", value: overview.queue_len, hint: "Itens aguardando processamento", href: "conversas.html", tone: "attention", icon: "pending_actions" },
      { label: "Orçamento de IA hoje", value: cap > 0 ? pct : 0, hint: cap > 0 ? `${money(budget.spent_cents)} de ${money(cap)}` : "Provedor sem limite diário", href: "configuracoes.html?aba=atendimento", tone: pct >= 90 ? "danger" : "muted", icon: "savings", suffix: cap > 0 ? "%" : "" },
    ];

    $("#attention-list").innerHTML = items.map((item) => {
      const active = Number(item.value || 0) > 0;
      const tone = active ? item.tone : "success";
      const toneMap = {
        danger: "bg-danger-soft text-danger",
        attention: "bg-attention-soft text-attention",
        muted: "bg-canvas text-muted",
        success: "bg-success-soft text-success",
      };
      const valueTone = active && item.tone !== "muted" ? `text-${item.tone}` : "text-ink";
      return `<li><a href="${item.href}" class="px-lg py-md flex items-center justify-between gap-md hover:bg-canvas">
<span class="flex items-center gap-sm min-w-0">
<span class="w-8 h-8 rounded-full ${toneMap[tone]} flex items-center justify-center shrink-0"><span class="material-symbols-outlined text-[18px]" aria-hidden="true">${item.icon}</span></span>
<span class="min-w-0">
<span class="block font-label text-label text-ink truncate">${esc(item.label)}</span>
<span class="block font-meta text-meta text-muted truncate">${esc(item.hint)}</span>
</span>
</span>
<span class="font-data text-data tabular-nums ${valueTone}">${fmtInt(item.value)}${item.suffix || ""}</span>
</a></li>`;
    }).join("");
  }

  function render(model) {
    const attendance = model.attendance || {};
    const range = utcDays(attendance.from, attendance.to);
    const days = range.length ? range : utcDays(model.daily.from, model.daily.to);
    const daily = {
      messages_in: valuesFor(days, model.daily.messages_in),
      messages_out: valuesFor(days, model.daily.messages_out),
      orders: valuesFor(days, model.daily.orders),
      revenue: valuesFor(days, model.daily.revenue),
      new_customers: valuesFor(days, model.daily.new_customers),
    };
    const totals = {
      messagesIn: sum(daily.messages_in),
      messagesOut: sum(daily.messages_out),
      orders: sum(daily.orders),
      revenue: sum(daily.revenue),
      newCustomers: sum(daily.new_customers),
    };
    const full = { ...model, days, daily, totals };
    renderKpis(full);
    renderCharts(full);
    renderHumanList(model.human);
    renderAttention(full);
    $("#atd-generated").textContent = `Atualizado ${timeOnly(model.overview.generated_at)}`;
  }

  async function load() {
    if (state.loading) return;
    state.loading = true;
    const button = $("#atd-refresh");
    if (button) button.disabled = true;
    try {
      const [daily, attendance, overview, llm, top, human] = await Promise.all([
        api(`/api/metrics/daily?days=${state.days}`),
        api(`/api/metrics/attendance?days=${state.days}`),
        api("/api/metrics/overview"),
        api(`/api/metrics/llm?days=${state.days}`),
        api(`/api/metrics/top-items?days=${state.days}&limit=8`),
        api("/api/conversations?mode=human&limit=6"),
      ]);
      render({ daily, attendance, overview, llm, top, human });
    } catch (err) {
      toast(`Falha ao carregar o atendimento: ${errorText(err)}`, "error");
    } finally {
      state.loading = false;
      if (button) button.disabled = false;
    }
  }

  function setPeriod(button) {
    state.days = Number(button.dataset.days || 30);
    $$("#atd-period button").forEach((item) => {
      const active = item === button;
      item.classList.toggle("bg-primary", active);
      item.classList.toggle("text-surface", active);
      item.classList.toggle("text-ink", !active);
      item.classList.toggle("hover:bg-canvas", !active);
      item.setAttribute("aria-pressed", active ? "true" : "false");
    });
    load();
  }

  async function init() {
    if (!$("#atd-refresh")) return;
    $("#atd-refresh").addEventListener("click", load);
    const buttons = $$("#atd-period button");
    buttons.forEach((button) => button.addEventListener("click", () => setPeriod(button)));
    const initial = buttons.find((button) => Number(button.dataset.days) === state.days) || buttons[2];
    if (initial) setPeriod(initial);
    else await load();
  }

  return { init };
})();
