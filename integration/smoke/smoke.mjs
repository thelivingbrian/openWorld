// A tiny client for driving a running preview over its real WebSocket.
// No dependencies (Node 22+: global fetch and WebSocket).
//
//   import { connect } from './smoke.mjs'
//   const bloop = await connect('http://127.0.0.1:4445', { team: 'sky-blue', player: 'smoke' })
//   await bloop.walk('wwww'); await bloop.waitForMenu(/Transit board/); bloop.close()
//
// It reads what a player would: the bottom text, the open menu (name, text,
// link labels), the HUD money and zone label, and the private focus position.

const sleep = ms => new Promise(resolve => setTimeout(resolve, ms))
const text = html => html.replace(/<[^>]*>/g, ' ').replace(/&nbsp;/g, ' ').replace(/&gt;/g, '>').replace(/&amp;/g, '&').replace(/&#39;/g, "'").replace(/&middot;|·/g, '·').replace(/\s+/g, ' ').trim()

export async function connect(base, query = {}) {
  const url = new URL(base)
  for (const [key, value] of Object.entries(query)) url.searchParams.set(key, value)
  const page = await (await fetch(url)).text()
  const token = /id="token"[^>]*value="([0-9a-f]+)"/.exec(page)?.[1]
  if (!token) throw new Error('no login token in page')
  const socket = new WebSocket(new URL('/screen', base).href.replace(/^http/, 'ws'))
  const state = { bottom: '', menu: null, money: null, zone: '', focus: null, log: [] }
  socket.addEventListener('message', event => {
    const html = String(event.data)
    for (const m of html.matchAll(/<div id="bottom_text">([\s\S]*?)<\/div>/g)) {
      const said = text(m[1]).replace(/^>\s*/, '')
      if (said) { state.bottom = said; state.log.push(said) }
    }
    const menu = /<input id="menu_name" type="hidden" name="menuName" value="([^"]*)"/.exec(html)
    if (menu) {
      const info = /<div id="modal_information">([\s\S]*?)<\/div>\s*<div id="modal_options">/.exec(html)?.[1] ?? ''
      const links = [...html.matchAll(/<a id="menulink_[^"]*"[^>]*>([\s\S]*?)<\/a>/g)].map(l => text(l[1]))
      state.menu = { name: menu[1], text: text(info), html: info, links }
    } else if (/<div id="modal_background">\s*<\/div>/.test(html)) {
      state.menu = null
    }
    const money = /<span id="money"[^>]*>\$ (-?\d+)<\/span>/.exec(html)
    if (money) state.money = Number(money[1])
    const zone = /<span class="zone-label">([^<]*)<\/span>/.exec(html)
    if (zone) state.zone = text(zone[1])
    const focus = /\[~ id="focus" y="(\d+)" x="(\d+)"/.exec(html)
    if (focus) state.focus = { y: Number(focus[1]), x: Number(focus[2]) }
  })
  await new Promise((resolve, reject) => { socket.onopen = resolve; socket.onerror = reject })
  socket.send(JSON.stringify({ token }))

  const client = {
    state,
    send: event => socket.send(JSON.stringify(event)),
    // Presses one key per character (w a s d), spaced past the server's
    // 40 ms input throttle.
    async walk(keys, gap = 70) {
      for (const key of keys) { client.send({ eventname: key }); await sleep(gap) }
      await sleep(150)
    },
    async waitFor(predicate, label, ms = 4000) {
      const deadline = Date.now() + ms
      while (Date.now() < deadline) {
        if (predicate(state)) return state
        await sleep(40)
      }
      throw new Error(`timed out waiting for ${label}; last text "${state.bottom}", menu ${JSON.stringify(state.menu?.links)}`)
    },
    waitForMenu: (pattern, ms) => client.waitFor(s => s.menu && pattern.test(s.menu.text + ' ' + s.menu.links.join(' ')), `menu ${pattern}`, ms),
    async click(pattern) {
      const menu = state.menu
      const index = menu?.links.findIndex(link => pattern.test(link)) ?? -1
      if (index < 0) throw new Error(`no menu link ${pattern} in ${JSON.stringify(menu?.links)}`)
      client.send({ eventname: 'menuClick', menuName: menu.name, arg0: String(index) })
      await sleep(250)
    },
    async closeMenu() { client.send({ eventname: 'menuOff' }); await sleep(150); state.menu = null },
    async openMenu() { client.send({ eventname: 'menuOn' }); await client.waitFor(s => s.menu?.name === 'pause', 'pause menu') },
    close() { socket.close() },
  }
  await client.waitFor(s => s.money !== null, 'the HUD')
  return client
}
