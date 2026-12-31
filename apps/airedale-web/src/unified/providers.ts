import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch, type PropType } from 'vue'
import { ApiError, id, type Schema, type Options } from './api.ts'
import type { AdminContext as PageContext } from './views.ts'
import { badge, button, field, mark, select, time as at } from './controls.ts'
import { available, canTrial, capabilities, detail, kinds, pairable, protocols, registry, roles,
  type Definition, type Target } from './providers-data.ts'
import { check, Define, positive, Register } from './providers-forms.ts'
import './providers.css'
import { copy, instances, modes, reasons, sync } from '../locales/providers.ts'
import { common } from '../locales/common.ts'
import { list, note } from '../locale.ts'

const binding = {
  pending: mark('clock', () => copy.pending), active: mark('check', () => common.enabled, 'success'),
  disabled: mark('pause', () => common.disabled), reconciling: mark('question', () => copy.reconciling, 'warning'),
}
const states = {
  available: mark('check', () => copy.available, 'success'), unavailable: mark('alert', () => common.unavailable, 'danger'),
  stale: mark('clock', () => copy.expired, 'warning'), denied: mark('lock', () => copy.denied, 'warning'),
}
const time = (v: string | null) => v ? at(v) : copy.noRecord
const names = (items: string[]) => list(items.map(c => Object.hasOwn(capabilities, c)
  ? capabilities[c as keyof typeof capabilities] : c)) || common.none
type Instance = Schema['RegistryInstance']
type Sample = Schema['AgentTrial']['sampleId']

