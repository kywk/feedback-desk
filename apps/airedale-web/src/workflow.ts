import { h, nextTick, shallowRef } from 'vue'
import { ApiError, type Action, type Case, type Decision, type Member, type Project, type Ticket } from './api.ts'
import { button, date } from './tickets.ts'

const labels = {
  claim: '認領', assign: '指派', handoff: '交接', takeover: '人工接手', release: '交回',
  request_confirmation: '請求驗收', resolved: '通過', unresolved: '退回', help: '請求協助',
  handoffs: '交接紀錄', acceptances: '驗收紀錄', delete: '刪單',
}
type Choice = keyof typeof labels
type Roles = NonNullable<Project['roles']>

export function choices(ticket: Ticket, roles: Roles, single: boolean, userId?: string): Choice[] {
  const team = !single && roles.some(r => r !== 'reporter')
  const actions: Choice[] = []
  const status = ticket.status ?? ticket.sourceState
  if (['open', 'reopened', 'in_progress', 'waiting'].includes(status)) {
    if (team && (roles.includes('developer') || roles.includes('workspace_admin'))) {
      if (!ticket.assigneeId) actions.push('claim')
      actions.push('assign', 'handoff')
      if (ticket.control === 'manual_takeover') actions.push('release')
      else if (ticket.control === 'active') actions.push('takeover')
      actions.push('request_confirmation')
    }
    if (single || (userId && ticket.reporterRef === userId)) {
      actions.push('resolved')
      if (status === 'waiting') actions.push('unresolved', 'help')
    }
  }
  if (team) actions.push('handoffs')
  actions.push('acceptances')
  if (!single && roles.includes('workspace_admin')) actions.push('delete')
  return actions
}

