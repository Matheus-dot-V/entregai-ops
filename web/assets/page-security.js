"use strict";

window.OpsSecurityPanel = (() => {
  const { $, esc, api, timeOnly, dateTime, toast, confirmDialog, errorText, badge } = Ops;
  let started = false;

  const ACTION_LABEL = {
    "auth.login": "Login realizado",
    "auth.logout": "Logout",
    "auth.login_failed": "Tentativa de login falhou",
    "auth.step_up": "Step-up autorizado",
    "auth.password_change": "Senha alterada",
    "order.status": "Status de pedido alterado",
    "order.cancel": "Pedido cancelado",
    "payment.approve": "Pagamento aprovado",
    "payment.reject": "Pagamento recusado",
    "delivery.area_create": "Área de entrega criada",
    "delivery.area_update": "Área de entrega atualizada",
    "delivery.area_delete": "Área de entrega removida",
    "delivery.area_restore": "Versão de área restaurada",
    "settings.update": "Configurações atualizadas",
    "customer.tier": "Tier de cliente alterado",
    "customer.block": "Cliente bloqueado",
    "customer.unblock": "Cliente desbloqueado",
    "whatsapp.reconnect": "WhatsApp reconectado",
    "whatsapp.logout": "WhatsApp desconectado",
    "user.create": "Usuário criado",
    "user.update": "Usuário atualizado",
    "user.deactivate": "Usuário desativado",
    "stock.adjust": "Estoque ajustado",
  };

  const actorLabel = (entry) => {
    if (entry.actor_type === "human") return entry.actor_label || `Usuário #${entry.actor_id}`;
    if (entry.actor_type === "customer") return entry.actor_label || "Cliente";
    if (entry.actor_type === "bot") return "Bot";
    return entry.actor_label || "Sistema";
  };

  async function loadPolicy() {
    try {
      const status = await api("/api/system/status");
      Ops.applyStatus(status);
      const l = status.limits || {};
      $("#sec-kpi-guard").textContent = "Ativo";
      $("#sec-max-response").textContent = String(l.max_response_chars || "—");
      $("#sec-kpi-bot").textContent = `${l.bot_rate_per_minute || 0}/min`;
      $("#sec-burst").textContent = String(l.bot_rate_burst || 0);
      $("#sec-kpi-strikes").textContent = String(l.bot_max_strikes || 0);
      $("#sec-block-min").textContent = String(Math.round((l.bot_strike_block_sec || 0) / 60));
      $("#sec-kpi-api").textContent = `${l.api_rate_per_minute || 0}/min`;
      $("#sec-login").textContent = String(l.login_max_attempts || 0);
      $("#sec-policy-new").textContent = `${l.bot_rate_per_minute || 0}/min · burst ${l.bot_rate_burst || 0}`;
      $("#sec-policy-known").textContent = `${l.bot_rate_per_minute || 0}/min · burst ${l.bot_rate_burst || 0}`;
      $("#sec-policy-api").textContent = `${l.api_rate_per_minute || 0}/min · burst ${l.api_rate_burst || 0}`;
      $("#sec-policy-strikes").textContent = String(l.bot_max_strikes || 0);
    } catch (err) {
      toast(`Falha ao carregar limites: ${errorText(err)}`, "error");
    }
  }

  function parseAllowed(raw) {
    return String(raw || "")
      .split(/[,;\s]+/)
      .map((s) => s.replace(/\D/g, ""))
      .filter(Boolean)
      .map(Number)
      .filter((n) => Number.isSafeInteger(n) && n > 0)
      .slice(0, 100);
  }

  async function runGuardCheck() {
    const text = $("#guard-input").value.trim();
    if (!text) { toast("Informe o texto a validar.", "warning"); return; }
    const btn = $("#guard-submit");
    btn.disabled = true;
    const result = $("#guard-result");
    result.className = "min-h-[96px]";
    result.innerHTML = '<div class="flex items-center gap-sm text-inverse-muted font-meta text-meta"><span class="material-symbols-outlined text-[18px]">hourglass_top</span>Validando…</div>';
    try {
      const data = await api("/api/security/guard-check", {
        method: "POST",
        body: { text, allowed_money_cents: parseAllowed($("#guard-allowed").value) },
      });
      const ok = data.allowed;
      result.innerHTML = `<div class="p-md rounded-control ${ok ? "bg-success-soft" : "bg-danger-soft"} space-y-xs">
<div class="flex items-center justify-between gap-sm">
<span class="inline-flex items-center gap-xs font-label text-label ${ok ? "text-success" : "text-danger"}"><span class="material-symbols-outlined text-[18px]">${ok ? "verified_user" : "gpp_bad"}</span>${ok ? "Saída permitida" : "Saída bloqueada"}</span>
<span class="font-meta text-meta text-muted">${data.latency_ms} ms · max ${data.max_chars} chars</span>
</div>
${data.violations && data.violations.length ? `<ul class="font-meta text-meta text-danger space-y-xs list-disc pl-5">${data.violations.map((v) => `<li>${esc(v)}</li>`).join("")}</ul>` : '<p class="font-meta text-meta text-muted">Nenhuma violação encontrada.</p>'}
${data.cleaned ? `<div class="pt-xs border-t border-divider"><span class="font-meta text-meta text-muted block mb-xs">Texto limpo</span><p class="font-data text-data text-ink whitespace-pre-wrap break-words">${esc(data.cleaned)}</p></div>` : ""}
</div>`;
    } catch (err) {
      result.innerHTML = `<div class="flex items-start gap-sm text-[#F2A79C] font-meta text-meta"><span class="material-symbols-outlined text-[18px]">error</span><span>${esc(errorText(err))}</span></div>`;
    } finally {
      btn.disabled = false;
    }
  }

  async function loadAudit() {
    const box = $("#audit-list");
    if (!Ops.state.user || Ops.state.user.role !== "admin") {
      box.innerHTML = '<p class="p-sm font-meta text-meta text-muted">A auditoria exige papel de administrador.</p>';
      $("#audit-count").textContent = "restrito";
      return;
    }
    try {
      const rows = await api("/api/audit?limit=40");
      $("#audit-count").textContent = `${rows.length} evento(s)`;
      if (!rows.length) {
        box.innerHTML = '<p class="p-sm font-meta text-meta text-muted">Nenhum evento registrado.</p>';
        return;
      }
      box.innerHTML = rows.map((e) => {
        const action = ACTION_LABEL[e.action] || e.action;
        const entity = e.entity_type ? `${e.entity_type}${e.entity_id ? ` #${e.entity_id}` : ""}` : "";
        return `<details class="py-sm group">
<summary class="cursor-pointer list-none flex items-start justify-between gap-sm">
<div class="min-w-0">
<div class="font-label text-label text-ink truncate">${esc(action)}</div>
<div class="font-meta text-meta text-muted truncate">${esc(actorLabel(e))}${entity ? ` · ${esc(entity)}` : ""}</div>
</div>
<span class="font-meta text-meta text-muted shrink-0">${esc(timeOnly(e.created_at))}</span>
</summary>
<div class="mt-xs p-sm rounded-control bg-canvas font-meta text-meta text-muted space-y-xs">
<div class="flex justify-between gap-sm"><span>Quando</span><span class="text-ink">${esc(dateTime(e.created_at))}</span></div>
<div class="flex justify-between gap-sm"><span>IP</span><span class="text-ink">${esc(e.ip || "—")}</span></div>
<div class="flex justify-between gap-sm"><span>Ator</span><span class="text-ink">${esc(actorLabel(e))}</span></div>
${e.before ? `<div><span class="block">Antes</span><pre class="whitespace-pre-wrap break-words text-ink max-h-32 overflow-y-auto">${esc(JSON.stringify(e.before, null, 2))}</pre></div>` : ""}
${e.after ? `<div><span class="block">Depois</span><pre class="whitespace-pre-wrap break-words text-ink max-h-32 overflow-y-auto">${esc(JSON.stringify(e.after, null, 2))}</pre></div>` : ""}
</div>
</details>`;
      }).join("");
    } catch (err) {
      const restricted = err && (err.status === 403 || err.code === "admin_required");
      box.innerHTML = `<p class="p-sm font-meta text-meta ${restricted ? "text-muted" : "text-danger"}">${esc(restricted ? "A auditoria exige papel de administrador." : errorText(err))}</p>`;
      $("#audit-count").textContent = restricted ? "restrito" : "—";
    }
  }

  async function loadBlocks() {
    const box = $("#blocks-list");
    try {
      const rows = await api("/api/blocks?active_only=true&limit=100");
      if (!rows.length) {
        box.innerHTML = '<p class="font-meta text-meta text-muted">Nenhum cliente bloqueado no momento.</p>';
        return;
      }
      const admin = Ops.state.user && Ops.state.user.role === "admin";
      box.innerHTML = rows.map((b) => {
        const c = b.customer || {};
        const name = c.push_name || b.phone || b.jid;
        return `<div class="p-md rounded-control bg-danger-soft border border-danger/20 flex items-start justify-between gap-sm">
<div class="min-w-0">
<div class="font-label text-label text-ink truncate">${esc(name)}</div>
<div class="font-meta text-meta text-danger truncate">${esc(b.reason)}</div>
<div class="font-meta text-meta text-muted">${b.expires_at ? `até ${esc(dateTime(b.expires_at))}` : "sem prazo"}</div>
</div>
${admin ? `<button class="min-h-[36px] px-sm rounded-control bg-surface border border-outline text-ink hover:bg-canvas font-label text-label shrink-0" type="button" data-unblock="${b.id}">Revogar</button>` : ""}
</div>`;
      }).join("");
      box.querySelectorAll("[data-unblock]").forEach((btn) => btn.addEventListener("click", async () => {
        const ok = await confirmDialog({ title: "Revogar bloqueio?", message: "O cliente volta a poder enviar mensagens e fazer pedidos. A ação é auditada.", confirmLabel: "Revogar" });
        if (!ok) return;
        try {
          await api(`/api/blocks/${btn.dataset.unblock}`, { method: "DELETE" });
          toast("Bloqueio revogado.", "success");
          await loadBlocks();
        } catch (err) { toast(errorText(err), "error"); }
      }));
    } catch (err) {
      box.innerHTML = `<p class="font-meta text-meta text-danger">${esc(errorText(err))}</p>`;
    }
  }

  async function init() {
    if (started || !$("#guard-submit")) return;
    started = true;
    $("#guard-submit").addEventListener("click", runGuardCheck);
    $("#audit-refresh").addEventListener("click", loadAudit);
    $("#blocks-refresh").addEventListener("click", loadBlocks);
    const refresh = Ops.debounce(() => { loadPolicy(); loadBlocks(); }, 1000);
    for (const name of ["order.created", "order.updated", "payment.updated", "whatsapp.status", "customer.blocked", "customer.unblocked"]) Ops.onEvent(name, refresh);
    await Promise.all([loadPolicy(), loadAudit(), loadBlocks()]);
  }

  return { init };
})();
