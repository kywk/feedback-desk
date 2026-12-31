import test from 'node:test'
import assert from 'node:assert/strict'
import { ticketBoard } from './src/unified/ticket-view.ts'

test('工單看板保留欄內順序、公開進度與結案優先規則，不更動原清單', () => {
  const rows = [
    { progress: 'waiting_input' }, { publicProgress: { stage: 'received' } },
    { progress: 'waiting_input', sourceState: 'closed' }, { progress: 'analysis' },
    { publicProgress: { stage: 'waiting_confirmation' } }, { status: 'cancelled' },
  ]
  const original = structuredClone(rows)
  const board = ticketBoard(rows, row => rows.indexOf(row))
  assert.deepEqual(board.children.map(lane => lane.children[1].children), [[1], [3], [0, 4], [2, 5]])
  assert.deepEqual(rows, original)
  const empty = ticketBoard([], assert.fail)
  assert.deepEqual(empty.children.map(lane => lane.children[1].type), ['p', 'p', 'p', 'p'])
})