type Popup = { current: Case, choice: Choice, trigger?: HTMLElement, members?: Member[], history?: string[] }
export function workflow(run: (task: () => Promise<void>) => void,
  access: (ticket: Ticket) => Choice[], resolve: (ticket: Ticket) => Promise<Case>,
  refresh: (current: Case, accepted: boolean) => Promise<void>,
  deleted: (ticket: Ticket) => void) {
  const popup = shallowRef<Popup>()
  // Direct completion has no dialog to retain the operation key after a lost response.
  const retries = new WeakMap<Ticket, Case>()
  let generation = 0
  function clear() {
    generation++
    const target = popup.value?.trigger
    popup.value = undefined
    if (target) nextTick(() => { if (target.isConnected) target.focus() })
  }
  async function write(current: Case, input: Action | Decision) {
    const before = generation
    await current.perform(input)
    if (before !== generation) return
    clear()
    await refresh(current, 'outcome' in input)
  }
  function start(ticket: Ticket, choice: Choice, trigger?: HTMLElement) {
    run(async () => {
      const before = generation
      const current = retries.get(ticket) ?? await resolve(ticket)
      if (before !== generation) return
      if (current.data.version !== ticket.version || !access(current.data).includes(choice)) throw new ApiError(412)
      if (choice === 'resolved') {
        retries.set(ticket, current)
        await write(current, { outcome: choice })
        retries.delete(ticket)
        return
      }
      const state: Popup = { current, choice, trigger }
      if (choice === 'assign' || choice === 'handoff') state.members = await current.members()
      if (choice === 'handoffs') state.history = (await current.handoffs()).map(item =>
        [date(item.occurredAt), item.authorName, item.assigneeId && '交給 ' + item.assigneeId, item.body].filter(Boolean).join('\n'))
      if (choice === 'acceptances') state.history = (await current.acceptances()).map(item =>
        [date(item.occurredAt), labels[item.outcome], item.comment].filter(Boolean).join('\n'))
      if (before === generation) popup.value = state
    })
  }
  function controls(ticket: Ticket) {
    return h('div', { class: 'workflow', role: 'group', 'aria-label': ticket.displayKey + ' 案件操作' },
      access(ticket).map(choice => button(
        choice === 'resolved' && (ticket.status ?? ticket.sourceState) !== 'waiting' ? '完成' : labels[choice],
        event => start(ticket, choice, event?.currentTarget as HTMLElement),
        choice === 'request_confirmation' || choice === 'resolved')))
  }
  function dialog(error: string) {
    if (!popup.value) return
    const { current, choice, members, history } = popup.value
    const title = labels[choice] + ' · ' + current.data.displayKey
    const request = choice === 'request_confirmation'
    const message = request || choice === 'handoff'
    const feedback = choice === 'unresolved' || choice === 'help'
    function submit(event: Event) {
      event.preventDefault()
      const form = new FormData(event.target as HTMLFormElement)
      const body = String(form.get('body') ?? '')
      const assigneeId = String(form.get('member') ?? '')
      if (popup.value?.current !== current || popup.value.choice !== choice) return
      if ((message && !body.trim()) || (members && !members.some(m => m.memberId === assigneeId))) return
      if (choice === 'delete') {
        run(async () => {
          await current.deleteTicket()
          if (popup.value?.current !== current) return
          clear()
          deleted(current.data)
        })
        return
      }
      let input: Action | Decision
      switch (choice) {
        case 'assign': input = { action: choice, assigneeId }; break
        case 'handoff': input = { action: choice, assigneeId, body }; break
        case 'request_confirmation': input = { action: choice, body }; break
        case 'unresolved': case 'help': input = { outcome: choice, comment: body.trim() ? body : undefined }; break
        case 'claim': case 'takeover': case 'release': input = { action: choice }; break
        default: return
      }
      run(() => write(current, input))
    }
    return h('dialog', {
      'aria-label': title, class: 'workflow-dialog',
      onVnodeMounted: node => (node.el as HTMLDialogElement).showModal(),
      onKeydown: (e: KeyboardEvent) => { if (e.key === 'Escape') e.stopPropagation() },
      onCancel: (e: Event) => { e.preventDefault(); if (!(e.target as Element).closest('fieldset:disabled')) clear() },
      onVnodeBeforeUnmount: node => (node.el as HTMLDialogElement).close(),
    }, [
      h('h2', title), h('strong', current.data.summary),
      history ? [
        history.length ? history.map(text => h('p', { class: 'entry original' }, text)) : h('p', '尚無紀錄。'),
        button('關閉', clear),
      ] : h('form', { onSubmit: submit }, [
        h('p', choice === 'delete' ? '確定要刪除此案件嗎？刪除後將無法再從清單或看板查看。' :
          request ? '留言會公開給客戶，案件將等待客戶驗收。' :
          choice === 'takeover' ? '接手後會停止原有的自動寫入。' :
          choice === 'release' ? '交回後將解除人工接手。' :
          choice === 'unresolved' ? '退回後將重開此案。' :
          choice === 'help' ? '此案將轉請人工協助。' : '變更負責人不會改變人工接手狀態。'),
        members && h('label', ['負責人', h('select', { name: 'member', required: true }, [
          h('option', { value: '' }, members.length ? '請選擇成員' : '沒有可指派的成員'),
          ...members.map(m => h('option', { value: m.memberId }, m.displayName)),
        ])]),
        (message || feedback) && h('label', [
          request ? '公開確認留言' : feedback ? '補充說明（選填）' : '交接註記（僅團隊可見）',
          h('textarea', { name: 'body', rows: 4, required: message,
            onInput: (e: Event) => {
              const field = e.target as HTMLTextAreaElement
              field.setCustomValidity(message && !field.value.trim() ? '請輸入內容' : '')
            },
          }, request ? '已完成處理，請協助驗收。如仍有問題，請退回並說明情況。' : ''),
        ]),
        error && h('p', { class: 'error', role: 'alert' }, error),
        h('div', { class: 'tools' }, [button('取消', clear),
          h('button', { class: 'primary', type: 'submit', disabled: members?.length === 0 }, '確認' + labels[choice])]),
      ]),
    ])
  }
  return { controls, dialog, clear }
}
