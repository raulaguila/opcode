import { test } from "node:test"
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import vm from "node:vm"

test("a filter invalidates hidden actions and late detail responses", async () => {
  class Element {
    children = []
    value = ""
    set textContent(value) { this.text = value; this.children = [] }
    append(child) { this.children.push(child) }
  }
  const nodes = {}
  const get = id => nodes[id] ??= new Element()
  const tasks = ["alpha", "beta"].map((project, i) => ({
    project, client: "client"+i, task_id: project, request: { objective: project },
    updated: "1", round: 1, state: "running"
  }))
  let confirmations = 0
  const ctx = vm.createContext({
    document: { getElementById: get, createElement: () => new Element() },
    setInterval() {}, confirm() { confirmations++; return false }, tasks
  })
  vm.runInContext(readFileSync(new URL("./panel/app.js", import.meta.url), "utf8"),ctx)
  vm.runInContext("data = {tasks, projects: []}; api = async () => tasks[0]; list()",ctx)
  await get("list").children[0].onclick()
  const cancel = get("actions").children[0]
  assert.equal(get("title").text, "alpha")
  get("project").value = "beta"
  get("project").onchange()
  assert.equal(get("actions").children.length, 0)
  assert.equal(get("title").text, "")
  await cancel.onclick()
  assert.equal(confirmations, 0)
  get("project").value = ""
  get("project").onchange()
  let release
  ctx.delayed = new Promise(resolve => { release = resolve })
  vm.runInContext("api = () => delayed",ctx)
  const pending = get("list").children[0].onclick()
  await Promise.resolve()
  get("client").value = "client1"
  get("client").onchange()
  release(tasks[0])
  await pending
  assert.equal(get("title").text, "")
  assert.equal(get("actions").children.length, 0)
})
