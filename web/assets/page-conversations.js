"use strict";

window.OpsPage = (() => {
  const {
    $, esc, phoneBR, initials, timeOnly, dateOnly, relative, orderBadge, paymentBadge,
    toast, api, confirmDialog, promptReason, money, debounce, errorText,
  } = Ops;

  const state = {
    conversations: [],
    filter: "all",
    search: "",
    activeId: null,
    detail: null,
    payment: null,
    loading: false,
  };

  const MODE_LABEL = {
    ai: '<span class="inline-flex items-center px-sm py-xs rounded-badge bg-primary-soft text-primary font-label text-label">IA autônoma</span>',
    human: '<span class="inline-flex items-center px-sm py-xs rounded-badge bg-attention-soft text-attention font-label text-label">Atendimento humano</span>',
  };

  const customerName = (conv) => {
    const c = conv && conv.customer;
    if (!c) return "Contato";
    return c.push_name || phoneBR(c.phone) || "Contato";
  };

  function waState() {
    const status = Ops.state.status || {};
    const wa = status.whatsapp || {};
    const el = $("#wa-state");
    if (!el) return;
    const connected = wa.connected && wa.logged_in;
    el.className = `flex items-center gap-xs font-label text-label ${connected ? "text-success" : "text-attention"}`;
    el.innerHTML = `<span class="w-2 h-2 rounded-full ${connected ? "bg-success" : "bg-attention"}"></span>${wa.provider === "none" || wa.provider === "disabled" ? "Desativado" : connected ? "Online" : wa.has_qr ? "Pareando" : "Offline"}`;
    $("#wa-provider").textContent = wa.provider || "none";
    $("#wa-number").textContent = wa.self_jid ? phoneBR(wa.self_jid.split("@")[0]) : "sem sessão";
  }

  function applyFilter() {
    let rows = state.conversations;
    if (state.filter !== "all") rows = rows.filter((c) => c.mode === state.filter);
    const q = state.search.trim().toLowerCase();
    if (q) {
      rows = rows.filter((c) => {
        const name = customerName(c).toLowerCase();
        const phone = (c.customer && c.customer.phone) || "";
        return name.includes(q) || phone.includes(q) || String(c.id) === q;
      });
    }
    renderList(rows);
    const counts = {
      all: state.conversations.length,
      human: state.conversations.filter((c) => c.mode === "human").length,
      ai: state.conversations.filter((c) => c.mode === "ai").length,
    };
    for (const [key, value] of Object.entries(counts)) {
      const el = document.querySelector(`[data-filter-count="${key}"]`);
      if (el) el.textContent = String(value);
    }
  }

  function renderList(rows) {
    const box = $("#conv-list");
    if (!rows.length) {
      box.innerHTML = `<li class="p-md text-muted font-meta text-meta">${state.search ? "Nenhuma conversa encontrada para esta busca." : "Nenhuma conversa neste filtro."}</li>`;
      return;
    }
    box.innerHTML = rows.map((conv) => {
      const active = conv.id === state.activeId;
      const c = conv.customer || {};
      const name = customerName(conv);
      const last = conv.last_message || "Sem mensagens ainda";
      const unread = conv.unread_count > 0
        ? `<span class="min-w-[20px] h-[20px] px-xs rounded-full bg-primary text-surface font-data text-[11px] flex items-center justify-center shrink-0">${conv.unread_count}</span>`
        : "";
      return `<li class="p-md cursor-pointer transition-colors border-l-2 ${active ? "bg-primary-soft border-primary" : "border-transparent hover:bg-canvas"}" data-conv-id="${conv.id}" tabindex="0" role="button" aria-current="${active}" aria-label="Abrir conversa de ${esc(name)}">
<div class="flex items-start justify-between gap-sm mb-xs">
<div class="flex items-center gap-sm min-w-0">
<span class="font-label text-label text-ink truncate">${esc(name)}</span>
${conv.mode === "human" ? '<span class="font-label text-[11px] px-xs py-0.5 rounded-badge bg-attention-soft text-attention shrink-0">Humano</span>' : '<span class="font-label text-[11px] px-xs py-0.5 rounded-badge bg-primary-soft text-primary shrink-0">IA</span>'}
</div>
<span class="font-meta text-meta text-muted shrink-0">${timeOnly(conv.last_message_at || conv.updated_at)}</span>
</div>
<div class="flex items-center justify-between text-muted font-meta text-meta mb-xs gap-sm">
<span class="font-data text-data text-muted truncate">${esc(c.tier ? `Cliente ${c.tier}` : `#${conv.id}`)}</span>
<span class="truncate">${esc(phoneBR(c.phone))}</span>
</div>
<div class="flex items-center justify-between gap-sm">
<p class="font-meta text-meta text-muted line-clamp-1 min-w-0"><span class="font-label text-label text-ink">${conv.mode === "human" ? "Operador" : "IA"}:</span> ${esc(last)}</p>
${unread}
</div>
</li>`;
    }).join("");
    box.querySelectorAll("[data-conv-id]").forEach((el) => {
      const open = () => selectConversation(Number(el.dataset.convId));
      el.addEventListener("click", open);
      el.addEventListener("keydown", (ev) => { if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); open(); } });
    });
  }

  async function loadConversations({ keepSelection = true } = {}) {
    if (state.loading) return;
    state.loading = true;
    try {
      const rows = await api("/api/conversations?limit=100");
      state.conversations = rows || [];
      waState();
      applyFilter();
      if (!keepSelection || !state.activeId) {
        const fromUrl = Number(new URLSearchParams(location.search).get("conversation") || 0);
        const filter = new URLSearchParams(location.search).get("filter");
        if (filter === "human" || filter === "ai") state.filter = filter;
        const target = state.conversations.find((c) => c.id === fromUrl) || state.conversations[0];
        if (target) await selectConversation(target.id);
        else renderEmptyChat();
      } else if (!state.conversations.some((c) => c.id === state.activeId)) {
        state.activeId = null;
        renderEmptyChat();
      }
    } catch (err) {
      $("#conv-list").innerHTML = `<li class="p-md text-danger font-meta text-meta">Falha ao carregar conversas: ${esc(errorText(err))}</li>`;
    } finally {
      state.loading = false;
      syncFilterButtons();
    }
  }

  function syncFilterButtons() {
    document.querySelectorAll("[data-filter]").forEach((btn) => {
      const on = btn.dataset.filter === state.filter;
      const base = "px-sm py-xs rounded-control font-label text-label shrink-0 border transition-colors";
      if (btn.dataset.filter === "all" || btn.dataset.filter === "ai") {
        btn.className = `${base} ${on ? "bg-primary-soft text-primary border-primary/30" : "bg-surface text-ink border-divider hover:bg-canvas"}`;
      } else {
        btn.className = `${base} ${on ? "bg-attention-soft text-attention border-attention/30" : "bg-surface text-ink border-divider hover:bg-canvas"} flex items-center gap-xs`;
      }
    });
  }

  function renderEmptyChat() {
    $("#conv-name").textContent = "Selecione uma conversa";
    $("#conv-avatar").textContent = "—";
    $("#conv-phone").textContent = "—";
    $("#conv-last").textContent = "—";
    $("#conv-mode-badge").classList.add("hidden");
    $("#conv-order-btn").disabled = true;
    $("#mode-toggle").disabled = true;
    $("#resolve-conv").disabled = true;
    $("#resolve-conv").classList.add("hidden");
    $("#msg-send").disabled = true;
    $("#msg-input").disabled = true;
    $("#msg-input").placeholder = "Selecione uma conversa para responder…";
    $("#msg-list").innerHTML = `<div class="h-full flex flex-col items-center justify-center gap-sm text-muted p-lg">
<span class="material-symbols-outlined text-[42px] text-outline">forum</span>
<span class="font-meta text-meta">Escolha uma conversa na fila ao lado.</span></div>`;
    $("#ctx-customer").innerHTML = '<p class="font-meta text-meta text-muted">Selecione uma conversa.</p>';
    $("#ctx-orders").innerHTML = '<p class="font-meta text-meta text-muted">—</p>';
    $("#ctx-payment").innerHTML = '<p class="font-meta text-meta text-muted">Sem pagamento em análise.</p>';
    $("#ctx-actions").replaceChildren();
    $("#composer-hint").textContent = "O envio manual exige assumir a conversa; a IA é pausada automaticamente.";
  }

  async function selectConversation(id) {
    if (!id) return;
    state.activeId = id;
    applyFilter();
    try {
      const detail = await api(`/api/conversations/${id}`);
      if (state.activeId !== id) return;
      state.detail = detail;
      state.payment = null;
      renderChat(detail);
      if (detail.conversation.unread_count > 0) {
        detail.conversation.unread_count = 0;
        await markRead(id);
        await loadConversations();
      }
      await renderContext(detail);
    } catch (err) {
      toast(`Falha ao abrir conversa: ${errorText(err)}`, "error");
    }
  }

  async function markRead(id) {
    try { await api(`/api/conversations/${id}/read`, { method: "POST", body: {}, idempotency: false }); } catch { /* opcional */ }
  }

  function renderChat(detail) {
    const conv = detail.conversation;
    const c = conv.customer || {};
    const name = customerName(conv);
    $("#conv-avatar").textContent = initials(name);
    $("#conv-name").textContent = name;
    $("#conv-phone").textContent = phoneBR(c.phone);
    $("#conv-last").textContent = c.blocked ? "Cliente bloqueado" : c.tier ? `Tier ${c.tier}` : `Conversa #${conv.id}`;
    const badge = $("#conv-mode-badge");
    badge.className = "";
    badge.innerHTML = MODE_LABEL[conv.mode] || "";
    badge.classList.remove("hidden");
    $("#conv-order-btn").disabled = !(detail.orders && detail.orders.length);
    $("#conv-order-link").classList.remove("hidden");
    $("#mode-toggle").disabled = false;
    const resolve = $("#resolve-conv");
    resolve.disabled = conv.mode !== "human";
    resolve.classList.toggle("hidden", conv.mode !== "human");
    $("#msg-send").disabled = false;
    $("#msg-input").disabled = false;
    $("#msg-input").placeholder = conv.mode === "human" ? `Responder como operador…` : "Assuma a conversa para responder…";
    const toggleLabel = $("#mode-toggle-label");
    toggleLabel.textContent = conv.mode === "human" ? "Devolver à IA" : "Assumir";
    $("#mode-toggle").querySelector(".material-symbols-outlined").textContent = conv.mode === "human" ? "smart_toy" : "support_agent";
    $("#composer-hint").textContent = conv.mode === "human"
      ? "Modo humano: a IA está pausada para esta conversa. O envio será feito pelo WhatsApp conectado."
      : "O envio manual exige assumir a conversa; a IA é pausada automaticamente.";
    renderMessages(detail.messages || []);
  }

  function renderMessages(messages) {
    const box = $("#msg-list");
    if (!messages.length) {
      box.innerHTML = `<div class="h-full flex flex-col items-center justify-center gap-sm text-muted p-lg">
<span class="material-symbols-outlined text-[42px] text-outline">chat_bubble</span>
<span class="font-meta text-meta">Nenhuma mensagem nesta conversa ainda.</span></div>`;
      return;
    }
    const ordered = [...messages].sort((a, b) => new Date(a.created_at) - new Date(b.created_at));
    let lastDay = "";
    const parts = [];
    for (const msg of ordered) {
      const day = dateOnly(msg.created_at);
      if (day !== lastDay) {
        parts.push(`<div class="flex items-center justify-center my-sm"><span class="font-meta text-meta text-muted bg-surface px-sm py-xs rounded-full border border-divider">${esc(day)}</span></div>`);
        lastDay = day;
      }
      const out = msg.direction === "out";
      const author = msg.author === "bot" ? "IA" : msg.author === "human" ? "Operador" : msg.author === "system" ? "Sistema" : "Cliente";
      const isSystem = msg.author === "system";
      if (isSystem) {
        parts.push(`<div class="flex items-center justify-center my-xs"><div class="px-sm py-xs rounded-control bg-canvas text-muted font-meta text-meta border border-divider max-w-2xl text-center whitespace-pre-wrap">${esc(msg.body)}</div></div>`);
        continue;
      }
      parts.push(`<div class="flex flex-col ${out ? "items-end" : "items-start"} px-md">
<div class="flex items-center gap-sm mb-xs ${out ? "flex-row-reverse" : ""}">
<span class="font-label text-label ${out ? "text-primary" : "text-ink"}">${esc(author)}</span>
<span class="font-meta text-meta text-muted">${timeOnly(msg.created_at)}</span>
${msg.media_kind ? `<span class="font-label text-[11px] px-xs py-0.5 rounded-badge bg-canvas text-muted border border-divider">${esc(msg.media_kind)}</span>` : ""}
</div>
<div class="max-w-xl p-sm rounded-control ${out ? "rounded-br-none bg-primary text-surface" : "rounded-bl-none bg-surface border border-divider text-ink"} font-body text-body shadow-sm whitespace-pre-wrap break-words">${esc(msg.body)}</div>
</div>`);
    }
    box.innerHTML = `<div class="p-lg space-y-md flex flex-col">${parts.join("")}</div>`;
    box.scrollTop = box.scrollHeight;
  }

  async function renderContext(detail) {
    const conv = detail.conversation;
    const c = conv.customer || {};
    const tierLabel = c.tier ? c.tier.toUpperCase() : "—";
    $("#ctx-customer").innerHTML = `
<div class="flex items-center justify-between gap-sm">
<span class="font-label text-label text-ink">${esc(customerName(conv))}</span>
${c.blocked ? Ops.badge("Bloqueado", "bg-danger-soft text-danger") : Ops.badge("Ativo", "bg-success-soft text-success")}
</div>
<div class="flex items-center justify-between font-meta text-meta"><span class="text-muted">Telefone</span><span class="font-data text-data text-ink">${esc(phoneBR(c.phone))}</span></div>
<div class="flex items-center justify-between font-meta text-meta"><span class="text-muted">Tier</span><span class="font-data text-data text-ink">${esc(tierLabel)}</span></div>
<div class="flex items-center justify-between font-meta text-meta"><span class="text-muted">Pedidos pagos</span><span class="font-data text-data text-ink">${c.orders_paid ?? 0}</span></div>
<div class="flex items-center justify-between font-meta text-meta"><span class="text-muted">Total gasto</span><span class="font-data text-data text-ink">${esc(money(c.total_spent_cents, c.total_spent_brl))}</span></div>
<div class="flex items-center justify-between font-meta text-meta"><span class="text-muted">Strikes</span><span class="font-data text-data ${c.strikes ? "text-attention" : "text-ink"}">${c.strikes ?? 0}</span></div>
${c.blocked ? `<p class="text-danger font-meta text-meta pt-xs">${esc(c.blocked_reason || "Cliente bloqueado para novos atendimentos.")}</p>` : ""}`;

    const orders = detail.orders || [];
    $("#ctx-orders").innerHTML = orders.length
      ? orders.slice(0, 4).map((o) => `<button type="button" class="w-full text-left p-sm rounded-control bg-canvas hover:bg-surface border border-divider flex items-center justify-between gap-sm" data-order-open="${o.id}">
<span class="flex flex-col"><span class="font-data text-data text-ink">#${esc(o.code)}</span><span class="font-meta text-meta text-muted">${esc(o.total_brl)} · ${esc(dateTimeShort(o.created_at))}</span></span>
${orderBadge(o)}
</button>`).join("")
      : '<p class="font-meta text-meta text-muted">Nenhum pedido registrado.</p>';
    $("#ctx-orders").querySelectorAll("[data-order-open]").forEach((el) => el.addEventListener("click", () => {
      location.href = `pedidos.html?order=${el.dataset.orderOpen}`;
    }));

    const latest = orders[0];
    const paymentBox = $("#ctx-payment");
    const actions = $("#ctx-actions");
    actions.replaceChildren();
    paymentBox.innerHTML = '<p class="font-meta text-meta text-muted">Carregando pagamento…</p>';
    if (!latest) {
      paymentBox.innerHTML = '<p class="font-meta text-meta text-muted">Nenhum pedido recente.</p>';
      return;
    }
    try {
      const order = await api(`/api/orders/${latest.id}`);
      if (state.activeId !== conv.id) return;
      state.payment = order.payment || null;
      paymentBox.innerHTML = `
<div class="flex items-center justify-between mb-xs"><span class="font-meta text-meta text-muted">Pedido</span><span class="font-data text-data text-primary">#${esc(order.code)}</span></div>
<div class="flex items-baseline justify-between mb-xs"><span class="font-meta text-meta text-muted">Total</span><span class="font-data text-data text-ink">${esc(order.total_brl)}</span></div>
<div class="flex items-center justify-between font-meta text-meta mb-xs"><span class="text-muted">Status</span>${orderBadge(order)}</div>
<div class="flex items-center justify-between font-meta text-meta mb-xs"><span class="text-muted">Pagamento</span>${paymentBadge(order.payment)}</div>
${order.payment && order.payment.receipt ? `<a class="mt-xs inline-flex items-center gap-xs font-label text-label text-primary hover:underline" href="${esc(order.payment.receipt.download_url)}" target="_blank" rel="noopener"><span class="material-symbols-outlined text-[16px]">description</span> Abrir comprovante</a>` : ""}
${order.payment && order.payment.reject_reason ? `<p class="mt-xs text-danger font-meta text-meta">Recusado: ${esc(order.payment.reject_reason)}</p>` : ""}`;

      if (order.payment && order.payment.status === "pending") {
        const approve = document.createElement("button");
        approve.type = "button";
        approve.className = "w-full min-h-[44px] px-md py-sm rounded-control bg-primary hover:bg-primary-hover text-surface font-label text-label flex items-center justify-center gap-sm";
        approve.innerHTML = '<span class="material-symbols-outlined text-[18px]">check_circle</span>Aprovar pagamento';
        approve.addEventListener("click", async () => {
          if (!await confirmDialog({ title: "Aprovar pagamento?", message: `Confirme a aprovação do comprovante do pedido #${order.code} (${order.total_brl}). A ação fica registrada na auditoria.`, confirmLabel: "Aprovar" })) return;
          try {
            await api(`/api/payments/${order.payment.id}/approve`, { method: "POST", body: {} });
            toast("Pagamento aprovado.", "success");
            await selectConversation(conv.id);
          } catch (err) { toast(errorText(err), "error"); }
        });
        const reject = document.createElement("button");
        reject.type = "button";
        reject.className = "w-full min-h-[44px] px-md py-sm rounded-control bg-surface border border-danger/40 text-danger hover:bg-danger-soft font-label text-label flex items-center justify-center gap-sm";
        reject.innerHTML = '<span class="material-symbols-outlined text-[18px]">cancel</span>Recusar comprovante';
        reject.addEventListener("click", async () => {
          const reason = await promptReason({ title: "Recusar comprovante", label: "Motivo da recusa", confirmLabel: "Recusar", danger: true });
          if (!reason) return;
          try {
            await api(`/api/payments/${order.payment.id}/reject`, { method: "POST", body: { reason } });
            toast("Comprovante recusado; o cliente poderá reenviar.", "success");
            await selectConversation(conv.id);
          } catch (err) { toast(errorText(err), "error"); }
        });
        actions.append(approve, reject);
      }

      const advance = async (status, label) => {
        try {
          await api(`/api/orders/${order.id}/status`, { method: "PATCH", body: { status, expected_version: order.version } });
          toast(`Pedido #${order.code}: ${label}.`, "success");
          await selectConversation(conv.id);
        } catch (err) { toast(errorText(err), "error"); }
      };
      const addOrderAction = (status, label, icon, primary = false) => {
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = primary
          ? "w-full min-h-[44px] px-md py-sm rounded-control bg-primary hover:bg-primary-hover text-surface font-label text-label flex items-center justify-center gap-sm"
          : "w-full min-h-[44px] px-md py-sm rounded-control bg-surface border border-outline text-ink hover:bg-canvas font-label text-label flex items-center justify-center gap-sm";
        btn.innerHTML = `<span class="material-symbols-outlined text-[18px]">${icon}</span>${label}`;
        btn.addEventListener("click", () => advance(status, label.toLowerCase()));
        actions.append(btn);
      };
      if (order.payment && order.payment.status === "approved") {
        if (order.status === "paid_confirmed") addOrderAction("preparing", "Iniciar preparo", "skillet", true);
        if (order.status === "preparing") addOrderAction("out_for_delivery", "Saiu para entrega", "moped", true);
        if (order.status === "out_for_delivery") addOrderAction("delivered", "Marcar entregue", "check_circle", true);
      }
      if (["awaiting_payment", "payment_review", "paid_confirmed", "preparing", "out_for_delivery"].includes(order.status)) {
        const cancel = document.createElement("button");
        cancel.type = "button";
        cancel.className = "w-full min-h-[44px] px-md py-sm rounded-control bg-surface border border-divider text-muted hover:bg-canvas font-label text-label flex items-center justify-center gap-sm";
        cancel.innerHTML = '<span class="material-symbols-outlined text-[18px]">block</span>Cancelar pedido';
        cancel.addEventListener("click", async () => {
          const reason = await promptReason({ title: `Cancelar pedido #${order.code}`, label: "Motivo do cancelamento", confirmLabel: "Cancelar pedido", danger: true });
          if (!reason) return;
          try {
            await api(`/api/orders/${order.id}/cancel`, { method: "POST", body: { reason, expected_version: order.version } });
            toast("Pedido cancelado e estoque devolvido.", "success");
            await selectConversation(conv.id);
          } catch (err) { toast(errorText(err), "error"); }
        });
        actions.append(cancel);
      }
    } catch (err) {
      paymentBox.innerHTML = `<p class="font-meta text-meta text-danger">${esc(errorText(err))}</p>`;
    }
  }

  const dateTimeShort = (iso) => Ops.dateTime(iso);

  async function toggleMode() {
    const d = state.detail;
    if (!d) return;
    const conv = d.conversation;
    const target = conv.mode === "human" ? "ai" : "human";
    if (target === "ai") {
      const ok = await confirmDialog({
        title: "Devolver para a IA?",
        message: "A IA volta a responder automaticamente esta conversa. O histórico é preservado.",
        confirmLabel: "Devolver",
      });
      if (!ok) return;
    }
    try {
      await api(`/api/conversations/${conv.id}/mode`, { method: "PATCH", body: { mode: target }, idempotency: false });
      toast(target === "human" ? "Conversa assumida por humano." : "Conversa devolvida à IA.", "success");
      await selectConversation(conv.id);
      await loadConversations();
    } catch (err) { toast(errorText(err), "error"); }
  }

  async function resolveConversation() {
    const d = state.detail;
    if (!d || d.conversation.mode !== "human") return;
    const conv = d.conversation;
    const ok = await confirmDialog({
      title: "Resolver conversa?",
      message: "A conversa sai da fila humana e volta para a IA. O histórico e o cliente são preservados.",
      confirmLabel: "Resolver",
    });
    if (!ok) return;
    try {
      await api(`/api/conversations/${conv.id}/mode`, { method: "PATCH", body: { mode: "ai" }, idempotency: false });
      toast("Conversa resolvida e devolvida à IA.", "success");
      await selectConversation(conv.id);
      await loadConversations();
    } catch (err) { toast(errorText(err), "error"); }
  }

  async function sendMessage() {
    const input = $("#msg-input");
    const body = input.value.trim();
    if (!body || !state.activeId) return;
    const detail = state.detail;
    if (!detail) return;
    if (detail.conversation.mode !== "human") {
      const ok = await confirmDialog({
        title: "Assumir a conversa?",
        message: "Para responder manualmente é necessário assumir a conversa. A IA será pausada e o cliente receberá sua mensagem pelo WhatsApp.",
        confirmLabel: "Assumir e enviar",
      });
      if (!ok) return;
      try {
        await api(`/api/conversations/${state.activeId}/mode`, { method: "PATCH", body: { mode: "human" }, idempotency: false });
      } catch (err) { toast(errorText(err), "error"); return; }
    }
    const btn = $("#msg-send");
    btn.disabled = true;
    try {
      await api(`/api/conversations/${state.activeId}/messages`, { method: "POST", body: { body } });
      input.value = "";
      await selectConversation(state.activeId);
      await loadConversations();
    } catch (err) {
      toast(errorText(err), "error");
    } finally {
      btn.disabled = false;
    }
  }

  async function init() {
    waState();
    const filterFromUrl = new URLSearchParams(location.search).get("filter");
    if (filterFromUrl === "human" || filterFromUrl === "ai") state.filter = filterFromUrl;
    syncFilterButtons();
    $("#conv-search").addEventListener("input", Ops.debounce((ev) => {
      state.search = ev.target.value;
      applyFilter();
    }, 200));
    document.querySelectorAll("[data-filter]").forEach((btn) => btn.addEventListener("click", () => {
      state.filter = btn.dataset.filter;
      syncFilterButtons();
      applyFilter();
    }));
    $("#mode-toggle").addEventListener("click", toggleMode);
    $("#resolve-conv").addEventListener("click", resolveConversation);
    $("#msg-send").addEventListener("click", sendMessage);
    $("#msg-input").addEventListener("keydown", (ev) => {
      if (ev.key === "Enter" && !ev.shiftKey) { ev.preventDefault(); sendMessage(); }
    });
    document.querySelectorAll("[data-quick]").forEach((btn) => btn.addEventListener("click", () => {
      const input = $("#msg-input");
      input.value = btn.dataset.quick;
      input.focus();
    }));
    $("#conv-order-btn").addEventListener("click", () => {
      const orders = state.detail && state.detail.orders;
      if (orders && orders.length) location.href = `pedidos.html?order=${orders[0].id}`;
    });

    const refresh = Ops.debounce(async () => {
      await loadConversations();
      if (state.activeId) await selectConversation(state.activeId);
    }, 500);
    Ops.onEvent("message.inbound", refresh);
    Ops.onEvent("message.outbound", refresh);
    Ops.onEvent("conversation.updated", refresh);
    Ops.onEvent("payment.updated", refresh);
    Ops.onEvent("payment.receipt", refresh);
    Ops.onEvent("whatsapp.status", () => {
      waState();
      loadConversations();
    });
    document.addEventListener("ops:event", (ev) => {
      if (ev.detail.name === "order.updated" && state.activeId) refresh();
    });

    await loadConversations({ keepSelection: Boolean(new URLSearchParams(location.search).get("conversation")) });
  }

  return { init };
})();
