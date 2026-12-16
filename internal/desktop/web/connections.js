"use strict";

const { editConnection } = (({ api, view, el, t }) => {
  // ---- connection form ----------------------------------------------------------

  async function editConnection(existing) {
    const conns = await api("/api/connections");
    if (!existing) {
      const presetName = (name) => name === "OpenAI compatible" ? t("Compatível com OpenAI", "OpenAI compatible") : name;
      const list = makeList({ items: conns.presets.map((p) => ({ id: p.id, title: presetName(p.name), preset: p })), grouped: false, onPick: (item) => form(fromPreset(item.preset, conns)) });
      openDialog({
        title: t("Nova conexão", "New connection"),
        body: el("div", {}, el("div", { class: "nothing", style: "padding-bottom:10px" }, t("Escolha um ponto de partida; revise antes de salvar.", "Choose a starting point; review before saving.")), list.node),
        keys: [["↑↓", t("escolher", "choose")], ["Enter", t("configurar", "configure")], ["Esc", t("voltar", "back"), true]], list,
        onKey: (event) => {
          if (event.key === "Enter") { event.preventDefault(); const item = list.current(); if (item) form(fromPreset(item.preset, conns)); return true; }
          if (event.key === "Escape") { openSettings(0); return true; }
          return false;
        },
      }).panel.style.width = "min(760px, 100%)";
      return;
    }
    form({ original_id: existing.id, legacy: existing.legacy, id: existing.id, name: existing.name, backend: existing.backend, url: existing.url, api: existing.api, auth: existing.auth, key: "", env: existing.env, enabled: !existing.disabled, context: String(existing.context || 0), output: String(existing.output || 0), tls_insecure: existing.tls });
  }

  function fromPreset(p, conns) {
    let id = p.id, n = 2;
    while (conns.items.some((c) => c.id === id)) id = `${p.id}-${n++}`;
    return { original_id: "", legacy: false, id, name: p.name, backend: p.backend, url: p.url || "", api: p.api || "", auth: p.env ? "environment" : "none", key: "", env: p.env || "", enabled: true, context: "0", output: String(p.output || 0), tls_insecure: false };
  }

  function form(f) {
    let advanced = false, status = null, busy = false;
    const body = el("div", {});
    const d = openDialog({
      title: f.original_id ? t("Editar conexão", "Edit connection") : t("Nova conexão", "New connection"), meta: f.name,
      body,
      keys: [["Tab", t("campo", "field")], ["Ctrl+S", t("salvar", "save")], ["Ctrl+T", t("testar", "test")], ["Esc", t("voltar", "back"), true]],
      onKey: (event) => {
        if (event.ctrlKey && event.key.toLowerCase() === "s") { event.preventDefault(); save(); return true; }
        if (event.ctrlKey && event.key.toLowerCase() === "t") { event.preventDefault(); test(); return true; }
        if (event.ctrlKey && event.key.toLowerCase() === "a" && document.activeElement?.tagName !== "INPUT") { event.preventDefault(); advanced = !advanced; draw(); return true; }
        if (event.key === "Escape") { openSettings(0); return true; }
        if (event.key === "ArrowDown" || event.key === "ArrowUp") { event.preventDefault(); stepField(event.key === "ArrowDown" ? 1 : -1); return true; }
        const active = document.activeElement;
        if (active?.tagName === "SELECT" && (event.key === "ArrowLeft" || event.key === "ArrowRight")) {
          event.preventDefault();
          active.selectedIndex = Math.max(0, Math.min(active.options.length - 1, active.selectedIndex + (event.key === "ArrowLeft" ? -1 : 1)));
          active.dispatchEvent(new Event("change"));
          return true;
        }
        return false;
      },
    });
    // stepField moves between fields: a text box, a list, the chosen radio of a group, then the buttons.
    const stepField = (step) => {
      const stops = [...body.querySelectorAll(".field input[type=text], .field input[type=password], .field select, .field input[type=radio]:checked, .more, .form-actions button:not([disabled])")];
      const at = stops.indexOf(document.activeElement);
      stops[Math.max(0, Math.min(stops.length - 1, at < 0 ? 0 : at + step))]?.focus();
    };
    d.panel.style.width = "min(760px, 100%)";
    const text = (label, key, opts = {}) => {
      const input = el("input", { type: opts.secret ? "password" : "text", id: `cf-${key}`, value: f[key] ?? "", placeholder: opts.placeholder || "", autocomplete: "off", spellcheck: "false" });
      input.addEventListener("input", () => { f[key] = input.value; if (key === "name") d.meta(f.name); status = null; });
      return el("div", { class: "field" }, el("label", { class: "name", for: `cf-${key}` }, label), input);
    };
    const radios = (label, key, choices) => el("div", { class: "field", role: "radiogroup", "aria-label": label }, el("span", { class: "name" }, label),
      el("div", { class: "radios" }, choices.map(([value, name]) => {
        const input = el("input", { type: "radio", name: `cf-${key}`, value: String(value), id: `cf-${key}-${value}` });
        if (String(f[key]) === String(value)) input.checked = true;
        input.addEventListener("change", () => { f[key] = value; status = null; draw(); });
        return el("label", {}, input, " " + name);
      })));
    const select = (label, key, choices) => {
      const s = el("select", { id: `cf-${key}` }, choices.map(([value, name]) => { const o = el("option", { value }, name); if (f[key] === value) o.selected = true; return o; }));
      s.addEventListener("change", () => { f[key] = s.value; status = null; });
      return el("div", { class: "field" }, el("label", { class: "name", for: `cf-${key}` }, label), s);
    };
    const draw = () => {
      const focus = document.activeElement?.id;
      body.replaceChildren(...[
        text(t("Nome", "Name"), "name"),
        text(t("URL da API", "API URL"), "url", { placeholder: f.backend === "local" ? "https://server.example/v1" : t("Padrão do provedor", "Provider default") }),
        radios(t("Autenticação", "Authentication"), "auth", [["none", t("Nenhuma", "None")], ["api_key", t("Chave da API", "API key")], ["environment", t("Variável de ambiente", "Environment variable")], ["vault", t("Cofre", "Vault")]]),
        f.auth === "api_key" || f.auth === "vault" ? text(t("Chave", "Key"), "key", { secret: true, placeholder: f.original_id ? t("Vazio mantém a chave guardada", "Blank keeps the stored key") : t("Cole sua chave da API", "Paste your API key") }) : null,
        f.auth === "environment" ? text(t("Variável", "Variable"), "env", { placeholder: "OPENAI_API_KEY" }) : null,
        radios(t("Conexão", "Connection"), "enabled", [[true, t("Ativa", "On")], [false, t("Desativada", "Off")]]),
        ...(advanced ? [
          text("ID", "id"),
          select(t("Provedor", "Backend"), "backend", ["local", "openai", "anthropic", "gemini", "groq", "openrouter", "xai"].map((b) => [b, b])),
          select("API", "api", [["", t("Automática", "Automatic")], ["chat_completions", "chat_completions"], ["responses", "responses"], ["ollama", "ollama"]]),
          text(t("Janela de contexto", "Context window"), "context", { placeholder: t("0 usa o catálogo", "0 uses the catalog") }),
          text(t("Tokens de saída", "Output tokens"), "output", { placeholder: t("0 usa o catálogo", "0 uses the catalog") }),
          radios("TLS", "tls_insecure", [[false, t("Verificado", "Verified")], [true, t("Sem verificação", "Unverified")]]),
        ] : []),
        status ? el("div", { class: `status ${status.kind}` }, status.kind === "ok" ? el("span", { class: "ok-t" }, "✓") : status.kind === "bad" ? el("span", {}, "✗") : null, el("span", {}, status.text)) : null,
        f.auth === "api_key" ? el("div", { class: "status info" }, t("Ao salvar: chave no JSON local, sem criptografia.", "On save: key in local JSON, unencrypted.")) : null,
        f.tls_insecure === true ? el("div", { class: "status info warn-t" }, t("TLS sem verificação: certificado e identidade não são conferidos.", "Unverified TLS: certificate and identity are not checked.")) : null,
        el("button", { type: "button", class: "more", onclick: () => { advanced = !advanced; draw(); } }, advanced ? t("‹ Ocultar avançado", "‹ Hide advanced") : t("› Avançado: janela de contexto, tokens de saída, TLS", "› Advanced: context window, output tokens, TLS")),
        el("div", { class: "form-actions" },
          el("button", { type: "button", class: "act primary", disabled: busy ? "" : null, onclick: save }, t("Salvar · Ctrl+S", "Save · Ctrl+S")),
          el("button", { type: "button", class: "act", disabled: busy ? "" : null, onclick: test }, t("Testar catálogo · Ctrl+T", "Test catalog · Ctrl+T")),
          el("button", { type: "button", class: "act quiet right", onclick: () => openSettings(0) }, t("Cancelar · Esc", "Cancel · Esc"))),
      ].filter(Boolean));
      if (focus) document.getElementById(focus)?.focus();
      else requestAnimationFrame(() => document.getElementById("cf-name")?.focus());
    };
    const test = async () => {
      status = { kind: "info", text: t("Consultando o catálogo…", "Querying the catalog…") };
      draw();
      try {
        const r = await api("/api/connections/test", { form: f });
        status = r.ok ? { kind: "ok", text: t(`Catálogo respondeu: ${r.models} modelos, ${r.chat} de conversa · ${r.ms} ms`, `Catalog answered: ${r.models} models, ${r.chat} for chat · ${r.ms} ms`) } : { kind: "bad", text: r.error };
      } catch (error) { status = { kind: "bad", text: error.message }; }
      draw();
    };
    const save = async () => {
      busy = true; draw();
      try {
        await api("/api/connections/save", f);
        await loadState();
        renderFrame();
        openSettings(0);
      } catch (error) { busy = false; status = { kind: "bad", text: error.message }; draw(); }
    };
    draw();
  }
  return { editConnection };
})(screenContext);
