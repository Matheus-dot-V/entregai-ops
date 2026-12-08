"use strict";

/* Núcleo do painel Entregaí Ops: sessão, CSRF, step-up, API, SSE e utilidades. */
(() => {
  const state = {
    csrf: "",
    user: null,
    permissions: [],
    stepUpUntil: null,
    status: null,
    metrics: null,
    stream: null,
    page: document.body ? document.body.dataset.page || "" : "",
    listeners: new Map(),
  };

  const $ = (sel, root = document) => root.querySelector(sel);
  const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

  const esc = (value) =>
    String(value ?? "").replace(/[&<>"']/g, (ch) => ({
      "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
    }[ch]));

  const pad = (n) => String(n).padStart(2, "0");

  const money = (cents, brl) => {
    if (typeof brl === "string" && brl.trim()) return brl;
    const n = Number(cents || 0) / 100;
    return n.toLocaleString("pt-BR", { style: "currency", currency: "BRL" });
  };

  const dateTime = (iso) => {
    if (!iso) return "—";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return "—";
    return `${pad(d.getDate())}/${pad(d.getMonth() + 1)} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  };

  const dateOnly = (iso) => {
    if (!iso) return "—";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return "—";
    return d.toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit", year: "numeric" });
  };

  const timeOnly = (iso) => {
    if (!iso) return "—";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return "—";
    return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  };

  const relative = (iso) => {
    if (!iso) return "—";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return "—";
    const sec = Math.max(0, Math.round((Date.now() - d.getTime()) / 1000));
    if (sec < 60) return "agora";
    if (sec < 3600) return `há ${Math.floor(sec / 60)} min`;
    if (sec < 86400) return `há ${Math.floor(sec / 3600)} h`;
    return `há ${Math.floor(sec / 86400)} d`;
  };

  const initials = (name) => {
    const parts = String(name || "?").trim().split(/\s+/).filter(Boolean);
    if (!parts.length) return "?";
    return (parts[0][0] + (parts.length > 1 ? parts[parts.length - 1][0] : "")).toUpperCase();
  };

  const phoneBR = (raw) => {
    if (!raw) return "—";
    let d = String(raw).replace(/\D/g, "");
    if (d.startsWith("55") && d.length > 11) d = d.slice(2);
    if (d.length === 11) return `+55 (${d.slice(0, 2)}) ${d.slice(2, 7)}-${d.slice(7)}`;
    if (d.length === 10) return `+55 (${d.slice(0, 2)}) ${d.slice(2, 6)}-${d.slice(6)}`;
    return raw;
  };

  const debounce = (fn, wait = 300) => {
    let timer;
    return (...args) => {
      clearTimeout(timer);
      timer = setTimeout(() => fn(...args), wait);
    };
  };

  const ORDER_BADGE = {
    awaiting_payment: "bg-attention-soft text-attention",
    payment_review: "bg-attention-soft text-attention",
    paid_confirmed: "bg-success-soft text-success",
    preparing: "bg-primary-soft text-primary",
    out_for_delivery: "bg-primary-soft text-primary",
    delivered: "bg-success-soft text-success",
    cancelled: "bg-danger-soft text-danger",
    expired: "bg-canvas text-muted",
  };

  const PAYMENT_BADGE = {
    pending: "bg-attention-soft text-attention",
    approved: "bg-success-soft text-success",
    rejected: "bg-danger-soft text-danger",
  };

  const badge = (label, cls) =>
    `<span class="inline-flex items-center px-sm py-xs rounded-badge font-label text-label ${cls || "bg-canvas text-muted border border-divider"}">${esc(label)}</span>`;

  const orderBadge = (order) => badge(order.status_label || order.status, ORDER_BADGE[order.status]);
  const paymentBadge = (payment) => payment ? badge(payment.status_label || payment.status, PAYMENT_BADGE[payment.status]) : badge("Sem pagamento", "");

  const emptyRow = (message, cols = 1) =>
    `<div class="p-md rounded-control bg-canvas text-muted font-meta text-meta">${esc(message)}</div>`;

  const errorText = (err) => (err && err.message) || "Falha inesperada";

  /* ---------------------------------------------------------------- toasts */

  function toast(message, kind = "info", timeout = 4200) {
    let box = $("#toast-stack");
    if (!box) {
      box = document.createElement("div");
      box.id = "toast-stack";
      box.className = "fixed bottom-lg right-lg z-[80] flex flex-col gap-sm items-end pointer-events-none";
      document.body.append(box);
    }
    const tone = {
      success: "bg-success-soft text-success border-success/30",
      error: "bg-danger-soft text-danger border-danger/30",
      warning: "bg-attention-soft text-attention border-attention/30",
      info: "bg-surface text-ink border-divider",
    }[kind] || "bg-surface text-ink border-divider";
    const el = document.createElement("div");
    el.className = `pointer-events-auto max-w-md px-md py-sm rounded-control border shadow-lg font-meta text-meta ${tone}`;
    el.setAttribute("role", "status");
    el.textContent = message;
    box.append(el);
    setTimeout(() => {
      el.classList.add("opacity-0", "transition-opacity");
      setTimeout(() => el.remove(), 250);
    }, timeout);
  }

  /* --------------------------------------------------------------- overlaid */

  function modal({ title, body, actions = [], wide = false, onMount }) {
    return new Promise((resolve) => {
      const overlay = document.createElement("div");
      overlay.className = "fixed inset-0 z-[70] bg-ink/40 backdrop-blur-sm flex items-center justify-center p-md";
      const card = document.createElement("div");
      card.className = `w-full ${wide ? "max-w-3xl" : "max-w-lg"} max-h-[calc(100vh-4rem)] overflow-y-auto bg-surface rounded-panel shadow-xl border border-divider`;
      card.setAttribute("role", "dialog");
      card.setAttribute("aria-modal", "true");
      const head = document.createElement("div");
      head.className = "flex items-start justify-between gap-sm p-lg border-b border-divider";
      head.innerHTML = `<h2 class="font-section text-section text-ink">${esc(title)}</h2>`;
      const close = document.createElement("button");
      close.type = "button";
      close.className = "inline-flex items-center justify-center w-[44px] h-[44px] rounded-control text-muted hover:bg-canvas shrink-0";
      close.innerHTML = '<span class="material-symbols-outlined text-[20px]">close</span>';
      close.setAttribute("aria-label", "Fechar");
      head.append(close);
      const content = document.createElement("div");
      content.className = "p-lg";
      if (typeof body === "string") content.innerHTML = body;
      else if (body) content.append(body);
      const foot = document.createElement("div");
      foot.className = "flex flex-wrap items-center justify-end gap-sm p-lg border-t border-divider bg-canvas";
      card.append(head, content, foot);
      overlay.append(card);
      document.body.append(overlay);

      const finish = (value) => {
        overlay.remove();
        document.removeEventListener("keydown", onKey);
        resolve(value);
      };
      const onKey = (ev) => { if (ev.key === "Escape") finish(null); };
      document.addEventListener("keydown", onKey);
      close.addEventListener("click", () => finish(null));
      overlay.addEventListener("click", (ev) => { if (ev.target === overlay) finish(null); });

      for (const action of actions) {
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = action.primary
          ? "min-h-[44px] px-md py-sm rounded-control bg-primary hover:bg-primary-hover active:bg-primary-pressed text-surface font-label text-label inline-flex items-center gap-sm disabled:opacity-50 disabled:pointer-events-none"
          : action.danger
            ? "min-h-[44px] px-md py-sm rounded-control bg-surface border border-danger/40 text-danger hover:bg-danger-soft font-label text-label inline-flex items-center gap-sm disabled:opacity-50"
            : "min-h-[44px] px-md py-sm rounded-control bg-surface border border-outline text-ink hover:bg-canvas font-label text-label inline-flex items-center gap-sm disabled:opacity-50";
        if (action.icon) btn.innerHTML = `<span class="material-symbols-outlined text-[18px]">${esc(action.icon)}</span>`;
        btn.append(document.createTextNode(action.label));
        btn.addEventListener("click", async () => {
          if (!action.onClick) { finish(action.value); return; }
          btn.disabled = true;
          try {
            const result = await action.onClick(content);
            if (result !== false) finish(result === undefined ? action.value : result);
          } catch (err) {
            toast(errorText(err), "error");
          } finally {
            btn.disabled = false;
          }
        });
        foot.append(btn);
      }
      if (!actions.length) {
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "min-h-[44px] px-md py-sm rounded-control bg-surface border border-outline text-ink hover:bg-canvas font-label text-label";
        btn.textContent = "Fechar";
        btn.addEventListener("click", () => finish(null));
        foot.append(btn);
      }
      if (onMount) onMount(content, finish);
      const first = card.querySelector("input, select, textarea, button");
      if (first) first.focus();
    });
  }

  function confirmDialog({ title = "Confirmar ação", message, confirmLabel = "Confirmar", danger = false }) {
    return modal({
      title,
      body: `<p class="font-body text-body text-muted whitespace-pre-line">${esc(message)}</p>`,
      actions: [
        { label: "Cancelar", value: false },
        { label: confirmLabel, value: true, primary: !danger, danger },
      ],
    }).then((v) => v === true);
  }

  async function promptReason({ title, label = "Motivo", confirmLabel = "Confirmar", danger = false, min = 3 }) {
    return modal({
      title,
      body: `<label class="block font-label text-label text-ink mb-xs" for="reason-field">${esc(label)}</label>
        <textarea id="reason-field" rows="4" maxlength="300" class="w-full px-md py-sm rounded-control border border-outline bg-surface font-body text-body text-ink placeholder:text-muted focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none" placeholder="Descreva o motivo (mínimo ${min} caracteres)"></textarea>
        <p class="mt-xs font-meta text-meta text-muted">O motivo fica registrado na auditoria.</p>`,
      actions: [
        { label: "Cancelar", value: null },
        {
          label: confirmLabel, danger, primary: !danger,
          onClick: (content) => {
            const value = content.querySelector("#reason-field").value.trim();
            if (value.length < min) {
              toast(`Informe ao menos ${min} caracteres.`, "warning");
              return false;
            }
            return value;
          },
        },
      ],
    });
  }

  /* ----------------------------------------------------------------- step-up */

  async function stepUp(force = false) {
    const until = state.stepUpUntil ? new Date(state.stepUpUntil).getTime() : 0;
    if (!force && until > Date.now() + 5000) return true;
    const password = await modal({
      title: "Confirmar identidade",
      body: `<p class="font-meta text-meta text-muted mb-md">Esta ação exige confirmação de senha (step-up). A autorização vale por alguns minutos.</p>
        <label class="block font-label text-label text-ink mb-xs" for="stepup-password">Senha atual</label>
        <input id="stepup-password" type="password" autocomplete="current-password" class="w-full min-h-[44px] px-md py-sm rounded-control border border-outline bg-surface font-body text-body text-ink focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none" />`,
      actions: [
        { label: "Cancelar", value: null },
        {
          label: "Autorizar", primary: true, icon: "lock_open",
          onClick: async (content) => {
            const password = content.querySelector("#stepup-password").value;
            if (!password) { toast("Informe a senha.", "warning"); return false; }
            const resp = await fetch("/api/auth/step-up", {
              method: "POST",
              credentials: "same-origin",
              headers: { "Content-Type": "application/json", "X-CSRF-Token": state.csrf },
              body: JSON.stringify({ password }),
            });
            const data = await resp.json().catch(() => null);
            if (!resp.ok) throw new Error((data && data.message) || "Não foi possível autorizar.");
            state.stepUpUntil = data.data.step_up_until;
            toast("Ação autorizada.", "success");
            return true;
          },
        },
      ],
    });
    return password === true;
  }

  /* -------------------------------------------------------------------- API */

  class ApiError extends Error {
    constructor(status, code, message, details) {
      super(message);
      this.status = status;
      this.code = code;
      this.details = details;
    }
  }

  const newKey = () => {
    if (window.crypto && crypto.randomUUID) return crypto.randomUUID();
    return `idem-${Date.now()}-${Math.random().toString(16).slice(2)}`;
  };

  async function rawRequest(path, options = {}) {
    const method = (options.method || "GET").toUpperCase();
    const headers = new Headers(options.headers || {});
    let body = options.body;
    if (body !== undefined && body !== null && !(body instanceof FormData) && typeof body !== "string") {
      headers.set("Content-Type", "application/json");
      body = JSON.stringify(body);
    }
    if (method !== "GET" && method !== "HEAD") {
      if (state.csrf) headers.set("X-CSRF-Token", state.csrf);
      if (options.idempotency !== false) headers.set("Idempotency-Key", options.idempotencyKey || newKey());
    }
    const resp = await fetch(path, {
      method, headers, body, credentials: "same-origin",
      signal: options.signal,
    });
    const text = await resp.text();
    let payload = null;
    try { payload = text ? JSON.parse(text) : null; } catch { payload = null; }
    if (!resp.ok) {
      const code = payload && payload.code ? payload.code : `http_${resp.status}`;
      const message = payload && payload.message ? payload.message : `Falha HTTP ${resp.status}`;
      throw new ApiError(resp.status, code, message, payload && payload.details);
    }
    return payload;
  }

  async function api(path, options = {}) {
    try {
      const result = await rawRequest(path, options);
      return result ? result.data : null;
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 401 && state.page !== "login") {
          redirectToLogin();
          throw err;
        }
        if (err.code === "step_up_required" && options.stepUp !== false) {
          const ok = await stepUp(true);
          if (!ok) throw new Error("Ação cancelada: confirmação de senha não fornecida.");
          const retry = await rawRequest(path, { ...options, stepUp: false, idempotencyKey: newKey() });
          return retry ? retry.data : null;
        }
      }
      throw err;
    }
  }

  function redirectToLogin() {
    const next = encodeURIComponent(location.pathname + location.search);
    location.replace(`login.html?next=${next}`);
  }

  /* ------------------------------------------------------------------- shell */

  function setText(sel, value) {
    const el = $(sel);
    if (el) el.textContent = value;
  }

  function fillShell() {
    if (!state.user) return;
    $$("[data-user-name]").forEach((el) => { el.textContent = state.user.name; });
    $$("[data-user-role]").forEach((el) => { el.textContent = state.user.role === "admin" ? "Administrador" : "Operador"; });
    $$("[data-user-avatar]").forEach((el) => { el.textContent = initials(state.user.name); });
    const first = state.user.name.split(/\s+/)[0] || "equipe";
    setText("[data-user-first-name]", first);
  }

  function applyStatus(status) {
    state.status = status;
    const store = status.store || {};
    $$("[data-store-label]").forEach((el) => {
      el.textContent = store.name || "Loja";
      el.title = store.closed_reason || "";
    });
    const badge = $("[data-store-badge]");
    if (badge) {
      badge.className = `inline-flex items-center gap-xs px-sm py-xs rounded-badge border font-label text-[12px] sm:text-label ${
        store.open
          ? "bg-success-soft text-success border-success/20"
          : "bg-danger-soft text-danger border-danger/20"
      }`;
      const dot = badge.querySelector("span");
      if (dot) dot.className = `w-2 h-2 rounded-full ${store.open ? "bg-success" : "bg-danger"}`;
    }
    setText("[data-app-version]", status.version || "—");
    const wa = status.whatsapp || {};
    const connected = Boolean(wa.connected && wa.logged_in);
    const disabled = wa.provider === "none" || wa.provider === "disabled";
    const waPill = $("[data-wa-pill]");
    if (waPill) {
      waPill.className = `hidden md:inline-flex items-center gap-xs px-sm py-xs rounded-badge border font-label text-label ${
        disabled ? "bg-canvas text-muted border-divider"
          : connected ? "bg-success-soft text-success border-success/20"
            : "bg-attention-soft text-attention border-attention/20"
      }`;
      const dot = waPill.querySelector("span");
      if (dot) dot.className = `w-2 h-2 rounded-full ${disabled ? "bg-outline" : connected ? "bg-success" : "bg-attention"}`;
    }
    $$("[data-wa-label]").forEach((el) => {
      el.textContent = disabled ? "WhatsApp desativado" : connected ? "WhatsApp conectado" : wa.has_qr ? "Aguardando pareamento" : "WhatsApp desconectado";
    });
    $$("[data-guard-dot]").forEach((el) => { el.className = `w-2 h-2 rounded-full ${connected ? "bg-success" : "bg-attention"}`; });
    $$("[data-guard-label]").forEach((el) => {
      el.textContent = disabled ? "WhatsApp desativado" : connected ? "WhatsApp conectado" : wa.has_qr ? "Aguardando pareamento" : "WhatsApp desconectado";
    });
    setText("[data-system-state]", store.open ? "Loja aberta" : "Loja fechada");
    setText("[data-system-pill]", store.open ? "Aberta agora" : store.closed_reason || "Fechada");
    setText("[data-greeting]", store.open ? "Operação ativa" : "Loja fechada");
  }

  async function refreshBadges() {
    try {
      const metrics = await api("/api/metrics/overview");
      state.metrics = metrics;
      setText('[data-badge="conversations"]', String(metrics.today.human_chats));
      setText('[data-badge="orders"]', String(metrics.open_orders));
    } catch { /* mantém últimos valores */ }
  }

  async function loadShellData() {
    fillShell();
    try {
      const [status, version] = await Promise.all([
        api("/api/system/status"),
        fetch("/version", { credentials: "same-origin" }).then((r) => r.json()).catch(() => null),
      ]);
      if (version && version.data) setText("[data-app-version]", version.data.version);
      applyStatus(status);
    } catch (err) {
      toast(`Falha ao carregar estado do sistema: ${errorText(err)}`, "error");
    }
    await refreshBadges();
    updateClock();
    setInterval(updateClock, 1000);
    startStream();
  }

  function updateClock() {
    const now = new Date();
    const time = `${pad(now.getHours())}:${pad(now.getMinutes())}:${pad(now.getSeconds())} BRT`;
    $$("[data-clock], [data-side-clock]").forEach((el) => { el.textContent = time; });
    $$("[data-today-label]").forEach((el) => {
      el.textContent = now.toLocaleDateString("pt-BR", { weekday: "long", day: "2-digit", month: "long" });
    });
    $$("[data-sync-clock]").forEach((el) => { el.textContent = time.slice(0, 8); });
  }

  function setupMobileNav() {
    const sidebar = $("#app-sidebar");
    const backdrop = $("#mobile-nav-backdrop");
    const open = $("#open-mobile-nav");
    const close = $("#close-mobile-nav");
    if (!sidebar) return;
    const show = (on) => {
      sidebar.classList.toggle("-translate-x-full", !on);
      if (backdrop) backdrop.classList.toggle("hidden", !on);
    };
    if (open) open.addEventListener("click", () => show(true));
    if (close) close.addEventListener("click", () => show(false));
    if (backdrop) backdrop.addEventListener("click", () => show(false));
    document.addEventListener("keydown", (ev) => { if (ev.key === "Escape") show(false); });
  }

  /* --------------------------------------------------------------------- SSE */

  function startStream() {
    if (state.stream) state.stream.close();
    const stream = new EventSource("/api/events");
    state.stream = stream;
    const names = [
      "message.inbound", "message.outbound", "conversation.updated",
      "order.created", "order.updated", "payment.updated", "payment.receipt",
      "whatsapp.status", "whatsapp.qr", "customer.blocked", "customer.unblocked",
    ];
    for (const name of names) {
      stream.addEventListener(name, (ev) => {
        let payload = null;
        try { payload = ev.data ? JSON.parse(ev.data) : null; } catch { payload = null; }
        const detail = { name, payload, at: new Date() };
        document.dispatchEvent(new CustomEvent("ops:event", { detail }));
        const handlers = state.listeners.get(name) || [];
        for (const fn of handlers) {
          try { fn(payload); } catch (err) { console.error(err); }
        }
        if (name.startsWith("order.") || name.startsWith("payment.") || name.startsWith("message.") || name === "conversation.updated") {
          refreshBadges();
        }
      });
    }
    stream.onerror = () => { /* EventSource reconecta sozinho. */ };
  }

  function onEvent(name, fn) {
    if (!state.listeners.has(name)) state.listeners.set(name, []);
    state.listeners.get(name).push(fn);
  }

  /* ------------------------------------------------------------------ login */

  async function initLogin() {
    const form = $("#login-form");
    const error = $("#login-error");
    const btn = $("#login-submit");
    try {
      const resp = await fetch("/api/auth/me", { credentials: "same-origin" });
      if (resp.ok) {
        const next = new URLSearchParams(location.search).get("next");
        location.replace(safeNext(next) || "index.html");
        return;
      }
    } catch { /* mostra formulário */ }
    const next = safeNext(new URLSearchParams(location.search).get("next"));
    if (next) {
      const note = $("#login-next-note");
      if (note) { note.hidden = false; note.textContent = "Você será levado de volta à página solicitada."; }
    }
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      error.textContent = "";
      btn.disabled = true;
      btn.querySelector("span:last-child").textContent = "Entrando…";
      try {
        const email = $("#email").value.trim();
        const password = $("#password").value;
        const data = await rawRequest("/api/auth/login", { method: "POST", body: { email, password }, idempotency: false });
        state.csrf = data.data.csrf_token;
        state.user = data.data.user;
        location.replace(next || "index.html");
      } catch (err) {
        error.textContent = errorText(err);
        btn.disabled = false;
        btn.querySelector("span:last-child").textContent = "Entrar no painel";
      }
    });
  }

  const safeNext = (raw) => {
    if (!raw) return "";
    try {
      const url = new URL(raw, location.origin);
      if (url.origin !== location.origin) return "";
      if (!/\/admin\//.test(url.pathname) && !/^\/(index|conversas|pedidos|area-frete|seguranca|configuracoes)\.html$/.test(url.pathname)) return "";
      return url.pathname.replace(/^\/admin\//, "") + url.search;
    } catch { return ""; }
  };

  /* ---------------------------------------------------------------- password */

  function openPasswordModal() {
    modal({
      title: "Sessão e senha",
      body: `<div class="mb-md p-md rounded-control bg-canvas border border-divider">
          <p class="font-label text-label text-ink">${esc(state.user.name)}</p>
          <p class="font-meta text-meta text-muted">${esc(state.user.email)} · ${state.user.role === "admin" ? "Administrador" : "Operador"}</p>
        </div>
        <div class="grid gap-md">
          <div><label class="block font-label text-label text-ink mb-xs" for="pw-current">Senha atual</label>
            <input id="pw-current" type="password" autocomplete="current-password" class="w-full min-h-[44px] px-md py-sm rounded-control border border-outline bg-surface font-body text-body text-ink" /></div>
          <div><label class="block font-label text-label text-ink mb-xs" for="pw-new">Nova senha</label>
            <input id="pw-new" type="password" autocomplete="new-password" class="w-full min-h-[44px] px-md py-sm rounded-control border border-outline bg-surface font-body text-body text-ink" />
            <p class="mt-xs font-meta text-meta text-muted">Mínimo de 12 caracteres, com maiúscula, minúscula, número e símbolo.</p></div>
          <div><label class="block font-label text-label text-ink mb-xs" for="pw-confirm">Confirmar nova senha</label>
            <input id="pw-confirm" type="password" autocomplete="new-password" class="w-full min-h-[44px] px-md py-sm rounded-control border border-outline bg-surface font-body text-body text-ink" /></div>
        </div>`,
      actions: [
        { label: "Fechar", value: null },
        {
          label: "Alterar senha", primary: true, icon: "key",
          onClick: async (content) => {
            const current = content.querySelector("#pw-current").value;
            const next = content.querySelector("#pw-new").value;
            const confirm = content.querySelector("#pw-confirm").value;
            if (next !== confirm) { toast("As senhas novas não conferem.", "warning"); return false; }
            await api("/api/auth/password", { method: "POST", body: { current_password: current, new_password: next }, idempotency: false });
            toast("Senha alterada. Outras sessões foram encerradas.", "success");
            return true;
          },
        },
      ],
    });
  }

  /* ------------------------------------------------------------------- boot */

  async function boot() {
    state.page = document.body.dataset.page || "";
    if (state.page === "login") { await initLogin(); return; }
    setupMobileNav();

    $$("[data-logout-btn]").forEach((btn) => btn.addEventListener("click", async () => {
      try { await api("/api/auth/logout", { method: "POST", idempotency: false }); } catch { /* segue para login */ }
      location.replace("login.html");
    }));
    $$("[data-password-btn]").forEach((btn) => btn.addEventListener("click", openPasswordModal));
    $$("[data-open-password]").forEach((btn) => btn.addEventListener("click", openPasswordModal));

    try {
      const me = await api("/api/auth/me", { stepUp: false });
      state.user = me.user;
      state.csrf = me.csrf_token;
      state.permissions = me.permissions || [];
      state.stepUpUntil = me.step_up_until;
    } catch {
      redirectToLogin();
      return;
    }

    await loadShellData();

    const mod = window.OpsPage;
    if (mod && typeof mod.init === "function") {
      try { await mod.init(); }
      catch (err) {
        console.error(err);
        toast(`Erro ao carregar a página: ${errorText(err)}`, "error");
      }
    }
  }

  window.Ops = {
    state, $, $$, esc, money, dateTime, dateOnly, timeOnly, relative, initials, phoneBR,
    debounce, badge, orderBadge, paymentBadge, emptyRow, errorText, toast, modal,
    confirmDialog, promptReason, stepUp, api, rawRequest, ApiError, onEvent, refreshBadges,
    fillShell, applyStatus, updateClock, openPasswordModal, safeNext,
  };

  document.addEventListener("DOMContentLoaded", boot);
})();
