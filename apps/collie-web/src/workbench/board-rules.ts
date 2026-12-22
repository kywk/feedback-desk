import type { Detail, Schema } from '../api.ts'
import { actions, canAccept } from '../control.ts'
import { workspacePermissions } from './permissions.ts'

export type Ticket = Schema['TicketSummary'] & { control?: string, progress?: string }
export type QueueTab = 'all' | 'hitl' | 'ai' | 'manual' | 'resolved'
export type BoardColumnId = 'triage' | 'ai' | 'human' | 'done'

interface BoardColumn {
  id: BoardColumnId
  title: string
  hint: string
}

export const boardColumns: BoardColumn[] = [
  { id: 'triage', title: '新進／待分診', hint: '尚未啟動分析或剛重開的工單' },
  { id: 'ai', title: 'AI 協作／分析中', hint: 'AI 代理分析、提案或等待審查' },
  { id: 'human', title: '人工接手／暫停', hint: '已封鎖 AI 舊寫入或暫停自動化' },
  { id: 'done', title: '已解決／已結案', hint: '已完成修復驗證、待驗收或已結案' },
]

export function columnOf(ticket: Ticket | Detail, aiConfigured = true): BoardColumnId {
  if (ticket.status === 'resolved' || ticket.status === 'closed' || ticket.status === 'cancelled') return 'done'
  if (ticket.control === 'manual_takeover' || ticket.control === 'paused' || ticket.control === 'blocked') return 'human'
  if (aiConfigured && ticket.control === 'active' && (ticket.status === 'in_progress' || ticket.status === 'waiting')) return 'ai'
  return 'triage'
}

export type MoveIntent = {
  ticket: Ticket
  from: BoardColumnId
  to: BoardColumnId
}

export function matchesQueue(ticket: Ticket, tab: QueueTab) {
  if (tab === 'all') return true
  if (tab === 'hitl') return (ticket.progress === 'approval' || ticket.progress?.includes('審查') || ticket.progress?.includes('核准') || ticket.status === 'waiting')
  if (tab === 'ai') return ticket.control === 'active' && !['resolved', 'closed', 'cancelled'].includes(ticket.status)
  if (tab === 'manual') return ticket.control === 'manual_takeover' || ticket.control === 'paused'
  if (tab === 'resolved') return ticket.status === 'resolved' || ticket.status === 'closed'
  return true
}

export function moveActionChoices(intent: MoveIntent, space: Schema['Workspace'], aiConfigured = true): { options: [string, string][], needsReason: boolean, note: string } {
  const { ticket, from, to } = intent
  const isBuiltin = ticket.sourceKind === 'builtin'
  if (to === 'human') {
    return {
      options: [
        ['takeover', '人工接手（封鎖舊 AI 寫入）'],
        ['pause', '暫停自動化流程'],
      ],
      needsReason: true,
      note: '移入人工接手／暫停後，將封鎖舊有 AI 工作寫入，請說明接手或暫停原因。',
    }
  }
  if (to === 'ai') {
    return {
      options: from === 'human'
        ? [['return_ai', '交回 AI 繼續協作'], ['analyze', '交回並立即啟動分析']]
        : [['analyze', '啟動 AI 分析與評估'], ['return_ai', '交回 AI 協作']],
      needsReason: false,
      note: '交由 AI 處理前將重新檢查來源修訂、輸入與分析政策。',
    }
  }
  if (to === 'done') {
    if (isBuiltin) {
      return {
        options: [
          ['close', '直接結案（內建工單）'],
          ...(workspacePermissions(space).reporter && ticket.progress === 'acceptance' ? [['accept_resolved', '以報案人身分驗收通過並結案'] as [string, string]] : []),
        ],
        needsReason: true,
        note: '結案將停止後續自動化作業，請填寫結案原因或驗收說明。',
      }
    }
    return {
      options: [['reconcile', '立即與外部來源對帳（外部單須由原單關單）']],
      needsReason: true,
      note: '外部來源工單無法由 Collie 直接結案，可先送出對帳以同步原單最新狀態。',
    }
  }
  // to === 'triage'
  if (from === 'done' && isBuiltin) {
    return {
      options: [['reopen', '重開工單並排回待分診']],
      needsReason: true,
      note: '重開已結案工單須留存原因，供稽核與後續追蹤。',
    }
  }
  return {
    options: [
      ['reconcile', '對帳並重整狀態'],
      ...(aiConfigured && ticket.control !== 'manual_takeover' ? [['return_ai', '交回待分診佇列'] as [string, string]] : []),
    ],
    needsReason: true,
    note: '請填寫調整狀態的原因，系統將取得最新強版本後執行。',
  }
}


export function moveAllowed(intent: MoveIntent, chosen: string, item: Detail,
  space: Schema['Workspace'], board: Schema['Workbench'], userId: string) {
  if (item.sourceKind !== intent.ticket.sourceKind || columnOf(item, board.aiConfigured) !== intent.from) return false
  if (item.control === 'manual_takeover' && ['analyze', 'return_ai'].includes(chosen)) return false
  return chosen === 'accept_resolved'
    ? canAccept(item, space, userId)
    : actions(item, space, board).some(action => action === chosen)
}
