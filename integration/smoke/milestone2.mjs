// End-to-end check of Milestone Two against a running preview:
//   cd server/main && go run . --preview [--mongo]
//   node integration/smoke/milestone2.mjs [http://127.0.0.1:4445]
// Walk paths follow the generated layout (tools/worlds/build_bloopworld.py).
import { connect } from './smoke.mjs'

const base = process.argv[2] ?? 'http://127.0.0.1:4445'
const player = `smoke-${Date.now() % 100000}`
let failures = 0
async function step(name, fn) {
  try { await fn(); console.log(`PASS ${name}`) } catch (error) { failures++; console.log(`FAIL ${name}: ${error.message}`) }
}
const expect = (ok, message) => { if (!ok) throw new Error(message) }

let bloop = await connect(base, { team: 'sky-blue', player, credits: 200 })
await step('a new miner starts in the colony shelter, safe', async () => {
  expect(/Mining colony · SAFE/.test(bloop.state.zone), `zone ${bloop.state.zone}`)
})
await step('the shelter transit board names Central Station and the fares', async () => {
  await bloop.walk('wwwwww')
  await bloop.waitForMenu(/Central Station/)
  expect(/Colony line to Central/.test(bloop.state.menu.text), bloop.state.menu.text)
  await bloop.closeMenu()
})
await step('the respawn office is a storefront you walk into', async () => {
  await bloop.walk('saaaaw') // (4,8) → (5,8) → (5,4) → office door (4,4)
  await bloop.waitForMenu(/Reprint at/)
  await bloop.closeMenu()
})
bloop.close()

bloop = await connect(base, { team: 'sky-blue', player: `${player}-t`, credits: 200, at: 'labor-mines:0-1:5:8' })
await step('cheap service: the drop-off booth sends you to Central Station instantly', async () => {
  await bloop.walk('w')
  await bloop.waitForMenu(/Travel to Central Station/)
  await bloop.click(/Travel to Central Station/)
  await bloop.waitFor(s => /Central Station · SAFE/.test(s.zone), 'arrival at Central Station')
  expect(bloop.state.money === 194, `money ${bloop.state.money}`)
})
await step('standard service checks you into a waiting room with nothing', async () => {
  await bloop.walk('w'.repeat(7) + 'd'.repeat(26) + 'w'.repeat(11)) // pad (23,8) → desk (5,34)
  await bloop.waitForMenu(/Continuity Transit/)
  await bloop.click(/Travel to Homeworld Terminal/)
  await bloop.waitFor(s => /Checked in/.test(s.bottom), 'check-in notice')
  expect(bloop.state.money === 0, `the waiting original should carry nothing, has ${bloop.state.money}`)
})
await step('the booth refuses until the procedure is done', async () => {
  await bloop.walk('wwwwwwww') // entry (12,8) → booth door (4,8)
  await bloop.waitForMenu(/Transfer booth/)
  await bloop.click(/Confirm transfer/)
  await bloop.waitForMenu(/complete the procedure/)
  await bloop.closeMenu()
})
bloop.close()
await step('reconnecting mid-wait resumes in the waiting room', async () => {
  bloop = await connect(base, { player: `${player}-t` })
  expect(/Central Station · SAFE/.test(bloop.state.zone) && bloop.state.money === 0, `zone ${bloop.state.zone} money ${bloop.state.money}`)
})
await step('take a number, sign, confirm: arrive at the Homeworld Terminal with your credits', async () => {
  // Booth door (4,8) → south to the entry row, then the kiosks at (10,4) and (10,12).
  await bloop.walk('ssssssss')
  await bloop.walk('aaaaww')
  await bloop.waitForMenu(/Your number is/)
  await bloop.click(/Take a number/)
  await bloop.closeMenu()
  await bloop.walk('s' + 'dddddddd' + 'w')
  await bloop.waitForMenu(/service agreement/i)
  await bloop.click(/^Sign$/)
  await bloop.closeMenu()
  await bloop.walk('wwww' + 'w' + 'aaaa' + 'w')
  await bloop.waitForMenu(/Transfer booth/)
  await bloop.click(/Confirm transfer/)
  await bloop.waitFor(s => /Homeworld Terminal · SAFE/.test(s.zone), 'arrival at the terminal')
  expect(bloop.state.money === 154, `money ${bloop.state.money}`)
})
await step('stats count two teleports; the map shows what was learned', async () => {
  await bloop.openMenu()
  await bloop.click(/^You$/)
  await bloop.waitForMenu(/Teleports: 2/)
  await bloop.click(/^Back$/)
  await bloop.waitFor(s => s.menu?.name === 'pause', 'pause menu')
  await bloop.click(/^Map$/)
  await bloop.waitForMenu(/Explored regions/)
  const map = bloop.state.menu
  expect(/Homeworld Terminal — visited · safe · you are here/.test(map.text), map.text)
  expect(/Central Station — visited/.test(map.text) && /Mining colony — visited/.test(map.text), map.text)
  expect(!/Aquatic Hotel Blue/.test(map.text), 'the hotel has not been heard of yet')
  await bloop.closeMenu()
})
bloop.close()
console.log(failures ? `${failures} step(s) failed` : 'All Milestone Two smoke steps passed')
process.exit(failures ? 1 : 0)