export const Providers = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true } },
  setup(p) {
    const rows = shallowRef<Awaited<ReturnType<typeof registry>>>()
    const current = shallowRef<Awaited<ReturnType<typeof detail>>>()
    const pairingHeading = ref<HTMLElement>()
    const busy = ref(false), notice = note(), error = note(), code = ref('')
    const parent = ref(''), confirmed = ref(false), selected = ref(''), sample = ref<Sample>('synthetic_basic')
    const name = ref(''), concurrency = ref('1'), revoke = shallowRef<{ instance: Instance; match: string }>()
    let timer: ReturnType<typeof setTimeout> | undefined
    const controller = new AbortController()
    const signal = AbortSignal.any([p.ctx.signal, controller.signal])
    watch(code, value => {
      if (value) pairingHeading.value?.focus?.()
    }, { flush: 'post' })
    function hide() {
      clearTimeout(timer)
      code.value = ''
    }
    function reset() {
      hide()
      revoke.value = undefined
      selected.value = name.value = ''
      confirmed.value = false
      sample.value = 'synthetic_basic'
      concurrency.value = '1'
    }
    function clear() {
      reset()
      rows.value = current.value = undefined
      parent.value = notice.value = error.value = ''
    }
    signal.addEventListener('abort', clear, { once: true })
    onBeforeUnmount(() => controller.abort())
    const allowed = () => p.ctx.workspaceAdmin && p.ctx.workspace.roles.includes('workspace_admin') &&
      p.ctx.workspace.state === 'active' && p.ctx.principal.kind === 'human'
    watch(allowed, ok => { if (!ok) controller.abort() }, { flush: 'sync' })

    async function load(providerId?: string) {
      const data = await registry(p.ctx.request, signal, p.ctx.workspace.workspaceId)
      signal.throwIfAborted()
      const view = providerId && data.providers.some(row => row.id === providerId)
        ? await detail(p.ctx.request, signal, providerId) : undefined
      signal.throwIfAborted()
      rows.value = data
      current.value = view
      parent.value = view?.provider.binding.parentRef ?? ''
    }
    async function run(task: () => Promise<void>) {
      if (busy.value || signal.aborted || !allowed()) return
      busy.value = true
      notice.value = error.value = ''
      reset()
      try {
        await task()
      } catch (e) {
        if (signal.aborted) return
        clear()
        const status = e instanceof ApiError ? e.status : 0
        if ([409, 412, 428].includes(status)) {
          try {
            await load()
            error.value = () => copy.changed
          } catch {
            if (!signal.aborted) error.value = () => copy.rereadFailed
          }
        } else error.value = [401, 403, 404].includes(status) ? () => copy.accessChanged :
          [400, 422].includes(status) ? () => copy.invalid :
            () => copy.uncertain
      } finally {
        busy.value = false
      }
    }
    const refresh = (providerId?: string) => run(() => load(providerId))
    void refresh()

    async function send<T>(path: string, options: Options) {
      signal.throwIfAborted()
      const result = await p.ctx.request<T>(path, { ...options, signal })
      signal.throwIfAborted()
      return result
    }
    function register(body: Schema['AgentProviderInput']) {
      void run(async () => {
        const { data } = await send<Schema['AgentResource']>('/agent-providers', { method: 'POST', body })
        await load(id(data.resourceId))
        notice.value = () => copy.registered
      })
    }
    function configure(action: 'binding' | 'sync', body: Schema['AgentBindingInput'] | Schema['AgentRevision']) {
      const view = current.value!
      void run(async () => {
        await send(view.path + '/' + action, { method: 'POST', match: view.etag, body })
        await load(view.provider.providerId)
        const provider = current.value?.provider
        if (provider) notice.value = () => binding[provider.binding.state].text + ' · ' + sync[provider.sync.state]
      })
    }
    function define(body: Schema['RegistryDefinitionInput']) {
      void run(async () => {
        const { data } = await send<Schema['RegistryResource']>('/agents', { method: 'POST', body })
        const resource = id(data.resourceId)
        await load(body.providerId)
        notice.value = () => copy.defined(resource)
      })
    }
    async function definition(d: Definition) {
      const path = '/agents/' + id(d.id)
      const { data, etag } = await send<Definition>(path, {})
      if (!etag || data.id !== d.id || data.providerId !== d.providerId || data.role !== d.role ||
          data.targetAlias !== d.targetAlias || data.instructionRevision !== d.instructionRevision ||
          data.capabilities.join() !== d.capabilities.join()) throw new ApiError(412)
      return { path, match: etag }
    }
    function trial(d: Definition) {
      const body: Schema['AgentTrial'] = { definitionId: d.id, sampleId: sample.value, confirmed: true }
      void run(async () => {
        const { match } = await definition(d)
        const { data } = await send<Schema['AgentDecision']>('/agent-trials', { method: 'POST', match, body })
        notice.value = () => [copy.trialRun, reasons[data.reason as keyof typeof reasons] ?? copy.checkReceipt, modes[data.mode]].join(' · ')
      })
    }
    function pair(d: Definition) {
      const body: Schema['RegistryPairing'] = { instanceName: name.value.trim(), concurrency: Number(concurrency.value) }
      const expires = Date.now() + 600000
      void run(async () => {
        const { path, match } = await definition(d)
        const { data } = await send<Schema['RegistryIssued']>(path + '/pairings', { method: 'POST', match, body })
        await load(d.providerId)
        const pending = rows.value?.instances.some(i => i.id === data.resourceId && i.definitionId === d.id && i.state === 'pending')
        if (pending && data.code && expires > Date.now()) {
          code.value = data.code
          timer = setTimeout(hide, expires - Date.now())
          notice.value = () => copy.instanceCreated(body.instanceName)
        } else notice.value = () => copy.codeHidden
      })
    }
    function inspect(i: Instance) {
      void run(async () => {
        const { data, etag } = await send<Instance>('/agent-instances/' + id(i.id), {})
        if (!etag || data.id !== i.id || data.definitionId !== i.definitionId || data.version !== i.version ||
            data.state !== i.state || data.state === 'revoked') throw new ApiError(412)
        revoke.value = { instance: data, match: etag }
      })
    }
    function remove(i: Instance, match: string) {
      const providerId = current.value?.provider.providerId
      void run(async () => {
        await send('/agent-instances/' + id(i.id), { method: 'DELETE', match })
        await load(providerId)
        notice.value = () => copy.instanceRevoked(i.instanceName)
      })
    }

    function instanceRow(i: Instance) {
      const pending = revoke.value
      return h('div', { key: i.id, class: 'stack providers-line' }, [
        h('p', i.instanceName + ' · ' + instances[i.state] + copy.instance(i.concurrency, time(i.lastSeenAt))),
        h('code', i.id),
        i.state !== 'revoked' && (pending?.instance.id === i.id ? [
          h('p', copy.revokeHint),
          h('div', { class: 'row' }, [
            button(copy.confirmRevoke, () => remove(i, pending.match)), button(common.cancel, reset),
          ]),
        ] : button(copy.revoke, () => inspect(i))),
      ])
    }
    function agent(d: Definition, pairing: boolean, trialAllowed: boolean) {
      const valid = /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$/.test(name.value.trim()) && positive(concurrency.value)
      return h('article', { class: 'stack providers-line', key: d.id }, [
        h('strong', [roles[d.role], ' · ', d.targetAlias || copy.claimInstance, copy.revision(d.instructionRevision)]),
        h('p', names(d.capabilities)),
        h('p', [copy.definitionId, h('code', d.id)]),
        selected.value !== d.id ? (pairing || trialAllowed) && button(pairing ? copy.pair : copy.setupTrial, () => {
          reset()
          selected.value = d.id
        }) : h('div', { class: 'stack narrow' }, [
          pairing ? [
            field(copy.instanceName, name.value, v => name.value = v),
            h('p', copy.nameHint),
            field(copy.concurrency, concurrency.value, v => concurrency.value = v),
          ] : [
            h('label', [copy.sample, select(copy.sample, sample.value, [
              { value: 'synthetic_basic', label: copy.basic }, { value: 'synthetic_deep', label: copy.deep },
            ], v => sample.value = v as Sample)]),
            h('p', copy.destination + ' · ' + kinds[current.value!.provider.registration.kind] + ' / ' + d.targetAlias + ' · ' + d.providerId),
            h('p', copy.trialHint),
          ],
          h('div', { class: 'row' }, [
            pairing ? button(copy.issueCode, () => pair(d), true, !valid) : button(copy.confirmTrial, () => trial(d), true),
            button(common.cancel, reset),
          ]),
        ]),
        ...rows.value!.instances.filter(i => i.definitionId === d.id).map(instanceRow),
      ])
    }
    function target(t: Target, providerId: string, ready: boolean) {
      return h('article', { key: t.alias, class: 'stack providers-line' }, [
        h('strong', t.name + ' · ' + t.alias),
        h('p', [badge(states[t.state]), ' ' + modes[t.mode] + ' · ' + time(t.lastSuccessAt)]),
        t.description && h('p', t.description),
        h('p', copy.target(list(t.roles.map(r => roles[r])) || common.none, names(t.capabilities))),
        ready && available(t) && h('details', [
          h('summary', copy.setupAgent), h(Define, { providerId, target: t, save: define }),
        ]),
      ])
    }
    function service(view: NonNullable<typeof current.value>) {
      const { provider: item, targets } = view
      const { providerId, registration: reg, binding: b, sync: s } = item
      const active = b.state === 'active', ready = active && s.state === 'ready'
      const local = pairable(item), corgi = reg.kind === 'corgi'
      const parentRef = parent.value.trim()
      const change = !!b.parentRef && parentRef !== b.parentRef
      const valid = !corgi || (/^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,199}$/.test(parentRef) && (!change || confirmed.value))
      const defs = rows.value!.definitions.filter(d => d.providerId === providerId)
      return h('div', { class: 'stack', key: providerId + '/' + item.version }, [
        h('section', { class: 'ds-panel stack' }, [
          h('h2', kinds[reg.kind] + ' · ' + protocols[reg.protocol]),
          h('p', [badge(binding[b.state]), ' ' + sync[s.state] + ' · ' + copy.succeededAt(time(s.lastSuccessAt))]),
          h('details', [h('summary', copy.grantId), h('code', reg.grantId)]),
          (!ready || !targets.length) && h('p', copy.notVerified),
          (s.state === 'failed' || s.state === 'stale') && h('p', copy.checkGrant),
          corgi && [
            h('p', copy.enableHint),
            h('p', copy.projects(b.parentRef || copy.notSet, b.subprojectRef || copy.notBound)),
            field(copy.parent, parent.value, v => { parent.value = v; confirmed.value = false }),
            change && check(copy.confirmParent, confirmed.value, v => confirmed.value = v),
          ],
          h('div', { class: 'row' }, [
            (!active || change) && button(change ? copy.changeParent : copy.enable, () => configure('binding', {
              enabled: true, ...(corgi ? { parentRef } : {}), ...(change ? { confirmParentChange: true } : {}),
            }), true, !valid),
            active && !local && button(copy.syncCatalog, () => configure('sync', { version: item.version }), false, change || s.state === 'syncing'),
          ]),
          (active || b.state === 'reconciling') && h('details', [
            h('summary', copy.disableService), h('p', copy.disableHint(defs.length)),
            button(copy.confirmDisable, () => configure('binding', { enabled: false })),
          ]),
        ]),
        local ? ready && h('section', { class: 'ds-panel stack' }, [
          h('h2', copy.claiming), h('p', copy.claimingHint), h(Define, { providerId, save: define }),
        ]) : h('section', { class: 'ds-panel stack' }, [
          h('h2', copy.catalog),
          !ready && h('p', copy.notReady),
          ready && !targets.length && h('p', copy.noTarget),
          ...targets.map(t => target(t, providerId, ready)),
        ]),
        h('section', { class: 'ds-panel stack' }, [
          h('h2', copy.definitions),
          !defs.length && h('p', copy.noAgent),
          !local && h('p', copy.trialOnly),
          ...defs.map(d => agent(d, local && ready, !local && ready && canTrial(d, targets))),
          button(copy.toRules, () => p.ctx.go('settings', 'policy')),
        ]),
      ])
    }
    return () => {
      if (!allowed() || signal.aborted) return h('p', copy.noPermission)
      const data = rows.value
      return h('div', { class: 'providers stack' }, [
        h('div', { class: 'row' }, [
          button(common.reload, () => refresh(current.value?.provider.providerId), false, busy.value),
          h('p', { role: 'status' }, busy.value ? common.working : notice.value),
        ]),
        error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
        code.value && h('section', { class: 'ds-panel stack' }, [
          h('h2', { ref: pairingHeading, tabindex: -1 }, copy.pairingCode), h('p', copy.pairingHint),
          h('code', code.value), button(copy.closeCode, hide),
        ]),
        data && h('div', { class: 'stack', inert: busy.value }, [
          h('section', { class: 'ds-panel stack' }, [
            h('h2', copy.title),
            !data.providers.length && h('p', copy.noService),
            ...data.providers.map(row => {
              const grant = data.grants.find(g => g.grantId === row.grantId)
              return h('div', { class: 'row providers-line', key: row.id }, [
                h('span', { class: 'grow' }, [
                  grant?.serviceName || kinds[row.kind], ' · ', protocols[row.protocol], row.enabled ? copy.enabledNote : copy.notEnabled,
                  h('br'), h('code', row.id),
                ]),
                button(copy.manage, () => refresh(row.id), current.value?.provider.providerId === row.id),
              ])
            }),
          ]),
          current.value && service(current.value),
          h(Register, { key: data.providers.length + '/' + data.grants.map(g => g.grantId).join(), grants: data.grants,
            used: data.providers.map(r => r.grantId), known: data.knownGrants, save: register }),
        ]),
      ])
    }
  },
})
