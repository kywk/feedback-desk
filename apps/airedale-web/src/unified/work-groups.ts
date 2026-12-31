import type { Board, BoardCard } from './work-data.ts'

export type GroupMode = 'node' | 'state' | 'owner' | 'flat'
type Group = { key: string; value: string; lane?: Board['columns'][number]; items: BoardCard[] }

const priorities = new Map([['P0', 0], ['critical', 0], ['P1', 1], ['high', 1], ['P3', 3], ['low', 3]])
const rank = (card: BoardCard) => priorities.get(card.priority) ?? 2
const compare = (a: string, b: string) => a < b ? -1 : a > b ? 1 : 0

function compareStart(a?: string | null, b?: string | null) {
  if (!a || !b) return Number(!a) - Number(!b)
  // Date.parse normalizes offsets but drops sub-millisecond precision.
  const fraction = (value: string) => value.match(/\.(\d+)/)?.[1].replace(/0+$/, '') ?? ''
  return Date.parse(a) - Date.parse(b) || compare(fraction(a), fraction(b))
}

// readBoard already orders each lane. Merge across lanes only for the strict flat list.
function compareResponsibility(a: BoardCard, b: BoardCard) {
  return rank(a) - rank(b) || compareStart(a.responsibility?.waitingSince, b.responsibility?.waitingSince) ||
    compare(a.workspaceId, b.workspaceId) || compare(a.current.workItemId, b.current.workItemId)
}

export function groupBoard(board: Board, mode: GroupMode, strict: boolean): Group[] {
  if (mode === 'node') {
    return board.columns.map(lane => ({
      key: JSON.stringify([mode, lane.nodeId, [...lane.versionIds].sort()]),
      value: lane.name, lane, items: lane.cards,
    }))
  }
  if (mode === 'flat') {
    const items = board.columns.flatMap(lane => lane.cards)
    if (strict) items.sort(compareResponsibility)
    return [{ key: mode, value: '', items }]
  }

  const groups = new Map<string, Group>()
  for (const lane of board.columns) {
    for (const item of lane.cards) {
      const value = mode === 'state' ? item.state : item.assignee ?? ''
      let group = groups.get(value)
      if (!group) {
        group = { key: mode + ':' + value, value, items: [] }
        groups.set(value, group)
      }
      group.items.push(item)
    }
  }
  return [...groups.values()]
}
