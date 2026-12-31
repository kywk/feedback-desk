import { blocked } from './context-shared.ts'
import { useRunDialog } from './run-dialog.ts'
import { h, nextTick, ref, shallowRef } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button } from './controls.ts'
import { binding, blockers, checkResources, eligibility, instanceName, list, recorded, type Resources } from './agent-data.ts'
import { post, readCard, sameTicket, sameVersion, uncertain, type Snapshot } from './work-data.ts'
import type { PageContext } from './views.ts'

type View = Schema['ClaimView']
type Decision = Schema['ClaimDecision']

export function validateClaim(view: View, { item }: Snapshot) {
  const { current, ticket } = view.context
  if (view.synthetic !== true || !sameTicket(item.ticket, ticket) || !sameVersion(item.current, current) ||
    view.candidates.some(c => c.nodeId !== current.visit.nodeId)) throw new ApiError(412)
  const a = view.acceptance, reservation = view.decision?.reservation
  if (view.contextBlockers?.length && (a || view.decision && view.decision.state !== 'manual')) throw new ApiError(412)
  if (reservation && !!reservation.contextVersionId !== !!reservation.ruleVersionIds) throw new ApiError(412)
  if (a?.state === 'accepted' && (!a.externalWorkId?.trim() || !a.acceptanceVersion)) throw new ApiError(412)
  if (a && (!reservation || a.attemptId !== reservation.attemptId || a.reservationId !== reservation.reservationId ||
    a.instanceId !== reservation.instanceId || binding(a.key) !== binding(reservation.key))) throw new ApiError(412)
}

function status(d: Decision, a?: View['acceptance']) {
  if (d.state !== 'reserved') return (d.state === 'queued' ? '已排隊' : '轉人工處理') + ' · ' + blockers[d.reason]
  const r = d.reservation
  return [
    h('p', '已預留容量 · ' + r.instanceId + ' · ' + r.reservationId),
    h('p', '執行 ' + r.runId + ' · 嘗試 ' + r.attemptId + ' · 技能版本 ' + list(r.skillVersionIds)),
    r.contextVersionId && h('p', '當次輸入 ' + r.contextVersionId + ' · 規範版本 ' + list(r.ruleVersionIds ?? [])),
    h('strong', !a ? '等候受理，尚未確認執行' : a.state === 'sent_unknown' ? '受理不明，保留預留。請對帳或人工查核，禁止重派。' :
      '已受理 · ' + a.externalWorkId + ' · v' + a.acceptanceVersion),
  ]
}

export function useClaim(ctx: PageContext, snapshot: Snapshot, signal: AbortSignal, failed: (e: unknown) => void) {
  const { item } = snapshot
  const visible = () => ctx.principal?.kind === 'human' && ctx.workspace.state === 'active' &&
    ctx.workspace.roles.includes('developer') &&
    item.processor === 'ai' && ['waiting_agent', 'agent_running', 'reconciliation_required'].includes(item.state)
  const busy = ref(false), active = ref(false), selected = ref(''), receipt = ref('')
  const state = shallowRef<{ view: View; match: string; resources?: Resources }>()
  const path = () => '/work-items/' + id(item.current.workItemId) + '/claim'
  const trigger = ref<HTMLButtonElement>()
  const monitor = useRunDialog(ctx, signal, e => { clear(); failed(e) }, async () => {
    await run(read)
    await nextTick()
    trigger.value?.focus()
  })
  function clear() {
    monitor.clear()
    state.value = undefined
    selected.value = receipt.value = ''
    active.value = false
  }
  signal.addEventListener('abort', clear, { once: true })
  async function run(action: () => Promise<void>) {
    if (!visible() || signal.aborted || busy.value) return
    busy.value = active.value = true
    try { await action() }
    catch (e) {
      clear()
      if (!signal.aborted) failed(e)
    } finally { busy.value = false }
  }
  const waiting = () => item.state === 'waiting_agent' && !uncertain(item) && !item.detail?.pendingDecisions?.length
  async function read(outcome?: Schema['ClaimOutcome']) {
    selected.value = ''
    state.value = undefined
    const { data: view, etag } = await ctx.request<View>(path(), { signal })
    signal.throwIfAborted()
    validateClaim(view, snapshot)
    if (outcome) receipt.value = recorded(outcome)
    if (outcome?.decision.reservation && view.decision?.reservation?.reservationId !== outcome.decision.reservation.reservationId)
      throw new ApiError(412)
    const decision = view.decision ?? outcome?.decision
    const resources = waiting() && !view.contextBlockers?.length && !decision && view.candidates.length ?
      checkResources((await ctx.request<Resources>('/agent-resources', { signal })).data) : undefined
    signal.throwIfAborted()
    state.value = { view: { ...view, decision }, match: etag, resources }
  }
  async function claim() {
    const current = state.value
    if (!current || !current.resources || current.view.contextBlockers?.length || current.view.decision || !waiting()) return
    const instanceId = selected.value
    const instance = current.resources.instances.find(i => i.instanceId === instanceId)
    if (!instance || !current.view.candidates.some(c => c.instanceId === instanceId && c.eligible)) return
    const fresh = await readCard(ctx, item.current.workItemId, signal, item)
    if (fresh.etag !== snapshot.etag || fresh.item.state !== 'waiting_agent' || fresh.item.processor !== 'ai' ||
      uncertain(fresh.item) || fresh.item.detail?.pendingDecisions?.length) throw new ApiError(412)
    const body: Schema['ClaimWorkItem'] = {
      synthetic: true, expected: current.view.context, mode: 'manual', instanceId, key: instance.key,
    }
    const result = await post<Schema['ClaimOutcome']>(ctx.request, path(), current.match, body, 200, signal)
    await read(result)
  }
  function render() {
    if (!visible() || signal.aborted) return
    if (!active.value) return button('查核合成領件', () => run(read))
    const { view, resources } = state.value ?? {}
    const reservation = view?.decision?.reservation
    return h('fieldset', { class: 'agent-claim stack', disabled: busy.value }, [
      h('legend', '合成領件'), busy.value && h('p', { role: 'status' }, '查核中…'),
      !!view?.contextBlockers?.length && h('strong', { role: 'alert' },
        '禁止新預留 · ' + list(view.contextBlockers.map(x => blocked[x]))),
      view?.decision && h('div', { role: 'status' }, [status(view.decision, view.acceptance)]),
      view && reservation && h('button', { type: 'button', ref: trigger, onClick: () =>
        monitor.open({ runId: reservation.runId, context: view.context, reservation }) }, '查核執行與停損政策'),
      monitor.render('返回合成領件'),
      receipt.value && h('small', '收據 ' + receipt.value),
      view && !view.candidates.length && h('p', '沒有可見候選。'),
      view?.candidates.map(c => {
        const i = resources?.instances.find(x => x.instanceId === c.instanceId)
        const name = resources ? instanceName(resources, c.instanceId) : c.instanceId
        return h('div', { class: 'ds-group' }, [
          h('p', name + ' · ' + eligibility(c)),
          resources && !i && h('small', '缺少可見綁定，無法指定。'),
          i && c.eligible && button('選擇 ' + name, () => { selected.value = i.instanceId }),
        ])
      }),
      selected.value && resources && button('確認人工指定 ' + instanceName(resources, selected.value), () => run(claim), true),
      button('重新查核領件', () => run(read)), button('返回單卡操作', clear),
    ])
  }
  return { active, busy, render }
}
