// The conversation screen. State comes from the local backend; every call
// carries the per-run key, traded once for the ticket in the URL fragment.
"use strict";

const keyReady = (async () => {
  const match = location.hash.match(/t=([0-9a-f]+)/);
  if (match) {
    history.replaceState(null, "", location.pathname); // the ticket leaves the address bar
    const response = await fetch("/api/key", { method: "POST", headers: { "X-Opcode-Ticket": match[1] } });
    if (response.ok) {
      const { key } = await response.json();
      try { sessionStorage.setItem("opcode-key", key); } catch {}
      return key;
    }
  }
  try { return sessionStorage.getItem("opcode-key") || ""; } catch { return ""; }
})();

const $ = (id) => document.getElementById(id);

// Theme: dark is the proposal's; light and system are this window's choice,
// kept only in its browser.
function themeChoice() { try { return localStorage.getItem("opcode-theme") || "dark"; } catch { return "dark"; } }
function applyTheme(choice = themeChoice()) {
  const light = choice === "light" || (choice === "system" && matchMedia("(prefers-color-scheme: light)").matches);
  document.documentElement.dataset.theme = light ? "light" : "dark";
}
applyTheme();
matchMedia("(prefers-color-scheme: light)").addEventListener("change", () => applyTheme());
const modes = ["ask", "plan", "execute"];
const view = { state: null, session: "", conversation: null, mode: "execute", policy: "sandboxed", started: 0, error: "", lang: "pt" };
const t = (pt, en) => (view.lang === "pt" ? pt : en);

async function api(path, body) {
  const options = { headers: { "X-Opcode-Key": await keyReady } };
  if (body !== undefined) {
    options.method = "POST";
    options.headers["Content-Type"] = "application/json";
    options.body = JSON.stringify(body);
  }
  const response = await fetch(path, options);
  const data = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(data.error || response.statusText);
  return data;
}

function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag);
  for (const [name, value] of Object.entries(attrs)) {
    if (name === "class") node.className = value;
    else if (name === "html") node.innerHTML = value; // backend-rendered Markdown, raw HTML disabled
    else if (name.startsWith("on")) node.addEventListener(name.slice(2), value);
    else if (value != null && value !== false) node.setAttribute(name, value);
  }
  for (const child of children.flat()) if (child != null) node.append(child);
  return node;
}

const modeLabel = (mode) => ({ ask: t("Perguntar", "Ask"), plan: t("Planejar", "Plan"), execute: t("Executar", "Execute") })[mode];

// verbs says what a tool did, or is doing: "leu", "editando".
const verbs = {
  view: ["leu", "lendo", "read", "reading"], edit: ["editou", "editando", "edited", "editing"],
  write: ["escreveu", "escrevendo", "wrote", "writing"], patch: ["aplicou", "aplicando", "patched", "patching"],
  grep: ["buscou", "buscando", "searched", "searching"], glob: ["buscou", "buscando", "searched", "searching"],
  ls: ["listou", "listando", "listed", "listing"], fetch: ["baixou", "baixando", "fetched", "fetching"],
};
function stepVerb(name, running) {
  const forms = verbs[name];
  if (!forms) return name;
  return t(forms[running ? 1 : 0], forms[running ? 3 : 2]);
}

// Steps fold into one line per run of the same tool and outcome:
// "✓ leu store.go · main.go", "✗ editou store.go ×3 3 falhas"; a command
// is its own line, named by the command itself.
function stepRows(steps) {
  const runs = [];
  for (const step of steps) {
    const last = runs[runs.length - 1];
    if (last && !view.state?.show_process && last.name === step.name && last.state === step.state) { last.targets.push(step.target); last.added += step.added || 0; last.removed += step.removed || 0; }
    else runs.push({ name: step.name, state: step.state, targets: [step.target], added: step.added || 0, removed: step.removed || 0 });
  }
  return runs.map((run) => {
    const names = [...new Set(run.targets.filter(Boolean))];
    const icon = { ok: el("span", { class: "ok" }, "✓"), failed: el("span", { class: "bad" }, "✗"), running: el("span", { class: "run" }, "●") }[run.state];
    const waiting = run.state === "running" && view.conversation?.permissions?.length;
    if (run.name === "bash" || run.name === "process_start") {
      const status = waiting ? t("aguardando sua aprovação", "waiting for your approval")
        : { ok: t("concluído", "done"), failed: t("falhou", "failed"), running: t("executando", "running") }[run.state];
      return el("div", { class: "srow" }, icon, el("span", { class: "cmd" }, names.join(" · ")), el("span", { class: "m" }, status));
    }
    let targets = names.join(" · ");
    if (names.length === 1 && run.targets.length > 1) targets += " ×" + run.targets.length;
    const row = el("div", { class: "srow" }, icon, el("span", {}, stepVerb(run.name, run.state === "running")), el("span", { class: "m" }, targets));
    if (run.added || run.removed) row.append(el("span", { class: "plus" }, "+" + run.added), el("span", { class: "minus" }, "−" + run.removed));
    if (run.state === "failed") row.append(el("span", { class: "bad" }, `${run.targets.length} ${run.targets.length === 1 ? t("falha", "failure") : t("falhas", "failures")}`));
    if (waiting) row.append(el("span", { class: "m" }, t("aguardando sua aprovação", "waiting for your approval")));
    return row;
  });
}

function failureTitle(reason) {
  const lower = reason.toLowerCase();
  if (/connection refused|deadline exceeded|no such host/.test(lower)) return t("Provedor indisponível", "Provider unavailable");
  if (/401|unauthorized|api key/.test(lower)) return t("Autenticação necessária", "Authentication required");
  if (/out of memory/.test(lower)) return t("Memória insuficiente no servidor do modelo", "The model server ran out of memory");
  if (/repeated tool calls|failed 3 times/.test(lower)) return t("o modelo repetiu a mesma ação sem progresso", "the model repeated the same action without progress");
  if (/step limit|max steps/.test(lower)) return t("limite de etapas atingido", "step limit reached");
  return t("a execução parou com um erro", "the run stopped with an error");
}

