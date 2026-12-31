import { useRunDialog } from './run-dialog.ts'
import { pending, type Run } from './run-data.ts'
import { h, nextTick, reactive, ref, shallowRef } from 'vue'
import { ApiError, uuid, type Schema } from './api.ts'
import { button, field, select, time } from './controls.ts'
import { available, checking, draft, inspect, kinds, labels, modes, submit, targets,
  type Action, type DecisionOrigin, type Review, type Summary, type Target } from './decision-data.ts'
import { targetField } from './decision-fields.ts'
import { facts } from './layout.ts'
import { failure, incomplete, sameTicket, sameVersion } from './work-data.ts'
import type { PageContext } from './views.ts'

const steps = { check_stop: '查核停止與回收', wait: '等待處理', supply_evidence: '等待補件', correct: '建立修正工作',
  reevaluate: '依最新輸入重評', released: '已放行指定範圍', closed: '已結束' }
const urgency = { low: '低', normal: '一般', high: '高', critical: '緊急' }
const state = { pending: '待處理', checking: '停止待查', approved: '已核准', returned: '已退回', rejected: '已拒絕',
  invalidated: '已失效', resolved: '已解決' }
const who = (t: Target) => targets[t.type] + ('id' in t ? ' · ' + t.id : 'role' in t ? ' · ' + t.role : '')
export function summaryLine(s: Summary) {
  return [
    h('strong', [kinds[s.kind], urgency[s.urgency], state[s.state], s.overdue && '已逾期'].filter(Boolean).join(' · ')),
    h('small', '開立 ' + time(s.openedAt) + ' · 期限 ' + time(s.dueAt)),
    h('p', (s.scope === 'item' ? '單卡與相依項目' : '整單') + ' · 受阻 ' + s.blockedItemIds.length + ' 項'),
  ]
}
export function stopEvidence(stops: Schema['StopCheck'][]) {
  return stops.map(s => h('section', { class: 'ds-group' }, [
    h('h3', incomplete(s) ? '停止或釋放待查' : '已停止並完成對帳'),
    facts([['執行', s.runId], ['嘗試', s.attemptId], ['停止收據', s.stopReceiptId || '待查'],
      ['容量釋放收據', s.releaseReceiptId || '待查'], ['副作用對帳', s.reconciliationId || '待查']]),
  ]))
}

function mergedStops({ detail, card }: Review) {
  const stops = new Map<string, Schema['StopCheck']>()
  for (const stop of [...detail.stops, ...card?.item.detail?.stops ?? []]) {
    const key = stop.runId + '/' + stop.attemptId
    if (!stops.has(key) || incomplete(stop)) stops.set(key, stop)
  }
  return [...stops.values()]
}

