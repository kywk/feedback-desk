import { defineComponent, h, onBeforeUnmount, onMounted, ref, shallowRef, watch, type PropType } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button, field, select } from './controls.ts'
import { readDelivery } from './delivery-data.ts'
import { readTicket } from './desk-data.ts'
import { repairEvidence } from './repair-evidence.ts'
import type { PageContext } from './views.ts'
import { copy, labels, states } from '../locales/repair.ts'
import { common } from '../locales/common.ts'
import { note } from '../locale.ts'

type Resolution = Schema['ResolutionResolution']
type Check = Resolution['checks'][number]
export type Mode = Check['mode'] | 'invite'
const digest = /^sha256:[a-f0-9]{64}$/
const uuid7 = /^[a-f0-9]{8}-[a-f0-9]{4}-7[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/
const strong = /^"[^"\s]+"$/
const results = ['passed', 'failed', 'inconclusive'] as const
export const blank = () => ({ environment: '', executedAt: '', proof: '', coverage: '', result: '', summary: '', steps: '' })
const lines = (value: string) => [...new Set(value.split('\n').map(v => v.trim()).filter(Boolean))]

export function checkView(c: Check, latest: boolean) {
  return h('details', { open: latest, key: c.planId + c.environmentId + c.createdAt }, [
    h('summary', (latest ? copy.current : copy.past) + ' · ' + labels[c.mode] + ' · ' + states[c.state]),
    !latest && h('p', copy.planId(c.planId)),
    h('p', copy.environment(c.environmentId)), h('p', copy.recordedAt(c.createdAt)),
    h('p', copy.version(c.deploymentDigest)),
    ...c.targets.map(t => h('div', { key: t.repositoryId }, [
      h('strong', copy.repository(t.repositoryId)), h('p', copy.delivered(t.headCommit)),
      h('p', copy.merged(t.mergedCommit)), h('p', copy.deployed(t.deployedCommit)), h('p', copy.deployedAt(t.deployedAt)),
    ])),
    c.proofId && h('p', copy.proof(c.proofId)), c.evidenceDigest && h('p', copy.evidence(c.evidenceDigest)),
    c.invited && h('strong', copy.invited),
  ])
}

export function verificationEditor(action: Mode, f: ReturnType<typeof blank>, busy: boolean, valid: boolean, submit: () => void, cancel: () => void, selected = false) {
  return h('div', { class: 'stack', inert: busy }, [
    h('strong', labels[action]),
    action === 'inspect' && [
      h('p', copy.inspectHint),
      !selected && field(copy.environmentId, f.environment, v => f.environment = v),
    ],
    action === 'manual' && [
      h('p', copy.manualHint),
      field(copy.proofId, f.proof, v => f.proof = v),
      field(copy.executedAt, f.executedAt, v => f.executedAt = v),
      field(copy.coverage, f.coverage, v => f.coverage = v, true),
      h('label', [copy.result, select(copy.result, f.result, [{ value: '', label: copy.choose },
        ...results.map(value => ({ value, label: states[value] }))], v => f.result = v)]),
    ],
    action === 'whippet' && h('p', copy.whippetHint),
    action === 'invite' && [
      h('p', copy.inviteHint),
      field(copy.summary, f.summary, v => f.summary = v, true),
      field(copy.steps, f.steps, v => f.steps = v, true),
    ],
    h('div', { class: 'row' }, [
      button(copy.confirm(labels[action]), submit, true, busy || !valid),
      button(common.cancel, cancel, false, busy),
    ]),
  ])
}

export function verificationPayload(action: Mode, f: ReturnType<typeof blank>,
  base: { planId: string; environmentId: string; deliveryRevision?: number }, c?: Check):
  Schema['ResolutionVerify'] | Schema['ResolutionInvitation'] | undefined {
  if (action === 'invite') {
    const steps = lines(f.steps)
    if (f.summary.trim() && steps.length && c?.evidenceDigest)
      return { ...base, version: c.deploymentDigest, evidenceDigest: c.evidenceDigest, summary: f.summary.trim(), steps }
  } else if (action === 'manual') {
    const result = results.find(r => r === f.result)
    const coverage = lines(f.coverage)
    const executedAt = f.executedAt.trim()
    const proofId = f.proof.trim()
    if (c && result && coverage.length && uuid7.test(proofId) && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z$/.test(executedAt) &&
        Date.parse(executedAt) >= Date.parse(c.createdAt))
      return { ...base, mode: action, manual: { deploymentDigest: c.deploymentDigest, executedAt, coverage, proofId, result } }
  } else return { ...base, mode: action }
}

