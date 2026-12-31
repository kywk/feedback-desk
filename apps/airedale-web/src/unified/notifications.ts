import { defineComponent, h, onBeforeUnmount, ref, shallowRef, toRaw, type PropType } from 'vue'
import { list, note, numbers } from '../locale.ts'
import { common } from '../locales/common.ts'
import { notices as t } from '../locales/operations.ts'
import { ApiError, id, uuid, type Schema } from './api.ts'
import { badge, button, mark, select, time } from './controls.ts'
import { facts } from './layout.ts'
import { ticketPage, watchAccess } from './operations.ts'
import type { AdminContext } from './views.ts'

type Policy = Schema['NotificationPolicy']
type Preferences = Schema['NotificationPreferences']
type Change = Schema['SetNotificationPreferences']
type Scope = Change['scope']
const number = numbers()
const path = '/notification-preferences'
const keys = <T extends object>(obj: T) => Object.keys(obj) as (keyof T)[]
const strong = /^"[^"\s]+"$/

function valid(policy: Policy) {
  return policy.channels.includes('in_app') && policy.topics.length > 0 &&
    [policy.channels, policy.topics].every(a => a.length === new Set<string>(a).size) &&
    policy.channels.every(k => Object.hasOwn(t.channel, k)) && policy.topics.every(k => Object.hasOwn(t.topic, k)) &&
    Object.hasOwn(t.importance, policy.minimumImportance) &&
    (policy.mutedUntil === null || Number.isFinite(Date.parse(policy.mutedUntil))) &&
    Number.isSafeInteger(policy.mergeSeconds) && policy.mergeSeconds >= 0 &&
    (policy.escalateAfterSeconds === null || Number.isSafeInteger(policy.escalateAfterSeconds) && policy.escalateAfterSeconds > 0)
}

function summary(p: Policy) {
  return facts([
    [t.channels, list(p.channels.map(k => t.channel[k]))], [t.topics, list(p.topics.map(k => t.topic[k]))],
    [t.minimum, t.importance[p.minimumImportance]], [t.muteSummary, p.mutedUntil ? time(p.mutedUntil) : common.none],
    [t.merge, p.mergeSeconds ? number(p.mergeSeconds) : t.single],
    [t.escalate, p.escalateAfterSeconds === null ? common.disabled : number(p.escalateAfterSeconds)],
  ])
}

function check(label: string, checked: boolean, change: (value: boolean) => void, disabled = false) {
  return h('label', { class: 'ds-check' }, [h('input', { type: 'checkbox', checked, disabled,
    onChange: (e: Event) => change((e.target as HTMLInputElement).checked) }), label])
}

function choices<K extends string>(label: string, labels: Record<K, string>, chosen: K[]) {
  return h('fieldset', [h('legend', label), h('div', { class: 'row' }, keys(labels).map(k =>
    check(labels[k], chosen.includes(k), on => {
      if (on) chosen.push(k)
      else chosen.splice(chosen.indexOf(k), 1)
    }, k === 'in_app')))])
}

function local(at: string | null) {
  if (!at) return ''
  const date = new Date(at)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 19)
}

function editor(p: Policy) {
  const seconds = (label: string, key: 'mergeSeconds' | 'escalateAfterSeconds') => h('label', [label,
    h('input', { type: 'number', min: key === 'mergeSeconds' ? 0 : 1, required: key === 'mergeSeconds',
      value: p[key] ?? '', onInput(e: Event) {
        const input = e.target as HTMLInputElement
        if (key === 'escalateAfterSeconds' && !input.value) p[key] = null
        else p[key] = input.valueAsNumber
      } })])
  return [
    choices(t.channels, t.channel, p.channels), choices(t.topics, t.topic, p.topics),
    h('div', { class: 'row' }, [
      h('label', [t.minimum, select(t.minimum, p.minimumImportance, keys(t.importance).map(value =>
        ({ value, label: t.importance[value] })), v => p.minimumImportance = v as Policy['minimumImportance'])]),
      h('label', [t.mute, h('input', { type: 'datetime-local', step: 1, value: local(p.mutedUntil),
        onChange(e: Event) {
          const value = (e.target as HTMLInputElement).value
          p.mutedUntil = value ? new Date(value).toISOString() : null
        } })]),
      seconds(t.merge, 'mergeSeconds'), seconds(t.escalate, 'escalateAfterSeconds'),
    ]), h('small', t.timing), !valid(p) && h('p', { role: 'alert' }, t.choose),
  ]
}

