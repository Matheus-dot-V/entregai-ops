"use strict";

window.OpsMenu = (() => {
  const { $, esc, badge, api, rawRequest, toast, modal, confirmDialog, errorText, money, debounce } = Ops;

  const state = {
    started: false,
    admin: false,
    categories: [],
    items: [],
    next: null,
    search: "",
    category: 0,
    categoriesOpen: false,
  };

  const isAdmin = () => Ops.state.user && Ops.state.user.role === "admin";

  function toCents(value) {
    let s = String(value ?? "").trim().replace(/[R$\s]/g, "");
    if (!s) return NaN;
    if (s.includes(",")) s = s.replace(/\./g, "").replace(",", ".");
    const n = Number(s);
    return Number.isFinite(n) ? Math.round(n * 100) : NaN;
  }

  const centsInput = (cents) => (Number(cents || 0) / 100).toFixed(2).replace(".", ",");

  const categoryName = (id) => {
    const cat = state.categories.find((c) => c.id === id);
    return cat ? cat.name : "Sem categoria";
  };

  /* ------------------------------------------------------------- carregamento */

  async function loadCategories() {
    const rows = await api("/api/catalog/categories?include_inactive=true");
    state.categories = Array.isArray(rows) ? rows : [];
    renderCategoryFilter();
    if (state.categoriesOpen) renderCategories();
  }

  async function loadItems(reset) {
    const params = new URLSearchParams();
    params.set("limit", "50");
    if (state.search) params.set("search", state.search);
    if (state.category) params.set("category_id", String(state.category));
    if (!reset && state.next) params.set("cursor", state.next);
    const envelope = await rawRequest(`/api/catalog/items?${params.toString()}`);
    const rows = envelope && Array.isArray(envelope.data) ? envelope.data : [];
    state.items = reset ? rows : state.items.concat(rows);
    state.next = envelope && envelope.page && envelope.page.has_more ? envelope.page.next_cursor : null;
    renderItems();
  }

  async function refresh() {
    try {
      await Promise.all([loadCategories(), loadItems(true)]);
    } catch (err) {
      const box = $("#menu-list");
      if (box) box.innerHTML = `<p class="py-md font-meta text-meta text-danger">${esc(errorText(err))}</p>`;
      const count = $("#menu-count");
      if (count) count.textContent = "Falha ao carregar o cardápio.";
    }
  }

  /* ------------------------------------------------------------------- render */

  function renderCategoryFilter() {
    const select = $("#menu-category-filter");
    if (!select) return;
    const current = state.category;
    select.innerHTML = ['<option value="0">Todas as categorias</option>']
      .concat(state.categories.map((c) => `<option value="${c.id}">${esc(c.name)}${c.active ? "" : " (inativa)"}</option>`))
      .join("");
    select.value = String(current);
  }

  function renderItems() {
    const box = $("#menu-list");
    if (!box) return;
    if (!state.items.length) {
      box.innerHTML = '<p class="py-md font-meta text-meta text-muted">Nenhum item encontrado. Ajuste a busca ou crie o primeiro item.</p>';
    } else {
      box.innerHTML = state.items.map(itemRow).join("");
    }
    const count = $("#menu-count");
    if (count) count.textContent = `${state.items.length} item(ns) carregado(s)`;
    const low = state.items.filter((it) => it.track_stock && it.stock_qty <= 5).length;
    const lowBox = $("#menu-low-stock");
    if (lowBox) lowBox.textContent = low ? `${low} com estoque baixo` : "";
    const more = $("#menu-more");
    if (more) more.classList.toggle("hidden", !state.next);
  }

  function itemRow(it) {
    const tags = [];
    if (!it.active) tags.push(badge("Inativo", "bg-canvas text-muted border border-divider"));
    if (it.sold_out) tags.push(badge("Esgotado", "bg-danger-soft text-danger border border-danger/20"));
    const aliases = (it.aliases || []).map((a) => a.alias);
    const extras = (it.extras || []).filter((e) => e.active);
    const stock = it.track_stock
      ? `${it.stock_qty} em estoque`
      : "sem controle de estoque";
    const stockClass = it.track_stock && it.stock_qty <= 5 ? "text-attention" : "text-muted";
    const actions = state.admin
      ? `<div class="flex items-center gap-xs">
<button type="button" data-menu-edit="${it.id}" class="inline-flex items-center justify-center w-[44px] h-[44px] rounded-control border border-divider bg-surface text-ink hover:bg-canvas" aria-label="Editar ${esc(it.name)}"><span class="material-symbols-outlined text-[20px]">edit</span></button>
<button type="button" data-menu-stock="${it.id}" class="inline-flex items-center justify-center w-[44px] h-[44px] rounded-control border border-divider bg-surface text-ink hover:bg-canvas" aria-label="Ajustar estoque de ${esc(it.name)}"><span class="material-symbols-outlined text-[20px]">inventory_2</span></button>
<button type="button" data-menu-del="${it.id}" class="inline-flex items-center justify-center w-[44px] h-[44px] rounded-control border border-divider bg-surface text-danger hover:bg-danger-soft" aria-label="Desativar ${esc(it.name)}"><span class="material-symbols-outlined text-[20px]">delete</span></button>
</div>`
      : "";
    return `<div class="py-sm flex flex-col sm:flex-row sm:items-center gap-sm">
<div class="min-w-0 flex-1">
<div class="flex flex-wrap items-center gap-sm">
<span class="font-label text-label text-ink">${esc(it.name)}</span>
${tags.join("")}
<span class="font-meta text-meta text-muted">${esc(it.category || categoryName(it.category_id))}</span>
</div>
${it.description ? `<p class="font-meta text-meta text-muted mt-xs">${esc(it.description)}</p>` : ""}
${aliases.length ? `<p class="font-meta text-meta text-muted mt-xs">Também: ${aliases.map(esc).join(", ")}</p>` : ""}
${extras.length ? `<p class="font-meta text-meta text-muted mt-xs">Adicionais: ${extras.map((e) => `${esc(e.name)} (${esc(e.price_brl)})`).join(", ")}</p>` : ""}
</div>
<div class="flex items-center justify-between sm:justify-end gap-md shrink-0">
<div class="text-left sm:text-right">
<div class="font-data text-data text-ink">${esc(it.price_brl || money(it.price_cents))}</div>
<div class="font-meta text-meta ${stockClass}">${esc(stock)}</div>
</div>
${actions}
</div>
</div>`;
  }

  function renderCategories() {
    const box = $("#menu-categories-list");
    if (!box) return;
    if (!state.categories.length) {
      box.innerHTML = '<p class="py-sm font-meta text-meta text-muted">Nenhuma categoria cadastrada.</p>';
      return;
    }
    box.innerHTML = state.categories.map((c) => {
      const actions = state.admin
        ? `<div class="flex items-center gap-xs">
<button type="button" data-cat-rename="${c.id}" class="inline-flex items-center justify-center w-[36px] h-[36px] rounded-control text-ink hover:bg-surface" aria-label="Renomear ${esc(c.name)}"><span class="material-symbols-outlined text-[18px]">edit</span></button>
<button type="button" data-cat-toggle="${c.id}" class="inline-flex items-center justify-center w-[36px] h-[36px] rounded-control text-ink hover:bg-surface" aria-label="${c.active ? "Desativar" : "Ativar"} ${esc(c.name)}"><span class="material-symbols-outlined text-[18px]">${c.active ? "toggle_on" : "toggle_off"}</span></button>
<button type="button" data-cat-del="${c.id}" class="inline-flex items-center justify-center w-[36px] h-[36px] rounded-control text-danger hover:bg-danger-soft" aria-label="Excluir ${esc(c.name)}"><span class="material-symbols-outlined text-[18px]">delete</span></button>
</div>`
        : "";
      return `<div class="py-sm flex items-center justify-between gap-sm">
<div class="min-w-0 flex items-center gap-sm">
<span class="font-label text-label text-ink truncate">${esc(c.name)}</span>
${c.active ? "" : badge("Inativa", "bg-canvas text-muted border border-divider")}
</div>
${actions}
</div>`;
    }).join("");
  }

  /* -------------------------------------------------------------------- item */

  function extraRow(extra) {
    const e = extra || {};
    const hasValue = Boolean(e.id || e.name);
    return `<div class="grid grid-cols-1 sm:grid-cols-[minmax(0,1fr)_110px_80px_44px] gap-xs items-end" data-extra-row data-extra-id="${e.id || ""}">
<div><label class="block font-meta text-meta text-muted mb-xs">Adicional</label><input data-extra-name maxlength="80" class="w-full min-h-[40px] px-sm py-xs bg-surface text-ink border border-outline rounded-control font-body text-body focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none" value="${esc(e.name || "")}"/></div>
<div><label class="block font-meta text-meta text-muted mb-xs">Preço (R$)</label><input data-extra-price inputmode="decimal" class="w-full min-h-[40px] px-sm py-xs bg-surface text-ink border border-outline rounded-control font-data text-data focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none" value="${hasValue ? esc(centsInput(e.price_cents)) : ""}"/></div>
<div><label class="block font-meta text-meta text-muted mb-xs">Máx.</label><input data-extra-max type="number" min="1" max="99" class="w-full min-h-[40px] px-sm py-xs bg-surface text-ink border border-outline rounded-control font-data text-data focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none" value="${e.max_qty || 1}"/></div>
<button type="button" data-extra-del class="inline-flex items-center justify-center w-[44px] h-[40px] rounded-control border border-divider bg-surface text-danger hover:bg-danger-soft" aria-label="Remover adicional"><span class="material-symbols-outlined text-[18px]">delete</span></button>
</div>`;
  }

  function itemFormBody(item) {
    const cats = state.categories.filter((c) => c.active || (item && c.id === item.category_id));
    const options = cats.map((c) => `<option value="${c.id}"${item && item.category_id === c.id ? " selected" : ""}>${esc(c.name)}</option>`).join("");
    const aliases = item ? (item.aliases || []).map((a) => a.alias).join(", ") : "";
    const extras = item ? (item.extras || []).map(extraRow).join("") : "";
    return `<div class="space-y-md">
<div><label class="block font-label text-label text-ink mb-xs" for="menu-item-name">Nome</label><input id="menu-item-name" maxlength="120" class="w-full min-h-[44px] px-md py-sm bg-surface text-ink border border-outline rounded-control font-body text-body focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none" value="${esc(item ? item.name : "")}"/></div>
<div class="grid grid-cols-1 sm:grid-cols-2 gap-md">
<div><label class="block font-label text-label text-ink mb-xs" for="menu-item-category">Categoria</label><select id="menu-item-category" class="w-full min-h-[44px] px-md py-sm bg-surface text-ink border border-outline rounded-control font-body text-body">${options}</select></div>
<div><label class="block font-label text-label text-ink mb-xs" for="menu-item-price">Preço (R$)</label><input id="menu-item-price" inputmode="decimal" class="w-full min-h-[44px] px-md py-sm bg-surface text-ink border border-outline rounded-control font-data text-data focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none" value="${centsInput(item ? item.price_cents : 0)}"/></div>
</div>
<div><label class="block font-label text-label text-ink mb-xs" for="menu-item-description">Descrição</label><textarea id="menu-item-description" rows="2" maxlength="500" class="w-full px-md py-sm bg-surface text-ink border border-outline rounded-control font-body text-body focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none">${esc(item ? item.description : "")}</textarea></div>
<div class="grid grid-cols-1 sm:grid-cols-2 gap-sm">
<label class="inline-flex items-center gap-sm font-label text-label text-ink"><input id="menu-item-active" type="checkbox" class="w-5 h-5 rounded border-outline text-primary focus:ring-primary"${!item || item.active ? " checked" : ""}/> Item ativo</label>
<label class="inline-flex items-center gap-sm font-label text-label text-ink"><input id="menu-item-track" type="checkbox" class="w-5 h-5 rounded border-outline text-primary focus:ring-primary"${item && item.track_stock ? " checked" : ""}/> Controlar estoque</label>
</div>
<div><label class="block font-label text-label text-ink mb-xs" for="menu-item-aliases">Sinônimos</label><input id="menu-item-aliases" maxlength="500" placeholder="Separe por vírgula: coca, refrigerante" class="w-full min-h-[44px] px-md py-sm bg-surface text-ink border border-outline rounded-control font-body text-body focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none" value="${esc(aliases)}"/></div>
<div class="space-y-xs">
<div class="flex items-center justify-between gap-sm"><span class="font-label text-label text-ink">Adicionais</span><button type="button" id="menu-extra-add" class="inline-flex items-center gap-xs min-h-[36px] px-sm py-xs rounded-control border border-divider bg-surface text-ink font-label text-label hover:bg-canvas"><span class="material-symbols-outlined text-[18px]">add</span>Adicionar</button></div>
<div id="menu-extra-rows" class="space-y-xs">${extras}</div>
</div>
${item ? `<p class="font-meta text-meta text-muted">Estoque atual: <span class="font-data text-ink">${item.stock_qty}</span>. Use o botão de estoque na lista para ajustar e registrar o motivo.</p>` : ""}
</div>`;
  }

  function bindItemForm(content) {
    const add = content.querySelector("#menu-extra-add");
    const rows = content.querySelector("#menu-extra-rows");
    if (add && rows) {
      add.addEventListener("click", () => rows.insertAdjacentHTML("beforeend", extraRow(null)));
      rows.addEventListener("click", (ev) => {
        const del = ev.target.closest("[data-extra-del]");
        if (del) del.closest("[data-extra-row]").remove();
      });
    }
  }

  function readItemForm(content) {
    const name = content.querySelector("#menu-item-name").value.trim();
    if (!name) throw new Error("Informe o nome do item.");
    const categoryID = Number(content.querySelector("#menu-item-category").value);
    if (!categoryID) throw new Error("Escolha uma categoria.");
    const price = toCents(content.querySelector("#menu-item-price").value);
    if (!Number.isFinite(price) || price < 0) throw new Error("Preço inválido.");
    const description = content.querySelector("#menu-item-description").value.trim();
    const active = content.querySelector("#menu-item-active").checked;
    const track = content.querySelector("#menu-item-track").checked;
    const aliases = content.querySelector("#menu-item-aliases").value.split(",").map((s) => s.trim()).filter(Boolean);
    const extras = [];
    for (const row of content.querySelectorAll("[data-extra-row]")) {
      const extraName = row.querySelector("[data-extra-name]").value.trim();
      if (!extraName) continue;
      const extraPrice = toCents(row.querySelector("[data-extra-price]").value);
      if (!Number.isFinite(extraPrice) || extraPrice < 0) throw new Error(`Preço inválido no adicional "${extraName}".`);
      const max = Number(row.querySelector("[data-extra-max]").value);
      extras.push({
        id: Number(row.dataset.extraId) || 0,
        name: extraName,
        price_cents: extraPrice,
        max_qty: Number.isInteger(max) && max > 0 ? max : 1,
      });
    }
    return { name, categoryID, price, description, active, track, aliases, extras };
  }

  async function syncAliases(item, desired) {
    const current = item.aliases || [];
    const wanted = new Set(desired.map((a) => a.toLowerCase()));
    for (const alias of current) {
      if (!wanted.has(alias.alias.toLowerCase())) {
        await api(`/api/catalog/aliases/${alias.id}`, { method: "DELETE" });
      }
    }
    const existing = new Set(current.map((a) => a.alias.toLowerCase()));
    for (const alias of desired) {
      if (!existing.has(alias.toLowerCase())) {
        await api(`/api/catalog/items/${item.id}/aliases`, { method: "POST", body: { alias } });
      }
    }
  }

  async function syncExtras(item, desired) {
    const current = item.extras || [];
    const keep = new Set(desired.filter((e) => e.id).map((e) => e.id));
    for (const extra of current) {
      if (!keep.has(extra.id)) await api(`/api/catalog/extras/${extra.id}`, { method: "DELETE" });
    }
    for (const extra of desired) {
      const payload = { name: extra.name, price_cents: extra.price_cents, max_qty: extra.max_qty, active: true };
      if (extra.id) {
        const before = current.find((e) => e.id === extra.id);
        if (before && (before.name !== extra.name || before.price_cents !== extra.price_cents || before.max_qty !== extra.max_qty)) {
          await api(`/api/catalog/extras/${extra.id}`, { method: "PATCH", body: payload });
        }
      } else {
        await api(`/api/catalog/items/${item.id}/extras`, { method: "POST", body: payload });
      }
    }
  }

  async function saveItem(item, content) {
    let form;
    try {
      form = readItemForm(content);
    } catch (err) {
      toast(err.message, "warning");
      return false;
    }
    const body = {
      category_id: form.categoryID,
      name: form.name,
      description: form.description,
      price_cents: form.price,
      track_stock: form.track,
      active: form.active,
    };
    try {
      if (item) {
        body.expected_version = item.version;
        await api(`/api/catalog/items/${item.id}`, { method: "PATCH", body });
        await syncAliases(item, form.aliases);
        await syncExtras(item, form.extras);
      } else {
        body.aliases = form.aliases;
        body.extras = form.extras.map(({ name, price_cents, max_qty }) => ({ name, price_cents, max_qty, active: true }));
        await api("/api/catalog/items", { method: "POST", body });
      }
      toast(item ? "Item atualizado." : "Item criado.", "success");
      await refresh();
      return true;
    } catch (err) {
      toast(errorText(err), "error");
      return false;
    }
  }

  async function openItem(item) {
    if (!state.admin) {
      toast("Somente administradores podem alterar o cardápio.", "warning");
      return;
    }
    if (!state.categories.some((c) => c.active || (item && c.id === item.category_id))) {
      toast("Crie uma categoria ativa antes de cadastrar itens.", "warning");
      return;
    }
    await modal({
      title: item ? `Editar item · ${item.name}` : "Novo item",
      wide: true,
      body: itemFormBody(item),
      onMount: bindItemForm,
      actions: [
        { label: "Cancelar", value: null },
        { label: item ? "Salvar item" : "Criar item", primary: true, onClick: (content) => saveItem(item, content) },
      ],
    });
  }

  async function adjustStock(item) {
    if (!state.admin) {
      toast("Somente administradores podem ajustar o estoque.", "warning");
      return;
    }
    await modal({
      title: `Estoque · ${item.name}`,
      body: `<p class="font-meta text-meta text-muted mb-md">O ajuste define o estoque atual e registra um movimento auditado com o motivo informado.</p>
<div class="space-y-md">
<div><label class="block font-label text-label text-ink mb-xs" for="menu-stock-qty">Novo estoque</label><input id="menu-stock-qty" type="number" min="0" step="1" class="w-full min-h-[44px] px-md py-sm bg-surface text-ink border border-outline rounded-control font-data text-data focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none" value="${item.stock_qty}"/></div>
<div><label class="block font-label text-label text-ink mb-xs" for="menu-stock-reason">Motivo</label><input id="menu-stock-reason" maxlength="120" placeholder="Ex.: contagem, perda, reposição" class="w-full min-h-[44px] px-md py-sm bg-surface text-ink border border-outline rounded-control font-body text-body focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none"/></div>
</div>`,
      actions: [
        { label: "Cancelar", value: null },
        {
          label: "Ajustar estoque", primary: true,
          onClick: async (content) => {
            const qty = Number(content.querySelector("#menu-stock-qty").value);
            const reason = content.querySelector("#menu-stock-reason").value.trim();
            if (!Number.isInteger(qty) || qty < 0) { toast("Quantidade inválida.", "warning"); return false; }
            if (reason.length < 3) { toast("Informe o motivo do ajuste.", "warning"); return false; }
            try {
              await api(`/api/catalog/items/${item.id}/stock`, { method: "POST", body: { quantity: qty, reason } });
              toast("Estoque ajustado.", "success");
              await refresh();
              return true;
            } catch (err) {
              toast(errorText(err), "error");
              return false;
            }
          },
        },
      ],
    });
  }

  async function deactivateItem(item) {
    if (!state.admin) {
      toast("Somente administradores podem alterar o cardápio.", "warning");
      return;
    }
    const ok = await confirmDialog({
      title: "Desativar item?",
      message: `"${item.name}" sai do cardápio do atendente. O histórico de pedidos é preservado e você pode reativá-lo depois pela edição.`,
      confirmLabel: "Desativar",
      danger: true,
    });
    if (!ok) return;
    try {
      await api(`/api/catalog/items/${item.id}?version=${item.version}`, { method: "DELETE" });
      toast("Item desativado.", "success");
      await refresh();
    } catch (err) {
      toast(errorText(err), "error");
    }
  }

  /* -------------------------------------------------------------- categorias */

  async function addCategory() {
    if (!state.admin) { toast("Somente administradores podem alterar categorias.", "warning"); return; }
    const input = $("#menu-cat-name");
    const name = input.value.trim();
    if (!name) { toast("Informe o nome da categoria.", "warning"); return; }
    try {
      await api("/api/catalog/categories", { method: "POST", body: { name, position: 0, active: true } });
      input.value = "";
      toast("Categoria criada.", "success");
      await loadCategories();
    } catch (err) {
      toast(errorText(err), "error");
    }
  }

  async function renameCategory(cat) {
    const value = await modal({
      title: `Renomear categoria · ${cat.name}`,
      body: `<label class="block font-label text-label text-ink mb-xs" for="menu-cat-rename">Nome</label><input id="menu-cat-rename" maxlength="80" class="w-full min-h-[44px] px-md py-sm bg-surface text-ink border border-outline rounded-control font-body text-body focus:border-primary focus:ring-2 focus:ring-primary focus:outline-none" value="${esc(cat.name)}"/>`,
      actions: [
        { label: "Cancelar", value: null },
        {
          label: "Salvar", primary: true,
          onClick: async (content) => {
            const name = content.querySelector("#menu-cat-rename").value.trim();
            if (!name) { toast("Informe o nome da categoria.", "warning"); return false; }
            try {
              await api(`/api/catalog/categories/${cat.id}`, { method: "PATCH", body: { name, expected_version: cat.version } });
              toast("Categoria renomeada.", "success");
              await loadCategories();
              await loadItems(true);
              return true;
            } catch (err) {
              toast(errorText(err), "error");
              return false;
            }
          },
        },
      ],
    });
    return value;
  }

  async function toggleCategory(cat) {
    try {
      await api(`/api/catalog/categories/${cat.id}`, { method: "PATCH", body: { active: !cat.active, expected_version: cat.version } });
      toast(cat.active ? "Categoria desativada." : "Categoria ativada.", "success");
      await loadCategories();
    } catch (err) {
      toast(errorText(err), "error");
    }
  }

  async function deleteCategory(cat) {
    const ok = await confirmDialog({
      title: "Excluir categoria?",
      message: `A categoria "${cat.name}" será desativada. Só é possível excluir categorias sem itens.`,
      confirmLabel: "Excluir",
      danger: true,
    });
    if (!ok) return;
    try {
      await api(`/api/catalog/categories/${cat.id}?version=${cat.version}`, { method: "DELETE" });
      toast("Categoria excluída.", "success");
      await loadCategories();
    } catch (err) {
      toast(errorText(err), "error");
    }
  }

  function toggleCategoriesPanel() {
    state.categoriesOpen = !state.categoriesOpen;
    const panel = $("#menu-categories-panel");
    if (panel) panel.classList.toggle("hidden", !state.categoriesOpen);
    if (state.categoriesOpen) renderCategories();
  }

  /* -------------------------------------------------------------------- bind */

  function bind() {
    $("#menu-new-item").addEventListener("click", () => openItem(null));
    $("#menu-refresh").addEventListener("click", () => refresh());
    $("#menu-categories").addEventListener("click", toggleCategoriesPanel);
    $("#menu-cat-add").addEventListener("click", addCategory);
    $("#menu-more").addEventListener("click", () => loadItems(false));

    const search = $("#menu-search");
    const runSearch = debounce(() => {
      state.search = search.value.trim();
      loadItems(true).catch((err) => toast(errorText(err), "error"));
    }, 300);
    search.addEventListener("input", runSearch);

    $("#menu-category-filter").addEventListener("change", (ev) => {
      state.category = Number(ev.target.value) || 0;
      loadItems(true).catch((err) => toast(errorText(err), "error"));
    });

    $("#menu-list").addEventListener("click", (ev) => {
      const edit = ev.target.closest("[data-menu-edit]");
      if (edit) {
        const item = state.items.find((it) => it.id === Number(edit.dataset.menuEdit));
        if (item) openItem(item);
        return;
      }
      const stock = ev.target.closest("[data-menu-stock]");
      if (stock) {
        const item = state.items.find((it) => it.id === Number(stock.dataset.menuStock));
        if (item) adjustStock(item);
        return;
      }
      const del = ev.target.closest("[data-menu-del]");
      if (del) {
        const item = state.items.find((it) => it.id === Number(del.dataset.menuDel));
        if (item) deactivateItem(item);
      }
    });

    $("#menu-categories-list").addEventListener("click", (ev) => {
      const rename = ev.target.closest("[data-cat-rename]");
      if (rename) {
        const cat = state.categories.find((c) => c.id === Number(rename.dataset.catRename));
        if (cat) renameCategory(cat);
        return;
      }
      const toggle = ev.target.closest("[data-cat-toggle]");
      if (toggle) {
        const cat = state.categories.find((c) => c.id === Number(toggle.dataset.catToggle));
        if (cat) toggleCategory(cat);
        return;
      }
      const del = ev.target.closest("[data-cat-del]");
      if (del) {
        const cat = state.categories.find((c) => c.id === Number(del.dataset.catDel));
        if (cat) deleteCategory(cat);
      }
    });
  }

  async function init() {
    if (!state.started) {
      state.started = true;
      state.admin = isAdmin();
      bind();
    }
    state.admin = isAdmin();
    const newItem = $("#menu-new-item");
    if (newItem) newItem.disabled = !state.admin;
    const catName = $("#menu-cat-name");
    if (catName) catName.disabled = !state.admin;
    const catAdd = $("#menu-cat-add");
    if (catAdd) catAdd.disabled = !state.admin;
    await refresh();
  }

  return { init };
})();
