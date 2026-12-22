import type { Detail, Schema } from '../api.ts'

type Space = Schema['Workspace']

export function workspacePermissions(space?: Space) {
  const roles = space?.roles ?? []
  const manager = roles.includes('workspace_admin')
  const developer = roles.includes('developer')
  const reviewer = roles.includes('reviewer')
  const engineer = developer || manager
  const internal = engineer || reviewer
  return {
    manager, engineer, reviewer, internal,
    reporter: roles.includes('reporter'),
    trackTeam: internal || roles.includes('viewer'),
    cancelTask: developer,
    report: roles.some(role => role !== 'viewer'),
  }
}

type SupplementTicket = Pick<Detail, 'status' | 'sourceKind' | 'sourceState' | 'control'>

export function supplementBlock(board: Schema['Workbench'], space: Space, item: SupplementTicket) {
  if (!board.capabilities.includes('comment') &&
      !(workspacePermissions(space).reporter && board.capabilities.includes('report'))) {
    return '目前沒有公開補件權限。'
  }
  const external = item.sourceKind !== 'builtin'
  if (!item.status || ['closed', 'cancelled'].includes(item.status) ||
      (external && ['closed', 'cancelled'].includes(item.sourceState))) {
    return '目前工單狀態不允許公開補件。'
  }
  if (external && item.control === 'manual_takeover') {
    return '此件外部工單已由人工接手，暫時無法公開補件。'
  }
  if (item.control !== 'active' &&
      (external || !['paused', 'blocked', 'manual_takeover'].includes(item.control))) {
    return '目前控制狀態不允許公開補件。'
  }
}
