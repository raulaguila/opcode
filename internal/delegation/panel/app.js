'use strict'
const el = id => document.getElementById(id)
const show = (id, value) => { el(id).textContent = value }
const fail = err => show('message', err.message)
let generation = 0
let token = '', selected = '', data, current, pending = false
async function api(path, body) {
  const headers = {Authorization: 'Bearer ' + token}
  if (body) headers['Content-Type'] = 'application/json'
  const r = await fetch('/api/' + path, {headers, method: body ? 'POST' : 'GET', body: JSON.stringify(body)})
  if (!r.ok) throw new Error(r.status === 401 ? 'Confira o token do operador.' : await r.text())
  return r.json()
}
function options(id, items, first, value = el(id).value) {
  el(id).replaceChildren(new Option(first, ''), ...items.map(x => new Option(x, x)))
  el(id).value = items.includes(value) ? value : ''
}
function button(id, label, fn) {
  const b = document.createElement('button')
  b.textContent = label
  b.onclick = () => Promise.resolve().then(fn).catch(fail)
  el(id).append(b)
  return b
}
function visible(t) {
  return (!el('project').value || el('project').value === t.project) &&
    (!el('client').value || el('client').value === t.client)
}
function clearDetail(title = '') {
  generation++
  current = ''
  show('actions', ''); show('diff', ''); show('summary', ''); show('title', title)
}
function list() {
  show('list', '')
  const rows = data.tasks.filter(visible)
  if (!rows.some(t => t.task_id === selected)) {
    selected = ''
    clearDetail()
  }
  for (const t of rows) {
    const b = button('list', t.project+'  ·  '+t.state+'\n'+t.task_id.slice(0,8)+'  /  '+(t.client||'—')+'  /  R'+t.round,
      () => { if (visible(t)) { selected = t.task_id; current = ''; list(); return detail(t) } })
    if (selected === t.task_id) b.className = 'selected'
  }
}
async function action(body) {
  await api('action', body)
  show('message', 'Ação registrada.')
  current = ''
  await refresh()
}
async function detail(item) {
  const id = item.task_id
  if (current === item.updated) return
  clearDetail('Carregando…')
  const ticket = generation
  const active = () => ticket === generation && selected === id && visible(item)
  const t = await api('task?id='+id)
  if (!active()) return
  let diff = '', revision = t.revision, offset = 0
  if (t.state === 'interrupted') {
    const paused = await api('inspect?id='+id)
    diff = paused.diff || ''
    revision = paused.revision
  } else if (revision) {
    do {
      const page = await api('diff?id='+id+'&offset='+offset)
      if (!active()) return
      if (page.revision !== revision) throw new Error('Revisão mudou. Atualizando…')
      diff += page.text
      offset = page.next_offset
    } while (offset)
  }
  if (!active() || t.task_id !== id || !visible(t)) return
  current = t.updated
  show('title', t.request.objective)
  show('summary', JSON.stringify(t, null, 2))
  show('diff', diff)
  show('actions', '')
  const add = (verb, label, hash) => button('actions', label, () => {
    if (active() && confirm(label+'?\n'+t.project+' / '+id+'\n'+(hash||''))) return action({id, action:verb, revision:hash})
  })
  if (['queued','running'].includes(t.state)) add('cancel','Cancelar tarefa')
  if (t.state === 'interrupted') add('resume','Retomar nesta revisão',revision)
  if (data.projects.find(p => p.project === t.project)?.publish) {
    if (t.state === 'review') add('commit','Autorizar commit',revision)
    if (t.state === 'committed') add('push','Autorizar push',t.commit)
  }
}
async function refresh() {
  if (pending || !token) return
  pending = true
  try {
    data = await api('status')
    el('home').hidden = false; el('login').hidden = true
    show('queue', data.active+' em curso ou na fila\n'+data.projects.length+' projeto(s)')
    show('machine', 'Carga de CPU  '+data.load.slice(0,3).join(' / ')+'\n'+data.memory.join('\n')+'\nGPU  '+(data.gpu||'indisponível'))
    show('models', data.models?.map(m => m.name).join('\n') || 'Sem modelos ou indisponível')
    show('events', (data.events||[]).map(t => [t.updated,t.project,t.task_id,t.state].join('  ')).reverse().join('\n'))
    show('unavailable', data.unavailable_tasks?.length ? 'Tarefas indisponíveis. Verifique o armazenamento. ' + data.unavailable_tasks.join(', ') : '')
    options('model',data.profiles,'Automático',data.preferred)
    options('project',data.projects.map(p => p.project),'Todos')
    options('client',[...new Set(data.tasks.map(t => t.client).filter(Boolean))],'Todos')
    list()
    const task = data.tasks.find(t => t.task_id === selected)
    if (task) await detail(task)
  } finally { pending = false }
}
el('client').onchange = el('project').onchange = list
el('model').onchange = () => action({action:'model',profile:el('model').value}).catch(fail)
el('logout').onclick = () => location.reload()
el('login').onsubmit = e => {
  e.preventDefault()
  token = el('token').value; el('token').value = ''; show('message', '')
  refresh().catch(err => { token = ''; fail(err) })
}
setInterval(() => refresh().catch(fail), 3500)
