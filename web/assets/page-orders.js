"use strict";

window.OpsPage = (() => {
  const {
    $, esc, phoneBR, initials, timeOnly, dateTime, orderBadge, paymentBadge, money,
    toast, api, rawRequest, confirmDialog, promptReason, debounce, errorText, emptyRow,
  } = Ops;

  const state = {
    status: "",
    payment: "",
    search: "",
    next: "",
    rows: [],
    loading: false,
    detail: null,
    activeId: null,
  };

  const PAYMENT_LABEL = { pending: "Pendente", approved: "Aprovado", rejected: "Recusado" };

  const paymentStatusBadge = (status) => {
    if (!status) return '<span class="font-meta text-meta text-muted">—</span>';
    return Ops.badge(PAYMENT_LABEL[status] || status, {
      pending: "bg-attention-soft text-attention",
      approved: "bg-success-soft text-success",
      rejected: "bg-danger-soft text-danger",
    }[status] || "");
  };

  function syncToolbar() {
    const atalho = state.status === "payment_review" ? "a-conferir" : state.status === "preparing" ? "em-preparo" : "todos";
    document.querySelectorAll("[data-atalho]").forEach((btn) => {
      const on = btn.dataset.atalho === atalho;
      btn.className = `min-h-[44px] px-md py-sm rounded-control font-label text-label ${on ? "bg-primary-soft text-primary" : "bg-surface text-ink border border-divider hover:bg-canvas"}`;
    });
    const pay = $("#filter-payment");
    if (pay && pay.value !== state.payment) pay.value = state.payment;
    const del = $("#filter-delivery");
    if (del) {
      const known = ["", "paid_confirmed", "preparing", "out_for_delivery", "delivered", "cancelled"];
      del.value = known.includes(state.status) ? state.status : "";
    }
    const summary = $("#active-criteria-summary");
    if (summary) {
      const bits = [];
      const labels = {
        awaiting_payment: "aguardando PIX", payment_review: "a conferir", paid_confirmed: "pago",
        preparing: "em preparo", out_for_delivery: "saiu para entrega", delivered: "entregue", cancelled: "cancelado",
      };
      if (state.status) bits.push(labels[state.status] || state.status);
      if (state.payment === "pending") bits.push("pagamento pendente");
      if (state.payment === "approved") bits.push("pagamento confirmado");
      if (state.search) bits.push(`busca “${state.search}”`);
      summary.textContent = bits.length ? `Filtros: ${bits.join(" · ")}` : "";
    }
  }

  async function loadOrders({ reset = true } = {}) {
    if (state.loading) return;
    state.loading = true;
    if (reset) { state.next = ""; state.rows = []; }
    const params = new URLSearchParams({ limit: "50" });
    if (state.status) params.set("status", state.status);
    if (state.payment) params.set("payment_status", state.payment);
    if (state.search) params.set("search", state.search);
    if (!reset && state.next) params.set("cursor", state.next);
    try {
      const resp = await rawRequest(`/api/orders?${params}`);
      const rows = resp.data || [];
      state.rows = reset ? rows : state.rows.concat(rows);
      state.next = resp.page && resp.page.next_cursor ? resp.page.next_cursor : "";
      renderRows();
      $("#orders-more").disabled = !state.next;
      $("#orders-more").classList.toggle("hidden", !state.next);
      $("#orders-count").textContent = `${state.rows.length} pedido(s) carregado(s)`;
      const clock = $("[data-sync-clock]");
      if (clock) clock.textContent = timeOnly(new Date());
      syncToolbar();
    } catch (err) {
      $("#orders-body").innerHTML = `<tr><td colspan="6" class="px-md py-lg text-danger font-meta text-meta">${esc(errorText(err))}</td></tr>`;
    } finally {
      state.loading = false;
    }
  }

  function renderRows() {
    const body = $("#orders-body");
    if (!state.rows.length) {
      body.innerHTML = `<tr><td colspan="6" class="px-md py-lg text-muted font-meta text-meta">Nenhum pedido encontrado com estes filtros.</td></tr>`;
      renderMobileRows();
      return;
    }
    body.innerHTML = state.rows.map((o) => {
      const c = o.customer || {};
      const name = c.push_name || phoneBR(c.phone) || "Cliente";
      const pending = o.payment_status === "pending";
      return `<tr class="hover:bg-canvas transition-colors cursor-pointer" data-order-id="${o.id}">
<td class="px-md py-sm">
<div class="font-data text-data text-ink font-semibold">#${esc(o.code)}</div>
<div class="font-meta text-meta text-muted">${esc(dateTime(o.created_at))}</div>
</td>
<td class="px-md py-sm">
<div class="flex items-center gap-sm">
<span class="w-8 h-8 rounded-full bg-primary-soft text-primary flex items-center justify-center font-label text-label shrink-0">${esc(initials(name))}</span>
<div class="min-w-0"><div class="font-label text-label text-ink truncate">${esc(name)}</div>
<div class="font-meta text-meta text-muted">${esc(phoneBR(c.phone))} · ${o.item_count || 0} item(ns)</div></div>
</div>
</td>
<td class="px-md py-sm text-right font-data text-data text-ink tabular-nums">${esc(o.total_brl)}</td>
<td class="px-md py-sm">${paymentStatusBadge(o.payment_status)}</td>
<td class="px-md py-sm">${orderBadge(o)}</td>
<td class="px-md py-sm text-right"><button class="min-h-[36px] px-sm rounded-control ${pending ? "bg-primary text-surface" : "bg-surface border border-outline text-ink"} font-label text-label hover:opacity-90" type="button" data-open="${o.id}">${pending ? "Revisar" : "Abrir"}</button></td>
</tr>`;
    }).join("");
    body.querySelectorAll("[data-order-id]").forEach((row) => {
      row.addEventListener("click", (ev) => {
        if (ev.target.closest("[data-open]")) return;
        openOrder(Number(row.dataset.orderId));
      });
    });
    body.querySelectorAll("[data-open]").forEach((btn) => {
      btn.addEventListener("click", (ev) => { ev.stopPropagation(); openOrder(Number(btn.dataset.open)); });
    });
    renderMobileRows();
  }

  function renderMobileRows() {
    const box = $("#orders-mobile-list");
    if (!box) return;
    if (!state.rows.length) {
      box.innerHTML = '<p class="p-md text-muted font-meta text-meta">Nenhum pedido encontrado com estes filtros.</p>';
      return;
    }
    box.innerHTML = state.rows.map((o) => {
      const c = o.customer || {};
      const name = c.push_name || phoneBR(c.phone) || "Cliente";
      return `<button type="button" class="w-full text-left p-md space-y-sm hover:bg-canvas transition-colors" data-mobile-open="${o.id}">
<div class="flex items-start justify-between gap-sm">
<div class="min-w-0">
<div class="font-data text-data text-ink font-semibold">#${esc(o.code)}</div>
<div class="font-meta text-meta text-muted truncate">${esc(name)} · ${esc(phoneBR(c.phone))}</div>
</div>
<div class="font-data text-data text-ink tabular-nums shrink-0">${esc(o.total_brl)}</div>
</div>
<div class="flex items-center gap-xs flex-wrap">
${orderBadge(o)}
${paymentStatusBadge(o.payment_status)}
<span class="font-meta text-meta text-muted">${esc(dateTime(o.created_at))}</span>
</div>
</button>`;
    }).join("");
    box.querySelectorAll("[data-mobile-open]").forEach((btn) => {
      btn.addEventListener("click", () => openOrder(Number(btn.dataset.mobileOpen)));
    });
  }

  function stampSync() {
    const clock = $("[data-sync-clock]");
    if (clock) clock.textContent = timeOnly(new Date());
  }

  function showDrawer() {
    $("#drawer-overlay").classList.remove("hidden");
    $("#order-drawer").classList.remove("translate-x-full");
    $("#order-drawer").classList.add("translate-x-0");
  }

  function hideDrawer() {
    $("#drawer-overlay").classList.add("hidden");
    $("#order-drawer").classList.add("translate-x-full");
    $("#order-drawer").classList.remove("translate-x-0");
    state.activeId = null;
  }

  async function openOrder(id) {
    if (!id) return;
    state.activeId = id;
    showDrawer();
    const box = $("#order-detail");
    box.innerHTML = '<p class="font-meta text-meta text-muted">Carregando pedido…</p>';
    try {
      const order = await api(`/api/orders/${id}`);
      if (state.activeId !== id) return;
      state.detail = order;
      renderDetail(order);
    } catch (err) {
      box.innerHTML = `<p class="font-meta text-meta text-danger">${esc(errorText(err))}</p>`;
    }
  }

  function addrLines(a) {
    if (!a) return [];
    return [
      [a.street, a.number].filter(Boolean).join(", "),
      a.complement,
      a.neighborhood,
      a.cep ? `CEP ${a.cep}` : "",
      a.reference ? `Referência: ${a.reference}` : "",
    ].filter(Boolean);
  }

  function renderDetail(order) {
    $("#order-drawer-title").textContent = `Pedido #${order.code}`;
    const c = order.customer || {};
    const name = c.push_name || phoneBR(c.phone) || "Cliente";
    const items = order.items || [];
    const itemsHtml = items.map((it) => {
      const extras = (it.extras || []).map((ex) => `${esc(ex.name)}${ex.qty > 1 ? ` ×${ex.qty}` : ""}`).join(", ");
      return `<div class="flex items-start justify-between gap-sm py-xs border-b border-divider last:border-0">
<div class="min-w-0">
<div class="font-label text-label text-ink">${it.qty}× ${esc(it.name)}</div>
<div class="font-meta text-meta text-muted">${esc(money(it.unit_price_cents, it.unit_price_brl))} cada${extras ? ` · ${extras}` : ""}</div>
${it.notes ? `<div class="font-meta text-meta text-attention mt-xs">Obs.: ${esc(it.notes)}</div>` : ""}
</div>
<div class="font-data text-data text-ink shrink-0">${esc(it.line_total_brl)}</div>
</div>`;
    }).join("");
    const address = addrLines(order.address);
    const payment = order.payment;
    const pActions = [];
    if (payment && payment.status === "pending") {
      pActions.push('<button class="w-full min-h-[44px] px-md py-sm rounded-control bg-primary hover:bg-primary-hover text-surface font-label text-label flex items-center justify-center gap-sm" type="button" data-approve>'
        + '<span class="material-symbols-outlined text-[18px]">check_circle</span>Aprovar comprovante</button>');
      pActions.push('<button class="w-full min-h-[44px] px-md py-sm rounded-control bg-surface border border-danger/40 text-danger hover:bg-danger-soft font-label text-label flex items-center justify-center gap-sm" type="button" data-reject>'
        + '<span class="material-symbols-outlined text-[18px]">cancel</span>Recusar comprovante</button>');
    }

    let nextAction = "";
    if (order.status === "paid_confirmed") nextAction = `<button class="w-full min-h-[44px] px-md py-sm rounded-control bg-primary hover:bg-primary-hover text-surface font-label text-label flex items-center justify-center gap-sm" data-advance="preparing"><span class="material-symbols-outlined text-[18px]">skillet</span>Iniciar preparo</button>`;
    if (order.status === "preparing") nextAction = `<button class="w-full min-h-[44px] px-md py-sm rounded-control bg-primary hover:bg-primary-hover text-surface font-label text-label flex items-center justify-center gap-sm" data-advance="out_for_delivery"><span class="material-symbols-outlined text-[18px]">moped</span>Despachar para entrega</button>`;
    if (order.status === "out_for_delivery") nextAction = `<button class="w-full min-h-[44px] px-md py-sm rounded-control bg-primary hover:bg-primary-hover text-surface font-label text-label flex items-center justify-center gap-sm" data-advance="delivered"><span class="material-symbols-outlined text-[18px]">check_circle</span>Confirmar entrega</button>`;
    const canCancel = ["awaiting_payment", "payment_review", "paid_confirmed", "preparing", "out_for_delivery"].includes(order.status);

    $("#order-detail").innerHTML = `
<div class="flex items-start justify-between gap-sm">
<div>
<div class="flex items-center gap-sm flex-wrap">${orderBadge(order)} ${paymentStatusBadge(payment && payment.status)}</div>
<p class="font-meta text-meta text-muted mt-xs">Criado ${esc(dateTime(order.created_at))} · versão ${order.version}</p>
</div>
<div class="text-right"><div class="font-metric text-metric text-ink">${esc(order.total_brl)}</div>
<div class="font-meta text-meta text-muted">${esc(order.payment_method || "pagamento não informado")}</div></div>
</div>
<div class="p-md rounded-control bg-canvas border border-divider">
<div class="flex items-center justify-between gap-sm">
<span class="font-label text-label text-ink">${esc(name)}</span>
${c.tier ? Ops.badge(c.tier.toUpperCase(), "bg-primary-soft text-primary") : ""}
</div>
<div class="font-meta text-meta text-muted mt-xs">${esc(phoneBR(c.phone))}${c.orders_paid ? ` · ${c.orders_paid} pedidos pagos` : ""}${c.strikes ? ` · ${c.strikes} strike(s)` : ""}</div>
</div>
${payment ? `<div class="p-md rounded-control bg-canvas border border-divider">
<div class="flex items-center justify-between mb-xs"><span class="font-label text-label text-ink">Pagamento</span>${paymentBadge(payment)}</div>
<div class="flex items-center justify-between font-meta text-meta text-muted"><span>Valor</span><span class="text-ink font-data text-data">${esc(payment.amount_brl)}</span></div>
${payment.receipt ? `<div class="flex items-center justify-between font-meta text-meta text-muted"><span>Comprovante</span><a class="text-primary hover:underline inline-flex items-center gap-xs font-label text-label" href="${esc(payment.receipt.download_url)}" target="_blank" rel="noopener">${esc(payment.receipt.mime)} · ${Math.round(payment.receipt.size_bytes / 1024)} KB</a></div>` : ""}
${payment.reviewed_at ? `<div class="font-meta text-meta text-muted mt-xs">Revisado em ${esc(dateTime(payment.reviewed_at))}</div>` : ""}
${payment.reject_reason ? `<p class="font-meta text-meta text-danger mt-xs">Motivo da recusa: ${esc(payment.reject_reason)}</p>` : ""}
${pActions.length ? `<div class="mt-sm space-y-sm">${pActions.join("")}</div>` : ""}
</div>` : ""}
<div>
<span class="font-label text-label text-muted uppercase tracking-wider">Itens</span>
<div class="mt-xs">${itemsHtml || '<p class="font-meta text-meta text-muted">Sem itens registrados.</p>'}</div>
</div>
<div class="grid grid-cols-2 gap-sm p-md rounded-control bg-canvas border border-divider font-meta text-meta">
<div class="flex justify-between col-span-2"><span class="text-muted">Subtotal</span><span class="font-data text-data text-ink">${esc(order.subtotal_brl)}</span></div>
<div class="flex justify-between col-span-2"><span class="text-muted">Taxa de entrega</span><span class="font-data text-data text-ink">${esc(order.delivery_fee_brl)}</span></div>
<div class="flex justify-between col-span-2 pt-xs border-t border-divider"><span class="font-label text-label text-ink">Total</span><span class="font-data text-data text-ink">${esc(order.total_brl)}</span></div>
</div>
<div>
<span class="font-label text-label text-muted uppercase tracking-wider">Entrega</span>
<p class="font-meta text-meta text-muted mt-xs whitespace-pre-line">${esc(address.join("\n") || "Endereço não informado.")}</p>
${order.notes ? `<p class="font-meta text-meta text-attention mt-xs">Observações: ${esc(order.notes)}</p>` : ""}
</div>
${nextAction || canCancel ? `<div class="space-y-sm pt-md border-t border-divider">
${nextAction}
${canCancel ? `<button class="w-full min-h-[44px] px-md py-sm rounded-control bg-surface border border-divider text-muted hover:bg-canvas font-label text-label flex items-center justify-center gap-sm" type="button" data-cancel><span class="material-symbols-outlined text-[18px]">block</span>Cancelar pedido</button>` : ""}
</div>` : ""}`;

    const refreshAfter = async (message) => {
      toast(message, "success");
      await loadOrders();
      await openOrder(order.id);
    };

    const approve = $("#order-detail [data-approve]");
    if (approve) approve.addEventListener("click", async () => {
      const ok = await confirmDialog({
        title: "Aprovar pagamento?",
        message: `Confirme a aprovação do comprovante de ${payment.amount_brl} do pedido #${order.code}. A ação fica registrada na auditoria com seu usuário.`,
        confirmLabel: "Aprovar pagamento",
      });
      if (!ok) return;
      try {
        await api(`/api/payments/${payment.id}/approve`, { method: "POST", body: {} });
        await refreshAfter("Pagamento aprovado. O cliente foi notificado.");
      } catch (err) { toast(errorText(err), "error"); }
    });
    const reject = $("#order-detail [data-reject]");
    if (reject) reject.addEventListener("click", async () => {
      const reason = await promptReason({ title: "Recusar comprovante", label: "Motivo da recusa", confirmLabel: "Recusar", danger: true });
      if (!reason) return;
      try {
        await api(`/api/payments/${payment.id}/reject`, { method: "POST", body: { reason } });
        await refreshAfter("Comprovante recusado. O pedido voltou a aguardar pagamento.");
      } catch (err) { toast(errorText(err), "error"); }
    });
    const advance = $("#order-detail [data-advance]");
    if (advance) advance.addEventListener("click", async () => {
      const labels = { preparing: "iniciar o preparo", out_for_delivery: "despachar para entrega", delivered: "confirmar a entrega" };
      const ok = await confirmDialog({
        title: "Avançar pedido?",
        message: `Confirme que deseja ${labels[advance.dataset.advance]} do pedido #${order.code}. O cliente será notificado pelo WhatsApp.`,
        confirmLabel: "Confirmar",
      });
      if (!ok) return;
      try {
        await api(`/api/orders/${order.id}/status`, { method: "PATCH", body: { status: advance.dataset.advance, expected_version: order.version } });
        await refreshAfter("Pedido atualizado e cliente notificado.");
      } catch (err) { toast(errorText(err), "error"); }
    });
    const cancel = $("#order-detail [data-cancel]");
    if (cancel) cancel.addEventListener("click", async () => {
      const reason = await promptReason({ title: `Cancelar pedido #${order.code}`, label: "Motivo do cancelamento", confirmLabel: "Cancelar pedido", danger: true });
      if (!reason) return;
      try {
        await api(`/api/orders/${order.id}/cancel`, { method: "POST", body: { reason, expected_version: order.version } });
        await refreshAfter("Pedido cancelado e estoque devolvido.");
      } catch (err) { toast(errorText(err), "error"); }
    });
  }

  async function init() {
    const params = new URLSearchParams(location.search);
    state.status = params.get("status") || "";
    const atalho = params.get("atalho") || "";
    if (atalho === "a-conferir") state.status = "payment_review";
    else if (atalho === "em-preparo") state.status = "preparing";
    else if (atalho === "todos") state.status = "";
    const pagamento = params.get("pagamento") || params.get("payment_status") || "";
    state.payment = pagamento === "pendente" ? "pending" : pagamento === "confirmado" ? "approved" : pagamento === "todos" ? "" : pagamento;
    state.search = params.get("busca") || "";
    const searchInput = $("#orders-search");
    if (searchInput) searchInput.value = state.search;
    syncToolbar();

    searchInput.addEventListener("input", debounce((ev) => {
      state.search = ev.target.value.trim();
      loadOrders();
    }, 350));
    document.querySelectorAll("[data-atalho]").forEach((btn) => btn.addEventListener("click", () => {
      state.status = btn.dataset.atalho === "a-conferir" ? "payment_review" : btn.dataset.atalho === "em-preparo" ? "preparing" : "";
      syncToolbar();
      loadOrders();
    }));
    $("#filter-payment").addEventListener("change", (ev) => {
      state.payment = ev.target.value;
      syncToolbar();
      loadOrders();
    });
    $("#filter-delivery").addEventListener("change", (ev) => {
      state.status = ev.target.value;
      syncToolbar();
      loadOrders();
    });
    $("#btn-clear-order-filters").addEventListener("click", () => {
      state.status = "";
      state.payment = "";
      state.search = "";
      searchInput.value = "";
      syncToolbar();
      loadOrders();
    });
    $("#orders-more").addEventListener("click", () => loadOrders({ reset: false }));
    $("#btn-sync").addEventListener("click", async () => {
      const icon = $("#sync-icon");
      icon.classList.add("animate-spin");
      await loadOrders();
      setTimeout(() => icon.classList.remove("animate-spin"), 350);
    });
    $("#order-drawer-close").addEventListener("click", hideDrawer);
    $("#drawer-overlay").addEventListener("click", hideDrawer);
    document.addEventListener("keydown", (ev) => { if (ev.key === "Escape" && state.activeId) hideDrawer(); });

    const refresh = debounce(() => {
      loadOrders();
      if (state.activeId) openOrder(state.activeId);
    }, 900);
    for (const name of ["order.created", "order.updated", "payment.updated", "payment.receipt"]) Ops.onEvent(name, refresh);

    await loadOrders();

    const orderParam = Number(params.get("order") || 0);
    const paymentParam = Number(params.get("payment") || 0);
    if (orderParam) {
      await openOrder(orderParam);
    } else if (paymentParam) {
      try {
        const payment = await api(`/api/payments/${paymentParam}`);
        if (payment && payment.order_id) await openOrder(payment.order_id);
      } catch (err) {
        toast(`Pagamento não encontrado: ${errorText(err)}`, "warning");
      }
    }
  }

  return { init };
})();
