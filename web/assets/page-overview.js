"use strict";

window.OpsPage = (() => {
  const {
    $, $$, esc, initials, phoneBR, timeOnly, relative, dateTime, toast, api, money,
    errorText, confirmDialog, promptReason, paymentBadge, debounce, orderBadge,
  } = Ops;

  const state = {
    payments: [],
    activePayment: null,
    busy: false,
  };

  const set = (sel, value) => {
    const el = $(sel);
    if (el) el.textContent = value;
  };

  async function load() {
    const btn = $("#refresh-btn");
    if (btn) btn.disabled = true;
    try {
      const [metrics, payments, human, llm, orders] = await Promise.all([
        api("/api/metrics/overview"),
        api("/api/payments?status=pending&limit=4"),
        api("/api/conversations?mode=human&limit=4"),
        api("/api/metrics/llm"),
        api("/api/orders?status=open&limit=20"),
      ]);
      state.payments = payments || [];
      renderMetrics(metrics);
      renderKitchen(orders || []);
      renderQueue(state.payments, human || []);
      renderGuard(metrics, llm);
    } catch (err) {
      toast(`Falha ao atualizar o painel: ${errorText(err)}`, "error");
    } finally {
      if (btn) btn.disabled = false;
    }
  }

  function renderMetrics(m) {
    const today = m.today || {};
    set("#kpi-conversations", String(today.human_chats || 0));
    set("#kpi-conversations-sub", today.human_chats ? "com humano" : "fila vazia");
    set("#kpi-orders", String(m.open_orders || 0));
    set("#kpi-orders-sub", `${today.orders || 0} hoje`);
    set("#kpi-pending", String(today.pending_review || 0));
    set("#kpi-pending-sub", today.pending_review ? "revisar agora" : "nada pendente");
    set("#kpi-blocked", String(today.guard_blocked || 0));
    set("#kpi-blocked-sub", "hoje");

    const pending = Number(today.pending_review || 0);
    const human = Number(today.human_chats || 0);
    const notify = $("[data-notify-dot]");
    if (notify) notify.classList.toggle("hidden", pending + human === 0);
    set("#queue-count-badge", `${pending + human} pendentes`);
    set("#guard-queue", String(m.queue_len ?? 0));
    set("#guard-human", String(human));
    set("#guard-blocked", String(today.guard_blocked || 0));
  }

  function renderKitchen(rows) {
    const box = $("#kitchen-list");
    if (!box) return;
    const active = rows
      .filter((o) => o.status === "preparing" || o.status === "out_for_delivery" || o.status === "paid_confirmed")
      .slice(0, 4);
    if (!active.length) {
      box.innerHTML = '<li class="px-lg py-xl text-center text-muted font-meta text-meta">Nenhum pedido em preparo ou em rota agora.</li>';
      return;
    }
    box.innerHTML = active.map((o) => {
      const c = o.customer || {};
      const name = c.push_name || phoneBR(c.phone) || "Cliente";
      const when = o.status === "out_for_delivery" ? "Saiu" : o.status === "preparing" ? "Em preparo desde" : "Confirmado";
      return `<li class="px-lg py-md flex items-center justify-between gap-md min-h-[52px]">
<div class="min-w-0">
<span class="font-label text-label text-ink block truncate"><span class="font-data tabular-nums">#${esc(o.code)}</span> · ${esc(name)}</span>
<span class="font-meta text-meta text-muted">${when} <span class="font-data tabular-nums">${esc(timeOnly(o.updated_at || o.created_at))}</span></span>
</div>
${orderBadge(o)}
</li>`;
    }).join("");
  }

  function renderQueue(payments, humanRows) {
    const box = $("#human-queue-list");
    if (!box) return;
    const items = [];

    for (const p of payments.slice(0, 3)) {
      const c = p.customer || {};
      const name = c.push_name || phoneBR(c.phone) || `Pedido #${p.order_code}`;
      items.push(`<li>
<button type="button" data-pix-review="${p.id}" class="w-full text-left px-lg py-md flex items-start justify-between gap-md hover:bg-canvas transition-colors duration-feedback ease-feedback">
<div class="flex items-start gap-md min-w-0">
<span class="w-10 h-10 rounded-full bg-attention-soft text-attention flex items-center justify-center shrink-0"><span class="material-symbols-outlined text-[20px]" aria-hidden="true">receipt_long</span></span>
<div class="min-w-0">
<p class="font-label text-label text-ink truncate">Comprovante de ${esc(name)}</p>
<p class="font-meta text-meta text-muted mt-xs truncate">#${esc(p.order_code)} · ${esc(p.amount_brl)} · ${esc(relative(p.created_at))}</p>
</div>
</div>
<span class="inline-flex items-center px-sm py-xs rounded-badge bg-attention-soft text-attention font-label text-label shrink-0">Revisar</span>
</button>
</li>`);
    }

    for (const conv of humanRows.slice(0, 3)) {
      const c = conv.customer || {};
      const name = c.push_name || phoneBR(c.phone) || "Contato";
      items.push(`<li>
<a href="conversas.html?conversation=${conv.id}" class="px-lg py-md flex items-start justify-between gap-md hover:bg-canvas transition-colors duration-feedback ease-feedback">
<div class="flex items-start gap-md min-w-0">
<span class="w-10 h-10 rounded-full bg-attention-soft text-attention font-label text-label flex items-center justify-center shrink-0">${esc(initials(name))}</span>
<div class="min-w-0">
<p class="font-label text-label text-ink truncate">${esc(name)} aguarda resposta</p>
<p class="font-meta text-meta text-muted mt-xs truncate">${esc(conv.last_message || "Conversa assumida por humano")}</p>
</div>
</div>
<span class="inline-flex items-center px-sm py-xs rounded-badge bg-primary-soft text-primary font-label text-label shrink-0">Abrir</span>
</a>
</li>`);
    }

    if (!items.length) {
      box.innerHTML = '<li class="p-lg"><div class="flex items-center gap-sm text-muted font-meta text-meta"><span class="material-symbols-outlined text-[20px] text-success" aria-hidden="true">task_alt</span>Nada exige atenção neste momento.</div></li>';
      return;
    }
    box.innerHTML = items.join("");
    $$("[data-pix-review]", box).forEach((btn) => {
      btn.addEventListener("click", () => openPix(Number(btn.dataset.pixReview)));
    });
  }

  function renderGuard(metrics, llm) {
    const budget = llm.budget || {};
    const spent = Number(budget.spent_cents || 0);
    const cap = Number(budget.cap_cents || 0);
    const pct = cap > 0 ? Math.min(100, Math.round((spent / cap) * 100)) : 0;
    set("#guard-spent", budget.spent_brl || money(0));
    set("#guard-cap", budget.cap_brl || money(0));
    set("#guard-provider", (llm.config && (llm.config.offline ? "Offline · determinístico" : `${llm.config.provider} · ${llm.config.model}`)) || "—");
    const bar = $("#llm-budget-bar");
    if (bar) {
      bar.setAttribute("width", String(Math.max(2, pct)));
      bar.setAttribute("fill", pct >= 100 ? "#A3483D" : pct >= 80 ? "#8B5B11" : "#286B50");
      const meter = bar.closest("svg");
      if (meter) {
        meter.setAttribute("aria-valuenow", String(pct));
        meter.setAttribute("title", `${pct}% do orçamento diário`);
      }
    }
    set("#guard-queue", String(metrics.queue_len ?? 0));
    set("#guard-human", String((metrics.today && metrics.today.human_chats) || 0));
    set("#guard-blocked", String((metrics.today && metrics.today.guard_blocked) || 0));

    const pill = $("[data-guard-pill]");
    const label = $("[data-guard-state]");
    if (pct >= 100) {
      if (pill) pill.className = "inline-flex items-center gap-xs px-sm py-xs rounded-badge bg-attention-soft text-attention font-label text-label";
      if (label) label.textContent = "Orçamento esgotado";
    } else {
      if (pill) pill.className = "inline-flex items-center gap-xs px-sm py-xs rounded-badge bg-success-soft text-success font-label text-label";
      if (label) label.textContent = "Proteção ativa";
    }
  }

  /* -------------------------------------------------------------- Pix real */

  function resetPixDialog() {
    const dlg = $("#pix-review-dialog");
    if (!dlg) return;
    $("#pix-confirmed-box").classList.add("hidden");
    $("#pix-reject-box").classList.add("hidden");
    $("#btn-pix-confirm").disabled = false;
    $("#pix-reject").disabled = false;
    $("#pix-status-badge").className = "inline-flex items-center gap-xs px-sm py-xs rounded-badge bg-attention-soft text-attention font-label text-label";
    $("#pix-status-badge").textContent = "Comprovante recebido";
  }

  async function openPix(id) {
    const dlg = $("#pix-review-dialog");
    if (!dlg) return;
    state.activePayment = null;
    resetPixDialog();
    let payment = state.payments.find((p) => Number(p.id) === Number(id));
    if (!payment) {
      try {
        payment = await api(`/api/payments/${id}`);
      } catch (err) {
        toast(`Comprovante indisponível: ${errorText(err)}`, "error");
        return;
      }
    }
    state.activePayment = payment;
    const c = payment.customer || {};
    const name = c.push_name || phoneBR(c.phone) || "Cliente";
    set("#pix-dialog-meta", `Pedido #${payment.order_code} · ${name} · ${relative(payment.created_at)}`);
    set("#pix-order-value", payment.amount_brl);
    set("#pix-received-at", dateTime(payment.created_at));
    const link = $("#pix-receipt-link");
    const none = $("#pix-no-receipt");
    if (payment.receipt && payment.receipt.download_url) {
      link.href = payment.receipt.download_url;
      link.textContent = `Abrir ${payment.receipt.mime || "arquivo"}`;
      link.classList.remove("hidden");
      none.classList.add("hidden");
    } else {
      link.classList.add("hidden");
      none.classList.remove("hidden");
    }
    const orderLink = $("#pix-order-link");
    if (orderLink) orderLink.href = `pedidos.html?order=${payment.order_id}`;
    dlg.showModal();
  }

  function closePix() {
    const dlg = $("#pix-review-dialog");
    if (dlg && dlg.open) dlg.close();
    state.activePayment = null;
  }

  async function approvePix() {
    const p = state.activePayment;
    if (!p || state.busy) return;
    const ok = await confirmDialog({
      title: "Aprovar pagamento?",
      message: `Confirme a aprovação do comprovante de ${p.amount_brl} do pedido #${p.order_code}. A ação exige step-up, notifica o cliente e fica registrada na auditoria.`,
      confirmLabel: "Aprovar pagamento",
    });
    if (!ok) return;
    state.busy = true;
    const btn = $("#btn-pix-confirm");
    if (btn) btn.disabled = true;
    try {
      await api(`/api/payments/${p.id}/approve`, { method: "POST", body: {} });
      $("#pix-confirmed-box").classList.remove("hidden");
      $("#pix-reject-box").classList.add("hidden");
      $("#pix-status-badge").className = "inline-flex items-center gap-xs px-sm py-xs rounded-badge bg-success-soft text-success font-label text-label";
      $("#pix-status-badge").textContent = "Pagamento aprovado";
      $("#pix-reject").disabled = true;
      toast("Pagamento aprovado. O cliente foi notificado.", "success");
      await load();
    } catch (err) {
      toast(errorText(err), "error");
      if (btn) btn.disabled = false;
    } finally {
      state.busy = false;
    }
  }

  async function rejectPix() {
    const p = state.activePayment;
    if (!p || state.busy) return;
    const reason = await promptReason({
      title: "Recusar comprovante",
      label: "Motivo da recusa",
      confirmLabel: "Recusar comprovante",
      danger: true,
    });
    if (!reason) return;
    state.busy = true;
    const btn = $("#pix-reject");
    if (btn) btn.disabled = true;
    try {
      await api(`/api/payments/${p.id}/reject`, { method: "POST", body: { reason } });
      $("#pix-reject-box").classList.remove("hidden");
      $("#pix-confirmed-box").classList.add("hidden");
      $("#pix-status-badge").className = "inline-flex items-center gap-xs px-sm py-xs rounded-badge bg-danger-soft text-danger font-label text-label";
      $("#pix-status-badge").textContent = "Comprovante recusado";
      $("#btn-pix-confirm").disabled = true;
      toast("Comprovante recusado. O pedido voltou a aguardar pagamento.", "success");
      await load();
    } catch (err) {
      toast(errorText(err), "error");
      if (btn) btn.disabled = false;
    } finally {
      state.busy = false;
    }
  }

  function wirePixDialog() {
    const dlg = $("#pix-review-dialog");
    if (!dlg) return;
    $("#btn-close-pix-dialog").addEventListener("click", closePix);
    $("#btn-pix-back").addEventListener("click", closePix);
    $("#btn-pix-confirm").addEventListener("click", approvePix);
    $("#pix-reject").addEventListener("click", rejectPix);
    dlg.addEventListener("click", (ev) => { if (ev.target === dlg) closePix(); });
    dlg.addEventListener("close", () => { state.activePayment = null; });
  }

  async function init() {
    $("#refresh-btn").addEventListener("click", load);
    wirePixDialog();
    const refresh = debounce(() => load(), 900);
    for (const name of [
      "order.created", "order.updated", "payment.updated", "payment.receipt",
      "message.inbound", "message.outbound", "conversation.updated",
      "whatsapp.status", "customer.blocked", "customer.unblocked",
    ]) {
      Ops.onEvent(name, refresh);
    }
    await load();
  }

  return { init };
})();
