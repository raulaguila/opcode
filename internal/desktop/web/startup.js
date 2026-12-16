"use strict";

// Load state after all screen handlers have been initialized.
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
