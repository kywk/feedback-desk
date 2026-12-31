import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch, type PropType, type VNodeChild } from 'vue'
import type { operations } from '@airedale/airedale-client/unified'
import { ApiError, uuid, type Schema, type Options } from './api.ts'
import { button } from './controls.ts'
import type { AdminContext } from './views.ts'
import { analysisEditor, budgetEditor, rolePicker, rulesEditor, type Role } from './policy-editor.ts'
import './policy.css'
import { copy } from '../locales/policy.ts'
import { common } from '../locales/common.ts'
import { list, type Text, note } from '../locale.ts'

type Budget = operations['replaceBudget']['requestBody']['content']['application/json']
type Rule = Schema['AgentRuleView']
type Snapshot<T> = { data: T; etag: string }
const unique = (values: unknown[]) => new Set(values).size === values.length
const validCurrency = (code: string) => /^[A-Z]{3}$/.test(code)
function definitions(rows: Schema['AnalysisPolicy']['routes'] | Rule['candidates']) {
  const ids = rows.map(r => r.definitionId.toLowerCase())
  return ids.every(id => uuid.test(id)) && unique(ids)
}

function meter(m: Schema['AgentMeter']) {
  const source = m.source === 'managed' ? copy.managed : m.source === 'external' ? copy.external : m.source === 'corgi' ? 'Corgi' : copy.other
  const tokens = m.unit === 'tokens'
  const unit = tokens ? copy.tokens : copy.cost
  const code = m.currency && validCurrency(m.currency) ? m.currency : ''
  const value = m.quality === 'unknown' || m.amount === null ? copy.unknown :
    (m.quality === 'estimated' ? copy.estimated : copy.measured) + ' ' + m.amount + (tokens ? '' : ' ' + code + copy.fraction)
  return h('li', [m.trial ? copy.trial : copy.production, ' · ', source, ' · ', unit, ' ', value,
    uuid.test(m.attemptId) && h('small', copy.runId(m.attemptId))])
}