// cause explains a known failure in a sentence; the raw error waits for Details.
function cause(reason) {
  const lower = reason.toLowerCase();
  if (/connection refused|deadline exceeded|no such host/.test(lower)) return t("O servidor do modelo não respondeu.", "The model server did not answer.");
  if (/401|unauthorized|api key/.test(lower)) return t("A chave da API foi recusada ou está ausente.", "The API key was refused or is missing.");
  if (/out of memory/.test(lower)) return t("O modelo não coube na memória disponível.", "The model did not fit in the available memory.");
  if (/repeated tool calls|failed 3 times/.test(lower)) return t("A mesma ação falhou várias vezes do mesmo jeito.", "The same action failed the same way several times.");
  if (/step limit|max steps/.test(lower)) return t("A tarefa usou todas as etapas permitidas.", "The task used every step it was allowed.");
  return "";
}

function failureCard(reason) {
  const detail = el("p", { class: "detail", hidden: "" }, reason);
  return el("div", { class: "failure" },
    el("b", {}, "■ " + t("Parado: ", "Stopped: ") + failureTitle(reason)),
    el("p", {}, `${cause(reason)} ${t("Rascunho e progresso foram preservados.", "Draft and progress were kept.")}`.trim()),
    detail,
    el("div", { class: "row" },
      el("button", { type: "button", class: "btn primary", onclick: retry }, t("/retry Retomar", "/retry Resume")),
      el("button", { type: "button", class: "btn", onclick: () => { detail.hidden = !detail.hidden; } }, t("/error Detalhes", "/error Details")),
      el("button", { type: "button", class: "btn", onclick: () => openModels() }, t("/models Trocar modelo", "/models Change model")),
    ));
}

function atBottom() {
  const box = $("transcript");
  return box.scrollHeight - box.scrollTop - box.clientHeight < 40;
}

// Render at most three pages. A null start follows the latest window.
const transcriptLimit = 300;

function windowStart() {
  const tail = Math.max(0, (view.conversation?.messages.length || 0) - transcriptLimit);
  return Math.min(view.history?.start ?? tail, tail);
}

function preservePosition(change, backwards) {
  const box = $("transcript");
  const bounds = box.getBoundingClientRect();
  const nodes = [...box.children];
  if (!backwards) nodes.reverse();
  const anchor = nodes.find((node) => {
    if (node.classList.contains("older")) return false;
    const rect = node.getBoundingClientRect();
    return rect.bottom > bounds.top && rect.top < bounds.bottom;
  });
  const y = anchor?.getBoundingClientRect().top;
  change();
  if (anchor?.isConnected) box.scrollTop += anchor.getBoundingClientRect().top - y;
  else box.scrollTop = backwards ? 0 : box.scrollHeight;
}

function moveWindow(direction) {
  const start = windowStart();
  if (!start && direction < 0) return loadOlder();
  preservePosition(() => {
    const next = Math.max(0, start + direction * 100);
    view.history.start = next + transcriptLimit >= view.conversation.messages.length ? null : next;
    renderTranscript();
  }, direction < 0);
}

// Reuse stable blocks on both sides of an edit, including page prepends.
function reconcileTranscript(box, blocks) {
  const kept = box.keys || [];
  let same = 0;
  while (same < blocks.length && same < kept.length && kept[same] === blocks[same].key) same++;
  if (same === kept.length && same === blocks.length) return;
  const old = new Map();
  for (let i = same; i < kept.length; i++) old.set(kept[i], box.children[i]);
  const wanted = new Set();
  for (let i = same; i < blocks.length; i++) wanted.add(blocks[i].key);
  for (const [key, node] of old) if (!wanted.has(key)) node.remove();
  let anchor = null;
  for (let i = blocks.length - 1; i >= same; i--) {
    const block = blocks[i];
    const node = old.get(block.key) || block.make();
    if (node.parentNode !== box || node.nextSibling !== anchor) box.insertBefore(node, anchor);
    anchor = node;
  }
  box.keys = blocks.map((block) => block.key);
}

