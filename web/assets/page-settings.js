"use strict";

window.OpsPage = (() => {
  const { $, esc, api, toast, confirmDialog, errorText, money } = Ops;

  const MESSAGE_KEYS = ["greeting", "closed", "payment_pending", "fallback", "human_handoff", "receipt_missing", "order_expired", "rate_limited", "blocked", "budget_exhausted"];
  const WEEKDAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
  const TABS = ["whatsapp", "ia", "seguranca"];
  const state = { settings: null, status: null, llmConfig: null, admin: false, tab: "whatsapp" };
  const LLM_PRESETS = {
    offline: { base_url: "", model: "" },
    openai: { base_url: "https://api.openai.com/v1", model: "gpt-4o-mini" },
    deepseek: { base_url: "https://api.deepseek.com/v1", model: "deepseek-chat" },
    nvidia: { base_url: "https://integrate.api.nvidia.com/v1", model: "nvidia/nemotron-3.5-lightning-30b-a3b" },
    ollama: { base_url: "http://127.0.0.1:11434/v1", model: "llama3.2" },
    lmstudio: { base_url: "http://127.0.0.1:1234/v1", model: "local-model" },
    groq: { base_url: "https://api.groq.com/openai/v1", model: "llama-3.3-70b-versatile" },
    openrouter: { base_url: "https://openrouter.ai/api/v1", model: "openai/gpt-4o-mini" },
    "openai-compatible": { base_url: "", model: "" },
  };

  const isAdmin = () => Ops.state.user && Ops.state.user.role === "admin";

  const toCents = (value) => {
    let s = String(value ?? "").trim().replace(/[R$\s]/g, "");
    if (!s) return NaN;
    if (s.includes(",")) s = s.replace(/\./g, "").replace(",", ".");
    const n = Number(s);
    return Number.isFinite(n) ? Math.round(n * 100) : NaN;
  };

  const centsInput = (cents) => (Number(cents || 0) / 100).toFixed(2).replace(".", ",");

  function fillForm(s) {
    state.settings = s;
    $("#settings-version").textContent = `v${s.version}`;
    $("#set-store-name").value = s.store_name || "";
    $("#set-pix-key").value = s.pix_key || "";
    $("#set-pix-holder").value = s.pix_holder || "";
    $("#set-min-order").value = centsInput(s.min_order_cents);
    $("#set-prep-time").value = String(s.prep_time_min || 30);
    $("#set-open-override").value = s.open_override || "auto";
    for (const day of WEEKDAYS) {
      const h = (s.hours && s.hours[day]) || { enabled: false, open: "18:00", close: "23:30" };
      $(`#hours-${day}-enabled`).checked = Boolean(h.enabled);
      $(`#hours-${day}-open`).value = h.open || "18:00";
      $(`#hours-${day}-close`).value = h.close || "23:30";
    }
    for (const key of MESSAGE_KEYS) {
      const el = $(`#msg-${key}`);
      if (el) el.value = (s.messages && s.messages[key]) || "";
    }
  }

  async function loadSettings() {
    try {
      const s = await api("/api/settings");
      fillForm(s);
    } catch (err) {
      toast(`Falha ao carregar configurações: ${errorText(err)}`, "error");
    }
  }

  function waPill(connected, provider) {
    const pill = $("#wa-pill");
    if (!pill) return;
    if (provider === "none" || provider === "disabled") {
      pill.className = "inline-flex items-center gap-xs px-sm py-xs rounded-badge bg-canvas text-muted border border-divider font-label text-label";
      pill.innerHTML = '<span class="w-2 h-2 rounded-full bg-outline"></span>Desativado';
      return;
    }
    pill.className = `inline-flex items-center gap-xs px-sm py-xs rounded-badge border font-label text-label ${connected ? "bg-success-soft text-success border-success/20" : "bg-attention-soft text-attention border-attention/20"}`;
    pill.innerHTML = `<span class="w-2 h-2 rounded-full ${connected ? "bg-success" : "bg-attention"}"></span>${connected ? "Conectado" : "Desconectado"}`;
  }

  function fillWhatsApp(wa) {
    wa = wa || {};
    const disabled = wa.provider === "none" || wa.provider === "disabled";
    const connected = Boolean(wa.connected && wa.logged_in);
    waPill(connected, wa.provider);
    $("#wa-primary-state").textContent = disabled ? "desativado" : connected ? "online" : "offline";
    $("#wa-primary-state").className = `font-meta text-meta ${connected ? "text-success" : "text-attention"}`;
    $("#wa-provider").textContent = wa.provider || "none";
    $("#wa-self").textContent = wa.self_jid || "sem sessão";
    $("#wa-connected").textContent = wa.connected ? "sim" : "não";
    $("#wa-logged").textContent = wa.logged_in ? "sim" : "não";
    $("#wa-qr-pending").textContent = wa.has_qr ? "sim" : "não";
    $("#wa-updated").textContent = Ops.dateTime(wa.updated_at);
    $("#wa-mode").textContent = disabled ? "WhatsApp desativado" : connected ? "WhatsApp ativo" : "Aguardando conexão";
    const err = $("#wa-error");
    if (wa.last_error) {
      err.hidden = false;
      err.textContent = wa.last_error;
    } else {
      err.hidden = true;
      err.textContent = "";
    }
    $("#wa-qr-btn").disabled = disabled;
    $("#wa-reconnect").disabled = disabled || !state.admin;
    $("#wa-logout").disabled = disabled || !state.admin;
    $("#wa-reconnect").title = state.admin ? "" : "Somente administradores";
    $("#wa-logout").title = state.admin ? "" : "Somente administradores";
  }

  async function loadStatus() {
    try {
      const status = await api("/api/system/status");
      state.status = status;
      Ops.applyStatus(status);
      fillWhatsApp(status.whatsapp);
      $("#cfg-queue").textContent = String(status.queue_len ?? 0);
      const up = Number(status.uptime_sec || 0);
      $("#cfg-uptime").textContent = up > 86400 ? `${Math.floor(up / 86400)}d ${Math.floor((up % 86400) / 3600)}h` : up > 3600 ? `${Math.floor(up / 3600)}h ${Math.floor((up % 3600) / 60)}m` : `${Math.floor(up / 60)}m`;
      $("#cfg-version").textContent = status.version || "—";
      $("#cfg-llm-provider").textContent = status.llm && status.llm.provider ? status.llm.provider : "—";
      $("#cfg-llm-model").textContent = status.llm && status.llm.model ? status.llm.model : "—";
      $("#cfg-llm-model").title = (status.llm && status.llm.model) || "";
      const llm = await api("/api/metrics/llm");
      $("#cfg-llm-spent").textContent = llm.budget ? llm.budget.spent_brl : "—";
      $("#cfg-llm-cap").textContent = llm.budget ? llm.budget.cap_brl : "—";
    } catch (err) {
      toast(`Falha ao carregar status: ${errorText(err)}`, "error");
    }
  }

  function fillLLMConfig(config) {
    state.llmConfig = config;
    $("#llm-provider").value = config.provider || "offline";
    $("#llm-base-url").value = config.base_url || "";
    $("#llm-model").value = config.model || "";
    $("#llm-api-key").value = "";
    $("#llm-clear-key").checked = false;
    $("#llm-key-status").textContent = config.api_key_configured
      ? "Chave da API cadastrada; não será exibida novamente."
      : "Nenhuma chave cadastrada.";
  }

  async function loadLLMConfig() {
    if (!state.admin) {
      $("#llm-key-status").textContent = "Somente administradores podem configurar a API.";
      return;
    }
    try {
      fillLLMConfig(await api("/api/system/llm-config"));
    } catch (err) {
      toast(`Falha ao carregar provedor de IA: ${errorText(err)}`, "error");
    }
  }

  function selectLLMPreset() {
    const preset = LLM_PRESETS[$("#llm-provider").value];
    if (!preset) return;
    $("#llm-base-url").value = preset.base_url;
    $("#llm-model").value = preset.model;
    $("#llm-api-key").value = "";
    $("#llm-clear-key").checked = false;
  }

  async function saveLLMConfig() {
    if (!state.admin || !state.llmConfig) {
      toast("Somente administradores podem configurar a API.", "warning");
      return;
    }
    const apiKey = $("#llm-api-key").value.trim();
    const clearAPIKey = $("#llm-clear-key").checked;
    if (clearAPIKey && apiKey) {
      toast("Apague o texto da chave antes de marcar para removê-la.", "warning");
      return;
    }
    const button = $("#llm-config-save");
    button.disabled = true;
    try {
      const updated = await api("/api/system/llm-config", {
        method: "PUT",
        body: {
          provider: $("#llm-provider").value,
          base_url: $("#llm-base-url").value.trim(),
          model: $("#llm-model").value.trim(),
          api_key: apiKey,
          clear_api_key: clearAPIKey,
          expected_version: state.llmConfig.version,
        },
      });
      fillLLMConfig(updated);
      toast("Provedor de IA salvo e aplicado sem reiniciar o sistema.", "success");
      await loadStatus();
    } catch (err) {
      toast(errorText(err), "error");
    } finally {
      button.disabled = false;
    }
  }

  async function loadSession() {
    try {
      const me = await api("/api/auth/me", { stepUp: false });
      $("#cfg-user").textContent = me.user.email;
      $("#cfg-role").textContent = me.user.role === "admin" ? "Administrador" : "Operador";
      $("#cfg-expires").textContent = Ops.dateTime(me.expires_at);
      $("#cfg-stepup").textContent = me.step_up_until ? Ops.dateTime(me.step_up_until) : "não autorizado";
    } catch { /* sessão já validada no núcleo */ }
  }

  async function showQR() {
    const box = $("#wa-qr-box");
    box.classList.remove("hidden");
    const image = $("#wa-qr-image");
    const note = $("#wa-qr-note");
    image.innerHTML = '<span class="font-meta text-meta text-muted">Carregando…</span>';
    try {
      const deadline = Date.now() + 30000;
      let qr;
      do {
        qr = await api("/api/system/whatsapp/qr");
        if (qr.data_url || qr.code) break;
        const wa = state.status && state.status.whatsapp;
        if (wa && (wa.logged_in || wa.provider !== "whatsmeow")) break;
        if (Date.now() >= deadline) break;
        note.textContent = "Aguardando geração do QR code…";
        await new Promise((resolve) => setTimeout(resolve, 500));
      } while (true);

      if (qr.data_url) {
        image.innerHTML = "";
        const img = document.createElement("img");
        img.src = qr.data_url;
        img.alt = "QR code para parear o WhatsApp";
        img.className = "w-full h-full object-contain";
        image.append(img);
        note.textContent = qr.expires_at ? `Código válido até ${Ops.dateTime(qr.expires_at)}. Abra o WhatsApp da loja em Aparelhos conectados.` : "Abra o WhatsApp da loja em Aparelhos conectados e leia o código.";
      } else if (qr.code) {
        image.innerHTML = `<span class="font-data text-data text-ink break-all p-sm text-center">${esc(qr.code)}</span>`;
        note.textContent = "Código de pareamento textual. Use o WhatsApp em Aparelhos conectados.";
      } else {
        image.innerHTML = '<span class="font-meta text-meta text-muted text-center p-sm">Sem QR disponível</span>';
        note.textContent = "Nenhum QR disponível. Confira se o provedor WhatsApp está como whatsmeow e tente Reconectar.";
      }
    } catch (err) {
      image.innerHTML = '<span class="font-meta text-meta text-danger text-center p-sm">Falha</span>';
      note.textContent = errorText(err);
    }
  }

  async function reconnect() {
    const ok = await confirmDialog({
      title: "Reconectar WhatsApp?",
      message: "O transporte whatsmeow será reiniciado. Se houver QR pendente, ele será exibido. A ação é auditada.",
      confirmLabel: "Reconectar",
    });
    if (!ok) return;
    try {
      await api("/api/system/whatsapp/reconnect", { method: "POST", body: {} });
      toast("Reconexão iniciada.", "success");
      await loadStatus();
      await showQR();
    } catch (err) { toast(errorText(err), "error"); }
  }

  async function logoutWhatsApp() {
    const ok = await confirmDialog({
      title: "Desconectar WhatsApp?",
      message: "A sessão do WhatsApp será encerrada. O bot deixa de enviar e receber mensagens até um novo pareamento. A ação é auditada.",
      confirmLabel: "Desconectar",
      danger: true,
    });
    if (!ok) return;
    try {
      await api("/api/system/whatsapp/logout", { method: "POST", body: {} });
      toast("Sessão do WhatsApp encerrada.", "success");
      await loadStatus();
      await showQR();
    } catch (err) { toast(errorText(err), "error"); }
  }

  async function saveSettings() {
    if (!state.admin) { toast("Somente administradores podem salvar.", "warning"); return; }
    const current = state.settings;
    if (!current) return;
    const name = $("#set-store-name").value.trim();
    const pixKey = $("#set-pix-key").value.trim();
    const pixHolder = $("#set-pix-holder").value.trim();
    const min = toCents($("#set-min-order").value);
    const prep = Number($("#set-prep-time").value);
    if (!name) { toast("Informe o nome da loja.", "warning"); return; }
    if (!pixKey) { toast("Informe a chave PIX.", "warning"); return; }
    if (!Number.isFinite(min) || min < 0) { toast("Pedido mínimo inválido.", "warning"); return; }
    if (!Number.isInteger(prep) || prep < 1 || prep > 600) { toast("Tempo de preparo inválido.", "warning"); return; }
    const hours = {};
    let activeDays = 0;
    for (const day of WEEKDAYS) {
      const enabled = $(`#hours-${day}-enabled`).checked;
      const open = $(`#hours-${day}-open`).value;
      const close = $(`#hours-${day}-close`).value;
      if (enabled) {
        activeDays += 1;
        if (!open || !close || open === close) { toast(`Horário inválido em ${day}.`, "warning"); return; }
      }
      hours[day] = { enabled, open, close };
    }
    if (!activeDays) { toast("Ative ao menos um dia de funcionamento.", "warning"); return; }
    const messages = {};
    for (const key of MESSAGE_KEYS) {
      const value = $(`#msg-${key}`).value.trim();
      if (!value) { toast(`Preencha a mensagem "${key}".`, "warning"); return; }
      messages[key] = value;
    }
    const payload = {
      store_name: name, pix_key: pixKey, pix_holder: pixHolder, min_order_cents: min,
      prep_time_min: prep, open_override: $("#set-open-override").value, hours, messages,
      expected_version: current.version,
    };
    const btn = $("#settings-save");
    btn.disabled = true;
    try {
      const updated = await api("/api/settings", { method: "PUT", body: payload });
      fillForm(updated);
      toast("Configurações salvas. O bot já usa os novos valores.", "success");
      await loadStatus();
    } catch (err) {
      toast(errorText(err), "error");
    } finally {
      btn.disabled = false;
    }
  }

  function gateAdmin() {
    state.admin = isAdmin();
    if (!state.admin) {
      ["llm-provider", "llm-base-url", "llm-model", "llm-api-key", "llm-clear-key", "llm-config-save"].forEach((id) => {
        $(`#${id}`).disabled = true;
      });
    }
    if (!state.admin) {
      $("#settings-save").disabled = true;
      $("#settings-hint").textContent = "Somente administradores podem salvar. Os campos estão em modo leitura.";
      $("#settings-hint").className = "font-meta text-meta text-attention";
      const form = $("#set-store-name").closest("section");
      form.querySelectorAll("input, select, textarea, button").forEach((el) => { el.disabled = true; });
      $("#settings-reload").disabled = false;
      $("#cfg-password").disabled = false;
    } else {
      $("#settings-hint").textContent = "Salvar exige step-up; a alteração é auditada e versionada.";
    }
  }

  function applyTab(tab, updateURL = true) {
    if (!TABS.includes(tab)) tab = "whatsapp";
    state.tab = tab;
    document.querySelectorAll("[data-settings-tab]").forEach((btn) => {
      const on = btn.dataset.settingsTab === tab;
      btn.setAttribute("aria-selected", String(on));
      btn.className = `min-h-[44px] px-md py-sm rounded-control font-label text-label ${on ? "bg-primary-soft text-primary" : "bg-surface text-ink border border-divider hover:bg-canvas"}`;
    });
    document.querySelectorAll("[data-cfg-panel]").forEach((el) => {
      el.hidden = el.dataset.cfgPanel !== tab;
    });
    const grid = $("#settings-grid");
    if (grid) {
      grid.hidden = tab === "seguranca";
      grid.classList.toggle("hidden", tab === "seguranca");
    }
    const sec = $("#tab-seguranca");
    if (sec) {
      sec.hidden = tab !== "seguranca";
      sec.classList.toggle("hidden", tab !== "seguranca");
    }
    if (updateURL) {
      const url = new URL(location.href);
      if (tab === "whatsapp") url.searchParams.delete("aba");
      else url.searchParams.set("aba", tab);
      history.replaceState(null, "", url);
    }
    if (tab === "seguranca" && window.OpsSecurityPanel) window.OpsSecurityPanel.init();
    if (tab === "ia" && window.OpsMenu) window.OpsMenu.init();
  }

  async function init() {
    gateAdmin();
    applyTab(new URLSearchParams(location.search).get("aba") || "whatsapp", false);
    document.querySelectorAll("[data-settings-tab]").forEach((btn) => {
      btn.addEventListener("click", () => applyTab(btn.dataset.settingsTab));
    });
    document.querySelectorAll("[data-goto-tab]").forEach((btn) => {
      btn.addEventListener("click", () => applyTab(btn.dataset.gotoTab));
    });
    $("#settings-save").addEventListener("click", saveSettings);
    $("#settings-reload").addEventListener("click", loadSettings);
    $("#cfg-password").addEventListener("click", Ops.openPasswordModal);
    $("#wa-qr-btn").addEventListener("click", showQR);
    $("#wa-reconnect").addEventListener("click", reconnect);
    $("#wa-logout").addEventListener("click", logoutWhatsApp);
    $("#llm-provider").addEventListener("change", selectLLMPreset);
    $("#llm-config-save").addEventListener("click", saveLLMConfig);
    const refresh = Ops.debounce(() => loadStatus(), 800);
    Ops.onEvent("whatsapp.status", refresh);
    Ops.onEvent("order.created", refresh);
    Ops.onEvent("payment.updated", refresh);
    if (state.tab === "seguranca" && window.OpsSecurityPanel) window.OpsSecurityPanel.init();
    if (state.tab === "ia" && window.OpsMenu) window.OpsMenu.init();
    await Promise.all([loadSettings(), loadStatus(), loadSession(), loadLLMConfig()]);
  }

  return { init };
})();