export const Policy = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup(props) {
    const denied = ref(false)
    const role = ref<Role>('pm')
    const usage = shallowRef<Schema['AgentMeterPage']>()
    const usageBusy = ref(false), usageError = note()
    const seen = new Set<string>()
    const ctx = props.ctx
    const allowed = () => !denied.value && props.ctx === ctx && !ctx.signal.aborted &&
      ctx.workspaceAdmin && ctx.principal.kind === 'human' && ctx.workspace.state === 'active'

    function revoke() {
      denied.value = true
      usage.value = undefined
      analysis.clear()
      budget.clear()
      rules.clear()
    }
    function lost(e: unknown) {
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) revoke()
      return !allowed()
    }

    function section<T>(read: () => Promise<Snapshot<T>>) {
      const current = shallowRef<Snapshot<T>>()
      const busy = ref(false), message = note()
      function clear() { current.value = undefined }
      async function load(text: Text = '') {
        if (!allowed()) return
        busy.value = true
        clear()
        message.value = ''
        try {
          const result = await read()
          if (!allowed()) return
          if (!/^"[^"\s]+"$/.test(result.etag)) throw new ApiError(428)
          current.value = result
          message.value = text
        } catch (e) {
          if (!lost(e)) message.value = () => copy.loadFailed
        } finally { busy.value = false }
      }
      async function save(path: string, options: Options, text: Text) {
        if (!allowed() || busy.value || !current.value) return
        busy.value = true
        message.value = ''
        try {
          await ctx.request(path, { ...options, match: current.value.etag, key: crypto.randomUUID() })
        } catch (e) {
          if (lost(e)) return
          if (e instanceof ApiError && [400, 422].includes(e.status)) {
            message.value = () => copy.invalid
            busy.value = false
            return
          }
          text = e instanceof ApiError && [409, 412, 428].includes(e.status)
            ? () => copy.conflict : () => copy.uncertain
        }
        await load(text)
      }
      function panel(title: string, render: (data: T) => VNodeChild[], header?: VNodeChild) {
        return h('section', { class: 'ds-panel stack' }, [
          h('h2', title), header,
          h('div', { role: 'status' }, busy.value ? common.working : message.value),
          current.value ? h('fieldset', { disabled: busy.value, class: 'policy-body stack' }, render(current.value.data))
            : !busy.value && button(copy.reload(title), () => load()),
        ])
      }
      return { current, clear, busy, message, load, save, panel }
    }

    const analysis = section(() => ctx.request<Schema['AnalysisPolicyView']>('/analysis-policy'))
    const budget = section(() => ctx.request<Budget>('/budget'))
    const rules = section(async () => {
      const target = role.value
      const read = (state: string) => ctx.request<Rule>('/agent-rules?role=' + target + '&phase=' + target + '&state=' + state)
      const [draft, active] = await Promise.all([read('draft'), read('active')])
      if (draft.etag !== active.etag || [draft, active].some(r => r.data.role !== target || r.data.phase !== target))
        throw new ApiError(409)
      return { data: { draft: draft.data, active: active.data }, etag: draft.etag }
    })
    // Keep the reviewed server snapshot separate from editable fields.
    const policy = ref<Schema['AnalysisPolicy']>()
    const limits = ref<Budget>()
    const candidates = ref<Rule['candidates']>([])
    watch(analysis.current, r => { policy.value = r && structuredClone(r.data.policy) }, { flush: 'sync' })
    watch(budget.current, r => { limits.value = r && structuredClone(r.data) }, { flush: 'sync' })
    watch(rules.current, r => { candidates.value = r ? structuredClone(r.data.draft.candidates) : [] }, { flush: 'sync' })

    async function readUsage(cursor = '') {
      if (usageBusy.value || !allowed()) return
      usageBusy.value = true
      usageError.value = ''
      if (!cursor) seen.clear()
      try {
        const { data } = await ctx.request<Schema['AgentMeterPage']>('/agent-usage' +
          (cursor ? '?' + new URLSearchParams({ cursor }) : ''))
        if (!allowed()) return
        if (data.nextCursor && seen.has(data.nextCursor)) throw new ApiError(409)
        if (data.nextCursor) seen.add(data.nextCursor)
        usage.value = data
      } catch (e) {
        if (!lost(e)) {
          usage.value = undefined
          usageError.value = () => copy.usageFailed
        }
      } finally { usageBusy.value = false }
    }
    if (allowed()) {
      ctx.signal.addEventListener('abort', revoke, { once: true })
      onBeforeUnmount(() => {
        ctx.signal.removeEventListener('abort', revoke)
        revoke()
      })
      void analysis.load()
      void budget.load()
      void rules.load()
      void readUsage()
    }

    function form(label: string, children: VNodeChild[], submit: () => void) {
      return h('form', { class: 'stack', onSubmit(e: Event) { e.preventDefault(); submit() } },
        [...children, h('button', { type: 'submit', class: 'primary' }, label)])
    }
    function ruleView({ draft, active }: { draft: Rule; active: Rule }) {
      const rows = candidates.value
      const changed = JSON.stringify(rows) !== JSON.stringify(draft.candidates)
      const canActivate = !changed && draft.version > active.version
      return [
        h('p', copy.versions(active.version, draft.version)),
        h('details', [h('summary', copy.candidates(active.candidates.length)),
          ...active.candidates.map(c => h('p', [c.definitionId, copy.order(c.priority), c.fallback ? copy.fallback : '',
            ' · ' + c.dataLevel + ' · ' + c.tokenLimit + ' ' + copy.tokenUnit + ' · ' + c.costLimit + ' ' + c.currency + copy.fraction,
            copy.tools(list(c.tools) || common.none), copy.repositories(list(c.repositoryIds) || common.none),
            copy.abilities(list(c.capabilities)), copy.types(list(c.ticketTypes) || copy.anyType)])),
        ]),
        form(copy.saveDraft, rulesEditor(role.value, rows, budget.current.value?.data.currency ?? 'USD'), () => {
          if (draft !== rules.current.value?.data.draft) return
          const clean = rows.map(c => ({
            ...c, tools: c.tools.map(s => s.trim()), capabilities: c.capabilities.map(s => s.trim()),
            repositoryIds: c.repositoryIds.map(s => s.trim()), ticketTypes: c.ticketTypes.map(s => s.trim()),
          }))
          if (!definitions(clean) || !unique(clean.map(c => c.priority)) || clean.some(c =>
            !validCurrency(c.currency) || c.repositoryIds.some(id => !uuid.test(id)) ||
            [c.tools, c.capabilities, c.repositoryIds, c.ticketTypes].some(a => a.includes('') || !unique(a)))) {
            rules.message.value = () => copy.rulesInvalid
            return
          }
          void rules.save('/agent-rules', { method: 'POST', body: {
            role: draft.role, phase: draft.phase, candidates: clean,
          } }, () => copy.draftSaved)
        }),
        changed && h('p', copy.discardHint),
        button(copy.activate(draft.version), () => {
          if (canActivate && draft === rules.current.value?.data.draft &&
              JSON.stringify(candidates.value) === JSON.stringify(draft.candidates))
            void rules.save('/agent-rules/activate', { method: 'POST', body: {
            role: draft.role, phase: draft.phase, version: draft.version,
          } }, () => copy.activated)
        }, false, !canActivate),
      ]
    }
    return () => {
      if (!allowed()) return h('p', { role: 'alert' }, copy.denied)
      const page = usage.value
      return h('div', { class: 'policy stack' }, [
        h('p', copy.manualHint),
        !ctx.workspace.autoTriage && h('p', { class: 'notice' }, copy.triageOff),
        analysis.panel(copy.analysisPolicy, view => {
          const p = policy.value!
          return [
            h('p', copy.current(view.policyRevision) + ' · ' + (view.policy.enabled ? common.enabled : common.disabled)),
            form(copy.savePolicy, analysisEditor(p), () => {
              if (view !== analysis.current.value?.data) return
              if (!definitions(p.routes) || !/^(0|[1-9]\d{0,11})(\.\d{1,8})?$/.test(p.costLimit)) {
                analysis.message.value = () => copy.policyInvalid
                return
              }
              void analysis.save('/analysis-policy', { method: 'PUT', body: p }, () => copy.policySaved)
            }),
          ]
        }),
        rules.panel(copy.rules, ruleView, h('fieldset', { class: 'policy-body', disabled: rules.busy.value },
          [rolePicker(copy.ruleRole, role.value, v => {
            if (rules.busy.value || role.value === v) return
            role.value = v
            void rules.load()
          })])),
        budget.panel(copy.budget, () => [form(copy.saveBudget, budgetEditor(limits.value!), () => {
          if (!validCurrency(limits.value!.currency)) {
            budget.message.value = () => copy.currencyInvalid
            return
          }
          void budget.save('/budget', { method: 'PUT', body: limits.value, expected: 202 }, () => copy.budgetSaved)
        })]),
        h('section', { class: 'ds-panel stack' }, [
          h('h2', copy.usage),
          h('div', { role: 'status' }, usageBusy.value ? common.reading : usageError.value),
          page && (page.items.length ? h('ul', page.items.map(meter)) : h('p', copy.noUsage)),
          h('div', { class: 'row' }, [
            button(copy.firstPage, () => readUsage(), false, usageBusy.value),
            page?.nextCursor && button(copy.nextUsage, () => readUsage(page.nextCursor!), false, usageBusy.value),
          ]),
        ]),
      ])
    }
  },
})