function renderTranscript(follow = atBottom()) {
  const box = $("transcript");
  const blocks = [];
  const conversation = view.conversation;
  const start = windowStart();
  const all = conversation?.messages || [];
  const messages = all.length <= transcriptLimit ? all : all.slice(start, start + transcriptLimit);
  const newer = start + messages.length < all.length;
  if (start || conversation?.before) {
    blocks.push({ key: 'older:' + view.lang, make: () => el("button", {
      type: "button", class: "btn older", onclick: () => moveWindow(-1),
    }, t("Carregar mensagens anteriores", "Load earlier messages")) });
  }
  if (!conversation || conversation.messages.length === 0) {
    const bare = view.state && !view.state.model;
    blocks.push({ key: `empty:${bare}:${view.lang}`, make: () => el("div", { class: "empty" },
      el("b", {}, bare ? t("Configure uma conexão para começar", "Set up a connection to begin") : t("O que vamos fazer neste projeto?", "What shall we do in this project?")),
      el("span", {}, bare ? t("Ctrl+K › Configurações › Conexões · depois escolha o modelo com Ctrl+O", "Ctrl+K › Settings › Connections · then pick the model with Ctrl+O") : t("Shift+Tab alterna Perguntar, Planejar e Executar", "Shift+Tab cycles Ask, Plan and Execute"))) });
  } else {
    let steps = [], firstStep = "";
    let afterSteps = -1;
    const flush = () => {
      if (steps.length) {
        const run = steps;
        blocks.push({ key: `steps:${firstStep}:${view.lang}:${!!view.conversation?.permissions?.length}:${JSON.stringify(run)}`, make: () => el("div", { class: "steps" }, stepRows(run)) });
        afterSteps = blocks.length;
        steps = [];
      }
    };
    // One reply per turn: a revised answer replaces the draft before it.
    const latest = new Map();
    let turn = 0;
    for (const m of messages) {
      if (m.role === "user") turn++;
      if (m.role === "assistant" && m.html) latest.set(turn, m.id);
    }
    // Only the last visible turn can continue past the window.
    for (let i = start + messages.length; i < all.length && latest.has(turn); i++) {
      if (all[i].role === "user") break;
      if (all[i].role === "assistant" && all[i].html) {
        latest.delete(turn);
        break;
      }
    }
    turn = 0;
    // A long turn may cross pages. Accumulate successful reads in order,
    // including those revealed by "Load earlier messages".
    const reads = new Set();
    for (const m of messages) {
      if (m.role === "user") {
        turn++;
        reads.clear();
        flush();
        blocks.push({ key: `you:${m.id}:${m.text}`, make: () => el("div", { class: "you" }, m.text) });
        continue;
      }
      if (m.html && latest.get(turn) === m.id) {
        flush();
        const first = [];
        for (const path of reads) { first.push(path); if (first.length === 3) break; }
        const sources = first.length ? t("lido: ", "read: ") + first.join(", ") + (reads.size > 3 ? " +" + (reads.size - 3) : "") : m.cites;
        const meta = m.finished && m.model ? [m.model.replace(/^[^.]*\./, ""), `${m.seconds || "<1"}s`, sources].filter(Boolean).join(" · ") : "";
        blocks.push({ key: `reply:${m.id}:${meta}:${m.html}`, make: () => {
          const reply = el("div", { class: "reply" }, el("div", { html: m.html }));
          if (meta) reply.append(el("div", { class: "meta" }, meta));
          return reply;
        } });
      }
      for (const path of m.reads || []) reads.add(path);
      if (!steps.length) firstStep = m.id;
      steps.push(...(m.steps || []));
    }
    flush();
    // While the model thinks, its reasoning shows live; the answer replaces it.
    if (newer) {
      blocks.push({ key: "newer:" + view.lang, make: () => el("button", {
        type: "button", class: "btn older", onclick: () => moveWindow(1),
      }, t("Ver mensagens mais recentes", "Show newer messages")) });
    }
    if (!newer && conversation.thinking) {
      blocks.push({ key: `thinking:${view.lang}:${conversation.thinking}`, make: () => el("div", { class: "thinking" },
        el("b", {}, t("Pensando…", "Thinking…")), el("div", {}, conversation.thinking)) });
    }
    if (!newer && conversation.failure) {
      blocks.splice(afterSteps >= 0 ? afterSteps : blocks.length, 0, { key: `failure:${view.lang}:${conversation.failure}`, make: () => failureCard(conversation.failure) });
    }
  }
  reconcileTranscript(box, blocks);
  if (follow) box.scrollTop = box.scrollHeight;
}

// changedFiles sums the conversation's successful edits per file, newest last.
const fileSummaries = new WeakMap();
function changedFiles() {
  const c = view.conversation;
  if (!c) return [];
  const cached = fileSummaries.get(c);
  if (cached && cached.messages === c.messages) return cached.files;
  const files = new Map();
  // Edits outside the loaded pages still have a workflow receipt. Their
  // line counts become available when the corresponding page is loaded.
  if (view.conversation?.before) {
    for (const file of view.conversation.task?.file_changes || []) {
      if (file.before_hash === file.after_hash) continue;
      files.set(file.path, { name: file.path });
    }
  }
  for (const m of view.conversation?.messages || []) {
    for (const step of m.steps || []) {
      if (step.state !== "ok" || !/^(edit|write|patch|multiedit)/.test(step.name) || !step.target) continue;
      const file = { added: 0, removed: 0, ...files.get(step.target), name: step.target };
      file.added += step.added || 0;
      file.removed += step.removed || 0;
      files.delete(step.target);
      files.set(step.target, file);
    }
  }
  const summary = [...files.values()];
  fileSummaries.set(c, { messages: c.messages, files: summary });
  return summary;
}

