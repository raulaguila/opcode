// The dialogs and cards beyond the conversation: palette, models, sessions,
// the agent's question, the plan, settings, connections and their form.
"use strict";

// ---- dialog frame ---------------------------------------------------------

let dialog = null; // { close, key(event) → handled }

function openDialog({ title, meta = "", size = "", body, keys = [], onKey, list = null }) {
  closeDialog();
  const metaNode = el("span", { class: "edge right" }, meta);
  const keysNode = el("div", { class: "keys" });
  const panel = el("div", { class: `dlg ${size}`, role: "dialog", "aria-label": title },
    el("span", { class: "edge left" }, title), metaNode, el("div", { class: "dlg-body" }, body), keysNode);
  const veil = el("div", { class: "veil", onmousedown: (e) => { if (e.target === veil) closeDialog(); } }, panel);
  document.body.append(veil);
  $("input").blur();
  // Keys typed right after opening belong to the dialog's first field.
  panel.querySelector("input:not([type=radio]), select, textarea")?.focus();
  dialog = {
    veil, panel,
    meta: (text) => { metaNode.textContent = text; },
    keys: (pairs) => {
      keysNode.replaceChildren(...pairs.map(([k, d, end, cls]) => el("span", { class: [end ? "end" : "", cls || ""].join(" ") }, el("b", {}, k), d ? " " + d : "")));
    },
    key: onKey,
    list,
    close: () => veil.remove(),
  };
  dialog.keys(keys);
  return dialog;
}

function closeDialog() {
  if (dialog) dialog.close();
  dialog = null;
  $("input").focus();
}

// A searchable list with groups, a selection bar and optional marks.
function makeList({ items, grouped = true, onPick, onMove, cursor = "", chips = false, empty, selected = 0 }) {
  const node = el("div", { class: "list" });
  const state = { query: "", selected, items };
  const visible = () => {
    const q = state.query.trim().toLowerCase();
    if (!q) return state.items;
    const title = state.items.filter((i) => i.title.toLowerCase().includes(q));
    const rest = state.items.filter((i) => !i.title.toLowerCase().includes(q) && `${i.desc || ""} ${i.id || ""}`.toLowerCase().includes(q));
    return [...title, ...rest];
  };
  const marks = () => !!cursor || state.items.some((i) => i.mark);
  const label = (text) => {
    const q = state.query.trim();
    const at = q ? text.toLowerCase().indexOf(q.toLowerCase()) : -1;
    if (at < 0) return text;
    return [text.slice(0, at), el("u", {}, text.slice(at, at + q.length)), text.slice(at + q.length)];
  };
  const draw = () => {
    const list = visible();
    state.selected = Math.min(state.selected, Math.max(0, list.length - 1));
    node.replaceChildren();
    if (!list.length) { node.append(el("div", { class: "nothing" }, empty || t("Nada encontrado", "Nothing found"))); return; }
    let group = null;
    list.forEach((item, index) => {
      if (grouped && !state.query.trim() && item.group && item.group !== group) {
        group = item.group;
        node.append(el("div", { class: "grp" }, group));
      }
      const selected = index === state.selected;
      let mark = null;
      if (item.mark) mark = el("span", { class: "mk", style: `color:${item.markColor || "var(--ok)"}` }, item.mark);
      else if (selected && cursor) mark = el("span", { class: "mk", style: "color:var(--ask)" }, cursor);
      const right = item.right ? el("span", { class: chips ? "kbd" : "r" }, item.right) : null;
      const row = el("div", { class: `item${selected ? " sel" : ""}${mark || (selected && marks()) ? " marked" : ""}${item.faint ? " faint" : ""}`, onclick: () => { state.selected = index; draw(); onMove?.(current()); onPick?.(item); } },
        mark, el("span", { class: "t" }, label(item.title)), item.desc ? el("span", { class: "d" }, item.desc) : null, right);
      if (!mark && marks() && !selected) row.style.paddingLeft = "43px";
      node.append(row);
      if (selected) requestAnimationFrame(() => row.scrollIntoView({ block: "nearest" }));
    });
  };
  const current = () => visible()[state.selected];
  const api_ = {
    node, draw, current, visible,
    set items(list) { state.items = list; draw(); },
    get query() { return state.query; },
    setQuery(q) { state.query = q; state.selected = 0; draw(); onMove?.(current()); },
    move(step) {
      const n = visible().length;
      if (!n) return;
      state.selected = (state.selected + step + n) % n;
      draw();
      onMove?.(current());
    },
    select(predicate) {
      const index = visible().findIndex(predicate);
      if (index >= 0) { state.selected = index; draw(); onMove?.(current()); }
    },
  };
  draw();
  return api_;
}

function searchField(placeholder, list, prompt = "⌕") {
  const input = el("input", { type: "text", placeholder, "aria-label": placeholder, autocomplete: "off", spellcheck: "false" });
  input.addEventListener("input", () => list.setQuery(input.value));
  return { node: el("label", { class: "search" }, el("span", {}, prompt), input), input };
}