export const Repair = defineComponent({
  props: {
    ctx: { type: Object as PropType<PageContext>, required: true },
    ticket: { type: Object as PropType<Schema['TicketDetail']>, required: true },
    analysis: { type: Object as PropType<Schema['AnalysisAnalysis']>, required: true },
    etag: { type: String, required: true },
    signal: { type: Object as PropType<AbortSignal>, required: true },
    workbench: { type: Object as PropType<Schema['Workbench']>, required: true },
  },
  emits: ['editing', 'denied', 'reload'],
  setup(p, { emit }) {
    const { ctx, ticket, analysis, etag } = p
    const plan = analysis.plan
    // An invitation changes the source revision. Only the historical projection
    // remains available once the active engineering plan is no longer returned.
    const history = !plan && ['verification', 'waiting_confirmation', 'completed'].includes(ticket.progress)
    if (ticket.sourceKind !== 'builtin' || (!history && !plan && !analysis.engineeringSteps?.length)) return () => null
    const controller = new AbortController()
    const signal = AbortSignal.any([controller.signal, ctx.signal, p.signal])
    const hidden = ref(signal.aborted)
    const current = shallowRef<{ data: Resolution; etag: string }>()
    const error = note()
    const mode = ref<Mode>()
    const draft = ref(blank())
    const busy = ref(false)
    const path = '/tickets/' + id(ticket.ticketId)
    const authorized = () => ctx.page !== 'reports' && ctx.principal.kind === 'human' &&
      ctx.workspace.state === 'active' && ctx.workspace.roles.includes('developer') &&
      ctx.workspace.workspaceId === p.workbench.workspaceId
    function edit(value?: Mode) {
      draft.value = blank()
      mode.value = value
      emit('editing', !!value)
    }
    signal.addEventListener('abort', () => {
      hidden.value = true
      current.value = undefined
      if (mode.value) edit()
    }, { once: true })
    onBeforeUnmount(() => controller.abort())
    watch(() => [p.ticket, p.analysis, p.signal, p.ctx, p.etag, authorized()], () => controller.abort())

    async function read() {
      const response = await ctx.request<Resolution>(path + '/resolution', { signal })
      signal.throwIfAborted()
      const { data } = response
      if (!authorized() || data.ticketId !== ticket.ticketId) throw new ApiError(403)
      if (!strong.test(response.etag) || !data.inputRevision || data.inputRevision !== ticket.inputRevision)
        throw new ApiError(412)
      return response
    }
    function fail(e: unknown) {
      if (signal.aborted) return
      const status = e instanceof ApiError ? e.status : 0
      if ([401, 403, 404].includes(status)) {
        controller.abort()
        emit('denied')
        return
      }
      current.value = undefined
      if (mode.value) edit()
      error.value = [409, 412, 428].includes(status)
        ? () => copy.changed : () => copy.uncertain
    }
    onMounted(async () => {
      if ((!plan && !history) || !authorized() || signal.aborted) return
      try {
        if (!strong.test(etag) || analysis.ticketId !== ticket.ticketId ||
            analysis.inputRevision !== ticket.inputRevision || analysis.sourceRevision !== ticket.sourceRevision)
          throw new ApiError(412)
        current.value = await read()
      } catch (e) { fail(e) }
    })

    const deliveries = () => current.value?.data.deliveries.filter(d => d.planId === plan?.planId) ?? []
    function available(action: Mode, t = ticket) {
      if (current.value?.data.deliveryRevision !== undefined || !authorized() || signal.aborted || !plan || !current.value || !uuid7.test(plan.planId) ||
          t.control !== 'active' || !['open', 'reopened'].includes(t.sourceState) || t.sourceKind !== 'builtin' ||
          ['completed', 'waiting_confirmation'].includes(t.progress) || !!t.closureReason) return false
      if (plan.preauthorization && !(Date.parse(plan.preauthorization.expiresAt) > Date.now())) return false
      const rows = deliveries()
      const steps = analysis.engineeringSteps
      if (!steps || !['analysis', 'plan', 'repair', 'diff', 'qa'].every((stage, i) =>
        steps[i]?.stage === stage && steps[i].state === 'passed')) return false
      if (!rows.length || rows.length !== plan.targets.length || !plan.targets.every(t => rows.some(d =>
        d.repositoryId === t.repositoryId && d.baseCommit === t.baseCommit && d.deployOrder === t.deployOrder &&
        d.state === 'open' && d.mrRef))) return false
      if (action === 'inspect') return !current.value.data.checks[0]?.invited
      const c = current.value.data.checks[0]
      if (!c || c.planId !== plan.planId || !uuid7.test(c.environmentId) || !digest.test(c.deploymentDigest) ||
          c.invited || c.targets.length !== rows.length || !rows.every(d => c.targets.some(v =>
            v.repositoryId === d.repositoryId && v.headCommit === d.headCommit && v.mergedCommit === v.deployedCommit))) return false
      return action === 'invite' ? c.state === 'passed' && c.mode !== 'inspect' && digest.test(c.evidenceDigest ?? '') &&
        t.allowedActions.includes('request_confirmation') : c.state === 'deployed' && c.mode === 'inspect'
    }

    function payload(action: Mode): Schema['ResolutionVerify'] | Schema['ResolutionInvitation'] | undefined {
      if (!plan || !current.value || !available(action)) return
      const f = draft.value
      const c = current.value.data.checks[0]
      const environmentId = action === 'inspect' ? f.environment.trim() : c.environmentId
      if (!uuid7.test(environmentId)) return
      const base = { planId: plan.planId, environmentId }
      return verificationPayload(action, f, base, c)
    }

    async function submit() {
      const action = mode.value
      const snapshot = current.value
      if (!action || !snapshot || busy.value) return
      const body = payload(action)
      if (!body) return
      busy.value = true
      try {
        const fresh = await readTicket(ctx, ticket.ticketId, signal)
        const t = fresh.ticket
        if (fresh.etag !== etag || t.inputRevision !== ticket.inputRevision || t.sourceRevision !== ticket.sourceRevision ||
            t.controlVersion !== ticket.controlVersion || t.round !== ticket.round || !available(action, t)) throw new ApiError(412)
        if (t.workflowVersionId && (await readDelivery(ctx, t, signal)).data.planId) throw new ApiError(412)
        const latest = await read()
        if (latest.data.deliveryRevision !== undefined || snapshot.etag !== latest.etag || !available(action)) throw new ApiError(412)
        const { data } = await ctx.request<Schema['AnalysisReceipt']>(path + (action === 'invite' ? '/invitations' : '/verifications'),
          { method: 'POST', expected: 202, match: snapshot.etag, key: crypto.randomUUID(), signal, body })
        signal.throwIfAborted()
        if (data.resourceId !== ticket.ticketId) throw new ApiError(403)
        controller.abort()
        emit('reload', data.state === 'reconciling' ? () => copy.reconcile : () => copy.accepted(labels[action]))
      } catch (e) { fail(e) }
      finally { busy.value = false }
    }

    return () => {
      if (!authorized() || hidden.value) return null
      const checks = current.value?.data.checks
      const records = current.value?.data.deliveries ?? []
      if (history && !error.value && !records.length && !checks?.length && !analysis.engineeringSteps?.length) return null
      return h('section', { class: 'stack', 'aria-label': copy.title }, [
        h('h2', copy.title),
        !error.value && repairEvidence(analysis, history ? records : deliveries()),
        error.value ? h('p', { role: 'alert' }, error.value)
          : plan && !checks && h('p', { role: 'status' }, copy.readingDelivery),
        checks && h('strong', copy.verification),
        checks?.map((c, i) => (history || c.planId === plan?.planId) && checkView(c, !history && i === 0)),
        plan && checks && !checks.some(c => c.planId === plan?.planId) && h('p', copy.noVerification),
        mode.value ? verificationEditor(mode.value, draft.value, busy.value, !!payload(mode.value), submit, () => edit()) : h('div', { class: 'row' },
          (Object.keys(labels) as Mode[]).filter(a => available(a)).map(a => button(labels[a], () => edit(a)))),
        busy.value && h('p', { role: 'status' }, copy.rechecking),
      ])
    }
  },
})
