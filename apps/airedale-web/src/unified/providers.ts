import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch, type PropType } from 'vue'
import { ApiError, id, type Schema, type Options } from './api.ts'
import type { AdminContext as PageContext } from './views.ts'
import { badge, button, field, mark, select, time as at } from './controls.ts'
import { available, canTrial, capabilities, detail, kinds, pairable, protocols, registry, roles,
  type Definition, type Target } from './providers-data.ts'
import { check, Define, positive, Register } from './providers-forms.ts'
import './providers.css'

const binding = {
  pending: mark('clock', '待授權'), active: mark('check', '已啟用', 'success'),
  disabled: mark('pause', '已停用'), reconciling: mark('question', '待對帳', 'warning'),
}
const sync = { never: '尚未同步', syncing: '同步中', ready: '同步完成', stale: '目錄過期', failed: '同步失敗' }
const states = {
  available: mark('check', '可用', 'success'), unavailable: mark('alert', '無法使用', 'danger'),
  stale: mark('clock', '已過期', 'warning'), denied: mark('lock', '缺少派工權限', 'warning'),
}
const modes = { consultation: '諮詢草稿，須人工確認', execution: '執行', disabled: '停用', manual: '人工處理' }
const instances = { pending: '待配對', expired: '已過期', paired: '已配對', revoked: '已撤銷' }
const reasons = new Map(Object.entries({
  synthetic_completed: '完成', synthetic_draft: '取得草稿', synthetic_failed: '失敗', synthetic_running: '執行中，請先對帳',
  synthetic_unsent: '未送出', synthetic_cancelled: '已取消', synthetic_unknown: '結果不明，請先對帳',
}))
const time = (v: string | null) => v ? at(v) : '無紀錄'
const names = (items: string[]) => items.map(c => Object.hasOwn(capabilities, c)
  ? capabilities[c as keyof typeof capabilities] : c).join('、') || '無'
type Instance = Schema['RegistryInstance']
type Sample = Schema['AgentTrial']['sampleId']