// ---- palette ----------------------------------------------------------------

function commands() {
  const main = t("Principais", "Main"), work = t("Trabalho", "Work"), settings = t("Configurações", "Settings");
  return [
    { title: t("Nova conversa", "New conversation"), desc: t("começar do zero", "start fresh"), right: "Ctrl+N", group: main, run: newConversation },
    { title: t("Modelo", "Model"), desc: t("escolher modelo e provedor", "choose model and provider"), right: "Ctrl+O", group: main, run: openModels },
    { title: t("Conversas", "Conversations"), desc: t("abrir, renomear, arquivar", "open, rename, archive"), right: "Ctrl+S", group: main, run: openSessions },
    { title: t("Configurações", "Settings"), desc: t("conexões e preferências", "connections and preferences"), right: "/settings", group: main, run: () => openSettings(0) },
    { title: t("Modo", "Mode"), desc: t("Perguntar, Planejar ou Executar", "Ask, Plan or Execute"), right: "Shift+Tab", group: work, run: cycleMode },
    { title: t("Perguntar", "Ask"), desc: t("lê e explica, sem alterar", "reads and explains, no changes"), right: "/ask", group: work, run: () => setMode("ask") },
    { title: t("Planejar", "Plan"), desc: t("prepara um plano, sem editar", "prepares a plan, no edits"), right: "/plan", group: work, run: () => setMode("plan") },
    { title: t("Executar", "Execute"), desc: t("altera arquivos com aprovação", "changes files with approval"), right: "/execute", group: work, run: () => setMode("execute") },
    { title: t("Tarefa", "Task"), desc: t("mostrar ou recolher o plano", "show or fold the plan"), right: "/task", group: work, run: togglePlan },
    { title: t("Retomar tarefa", "Resume task"), desc: t("abre a última conversa e o plano salvo", "opens the last conversation and its saved plan"), right: "/resume", group: work, run: resumeLast },
    { title: t("Responder pergunta", "Answer question"), desc: t("reabre a pergunta pendente do agente", "reopens the agent's pending question"), right: "Enter", group: work, run: () => { view.laterQuestion = ""; render(); } },
    { title: t("Cancelar execução", "Cancel run"), desc: t("para a tarefa em andamento", "stops the running task"), right: "Esc", group: work, run: () => view.session && api(`/api/sessions/${view.session}/cancel`, {}).catch(() => {}) },
    { title: t("Alterações", "Changes"), desc: t("arquivos alterados por interação; desfazer ou refazer", "files changed per turn; undo or redo"), right: "/changes", group: work, run: openChanges },
    { title: t("Desfazer interação", "Undo turn"), desc: t("reverte as edições da última resposta", "reverts the last reply's edits"), right: "/undo", group: work, run: () => undoLast(false) },
    { title: t("Refazer interação", "Redo turn"), desc: t("reaplica a interação desfeita", "reapplies the undone turn"), right: "/redo", group: work, run: () => undoLast(true) },
    { title: t("Contexto", "Context"), desc: t("quanto da janela do modelo a conversa usa", "how much of the model window the conversation uses"), right: "/context", group: t("Conversa", "Conversation"), run: () => showContext(false) },
    { title: t("Compactar conversa", "Compact conversation"), desc: t("resume saídas antigas para liberar contexto", "folds old output to free context"), right: "/compact", group: t("Conversa", "Conversation"), run: () => showContext(true) },
    { title: t("Exportar conversa", "Export conversation"), desc: t("salva em Markdown", "saves as Markdown"), right: "/export", group: t("Conversa", "Conversation"), run: exportCurrent },
    { title: t("Conexões", "Connections"), desc: t("provedores e chaves", "providers and keys"), right: "/connections", group: settings, run: () => openSettings(0) },
    { title: t("Preferências", "Preferences"), desc: t("idioma, notificações, modo inicial", "language, notifications, initial mode"), right: "/preferences", group: settings, run: () => openSettings(1) },
    { title: t("Aprovação", "Approval"), desc: t("sandbox · aprovar por mim", "sandbox · approve for me"), right: "/approval", group: settings, run: () => openSettings(3) },
    { title: t("Atalhos", "Shortcuts"), desc: t("teclas dos comandos", "command keys"), right: "/keys", group: settings, run: () => openSettings(4) },
  ];
}

