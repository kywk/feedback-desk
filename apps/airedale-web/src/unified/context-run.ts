import { defineComponent, h, reactive, ref, type PropType } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button, field, time } from './controls.ts'
import { blocked, categories, checked, choice, keys, lines, list, projection, source, sources, type Session, type Source } from './context-shared.ts'
import { facts } from './layout.ts'
import { originOf, readRun, type Run } from './run-data.ts'
import { incomplete, sameTicket, sameVersion } from './work-data.ts'
import type { PageContext } from './views.ts'

type Snapshot = Schema['ContextSnapshot']
type Detail = Schema['RunDetail']
type Handoff = Schema['RunHandoffView']
const excluded = { pending: '待審', revoked: '已撤銷', unauthorized: '未授權', cross_workspace: '跨工作區',
  superseded: '已取代', unconfirmed: '未確認', other_agent_log: '其他代理完整紀錄', irrelevant: '無關', budget: '預算限制', unavailable: '無法取得' }
const labels = { done: '已完成', remaining: '未完成', decisions: '決策與理由', files: '檔案', branches: '分支', commits: '提交',
  verification: '驗證', blockers: '阻礙', openQuestions: '未決事項', nextSteps: '下一步' }
const fields = Object.keys(labels) as (keyof typeof labels)[]
const triggers = { finish: '結束', pause: '暫停', reassign: '轉派', session_switch: '切換工作階段' }
function same(a: Run['context'], b: Run['context']) {
  return sameTicket(a.ticket, b.ticket) && sameVersion(a.current, b.current)
}
export function checkHistory(r: Run, history: Schema['RunContextHistory'], view: Handoff) {
  const { runId, attemptId, reservationId } = r.reservation
  if (history.runId !== runId || view.runId !== runId || view.attemptId !== attemptId ||
    !same(view.expected, r.context) || view.stop && (view.stop.runId !== runId || view.stop.attemptId !== attemptId) ||
    history.versions.some(v => v.attemptId !== attemptId || v.reservationId !== reservationId ||
      v.expected.ticket.ticketId !== r.context.ticket.ticketId || v.expected.current.workItemId !== r.context.current.workItemId ||
      v.expected.current.visit.visitId !== r.context.current.visit.visitId)) throw new ApiError(403)
}
async function verifyRun(s: Session, d: Detail) {
  const { data } = await readRun(s.ctx, originOf(d.run), s.signal)
  if (data.run.revision !== d.run.revision || !same(data.run.context, d.run.context) ||
    data.run.reservation.contextVersionId !== d.run.reservation.contextVersionId ||
    data.latestEvidenceId !== d.latestEvidenceId || data.run.state !== d.run.state) throw new ApiError(412)
  return data
}
function usage(name: string, used: number, limit: number) {
  return h('label', [name + ' · ' + used.toLocaleString('zh-TW') + ' / ' + limit.toLocaleString('zh-TW') + ' Token',
    h('meter', { min: 0, max: Math.max(limit, 1), value: used }), used > limit && h('strong', '超出預算')])
}
export function snapshot(v: Snapshot, original: boolean) {
  return h('details', { key: v.versionId, open: original }, [
    h('summary', [original ? '執行當次輸入' : '評估', '修訂 ' + v.revision, time(v.capturedAt), v.versionId,
      v.state === 'ready' ? '就緒' : '已阻擋'].join(' · ')),
    facts([['節點', v.budget.nodeId], ['造訪', v.expected.current.visit.visitId], ['輸入修訂', v.expected.current.inputRevision],
      ['控制版本', v.expected.current.controlVersion], ['原單版本', v.expected.ticket.sourceRevision]]),
    v.blockers.length > 0 && h('strong', { role: 'alert' }, list(v.blockers.map(x => blocked[x]))),
    usage('總用量', v.totalTokens, v.budget.limit),
    ...keys.map(k => usage(categories[k], v.used[k], v.budget.allocation[k])),
    ...v.entries.map(e => e.status === 'loaded' ? h('details', [
      h('summary', '已載入 · ' + categories[e.category] + ' · ' + (e.required ? '必要' : '選用') + ' · ' + e.tokens + ' Token · ' + source(e.source)),
      h('p', e.summary || '沒有可見摘要。'),
    ]) : h('p', '未載入 · ' + excluded[e.reason])),
  ])
}
function handoff(view: Handoff, run: Run) {
  const v = view.status === 'available' ? view.handoff : undefined, stop = view.stop ?? run.stop
  return [h('h3', '工作交接'), stop && facts([['停止收據', stop.stopReceiptId || '待查'], ['容量回收', stop.releaseReceiptId || '待查'],
    ['副作用對帳', stop.reconciliationId || '待查']]),
  stop && incomplete(stop) && h('strong', '停止與回收尚待查核，不可續做。'),
  v ? [facts([['交接版本', v.versionId], ['修訂', v.revision], ['建立時間', time(v.createdAt)],
    ['原因', v.trigger === 'interruption' ? '中斷重建' : triggers[v.trigger]], ['輸入版本', v.contextVersionId],
    ['執行修訂', v.runRevision], ['檢查點', v.checkpointId || '無'], ['最近證據', v.latestEvidenceId || '無'],
    ['目標', v.content.goal], ['環境', v.content.environment], ...fields.map(k => [labels[k], list(v.content[k])] as [string, string]),
    ['成果', list(v.content.artifacts.map(source))], ['引用', list(v.content.sources.map(source))]]),
    h('details', [h('summary', '機器接續資料'), h('pre', JSON.stringify(v, null, 2))])] : h('p', '尚無交接。')]
}
function saveForm(s: Session, d: Detail, path: string, match: string, contextVersionId: string) {
  const trigger = ref<keyof typeof triggers>('finish')
  const draft = reactive({ goal: '', environment: '', artifacts: [] as Source[], sources: [] as Source[],
    values: Object.fromEntries(fields.map(k => [k, ''])) })
  async function save() {
    if (!draft.goal.trim() || !draft.environment.trim()) throw new ApiError(400)
    const content: Schema['HandoffContent'] = { goal: draft.goal, environment: draft.environment,
      artifacts: draft.artifacts.length ? checked(draft.artifacts) : [], sources: checked(draft.sources),
      done: [], remaining: [], decisions: [], files: [], branches: [], commits: [], verification: [], blockers: [], openQuestions: [], nextSteps: [] }
    for (const k of fields) content[k] = lines(draft.values[k])
    const { run } = await verifyRun(s, d)
    if (run.stop || !['running', 'warning'].includes(run.state)) throw new ApiError(412)
    await s.write(path, match, { action: 'save', trigger: trigger.value, content, expected: run.context,
      attemptId: run.reservation.attemptId, contextVersionId } satisfies Schema['RecordRunHandoff'])
  }
  return () => h('details', [h('summary', '填寫交接'), h('div', { class: 'stack' }, [
    choice('交接時機', triggers, trigger.value, x => { trigger.value = x }),
    field('目標', draft.goal, x => { draft.goal = x }), field('環境', draft.environment, x => { draft.environment = x }),
    h('small', '下列欄位每行一筆。僅填寫去敏的業務理由與可讀引用。'),
    ...fields.map(k => field(labels[k], draft.values[k], x => { draft.values[k] = x }, true)),
    sources(draft.artifacts, '成果'), sources(draft.sources, '交接引用'), button('保存交接', () => s.run(save)),
  ])])
}