export const Providers = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true } },
  setup(p) {
    const rows = shallowRef<Awaited<ReturnType<typeof registry>>>()
    const current = shallowRef<Awaited<ReturnType<typeof detail>>>()
    const pairingHeading = ref<HTMLElement>()
    const busy = ref(false), notice = ref(''), error = ref(''), code = ref('')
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
            error.value = '版本已變更或操作衝突，已重讀清單。請重新選擇服務。'
          } catch {
            if (!signal.aborted) error.value = '無法重讀清單，請確認權限。'
          }
        } else error.value = [401, 403, 404].includes(status) ? '授權或資料已變更，請確認權限並重新讀取。' :
          [400, 422].includes(status) ? '設定不符，請重新讀取並確認角色、能力與授權。' :
            '無法確認結果，請重新讀取並對帳，避免重複送出。'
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
        notice.value = '已登記服務，請確認授權後啟用。'
      })
    }
    function configure(action: 'binding' | 'sync', body: Schema['AgentBindingInput'] | Schema['AgentRevision']) {
      const view = current.value!
      void run(async () => {
        await send(view.path + '/' + action, { method: 'POST', match: view.etag, body })
        await load(view.provider.providerId)
        const provider = current.value?.provider
        if (provider) notice.value = binding[provider.binding.state].text + ' · ' + sync[provider.sync.state]
      })
    }
    function define(body: Schema['RegistryDefinitionInput']) {
      void run(async () => {
        const { data } = await send<Schema['RegistryResource']>('/agents', { method: 'POST', body })
        await load(body.providerId)
        notice.value = '已登記 Agent，定義 ID ' + id(data.resourceId)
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
        notice.value = '合成試跑 · ' + (reasons.get(data.reason) ?? '請查核收據') + ' · ' + modes[data.mode]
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
          notice.value = '已建立實例 ' + body.instanceName
        } else notice.value = '實例已登記，配對碼無法再次顯示。請查核實例狀態。'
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
        notice.value = '已撤銷實例 ' + i.instanceName
      })
    }

    function instanceRow(i: Instance) {
      const pending = revoke.value
      return h('div', { key: i.id, class: 'stack providers-line' }, [
        h('p', i.instanceName + ' · ' + instances[i.state] + ' · 並行上限 ' + i.concurrency + ' · 最後連線 ' + time(i.lastSeenAt)),
        h('code', i.id),
        i.state !== 'revoked' && (pending?.instance.id === i.id ? [
          h('p', '撤銷後配對碼及實例授權立即失效，執行中的任務將停止。'),
          h('div', { class: 'row' }, [
            button('確認撤銷', () => remove(i, pending.match)), button('取消', reset),
          ]),
        ] : button('撤銷實例', () => inspect(i))),
      ])
    }
    function agent(d: Definition, pairing: boolean, trialAllowed: boolean) {
      const valid = /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$/.test(name.value.trim()) && positive(concurrency.value)
      return h('article', { class: 'stack providers-line', key: d.id }, [
        h('strong', [roles[d.role], ' · ', d.targetAlias || '領件實例', ' · 指令版本 ' + d.instructionRevision]),
        h('p', names(d.capabilities)),
        h('p', ['定義 ID ', h('code', d.id)]),
        selected.value !== d.id ? (pairing || trialAllowed) && button(pairing ? '配對實例' : '設定試跑', () => {
          reset()
          selected.value = d.id
        }) : h('div', { class: 'stack narrow' }, [
          pairing ? [
            field('實例名稱', name.value, v => name.value = v),
            h('p', '限 1 至 63 個英數字、句點、底線或連字號，以英數字開頭。'),
            field('並行上限', concurrency.value, v => concurrency.value = v),
          ] : [
            h('label', ['合成範例', select('合成範例', sample.value, [
              { value: 'synthetic_basic', label: '基本分析' }, { value: 'synthetic_deep', label: '深入分析' },
            ], v => sample.value = v as Sample)]),
            h('p', '目的地 · ' + kinds[current.value!.provider.registration.kind] + ' / ' + d.targetAlias + ' · ' + d.providerId),
            h('p', '僅傳送合成範例，可能產生費用。用量另計，目前費用未知，不修改正式工單。'),
          ],
          h('div', { class: 'row' }, [
            pairing ? button('核發配對碼', () => pair(d), true, !valid) : button('確認試跑', () => trial(d), true),
            button('取消', reset),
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
        h('p', '角色 ' + (t.roles.map(r => roles[r]).join('、') || '無') + ' ｜ 能力 ' + names(t.capabilities)),
        ready && available(t) && h('details', [
          h('summary', '設定 Agent 角色與能力'), h(Define, { providerId, target: t, save: define }),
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
          h('p', [badge(binding[b.state]), ' ' + sync[s.state] + ' · 最後成功 ' + time(s.lastSuccessAt)]),
          h('details', [h('summary', '授權識別碼'), h('code', reg.grantId)]),
          (!ready || !targets.length) && h('p', '派工權限尚未驗證，可繼續人工處理。'),
          (s.state === 'failed' || s.state === 'stale') && h('p', '請核對組織授權及連線，再重新同步。'),
          corgi && [
            h('p', '啟用時會在指定母案下建立或取回工作區子專案。'),
            h('p', '目前母案 ' + (b.parentRef || '未指定') + ' · 子專案 ' + (b.subprojectRef || '尚未綁定')),
            field('Corgi 母案識別碼', parent.value, v => { parent.value = v; confirmed.value = false }),
            change && check('確認更換母案，既有角色須重新核對', confirmed.value, v => confirmed.value = v),
          ],
          h('div', { class: 'row' }, [
            (!active || change) && button(change ? '更換母案' : '授權並啟用', () => configure('binding', {
              enabled: true, ...(corgi ? { parentRef } : {}), ...(change ? { confirmParentChange: true } : {}),
            }), true, !valid),
            active && !local && button('同步目錄', () => configure('sync', { version: item.version }), false, change || s.state === 'syncing'),
          ]),
          (active || b.state === 'reconciling') && h('details', [
            h('summary', '停用服務'), h('p', '停止新派工，影響 ' + defs.length + ' 筆定義。保留歷史及遠端資料，請另查在途任務。'),
            button('確認停用', () => configure('binding', { enabled: false })),
          ]),
        ]),
        local ? ready && h('section', { class: 'ds-panel stack' }, [
          h('h2', '領件 Agent'), h('p', '登記角色後，為每個實例個別配對。'), h(Define, { providerId, save: define }),
        ]) : h('section', { class: 'ds-panel stack' }, [
          h('h2', '目錄與能力'),
          !ready && h('p', '目錄尚未就緒，舊資料僅供查看。可繼續人工處理。'),
          ready && !targets.length && h('p', '目前沒有可見目標，請核對探索授權。'),
          ...targets.map(t => target(t, providerId, ready)),
        ]),
        h('section', { class: 'ds-panel stack' }, [
          h('h2', 'Agent 定義與實例'),
          !defs.length && h('p', '尚未登記 Agent。'),
          !local && h('p', '僅能試跑目前目錄中可派工的 PM 定義。'),
          ...defs.map(d => agent(d, local && ready, !local && ready && canTrial(d, targets))),
          button('前往派工設定', () => p.ctx.go('settings', 'policy')),
        ]),
      ])
    }
    return () => {
      if (!allowed() || signal.aborted) return h('p', '需要有效的工作區管理權限。')
      const data = rows.value
      return h('div', { class: 'providers stack' }, [
        h('div', { class: 'row' }, [
          button('重新讀取', () => refresh(current.value?.provider.providerId), false, busy.value),
          h('p', { role: 'status' }, busy.value ? '處理中…' : notice.value),
        ]),
        error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
        code.value && h('section', { class: 'ds-panel stack' }, [
          h('h2', { ref: pairingHeading, tabindex: -1 }, '一次性配對碼'), h('p', '有效期 10 分鐘，僅顯示一次。請安全交付實例，關閉後無法取回。'),
          h('code', code.value), button('關閉配對碼', hide),
        ]),
        data && h('div', { class: 'stack', inert: busy.value }, [
          h('section', { class: 'ds-panel stack' }, [
            h('h2', '工作區 AI 服務'),
            !data.providers.length && h('p', '尚未設定 AI，仍可人工處理。'),
            ...data.providers.map(row => {
              const grant = data.grants.find(g => g.grantId === row.grantId)
              return h('div', { class: 'row providers-line', key: row.id }, [
                h('span', { class: 'grow' }, [
                  grant?.serviceName || kinds[row.kind], ' · ', protocols[row.protocol], row.enabled ? ' · 已啟用' : ' · 未啟用',
                  h('br'), h('code', row.id),
                ]),
                button('管理服務', () => refresh(row.id), current.value?.provider.providerId === row.id),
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
