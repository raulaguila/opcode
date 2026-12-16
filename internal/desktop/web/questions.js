"use strict";

const { questionCard, questionKey, planCard } = (({ api, view, el, t }) => {
  // ---- the agent's question -----------------------------------------------------

  const asking = { id: "", index: 0, cursor: 0, checked: new Set(), text: "", answers: [] };

  function questionItems(q) {
    return q.questions?.length ? q.questions : [{ id: "", question: q.question, explanation: q.explanation, type: q.choices?.length ? "single_choice" : "text", choices: q.choices || [], notes: q.notes || [] }];
  }

  function questionCard(q) {
    if (asking.id !== q.id) Object.assign(asking, { id: q.id, index: 0, cursor: 0, checked: new Set(), text: "", answers: [] });
    const items = questionItems(q);
    const item = items[asking.index];
    const multi = item.type === "multi_choice";
    const choices = item.choices || [];
    if (!choices.length) asking.cursor = 0;
    const rows = [];
    // highlight moves the selection bar without redrawing, so typing keeps its focus.
    const highlight = (index) => { asking.cursor = index; rows.forEach((row, i) => row.classList.toggle("sel", i === index)); };
    choices.forEach((choice, i) => rows.push(el("div", { class: `opt${asking.cursor === i ? " sel" : ""}`, onclick: () => { asking.cursor = i; pick(i, multi); renderWork(); } },
      el("span", { class: "num" }, String(i + 1)),
      el("span", { style: `color:${asking.checked.has(i) ? "var(--ok)" : "var(--muted)"}` }, multi ? (asking.checked.has(i) ? "☑" : "☐") : (asking.checked.has(i) ? "●" : "○")),
      el("span", { style: asking.cursor === i ? "color:var(--strong)" : "" }, choice),
      item.notes?.[i] ? el("span", { class: "d" }, item.notes[i]) : null)));
    // Your own answer is the last option: same row, same number, written in place.
    const free = el("input", { type: "text", placeholder: t("Outra resposta…", "Other answer…"), value: asking.text, "aria-label": t("Outra resposta", "Other answer"), id: "free-answer" });
    free.addEventListener("input", () => { asking.text = free.value; highlight(choices.length); });
    free.addEventListener("focus", () => highlight(choices.length));
    free.addEventListener("keydown", (event) => {
      if (event.key === "Enter") { event.preventDefault(); event.stopPropagation(); submitAnswer(q); }
      if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); answerLater(q); return; }
      if (event.key === "ArrowUp" && choices.length) { event.preventDefault(); event.stopPropagation(); free.blur(); highlight(choices.length - 1); }
    });
    rows.push(el("div", { class: `opt free${asking.cursor === choices.length ? " sel" : ""}`, onclick: () => free.focus() },
      el("span", { class: "num" }, String(choices.length + 1)), el("span", { style: "color:var(--muted)" }, "✎"), free));
    const count = choices.length + 1;
    const keys = !choices.length
      ? [[t("Escreva", "Type"), t("sua resposta", "your answer")], ["Enter", t("responder", "answer")]]
      : multi
        ? [[`1–${count}`, t("marcar", "check")], [t("Espaço", "Space"), t("alternar", "toggle")], ["Enter", `${t("responder", "answer")} (${asking.checked.size})`]]
        : [[`1–${count}`, t("escolher", "choose")], ["Enter", t("responder", "answer")]];
    if (items.length > 1 && asking.index + 1 < items.length) keys.push(["→", t("próxima pergunta", "next question")]);
    // A question with no choices is answered by writing: the answer row takes the keyboard.
    if (!choices.length) requestAnimationFrame(() => { if (!dialog && !$("input").value) free.focus(); });
    return el("div", { class: "card-wrap" }, el("div", { class: "card ask" },
      el("span", { class: "edge left" }, t("Pergunta do agente", "Agent question")),
      items.length > 1 ? el("span", { class: "edge right" }, `${asking.index + 1} ${t("de", "of")} ${items.length}`) : null,
      el("div", { class: "qtext" }, item.question),
      item.explanation ? el("div", { class: "qexp" }, item.explanation) : null,
      el("div", { style: "display:flex;flex-direction:column;gap:2px" }, rows),
      el("div", { class: "inkeys" }, keys.map(([k, d]) => el("span", {}, el("b", {}, k), " " + d)), el("span", { class: "end" }, el("b", {}, "Esc"), " " + t("responder depois", "answer later")))));
  }

  // answerLater puts the card away; the agent keeps waiting, and the footer
  // or an Enter in the empty composer brings the card back.
  function answerLater(q) {
    view.laterQuestion = q.id;
    renderFrame();
    renderWork();
    $("input").focus();
  }

  function pick(i, multi) {
    if (multi) { if (asking.checked.has(i)) asking.checked.delete(i); else asking.checked.add(i); }
    else asking.checked = new Set([i]);
  }

  async function submitAnswer(q) {
    const items = questionItems(q);
    const item = items[asking.index];
    const choices = item.choices || [];
    const answer = { question_id: item.id };
    if (asking.cursor === choices.length || !choices.length) answer.text = asking.text.trim();
    else {
      if (item.type !== "multi_choice") asking.checked = new Set([asking.cursor]);
      answer.choices = choices.filter((_, i) => asking.checked.has(i));
    }
    if (!answer.text && !answer.choices?.length) { view.error = t("Escolha uma opção ou escreva uma resposta", "Choose an option or write an answer"); renderFrame(); return; }
    view.error = "";
    if (!q.questions?.length) {
      await api(`/api/sessions/${view.session}/answer`, { question_id: q.id, text: answer.text || answer.choices[0] }).catch((e) => { view.error = e.message; });
      asking.id = "";
      return loadConversation();
    }
    asking.answers.push(answer);
    if (asking.index + 1 < items.length) {
      Object.assign(asking, { index: asking.index + 1, cursor: 0, checked: new Set(), text: "" });
      renderWork();
      return;
    }
    await api(`/api/sessions/${view.session}/answer`, { question_id: q.id, answers: asking.answers }).catch((e) => { view.error = e.message; });
    asking.id = "";
    loadConversation();
  }

  // Keys for the question card, when the composer is empty or not focused.
  function questionKey(event) {
    const q = view.conversation?.question;
    if (!q) return false;
    if (view.laterQuestion === q.id) {
      if (event.key === "Enter" && document.activeElement === $("input") && !$("input").value) { event.preventDefault(); view.laterQuestion = ""; render(); return true; }
      return false;
    }
    if (event.key === "Escape") { event.preventDefault(); answerLater(q); return true; }
    const active = document.activeElement;
    if (active?.id === "free-answer" || (active?.tagName === "INPUT" && active !== $("input")) || ($("input") === active && $("input").value)) return false;
    if (event.ctrlKey || event.altKey || event.metaKey) return false;
    const items = questionItems(q);
    const item = items[asking.index];
    const choices = item.choices || [];
    const multi = item.type === "multi_choice";
    const freeRow = () => document.getElementById("free-answer");
    const n = Number(event.key);
    if (n >= 1 && n <= choices.length) { event.preventDefault(); asking.cursor = n - 1; pick(n - 1, multi); renderWork(); return true; }
    if (n === choices.length + 1) { event.preventDefault(); freeRow()?.focus(); return true; }
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      asking.cursor = Math.max(0, Math.min(choices.length, asking.cursor + (event.key === "ArrowDown" ? 1 : -1)));
      renderWork();
      if (asking.cursor === choices.length) freeRow()?.focus();
      return true;
    }
    if (event.key === " " && asking.cursor < choices.length) { event.preventDefault(); pick(asking.cursor, multi); renderWork(); return true; }
    if (event.key === "Enter") { event.preventDefault(); submitAnswer(q); return true; }
    if (event.key === "ArrowRight" && asking.index + 1 < items.length) { event.preventDefault(); submitAnswer(q); return true; }
    // Any other letter starts your own answer, in its row rather than the composer.
    if (event.key.length === 1) { freeRow()?.focus(); return false; }
    return false;
  }

  // ---- plan card --------------------------------------------------------------

  function planCard(task) {
    const steps = task.steps || [];
    const done = steps.filter((s) => s.status === "completed").length;
    return el("div", { class: "card-wrap" }, el("div", { class: "card plan" },
      el("span", { class: "edge left" }, `${t("Plano", "Plan")} · ${done} ${t("de", "of")} ${steps.length} ${t("concluídas", "completed")}`),
      el("span", { class: "edge right" }, `${modeLabel(task.mode || view.mode)} · ${t("tarefa salva", "task saved")}`),
      el("div", { class: "bar", role: "img", "aria-label": `${Math.round((done / Math.max(1, steps.length)) * 100)}%` }, el("div", { style: `width:${(done / Math.max(1, steps.length)) * 100}%` })),
      steps.map((s, i) => {
        const state = s.status === "completed" ? "done" : s.status === "in_progress" ? "now" : "";
        const icon = state === "done" ? el("span", { class: "ok" }, "✓") : state === "now" ? el("span", { style: "color:var(--plan)" }, "●") : el("span", { style: "color:var(--faint)" }, "○");
        return el("div", { class: `step ${state}` }, icon, el("span", {}, `${i + 1}. ${s.title}`), el("span", { class: "desc" }, state === "now" ? t("agora", "now") : ""));
      }),
      el("div", { class: "inkeys", style: "margin:10px 14px 0" },
        task.objective ? el("span", {}, `${t("Resultado esperado", "Expected result")}: ${task.objective}`) : null,
        el("span", { class: "end" }, el("b", {}, "Alt+↑↓"), " " + t("rolar", "scroll") + "  ", el("b", {}, "/task"), " " + t("recolher", "fold")))));
  }
  return { questionCard, questionKey, planCard };
})(screenContext);
