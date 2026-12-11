"use strict";

/* Painel isolado de testes do chat. Lê apenas /api/tests/runs (somente leitura). */
window.OpsPage = (() => {
  const { $, esc, api, dateTime, toast, errorText, money } = Ops;

  const STATUS = {
    passed: { label: "Passou", icon: "check_circle", cls: "bg-success-soft text-success border-success/20" },
    failed: { label: "Falhou", icon: "error", cls: "bg-danger-soft text-danger border-danger/20" },
    not_run: { label: "Não executado", icon: "remove_circle", cls: "bg-attention-soft text-attention border-attention/20" },
  };

  const MODE = {
    mock: "Mocks locais",
    "mock+real": "Mocks + provedor real",
  };

  let runs = [];
  let current = null;
  let selectedIdx = null;

  const fmtDuration = (ms) => {
    const n = Number(ms || 0);
    if (n <= 0) return "—";
    if (n < 1000) return `${n} ms`;
    return `${(n / 1000).toFixed(n < 10000 ? 1 : 0)} s`;
  };

  const statusOf = (value) => STATUS[value] || STATUS.not_run;

  const summaryOf = (run) => {
    if (run && run.totals) return run.totals;
    const scenarios = (run && run.scenarios) || [];
    const out = { total: scenarios.length, passed: 0, failed: 0, not_run: 0, duration_ms: 0 };
    for (const s of scenarios) {
      if (s.status === "passed") out.passed += 1;
      else if (s.status === "failed") out.failed += 1;
      else out.not_run += 1;
      out.duration_ms += Number(s.duration_ms || 0);
    }
    return out;
  };

  function renderRunOptions() {
    const select = $("#tests-run-select");
    select.innerHTML = runs.map((run) => {
      const t = run.totals || {};
      const label = `${dateTime(run.started_at)} — ${t.passed || 0} ok · ${t.failed || 0} falhas · ${t.not_run || 0} não exec.`;
      return `<option value="${esc(run.run_id)}">${esc(label)}</option>`;
    }).join("");
    if (current) select.value = current.run_id;
  }

  function fmtMoneyOrDash(cents) {
    if (typeof cents !== "number") return "—";
    const neg = cents < 0;
    const v = Math.abs(cents);
    const brl = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL", minimumFractionDigits: 2 }).format(v / 100);
    return (neg ? "−" : "") + brl;
  }

  function renderSummary(run) {
    const t = summaryOf(run);
    $("#tests-total").textContent = String(t.total || 0);
    $("#tests-passed").textContent = String(t.passed || 0);
    $("#tests-failed").textContent = String(t.failed || 0);
    $("#tests-notrun").textContent = String(t.not_run || 0);
    $("#tests-duration").textContent = `Duração total: ${fmtDuration(t.duration_ms)}`;
    $("#tests-count").textContent = `${t.total || 0} cenário(s)`;

    const usage = runUsage(run);
    const tokensEl = $("#tests-tokens");
    const costEl = $("#tests-cost");
    if (tokensEl) tokensEl.textContent = usage.total > 0 ? `${usage.total} tokens (${usage.prompt}↑ ${usage.completion}↓)` : "—";
    if (costEl) costEl.textContent = usage.cost > 0 ? fmtMoneyOrDash(usage.cost) : "—";
  }

  function renderMeta(run) {
    $("#tests-run-id").textContent = run.run_id || "—";
    $("#tests-run-id").title = run.run_id || "";
    const provider = run.provider || "—";
    const model = run.model || "—";
    $("#tests-provider").textContent = `${provider} / ${model}`;
    $("#tests-key").textContent = run.api_key_configured ? "Sim" : "Não";
    $("#tests-finished").textContent = run.finished_at ? dateTime(run.finished_at) : "—";
    const mode = $("#tests-mode");
    mode.textContent = MODE[run.mode] || run.mode || "—";
  }

  function usageText(s) {
    const usage = s.usage || {};
    const total = Number(usage.total_tokens || 0);
    const prompt = Number(usage.prompt_tokens || 0);
    const completion = Number(usage.completion_tokens || 0);
    const tokens = total > 0 ? `${total} tokens` : (prompt + completion > 0 ? `${prompt + completion} tokens` : "");
    const cost = typeof s.cost_cents === "number" ? fmtMoneyOrDash(s.cost_cents) : "";
    if (!tokens && !cost) return "—";
    return [tokens, cost].filter(Boolean).join(" · ");
  }

  function runUsage(run) {
    const scenarios = run.scenarios || [];
    let total = 0, prompt = 0, completion = 0, cost = 0;
    for (const s of scenarios) {
      const u = s.usage || {};
      total += Number(u.total_tokens || 0);
      prompt += Number(u.prompt_tokens || 0);
      completion += Number(u.completion_tokens || 0);
      if (typeof s.cost_cents === "number") cost += s.cost_cents;
    }
    return { total, prompt, completion, cost };
  }

  function renderTable(run) {
    const body = $("#tests-table-body");
    const scenarios = run.scenarios || [];
    if (!scenarios.length) {
      body.innerHTML = '<tr><td colspan="5" class="px-md py-lg text-center font-meta text-meta text-muted">Esta execução não registrou cenários.</td></tr>';
      return;
    }
    body.innerHTML = scenarios.map((s, i) => {
      const st = statusOf(s.status);
      const provider = s.provider || "—";
      const model = s.model || "—";
      const detail = s.error || s.notes || "";
      const hasDetail = (s.conversation && s.conversation.length) || (s.interactions && s.interactions.length);
      return `<tr class="hover:bg-canvas${hasDetail ? " cursor-pointer tests-row" : ""}"${hasDetail ? ` data-index="${i}" tabindex="0"` : ""}>
<td class="px-md py-sm">
<span class="inline-flex items-center gap-xs px-sm py-xs rounded-badge border font-label text-label ${st.cls}">
<span class="material-symbols-outlined text-[16px]" aria-hidden="true">${st.icon}</span>${st.label}
</span>
</td>
<td class="tests-name px-md py-sm font-label text-label text-ink break-words">${esc(s.name || "—")}<span class="block font-meta text-meta text-muted">${esc(provider)} / ${esc(model)}</span></td>
<td class="px-md py-sm font-data text-data text-ink tabular-nums whitespace-nowrap">${esc(fmtDuration(s.duration_ms))}</td>
<td class="px-md py-sm font-meta text-meta text-muted">${esc(usageText(s))}</td>
<td class="tests-detail px-md py-sm font-meta text-meta ${s.error ? "text-danger" : "text-muted"} break-words">${detail ? esc(detail) : "—"}${hasDetail ? '<span class="block mt-xs font-label text-label text-primary">ver conversa e ferramentas →</span>' : ""}</td>
</tr>`;
    }).join("");
  }

  const turnBubble = (turn) => {
    const isUser = turn.role === "user" || turn.role === "customer";
    const isAssistant = turn.role === "assistant" || turn.role === "bot" || turn.role === "human";
    const isTool = turn.role === "tool";
    if (isTool) {
      return `<div class="rounded-control border border-divider bg-canvas p-sm">
<span class="inline-flex items-center gap-xs font-label text-label text-muted mb-xs"><span class="material-symbols-outlined text-[16px]" aria-hidden="true">build</span>${esc(turn.name || "ferramenta")}</span>
<pre class="font-data text-data text-ink whitespace-pre-wrap break-words">${esc(turn.content || "")}</pre>
</div>`;
    }
    if (isUser) {
      return `<div class="flex flex-col items-start gap-xs">
<span class="font-meta text-meta text-muted">Cliente (teste)</span>
<div class="max-w-[92%] rounded-control bg-canvas border border-divider text-ink p-sm font-body text-body break-words">${esc(turn.content || "")}</div>
</div>`;
    }
    if (isAssistant) {
      return `<div class="flex flex-col items-end gap-xs">
<span class="font-meta text-meta text-muted">Atendente virtual</span>
<div class="max-w-[92%] rounded-control bg-primary-soft text-ink p-sm font-body text-body break-words">${esc(turn.content || "")}</div>
</div>`;
    }
    return `<div class="flex flex-col items-start gap-xs">
<span class="font-meta text-meta text-muted">${esc(turn.role || "—")}</span>
<div class="max-w-[92%] rounded-control bg-attention-soft text-ink p-sm font-body text-body break-words">${esc(turn.content || "")}</div>
</div>`;
  };

  const toolCallChips = (calls) => {
    if (!calls || !calls.length) return "";
    return `<div class="flex flex-wrap gap-xs mt-xs">${calls.map((c) => {
      const name = (c.function && c.function.name) || "?";
      const args = (c.function && c.function.arguments) || "";
      return `<span class="inline-flex items-center gap-xs px-sm py-xs rounded-badge bg-primary-soft text-primary font-data text-data" title="${esc(args)}"><span class="material-symbols-outlined text-[14px]" aria-hidden="true">call_made</span>${esc(name)}</span>`;
    }).join("")}</div>`;
  };

  const interactionBlock = (it, idx) => {
    const req = it.request || {};
    const resp = it.response || {};
    const usage = resp.usage || {};
    const tokens = Number(usage.total_tokens || 0);
    const ok = !it.error;
    const tone = ok ? "border-divider" : "border-danger/30";
    const statusChip = ok
      ? '<span class="px-sm py-xs rounded-badge bg-success-soft text-success font-label text-label">ok</span>'
      : '<span class="px-sm py-xs rounded-badge bg-danger-soft text-danger font-label text-label">erro</span>';
    const toolCalls = (resp.tool_calls && resp.tool_calls.length)
      ? `<div class="mt-xs"><span class="font-label text-label text-muted">Ferramentas chamadas</span>${toolCallChips(resp.tool_calls)}</div>`
      : "";
    const lastMessages = (req.messages || []).slice(-3);
    const history = lastMessages.length ? `<details class="mt-xs"><summary class="cursor-pointer font-label text-label text-muted">Últimas ${lastMessages.length} mensagens enviadas ao modelo</summary><div class="mt-xs space-y-xs">${lastMessages.map((m) => `<div class="rounded-control bg-canvas border border-divider p-sm"><span class="font-label text-label text-muted">${esc(m.role)}${m.name ? " · " + esc(m.name) : ""}</span><pre class="font-data text-data text-ink whitespace-pre-wrap break-words mt-xs">${esc((m.content || "").slice(0, 900))}</pre>${toolCallChips(m.tool_calls)}</div>`).join("")}</div></details>` : "";
    return `<div class="rounded-control border ${tone} p-sm space-y-xs">
<div class="flex items-center justify-between gap-sm flex-wrap">
<span class="inline-flex items-center gap-xs font-label text-label text-ink"><span class="material-symbols-outlined text-[16px] text-muted" aria-hidden="true">bolt</span>Chamada ${idx + 1}${req.model ? ` · ${esc(req.model)}` : ""}</span>
<span class="inline-flex items-center gap-xs">${statusChip}${tokens ? `<span class="font-data text-data text-muted">${tokens} tokens</span>` : ""}${it.duration_ms ? `<span class="font-data text-data text-muted">${fmtDuration(it.duration_ms)}</span>` : ""}</span>
</div>
${it.error ? `<p class="font-meta text-meta text-danger break-words">${esc(it.error)}</p>` : ""}
${resp.content ? `<div class="rounded-control bg-canvas border border-divider p-sm"><span class="font-label text-label text-muted">Resposta do modelo</span><pre class="font-data text-data text-ink whitespace-pre-wrap break-words mt-xs">${esc(resp.content)}</pre></div>` : ""}
${toolCalls}
${history}
</div>`;
  };

  function showDetail(index) {
    const scenario = (current && current.scenarios && current.scenarios[index]) || null;
    if (!scenario) return;
    selectedIdx = index;
    // destaca a linha selecionada
    document.querySelectorAll("#tests-table-body tr[data-index]").forEach((tr) => {
      const active = Number(tr.dataset.index) === index;
      tr.classList.toggle("bg-primary-soft", active);
      tr.setAttribute("aria-selected", active ? "true" : "false");
    });
    const card = $("#tests-detail-card");
    const conv = scenario.conversation || [];
    const its = scenario.interactions || [];
    $("#tests-detail-title").textContent = scenario.name || "Detalhe do cenário";
    const st = statusOf(scenario.status);
    $("#tests-detail-meta").textContent = `${st.label} · ${scenario.provider || "—"} / ${scenario.model || "—"} · ${fmtDuration(scenario.duration_ms)}${scenario.error ? " · " + scenario.error : ""}`;
    $("#tests-detail-conversation").innerHTML = conv.length
      ? conv.map(turnBubble).join("")
      : '<p class="font-meta text-meta text-muted">Este cenário não injetou mensagens de conversa.</p>';
    $("#tests-detail-interactions").innerHTML = its.length
      ? its.map(interactionBlock).join("")
      : '<p class="font-meta text-meta text-muted">Nenhuma chamada ao LLM registrada (fluxo decidido por regras).</p>';
    card.classList.remove("hidden");
    card.scrollIntoView({ behavior: "smooth", block: "nearest" });
  }

  function hideDetail() {
    selectedIdx = null;
    document.querySelectorAll("#tests-table-body tr[data-index]").forEach((tr) => {
      tr.classList.remove("bg-primary-soft");
      tr.setAttribute("aria-selected", "false");
    });
    $("#tests-detail-card").classList.add("hidden");
  }

  async function copyJSON() {
    if (!current) return;
    try {
      await navigator.clipboard.writeText(JSON.stringify(current, null, 2));
      toast("Relatório copiado como JSON.", "success");
    } catch (err) {
      toast(`Não foi possível copiar: ${errorText(err)}`, "error");
    }
  }

  function render() {
    if (!current) return;
    $("#tests-empty").classList.add("hidden");
    $("#tests-content").classList.remove("hidden");
    if (selectedIdx !== null) {
      const still = current.scenarios && current.scenarios[selectedIdx];
      if (!still) selectedIdx = null;
    }
    renderSummary(current);
    renderMeta(current);
    renderTable(current);
    renderRunOptions();
    if (selectedIdx !== null) {
      showDetail(selectedIdx);
    } else {
      hideDetail();
    }
  }

  function renderEmpty() {
    $("#tests-content").classList.add("hidden");
    $("#tests-empty").classList.remove("hidden");
  }

  async function selectRun(id) {
    current = await api(`/api/tests/runs/${encodeURIComponent(id)}`);
    render();
  }

  async function load() {
    try {
      const data = await api("/api/tests/runs?limit=30");
      runs = (data && data.runs) || [];
      if (!runs.length) {
        current = null;
        renderEmpty();
        return;
      }
      renderRunOptions();
      const selected = current && runs.some((r) => r.run_id === current.run_id) ? current.run_id : runs[0].run_id;
      await selectRun(selected);
    } catch (err) {
      renderEmpty();
      toast(`Falha ao carregar execuções: ${errorText(err)}`, "error");
    }
  }

  async function init() {
    if (!$("#tests-refresh")) return;
    $("#tests-refresh").addEventListener("click", load);
    $("#tests-run-select").addEventListener("change", (event) => {
      selectRun(event.target.value).catch((err) => toast(errorText(err), "error"));
    });
    $("#tests-table-body").addEventListener("click", (event) => {
      const row = event.target.closest("tr[data-index]");
      if (row) showDetail(Number(row.dataset.index));
    });
    $("#tests-table-body").addEventListener("keydown", (event) => {
      if (event.key !== "Enter" && event.key !== " ") return;
      const row = event.target.closest("tr[data-index]");
      if (!row) return;
      event.preventDefault();
      showDetail(Number(row.dataset.index));
    });
    $("#tests-detail-close").addEventListener("click", hideDetail);
    const copyBtn = $("#tests-copy-json");
    if (copyBtn) copyBtn.addEventListener("click", copyJSON);
    await load();
  }

  return { init };
})();
