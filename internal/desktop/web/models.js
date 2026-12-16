"use strict";

const { openModels, compact } = (({ api, view, el, t }) => {
  // ---- models -----------------------------------------------------------------

  async function openModels(provider = "") {
    let data = { providers: [], models: [] };
    let details = false;
    // Which job the chosen model does; Ctrl+A cycles it, as in the terminal.
    const roles = ["coder", "task", "title", "summarizer"];
    const roleName = (r) => ({ task: t("tarefas", "tasks"), title: t("títulos", "titles"), summarizer: t("resumos", "summaries") })[r] || "";
    let role = "coder";
    const tabs = el("div", { class: "tabs", "data-title": t("Provedores", "Providers") });
    const status = el("div", { class: "nothing" }, t("Carregando…", "Loading…"));
    const pane = el("div", { class: "pane" });
    const list = makeList({ items: [], onPick: (item) => use(item.model), onMove: () => drawPane() });
    const search = searchField(t("Buscar por nome ou ID", "Search by name or ID"), list);
    const wrap = el("div", {});
    const d = openDialog({
      title: t("Escolher modelo", "Choose model"), body: wrap, list,
      onKey: (event) => {
        // With nothing typed, ←→ walk the provider tabs.
        if (details && event.key === "ArrowRight") { event.preventDefault(); pane.querySelector("button")?.focus(); return true; }
        if (!details && (event.key === "ArrowLeft" || event.key === "ArrowRight") && !search.input.value) { event.preventDefault(); switchProvider(event.key === "ArrowLeft" ? -1 : 1); return true; }
        if (event.key === "Enter") { const item = list.current(); if (item) use(item.model); return true; }
        if (event.key === "Tab") { event.preventDefault(); switchProvider(event.shiftKey ? -1 : 1); return true; }
        if (event.ctrlKey && event.key.toLowerCase() === "d") { event.preventDefault(); details = !details; layout(); return true; }
        if (event.ctrlKey && event.key.toLowerCase() === "p") { event.preventDefault(); openSettings(0); return true; }
        if (event.ctrlKey && event.key.toLowerCase() === "a") { event.preventDefault(); role = roles[(roles.indexOf(role) + 1) % roles.length]; load(data.provider); return true; }
        return false;
      },
    });
    const facts = (m) => {
      const out = [];
      if (m.context) out.push((m.estimated ? "~" : "") + compact(m.context));
      if (m.tools) out.push(t("ferramentas", "tools"));
      if (m.images) out.push(t("imagens", "images"));
      if (m.id === data.active) out.push(t("em uso", "in use"));
      return out.join(" · ");
    };
    const fill = () => {
      const local = t("Locais", "Local"), cloud = t("Nuvem", "Cloud");
      let models = data.models.filter((m) => details || !m.embedding);
      models.sort((a, b) => (a.embedding - b.embedding) || (a.id === data.active ? -1 : b.id === data.active ? 1 : 0) || (a.cloud - b.cloud) || a.label.localeCompare(b.label));
      // The details sheet lists plainly, as the proposal draws it.
      list.items = models.map((m) => ({ id: m.id, title: m.label, model: m, group: details ? "" : m.cloud ? cloud : local, mark: m.id === data.active ? "✓" : "", faint: m.embedding, right: details ? (m.embedding ? "embeddings" : "") : facts(m) }));
      list.select((item) => item.id === data.active);
    };
    const drawTabs = () => {
      tabs.replaceChildren(...data.providers.map((p) => el("button", { type: "button", class: `tab${p.id === data.provider ? " on" : ""}`, onclick: () => load(p.id) }, p.name)));
    };
    const name = () => data.providers.find((p) => p.id === data.provider);
    const drawPane = () => {
      if (!details) return;
      const item = list.current();
      pane.replaceChildren();
      if (!item) return;
      const m = item.model;
      const tags = [];
      if (m.embedding) tags.push(el("span", { class: "tag", style: "color:var(--faint)" }, "embeddings"));
      else if (m.tools) tags.push(el("span", { class: "tag", style: "color:var(--ok);border-color:#2b4a3c" }, t("ferramentas", "tools")));
      if (m.reasoning) tags.push(el("span", { class: "tag", style: "color:var(--info)" }, t("raciocínio", "reasoning")));
      tags.push(m.images ? el("span", { class: "tag", style: "color:var(--user)" }, t("imagens", "images")) : el("span", { class: "tag", style: "color:var(--faint)" }, t("sem imagens", "no images")));
      const kv = el("dl", { class: "kv" });
      const pair = (k, v) => kv.append(el("dt", {}, k), el("dd", {}, v));
      const inUse = data.loaded?.[m.label]?.context;
      pair(t("Contexto", "Context"), inUse && m.context && inUse !== m.context
        ? `${compact(inUse)} ${t("em uso", "in use")} · ${compact(m.context)} ${t("suportado", "supported")}`
        : m.context ? `${m.estimated ? "~" : ""}${compact(m.context)}${m.id === data.active ? t(" · em uso", " · in use") : ""}` : t("não informado", "not reported"));
      if (m.output) pair(t("Saída", "Output"), `${m.output} ${t("tokens por resposta", "tokens per reply")}`);
      const held = data.loaded?.[m.label];
      if (data.loaded && !m.cloud) {
        pair(t("Carregado", "Loaded"), held ? `● ${t("sim", "yes")} · ${held.placement} · ${(held.bytes / 1e9).toFixed(1)} GB` : t("não", "no"));
      }
      pair(t("Execução", "Runs"), m.cloud ? t("nuvem", "cloud") : t("local", "local"));
      if (m.id === data.active && view.conversation?.speed) pair(t("Velocidade", "Speed"), `≈ ${Math.round(view.conversation.speed)} t/s ${t("na última resposta", "on the last reply")}`);
      if (m.api) pair("API", m.api);
      pane.append(el("div", {}, el("h3", {}, m.label), el("div", { style: "margin-top:6px" }, tags)), kv);
      if (m.embedding) pane.append(el("div", { class: "tip" }, t("Gera embeddings; não serve para conversar.", "Makes embeddings; not for chat.")));
      else {
        const actions = el("div", { class: "row" }, el("button", { type: "button", class: "act primary", onclick: () => use(m) }, t("Usar este modelo", "Use this model")));
        // The knobs belong to the model in use.
        if (m.id === data.active && role === "coder") {
          const windows = [0, 8192, 16384, 32768, 65536, 131072];
          const ctx = data.context || {};
          const ctxSelect = el("select", { class: "act knob", "aria-label": t("Contexto", "Context"), onchange: (e) => knob("/api/model/context", { window: Number(e.target.value) }) },
            windows.map((w) => { const o = el("option", { value: String(w) }, `${t("Contexto", "Context")}: ${w ? compact(w) : t("automático", "automatic")}`); if ((ctx.auto ? 0 : ctx.window) === w) o.selected = true; return o; }));
          if (!ctx.auto && !windows.includes(ctx.window)) ctxSelect.prepend(el("option", { value: String(ctx.window), selected: "" }, `${t("Contexto", "Context")}: ${compact(ctx.window)}`));
          const reasoning = data.reasoning || { choices: [] };
          const effortName = (e) => ({ low: t("baixo", "low"), medium: t("médio", "medium"), high: t("alto", "high"), minimal: t("mínimo", "minimal"), none: t("nenhum", "none") })[e] || e;
          const reasonSelect = el("select", { class: "act knob", "aria-label": t("Raciocínio", "Reasoning"), disabled: reasoning.choices?.length ? null : "", onchange: (e) => knob("/api/model/reasoning", { effort: e.target.value }) },
            reasoning.choices?.length
              ? reasoning.choices.map((c) => { const o = el("option", { value: c }, `${t("Raciocínio", "Reasoning")}: ${effortName(c)}`); if (c === reasoning.current) o.selected = true; return o; })
              : [el("option", {}, `${t("Raciocínio", "Reasoning")}: ${t("não suportado", "not supported")}`)]);
          actions.append(ctxSelect, reasonSelect);
        }
        pane.append(actions);
      }
    };
    const layout = () => {
      fill();
      const p = name();
      d.panel.className = `dlg${details ? " mid" : ""}`;
      d.panel.querySelector(".edge.left").textContent = [details ? t("Escolher modelo · detalhes", "Choose model · details") : t("Escolher modelo", "Choose model"), roleName(role)].filter(Boolean).join(" · ");
      const chat = data.models.filter((m) => !m.embedding).length;
      d.meta(details ? [p?.name, p?.host].filter(Boolean).join(" · ") : p ? `${p.name} · ${chat} ${t("de", "of")} ${data.models.length}` : "");
      d.keys(details
        ? [["Enter", t("usar", "use")], ["Ctrl+D", t("ocultar detalhes", "hide details")], ["Tab", t("provedor", "provider")], ["Esc", t("fechar", "close"), true]]
        : [["Enter", t("usar", "use")], ["Tab", t("provedor", "provider")], ["Ctrl+A", t("função", "role")], ["Ctrl+D", t("detalhes", "details")], ["Ctrl+P", t("conexão", "connection")], ["Esc", t("fechar", "close"), true]]);
      wrap.replaceChildren();
      wrap.className = details ? "" : "pick";
      if (details) { wrap.append(el("div", { class: "split" }, el("div", { class: "col" }, list.node), pane)); drawPane(); }
      else {
        wrap.append(tabs, search.node);
        if (data.error) wrap.append(el("div", { class: "nothing bad-t" }, `${t("Catálogo indisponível", "Catalog unavailable")}: ${data.error}`));
        wrap.append(list.node);
      }
      if (!data.providers.length) wrap.append(el("div", { class: "nothing" }, t("Nenhuma conexão ativa · Ctrl+P configura uma", "No active connection · Ctrl+P sets one up")));
    };
    const load = async (id) => {
      wrap.replaceChildren(status);
      try { data = await api(`/api/models?role=${role}${id ? "&provider=" + encodeURIComponent(id) : ""}`); }
      catch (error) { data = { providers: [], models: [], error: error.message }; }
      drawTabs();
      search.input.value = "";
      list.setQuery("");
      layout();
    };
    // knob changes the model in use, then reads the picker again.
    const knob = async (path, body) => {
      try { await api(path, body); await loadState(); renderFrame(); await load(data.provider); details = true; layout(); }
      catch (error) { pane.append(el("div", { class: "desc bad-t" }, error.message)); }
    };
    const switchProvider = (step) => {
      const ids = data.providers.map((p) => p.id);
      if (ids.length < 2) return;
      load(ids[(ids.indexOf(data.provider) + step + ids.length) % ids.length]);
    };
    const use = async (m) => {
      if (m.embedding) return;
      try {
        const chosen = await api("/api/model", { provider: m.provider, id: m.id, role });
        if (role === "coder") { view.state.model = chosen.label; view.state.context = chosen.context; }
        closeDialog();
        renderFrame();
      } catch (error) { status.textContent = error.message; wrap.prepend(el("div", { class: "nothing bad-t" }, error.message)); }
    };
    await load(provider);
  }

  function compact(n) {
    if (n >= 1024 && n % 1024 === 0) return n / 1024 + "k";
    if (n >= 1000) return Math.round(n / 1000) + "k";
    return String(n);
  }
  return { openModels, compact };
})(screenContext);