function notification(ctx: AdminContext, n: Schema['InboxNotification']) {
  const page = ticketPage(ctx, n.ticketId)
  return h('article', { class: 'stack', key: n.notificationId }, [
    h('div', { class: 'row' }, [
      h('h3', t.topic[n.topic]), badge(mark('alert', t.importance[n.importance], n.importance === 'critical' ? 'danger' : 'info')),
      n.escalated && badge(mark('clock', t.escalated, 'warning')),
    ]),
    facts([[t.ticket, n.ticketId], [t.latest, time(n.occurredAt)], [t.escalationTime, n.escalatedAt ? time(n.escalatedAt) : common.none]]),
    h('details', [h('summary', t.merged + ' (' + number(n.sourceEventIds.length) + ')'),
      facts([[t.notification, n.notificationId]]), h('ol', n.sourceEventIds.map(event => h('li', event)))]),
    page && button(t.open, () => ctx.go(page, undefined, n.ticketId)),
  ])
}

export const Notifications = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup({ ctx }) {
    const controller = new AbortController()
    const signal = AbortSignal.any([controller.signal, ctx.signal])
    onBeforeUnmount(() => controller.abort())
    const prefs = shallowRef<Preferences>(), inbox = shallowRef<Schema['InboxPage']>()
    const draft = ref<Policy>(), inherit = ref(false), scope = ref<Scope>('personal')
    const busy = ref(false), message = note(), receipt = ref(''), uncertain = ref(false)
    const { workspaceId, organizationId, userId } = ctx.principal
    let cursors: string[] = [], match = '', operation = ''
    function clear(keepReceipt = false) {
      prefs.value = inbox.value = draft.value = undefined
      if (!keepReceipt) receipt.value = ''
      match = ''
      cursors = []
    }
    signal.addEventListener('abort', () => { clear(); operation = '' }, { once: true })
    function verify() {
      signal.throwIfAborted()
      const { workspace: w, principal: p } = ctx
      if (ctx.page !== 'profile' || !workspaceId || !organizationId || !userId || p.userId !== userId || p.workspaceId !== workspaceId ||
        p.organizationId !== organizationId || p.kind !== 'human' || w.state !== 'active' || !w.roles.length || p.workspaceId !== w.workspaceId ||
        p.organizationId !== w.organizationId || !ctx.allowed.has('profile')) throw new ApiError(403)
    }
    const admin = () => ctx.workspaceAdmin && ctx.workspace.roles.includes('workspace_admin') && prefs.value?.canEditWorkspace === true
    function edit(key: Scope) {
      const data = prefs.value
      if (!data || key === 'workspace' && !admin()) return
      scope.value = key
      inherit.value = key === 'personal' && data.personal === null
      draft.value = structuredClone(data[key] ?? data.workspace)
    }
    async function read() {
      verify()
      const result = await ctx.request<Preferences>(path, { signal })
      verify()
      const d = result.data
      if (!Number.isSafeInteger(d.revision) || d.revision < 1 || !strong.test(result.etag) || d.externalEnabled !== false || !valid(d.workspace) ||
        !valid(d.effective) || d.personal !== null && !valid(d.personal)) throw new ApiError(502)
      return result
    }
    function failure(e: unknown) {
      clear()
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) {
        operation = ''
        uncertain.value = false
        message.value = () => t.denied
      } else if (uncertain.value) message.value = () => t.uncertain
      else if (e instanceof ApiError && [409, 412, 428].includes(e.status)) message.value = () => t.changed
      else message.value = () => t.failed
    }
    async function load(stack: string[] = [], preserve = false) {
      if (busy.value || signal.aborted) return
      busy.value = true
      const old = match
      if (!preserve) clear(true)
      else inbox.value = undefined
      try {
        verify()
        const q = new URLSearchParams({ limit: '20' })
        if (stack.length) q.set('cursor', stack.at(-1)!)
        const [{ data, etag }, page] = await Promise.all([read(), ctx.request<Schema['InboxPage']>('/inbox?' + q, { signal })])
        verify()
        if (page.data.nextCursor && stack.includes(page.data.nextCursor) ||
          new Set(page.data.items.map(n => n.notificationId)).size !== page.data.items.length ||
          page.data.items.some(n => !uuid.test(n.ticketId) || !uuid.test(n.notificationId) ||
            !n.sourceEventIds.length || n.sourceEventIds.some(event => !uuid.test(event)) || new Set(n.sourceEventIds).size !== n.sourceEventIds.length)) throw new ApiError(502)
        prefs.value = data
        match = etag
        cursors = stack
        inbox.value = page.data
        if (!preserve || old !== match) {
          edit(scope.value === 'workspace' && admin() ? 'workspace' : 'personal')
          if (preserve) { receipt.value = ''; message.value = () => t.changed }
        }
      } catch (e) { failure(e) }
      finally { busy.value = false }
    }
    async function reconcile() {
      if (busy.value || signal.aborted) return
      busy.value = true
      let confirmed = false
      try {
        verify()
        // A transport failure can leave no operation ID. Never substitute the idempotency key.
        if (operation) {
          const { data } = await ctx.request<Schema['OperationReceipt']>('/operations/' + id(operation), { signal })
          verify()
          if (data.operationId !== operation || data.action !== 'setNotificationPreferences') throw new ApiError(403)
          if (data.state !== 'recorded' && data.state !== 'failed') throw new ApiError(503)
          confirmed = data.state === 'recorded'
          receipt.value = data.receiptId
        }
        message.value = confirmed ? () => t.saved : operation ? () => t.rejected : () => t.review
        operation = ''
      } catch (e) { failure(e); return }
      finally { busy.value = false }
      await load()
      if (prefs.value) uncertain.value = false
    }
    async function save() {
      if (signal.aborted || busy.value || uncertain.value || !draft.value || !prefs.value ||
        scope.value === 'workspace' && !admin() || !inherit.value && !valid(draft.value)) return
      const { channels, topics, minimumImportance, mutedUntil, mergeSeconds, escalateAfterSeconds } = toRaw(draft.value)
      const policy = { channels: [...channels], topics: [...topics], minimumImportance, mutedUntil, mergeSeconds, escalateAfterSeconds }
      const body: Change = scope.value === 'workspace' ? { scope: 'workspace', policy }
        : { scope: 'personal', policy: inherit.value ? null : policy }
      busy.value = true
      message.value = ''
      receipt.value = ''
      try {
        const fresh = await read()
        if (fresh.etag !== match || body.scope === 'workspace' && (!admin() || !fresh.data.canEditWorkspace)) throw new ApiError(412)
        uncertain.value = true
        const { data } = await ctx.request<Schema['VersionOutcome']>(path, {
          method: 'PUT', key: crypto.randomUUID(), match, body, signal,
        })
        verify()
        operation = uuid.test(data.receipt?.operationId) ? data.receipt.operationId : ''
        if (!operation || data.receipt.state !== 'recorded' || !uuid.test(data.receipt.receiptId) ||
          !uuid.test(data.receipt.eventId) || !uuid.test(data.versionId) || !Number.isSafeInteger(data.revision) || data.revision < 1) throw new ApiError(502)
        receipt.value = data.receipt.receiptId
        operation = ''
        uncertain.value = false
        message.value = () => t.saved
      } catch (e) {
        if (e instanceof ApiError && e.status >= 400 && e.status < 500 && e.status !== 408) uncertain.value = false
        failure(e)
        return
      } finally { busy.value = false }
      await load()
    }
    void load()
    watchAccess(signal, () => { if (prefs.value) void load(cursors, true) })
    return () => {
      if (signal.aborted) return null
      const data = prefs.value, page = inbox.value, p = draft.value
      return h('section', { class: 'ds-panel stack notifications', 'aria-label': t.inbox }, [
        h('div', { class: 'row' }, [h('h2', t.inbox), button(uncertain.value ? t.check : common.reload,
          () => { if (uncertain.value) void reconcile(); else { message.value = receipt.value = ''; void load() } }, false, busy.value)]),
        h('div', { role: 'status' }, busy.value ? common.working : message.value),
        receipt.value && facts([[t.receipt, receipt.value]]),
        data && p && h('details', [h('summary', t.preferences), h('div', { class: 'stack' }, [
          h('p', t.hint), h('h3', t.effective), summary(data.effective),
          h('details', [h('summary', t.workspace), summary(data.workspace)]),
          h('fieldset', { class: 'stack', disabled: busy.value }, [
            h('legend', t.edit),
            admin() ? h('label', [t.scope, select(t.scope, scope.value,
              (['personal', 'workspace'] as const).map(value => ({ value, label: t[value] })), v => edit(v as Scope))]) : h('strong', t.personal),
            scope.value === 'personal' && check(t.inherit, inherit.value, v => inherit.value = v),
            !inherit.value && editor(p),
            button(t.save, save, false, busy.value || !inherit.value && !valid(p) || inherit.value && !data.personal),
          ]),
        ])]),
        page && (page.items.length ? page.items.map(n => notification(ctx, n)) : h('p', { class: 'ds-empty' }, t.empty)),
        page && (cursors.length > 0 || page.nextCursor) && h('div', { class: 'row' }, [
          button(common.previousPage, () => load(cursors.slice(0, -1), true), false, busy.value || !cursors.length),
          button(common.nextPage, () => load([...cursors, page.nextCursor!], true), false, busy.value || !page.nextCursor),
        ]),
      ])
    }
  },
})
