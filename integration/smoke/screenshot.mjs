// Real-time screenshots of preview pages through Chrome's DevTools protocol.
//   node integration/smoke/screenshot.mjs out-dir name=query[#script] [...]
// e.g. node integration/smoke/screenshot.mjs /tmp/shots central="at=transit-central:0-0:16:21"
// Each page waits WAIT_MS (default 2500) of real time so the socket, viewport
// negotiation and HUD settle. CHROME and BASE override the defaults.
import { spawn } from 'node:child_process'
import { mkdirSync, mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const chrome = process.env.CHROME ?? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
const base = process.env.BASE ?? 'http://127.0.0.1:4445'
const wait = Number(process.env.WAIT_MS ?? 2500)
const [out, ...pages] = process.argv.slice(2)
if (!out || pages.length === 0) throw new Error('usage: screenshot.mjs out-dir name=query ...')
mkdirSync(out, { recursive: true })

const port = 9300 + Math.floor(Math.random() * 500)
const browser = spawn(chrome, ['--headless=new', '--disable-gpu', '--hide-scrollbars', `--remote-debugging-port=${port}`,
  `--user-data-dir=${mkdtempSync(join(tmpdir(), 'bloop-shots-'))}`, '--window-size=1280,900', 'about:blank'], { stdio: 'ignore' })
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms))
let target
for (let i = 0; i < 50 && !target; i++) {
  try { target = (await (await fetch(`http://127.0.0.1:${port}/json/list`)).json()).find(t => t.type === 'page') } catch { await sleep(100) }
}
const socket = new WebSocket(target.webSocketDebuggerUrl)
await new Promise(resolve => { socket.onopen = resolve })
let id = 0
const pending = new Map()
socket.onmessage = event => {
  const message = JSON.parse(event.data)
  if (pending.has(message.id)) { pending.get(message.id)(message.result); pending.delete(message.id) }
}
const call = (method, params = {}) => new Promise(resolve => { pending.set(++id, resolve); socket.send(JSON.stringify({ id, method, params })) })
await call('Emulation.setDeviceMetricsOverride', { width: 1280, height: 900, deviceScaleFactor: 1, mobile: false })
// name=query[#script]: an optional script runs in the page after loading
// (e.g. opening a menu), followed by another short wait.
for (const page of pages) {
  const [name, ...rest] = page.split('=')
  const [query, script] = rest.join('=').split('#')
  await call('Page.navigate', { url: `${base}/?${query}` })
  await sleep(wait)
  if (script) {
    await call('Runtime.evaluate', { expression: script, awaitPromise: true })
    await sleep(1200)
  }
  const { data } = await call('Page.captureScreenshot', { format: 'png' })
  writeFileSync(join(out, `${name}.png`), Buffer.from(data, 'base64'))
  console.log(`${name}.png`)
}
socket.close()
browser.kill()
