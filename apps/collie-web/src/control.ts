import { h, ref } from 'vue'
import type { Detail, Input, Schema } from './api.ts'
import { field, form, select, value } from './forms.ts'

type Control = Input<'controlTicket'>
type Action = Control['action']
type Space = Schema['Workspace']
const labels = {
  assign: '指派', takeover: '人工接手', return_ai: '交回 AI', analyze: '開始分析', pause: '暫停',
  approve: '核准方案', reject: '退回方案', close: '結案', reopen: '重開', cancel: '取消工單', reconcile: '對帳',
}

export function actions(item: Detail, space: Space, board: Schema['Workbench']) {
  const staff = space.roles.includes('developer') || space.roles.includes('workspace_admin')
  return (item.allowedActions ?? []).filter(action => {
    if (action === 'approve' || action === 'reject') return space.roles.includes('reviewer')
    if (!staff || !Object.hasOwn(labels, action)) return false
    if ((action === 'close' || action === 'reopen') && item.sourceKind !== 'builtin') return false
    if ((action === 'analyze' || action === 'return_ai') && !board.aiConfigured) return false
    if (action === 'assign' || action === 'takeover' || action === 'analyze') return board.capabilities.includes(action)
    return true
  })
}

export function controlBody(action: Exclude<Action, 'approve' | 'reject'>, data: FormData): Control {
  const reason = value(data, 'reason')
  switch (action) {
    case 'assign': return { action, userId: value(data, 'userId') }
    case 'close': case 'reopen': case 'cancel': case 'reconcile': return { action, reason }
    default: return { action }
  }
}

const required = { pattern: '.*\\S.*' }
export const uuid = { pattern: '[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}', placeholder: 'UUID' }
export function useControl() {
  const selected = ref<Action | 'stop'>()
  function dialog(item: Detail, submit: (body: Control) => void, stop: (reason: string) => void, taskId?: string,
    snapshot?: { planId: string, planRevision: string, policyRevision: string }) {
    const action = selected.value
    if (!action) return
    const review = action === 'approve' || action === 'reject'
    const label = action === 'stop' ? '取消任務' : labels[action]
    const dismiss = () => { selected.value = undefined }
    return h('dialog', { 'aria-label': label, onCancel: dismiss,
      onVnodeMounted: node => {
        const modal = node.el as HTMLDialogElement
        // WebKit 點擊按鈕時不會自動聚焦，先讓 showModal 記住決策列的觸發按鈕。
        if (review) {
          const buttons = modal.previousElementSibling?.querySelectorAll('button')
          Array.from(buttons ?? []).find(button => button.textContent === label)?.focus({ preventScroll: true })
        }
        modal.showModal()
      },
      onVnodeBeforeUnmount: node => (node.el as HTMLDialogElement).close() }, [
      form(false, data => {
        dismiss()
        if (action === 'stop') stop(value(data, 'reason'))
        else if (review) {
          if (snapshot) submit({ action, ...snapshot, reason: value(data, 'reason') })
        } else submit(controlBody(action, data))
      }, [
        h('h2', label + ' · ' + item.displayKey),
        h('p', action === 'stop' ? '任務 ' + taskId : item.summary + ' · 版本 ' + item.version),
        action === 'assign' && [h('p', '指派不會停止 AI。'), field('受派人 ID', 'userId', uuid)],
        ['takeover', 'close', 'cancel', 'stop'].includes(action) && h('p', '將封鎖舊工作寫入。請追蹤任務狀態確認是否已停止。'),
        action === 'return_ai' && h('p', '交回後將重新檢查來源、輸入與政策。'),
        review && [field('方案 ID', 'planId', { readonly: true, value: snapshot?.planId }), field('方案版本', 'planRevision', { readonly: true, value: snapshot?.planRevision }),
          field('政策版本', 'policyRevision', { readonly: true, value: snapshot?.policyRevision })],
        (review || ['close', 'reopen', 'cancel', 'reconcile', 'stop'].includes(action)) && field('原因', 'reason', required),
        h('div', { class: 'row' }, [h('button', { type: 'button', onClick: dismiss, autofocus: true }, '返回'),
          h('button', { class: 'primary' }, '確認' + label)]),
      ]),
    ])
  }
  return { selected, dialog, labels }
}

export function canAccept(item: Detail, space: Space, userId: string) {
  if (!space.roles.includes('reporter') || !item.status || ['closed', 'cancelled'].includes(item.status)) return false
  // External references can be opaque. Reporter-only lists are scoped to the caller's own tickets.
  return item.reporterRef === userId ||
    (space.roles.length === 1 && !!item.sourceKind && item.sourceKind !== 'builtin')
}

export function acceptance(busy: boolean, send: (body: Input<'acceptTicket'>) => void) {
  return form(busy, data => {
    const comment = value(data, 'comment')
    send({ outcome: value(data, 'outcome') as Input<'acceptTicket'>['outcome'], ...(comment && { comment }) })
  }, [
    select('驗收結果', 'outcome', [['', '請選擇'], ['resolved', '已解決，申請結案'],
      ['unresolved', '尚未解決'], ['help', '需要協助']], { required: true }),
    field('驗收留言（選填）', 'comment', { required: false }, true), h('button', '送出驗收'),
  ])
}