export function decisionPanel(ctx: PageContext, signal: AbortSignal, failed: (e: unknown) => void,
  done: (message: string) => void, embedded = false) {
  const current = shallowRef<Review>(), selected = ref(''), saving = ref(false), error = ref('')
  const policyOpen = ref(false), expanded = ref(false), heading = ref<HTMLElement>(), runId = ref('')
  const drafts = new Map<string, { version: string; form: ReturnType<typeof draft> }>()
  let controller: AbortController | undefined
  let origin = '', scroll = 0
  const monitor = useRunDialog(ctx, signal, e => { clear(); failed(e) }, () => {
    const d = current.value?.detail
    runId.value = ''
    if (d) open(d.binding.ticket.ticketId, d.summary, false, 'back')
  })
  function leave() {
    monitor.clear()
    controller?.abort()
    current.value = undefined
    selected.value = runId.value = ''
  }
  function clear() {
    leave()
    origin = error.value = ''
    expanded.value = false
    drafts.clear()
  }
  signal.addEventListener('abort', clear, { once: true })
  async function open(ticketId: string, summary: DecisionOrigin, focus = true, navigation?: 'enter' | 'back', source?: Run) {
    if (saving.value || signal.aborted) return
    controller?.abort()
    controller = new AbortController()
    const active = AbortSignal.any([signal, controller.signal])
    const key = summary.ref.decisionId
    selected.value = key
    current.value = undefined
    expanded.value = !!navigation && expanded.value
    if (!navigation) policyOpen.value = false
    error.value = ''
    try {
      const review = await inspect(ctx, ticketId, summary, active)
      active.throwIfAborted()
      if (source) {
        review.runPending = pending(source) || !!source.stop && incomplete(source.stop)
        const b = review.detail.binding
        if (!sameTicket(b.ticket, source.context.ticket) || !sameVersion(b.current, source.context.current) ||
          summary.ref.round !== b.decision.round || summary.ref.revision !== b.decision.revision ||
          review.detail.summary.runId && review.detail.summary.runId !== source.reservation.runId) throw new ApiError(412)
      }
      const version = JSON.stringify([ctx.principal.userId, ctx.workspace.workspaceId, review.detail.binding, review.etag, review.card?.etag, checking(review)])
      if (drafts.get(key)?.version !== version || !['pending', 'checking'].includes(review.detail.summary.state)) {
        drafts.set(key, { version, form: reactive(draft()) })
        expanded.value = false
      }
      current.value = review
      await nextTick()
      if (active.aborted) return
      if (navigation === 'enter' && (review.detail.summary.runId === origin ||
        mergedStops(review).some(x => x.runId === origin))) {
        runId.value = origin
        const { ticket, current } = review.detail.binding
        monitor.open({ runId: origin, context: { ticket, current },
          attemptId: mergedStops(review).find(s => s.runId === origin)?.attemptId })
      } else if (navigation) {
        const target = heading.value?.parentElement?.querySelector<HTMLElement>('[data-run="' + origin + '"]') ?? heading.value
        target?.focus({ preventScroll: true })
        window.scrollTo(0, scroll)
      } else if (focus) heading.value?.focus()
    } catch (e) { if (!active.aborted) { clear(); failed(e) } }
  }
  async function send(action: Action) {
    const review = current.value, active = controller?.signal
    if (!review || !active || active.aborted || saving.value) return
    saving.value = true
    error.value = ''
    try {
      const result = await submit(ctx, review, action, drafts.get(selected.value)!.form, active)
      active.throwIfAborted()
      const d = 'decision' in result ? result.decision : undefined
      const message = (d ? steps[d.nextStep] + (d.approval ? ' · 尚缺 ' + d.approval.remaining + ' 票' : '') :
        '操作已記錄，請核對最新狀態') + ' · 收據 ' + result.receipt.receiptId
      clear()
      done(message)
    } catch (e) {
      if (active.aborted) return
      if (e instanceof ApiError && [400, 422].includes(e.status)) error.value = failure(e)
      else { clear(); failed(e) }
    } finally { saving.value = false }
  }
  function run(review: Review) {
    const { card } = review
    const record = card?.item.detail?.runs.find(r => r.runId === runId.value)
    return monitor.render('返回決策', record && facts([
      ['處理者', record.actor || record.processor], ['開始', time(record.startedAt)],
      ['結束', record.endedAt ? time(record.endedAt) : '尚無結束時間'], ['執行證據', record.evidenceIds?.join('、') || '尚無可見證據'],
      ['Context', record.contextSummary || '未提供']]))
  }
  function render() {
    if (!selected.value) return
    const review = current.value
    if (!review) return h('p', { role: 'status' }, '重驗決策中…')
    const { detail: d, card } = review
    const { help, binding: b, policy, summary: s, approval: a } = d
    const form = drafts.get(selected.value)!.form
    const actions = available(ctx, review)
    const blocked = checking(review)
    const stops = mergedStops(review)
    const runs = [...new Set([s.runId, ...stops.map(x => x.runId)].filter((x): x is string => !!x))]
    return h('section', { class: 'stack decision', 'aria-label': '決策詳情' }, [
      h('h2', { ref: heading, tabindex: -1 }, help.question),
      h('p', '建議 · ' + help.suggestion), h('p', '影響 · ' + help.impact), h('p', help.background),
      ...summaryLine(s),
      s.overdue && h('p', '逾時只提醒或升級，仍須人工處理。'),
      blocked && h('strong', { role: 'alert' }, '停止未確認，只能查核，不可重派。'),
      !!d.missingEvidence.length && h('strong', { role: 'alert' }, '缺少證據 · ' + d.missingEvidence.join('、')),
      facts([['受阻項目', s.blockedItemIds.join('、') || '無'], ['等待項目', help.waitingItemIds.join('、') || '無'],
        ['目前負責人', who(d.assignee)], ['工作項目', b.current.workItemId], ['下一步', steps[d.nextStep]], ['來源節點', d.sourceNodeId],
        ['建議返回', d.suggestedReturnNodeId || '依流程決定'], ['放行範圍', b.scope],
        ['通知層級', d.escalationLevel], ['上次通知', d.lastNotificationAt ? time(d.lastNotificationAt) : '尚未通知'],
        ['下次通知', d.nextNotificationAt ? time(d.nextNotificationAt) : '尚未排定']]),
      h('details', { open: policyOpen.value, onToggle: (e: Event) => { policyOpen.value = (e.target as HTMLDetailsElement).open } }, [h('summary', '責任與通知政策'), facts([
        ['責任人', who(policy.owner)], ['備援群組', policy.fallbackGroupId], ['工作日曆', policy.calendarId],
        ['期限（工作分鐘）', policy.dueMinutes], ['提醒（工作分鐘）', policy.reminderMinutes.join('、') || '無'],
        ['逐級通知', policy.escalations.map(e => e.afterMinutes + ' 分鐘 · ' + who(e.target)).join('、') || '無'],
      ])]),
      a && policy.approval && [
        h('h3', modes[policy.approval.mode] + ' · 尚缺 ' + a.remaining + ' 票'),
        facts([['核准對象', policy.approval.targets.map(who).join('、')], ['合格人員', a.eligibleIds.join('、') || '無'],
          ['提案人', a.proposerId], ['已核准', a.approvedBy.join('、') || '無'],
          ['下一位', a.nextVoterId || '未指定'], ['自批', policy.approval.prohibitSelfApproval ? '禁止' : '依資格'],
          ['獨立審查', a.independentReviewPending ? '等待獨立審查' : policy.approval.independentReview ? '已確認' : '未要求']]),
      ],
      ...stopEvidence(stops),
      !embedded && runs.map(key => h('button', { type: 'button', 'data-run': key, disabled: saving.value,
        onClick: () => {
          origin = key
          scroll = window.scrollY
          open(b.ticket.ticketId, s, false, 'enter')
        } }, runs.length === 1 ? '查看對應執行' : '查看執行 ' + key)),
      runId.value && run(review),
      !blocked && button(expanded.value ? '收合證據' : d.missingEvidence.length ? '檢視缺證與補件' : '檢視證據與決策影響', () => { expanded.value = !expanded.value }, false, saving.value),
      (expanded.value || blocked) && [
        facts([['可選方案', help.options.join('、') || '無'], ['必要證據', policy.approval?.requiredEvidence.join('、') || '未指定'],
          ['證據', help.evidenceIds.join('、') || '尚未提供'], ['決策輪次', s.ref.round + ' · v' + s.ref.revision],
          ['造訪', b.current.visit.visitId], ['輸入版本', b.ticket.inputRevision + ' · ' + b.current.inputRevision],
          ['控制版本', b.ticket.controlVersion + ' · ' + b.current.controlVersion], ['政策', b.policyVersionId],
          ['程式庫基底', b.repositoryBases.map(r => r.repositoryId + ' · ' + r.baseRevision).join('、') || '無']]),
        ...b.results.map(v => {
          const result = card?.item.detail?.results.find(r => r.version.resultId === v.resultId && r.version.revision === v.revision)
          return h('div', { class: 'ds-group' }, [h('strong', v.resultId + ' · v' + v.revision),
            result && [h('p', result.result.summary), h('p', result.result.tests), h('p', result.result.evidenceIds?.join('、'))]])
        }),
        ...d.history?.map(r => h('p', '第 ' + r.decision.round + ' 輪 · ' + time(r.at) + ' · ' + r.actorId +
          ' · ' + labels[r.action] + ' · ' + r.reason)) ?? [],
        error.value && h('p', { role: 'alert' }, error.value),
        actions.length > 0 && h('fieldset', { class: 'stack', disabled: saving.value }, [
          actions.includes('choose') && select('本輪方案', form.option, [{ label: '請選擇方案', value: '' }, ...help.options], v => { form.option = v }),
          actions.includes('assign') && [targetField('指派對象', form.assignee, t => { form.assignee = t }), h('small', '指派不授權，也不解除封鎖。')],
          actions.some(x => !['choose', 'assign'].includes(x)) && field(blocked ? '查核理由' : '答覆或操作理由', form.reason, v => { form.reason = v }, true),
          (actions.includes('supplement') || !a && actions.includes('request_evidence')) &&
            field('證據 ID（逗號分隔）', form.evidence, v => { form.evidence = v }),
          actions.includes('takeover') && h('p', '預設接手本卡，阻擋相關相依項目。接手整單請至原單確認。'),
          actions.includes('return_ai') && h('p', '交回前將重新核對權限、版本、停止與回收收據。'),
          h('div', { class: 'row' }, actions.map(x => button(labels[x], () => send(x), false,
            x === 'choose' ? !form.option : x === 'assign' ? 'id' in form.assignee ? !uuid.test(form.assignee.id) :
              'role' in form.assignee && !form.assignee.role.trim() : !form.reason.trim()))),
        ]),
      ],
    ])
  }
  return { open, leave, clear, render, selected, saving, canOpenTicket: () => !!current.value && !checking(current.value) }
}