// shortDuration reads like the proposal: "0,8s" under ten seconds, "12s", "1m5s".
function shortDuration(ms) {
  if (ms < 10000) return `${(ms / 1000).toFixed(1).replace(".", t(",", "."))}s`;
  const s = Math.round(ms / 1000);
  return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m${s % 60}s`;
}

const panelItems = 6;

function sideShown() {
  const c = view.conversation;
  return window.innerWidth >= 1000 && !!c && ((c.task?.steps || []).length > 0 || (c.task?.validation || []).length > 0 ||
    (c.queued || []).length > 0 || (c.processes || []).length > 0 || changedFiles().length > 0);
}

// renderSide draws the work panel as the terminal does: plan, changes,
// checks, queue and processes; a click on a file opens its diff, one on a
// queued message takes it back to edit.
function renderSide() {
  const side = $("side");
  side.hidden = !sideShown();
  if (side.hidden) { side.replaceChildren(); return; }
  const c = view.conversation;
  const sections = [];
  const section = (title, meta, ...rows) => sections.push(el("section", {}, el("div", { class: "sh" }, el("b", {}, title), el("span", {}, meta)), ...rows));
  const planSection = (goal, meta, ...rows) => sections.push(el("section", { class: "plan" }, el("div", { class: "sh" }, el("b", {}, t("Plano", "Plan")), el("span", { class: "goal" }, goal), el("span", {}, meta)), ...rows));
  const more = (total) => total > panelItems ? [el("div", { class: "key" }, `+${total - panelItems}`)] : [];
  const mark = (text, color) => el("span", { class: "mark", style: `color:var(--${color})` }, text);

  const steps = c.task?.steps || [];
  if (steps.length) {
    const done = steps.filter((s) => s.status === "completed").length;
    let current = steps.findIndex((s) => s.status !== "completed" && s.status !== "blocked");
    const rows = steps.map((s, i) => {
      const [m, color] = s.status === "completed" ? ["✓", "ok"] : s.status === "blocked" ? ["■", "danger"] : i === current ? ["●", "plan"] : ["○", "faint"];
      return el("div", { class: "row" + (i === current ? " now" : ""), style: m === "○" ? "color:var(--muted)" : "" }, el("span", {}, mark(m, color), s.title));
    });
    const bar = el("div", { class: "pbar" + (done === steps.length ? " done" : "") }, el("i", { style: `width:${Math.round(done / steps.length * 100)}%` }));
    const criteria = (c.task.criteria || []).length ? [el("div", { class: "key" }, t("Resultado esperado: ", "Expected outcome: ") + c.task.criteria.join(", "))] : [];
    planSection(c.task.objective || "", `${done}/${steps.length}`, bar, ...rows, ...criteria);
  }

  const files = changedFiles();
  if (files.length) {
    const rows = files.slice(-panelItems).map((f) => el("div", { class: "row click", title: f.name, onclick: () => openChanges(f.name) },
      el("span", {}, f.name), f.added == null ? null : el("span", {}, el("span", { class: "plus" }, "+" + f.added), " ", el("span", { class: "minus" }, "−" + f.removed))));
    section(t("Alterações", "Changes"), `${files.length} ${files.length === 1 ? t("arquivo", "file") : t("arquivos", "files")}`, ...rows, ...more(files.length),
      el("div", { class: "key" }, t("Enter ver diff · /undo desfaz a última", "Enter see diff · /undo undoes the last")));
  }

  const receipts = c.task?.validation || [];
  const checks = (c.processes || []).filter((p) => p.check);
  if (receipts.length + checks.length) {
    const rows = receipts.slice(-Math.max(0, panelItems - checks.length)).map((r) => el("div", { class: "row" },
      el("span", {}, r.passed ? mark("✓", "ok") : mark("✗", "danger"), r.name),
      el("span", {}, r.duration_ms ? shortDuration(r.duration_ms) : new Date(r.at * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }))));
    for (const p of checks.slice(0, panelItems)) rows.push(el("div", { class: "row" }, el("span", {}, mark("●", "execute"), p.check), el("span", {}, shortDuration(p.seconds * 1000))));
    section(t("Verificações", "Checks"), String(receipts.length + checks.length), ...rows, ...more(receipts.length + checks.length));
  }

  const queued = c.queued || [];
  if (queued.length) {
    const rows = queued.slice(0, panelItems).map((q, i) => el("div", { class: "row click", title: t("editar", "edit"), onclick: () => takeQueued(q, true) },
      el("span", {}, el("span", { class: "mark", style: "color:var(--muted)" }, String(i + 1)), q.content.split(/\s+/).join(" "))));
    section(t("Fila", "Queue"), String(queued.length), ...rows, ...more(queued.length), el("div", { class: "key" }, t("↑ editar · Del remover", "↑ edit · Del remove")));
  }

  const background = (c.processes || []).filter((p) => !p.check);
  if (background.length) {
    const rows = background.slice(0, panelItems).map((p) => el("div", { class: "row" }, el("span", {}, mark("●", "ok"), p.command),
      el("span", {}, [p.port && ":" + p.port, p.host ? "host" : "sandbox"].filter(Boolean).join(" · "))));
    section(t("Processos", "Processes"), String(background.length), ...rows, ...more(background.length));
  }
  side.replaceChildren(...sections);
}

// takeQueued takes a waiting message out of the queue: into the empty
// composer to edit it, or away.
async function takeQueued(item, edit) {
  if (edit && $("input").value.trim()) { flash(t("Envie ou apague o rascunho para editar a fila", "Send or clear the draft to edit the queue")); return; }
  try {
    const taken = await api(`/api/sessions/${view.session}/queue/${encodeURIComponent(item.id)}`, {});
    if (edit) { $("input").value = taken.content; grow(); $("input").focus(); }
    else flash(t("Mensagem removida da fila", "Message removed from the queue"));
  } catch (error) { view.error = error.message; }
  await loadConversation();
}

// panelKey: from an empty composer, ↑ takes the newest queued message back to
// edit and Delete drops it; Enter opens the diff the panel lists.
function panelKey(event) {
  if ($("input").value !== "" || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return false;
  const queued = view.conversation?.queued || [];
  if ((event.key === "ArrowUp" || event.key === "Delete") && queued.length && recall.at === 0) {
    event.preventDefault();
    takeQueued(queued[queued.length - 1], event.key === "ArrowUp");
    return true;
  }
  if (event.key === "Enter" && !view.conversation?.permissions?.length && !view.conversation?.question && sideShown() && changedFiles().length) {
    event.preventDefault();
    openChanges();
    return true;
  }
  return false;
}

function renderWork() {
  const work = $("work");
  work.replaceChildren();
  const conversation = view.conversation;
  const request = conversation?.permissions?.[0];
  if (!request) view.fullDiff = false;
  if (request) { work.append(approvalCard(request)); return; }
  if (conversation?.question && view.laterQuestion !== conversation.question.id) { work.append(questionCard(conversation.question)); return; }
  const steps = conversation?.task?.steps || [];
  if (steps.length && view.showPlan) { work.append(planCard(conversation.task)); return; }
  if (steps.length && !sideShown()) { // with the panel, the plan lives there
    const done = steps.filter((s) => s.status === "completed").length;
    const index = steps.findIndex((s) => s.status !== "completed");
    const current = index >= 0 ? `→ ${index + 1}. ${steps[index].title}` : t("concluído", "done");
    work.append(el("div", { class: "strip-wrap" }, el("div", { class: "strip", onclick: togglePlan, title: "/task" },
      el("span", { class: "plan" }, `${t("Plano", "Plan")} ${done}/${steps.length}`), el("span", {}, current), el("span", { class: "end" }, "/task"))));
  }
}

function diffRows(diff, limit = 6) {
  const rows = [];
  let added = 0, removed = 0, newLine = 0, oldLine = 0, hidden = 0;
  for (const line of diff.split("\n")) {
    if (line.startsWith("+++") || line.startsWith("---") || line.startsWith("\\")) continue;
    if (line.startsWith("@@")) {
      const match = line.match(/-(\d+)(?:,\d+)? \+(\d+)/);
      if (match) { oldLine = +match[1]; newLine = +match[2]; }
      continue;
    }
    if (!line || (!newLine && !oldLine)) continue;
    let kind = "ctx", number = newLine;
    if (line[0] === "+") { kind = "add"; added++; newLine++; }
    else if (line[0] === "-") { kind = "del"; removed++; number = oldLine; oldLine++; }
    else { newLine++; oldLine++; }
    if (rows.length >= limit && !view.fullDiff) { hidden++; continue; }
    rows.push(el("div", { class: kind }, el("span", { class: "n" }, String(number)), el("span", {}, line)));
  }
  if (hidden) rows.push(el("div", { class: "ctx" }, el("span", { class: "n" }, "…"), el("span", {}, t(`${hidden} linhas · T mostra tudo`, `${hidden} lines · T shows all`))));
  return { rows, added, removed };
}

function approvalCard(request) {
  const edit = ["edit", "write", "patch"].includes(request.tool);
  const title = edit ? t("Aprovar edição", "Approve edit") : request.tool === "bash" ? t("Aprovar comando", "Approve command") : t("Aprovação necessária", "Approval required");
  const diff = request.diff ? diffRows(request.diff) : null;
  const card = el("div", { class: "card" },
    el("span", { class: "edge left" }, title),
    el("span", { class: "edge right" }, diff ? `1 ${t("arquivo", "file")} · +${diff.added} −${diff.removed}` : request.tool),
    el("div", { class: "head" }, el("b", {}, request.file || request.command || ""), el("span", {}, request.description)),
    diff ? el("div", { class: "diff" }, diff.rows) : null,
    el("div", { class: "row", style: "margin-top:14px" },
      el("button", { type: "button", class: "choice primary", onclick: () => decide("once") }, t("1 Permitir uma vez", "1 Allow once")),
      el("button", { type: "button", class: "choice", onclick: () => decide("session") }, edit ? t("2 Permitir edições no projeto nesta sessão", "2 Allow project edits this session") : t("2 Permitir este escopo na sessão", "2 Allow this scope for the session")),
      el("button", { type: "button", class: "choice deny", onclick: () => decide("deny") }, t("3 Recusar · Esc", "3 Deny · Esc"))),
    el("div", { class: "note" }, t("Comandos, rede, exclusões e caminhos fora do projeto continuam pedindo aprovação.", "Commands, network, deletions and outside paths still ask for approval.")));
  return el("div", { class: "card-wrap" }, card);
}

// doing names the step in progress, as the proposal's footer does:
// "Editando main.go", "Testando".
function doing() {
  const messages = view.conversation?.messages || [];
  for (let i = messages.length - 1; i >= 0; i--) {
    const step = (messages[i].steps || []).filter((s) => s.state === "running").pop();
    if (!step) continue;
    const verb = /^(edit|write|patch|multiedit)/.test(step.name) ? t("Editando", "Editing")
      : step.name === "bash" ? (/\btest/.test(step.target) ? t("Testando", "Testing") : t("Executando", "Running"))
      : /^(view|read)/.test(step.name) ? t("Lendo", "Reading")
      : /^(glob|grep|ls|search|find)/.test(step.name) ? t("Buscando", "Searching")
      : /fetch|web/.test(step.name) ? t("Consultando a web", "Browsing")
      : "";
    if (!verb) break;
    return step.name === "bash" ? verb : `${verb} ${step.target}`.trim();
  }
  return t("Trabalhando", "Working");
}

function effortName(effort) {
  return { low: t("baixo", "low"), medium: t("médio", "medium"), high: t("alto", "high"), minimal: t("mínimo", "minimal"), default: t("padrão", "default") }[effort] || effort;
}

// tokenRate reads like the TUI's footer: "1,8k tok/s".
function tokenRate(speed) {
  if (speed < 1000) return `${Math.round(speed)} tok/s`;
  return `${(speed / 1000).toFixed(1).replace(".", t(",", "."))}k tok/s`;
}

function renderFrame() {
  const state = view.state;
  if (!state) return;
  $("workspace").textContent = state.workspace;
  $("branch").textContent = state.branch;
  $("branch-wrap").hidden = !state.branch;
  const title = view.conversation?.session?.title || "";
  $("title-label").textContent = t("conversa", "conversation");
  $("title").textContent = title || t("nova", "new");
  $("title").classList.toggle("fresh", !title);
  document.documentElement.style.setProperty("--mode", `var(--${view.mode})`);
  $("mode").textContent = modeLabel(view.mode);
  // While the agent asks, its card is where you answer, as in the proposal.
  const asking = view.conversation?.question && view.laterQuestion !== view.conversation.question.id;
  document.querySelector(".composer-wrap").hidden = !!asking;
  // While you decide on an approval, the composer only keeps your draft.
  const deciding = !!view.conversation?.permissions?.length;
  $("composer").classList.toggle("deciding", deciding);
  const busy = view.conversation?.busy;
  $("hint").innerHTML = "";
  if (busy) $("hint").append(t("Mensagens entram na fila · ", "Messages queue up · "), el("b", {}, "Esc"), t(" cancela", " cancels"));
  if (view.conversation?.queued?.length) $("hint").append(" · ", el("b", {}, "↑"), t(" editar fila", " edit queue"));
  else if (!busy) $("hint").append(el("b", {}, "Shift+Tab"), t(" modo · ", " mode · "), el("b", {}, "/"), t(" comandos · ", " commands · "), el("b", {}, "@"), t(" arquivos · ", " files · "), el("b", {}, "Shift+Enter"), t(" nova linha", " new line"));
  $("input").placeholder = deciding ? t("Rascunho preservado enquanto você decide", "Draft kept while you decide") : busy ? t("Mensagem entra na fila", "Message joins the queue") : "";
  const narrow = window.innerWidth < 760; // the proposal's compact screen abbreviates
  const policy = view.policy === "auto" ? "Auto" : "Sandbox";
  $("policy").replaceChildren(...(narrow ? [el("b", {}, policy), " ▾"] : [t("Aprovação: ", "Approval: "), el("b", {}, policy), " ▾"]));
  const activity = $("activity");
  activity.className = "";
  activity.style.color = "";
  if (view.conversation?.permissions?.length) { activity.textContent = t("Aguardando sua aprovação", "Waiting for your approval"); activity.className = "busy"; }
  else if (view.conversation?.question) {
    activity.textContent = asking ? t("Aguardando sua resposta", "Waiting for your answer") : t("Pergunta pendente · Enter responde", "Question pending · Enter answers");
    activity.className = asking ? "" : "link";
    activity.style.color = "var(--ask)";
  }
  else if (busy) {
    const seconds = Math.max(0, Math.round((Date.now() - view.started) / 1000));
    const now = doing();
    activity.textContent = narrow ? `${now.split(" ")[0]} ${seconds}s` : `${now} · ${seconds}s · Esc ${t("cancela", "cancels")}`;
    activity.className = "busy";
  }
  else if (view.error) { activity.textContent = view.error; activity.className = "bad"; }
  else activity.textContent = "";
  // The header's chips, as in the proposal: reasoning, context, cost; a
  // narrow window keeps only the context.
  const tokens = view.conversation?.session?.prompt_tokens || 0;
  const cost = view.conversation?.session?.cost || 0;
  const chips = [];
  if (state.reasoning && !narrow) chips.push(el("span", { class: "chip" }, `${t("raciocínio", "reasoning")} ${effortName(state.reasoning)}`));
  if (state.context && tokens) {
    const used = Math.min(1, tokens / state.context);
    chips.push(el("span", { class: "chip" }, "ctx", el("span", { class: "bar" }, el("i", { style: `width:${Math.round(used * 100)}%` })), `${Math.round(used * 100)}%`));
  }
  if (cost > 0 && !narrow) chips.push(el("span", { class: "chip" }, `$${cost.toFixed(2)}`));
  $("meter").replaceChildren(...chips);
  const speed = view.conversation?.speed;
  $("rate").textContent = speed && !narrow ? `${view.conversation.speed_live ? "~" : ""}${tokenRate(speed)}` : "";
  $("model").textContent = (narrow && state.model.length > 10 ? state.model.slice(0, 9) + "…" : state.model) + " ▾";
}

function render() {
  // The panel and cards change the transcript's size: ask before, scroll after.
  const follow = atBottom();
  renderFrame();
  renderWork();
  renderSide();
  renderTranscript(follow);
}

async function loadState() {
  view.state = await api("/api/state");
  view.lang = view.state.language === "en" ? "en" : "pt";
  document.documentElement.lang = view.lang === "pt" ? "pt-BR" : "en";
  document.documentElement.style.setProperty("--prose", view.state.prose_width > 0 ? `${view.state.prose_width}ch` : "none");
  if (modes.includes(view.state.mode)) view.mode = view.state.mode;
}

// Each session owns its queue. A late response from a previous visit,
// including a previous visit to this same ID, cannot update the window.
function selectSession(id) {
  view.session = id;
  view.conversation = null;
  view.history = { page: [], previous: [], revision: "", loading: null, refresh: false, older: false };
  view.error = "";
  view.showPlan = false;
  recall.at = 0;
  render();
}

function loadConversation(older = false) {
  if (!view.session) return Promise.resolve();
  const state = view.history;
  if (older) state.older = true;
  else state.refresh = true;
  // One request at a time. Collapse bursts of events into one trailing refresh.
  if (!state.loading) {
    state.loading = drainHistory(state).finally(() => { state.loading = null; });
  }
  return state.loading;
}

async function drainHistory(state) {
  const path = `/api/sessions/${view.session}`;
  while (state === view.history && (state.refresh || state.older)) {
    const before = state.older && view.conversation?.before;
    state.older = false;
    if (!before) state.refresh = false;
    const query = before ? "?before=" + before : state.revision ? "?since=" + state.revision : "";
    const data = await api(path + query);
    if (state !== view.history) return;
    if (before) prependHistory(state, data);
    else updateHistory(state, data);
  }
}

function updateHistory(state, data) {
  const browsing = state.start != null || !atBottom();
  const keep = data.keep || 0;
  // Compare only non-transcript state when the backend reused the entire page.
  const meta = JSON.stringify({ ...data, messages: undefined, revision: undefined, keep: undefined });
  const unchanged = keep === state.page.length && !data.messages.length && meta === state.meta;
  state.meta = meta;
  state.revision = data.revision;
  view.lastLoad = Date.now();
  if (unchanged) { renderFrame(); return; }
  const page = keep === state.page.length && !data.messages.length ? state.page : state.page.slice(0, keep).concat(data.messages);
  // Preserve the part that rolled off the live page while reading history.
  // With no overlap the cursor on the new page is authoritative.
  const overlap = data.before && page.length ? state.page.findIndex((entry) => entry.id === page[0].id) : -1;
  if (overlap === 0 || (overlap > 0 && browsing)) {
    if (browsing && state.start == null && state.previous.length + overlap + page.length > transcriptLimit) {
      state.start = windowStart();
    }
    if (overlap) state.previous.push(...state.page.slice(0, overlap));
    data.before = view.conversation.before;
  } else {
    state.previous = [];
    state.start = null;
  }
  state.page = page;
  data.messages = state.previous.length ? state.previous.concat(page) : page;
  if (data.busy && !view.conversation?.busy) view.started = view.started || Date.now();
  if (!data.busy) view.started = 0;
  view.conversation = data;
  render();
}

function prependHistory(state, data) {
  preservePosition(() => {
    state.previous = data.messages.concat(state.previous);
    view.conversation.messages = state.previous.concat(state.page);
    view.conversation.before = data.before;
    state.start = view.conversation.messages.length > transcriptLimit ? 0 : null;
    render();
  }, true);
}

async function loadOlder() {
  const state = view.history;
  if (!view.conversation?.before || state.paging) return;
  state.paging = true;
  try { await loadConversation(true); }
  catch (error) {
    if (state === view.history) { view.error = error.message; renderFrame(); }
  } finally { state.paging = false; }
}

// ↑ on the composer's first line brings back the message you sent before,
// ↓ on its last line the one after; past the newest, your draft returns.
const recall = { at: 0, draft: "" };
function recallKey(event) {
  if ((event.key !== "ArrowUp" && event.key !== "ArrowDown") || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return false;
  const input = $("input");
  const sent = (view.conversation?.messages || []).filter((m) => m.role === "user" && m.text).map((m) => m.text)
    .filter((text, i, all) => i === 0 || all[i - 1] !== text);
  recall.at = Math.min(recall.at, sent.length); // another conversation may have fewer
  const firstLine = !input.value.slice(0, input.selectionStart).includes("\n");
  const lastLine = !input.value.slice(input.selectionEnd).includes("\n");
  if (event.key === "ArrowUp" && firstLine && recall.at === sent.length && view.conversation?.before) {
    event.preventDefault();
    const state = view.history, draft = input.value, count = view.conversation.messages.length;
    if (!state.paging) loadOlder().then(() => {
      if (state === view.history && input.value === draft && view.conversation.messages.length > count) recallKey(event);
    });
    return true;
  }
  if (event.key === "ArrowUp" && firstLine && recall.at < sent.length) {
    if (recall.at === 0) recall.draft = input.value;
    recall.at++;
  } else if (event.key === "ArrowDown" && lastLine && recall.at > 0) {
    recall.at--;
  } else return false;
  event.preventDefault();
  input.value = recall.at ? sent[sent.length - recall.at] : recall.draft;
  input.setSelectionRange(input.value.length, input.value.length);
  grow();
  return true;
}

let sending = false; // a second Enter while the first send is in flight would send twice

async function send() {
  const input = $("input");
  const draft = input.value;
  const text = draft.trim();
  if (!text || sending) return;
  let state = view.history;
  const options = { mode: view.mode, policy: view.policy };
  sending = true;
  view.error = "";
  try {
    if (!view.session) {
      const created = await api("/api/sessions", options);
      if (state !== view.history) return;
      selectSession(created.id);
      state = view.history;
    }
    await api(`/api/sessions/${view.session}/prompt`, { text, ...options });
    if (state !== view.history) return;
    view.lastText = text;
    if (input.value === draft) {
      input.value = "";
      recall.at = 0;
      grow();
    }
    view.started = Date.now();
    // Streaming can keep the refresh queue busy long after the POST succeeds.
    loadConversation().catch((error) => {
      if (state === view.history) { view.error = error.message; renderFrame(); }
    });
  } catch (error) {
    if (state !== view.history) return;
    view.error = error.message;
    renderFrame();
  } finally {
    sending = false;
  }
}

async function retry() {
  if (!view.lastText || !view.session) return;
  $("input").value = view.lastText;
  await send();
}

async function decide(decision) {
  const request = view.conversation?.permissions?.[0];
  if (!request) return;
  try { await api(`/api/sessions/${view.session}/permissions/${request.id}`, { decision }); }
  catch (error) { view.error = error.message; }
  await loadConversation();
}

function cycleMode() {
  view.mode = modes[(modes.indexOf(view.mode) + 1) % modes.length];
  renderFrame();
}

function grow() {
  const input = $("input");
  input.style.height = "auto";
  input.style.height = Math.min(input.scrollHeight, 22 * 6) + "px";
}

// The window refreshes whatever session a backend event names.
async function listen() {
  for (;;) {
    try {
      const response = await fetch("/api/events", { headers: { "X-Opcode-Key": await keyReady } });
      const reader = response.body.getReader();
      const decoder = new TextDecoder();
      let buffer = "";
      let pending = null;
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        let cut;
        while ((cut = buffer.indexOf("\n\n")) >= 0) {
          const line = buffer.slice(0, cut);
          buffer = buffer.slice(cut + 2);
          const id = line.startsWith("data: ") ? line.slice(6) : "";
          if (id && id === view.session && !pending) pending = setTimeout(() => { pending = null; loadConversation().catch(() => {}); }, 120);
        }
      }
    } catch {}
    await new Promise((resolve) => setTimeout(resolve, 1000));
  }
}

document.addEventListener("keydown", (event) => {
  if (handleShortcut(event)) return;
  if (event.altKey && (event.key === "ArrowUp" || event.key === "ArrowDown")) { event.preventDefault(); $("transcript").scrollBy({ top: event.key === "ArrowUp" ? -120 : 120 }); return; }
  if ((event.key === "t" || event.key === "T") && view.conversation?.permissions?.length && (document.activeElement !== $("input") || !$("input").value)) { event.preventDefault(); view.fullDiff = !view.fullDiff; renderWork(); return; }
  const request = view.conversation?.permissions?.[0];
  if (request && ["1", "2", "3"].includes(event.key) && document.activeElement !== $("input")) {
    event.preventDefault();
    decide({ 1: "once", 2: "session", 3: "deny" }[event.key]);
    return;
  }
  if (event.key === "Escape") {
    // A card can arrive mid-sentence: with a draft, Esc neither denies nor cancels.
    if (request) { if ($("input").value === "") decide("deny"); return; }
    if (view.conversation?.busy) api(`/api/sessions/${view.session}/cancel`, {}).catch(() => {});
    return;
  }
  if (event.key === "Tab" && event.shiftKey) { event.preventDefault(); cycleMode(); }
});

$("input").addEventListener("keydown", (event) => {
  if (dialog) return; // an open dialog owns the keyboard
  if (mentionKey(event)) return;
  const request = view.conversation?.permissions?.[0];
  if (request && $("input").value === "" && ["1", "2", "3"].includes(event.key)) {
    event.preventDefault();
    decide({ 1: "once", 2: "session", 3: "deny" }[event.key]);
    return;
  }
  if (event.key === "/" && $("input").value === "") { event.preventDefault(); openPalette(); return; }
  if (panelKey(event)) return;
  if (recallKey(event)) return;
  if (event.key === "Enter" && !event.shiftKey && !event.altKey && !event.isComposing) { event.preventDefault(); send(); }
});
$("input").addEventListener("input", () => { recall.at = 0; }); // an edited message is a new draft
$("input").addEventListener("input", grow);
$("input").addEventListener("input", mentionUpdate);
$("input").addEventListener("blur", () => setTimeout(mentionClose, 150));
$("activity").addEventListener("click", () => { if (view.conversation?.question && view.laterQuestion) { view.laterQuestion = ""; render(); } });
window.addEventListener("resize", () => { renderFrame(); renderSide(); renderWork(); });
$("mode").addEventListener("click", cycleMode);
$("policy").addEventListener("click", () => openSettings(3));
$("model").addEventListener("click", () => openModels());
$("title-wrap").addEventListener("click", () => openSessions());
// The last event of a run can arrive before the run lets go of the session,
// so a busy conversation is read again until it settles.
setInterval(() => {
  if (!view.conversation?.busy) return;
  renderFrame();
  if (Date.now() - (view.lastLoad || 0) > 1500) loadConversation().catch(() => {});
}, 1000);

(async () => {
  try {
    await loadState();
    render();
    listen();
    // With no model yet, the first screen is setting up a connection.
    if (!view.state.model) openSettings(0).then(() => editConnection(null));
  } catch (error) {
    $("transcript").replaceChildren(el("div", { class: "empty" }, el("b", {}, "opcode"), el("span", {}, error.message)));
  }
})();

// @ mentions: typing @ and part of a path lists the workspace's files; Enter
// or Tab puts the chosen path in the message.
const mention = { node: null, items: [], selected: 0, start: -1, asked: "" };

function mentionToken() {
  const input = $("input");
  const before = input.value.slice(0, input.selectionStart);
  const match = before.match(/(^|\s)@([^\s@]*)$/);
  return match ? { start: before.length - match[2].length - 1, query: match[2] } : null;
}

async function mentionUpdate() {
  const token = mentionToken();
  if (!token) { mentionClose(); return; }
  mention.start = token.start;
  if (mention.asked === token.query && mention.node) return;
  mention.asked = token.query;
  const found = await api(`/api/files?q=${encodeURIComponent(token.query)}`).catch(() => []);
  if (mention.asked !== token.query) return; // a newer key already asked
  mention.items = found;
  mention.selected = 0;
  mentionDraw();
}

function mentionDraw() {
  if (!mention.items.length) { mentionClose(); return; }
  if (!mention.node) {
    mention.node = el("div", { class: "mention", role: "listbox", "aria-label": t("Arquivos", "Files") });
    $("composer").append(mention.node);
  }
  mention.node.replaceChildren(el("div", { class: "grp" }, t("Arquivos", "Files")), ...mention.items.map((path, i) =>
    el("div", { class: `item${i === mention.selected ? " sel" : ""}`, role: "option", onmousedown: (e) => { e.preventDefault(); mention.selected = i; mentionPick(); } },
      el("span", { class: "t" }, path))));
}

function mentionPick() {
  const path = mention.items[mention.selected];
  const input = $("input");
  if (!path || mention.start < 0) return;
  const after = input.value.slice(input.selectionStart);
  input.value = `${input.value.slice(0, mention.start)}@${path} ${after}`;
  const caret = mention.start + path.length + 2;
  input.setSelectionRange(caret, caret);
  mentionClose();
  grow();
}

function mentionClose() {
  mention.node?.remove();
  Object.assign(mention, { node: null, items: [], selected: 0, start: -1, asked: "" });
}

function mentionKey(event) {
  if (!mention.node) return false;
  if (event.key === "ArrowDown" || event.key === "ArrowUp") {
    event.preventDefault();
    mention.selected = (mention.selected + (event.key === "ArrowDown" ? 1 : -1) + mention.items.length) % mention.items.length;
    mentionDraw();
    return true;
  }
  if (event.key === "Enter" || event.key === "Tab") { event.preventDefault(); event.stopPropagation(); mentionPick(); return true; }
  if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); mentionClose(); return true; }
  return false;
}
