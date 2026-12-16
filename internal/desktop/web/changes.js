"use strict";

const { openChanges, undoLast, showContext } = (({ api, view, el, t }) => {
  // ---- changes: undo and redo a turn's file edits ---------------------------------

  // openChanges lists the turns that changed files; with a project-relative path,
  // it opens on the newest turn that changed it.
  async function openChanges(file = "") {
    if (!view.session) { flash(t("Nenhuma alteração nesta conversa", "No changes in this conversation")); return; }
    let all;
    try { all = await api(`/api/sessions/${view.session}/changes`); } catch (error) { view.error = error.message; renderFrame(); return; }
    if (!all.length) { flash(t("Nenhuma alteração de arquivo nesta conversa", "No file changes in this conversation")); return; }
    const selected = file ? all.findIndex((c) => c.files.includes(file)) : 0;
    if (selected < 0) { flash(t("Nenhuma alteração para este arquivo", "No changes for this file")); return; }
    const pane = el("div", { class: "pane" });
    const list = makeList({ items: all.map((c) => ({ id: c.id, title: new Date(c.at * 1000).toLocaleString([], { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" }), desc: c.files.join(", "), right: c.undone ? t("desfeita", "undone") : t("aplicada", "applied"), faint: c.undone, change: c })), grouped: false, cursor: "◆", selected, onPick: (item) => apply(item.change), onMove: () => drawPane() });
    openDialog({
      title: t("Alterações", "Changes"), meta: String(all.length), size: "wide", list,
      body: el("div", { class: "split sessions" }, el("div", { class: "col" }, list.node), pane),
      keys: [["↑↓", t("escolher", "choose")], ["Enter", t("desfazer ou refazer", "undo or redo")], ["Esc", t("fechar", "close"), true]],
      onKey: (event) => {
        if (event.key === "Enter" && list.current()) { apply(list.current().change); return true; }
        return false;
      },
    });
    const drawPane = () => {
      const c = list.current()?.change;
      pane.replaceChildren();
      if (!c) return;
      pane.append(el("div", { class: "desc" }, c.undone ? t("Enter refaz:", "Enter redoes:") : t("Enter desfaz:", "Enter undoes:")), el("div", { class: "desc" }, c.files.join(", ")),
        el("div", { class: "diff" }, diffRows(c.diff, 400).rows),
        el("div", { class: "row", style: "margin-top:auto" }, el("button", { type: "button", class: "act primary", onclick: () => apply(c) }, c.undone ? t("Refazer", "Redo") : t("Desfazer", "Undo"))));
    };
    const apply = (c) => { closeDialog(); review(c.id, c.undone, c.version); };
    drawPane();
  }

  async function undoLast(redo) {
    if (!view.session) { flash(t("Nada para desfazer nesta conversa", "Nothing to undo in this conversation")); return; }
    try {
      const all = await api(`/api/sessions/${view.session}/changes`);
      // Undo takes the newest applied turn; redo the undone one next in line.
      const c = redo ? all.filter((c) => c.undone).pop() : all.find((c) => !c.undone);
      if (!c) { flash(redo ? t("Nada para refazer", "Nothing to redo") : t("Nada para desfazer nesta conversa", "Nothing to undo in this conversation")); return; }
      review(c.id, redo, c.version);
    } catch (error) { view.error = error.message; renderFrame(); }
  }

  // showContext tells how much of the window the next request takes; compact
  // first folds old tool output and turns, without asking the model.
  async function showContext(compact) {
    if (!view.session) { flash(t("Sem conversa para medir", "No conversation to measure")); return; }
    try {
      const s = await api(`/api/sessions/${view.session}/context`, compact ? {} : undefined);
      const used = s.estimated_input_tokens + s.reserved_output_tokens + s.safety_tokens;
      let line = t(`Contexto: ${used} de ${s.context_window} tokens`, `Context: ${used} of ${s.context_window} tokens`);
      if (s.context_window > 0) line += ` (${Math.floor(used * 100 / s.context_window)}%)`;
      if (compact) line += t(` · ${s.compacted_messages} mensagens compactadas`, ` · ${s.compacted_messages} messages compacted`);
      if (!s.fits) line += t(" · não cabe: compacte ou troque de modelo", " · does not fit: compact or change model");
      flash(line);
    } catch (error) { view.error = error.message; renderFrame(); }
  }

  // review waits while each file's approval card is answered in the conversation.
  async function review(turn, redo, version) {
    flash(t("Aprove cada arquivo para concluir", "Approve each file to finish"));
    try {
      await api(`/api/sessions/${view.session}/changes/${turn}`, { redo, version });
      await loadConversation(); // a reload after the last approval would hide the note
      flash(redo ? t("Interação refeita · rode as verificações de novo", "Turn redone · rerun your checks") : t("Interação desfeita · comandos executados não são desfeitos", "Turn undone · commands that ran are not undone"));
    } catch (error) { view.error = error.message; renderFrame(); }
  }
  return { openChanges, undoLast, showContext };
})(screenContext);
