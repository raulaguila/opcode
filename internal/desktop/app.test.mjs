import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { setImmediate } from "node:timers/promises";
import vm from "node:vm";

const html = readFileSync(new URL("./web/index.html", import.meta.url), "utf8");
const scripts = [...html.matchAll(/<script src="([^"]+)"/g)].map(([, filename]) =>
  new vm.Script(readFileSync(new URL("./web/" + filename, import.meta.url), "utf8"), { filename }));

// Run the actual client with startup suspended at /api/state.
function client() {
  const events = { addEventListener() {} };
  const input = { ...events, style: {}, value: "" };
  const app = vm.createContext({
    document: { ...events, documentElement: { dataset: {} }, getElementById: () => input },
    window: events, matchMedia: () => events, location: { hash: "" },
    setInterval() {}, fetch: () => new Promise(() => {}),
  });
  for (const script of scripts) script.runInContext(app);
  app.render = app.renderFrame = () => {};
  app.selectSession("s");
  return { app, input, view: vm.runInContext("view", app) };
}

test("a pending history refresh does not block the next prompt", async () => {
  const { app, input, view } = client();
  const prompts = [], refreshes = [];
  app.api = (path, body) => {
    if (!body) return new Promise(resolve => refreshes.push(resolve));
    prompts.push(body.text);
    return Promise.resolve();
  };
  input.value = "first";
  app.send();
  app.send(); // Double Enter before the POST completes.
  await setImmediate();
  assert.deepEqual(prompts, ["first"]);
  app.loadConversation(); // Streaming event during the first GET.
  refreshes.shift()({ busy: true, messages: [] });
  await setImmediate();
  assert.equal(refreshes.length, 1);
  input.value = "second";
  app.send();
  await setImmediate();
  assert.deepEqual(prompts, ["first", "second"]);
  assert.equal(refreshes.length, 1);
  refreshes.shift()({ busy: true, messages: [] });
  await setImmediate();
  refreshes.shift()({ busy: false, messages: [] });
  await view.history.loading;
  assert.equal(view.conversation.busy, false);
});

test("a prompt acknowledgement preserves a new draft and respects session changes", async () => {
  for (const switchSession of [false, true]) {
    const { app, input, view } = client();
    let accept;
    app.api = () => new Promise(resolve => { accept = resolve; });
    app.loadConversation = async () => {};
    input.value = "first";
    const sent = app.send();
    if (switchSession) app.selectSession("other");
    input.value = "second";
    accept({});
    await sent;
    assert.equal(input.value, "second");
    assert.equal(view.lastText, switchSession ? undefined : "first");
  }
});

test("a later reply supersedes a draft across the transcript window boundary", () => {
  const { app, view } = client();
  const messages = Array.from({ length: 299 }, (_, id) => ({ id, role: "user", text: "question" }));
  messages.push(
    { id: "draft", role: "assistant", html: "draft", steps: [{ name: "view" }] },
    { id: "tool", role: "assistant", steps: [{ name: "edit" }] },
    { id: "final", role: "assistant", html: "final" },
  );
  view.conversation = { messages };
  let keys;
  app.reconcileTranscript = (_, blocks) => { keys = Array.from(blocks, block => block.key); };
  function replies(start) {
    view.history.start = start;
    app.renderTranscript(false);
    return keys.filter(key => key.startsWith("reply:"));
  }
  assert.deepEqual(replies(0), []);
  assert.ok(keys.some(key => key.startsWith("steps:draft:")));
  assert.deepEqual(replies(null), ["reply:final::final"]);
  messages.splice(301, 0, { id: "next", role: "user", text: "another question" });
  assert.deepEqual(replies(0), ["reply:draft::draft"]);
});