async function history(s: Session, d: Detail) {
  const r = d.run, { runId, attemptId, contextVersionId } = r.reservation
  const path = '/runs/' + id(runId)
  const [inputs, record] = await Promise.all([
    s.read<Schema['RunContextHistory']>(path + '/context'),
    s.read<Handoff>(path + '/handoff'),
  ])
  s.signal.throwIfAborted()
  const view = record.data
  checkHistory(r, inputs.data, view)
  if (view.status === 'restricted') throw new ApiError(403)
  const versions = [...inputs.data.versions].sort((a, b) => b.revision - a.revision)
  const current = versions.find(v => v.versionId === contextVersionId)
  const latest = versions[0]
  const extra = reactive<Source[]>([]), reason = ref('')
  const developer = s.ctx.workspace.roles.includes('developer')
  const writable = developer && r.allowedActions.some(a => a === 'pause' || a === 'stop') && !r.stop && !view.stop && ['running', 'warning'].includes(r.state) &&
    latest && same(latest.expected, r.context)
  const form = writable && current && same(current.expected, r.context) && current.state === 'ready' && latest.state === 'ready'
    ? saveForm(s, d, path + '/handoff', record.etag, current.versionId) : undefined
  async function supplement() {
    if (!reason.value.trim()) throw new ApiError(400)
    await verifyRun(s, d)
    await s.write(path + '/context', inputs.etag, { attemptId, expected: r.context, baseVersionId: latest.versionId,
      reason: reason.value, sources: checked(extra) } satisfies Schema['SupplementRunContext'])
  }
  async function rebuild() {
    const fresh = await verifyRun(s, d)
    if (!fresh.latestEvidenceId || !fresh.run.allowedActions.includes('reconcile') || !contextVersionId) throw new ApiError(412)
    await s.write(path + '/handoff', record.etag, { action: 'rebuild', attemptId, contextVersionId,
      expected: fresh.run.context, runRevision: fresh.run.revision } satisfies Schema['RecordRunHandoff'])
  }
  return () => [
    h('h3', '歷次輸入與 Token 預算'), h('p', '歷史版本唯讀。補充只產生新評估，續做需重新驗權並取得執行權。'),
    versions.length ? versions.map(v => snapshot(v, v === current)) : h('p', '沒有可見輸入。'),
    writable && h('details', [h('summary', '補充最新評估'), sources(extra), field('補充理由', reason.value, x => { reason.value = x }),
      button('重新評估', () => s.run(supplement))]),
    ...handoff(view, r), form?.(),
    !d.latestEvidenceId ? h('p', '缺少可信證據，保持待查。') :
      current && r.allowedActions.includes('reconcile') && button('依最近可信證據重建交接', () => s.run(rebuild)),
  ]
}

export const RunContext = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true }, detail: { type: Object as PropType<Detail>, required: true },
    fail: { type: Function as PropType<(e: unknown) => void>, required: true } },
  setup({ ctx, detail, fail }) {
    const open = ref(false), panel = projection(ctx, s => history(s, detail), fail)
    return () => h('section', { class: 'context-panel stack' }, [
      h('div', { class: 'row' }, [
        button(open.value ? '收起輸入與交接' : '查看輸入與交接', () => {
          open.value = !open.value
          if (open.value) panel.refresh()
          else panel.clear()
        }),
        ctx.allowed.has('context') && button('前往規範與記憶', () => ctx.go('context')),
      ]),
      open.value && panel.view(),
    ])
  },
})
