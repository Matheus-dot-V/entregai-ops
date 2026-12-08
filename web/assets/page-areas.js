"use strict";

window.OpsPage = (() => {
  const { $, esc, money, toast, api, modal, confirmDialog, errorText, badge } = Ops;

  const state = {
    areas: [],
    bands: [],
    polygons: [],
    config: null,
    admin: false,
    tab: "raios",
    drawMode: null,
    drawPoints: [],
    scale: 16,
    testPoint: null,
    busy: false,
    leafletMap: null,
    leafletStore: null,
    leafletTest: null,
    leafletBands: null,
    leafletPolygons: null,
    leafletDraw: null,
    lastGeocodeAt: 0,
  };

  const isAdmin = () => Ops.state.user && Ops.state.user.role === "admin";
  const ic = (name, extra = "") => `<span class="material-symbols-outlined ${extra}" aria-hidden="true">${name}</span>`;

  const toCents = (value) => {
    let s = String(value ?? "").trim().replace(/[R$\s]/g, "");
    if (!s) return NaN;
    if (s.includes(",")) s = s.replace(/\./g, "").replace(",", ".");
    const n = Number(s);
    return Number.isFinite(n) ? Math.round(n * 100) : NaN;
  };

  const centsInput = (cents) => (Number(cents || 0) / 100).toFixed(2).replace(".", ",");
  const kmInput = (meters) => (Number(meters || 0) / 1000).toFixed(1).replace(".", ",");
  const kmToMeters = (value) => {
    const n = Number(String(value ?? "").trim().replace(",", "."));
    return Number.isFinite(n) ? Math.round(n * 1000) : NaN;
  };
  const prefixList = (raw) => String(raw || "").split(",").map((p) => p.replace(/\D/g, "")).filter(Boolean);
  const kindLabel = (kind) => (kind === "block" ? "Bloqueio" : "Zona especial");
  const kindBadge = (kind) => badge(kindLabel(kind), kind === "block" ? "bg-danger-soft text-danger" : "bg-success-soft text-success");

  /* ------------------------------------------------------------- carregar */

  async function loadAll() {
    await Promise.all([loadAreas(), loadBands(), loadPolygons(), loadConfig()]);
  }

  async function loadAreas() {
    try {
      const rows = await api("/api/delivery-areas?include_inactive=true");
      state.areas = (rows || []).filter((a) => !a.deleted_at);
      renderAreas();
      renderCoverage();
      renderSummary();
      renderMap();
    } catch (err) {
      const box = $("#areas-list");
      if (box) box.innerHTML = `<p class="p-sm font-meta text-meta text-danger">${esc(errorText(err))}</p>`;
      toast(`Falha ao carregar áreas: ${errorText(err)}`, "error");
    }
  }

  async function loadBands() {
    try {
      const rows = await api("/api/delivery-bands?include_inactive=true");
      state.bands = (rows || []).filter((b) => !b.deleted_at);
      renderBands();
      renderMap();
    } catch (err) {
      const box = $("#bands-list");
      if (box) box.innerHTML = `<p class="font-meta text-meta text-danger">${esc(errorText(err))}</p>`;
    }
  }

  async function loadPolygons() {
    try {
      const rows = await api("/api/delivery-polygons?include_inactive=true");
      state.polygons = (rows || []).filter((p) => !p.deleted_at);
      renderPolygons();
      renderMap();
    } catch (err) {
      const box = $("#polygons-list");
      if (box) box.innerHTML = `<li class="p-md font-meta text-meta text-danger">${esc(errorText(err))}</li>`;
    }
  }

  async function loadConfig() {
    try {
      state.config = await api("/api/delivery-config");
      const toggle = $("#use-areas-toggle");
      if (toggle) toggle.checked = Boolean(state.config.use_areas);
      renderConfigState();
      initRealMap();
    } catch (err) {
      const label = $("#delivery-config-state");
      if (label) label.textContent = "Configuração indisponível";
    }
  }

  function renderConfigState() {
    const label = $("#delivery-config-state");
    if (!label) return;
    if (!state.config) {
      label.textContent = "Configuração indisponível";
      label.className = "font-meta text-meta text-danger";
      return;
    }
    const on = state.config.use_areas;
    label.textContent = on ? "Bairros/CEP têm prioridade" : "Raios e polígonos decidem";
    label.className = `font-meta text-meta ${on ? "text-primary" : "text-muted"}`;
  }

  /* --------------------------------------------------------------- faixas */

  function renderBands() {
    const box = $("#bands-list");
    if (!box) return;
    if (!state.bands.length) {
      box.innerHTML = '<p class="font-meta text-meta text-muted">Nenhuma faixa cadastrada. Sem faixas, apenas bairros/CEP e polígonos podem liberar entrega.</p>';
      $("#bands-footnote").textContent = "Cadastre ao menos uma faixa para o modo por distância.";
      return;
    }
    const sorted = state.bands.slice().sort((a, b) => a.max_distance_m - b.max_distance_m);
    box.innerHTML = sorted.map((b) => `<div class="p-sm rounded-control bg-canvas border border-divider space-y-xs">
<div class="flex items-start justify-between gap-sm">
<div class="min-w-0">
<div class="font-label text-label text-ink truncate">${esc(b.name)}</div>
<div class="font-meta text-meta text-muted">até <span class="font-data text-ink">${esc(kmInput(b.max_distance_m))} km</span> · <span class="whitespace-nowrap">${esc(b.fee_brl)}</span></div>
${b.free_above_cents ? `<div class="font-meta text-meta text-muted"><span class="whitespace-nowrap">grátis ≥ ${esc(b.free_above_brl)}</span></div>` : ""}
<div class="font-meta text-meta text-muted"><span class="whitespace-nowrap">mínimo ${esc(b.min_order_brl)}</span> · <span class="whitespace-nowrap">${b.eta_min_minutes}–${b.eta_max_minutes} min</span></div>
</div>
<div class="flex items-center gap-xs shrink-0">
${b.active ? badge("Ativa", "bg-success-soft text-success") : badge("Inativa", "bg-canvas text-muted border border-divider")}
${state.admin ? `<button type="button" data-band-edit="${b.id}" aria-label="Editar faixa ${esc(b.name)}" class="inline-flex items-center justify-center w-[36px] h-[36px] rounded-control text-muted hover:text-ink hover:bg-surface">${ic("edit", "text-[18px]")}</button>
<button type="button" data-band-del="${b.id}" aria-label="Excluir faixa ${esc(b.name)}" class="inline-flex items-center justify-center w-[36px] h-[36px] rounded-control text-danger hover:bg-surface">${ic("delete", "text-[18px]")}</button>` : ""}
</div>
</div>
</div>`).join("");
    box.querySelectorAll("[data-band-edit]").forEach((btn) => btn.addEventListener("click", () => openBandForm(state.bands.find((b) => b.id === Number(btn.dataset.bandEdit)))));
    box.querySelectorAll("[data-band-del]").forEach((btn) => btn.addEventListener("click", () => deleteBand(state.bands.find((b) => b.id === Number(btn.dataset.bandDel)))));
    const max = sorted[sorted.length - 1];
    $("#bands-footnote").textContent = `${sorted.length} faixa(s) · alcance máximo ${kmInput(max.max_distance_m)} km · ${sorted.filter((b) => b.active).length} ativa(s).`;
  }

  function bandFormBody(band) {
    const input = "w-full min-h-[44px] rounded-control border border-outline bg-surface px-sm font-body text-body text-ink focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none";
    return `<div class="grid grid-cols-1 sm:grid-cols-2 gap-md">
<div class="sm:col-span-2"><label class="block font-label text-label text-ink mb-xs" for="band-name">Nome da faixa</label>
<input id="band-name" class="${input}" maxlength="80" placeholder="Ex.: Centro expandido" value="${esc(band ? band.name : "")}"/></div>
<div><label class="block font-label text-label text-ink mb-xs" for="band-km">Raio máximo (km)</label>
<input id="band-km" inputmode="decimal" class="${input} font-data text-data" value="${band ? kmInput(band.max_distance_m) : "3,0"}"/></div>
<div><label class="block font-label text-label text-ink mb-xs" for="band-fee">Taxa de entrega (R$)</label>
<input id="band-fee" inputmode="decimal" class="${input} font-data text-data" value="${band ? centsInput(band.fee_cents) : "5,00"}"/></div>
<div><label class="block font-label text-label text-ink mb-xs" for="band-min">Pedido mínimo (R$)</label>
<input id="band-min" inputmode="decimal" class="${input} font-data text-data" value="${band ? centsInput(band.min_order_cents) : "0,00"}"/></div>
<div><label class="block font-label text-label text-ink mb-xs" for="band-free">Frete grátis a partir de (R$)</label>
<input id="band-free" inputmode="decimal" class="${input} font-data text-data" value="${band ? centsInput(band.free_above_cents) : "0,00"}"/></div>
<div><label class="block font-label text-label text-ink mb-xs" for="band-eta-min">Prazo mínimo (min)</label>
<input id="band-eta-min" type="number" min="1" max="600" class="${input} font-data text-data" value="${band ? band.eta_min_minutes : 25}"/></div>
<div><label class="block font-label text-label text-ink mb-xs" for="band-eta-max">Prazo máximo (min)</label>
<input id="band-eta-max" type="number" min="1" max="600" class="${input} font-data text-data" value="${band ? band.eta_max_minutes : 40}"/></div>
<label class="sm:col-span-2 inline-flex items-center gap-sm font-meta text-meta text-ink"><input id="band-active" type="checkbox" class="h-4 w-4 rounded border-outline text-primary" ${!band || band.active ? "checked" : ""}/> Faixa ativa</label>
</div>`;
  }

  function readBandForm(content) {
    const name = content.querySelector("#band-name").value.trim();
    const meters = kmToMeters(content.querySelector("#band-km").value);
    const fee = toCents(content.querySelector("#band-fee").value);
    const min = toCents(content.querySelector("#band-min").value);
    const free = toCents(content.querySelector("#band-free").value);
    const etaMin = Number(content.querySelector("#band-eta-min").value);
    const etaMax = Number(content.querySelector("#band-eta-max").value);
    if (!name) throw new Error("Informe o nome da faixa.");
    if (!Number.isFinite(meters) || meters < 100 || meters > 100000) throw new Error("Raio inválido: use de 0,1 a 100 km.");
    if (!Number.isFinite(fee) || fee < 0) throw new Error("Taxa de entrega inválida.");
    if (!Number.isFinite(min) || min < 0) throw new Error("Pedido mínimo inválido.");
    if (!Number.isFinite(free) || free < 0) throw new Error("Valor de frete grátis inválido.");
    if (!Number.isInteger(etaMin) || !Number.isInteger(etaMax) || etaMin < 1 || etaMax < etaMin || etaMax > 600) throw new Error("Prazo inválido.");
    return {
      name, max_distance_m: meters, fee_cents: fee, min_order_cents: min, free_above_cents: free,
      eta_min_minutes: etaMin, eta_max_minutes: etaMax, active: content.querySelector("#band-active").checked,
    };
  }

  function openBandForm(band) {
    if (!state.admin) { toast("Somente administradores podem alterar faixas.", "warning"); return; }
    modal({
      title: band ? `Editar faixa · ${band.name}` : "Nova faixa por distância",
      wide: true,
      body: bandFormBody(band),
      actions: [
        { label: "Cancelar", value: null },
        {
          label: band ? "Salvar faixa" : "Criar faixa", primary: true,
          onClick: async (content) => {
            let payload;
            try { payload = readBandForm(content); } catch (err) { toast(err.message, "warning"); return false; }
            try {
              if (band) {
                await api(`/api/delivery-bands/${band.id}`, { method: "PATCH", body: { ...payload, expected_version: band.version } });
                toast("Faixa atualizada; nova versão registrada.", "success");
              } else {
                await api("/api/delivery-bands", { method: "POST", body: payload });
                toast("Faixa criada.", "success");
              }
              await Promise.all([loadBands(), loadAreas()]);
              return true;
            } catch (err) { toast(errorText(err), "error"); return false; }
          },
        },
      ],
    });
  }

  async function deleteBand(band) {
    if (!band || !state.admin) return;
    const ok = await confirmDialog({
      title: "Excluir faixa?",
      message: `A faixa "${band.name}" deixa de participar das cotações. O histórico de versões é preservado.`,
      confirmLabel: "Excluir faixa", danger: true,
    });
    if (!ok) return;
    try {
      await api(`/api/delivery-bands/${band.id}?version=${band.version}`, { method: "DELETE" });
      toast("Faixa excluída.", "success");
      await loadBands();
    } catch (err) { toast(errorText(err), "error"); }
  }

  /* ------------------------------------------------------------ polígonos */

  function renderPolygons() {
    const box = $("#polygons-list");
    if (!box) return;
    if (!state.polygons.length) {
      box.innerHTML = '<li class="p-md font-meta text-meta text-muted">Nenhuma região desenhada. Use os botões acima e clique no mapa para marcar os cantos.</li>';
      return;
    }
    box.innerHTML = state.polygons.map((p) => `<li class="p-sm space-y-xs">
<div class="flex items-start justify-between gap-sm">
<div class="min-w-0">
<div class="flex items-center gap-xs flex-wrap"><span class="font-label text-label text-ink truncate">${esc(p.name)}</span>${kindBadge(p.kind)}${p.active ? "" : badge("Inativa", "bg-canvas text-muted border border-divider")}</div>
<div class="font-meta text-meta text-muted">${(p.points || []).length} ponto(s)${p.kind === "special" ? ` · <span class="whitespace-nowrap">${esc(p.fee_brl)}</span> · <span class="whitespace-nowrap">mín ${esc(p.min_order_brl)}</span> · <span class="whitespace-nowrap">${p.eta_min_minutes}–${p.eta_max_minutes} min</span>` : " · exclui a região da entrega"}</div>
</div>
${state.admin ? `<div class="flex gap-xs shrink-0"><button type="button" data-poly-edit="${p.id}" aria-label="Editar ${esc(p.name)}" class="inline-flex items-center justify-center w-[36px] h-[36px] rounded-control text-muted hover:text-ink hover:bg-surface">${ic("edit", "text-[18px]")}</button><button type="button" data-poly-del="${p.id}" aria-label="Excluir ${esc(p.name)}" class="inline-flex items-center justify-center w-[36px] h-[36px] rounded-control text-danger hover:bg-surface">${ic("delete", "text-[18px]")}</button></div>` : ""}
</div>
</li>`).join("");
    box.querySelectorAll("[data-poly-edit]").forEach((btn) => btn.addEventListener("click", () => openPolygonForm(state.polygons.find((p) => p.id === Number(btn.dataset.polyEdit)))));
    box.querySelectorAll("[data-poly-del]").forEach((btn) => btn.addEventListener("click", () => deletePolygon(state.polygons.find((p) => p.id === Number(btn.dataset.polyDel)))));
  }

  function polygonFormBody(poly) {
    const input = "w-full min-h-[44px] rounded-control border border-outline bg-surface px-sm font-body text-body text-ink focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none";
    const special = poly && poly.kind === "special";
    return `<div class="grid grid-cols-1 sm:grid-cols-2 gap-md">
<div class="sm:col-span-2"><label class="block font-label text-label text-ink mb-xs" for="poly-name">Nome da região</label>
<input id="poly-name" class="${input}" maxlength="80" value="${esc(poly ? poly.name : "")}" placeholder="Ex.: Zona especial Centro"/></div>
${poly ? "" : `<div class="sm:col-span-2"><span class="font-label text-label text-ink">Tipo</span><p class="font-meta text-meta text-muted mt-xs">${kindLabel(poly ? poly.kind : state.drawMode || "special")} · ${state.drawPoints.length} ponto(s) marcados no mapa</p></div>`}
${poly && poly.kind === "block" ? "" : `<div><label class="block font-label text-label text-ink mb-xs" for="poly-fee">Taxa (R$)</label><input id="poly-fee" inputmode="decimal" class="${input} font-data text-data" value="${poly ? centsInput(poly.fee_cents) : "5,00"}"/></div>
<div><label class="block font-label text-label text-ink mb-xs" for="poly-min">Pedido mínimo (R$)</label><input id="poly-min" inputmode="decimal" class="${input} font-data text-data" value="${poly ? centsInput(poly.min_order_cents) : "0,00"}"/></div>
<div><label class="block font-label text-label text-ink mb-xs" for="poly-free">Frete grátis a partir de (R$)</label><input id="poly-free" inputmode="decimal" class="${input} font-data text-data" value="${poly ? centsInput(poly.free_above_cents) : "0,00"}"/></div>
<div><label class="block font-label text-label text-ink mb-xs" for="poly-eta-min">Prazo mínimo (min)</label><input id="poly-eta-min" type="number" min="1" max="600" class="${input} font-data text-data" value="${poly ? poly.eta_min_minutes : 25}"/></div>
<div><label class="block font-label text-label text-ink mb-xs" for="poly-eta-max">Prazo máximo (min)</label><input id="poly-eta-max" type="number" min="1" max="600" class="${input} font-data text-data" value="${poly ? poly.eta_max_minutes : 40}"/></div>`}
<label class="sm:col-span-2 inline-flex items-center gap-sm font-meta text-meta text-ink"><input id="poly-active" type="checkbox" class="h-4 w-4 rounded border-outline text-primary" ${!poly || poly.active ? "checked" : ""}/> Região ativa</label>
</div>`;
  }

  function readPolygonForm(content, kind) {
    const name = content.querySelector("#poly-name").value.trim();
    if (!name) throw new Error("Informe o nome da região.");
    const active = content.querySelector("#poly-active").checked;
    if (kind === "block") {
      return { name, kind, active, points: state.drawPoints.slice() };
    }
    const fee = toCents(content.querySelector("#poly-fee").value);
    const min = toCents(content.querySelector("#poly-min").value);
    const free = toCents(content.querySelector("#poly-free").value);
    const etaMin = Number(content.querySelector("#poly-eta-min").value);
    const etaMax = Number(content.querySelector("#poly-eta-max").value);
    if (!Number.isFinite(fee) || fee < 0) throw new Error("Taxa inválida.");
    if (!Number.isFinite(min) || min < 0) throw new Error("Pedido mínimo inválido.");
    if (!Number.isFinite(free) || free < 0) throw new Error("Frete grátis inválido.");
    if (!Number.isInteger(etaMin) || !Number.isInteger(etaMax) || etaMin < 1 || etaMax < etaMin || etaMax > 600) throw new Error("Prazo inválido.");
    return {
      name, kind, active, points: state.drawPoints.slice(),
      fee_cents: fee, min_order_cents: min, free_above_cents: free,
      eta_min_minutes: etaMin, eta_max_minutes: etaMax,
    };
  }

  function openPolygonForm(poly) {
    if (!state.admin) { toast("Somente administradores podem alterar regiões.", "warning"); return; }
    if (!poly && state.drawPoints.length < 3) { toast("Marque ao menos 3 pontos no mapa.", "warning"); return; }
    const kind = poly ? poly.kind : state.drawMode;
    modal({
      title: poly ? `Editar região · ${poly.name}` : (kind === "block" ? "Bloquear área" : "Criar zona especial"),
      wide: true,
      body: polygonFormBody(poly),
      actions: [
        { label: "Cancelar", value: null },
        {
          label: poly ? "Salvar região" : "Criar região", primary: true,
          onClick: async (content) => {
            let payload;
            try { payload = readPolygonForm(content, kind); } catch (err) { toast(err.message, "warning"); return false; }
            try {
              if (poly) {
                const { points, ...rest } = payload;
                await api(`/api/delivery-polygons/${poly.id}`, { method: "PATCH", body: { ...rest, expected_version: poly.version } });
                toast("Região atualizada; nova versão registrada.", "success");
              } else {
                await api("/api/delivery-polygons", { method: "POST", body: payload });
                toast("Região criada.", "success");
              }
              cancelDraw();
              await Promise.all([loadPolygons(), loadAreas()]);
              return true;
            } catch (err) { toast(errorText(err), "error"); return false; }
          },
        },
      ],
    }).then((created) => {
      if (!created) cancelDraw();
    });
  }

  async function deletePolygon(poly) {
    if (!poly || !state.admin) return;
    const ok = await confirmDialog({
      title: "Excluir região?",
      message: `A região "${poly.name}" deixa de bloquear ou cobrir pontos no mapa. A ação é auditada.`,
      confirmLabel: "Excluir região", danger: true,
    });
    if (!ok) return;
    try {
      await api(`/api/delivery-polygons/${poly.id}?version=${poly.version}`, { method: "DELETE" });
      toast("Região excluída.", "success");
      await loadPolygons();
    } catch (err) { toast(errorText(err), "error"); }
  }

  /* ------------------------------------------------------------- desenho */

  function startDraw(kind) {
    if (!state.admin) { toast("Somente administradores podem desenhar regiões.", "warning"); return; }
    state.drawMode = kind;
    state.drawPoints = [];
    const box = $("#draw-box");
    if (box) box.classList.remove("hidden");
    const label = $("#draw-label");
    if (label) label.textContent = kind === "block" ? "Desenhando bloqueio" : "Desenhando zona especial";
    updateDrawUI();
    const map = $("#area-map");
    if (map) map.scrollIntoView({ behavior: "smooth", block: "center" });
  }

  function cancelDraw() {
    state.drawMode = null;
    state.drawPoints = [];
    const box = $("#draw-box");
    if (box) box.classList.add("hidden");
    updateDrawUI();
  }

  function updateDrawUI() {
    const count = $("#draw-count");
    if (count) count.textContent = `${state.drawPoints.length} ponto(s)`;
    const finish = $("#draw-finish");
    if (finish) finish.disabled = state.drawPoints.length < 3;
    renderDraw();
  }

  /* ---------------------------------------------------------------- mapa */

  function storeLatLng() {
    if (state.config && Number(state.config.store_lat) && Number(state.config.store_lng)) {
      return L.latLng(Number(state.config.store_lat), Number(state.config.store_lng));
    }
    return L.latLng(-23.55052, -46.633308);
  }

  function latLngToMeters(latlng) {
    const origin = storeLatLng();
    const latRad = origin.lat * Math.PI / 180;
    return {
      x_m: Math.round((latlng.lng - origin.lng) * 111320 * Math.cos(latRad)),
      y_m: Math.round((latlng.lat - origin.lat) * 110540),
    };
  }

  function metersToLatLng(point) {
    const origin = storeLatLng();
    const latRad = origin.lat * Math.PI / 180;
    return L.latLng(
      origin.lat + Number(point.y_m || 0) / 110540,
      origin.lng + Number(point.x_m || 0) / (111320 * Math.cos(latRad)),
    );
  }

  function initRealMap() {
    if (!window.L) return;
    const box = $("#area-map");
    if (!box) return;
    if (!state.leafletMap) {
      const origin = storeLatLng();
      state.leafletMap = L.map(box, { zoomControl: true }).setView(origin, 13);
      const tiles = L.tileLayer("https://tile.openstreetmap.org/{z}/{x}/{y}.png", {
        maxZoom: 19,
        attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap contributors</a>',
      }).addTo(state.leafletMap);
      tiles.on("tileerror", () => {
        const status = $("#map-status");
        if (status) status.textContent = "Não foi possível carregar os tiles do mapa. Verifique a conexão e tente atualizar.";
      });
      state.leafletStore = L.layerGroup().addTo(state.leafletMap);
      state.leafletBands = L.layerGroup().addTo(state.leafletMap);
      state.leafletPolygons = L.layerGroup().addTo(state.leafletMap);
      state.leafletDraw = L.layerGroup().addTo(state.leafletMap);
      state.leafletTest = L.layerGroup().addTo(state.leafletMap);
      state.leafletMap.on("click", onRealMapClick);
    }
    renderMap();
  }

  function renderMap() {
    if (!state.leafletMap) return;
    const origin = storeLatLng();
    state.leafletStore.clearLayers();
    L.marker(origin).bindPopup("Loja").addTo(state.leafletStore);

    state.leafletBands.clearLayers();
    state.bands.filter((b) => b.active).forEach((b) => {
      L.circle(origin, {
        radius: b.max_distance_m,
        color: "#2457B8",
        fillColor: "#2457B8",
        fillOpacity: 0.04,
        weight: 2,
      }).bindTooltip(`${b.name} · até ${kmInput(b.max_distance_m)} km`).addTo(state.leafletBands);
    });

    state.leafletPolygons.clearLayers();
    state.polygons.filter((p) => p.active).forEach((p) => {
      const points = (p.points || []).map(metersToLatLng);
      if (points.length < 3) return;
      L.polygon(points, {
        color: p.kind === "block" ? "#A3483D" : "#286B50",
        fillColor: p.kind === "block" ? "#A3483D" : "#286B50",
        fillOpacity: 0.18,
        weight: 2,
      }).bindTooltip(p.name).addTo(state.leafletPolygons);
    });
    renderTestPoint();
    renderDraw();
  }

  function renderTestPoint() {
    if (!state.leafletTest) return;
    state.leafletTest.clearLayers();
    if (!state.testPoint) return;
    const latlng = metersToLatLng(state.testPoint);
    L.circleMarker(latlng, {
      radius: 7, color: "#FFFFFF", weight: 2,
      fillColor: "#8B5B11", fillOpacity: 1,
    }).bindTooltip("Ponto testado").addTo(state.leafletTest);
  }

  function renderDraw() {
    if (!state.leafletDraw) return;
    state.leafletDraw.clearLayers();
    if (!state.drawPoints.length) return;
    const points = state.drawPoints.map(metersToLatLng);
    if (points.length >= 3) {
      L.polygon(points, { color: "#2457B8", fillOpacity: 0.12, dashArray: "6 4" }).addTo(state.leafletDraw);
    } else {
      L.polyline(points, { color: "#2457B8", dashArray: "6 4" }).addTo(state.leafletDraw);
    }
    points.forEach((point, i) => L.circleMarker(point, {
      radius: i === 0 ? 6 : 4, color: "#2457B8", fillColor: i === 0 ? "#2457B8" : "#FFFFFF", fillOpacity: 1,
    }).addTo(state.leafletDraw));
  }

  async function onRealMapClick(ev) {
    const point = latLngToMeters(ev.latlng);
    if (state.drawMode) {
      state.drawPoints.push(point);
      updateDrawUI();
      return;
    }
    if (!state.admin && (!state.config || !state.config.store_lat)) return;
    if (state.admin && (!state.config || !state.config.store_lat)) {
      const ok = await confirmDialog({
        title: "Definir localização da loja?",
        message: "Este ponto será usado como origem das faixas e polígonos.",
        confirmLabel: "Definir loja",
      });
      if (!ok) return;
      state.config = await api("/api/delivery-config", {
        method: "PUT",
        body: { store_lat: ev.latlng.lat, store_lng: ev.latlng.lng },
      });
      toast("Localização da loja definida.", "success");
      if (state.leafletMap) state.leafletMap.setView(ev.latlng, 13);
      renderMap();
      return;
    }
    state.testPoint = point;
    await runPointQuote(point);
  }

  /* -------------------------------------------------------------- cotação */

  function orderCents() {
    const value = toCents($("#quote-order").value);
    if (!Number.isFinite(value) || value < 0) { toast("Valor do pedido inválido.", "warning"); return null; }
    return value;
  }

  async function requestQuote(payload) {
    const order = orderCents();
    if (order === null) return;
    const box = $("#quote-result");
    box.className = "px-md py-sm border-b border-divider bg-canvas min-h-[76px]";
    box.innerHTML = '<p class="font-meta text-meta text-muted">Consultando a regra de entrega…</p>';
    try {
      const q = await api("/api/delivery/quote", { method: "POST", body: { ...payload, order_cents: order } });
      renderQuote(q);
    } catch (err) {
      box.className = "px-md py-sm border-b border-divider bg-attention-soft min-h-[76px]";
      box.innerHTML = `<div class="flex items-start gap-sm text-attention">${ic("error", "text-[20px]")}<div><p class="font-label text-label">Não foi possível consultar</p><p class="font-meta text-meta mt-xs">${esc(errorText(err))}</p></div></div>`;
    }
  }

  function renderQuote(q) {
    const box = $("#quote-result");
    const source = q.source === "area" ? "Bairro/CEP" : q.source === "band" ? "Faixa por distância" : q.source === "polygon" ? (q.polygon && q.polygon.kind === "block" ? "Bloqueio" : "Zona especial") : q.source;
    const name = q.polygon ? q.polygon.name : q.band ? q.band.name : q.area ? q.area.name : "";
    const dist = q.distance_m > 0 ? `${(q.distance_m / 1000).toFixed(1).replace(".", ",")} km · ` : "";
    const meta = `${dist}${source}${name ? ` · ${esc(name)}` : ""}`;
    let tone = "success";
    let title = "Entrega disponível";
    let icon = "check_circle";
    let detail = "";
    if (q.blocked) {
      tone = "danger"; title = "Área bloqueada"; icon = "block";
      detail = "A região está excluída da entrega por um bloqueio ativo.";
    } else if (!q.available) {
      tone = "danger"; title = "Fora da área de entrega"; icon = "wrong_location";
      detail = "Nenhuma faixa, zona especial ou bairro/CEP atende este ponto.";
    } else if (q.below_min) {
      tone = "attention"; title = "Pedido mínimo não atingido"; icon = "shopping_cart";
      detail = `Mínimo de ${esc(q.min_order_brl)} · faltam ${esc(money(q.min_order_cents - q.order_cents))}.`;
    } else {
      const fee = q.free_delivery ? "Frete grátis" : `Taxa ${esc(q.fee_brl)}`;
      detail = `${fee} · mínimo ${esc(q.min_order_brl)}${q.free_above_cents ? ` · grátis a partir de ${esc(q.free_above_brl)}` : ""} · ${q.eta_min_minutes}–${q.eta_max_minutes} min`;
    }
    const palette = {
      success: "bg-success-soft text-success",
      attention: "bg-attention-soft text-attention",
      danger: "bg-danger-soft text-danger",
    }[tone];
    box.className = `px-md py-sm border-b border-divider ${palette} min-h-[76px]`;
    box.innerHTML = `<div class="flex items-start gap-sm">
${ic(icon, "text-[20px] shrink-0")}
<div class="min-w-0">
<p class="font-label text-label">${esc(title)}${name ? ` · ${esc(name)}` : ""}</p>
<p class="font-meta text-meta mt-xs">${detail}</p>
<p class="font-meta text-meta opacity-80 mt-xs">${meta} · pedido ${esc(q.order_brl)}</p>
</div></div>`;
  }

  async function runAreaQuote(ev) {
    ev.preventDefault();
    const raw = $("#quote-input").value.trim();
    if (!raw) { toast("Informe um CEP, bairro ou endereço.", "warning"); return; }
    const digits = raw.replace(/\D/g, "");
    const cep = digits.length === 8 ? digits : "";
    const useAreas = Boolean((state.config && state.config.use_areas) || state.tab === "bairros");

    let areaQuote = null;
    if (useAreas) {
      const order = orderCents();
      if (order === null) return;
      try {
        areaQuote = await api("/api/delivery/quote", {
          method: "POST",
          body: { mode: "area", cep, address: raw, order_cents: order },
        });
        if (areaQuote.available || state.tab === "bairros") {
          state.testPoint = null;
          renderTestPoint();
          renderQuote(areaQuote);
          return;
        }
      } catch (err) {
        toast(errorText(err), "error");
        return;
      }
    }

    try {
      const elapsed = Date.now() - state.lastGeocodeAt;
      if (elapsed < 1000) await new Promise((resolve) => setTimeout(resolve, 1000 - elapsed));
      state.lastGeocodeAt = Date.now();
      const params = new URLSearchParams({ q: raw, format: "json", limit: "1", countrycodes: "br" });
      const response = await fetch(`https://nominatim.openstreetmap.org/search?${params}`, {
        headers: { "Accept": "application/json" },
        referrerPolicy: "strict-origin-when-cross-origin",
      });
      if (!response.ok) throw new Error("Falha ao consultar o mapa externo");
      const results = await response.json();
      if (!results.length) {
        if (areaQuote) {
          state.testPoint = null;
          renderTestPoint();
          renderQuote(areaQuote);
          return;
        }
        toast("Endereço não encontrado no mapa. Clique no mapa ou simule por km.", "warning");
        return;
      }
      const result = results[0];
      const latlng = L.latLng(Number(result.lat), Number(result.lon));
      const point = latLngToMeters(latlng);
      if (state.leafletMap) state.leafletMap.setView(latlng, 15);
      await runPointQuote(point);
    } catch (err) {
      if (areaQuote) {
        state.testPoint = null;
        renderTestPoint();
        renderQuote(areaQuote);
        return;
      }
      toast("Mapa externo indisponível; clique no mapa ou simule por distância em km.", "warning");
    }
  }

  async function runDistanceQuote() {
    const raw = $("#quote-distance").value.trim();
    if (!raw) { toast("Informe a distância em km.", "warning"); return; }
    const km = Number(raw.replace(",", "."));
    if (!Number.isFinite(km) || km <= 0 || km > 100) { toast("Distância inválida: use de 0,1 a 100 km.", "warning"); return; }
    state.testPoint = null;
    renderTestPoint();
    await requestQuote({ mode: "distance", distance_m: Math.round(km * 1000) });
  }

  async function runPointQuote(point) {
    state.testPoint = point;
    renderTestPoint();
    const km = Math.hypot(point.x_m, point.y_m) / 1000;
    const status = $("#map-status");
    if (status) status.textContent = `Ponto selecionado a ${km.toFixed(1).replace(".", ",")} km da loja.`;
    await requestQuote({ mode: "distance", x_m: point.x_m, y_m: point.y_m });
  }

  /* ------------------------------------------------------------ bairros */

  function renderSummary() {
    const active = state.areas.filter((a) => a.active);
    const count = $("#area-count");
    if (count) count.textContent = String(active.length);
    const avg = active.length ? Math.round(active.reduce((sum, a) => sum + a.fee_cents, 0) / active.length) : 0;
    const avgEl = $("#area-avg-fee");
    if (avgEl) avgEl.textContent = money(avg);
    const maxEta = active.reduce((max, a) => Math.max(max, a.eta_max_minutes || 0), 0);
    const etaEl = $("#area-max-eta");
    if (etaEl) etaEl.textContent = maxEta ? `${maxEta} min` : "—";
    const foot = $("#areas-footnote");
    if (foot) foot.textContent = `${state.areas.length} área(s) no histórico · ${active.length} ativa(s). A edição exige step-up e gera nova versão.`;
  }

  function renderCoverage() {
    const list = $("#coverage-list");
    if (!list) return;
    const all = [];
    for (const a of state.areas.filter((x) => x.active)) {
      for (const p of prefixList(a.cep_prefixes)) all.push({ prefix: p, area: a });
    }
    all.sort((a, b) => a.prefix.localeCompare(b.prefix));
    const summary = $("#coverage-summary");
    if (summary) summary.textContent = `${all.length} prefixo(s)`;
    if (!all.length) {
      list.innerHTML = '<span class="font-meta text-meta text-muted">Nenhum prefixo cadastrado. O vínculo ocorre pelo nome do bairro.</span>';
      return;
    }
    list.innerHTML = all.map(({ prefix, area }) => `<span class="inline-flex items-center gap-xs px-sm py-xs rounded-badge bg-canvas border border-divider font-data text-data text-ink" title="${esc(area.name)}"><span class="w-2 h-2 rounded-full ${area.active ? "bg-success" : "bg-outline"}"></span>${esc(prefix)}</span>`).join("");
  }

  function renderAreas() {
    const box = $("#areas-list");
    if (!box) return;
    if (!state.areas.length) {
      box.innerHTML = '<p class="font-meta text-meta text-muted">Nenhuma área cadastrada. Crie a primeira para liberar o cálculo de frete por bairro/CEP.</p>';
      return;
    }
    box.innerHTML = state.areas.map((a) => {
      const prefixes = prefixList(a.cep_prefixes);
      return `<div class="p-sm rounded-control bg-canvas border border-divider space-y-xs">
<div class="flex items-start justify-between gap-sm">
<div class="min-w-0">
<div class="font-label text-label text-ink truncate">${esc(a.name)}</div>
<div class="font-meta text-meta text-muted">${prefixes.length ? prefixes.map((p) => `<span class="font-data">${esc(p)}</span>`).join(", ") : "bairro"} · v${a.version}</div>
</div>
${a.active ? badge("Ativa", "bg-success-soft text-success") : badge("Inativa", "bg-canvas text-muted border border-divider")}
</div>
<div class="font-meta text-meta text-muted">${esc(a.fee_brl)} · ${a.eta_min_minutes}–${a.eta_max_minutes} min · mínimo ${esc(a.min_order_brl)}</div>
<div class="flex items-center gap-xs">
<button type="button" data-versions="${a.id}" class="inline-flex items-center gap-xs min-h-[36px] px-sm rounded-control bg-surface border border-divider text-ink font-label text-label hover:bg-canvas">${ic("history", "text-[16px]")}Versões</button>
${state.admin ? `<button type="button" data-edit="${a.id}" class="inline-flex items-center gap-xs min-h-[36px] px-sm rounded-control bg-surface border border-divider text-ink font-label text-label hover:bg-canvas">${ic("edit", "text-[16px]")}Editar</button>
<button type="button" data-toggle="${a.id}" class="inline-flex items-center gap-xs min-h-[36px] px-sm rounded-control bg-surface border border-divider ${a.active ? "text-danger" : "text-success"} font-label text-label hover:bg-canvas">${ic(a.active ? "toggle_on" : "toggle_off", "text-[16px]")}${a.active ? "Desativar" : "Reativar"}</button>` : ""}
</div>
</div>`;
    }).join("");
    box.querySelectorAll("[data-versions]").forEach((btn) => btn.addEventListener("click", () => openVersions(Number(btn.dataset.versions))));
    box.querySelectorAll("[data-edit]").forEach((btn) => btn.addEventListener("click", () => openAreaForm(state.areas.find((a) => a.id === Number(btn.dataset.edit)))));
    box.querySelectorAll("[data-toggle]").forEach((btn) => btn.addEventListener("click", () => toggleArea(state.areas.find((a) => a.id === Number(btn.dataset.toggle)))));
  }

  function areaFormBody(area) {
    const input = "w-full min-h-[44px] rounded-control border border-outline bg-surface px-sm font-body text-body text-ink focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none";
    return `<div class="grid grid-cols-1 sm:grid-cols-2 gap-md">
<div class="sm:col-span-2"><label class="block font-label text-label text-ink mb-xs" for="area-name">Nome da área</label>
<input id="area-name" class="${input}" maxlength="80" placeholder="Ex.: Centro, Zona Sul" value="${esc(area ? area.name : "")}" /></div>
<div class="sm:col-span-2"><label class="block font-label text-label text-ink mb-xs" for="area-prefixes">Prefixos de CEP</label>
<input id="area-prefixes" class="${input} font-data text-data" placeholder="04538, 04539, 04540" value="${esc(area ? area.cep_prefixes : "")}" />
<p class="mt-xs font-meta text-meta text-muted">Separe por vírgula. O prefixo mais específico vence. Deixe vazio para casar apenas pelo nome do bairro.</p></div>
<div><label class="block font-label text-label text-ink mb-xs" for="area-fee">Taxa de entrega (R$)</label>
<input id="area-fee" inputmode="decimal" class="${input} font-data text-data" value="${area ? centsInput(area.fee_cents) : "0,00"}" /></div>
<div><label class="block font-label text-label text-ink mb-xs" for="area-min">Pedido mínimo (R$)</label>
<input id="area-min" inputmode="decimal" class="${input} font-data text-data" value="${area ? centsInput(area.min_order_cents) : "0,00"}" /></div>
<div><label class="block font-label text-label text-ink mb-xs" for="area-eta-min">Prazo mínimo (min)</label>
<input id="area-eta-min" type="number" min="1" max="600" class="${input} font-data text-data" value="${area ? area.eta_min_minutes : 30}" /></div>
<div><label class="block font-label text-label text-ink mb-xs" for="area-eta-max">Prazo máximo (min)</label>
<input id="area-eta-max" type="number" min="1" max="600" class="${input} font-data text-data" value="${area ? area.eta_max_minutes : 50}" /></div>
<label class="sm:col-span-2 inline-flex items-center gap-sm font-meta text-meta text-ink"><input id="area-active" type="checkbox" class="h-4 w-4 rounded border-outline text-primary" ${!area || area.active ? "checked" : ""}/> Área ativa para novos pedidos</label>
</div>`;
  }

  function readAreaForm(content) {
    const name = content.querySelector("#area-name").value.trim();
    const prefixes = content.querySelector("#area-prefixes").value.trim();
    const fee = toCents(content.querySelector("#area-fee").value);
    const min = toCents(content.querySelector("#area-min").value);
    const etaMin = Number(content.querySelector("#area-eta-min").value);
    const etaMax = Number(content.querySelector("#area-eta-max").value);
    const active = content.querySelector("#area-active").checked;
    if (!name) throw new Error("Informe o nome da área.");
    if (!Number.isFinite(fee) || fee < 0) throw new Error("Taxa de entrega inválida.");
    if (!Number.isFinite(min) || min < 0) throw new Error("Pedido mínimo inválido.");
    if (!Number.isInteger(etaMin) || !Number.isInteger(etaMax) || etaMin < 1 || etaMax < etaMin) throw new Error("Prazo inválido: o máximo deve ser maior ou igual ao mínimo.");
    if (etaMax > 600) throw new Error("Prazo máximo de 600 minutos.");
    return { name, cep_prefixes: prefixes, fee_cents: fee, eta_min_minutes: etaMin, eta_max_minutes: etaMax, min_order_cents: min, active };
  }

  function openAreaForm(area) {
    if (!state.admin) { toast("Somente administradores podem alterar áreas.", "warning"); return; }
    modal({
      title: area ? `Editar área · ${area.name}` : "Nova área de entrega",
      wide: true,
      body: areaFormBody(area),
      actions: [
        { label: "Cancelar", value: null },
        {
          label: area ? "Salvar alterações" : "Criar área", primary: true,
          onClick: async (content) => {
            let payload;
            try { payload = readAreaForm(content); } catch (err) { toast(err.message, "warning"); return false; }
            try {
              if (area) {
                await api(`/api/delivery-areas/${area.id}`, { method: "PATCH", body: { ...payload, expected_version: area.version } });
                toast("Área atualizada; nova versão registrada.", "success");
              } else {
                await api("/api/delivery-areas", { method: "POST", body: payload });
                toast("Área criada.", "success");
              }
              await loadAreas();
              return true;
            } catch (err) { toast(errorText(err), "error"); return false; }
          },
        },
      ],
    });
  }

  async function toggleArea(area) {
    if (!area || !state.admin) return;
    const ok = await confirmDialog({
      title: area.active ? "Desativar área?" : "Reativar área?",
      message: area.active
        ? `A área "${area.name}" deixa de aceitar novos pedidos. Pedidos existentes não são alterados.`
        : `A área "${area.name}" volta a aceitar novos pedidos com a taxa e o prazo atuais.`,
      confirmLabel: area.active ? "Desativar" : "Reativar",
      danger: area.active,
    });
    if (!ok) return;
    try {
      await api(`/api/delivery-areas/${area.id}`, {
        method: "PATCH",
        body: {
          name: area.name, cep_prefixes: area.cep_prefixes, fee_cents: area.fee_cents,
          eta_min_minutes: area.eta_min_minutes, eta_max_minutes: area.eta_max_minutes,
          min_order_cents: area.min_order_cents, active: !area.active, expected_version: area.version,
        },
      });
      toast(area.active ? "Área desativada." : "Área reativada.", "success");
      await loadAreas();
    } catch (err) { toast(errorText(err), "error"); }
  }

  async function openVersions(areaId) {
    const area = state.areas.find((a) => a.id === areaId);
    modal({
      title: `Histórico · ${area ? area.name : "área"}`,
      wide: true,
      body: '<p class="font-meta text-meta text-muted">Carregando versões…</p>',
      actions: [{ label: "Fechar", value: null }],
      onMount: async (content) => {
        const render = async () => {
          try {
            const rows = await api(`/api/delivery-areas/${areaId}/versions`);
            if (!rows || !rows.length) {
              content.innerHTML = '<p class="font-meta text-meta text-muted">Nenhuma versão registrada ainda.</p>';
              return;
            }
            content.innerHTML = `<div class="space-y-sm">${rows.map((v) => `<div class="p-md rounded-control bg-canvas border border-divider flex flex-col sm:flex-row sm:items-center justify-between gap-sm">
<div>
<div class="font-data text-data text-ink">v${v.version} <span class="font-meta text-meta text-muted">· ${esc(Ops.dateTime(v.created_at))}</span></div>
<div class="font-meta text-meta text-muted">${esc(v.snapshot.name)} · ${esc(v.snapshot.fee_brl)} · ${v.snapshot.eta_min_minutes}–${v.snapshot.eta_max_minutes} min · ${esc(v.snapshot.min_order_brl)} mínimo</div>
</div>
${state.admin ? `<button class="min-h-[36px] px-sm rounded-control bg-surface border border-outline text-ink font-label text-label hover:bg-canvas" type="button" data-restore="${v.version}">Restaurar</button>` : ""}
</div>`).join("")}</div>`;
            content.querySelectorAll("[data-restore]").forEach((btn) => btn.addEventListener("click", async () => {
              const version = Number(btn.dataset.restore);
              const ok = await confirmDialog({
                title: `Restaurar versão ${version}?`,
                message: "Os valores atuais serão substituídos pelo snapshot escolhido e uma nova versão será criada. A ação é auditada.",
                confirmLabel: "Restaurar",
              });
              if (!ok) return;
              try {
                await api(`/api/delivery-areas/${areaId}/versions/${version}/restore`, { method: "POST", body: {} });
                toast("Versão restaurada.", "success");
                await loadAreas();
                await render();
              } catch (err) { toast(errorText(err), "error"); }
            }));
          } catch (err) {
            content.innerHTML = `<p class="font-meta text-meta text-danger">${esc(errorText(err))}</p>`;
          }
        };
        await render();
      },
    });
  }

  /* ---------------------------------------------------------------- abas */

  function applyTab(tab, updateURL = true) {
    if (!["raios", "desenho", "bairros"].includes(tab)) tab = "raios";
    state.tab = tab;
    document.querySelectorAll("[data-area-tab]").forEach((btn) => {
      const on = btn.dataset.areaTab === tab;
      btn.setAttribute("aria-selected", String(on));
      btn.className = `min-h-[44px] px-sm py-xs rounded-control font-label text-label text-center ${on ? "bg-primary-soft text-primary" : "bg-surface text-ink border border-divider hover:bg-canvas"}`;
    });
    document.querySelectorAll("[data-area-panel]").forEach((panel) => {
      const on = panel.dataset.areaPanel === tab;
      panel.hidden = !on;
      panel.classList.toggle("hidden", !on);
    });
    if (updateURL) {
      const url = new URL(location.href);
      if (tab === "raios") url.searchParams.delete("modo");
      else url.searchParams.set("modo", tab);
      history.replaceState(null, "", url);
    }
  }

  /* --------------------------------------------------------------- init */

  async function init() {
    state.admin = isAdmin();
    applyTab(new URLSearchParams(location.search).get("modo") || "raios", false);

    document.querySelectorAll("[data-area-tab]").forEach((btn) => {
      btn.addEventListener("click", () => applyTab(btn.dataset.areaTab));
    });

    if (!state.admin) {
      ["#new-area-btn", "#new-band-btn", "#draw-block-btn", "#draw-special-btn"].forEach((sel) => {
        const btn = $(sel);
        if (btn) { btn.disabled = true; btn.title = "Somente administradores"; btn.classList.add("opacity-50"); }
      });
      const toggle = $("#use-areas-toggle");
      if (toggle) { toggle.disabled = true; toggle.title = "Somente administradores"; }
    }

    $("#new-area-btn").addEventListener("click", () => openAreaForm(null));
    $("#new-band-btn").addEventListener("click", () => openBandForm(null));
    $("#draw-block-btn").addEventListener("click", () => startDraw("block"));
    $("#draw-special-btn").addEventListener("click", () => startDraw("special"));
    $("#draw-undo").addEventListener("click", () => { state.drawPoints.pop(); updateDrawUI(); });
    $("#draw-cancel").addEventListener("click", cancelDraw);
    $("#draw-finish").addEventListener("click", () => openPolygonForm(null));

    $("#quote-form").addEventListener("submit", runAreaQuote);
    $("#quote-distance-btn").addEventListener("click", runDistanceQuote);
    $("#quote-clear").addEventListener("click", () => {
      $("#quote-input").value = "";
      $("#quote-distance").value = "";
      state.testPoint = null;
      renderTestPoint();
      const box = $("#quote-result");
      box.className = "px-md py-sm border-b border-divider bg-canvas min-h-[76px]";
      box.innerHTML = '<div class="flex items-start gap-sm text-muted"><span class="material-symbols-outlined text-[20px]" aria-hidden="true">info</span><p class="font-meta text-meta">Informe um CEP/bairro, uma distância em km ou clique no mapa.</p></div>';
      const status = $("#map-status");
      if (status) status.textContent = "Mapa real OpenStreetMap. Clique para testar um ponto.";
    });

    $("#areas-refresh").addEventListener("click", loadAll);

    const toggle = $("#use-areas-toggle");
    if (toggle) {
      toggle.addEventListener("change", async () => {
        const next = toggle.checked;
        const ok = await confirmDialog({
          title: next ? "Priorizar bairros/CEP?" : "Priorizar raios e polígonos?",
          message: next
            ? "O simulador e as cotações sem modo explícito passam a resolver primeiro por bairro/CEP."
            : "O simulador sem modo explícito passa a resolver por distância e polígonos. Localizações enviadas no WhatsApp também validam polígonos e raios.",
          confirmLabel: "Aplicar",
        });
        if (!ok) { toggle.checked = !next; return; }
        try {
          state.config = await api("/api/delivery-config", { method: "PUT", body: { use_areas: next } });
          toggle.checked = Boolean(state.config.use_areas);
          renderConfigState();
          toast("Prioridade de entrega atualizada.", "success");
        } catch (err) {
          toggle.checked = !next;
          toast(errorText(err), "error");
        }
      });
    }

    const refresh = Ops.debounce(() => loadAll(), 900);
    for (const name of ["order.created", "payment.updated"]) Ops.onEvent(name, refresh);
    await loadAll();
  }

  return { init };
})();
