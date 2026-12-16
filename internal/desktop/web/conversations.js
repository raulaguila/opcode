"use strict";

const { openSessions, day } = (({ api, view, el, t }) => {
  // ---- conversations ----------------------------------------------------------

  function day(updated) {
    const now = new Date(); const today = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime() / 1000;
    if (!updated) return t("Sem data", "Undated");
    if (updated >= today) return t("Hoje", "Today");
    if (updated >= today - 86400) return t("Ontem", "Yesterday");
    if (updated >= today - 7 * 86400) return t("Esta semana", "This week");
    return t("Antes", "Earlier");
  }
  function ago(updated) {
    const s = Date.now() / 1000 - updated;
    if (!updated) return "";
    if (s < 60) return t("agora", "now");
    if (s < 3600) return Math.floor(s / 60) + " min";
    if (s < 86400) return Math.floor(s / 3600) + " h";
    return new Date(updated * 1000).toLocaleDateString(view.lang === "pt" ? "pt-BR" : "en", { day: "2-digit", month: "2-digit" });
  }

  async function openSessions() {
    let all = [], archived = false, renaming = false, info = "";
    const previews = new Map();
    const pane = el("div", { class: "pane" });
    const list = makeList({ items: [], onPick: (item) => open(item.session), onMove: () => drawPane() });
    const search = searchField(t("Buscar conversa", "Search conversations"), list);
    const d = openDialog({
      title: t("Conversas", "Conversations"), size: "wide", list,
      body: el("div", { class: "split sessions" }, el("div", { class: "col" }, search.node, list.node), pane),
      keys: [["Enter", t("abrir", "open")], ["Ctrl+R", t("renomear", "rename")], ["Ctrl+E", t("exportar", "export")], ["Ctrl+A", t("arquivar", "archive")], ["Ctrl+H", t("arquivadas", "archived")], ["Esc", t("fechar", "close"), true]],
      onKey: (event) => {
        const item = list.current();
        if (renaming) return false;
        // → steps from the list into the conversation's actions; ← steps back.
        if (event.key === "ArrowRight" && document.activeElement?.tagName !== "INPUT") { event.preventDefault(); pane.querySelector("button")?.focus(); return true; }
        if (event.key === "Enter" && item) { open(item.session); return true; }
        if (!event.ctrlKey) return false;
        const k = event.key.toLowerCase();
        if (k === "r" && item) { event.preventDefault(); renaming = true; drawPane(); return true; }
        if (k === "e" && item) { event.preventDefault(); exportIt(item.session); return true; }
        if (k === "a" && item) { event.preventDefault(); archiveIt(item.session); return true; }
        if (k === "h") { event.preventDefault(); archived = !archived; fill(); return true; }
        return false;
      },
    });
    const fill = () => {
      const shown = all.filter((s) => s.archived === archived);
      list.items = shown.map((s) => ({ id: s.id, title: s.title, right: ago(s.updated_at), group: day(s.updated_at), session: s,
        mark: s.archived ? "○" : s.busy ? "●" : s.failed ? "■" : s.planning ? "◐" : "✓",
        markColor: s.archived ? "var(--faint)" : s.busy ? "var(--execute)" : s.failed ? "var(--danger)" : s.planning ? "var(--plan)" : "var(--ok)" }));
      list.select((item) => item.id === view.session);
      const hidden = all.filter((s) => s.archived).length;
      d.meta(archived ? `${shown.length} ${t("arquivadas", "archived")}` : hidden ? `${shown.length} · ${hidden} ${t("arquivadas", "archived")}` : String(shown.length));
      drawPane();
    };
    const drawPane = async () => {
      const item = list.current();
      pane.replaceChildren();
      if (!item) return;
      const s = item.session;
      const title = renaming ? el("input", { class: "rename", value: s.title, "aria-label": t("Novo título", "New title") }) : el("h3", {}, s.title);
      if (renaming) {
        title.addEventListener("keydown", (event) => {
          if (event.key === "Enter") { event.preventDefault(); renameIt(s, title.value); }
          if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); renaming = false; drawPane(); }
        });
        requestAnimationFrame(() => { title.focus(); title.select(); });
      }
      if (!previews.has(s.id)) previews.set(s.id, api(`/api/sessions/${s.id}/preview`).catch(() => ({})));
      const preview = await previews.get(s.id);
      if (list.current()?.id !== s.id) return;
      // "Executar · nemotron · 14 mensagens · plano 2/5"
      const facts = [];
      if (preview.mode) facts.push(modeLabel(preview.mode));
      if (preview.model) facts.push(preview.model);
      facts.push(`${s.message_count} ${t("mensagens", "messages")}`);
      if (preview.plan_total) facts.push(`${t("plano", "plan")} ${preview.plan_done}/${preview.plan_total}`);
      if (s.cost > 0) facts.push(`$${s.cost.toFixed(2)}`);
      if (s.archived) facts.push(t("arquivada", "archived"));
      pane.append(el("div", {}, title, el("div", { class: "desc" }, facts.join(" · "))));
      if (preview.prompt) pane.append(el("div", { class: "quote" }, preview.prompt.slice(0, 400)));
      if (preview.steps?.length) pane.append(el("div", { class: "steps" }, stepRows(preview.steps).slice(-4)));
      if (preview.reply) pane.append(el("div", { class: "quote reply-q" }, preview.reply.replace(/[*#`]/g, "").slice(0, 500)));
      if (info) pane.append(el("div", { class: "desc ok-t" }, info));
      const buttons = renaming
        ? [el("button", { type: "button", class: "act primary", onclick: () => renameIt(s, pane.querySelector(".rename").value) }, t("Salvar", "Save")),
           el("button", { type: "button", class: "act", onclick: () => { renaming = false; drawPane(); } }, t("Cancelar", "Cancel"))]
        : [el("button", { type: "button", class: "act primary", onclick: () => open(s) }, t("Abrir", "Open")),
           el("button", { type: "button", class: "act", onclick: () => { renaming = true; drawPane(); } }, t("Renomear", "Rename")),
           el("button", { type: "button", class: "act", onclick: () => exportIt(s) }, t("Exportar", "Export")),
           el("button", { type: "button", class: "act quiet", onclick: () => archiveIt(s) }, s.archived ? t("Restaurar", "Restore") : t("Arquivar", "Archive"))];
      pane.append(el("div", { class: "row", style: "margin-top:auto" }, buttons));
    };
    const reload = async () => { all = await api("/api/conversations"); fill(); };
    const open = async (s) => {
      closeDialog();
      selectSession(s.id);
      await loadConversation();
    };
    const renameIt = async (s, value) => {
      try { await api(`/api/sessions/${s.id}/rename`, { title: value }); renaming = false; info = t("Conversa renomeada", "Conversation renamed"); await reload(); if (s.id === view.session) loadConversation(); }
      catch (error) { info = ""; pane.append(el("div", { class: "desc bad-t" }, error.message)); }
    };
    const exportIt = async (s) => {
      try { const r = await api(`/api/sessions/${s.id}/export`, {}); info = `${t("Exportada", "Exported")}: ${r.path}`; drawPane(); }
      catch (error) { pane.append(el("div", { class: "desc bad-t" }, error.message)); }
    };
    const archiveIt = async (s) => {
      try { await api(`/api/sessions/${s.id}/archive`, { archived: !s.archived }); info = s.archived ? t("Conversa restaurada", "Conversation restored") : t("Conversa arquivada", "Conversation archived"); await reload(); }
      catch (error) { pane.append(el("div", { class: "desc bad-t" }, error.message)); }
    };
    await reload();
  }
  return { openSessions, day };
})(screenContext);
