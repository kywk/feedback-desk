import { useClaim } from './agent-claim.ts'
import { decisionPanel, stopEvidence } from './decision-panel.ts'
import { kinds } from './decision-data.ts'
import { computed, h, reactive, ref } from 'vue'
import { badge, button, field, mark, select, time } from './controls.ts'
import { tabList, tabPanel, type Tab } from './layout.ts'
import { actions, writeCard, type Item, type Snapshot } from './work-data.ts'
import { id, type Schema } from './api.ts'
import type { PageContext } from './views.ts'

const states = {
  waiting_agent: mark('clock', '等待 Agent'), agent_running: mark('spark', 'Agent 執行中', 'info'),
  waiting_human: mark('person', '等待人工處理'), human_running: mark('person', '人工處理中', 'info'),
  waiting_approval: mark('review', '等待核准', 'warning'), waiting_dependency: mark('link', '等待相依任務'),
  paused: mark('clock', '已暫停'), failed: mark('alert', '失敗', 'danger'), completed: mark('check', '已完成', 'success'),
  stopping: mark('clock', '停止中', 'warning'), reconciliation_required: mark('alert', '待對帳', 'warning'),
  needs_help: mark('alert', '有問題待確認', 'warning'),
}
const warnings = { stop_unconfirmed: '停止未確認', result_unknown: '結果待查', overdue: '逾期', blocked: '已封鎖', needs_help: '需要協助' }
export const state = (item: Item) => badge(states[item.state])
export const alerts = (item: Item) => item.warnings.map(w => badge(mark('alert', warnings[w], 'warning')))
const events = { complete: '完成', return: '退回', skip: '跳關', resume: '恢復', help: '求助' }
const labels = { help: '求助', return_ai: '交回 AI', answer: '回答', submit: '提交成果', pause: '暫停', takeover: '接手本卡', terminate: '終止',
  resume: '恢復', reconcile: '查核對帳', review: '檢視審查證據', transition: '移轉' }
const decisions = { ...labels, ...events, approve: '核准', reject: '拒絕' }
const tabs: Tab<string>[] = [
  { key: 'work', label: '工作內容', icon: 'list' }, { key: 'results', label: '成果與決策', icon: 'review' },
  { key: 'runs', label: '執行紀錄', icon: 'clock' }, { key: 'delivery', label: '開發與交付', icon: 'check' },
  { key: 'context', label: 'Context', icon: 'link' },
]
function version(v: Schema['ResultVersion']) { return v.resultId + ' · v' + v.revision }

export function evidence(item: Item, section: string) {
  const d = item.detail
  if (!d) return [h('p', '目前無可見的詳細證據。')]
  const entries = () => {
    switch (section) {
      case 'work': return [h('h3', '需求'), h('p', d.requirements), h('h3', '驗收條件'), h('p', d.acceptanceCriteria)]
      case 'results': return [
        ...d.results.map(r => h('div', { class: 'ds-group' }, [
          h('strong', (r.valid ? '有效成果 ' : '已失效 ') + version(r.version)),
          h('p', r.result.summary), h('small', '作者 ' + r.authorId + ' · ' + time(r.submittedAt)),
          h('p', '執行 ' + r.runId + ' · 造訪 ' + r.current.visit.visitId),
          !!r.result.evidenceIds?.length && h('p', '證據 ' + r.result.evidenceIds.join('、')),
        ])),
        ...d.decisions.map(x => h('div', { class: 'ds-group' }, [
          h('strong', decisions[x.action] + ' · ' + time(x.at)), h('p', x.reason),
          h('small', '造訪 ' + x.visitId + (x.version ? ' · ' + version(x.version) : '')),
        ])),
      ]
      case 'delivery': return d.results.map(r => h('div', { class: 'ds-group' }, [
        h('strong', version(r.version)), h('p', '修改 · ' + (r.result.changes || '未提供')),
        h('p', '測試 · ' + (r.result.tests || '未提供')),
      ]))
      case 'context': return d.runs.flatMap(r => r.contextSummary ? [h('strong', r.runId), h('p', r.contextSummary)] : [])
      default: return d.runs.map(r => h('div', { class: 'ds-group' }, [
        h('strong', (r.processor === 'ai' ? 'AI' : '人工') + ' · ' + (r.actor || r.processor)),
        h('p', '執行 ' + r.runId + ' · 造訪 ' + r.visitId),
        h('small', time(r.startedAt) + (r.endedAt ? ' 至 ' + time(r.endedAt) : ' · 尚無結束時間')),
        !!r.evidenceIds?.length && h('p', '證據 ' + r.evidenceIds.join('、')),
      ]))
    }
  }
  const rows = entries()
  return rows.length ? rows : [h('p', { class: 'ds-empty' }, '目前沒有可見紀錄。')]
}

