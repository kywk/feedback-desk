import type { Board, Item } from './work-data.ts'

export type GroupMode = 'node' | 'state' | 'owner' | 'flat'
type Group = { key: string; value: string; lane?: Board['columns'][number]; items: Item[] }

export function groupBoard(board: Board, mode: GroupMode): Group[] {
  if (mode === 'node') {
    return board.columns.map(lane => ({
      key: JSON.stringify([mode, lane.nodeId, [...lane.versionIds].sort()]),
      value: lane.name, lane, items: lane.cards,
    }))
  }
  if (mode === 'flat') {
    return [{ key: mode, value: '', items: board.columns.flatMap(lane => lane.cards) }]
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
