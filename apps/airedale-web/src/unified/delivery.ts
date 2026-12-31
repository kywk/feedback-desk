import { defineComponent, h, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch, type PropType } from 'vue'
import { note } from '../locale.ts'
import { text as t } from '../locales/delivery.ts'
import { common } from '../locales/common.ts'
import { copy, labels } from '../locales/repair.ts'
import { ApiError, id, type Schema } from './api.ts'
import { button, select } from './controls.ts'
import { facts, tabList, tabPanel } from './layout.ts'
import { failure, post, sameTicket, workflow } from './work-data.ts'
import { readTicket } from './desk-data.ts'
import { useRunDialog } from './run-dialog.ts'
import { blank, checkView, verificationEditor, verificationPayload, type Mode } from './repair.ts'
import { check, planForm, validId } from './delivery-forms.ts'
import { allowedSteps, digest, itemId, keyOf, readDelivery, ready, sameStep, strong, type Gate, type Row, type View } from './delivery-data.ts'
import { buildInfo, decisions, environmentInfo, gitInfo, overview, status, stepName, targetInfo, trail } from './delivery-evidence.ts'
import type { PageContext } from './views.ts'

type Tab = Schema['DeliveryGap']['tab']
type Command = Schema['PlanDelivery'] | Schema['DeliveryDecision'] | Schema['DeliveryAction']
const tabs = ['git', 'ci_cd', 'acceptance'] as const