export function dependencies(ctx: PageContext, item: Item) {
  const { mode, itemIds } = item.dependencies
  return h('div', { class: 'row' }, [
    h('strong', !itemIds.length ? '無相依項目' : mode === 'all' ? '須全部完成' : '任一完成即可'),
    ...item.detail?.joins?.map(j => h('span', [
      (j.mode === 'all' ? '全部匯合' : '任一匯合') + ' · ' + j.joinNodeId + ' · 第 ' + j.round + ' 輪 · ' +
        j.completedIds.length + '/' + j.memberIds.length + (j.joined ? ' 已匯合' : ' 等待匯合') + ' · ' + j.groupId,
    ])) ?? [],
    ...itemIds.map(key => button(key, () => ctx.go('board', ctx.filter, key))),
  ])
}

export function identifiers(text: string) {
  return [...new Set(text.trim().split(/[,，\s]+/).filter(Boolean).map(id))]
}

export function editor(ctx: PageContext, snapshot: Snapshot, signal: AbortSignal,
  done: () => void, failed: (e: unknown) => void, target?: string) {
  const { item } = snapshot
  const claim = useClaim(ctx, snapshot, signal, failed)
  const tab = ref('work')
  const allowed = actions(item, ctx.workspace.roles)
  const choice = ref<typeof allowed[number]>()
  const panel = decisionPanel(ctx, signal, failed, done)
  const help = reactive({ background: '', suggestion: '', impact: '', options: '', waiting: '' })
  const busy = ref(false)
  const form = reactive({ text: '', changes: '', tests: '', evidence: '', step: '' })
  const steps = item.nextSteps.map((s, i) => ({ value: String(i), label: events[s.event] + ' → ' + s.targetNodeId }))
  if (target && allowed.includes('transition')) {
    const matches = steps.filter(s => item.nextSteps[Number(s.value)].targetNodeId === target)
    if (matches.length) choice.value = 'transition'
    if (matches.length === 1) form.step = matches[0].value
  }
  async function confirm() {
    const action = choice.value, text = form.text.trim()
    if ((action === 'transition' && !form.step) || !text || !action || busy.value || signal.aborted || action === 'review') return
    busy.value = true
    const base = { ticket: item.ticket, expected: item.current }
    try {
      const body = action === 'transition' ? { ...base, transition: item.nextSteps[Number(form.step)], reason: text }
        : action === 'help' ? { ...base, action: 'help' as const, help: { question: text, background: help.background.trim(),
          suggestion: help.suggestion.trim(), impact: help.impact.trim(), waitingItemIds: identifiers(help.waiting),
          options: [...new Set(help.options.split('\n').map(x => x.trim()).filter(Boolean))], evidenceIds: identifiers(form.evidence) } }
        : action === 'submit' ? { ...base, action, result: { summary: text, changes: form.changes.trim() || undefined,
          tests: form.tests.trim() || undefined, evidenceIds: identifiers(form.evidence) } } as const
        : action === 'answer' ? { ...base, action, answer: text } as const : { ...base, action, reason: text } as const
      await writeCard(ctx, snapshot, body, signal)
      if (!signal.aborted) done()
    } catch (e) { if (!signal.aborted) failed(e) }
  }
  function controls() {
    if (claim.active.value) return claim.render()
    const a = choice.value
    if (!a) return h('div', { class: 'stack' }, [
      !panel.selected.value && claim.render(),
      !panel.selected.value && stopEvidence(item.detail?.stops ?? []),
      ctx.workspace.roles.some(r => r === 'developer' || r === 'reviewer') && item.detail?.pendingDecisions?.map(d =>
        button(kinds[d.kind] + ' · ' + d.ref.decisionId, () => panel.open(item.ticket.ticketId, d), false, panel.saving.value)),
      panel.render(),
      !panel.selected.value && h('div', { class: 'row' }, allowed.map(action => button(labels[action], () => {
        if (action === 'review') ctx.go('reviews', undefined, item.ticket.ticketId)
        else choice.value = action
      }))),
    ])
    return h('fieldset', { class: 'stack', disabled: busy.value }, [
      h('strong', labels[a]),
      a === 'transition' && select('移轉事件與目標', form.step, [{ value: '', label: '選擇合法下一步' }, ...steps], v => { form.step = v }),
      a === 'takeover' && h('p', '接手本卡並阻擋受影響的相依項目。整單接手請至原單。'),
      a === 'transition' && item.nextSteps[Number(form.step)]?.event === 'skip' && form.step !== '' &&
        h('p', '跳關須額外授權並保留紀錄，不能略過必要人工核准。'),
      a === 'help' && [
        field('求助背景', help.background, v => { help.background = v }, true),
        field('可選方案（每行一項）', help.options, v => { help.options = v }, true),
        field('建議', help.suggestion, v => { help.suggestion = v }),
        field('影響', help.impact, v => { help.impact = v }),
        field('證據 ID（逗號分隔）', form.evidence, v => { form.evidence = v }),
        field('等待項目 ID（逗號分隔）', help.waiting, v => { help.waiting = v }),
      ],
      a === 'return_ai' && h('p', '確認停止、容量釋放與副作用對帳後，依最新輸入交回 AI。'),
      field(a === 'help' ? '求助問題' : a === 'submit' ? '內部成果摘要' : a === 'answer' ? '回答內容' : '操作理由（必填）', form.text, v => { form.text = v }, true),
      a === 'submit' && [
        field('修改內容', form.changes, v => { form.changes = v }, true),
        field('測試結果', form.tests, v => { form.tests = v }, true),
        field('證據 ID（逗號分隔）', form.evidence, v => { form.evidence = v }),
        h('small', '提交後仍須另行移轉，不會自動公開或結案。'),
      ],
      h('div', { class: 'row' }, [button('取消', () => {
        choice.value = undefined
        help.background = help.suggestion = help.impact = help.options = help.waiting = ''
        form.text = form.changes = form.tests = form.evidence = form.step = ''
      }), button('確認' + labels[a], confirm, true, !form.text.trim() ||
        a === 'help' && (!help.background.trim() || !help.suggestion.trim() || !help.impact.trim()) || (a === 'transition' && !form.step))]),
    ])
  }
  function content() {
    const key = 'item-' + item.current.workItemId
    return [
      tabList(key, '工作項目詳情', tabs, tab.value, v => { tab.value = v }),
      tabPanel(key, tab.value, [
        tab.value === 'work' && [h('p', item.summary), dependencies(ctx, item)],
        ...evidence(item, tab.value),
        tab.value === 'delivery' && button('查看原單交付進度', () => ctx.go('tickets', undefined, item.ticket.ticketId)),
      ]), controls(),
    ]
  }
  return { busy: computed(() => busy.value || claim.busy.value || panel.saving.value), controls, content }
}
