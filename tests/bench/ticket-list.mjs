// Run with the same Node and Vue versions on both revisions. No DOM or network.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { collection, date as airedaleDate } from '../../apps/airedale-web/src/tickets.ts'
import { useTicketList } from '../../apps/collie-web/src/workbench/TicketList.ts'
import { date as collieDate } from '../../apps/collie-web/src/workbench/presentation.ts'

const require = createRequire(new URL('../../apps/collie-web/package.json', import.meta.url))
const { ref } = require('vue')
const { renderToString } = require('vue/server-renderer')
const dates = Array.from({ length: 1000 }, (_, i) => new Date(Date.UTC(2026, 11, 26, 0, i)).toISOString())
const items = dates.slice(0, 100).map((iso, i) => ({
  ticketId: 't' + i, summary: '訂單資料尚未更新', status: 'open', control: 'active',
  displayKey: 'WEB-' + i, category: '測試', updatedAt: iso, createdAt: iso,
}))
const list = useTicketList({
  board: ref({ aiConfigured: true, capabilities: [] }), filters: ref({}), sources: ref([]),
  busy: ref(false), pendingMove: ref(), engineer: false, source: () => '內建', viewMode: ref('list'),
})

async function measure(name, run) {
  const samples = []
  for (let i = 0; i < 13; i++) {
    const start = performance.now()
    const result = await run()
    const elapsed = performance.now() - start
    if (typeof result === 'string') assert.equal(result.split(items[0].summary).length - 1, items.length)
    else assert.equal(result.length, dates.length)
    if (i >= 2) samples.push(elapsed)
  }
  samples.sort((a, b) => a - b)
  console.log(name, { medianMs: samples[5], minMs: samples[0], maxMs: samples[10] })
}

await measure('Airedale dates ×1000', () => dates.map(iso => airedaleDate(iso)))
await measure('Collie dates ×1000', () => dates.map(iso => collieDate(iso)))
await measure('Airedale rows ×100', () => renderToString(collection(items, false, () => {})))
await measure('Collie rows ×100', () => renderToString(list({ items })))