export const Engineering = defineComponent({
  props: {
    ctx: { type: Object as PropType<PageContext>, required: true },
    ticket: { type: Object as PropType<Schema['TicketDetail']>, required: true },
    etag: { type: String, required: true },
    signal: { type: Object as PropType<AbortSignal>, required: true },
  },
  emits: ['denied', 'reload', 'close'],
  setup(p, { emit }) {
    const { ctx, ticket, etag } = p
    const path = '/tickets/' + id(ticket.ticketId)
    const controller = new AbortController()
    const signal = AbortSignal.any([controller.signal, p.signal, ctx.signal])
    const snapshot = shallowRef<Awaited<ReturnType<typeof readDelivery>>>()
    const resolution = shallowRef<{ data: Schema['ResolutionResolution']; etag: string }>()
    const tab = ref<Tab>('git'), selected = ref(''), environment = ref('')
    const panel = ref<HTMLElement>(), focusEnv = ref<HTMLElement>()
    const planner = shallowRef<ReturnType<typeof planForm>>()
    const mode = ref<Mode>(), draft = ref(blank()), confirmed = ref(false)
    const busy = ref(false), message = note()
    const developer = () => ctx.workspace.roles.includes('developer')
    const authorized = () => !signal.aborted && ctx.principal.kind === 'human' && ctx.page !== 'reports'
      && ctx.principal.workspaceId === ctx.workspace.workspaceId && ctx.principal.organizationId === ctx.workspace.organizationId
      && ctx.workspace.state === 'active' && (developer() || ctx.workspace.roles.includes('reviewer'))
    const active = (v: View) => authorized() && v.source === 'open' && ['open', 'reopened'].includes(ticket.sourceState)
      && ticket.control === 'active' && !ticket.closureReason
    const dialog = useRunDialog(ctx, signal, fail, () => void refresh())
    function reset() {
      mode.value = planner.value = resolution.value = undefined
      draft.value = blank()
      confirmed.value = false
    }
    function clear() {
      reset()
      snapshot.value = undefined
      selected.value = environment.value = ''
      dialog.clear()
    }
    signal.addEventListener('abort', clear, { once: true })
    onBeforeUnmount(() => controller.abort())
    watch(() => [p.ctx, p.ticket, p.signal, p.etag, authorized(), developer()], () => controller.abort())
    function fail(e: unknown) {
      if (signal.aborted) return
      clear()
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) {
        controller.abort()
        emit('denied')
      } else message.value = () => failure(e)
    }
    async function read() {
      if (!authorized()) throw new ApiError(403)
      const result = await readDelivery(ctx, ticket, signal)
      if (!authorized()) throw new ApiError(403)
      return result
    }
    async function readResolution(v: View) {
      const result = await ctx.request<Schema['ResolutionResolution']>(path + '/resolution', { signal })
      signal.throwIfAborted()
      if (!authorized() || result.data.ticketId !== ticket.ticketId) throw new ApiError(403)
      if (!strong.test(result.etag) || result.data.inputRevision !== ticket.inputRevision ||
        result.data.deliveryRevision !== v.revision) throw new ApiError(412)
      return result
    }
    async function refresh(silent = false) {
      if (busy.value || signal.aborted) return
      busy.value = true
      if (!silent) message.value = ''
      try {
        const latest = await read()
        if (silent && latest.etag === snapshot.value?.etag && latest.data.revision === snapshot.value.data.revision) return
        reset()
        dialog.clear()
        snapshot.value = latest
        if (tab.value === 'acceptance' && latest.data.planId && developer() && ticket.sourceKind === 'builtin')
          resolution.value = await readResolution(latest.data)
      } catch (e) { fail(e) }
      finally { busy.value = false }
    }
    const recheck = () => { if (document.visibilityState === 'visible') void refresh(true) }
    onMounted(() => {
      void refresh()
      if (typeof document === 'undefined') return
      document.addEventListener('visibilitychange', recheck, { signal })
      const timer = setInterval(recheck, 60000)
      signal.addEventListener('abort', () => clearInterval(timer), { once: true })
    })

    async function send(body: Command | Schema['ResolutionVerify'] | Schema['ResolutionInvitation']) {
      const before = snapshot.value, res = resolution.value
      if (busy.value || !before || !active(before.data)) return
      busy.value = true
      message.value = ''
      let submitted = false
      try {
        const fresh = await readTicket(ctx, ticket.ticketId, signal)
        if (!strong.test(etag) || fresh.etag !== etag || !sameTicket(workflow(fresh.ticket), before.data.ticket) ||
          fresh.ticket.control !== ticket.control || fresh.ticket.sourceState !== ticket.sourceState) throw new ApiError(412)
        const latest = await read()
        const v = latest.data
        if (latest.etag !== before.etag || before.data.revision !== v.revision || before.data.planId !== v.planId ||
          before.data.evidenceDigest !== v.evidenceDigest || !active(v)) throw new ApiError(412)
        if ('synthetic' in body) {
          if (!('gate' in body) && !developer()) throw new ApiError(403)
          if ('step' in body && !v.rows.some(r => r.target.repositoryId === body.repositoryId &&
            itemId(r) === body.expected.current.workItemId && allowedSteps(v, r).some(s => sameStep(s, body.step))))
            throw new ApiError(412)
          const suffix = 'targets' in body ? 'plans' : 'step' in body ? 'actions' : 'decisions'
          submitted = true
          const result = await post<Schema['VersionOutcome']>(ctx.request, path + '/deliveries/' + suffix, latest.etag, body, 200, signal)
          if (result.receipt?.state !== 'recorded' || !validId(result.receipt.receiptId) ||
            !validId(result.receipt.operationId) || !Number.isSafeInteger(result.revision) || result.revision <= v.revision) throw new ApiError(502)
          reset()
          const updated = await read()
          if (updated.data.revision < result.revision) throw new ApiError(502)
          snapshot.value = updated
          if (tab.value === 'acceptance' && developer() && ticket.sourceKind === 'builtin')
            resolution.value = await readResolution(updated.data)
          message.value = () => t.done + ' · ' + result.receipt.receiptId
        } else {
          const invite = 'version' in body
          if (!developer() || !res || body.planId !== v.planId || body.deliveryRevision !== v.revision ||
            invite && (!ready(v) || !fresh.ticket.allowedActions.includes('request_confirmation') ||
              body.version !== v.deploymentDigest || body.evidenceDigest !== v.evidenceDigest)) throw new ApiError(412)
          const latestResolution = await readResolution(v)
          if (latestResolution.etag !== res.etag) throw new ApiError(412)
          submitted = true
          const receipt = await post<Schema['AnalysisReceipt']>(ctx.request, path + (invite ? '/invitations' : '/verifications'),
            res.etag, body, 202, signal)
          if (receipt.resourceId !== ticket.ticketId) throw new ApiError(403)
          clear()
          emit('reload', receipt.state === 'reconciling' ? () => copy.reconcile : () => t.done)
        }
      } catch (e) {
        fail(e)
        if (submitted && !signal.aborted && (!(e instanceof ApiError) || e.status >= 500 || !e.status)) {
          message.value = () => t.unknownWrite
          try {
            const reconciled = await read()
            if (reconciled.data.revision > before.data.revision) snapshot.value = reconciled
          } catch (readError) { fail(readError) }
        }
      } finally { busy.value = false }
    }

    async function choose(key: Tab, row?: Row, env = '') {
      if (busy.value) return
      reset()
      tab.value = key
      if (row) selected.value = keyOf(row)
      environment.value = env
      if (key === 'acceptance') await refresh()
      await nextTick()
      if (row) (env && focusEnv.value || panel.value)?.focus()
    }
    function decision(v: View, gate: Gate) {
      if (!active(v) || v.acceptance !== 'pending' || !v.planId || !digest.test(v.evidenceDigest ?? '')) return
      if (gate.kind !== 'plan' && v.rows.some(r => r.target.repositoryId === gate.repositoryId &&
        itemId(r) === gate.workItemId && r.state === 'sent_unknown')) return
      const { ticket, planId, evidenceDigest } = v
      const env = gate.kind === 'environment' && v.rows.find(r => r.target.repositoryId === gate.repositoryId &&
        itemId(r) === gate.workItemId)?.environments.find(e => e.environmentId === gate.environmentId)
      return h('div', { class: 'row' }, (['approve', 'reject'] as const).map(decision =>
        button(t[decision] + ' · ' + t[gate.kind] + (env ? ' · ' + t[env.tier] : ''), () => {
          if (confirmed.value) void send({ synthetic: true, confirmed: true, ticket, planId, evidenceDigest: evidenceDigest!, gate, decision })
        }, false, !confirmed.value)))
    }
    function acceptance(v: View) {
      const res = resolution.value
      if (!res || !v.planId) return []
      const checks = res.data.checks.filter(c => c.planId === v.planId)
      const environments = [...new Map(v.rows.flatMap(r => r.environments.map(e => [e.environmentId, e] as const))).values()]
      const env = environments.find(e => e.environmentId === (environment.value || checks[0]?.environmentId)) ?? environments[0]
      const c = checks.find(c => c.environmentId === env?.environmentId)
      const base = { planId: v.planId, environmentId: env?.environmentId, deliveryRevision: v.revision }
      function payload(action: Mode) {
        if (action === 'invite') {
          const summary = draft.value.summary.trim()
          const steps = [...new Set(draft.value.steps.split('\n').map(v => v.trim()).filter(Boolean))]
          if (summary && steps.length && ready(v) && v.deploymentDigest && v.evidenceDigest)
            return { ...base, summary, steps, version: v.deploymentDigest, evidenceDigest: v.evidenceDigest }
          return
        }
        return verificationPayload(action, draft.value, base, c)
      }
      const actions: Mode[] = ['inspect']
      if (c?.mode === 'inspect' && c.state === 'deployed' && !c.invited) actions.push('manual', 'whippet')
      if (ready(v) && ticket.allowedActions.includes('request_confirmation')) actions.push('invite')
      const action = mode.value
      return [
        ...checks.map((check, i) => checkView(check, i === 0)),
        active(v) && v.acceptance === 'pending' && env && validId(env.environmentId) && [
          h('label', [t.selectEnv, select(t.selectEnv, env.environmentId,
            environments.map(e => ({ value: e.environmentId, label: t[e.tier] + ' · ' + e.environmentId })),
            value => { environment.value = value; mode.value = undefined; draft.value = blank() })]),
          action ? verificationEditor(action, draft.value, busy.value, !!payload(action), () => {
            const body = payload(action)
            if (body) void send(body)
          }, () => mode.value = undefined, true) : h('div', { class: 'row' }, actions.map(a =>
            button(labels[a], () => { mode.value = a; draft.value = blank() }))),
        ],
      ]
    }

    function detail(v: View, r: Row) {
      const { repositoryId, expected } = r.target
      const pair = { repositoryId, workItemId: itemId(r) }
      const steps = active(v) && developer() ? allowedSteps(v, r) : []
      return h('section', { class: 'stack', ref: panel, tabindex: -1 }, [
        h('h3', repositoryId + ' · ' + t[r.state]), targetInfo(r),
        v.gaps.length > 0 && h('div', { class: 'stack' }, [h('strong', t.gaps), ...v.gaps.map(g => {
          const row = v.rows.find(a => itemId(a) === g.workItemId && a.target.repositoryId === g.repositoryId)!
          const env = row.environments.find(e => e.environmentId === g.environmentId)
          return button([t[g.reason], g.repositoryId, g.workItemId, env && t[env.tier], g.environmentId].filter(Boolean).join(' · '),
            () => choose(g.tab, row, g.environmentId))
        })]),
        tabList('delivery', t.title, tabs.map(key => ({ key, label: t[key] })), tab.value, key => void choose(key)),
        tabPanel('delivery', tab.value, [
          tab.value === 'git' && [...gitInfo(r), decision(v, { ...pair, kind: 'review' }), decision(v, { ...pair, kind: 'merge' })],
          tab.value === 'ci_cd' && [buildInfo(r.ci), ...r.environments.map(e =>
            h('section', { class: 'ds-group', tabindex: -1, key: e.environmentId,
              ref: environment.value === e.environmentId ? focusEnv : undefined }, [
              h('h4', t[e.tier]), environmentInfo(e),
              e.gate !== 'automatic' && decision(v, { ...pair, kind: 'environment', environmentId: e.environmentId }),
            ]))],
          tab.value === 'acceptance' && [
            facts([[t.acceptanceProofId, v.acceptanceProofId ?? common.none], [t.sourceProofId, v.sourceProofId ?? common.none]]),
            ...acceptance(v),
          ],
          h('div', { class: 'row' }, steps.filter(s => tab.value === ('environmentId' in s || s.action === 'build' ? 'ci_cd' : 'git'))
            .map(step => button(stepName(step), () => send({ synthetic: true, planId: v.planId!, expected, repositoryId, step })))),
          ...trail(v, r, dialog.open), ...decisions(v),
        ]),
      ])
    }
    return () => {
      if (!authorized()) return null
      const v = snapshot.value?.data
      const row = v?.rows.find(r => keyOf(r) === selected.value) ?? v?.rows[0]
      return h('section', { class: 'stack', 'aria-label': t.title }, [
        h('h3', t.title), h('p', t.synthetic),
        h('div', { class: 'row' }, [button(t.refresh, () => refresh(), false, busy.value),
          button(t.close, () => emit('close'), false, busy.value)]),
        busy.value && h('p', { role: 'status' }, common.working),
        message.value && h('p', { role: v ? 'status' : 'alert' }, message.value),
        v && h('fieldset', { disabled: busy.value, class: 'stack' }, [
          facts([[t.dev, status(v.development)], [t.delivery, status(v.delivery)], [t.humanAcceptance, status(v.acceptance)], [t.source, status(v.source)]]),
          planner.value ? planner.value(send, reset) : [
            active(v) && developer() && !!ticket.workItems?.length && v.acceptance === 'pending' &&
              button(t.newPlan, () => { reset(); planner.value = planForm(v, ticket.workItems!) }),
            row && [
              facts([[t.planId, v.planId], [t.requirementVersionId, v.requirementVersionId],
                [t.evidenceDigest, v.evidenceDigest], [t.deploymentDigest, v.deploymentDigest ?? t.noEvidence]]),
              v.acceptance === 'pending' && !ready(v) && h('strong', t.blockedHint),
              overview(v, ticket.workItems!, r => void choose('git', r), row),
              h('p', t.humanHint),
              active(v) && v.acceptance === 'pending' && check(t.confirm, confirmed.value, yes => confirmed.value = yes),
              decision(v, { kind: 'plan' }),
              detail(v, row),
            ],
          ],
        ]),
        dialog.render(t.back),
      ])
    }
  },
})
