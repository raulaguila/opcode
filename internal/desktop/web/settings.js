"use strict";

const { openSettings } = (({ api, view, el, t }) => {
  // ---- settings ---------------------------------------------------------------

  const sections = () => [t("Conexões", "Connections"), t("Interface", "Interface"), t("Trabalho", "Work"), t("Aprovação", "Approval"), t("Atalhos", "Shortcuts"), t("Integrações", "Integrations"), t("Avançado", "Advanced")];
  const sectionOf = (s) => s.category === "interface" || s.category === "sessions" ? 1 : s.category === "shortcuts" ? 4 : s.category === "execution" ? (s.advanced ? 6 : 2) : -1;

  function options(setting) {
    const help = setting.help.split(" (")[0];
    const list = help.split(", ");
    if (list.length < 2 || list.some((o) => !o || /[ –+]/.test(o))) return [];
    return list;
  }
  function optionLabel(v) {
    return ({ dark: t("Escuro", "Dark"), light: t("Claro", "Light"), system: t("Sistema", "System"), true: t("Sim", "Yes"), false: t("Não", "No"), pt: "Português", en: "English", auto: "Auto", shown: t("Sempre", "Always"), hidden: t("Nunca", "Never"), off: t("Desligado", "Off"), bell: t("sino", "bell"), ask: modeLabel("ask"), plan: modeLabel("plan"), execute: modeLabel("execute") })[v] || v;
  }
  const helpText = {
    "app.theme": ["Escuro é o do protótipo; Sistema segue o seu computador", "Dark is the proposal's; System follows your computer"],
    "tui.language": ["Textos da interface e respostas", "Interface copy and replies"],
    "tui.proseWidth": ["Largura máxima das mensagens, em colunas · 0 usa a largura toda", "Widest a message runs, in columns · 0 uses the full width"],
    "tui.sidebar": ["Auto aparece a partir de 140 colunas", "Auto appears from 140 columns"],
    "tui.notifications": ["Ao terminar uma tarefa longa ou pedir aprovação", "When a long task ends or asks for approval"],
    "preferences.showProcess": ["Mostra cada ferramenta numa linha, sem agrupar", "Shows each tool on its own line, ungrouped"],
    "preferences.resumeLast": ["Abre a última conversa ao iniciar", "Opens the last conversation at start"],
    "preferences.modelTitles": ["Permite uma consulta para gerar o título · Desative para usar a primeira mensagem", "Allow a model request to generate the title · Turn off to use the first message"],
    "runtime.mode": ["Modo das novas conversas", "Mode for new conversations"],
    "runtime.maxSteps": ["Chamadas ao modelo por tentativa · 0–500 (0 sem limite)", "Model requests per attempt · 0–500 (0 for no cap)"],
    "runtime.maxSeconds": ["Segundos por turno · 0–86400 (0 sem limite)", "Seconds per turn · 0–86400 (0 for no cap)"],
    "runtime.toolBudget": ["Bytes de resultados de ferramentas por tentativa · 4096–1048576", "Tool result bytes per attempt · 4096–1048576"],
    "runtime.firstTokenTimeout": ["Segundos até o primeiro token · 1–1800", "Seconds to the first token · 1–1800"],
    "runtime.idleTimeout": ["Segundos sem resposta do modelo · 1–600", "Seconds without model output · 1–600"],
    "runtime.embeddingModel": ["Modelo de embeddings no Ollama local, ex.: nomic-embed-text · vazio desliga", "Embedding model in the local Ollama, e.g. nomic-embed-text · empty turns it off"],
    "runtime.webSearch": ["Busca externa; cada destino ainda pede aprovação de rede", "External search; each destination still asks for network approval"],
  };

  async function openSettings(section = 0) {
    let prefs = { settings: [], path: "" }, conns = { items: [], presets: [], integrations: [], detected: [] };
    let selected = 0, query = "", saved = "", problem = "";
    // Two levels: the section menu, then the section's items. ↑↓ move within a
    // level, → or Enter goes in, ← comes back out.
    let pane = "nav";
    const probes = new Map();
    const nav = el("nav", { "aria-label": t("Seções", "Sections") });
    const content = el("div", { style: "min-width:0;overflow-y:auto" });
    const d = openDialog({
      title: t("Configurações", "Settings"), size: "wide",
      body: el("div", { class: "split settings" }, el("div", { class: "col", style: "padding-top:0" }, nav), content),
      onKey: (event) => {
        // A value being typed keeps its keys; the search field only lends them.
        const active = document.activeElement;
        const typing = ["INPUT", "SELECT"].includes(active?.tagName) && !(active.closest(".search") && !(active.value && (event.key === "ArrowLeft" || event.key === "ArrowRight")));
        if (typing && event.key !== "Escape" && event.key !== "Tab") return false;
        if (event.key === "Tab") { event.preventDefault(); go((section + (event.shiftKey ? -1 : 1) + 7) % 7); return true; }
        const step = event.key === "ArrowDown" ? 1 : event.key === "ArrowUp" ? -1 : 0;
        if (pane === "nav") {
          if (step) { event.preventDefault(); go((section + step + 7) % 7); return true; }
          if (event.key === "ArrowRight" || event.key === "Enter") { event.preventDefault(); if (count()) { pane = "content"; selected = 0; draw(); } return true; }
          return false;
        }
        if (step) { event.preventDefault(); const n = count(); if (n) { selected = (selected + step + n) % n; draw(); } return true; }
        if (event.key === "ArrowLeft") { event.preventDefault(); pane = "nav"; draw(); return true; }
        if (section === 0) return connectionKey(event);
        if (section === 3 && ["ArrowRight", " ", "Enter"].includes(event.key)) { event.preventDefault(); view.policy = view.policy === "auto" ? "sandboxed" : "auto"; renderFrame(); draw(); return true; }
        if ([1, 2, 4, 6].includes(section)) return prefKey(event);
        if (section === 5 && (event.key === "Enter" || event.key === " ")) { event.preventDefault(); const found = conns.detected[selected]; if (found) enableServer(found.name); return true; }
        return false;
      },
    });
    const theme = () => ({ path: "app.theme", label: t("Tema", "Theme"), category: "interface", help: "dark, light, system", value: themeChoice(), origin: "" });
    const rows = () => [theme(), ...prefs.settings].filter((s) => s.path !== "tui.sidebar" && sectionOf(s) === section && (!query || (s.label + " " + s.path).toLowerCase().includes(query.toLowerCase())));
    const count = () => section === 0 ? conns.items.length : section === 3 ? 1 : section === 5 ? conns.detected.length : rows().length;
    const go = (n) => { section = n; selected = 0; query = ""; saved = ""; problem = ""; draw(); };
    const legend = () => {
      if (pane === "nav") return [["↑↓", t("seção", "section")], ["→", t("abrir", "open")], ["Esc", t("fechar", "close"), true]];
      if (section === 0) return [["↑↓", t("conexão", "connection")], ["Enter", t("editar", "edit")], ["N", t("nova", "new")], ["T", t("testar", "test")], ["D", t("excluir", "delete")], ["←", t("menu", "menu")], ["Esc", t("fechar", "close"), true]];
      if (section === 3) return [["→", t("trocar", "switch")], ["←", t("menu", "menu")], ["Esc", t("fechar", "close"), true]];
      if (section === 5) return conns.detected.length
        ? [["↑↓", t("escolher", "choose")], ["Enter", t("ativar", "turn on")], ["←", t("menu", "menu")], ["Esc", t("fechar", "close"), true]]
        : [["←", t("menu", "menu")], ["Esc", t("fechar", "close"), true]];
      const out = [["↑↓", t("preferência", "preference")], ["→", t("valor", "value")], ["←", t("menu", "menu")]];
      out.push([t("Salva ao mudar", "Saves on change"), saved ? "· ✓ " + t("salvo", "saved") : "", false, saved ? "saved" : ""]);
      out.push(["Esc", t("fechar", "close"), true]);
      return out;
    };
    const draw = () => {
      const warn = 0;
      nav.replaceChildren(...sections().map((name, i) => el("div", { class: `nav${i === section ? " on" : ""}${i === section && pane === "content" ? " away" : ""}`, onclick: () => { pane = "content"; go(i); } },
        el("span", {}, name), i === 0 && conns.items.length ? el("span", { style: "color:var(--muted)" }, String(conns.items.length)) : i === 5 && warn ? el("span", { class: "warn" }, `${warn} ${t("aviso", "warning")}`) : null)));
      d.meta(prefs.path);
      d.keys(legend());
      content.replaceChildren();
      if (problem) content.append(el("div", { class: "nothing bad-t" }, problem));
      if (section === 0) drawConnections();
      else if (section === 3) drawApproval();
      else if (section === 5) drawIntegrations();
      else drawPrefs();
    };
    const drawPrefs = () => {
      const field = el("input", { type: "text", placeholder: t("Buscar preferência", "Search preferences"), value: query, "aria-label": t("Buscar preferência", "Search preferences") });
      field.addEventListener("input", () => { query = field.value; selected = 0; const pos = field.selectionStart; draw(); const f = content.querySelector(".search input"); f.focus(); f.setSelectionRange(pos, pos); });
      content.append(el("label", { class: "search", style: "margin:0 20px 6px;padding:7px 12px" }, el("span", {}, "⌕"), field));
      const list = rows();
      if (!list.length) content.append(el("div", { class: "nothing" }, t("Nada encontrado", "Nothing found")));
      list.forEach((s, i) => {
        const opts = options(s);
        let control;
        if (s.origin === "environment") control = el("span", { class: "env" }, `${s.value} · ${t("variável de ambiente", "environment variable")}`);
        else if (opts.length && opts.length <= 3) control = el("span", { class: "seg" }, opts.map((o) => el("button", { type: "button", class: o === s.value ? "on" : "", onclick: () => save(s, o) }, optionLabel(o))));
        else if (opts.length) {
          control = el("select", { "aria-label": s.label, onchange: (e) => save(s, e.target.value) }, opts.map((o) => { const opt = el("option", { value: o }, optionLabel(o)); if (o === s.value) opt.selected = true; return opt; }));
        } else {
          control = el("input", { type: "text", value: s.value, "aria-label": s.label });
          control.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); save(s, control.value.trim()); } });
          control.addEventListener("change", () => save(s, control.value.trim()));
        }
        const help = helpText[s.path] ? t(...helpText[s.path]) : s.category === "shortcuts" ? t("Ctrl ou Alt com uma letra", "Ctrl or Alt with a letter") : s.help;
        content.append(el("div", { class: `pref${pane === "content" && i === selected ? " sel" : ""}`, onclick: () => { pane = "content"; selected = i; d.keys(legend()); nav.querySelector(".on")?.classList.add("away"); content.querySelectorAll(".pref").forEach((p, j) => p.classList.toggle("sel", j === i)); } },
          el("span", { class: "name" }, s.label), control, el("span", { class: "desc" }, help), el("span", {})));
      });
    };
    const prefKey = (event) => {
      const s = rows()[selected];
      if (!s) return false;
      const opts = options(s);
      if (opts.length && ["ArrowRight", " ", "Enter"].includes(event.key)) {
        event.preventDefault();
        const i = opts.indexOf(s.value);
        save(s, opts[(i + 1) % opts.length]);
        return true;
      }
      if (event.key === "Enter" && !opts.length) { event.preventDefault(); content.querySelectorAll(".pref")[selected]?.querySelector("input")?.focus(); return true; }
      return false;
    };
    const save = async (s, value) => {
      if (s.path === "app.theme") {
        try { localStorage.setItem("opcode-theme", value); } catch {}
        applyTheme(value);
        saved = "1";
        draw();
        return;
      }
      try {
        await api("/api/settings", { path: s.path, value });
        saved = "1"; problem = "";
        prefs = await api("/api/settings");
        if (s.path === "tui.language") { view.lang = value === "en" ? "en" : "pt"; render(); }
        if (s.path === "runtime.mode" && !view.session) { view.mode = value; renderFrame(); }
        if (s.path === "tui.proseWidth" || s.path === "preferences.showProcess") { await loadState(); render(); }
      } catch (error) { problem = error.message; saved = ""; }
      draw();
    };
    const drawApproval = () => {
      const seg = el("span", { class: "seg" },
        el("button", { type: "button", class: view.policy === "sandboxed" ? "on" : "", onclick: () => { view.policy = "sandboxed"; renderFrame(); draw(); } }, "Sandbox"),
        el("button", { type: "button", class: view.policy === "auto" ? "on" : "", onclick: () => { view.policy = "auto"; renderFrame(); draw(); } }, t("Aprovar por mim", "Approve for me")));
      content.append(el("div", { class: `pref${pane === "content" ? " sel" : ""}` }, el("span", { class: "name" }, t("Política desta conversa", "This conversation's policy")), seg,
        el("span", { class: "desc" }, t("Aprovar por mim também baixa as dependências declaradas do projeto", "Approve for me also fetches the project's declared dependencies")), el("span", {})),
        el("div", { class: "nothing", style: "padding-top:12px" }, t("Edições e comandos no sandbox não pedem. Internet e arquivos fora do projeto pedem. Sem sandbox, todo comando pede.", "Edits and sandboxed commands do not ask. Internet and files outside the project ask. Without the sandbox, every command asks.")));
    };
    const drawIntegrations = () => {
      content.append(el("div", { class: "pane" }, el("h3", {}, t("Servidores de linguagem e MCP", "Language servers and MCP")),
        conns.integrations.length ? el("div", {}, conns.integrations.map((name) => el("div", {}, el("span", { class: "ok-t" }, "● "), name))) : el("div", { class: "desc" }, t("Nenhuma integração configurada.", "No integrations configured.")),
        conns.detected.length ? el("div", { style: "margin-top:16px" }, el("h3", {}, t("Encontrados neste computador", "Found on this computer")),
          conns.detected.map((found, i) => el("div", { class: `pref${pane === "content" && i === selected ? " sel" : ""}` },
            el("span", { class: "name" }, found.name),
            el("button", { type: "button", class: "act", onclick: () => enableServer(found.name) }, t("Ativar", "Turn on")),
            el("span", { class: "desc" }, found.languages.join(", ")), el("span", {}))),
          el("div", { class: "desc" }, t("O servidor liga ao abrir um arquivo da linguagem.", "It starts when a file of its language is opened."))) : null,
        saved ? el("div", { class: "ok-t", style: "margin-top:12px" }, saved) : null,
        el("div", { class: "tip" }, t("Use opcode mcp no terminal para gerenciar MCP. Configure outros servidores de linguagem em ~/.opcode/config.json.", "Use opcode mcp in the terminal to manage MCP. Configure other language servers in ~/.opcode/config.json."))));
    };
    const enableServer = async (name) => {
      try {
        await api("/api/integrations/lsp", { name });
        conns = await api("/api/connections");
        selected = Math.min(selected, Math.max(0, conns.detected.length - 1));
        saved = `✓ ${name} ${t("ativo", "on")}`; problem = "";
      } catch (error) { problem = error.message; }
      draw();
    };
    const drawConnections = () => {
      const cards = el("div", { class: "cards" });
      conns.items.forEach((c, i) => {
        const inUse = c.provider === conns.active;
        const icon = c.disabled ? el("span", { style: "color:var(--faint)" }, "○") : c.key_missing ? el("span", { class: "warn-t" }, "▲") : el("span", { class: "ok-t" }, "●");
        const state = c.disabled ? el("span", { class: "desc" }, t("desativada", "disabled")) : c.key_missing ? el("span", { class: "desc warn-t" }, t("chave ausente", "key missing")) : inUse ? el("span", { class: "desc" }, t("em uso", "in use")) : el("span", {});
        const card = el("div", { class: `card2${pane === "content" && i === selected ? " sel" : ""}${c.disabled ? " off" : ""}`, onclick: () => { pane = "content"; selected = i; draw(); } },
          icon, el("span", { class: "nm" }, c.name), state);
        if (!c.disabled) {
          const auth = { none: t("sem autenticação", "no authentication"), api_key: t("chave no arquivo de configuração", "key in config file"), vault: t("chave no cofre do sistema", "key in system vault"), environment: c.env + (c.key_missing ? t(" não definida", " not set") : "") }[c.auth];
          const probe = probes.get(c.provider);
          const detail = el("span", { class: "desc full" }, `${c.url || t("endereço padrão do provedor", "provider default address")} · ${auth}`);
          if (probe) detail.append(" · ", el("span", { class: probe.ok ? "" : "bad-t" }, probe.text));
          card.append(el("span", {}), detail, el("span", {}));
          const btn = (label, action) => el("button", { type: "button", class: "btn2", onclick: (e) => { e.stopPropagation(); action(); } }, label);
          const buttons = c.key_missing ? [btn(t("Editar", "Edit"), () => editConnection(c)), btn(t("Desativar", "Disable"), () => enable(c, false))]
            : [btn(t("Editar", "Edit"), () => editConnection(c)), btn(t("Testar", "Test"), () => probe_(c)), btn(t("Modelos", "Models"), () => { closeDialog(); openModels(c.provider); })];
          card.append(el("span", {}), el("span", { class: "btns" }, buttons));
        } else {
          card.addEventListener("dblclick", () => enable(c, true));
        }
        if (i === selected && confirmDelete) card.append(el("span", {}), el("span", { class: "full bad-t" }, t("Excluir esta conexão? Enter confirma · Esc cancela", "Delete this connection? Enter confirms · Esc cancels")));
        cards.append(card);
      });
      cards.append(el("button", { type: "button", class: "add", onclick: () => editConnection(null) }, t("+ Nova conexão · Ollama, OpenAI, Anthropic, Gemini, OpenRouter…", "+ New connection · Ollama, OpenAI, Anthropic, Gemini, OpenRouter…")));
      content.append(cards);
    };
    let confirmDelete = false;
    const connectionKey = (event) => {
      const c = conns.items[selected];
      const k = event.key.toLowerCase();
      if (confirmDelete) {
        if (event.key === "Enter" && c) { event.preventDefault(); remove(c); }
        if (event.key === "Escape") { confirmDelete = false; draw(); }
        return true;
      }
      if (event.ctrlKey || event.altKey || event.metaKey) return false;
      if (k === "n") { event.preventDefault(); editConnection(null); return true; }
      if (event.key === "Enter" && c) { event.preventDefault(); editConnection(c); return true; }
      if (k === "t" && c) { event.preventDefault(); probe_(c); return true; }
      if (k === "m" && c && !c.disabled) { event.preventDefault(); closeDialog(); openModels(c.provider); return true; }
      if (k === "a" && c) { event.preventDefault(); enable(c, c.disabled); return true; }
      if (k === "d" && c) { event.preventDefault(); confirmDelete = true; draw(); return true; }
      return false;
    };
    const probe_ = async (c) => {
      probes.set(c.provider, { ok: true, text: t("testando…", "testing…") });
      draw();
      try {
        const r = await api("/api/connections/test", { provider: c.provider });
        probes.set(c.provider, r.ok ? { ok: true, text: `${r.models} ${t("modelos", "models")} · ${r.ms} ms` } : { ok: false, text: t("sem resposta", "no response") });
      } catch { probes.set(c.provider, { ok: false, text: t("sem resposta", "no response") }); }
      if (dialog?.panel === d.panel) draw();
    };
    const enable = async (c, on) => {
      try { await api("/api/connections/enabled", { id: c.id, legacy: c.legacy, enabled: on }); problem = ""; await loadConnections(); }
      catch (error) { problem = error.message; draw(); }
    };
    const remove = async (c) => {
      confirmDelete = false;
      try { await api("/api/connections/delete", { id: c.id, legacy: c.legacy }); problem = ""; selected = 0; await loadConnections(); }
      catch (error) { problem = error.message; draw(); }
    };
    const loadConnections = async () => {
      conns = await api("/api/connections");
      draw();
      for (const c of conns.items) if (!c.disabled && !c.key_missing && !probes.has(c.provider)) probe_(c);
    };
    prefs = await api("/api/settings");
    await loadConnections();
    go(section);
  }
  return { openSettings };
})(screenContext);
