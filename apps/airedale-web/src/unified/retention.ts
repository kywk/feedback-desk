import { defineComponent, h, ref, shallowRef, watch, type PropType } from 'vue'
import type { operations } from '@airedale/airedale-client/unified'
import { ApiError, uuid } from './api.ts'
import { button } from './controls.ts'
import type { AdminContext } from './views.ts'
import { input } from './workspace-fields.ts'
import { copy } from '../locales/retention.ts'
import { common } from '../locales/common.ts'
import { dates, note } from '../locale.ts'

type Policy = operations['readRetention']['responses'][200]['content']['application/json']
type Preview = operations['previewCleanup']['responses'][202]['content']['application/json']
type Receipt = operations['executeCleanup']['responses'][202]['content']['application/json']
type Actions = {
  policy: 'setRetention'
  'organization-policy': 'setOrganizationRetention'
  hold: 'holdResource'
  preview: 'previewCleanup'
  execute: 'executeCleanup'
}
type Change = {
  [K in keyof Actions]: [K, operations[Actions[K]]['requestBody']['content']['application/json']]
}[keyof Actions]

const ticket = /^[\da-f]{8}-[\da-f]{4}-7[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/i
const validDays = (days: number) => Number.isInteger(days) && days >= 1 && days <= 3650
const value = (event: Event) => (event.target as HTMLInputElement).value

const moment = dates({ dateStyle: 'short', timeStyle: 'medium' })
const clock = dates({ timeStyle: 'medium' })

function permitted(ctx: AdminContext) {
  const { workspace: w, organization: o, principal: p } = ctx
  return !ctx.signal.aborted && p.kind === 'human' && o.state === 'active' && w.state === 'active' &&
    o.organizationId === w.organizationId && p.organizationId === o.organizationId && p.workspaceId === w.workspaceId &&
    (ctx.page === 'system' ? ctx.orgAdmin : ctx.page === 'settings' && ctx.workspaceAdmin && w.roles.includes('workspace_admin'))
}

export const Retention = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup(props) {
    const state = shallowRef<Policy & { etag: string }>()
    const preview = shallowRef<Preview & { before: string; expires: number }>()
    const busy = ref(false), message = note(), error = note(), confirmed = ref(false)
    const days = ref(''), resource = ref(''), before = ref('')
    let timer: ReturnType<typeof setTimeout> | undefined
    let controller: AbortController

    function discard() {
      clearTimeout(timer)
      preview.value = undefined
      confirmed.value = false
    }
    function clear() {
      discard()
      state.value = undefined
      days.value = resource.value = before.value = ''
      message.value = ''
    }
    function expire() {
      discard()
      error.value = () => copy.previewExpired
    }
    async function run(change?: Change) {
      const ctx = props.ctx, signal = controller.signal
      if (signal.aborted || busy.value) return
      busy.value = true
      error.value = message.value = ''
      try {
        if (!permitted(ctx)) throw new ApiError(403)
        if (change) {
          const [action, body] = change
          if (!state.value || (action === 'organization-policy') !== (ctx.page === 'system')) throw new ApiError(403)
          const options = { method: action.endsWith('policy') ? 'PUT' as const : 'POST' as const,
            match: state.value.etag, expected: 202, body, signal }
          const path = '/retention/' + action
          discard()
          if (action === 'preview') {
            if (Number(days.value) !== state.value.days || resource.value.trim()) return
            const expires = Date.now() + 5 * 60_000
            const { data } = await ctx.request<Preview>(path, options)
            signal.throwIfAborted()
            if (!permitted(ctx)) throw new ApiError(403)
            if (!uuid.test(data.previewId) || !Number.isSafeInteger(data.count) || data.count < 0 || data.count > 100) throw new ApiError(502)
            if (expires <= Date.now()) return expire()
            preview.value = { ...data, before: body.before, expires }
            timer = setTimeout(expire, expires - Date.now())
            return
          }
          const { data } = await ctx.request<Receipt>(path, options)
          signal.throwIfAborted()
          if (!uuid.test(data.receiptId)) throw new ApiError(502)
          clear()
          message.value = () => copy.accepted(data.receiptId)
        }
        const { data, etag } = await ctx.request<Policy>('/retention', { signal })
        signal.throwIfAborted()
        if (!permitted(ctx)) throw new ApiError(403)
        if (!/^"[^"\s]+"$/.test(etag) || !validDays(data.days) || !Array.isArray(data.holds) ||
          !data.holds.every(id => ticket.test(id))) throw new ApiError(502)
        state.value = { ...data, etag }
        days.value = ctx.page === 'system' ? '' : String(data.days)
      } catch (e) {
        if (signal.aborted) return
        const code = e instanceof ApiError ? e.status : 0
        clear()
        error.value = [401, 403, 404].includes(code) ? () => copy.accessChanged :
          [409, 412, 428].includes(code) ? () => copy.stale :
          [400, 422].includes(code) ? () => copy.invalid : () => copy.uncertain
      } finally {
        if (!signal.aborted) busy.value = false
      }
    }

    watch(() => props.ctx, (ctx, _, cleanup) => {
      const current = new AbortController()
      controller = current
      const stop = () => { current.abort(); clear() }
      ctx.signal.addEventListener('abort', stop, { once: true })
      cleanup(() => { ctx.signal.removeEventListener('abort', stop); stop() })
      busy.value = false
      void run()
    }, { immediate: true })

    return () => {
      const ctx = props.ctx, policy = state.value, plan = preview.value
      const org = ctx.page === 'system'
      const change = (...command: Change) => {
        if (!policy || policy !== state.value || ctx !== props.ctx) return
        const [action, body] = command
        if ('days' in body && !validDays(body.days)) return
        if (action === 'hold' && !ticket.test(body.resourceId)) return
        void run(command)
      }
      const id = resource.value.trim().toLowerCase()
      const cutoff = Date.parse(before.value)
      const pending = Number(days.value) !== policy?.days || !!id
      return h('div', { class: 'workspace-admin narrow stack', 'aria-busy': busy.value }, [
        error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
        message.value && h('p', { role: 'status' }, message.value),
        busy.value && h('p', { role: 'status' }, copy.processing),
        !busy.value && !policy && button(common.reload, ctx.reload),
        policy && h('div', { class: 'stack', inert: busy.value }, [
          h('section', { class: 'ds-panel stack' }, [
            h('h2', org ? copy.orgTitle(ctx.organization.name) : copy.workspaceTitle(ctx.workspace.name)),
            h('p', copy.effective(ctx.workspace.name, policy.days)),
            input(org ? copy.orgDays : copy.days, 'days', {
              type: 'number', min: 1, max: 3650, value: days.value,
              onInput(e: Event) { discard(); days.value = value(e) },
            }),
            button(org ? copy.saveOrg : copy.saveWorkspace, () =>
              change(org ? 'organization-policy' : 'policy', { days: Number(days.value) }), true, !validDays(Number(days.value))),
          ]),
          !org && h('section', { class: 'ds-panel stack' }, [
            h('h2', copy.holds(policy.holds.length)),
            h('p', copy.holdHint),
            input(copy.ticketId, 'resource', { value: resource.value,
              onInput(e: Event) { discard(); resource.value = value(e) } }),
            button(copy.hold, () => change('hold', { resourceId: id, held: true }), false,
              !ticket.test(id) || policy.holds.includes(id)),
            ...policy.holds.map(resourceId => h('div', { class: 'row', key: resourceId }, [
              h('code', resourceId), button(copy.release, () => change('hold', { resourceId, held: false })),
            ])),
          ]),
          !org && h('section', { class: 'ds-panel stack' }, [
            h('h2', copy.cleanup),
            h('p', copy.cleanupHint),
            input(copy.before, 'before', { type: 'datetime-local', value: before.value,
              onInput(e: Event) { discard(); before.value = value(e) } }),
            pending && h('p', copy.pending),
            button(copy.preview, () => {
              if (cutoff <= Date.now()) change('preview', { before: new Date(cutoff).toISOString() })
            }, false, pending || !Number.isFinite(cutoff) || cutoff > Date.now()),
            plan && h('div', { class: 'stack' }, [
              h('p', { role: 'status' }, copy.plan(ctx.workspace.name, policy.days, moment(new Date(plan.before)), plan.count, clock(new Date(plan.expires)))),
              plan.count > 0 && input(copy.confirm, 'confirm', { type: 'checkbox',
                checked: confirmed.value, onChange(e: Event) { confirmed.value = (e.target as HTMLInputElement).checked } }),
              plan.count > 0 && button(copy.execute, () => {
                if (!confirmed.value || plan !== preview.value) return
                if (Date.now() >= plan.expires) return expire()
                change('execute', { previewId: plan.previewId })
              }, true, !confirmed.value),
            ]),
          ]),
        ]),
      ])
    }
  },
})