// Recent commands lead the palette; the list lives only in this window's browser.
function recent() {
  try { return JSON.parse(localStorage.getItem("opcode-recent") || "[]"); } catch { return []; }
}
function remember(title) {
  try { localStorage.setItem("opcode-recent", JSON.stringify([title, ...recent().filter((r) => r !== title)].slice(0, 3))); } catch {}
}
async function resumeLast() {
  const list = await api("/api/conversations").catch(() => []);
  const last = list.find((s) => !s.archived && s.id !== view.session) || list[0];
  if (!last) return;
  selectSession(last.id);
  await loadConversation();
  if (view.session === last.id) { view.showPlan = view.conversation?.task?.steps?.length > 0; renderWork(); }
}
async function exportCurrent() {
  if (!view.session) { view.error = t("Nada para exportar ainda", "Nothing to export yet"); renderFrame(); return; }
  try { const r = await api(`/api/sessions/${view.session}/export`, {}); view.error = ""; view.info = r.path; flash(`${t("Exportada", "Exported")}: ${r.path}`); }
  catch (error) { view.error = error.message; renderFrame(); }
}
function flash(text) {
  const a = $("activity");
  a.textContent = text; a.className = ""; a.style.color = "var(--ok)";
  setTimeout(() => renderFrame(), 4000);
}

function openPalette(query = "") {
  const all = commands();
  const recents = recent().map((title) => all.find((c) => c.title === title)).filter(Boolean);
  const items = [...recents.map((c) => ({ ...c, group: t("Recentes", "Recent") })), ...all.filter((c) => !recents.includes(c))];
  const run = (item) => { closeDialog(); remember(item.title); item.run(); };
  const list = makeList({ items, cursor: "◆", chips: true, onPick: run });
  const search = searchField(t("Buscar comando", "Search commands"), list, "/");
  search.input.value = query;
  list.setQuery(query);
  const d = openDialog({
    title: t("Comandos", "Commands"), meta: String(list.visible().length), size: "", list,
    body: el("div", {}, search.node, list.node),
    keys: [["↑↓", t("escolher", "choose")], ["Enter", t("abrir", "open")], ["Esc", t("fechar", "close"), true]],
    onKey: (event) => {
      if (event.key === "Enter") { const item = list.current(); if (item) run(item); return true; }
      return false;
    },
  });
  search.input.addEventListener("input", () => d.meta(String(list.visible().length)));
  d.panel.style.width = "min(700px, 100%)";
}

function setMode(mode) { view.mode = mode; renderFrame(); }
function togglePlan() {
  const steps = view.conversation?.task?.steps || [];
  if (!steps.length) { view.error = t("Sem plano ainda · peça um em Planejar", "No plan yet · ask for one in Plan"); renderFrame(); return; }
  view.showPlan = !view.showPlan;
  renderWork();
}
function newConversation() {
  selectSession("");
}

const screenContext = { api, view, el, t };

// ---- shortcuts ----------------------------------------------------------------

// handleShortcut runs before the conversation's own keys; true means taken.
function handleShortcut(event) {
  if (buttonArrows(event)) return true;
  if (dialog) {
    if (event.key === "Enter" && document.activeElement?.tagName === "BUTTON") return false; // the button presses itself
    // A taken Enter must not also land in the composer the dialog hands focus back to.
    if (dialog.key && dialog.key(event)) { if (event.key === "Enter") event.preventDefault(); return true; }
    if (dialog.list && (event.key === "ArrowDown" || event.key === "ArrowUp")) { event.preventDefault(); dialog.list.move(event.key === "ArrowDown" ? 1 : -1); return true; }
    if (event.key === "Escape") { event.preventDefault(); closeDialog(); return true; }
    return true; // a dialog keeps the keyboard
  }
  if (questionKey(event)) return true;
  // From an empty composer, ←→ reach the buttons of the card above it.
  if ((event.key === "ArrowLeft" || event.key === "ArrowRight") && document.activeElement === $("input") && !$("input").value) {
    const buttons = [...$("work").querySelectorAll("button")];
    if (buttons.length) { event.preventDefault(); (event.key === "ArrowLeft" ? buttons[buttons.length - 1] : buttons[0]).focus(); return true; }
  }
  const k = event.key.toLowerCase();
  if (event.ctrlKey && !event.shiftKey && !event.altKey) {
    const run = { k: () => openPalette(), o: () => openModels(), s: () => openSessions(), n: newConversation, ",": () => openSettings(1) }[k];
    if (run) { event.preventDefault(); run(); return true; }
  }
  return false;
}

// buttonArrows moves focus between buttons that sit side by side; Enter
// then presses the focused one.
function buttonArrows(event) {
  const active = document.activeElement;
  if (active?.tagName !== "BUTTON" || !["ArrowLeft", "ArrowRight"].includes(event.key)) return false;
  const row = [...active.parentElement.querySelectorAll(":scope > button:not([disabled])")];
  if (row.length < 2 && !(row.length === 1 && event.key === "ArrowLeft" && active.closest(".pane"))) return false;
  event.preventDefault();
  const at = row.indexOf(active) + (event.key === "ArrowLeft" ? -1 : 1);
  // Past the first action of a side pane, ← returns to the list beside it.
  if (at < 0 && active.closest(".pane")) { active.blur(); return true; }
  row[(at + row.length) % row.length].focus();
  return true;
}
