import { defineComponent, h, nextTick, ref, shallowRef, watch, type PropType } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button } from './controls.ts'
import type { AdminContext } from './views.ts'
import './vault.css'

type Secret = Schema['Secret']
type Edit = { kind: 'new'; provider: Secret['provider'] }
  | { kind: 'rotate'; current: Secret; match: string }
  | { kind: 'master'; version: string; match: string }

const names = { builtin: '內建秘密', external: '外部參照' }
const validVersion = (value: string) => typeof value === 'string' && /^[A-Za-z0-9._-]{1,64}$/.test(value)

function metadata({ secretId, provider, keyVersion, rotatedAt }: Secret): Secret {
  if ((provider !== 'builtin' && provider !== 'external') || !validVersion(keyVersion))
    throw new ApiError(502)
  return { secretId: id(secretId), provider, keyVersion, rotatedAt }
}

function strongTag(tag: string) {
  if (!/^"[^"\s]+"$/.test(tag)) throw new ApiError(428)
  return tag
}

export const Vault = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup(p) {
    const rows = shallowRef<Secret[]>([])
    const cursor = ref<string | null>(null)
    const master = shallowRef<{ version: string; match: string }>()
    const edit = shallowRef<Edit>()
    const input = shallowRef<HTMLInputElement>()
    const confirmed = shallowRef<HTMLInputElement>()
    const busy = ref(false), ready = ref(false), message = ref(''), error = ref('')
    const human = () => p.ctx.principal.kind === 'human' && p.ctx.workspace.state === 'active'
    const org = () => human() && p.ctx.orgAdmin && p.ctx.organization.state === 'active'
    const platform = () => human() && p.ctx.principal.platformAdmin
    let scope: AbortSignal

    function close() {
      if (input.value) input.value.value = ''
      if (confirmed.value) confirmed.value.checked = false
      edit.value = undefined
    }
    function clear() {
      close()
      rows.value = []
      master.value = undefined
      cursor.value = null
      ready.value = busy.value = false
      message.value = error.value = ''
    }
    async function run(action: (signal: AbortSignal) => Promise<void>) {
      if (scope.aborted || busy.value || !(org() || platform())) return
      const signal = scope
      busy.value = true
      message.value = error.value = ''
      try {
        await action(signal)
      } catch (e) {
        if (signal.aborted) return
        clear()
        const code = e instanceof ApiError ? e.status : 0
        error.value = [401, 403, 404].includes(code) ? '權限或資料已變更，請重新驗證。' :
          [409, 412, 428].includes(code) ? '版本已變更或無法核對，請重新讀取並確認影響。' :
          [400, 413, 422].includes(code) ? '請重新讀取並檢查輸入或預置版本。' :
            '無法確認 Vault 狀態。請重新讀取，確認結果後再操作。'
      } finally {
        if (!signal.aborted) busy.value = false
      }
    }
    async function list(signal: AbortSignal) {
      const suffix = cursor.value ? '?cursor=' + encodeURIComponent(cursor.value) : ''
      const { data } = await p.ctx.orgRequest<Schema['SecretPage']>('/secrets' + suffix, { signal })
      signal.throwIfAborted()
      // A newly created secret can also appear on a later page.
      const byId = new Map(rows.value.map(row => [row.secretId, row]))
      for (const row of data.items) byId.set(row.secretId, metadata(row))
      rows.value = [...byId.values()]
      cursor.value = data.nextCursor
    }
    async function readMaster(signal: AbortSignal) {
      const { data, etag } = await p.ctx.platformRequest<Schema['MasterKey']>('/master-key', { signal })
      signal.throwIfAborted()
      if (!validVersion(data.keyVersion)) throw new ApiError(502)
      master.value = { version: data.keyVersion, match: strongTag(etag) }
    }
    function load() {
      if (busy.value || scope.aborted) return
      clear()
      return run(async signal => {
        if (org()) await list(signal)
        signal.throwIfAborted()
        if (platform()) await readMaster(signal)
        signal.throwIfAborted()
        ready.value = true
      })
    }
    watch(() => [p.ctx, p.ctx.signal, p.ctx.principal.userId, p.ctx.organization.organizationId,
      p.ctx.workspace.workspaceId, org(), platform()], (_, __, cleanup) => {
      const local = new AbortController()
      scope = AbortSignal.any([local.signal, p.ctx.signal])
      scope.addEventListener('abort', clear, { once: true })
      cleanup(() => local.abort())
      load()
    }, { immediate: true, flush: 'sync' })

    function open(target: Edit) {
      if (!ready.value || scope.aborted) return
      close()
      message.value = error.value = ''
      edit.value = target
      nextTick(() => input.value?.focus())
    }
    function rotate(row: Secret) {
      return run(async signal => {
        const { data, etag } = await p.ctx.orgRequest<Secret>('/secrets/' + row.secretId, { signal })
        signal.throwIfAborted()
        if (data.secretId !== row.secretId || data.provider !== row.provider || data.keyVersion !== row.keyVersion)
          throw new ApiError(412)
        open({ kind: 'rotate', current: metadata(data), match: strongTag(etag) })
      })
    }

    // Keep write-only fields out of Vue state, including retry and validation paths.
    function submit(event: Event, target: Edit) {
      event.preventDefault()
      if (target !== edit.value || !ready.value || busy.value || scope.aborted ||
          !input.value || !confirmed.value?.checked || !(target.kind === 'master' ? platform() : org())) return
      const value = input.value.value
      close()
      if (target.kind === 'master') {
        if (!validVersion(value) || value === target.version) {
          error.value = '請輸入不同的預置版本代號。'
          return
        }
        return run(async signal => {
          const body: Schema['RotateMasterKey'] = { targetVersion: value }
          await p.ctx.platformRequest('/master-key/rotate', { method: 'POST', signal, body, match: target.match })
          signal.throwIfAborted()
          await readMaster(signal)
          signal.throwIfAborted()
          message.value = '已輪替主版本並重新讀取。'
        })
      }
      const provider = target.kind === 'new' ? target.provider : target.current.provider
      if (!value.trim() || (provider === 'external' && !/^[A-Za-z0-9_./:-]+$/.test(value))) {
        error.value = '秘密不可空白，外部參照只能使用英數字與 _ . / : -。請重新輸入。'
        return
      }
      const body: Schema['SecretInput'] = provider === 'builtin' ? { provider, value } : { provider, secretRef: value }
      const current = target.kind === 'rotate' ? target.current : undefined
      return run(async signal => {
        const path = current ? '/secrets/' + current.secretId + '/rotate' : '/secrets'
        const { data } = await p.ctx.orgRequest<Secret>(path, {
          method: 'POST', signal, body, match: target.kind === 'rotate' ? target.match : undefined,
        })
        signal.throwIfAborted()
        const saved = metadata(data)
        if (saved.provider !== provider || (current && saved.secretId !== current.secretId)) throw new ApiError(502)
        rows.value = [saved, ...rows.value.filter(row => row.secretId !== saved.secretId)]
        message.value = (current ? '已輪替秘密，請更新相關連線並測試。' : '已新增秘密。') + '識別碼 ' + saved.secretId
      })
    }

    function editor(target: Edit) {
      const isMaster = target.kind === 'master'
      const external = target.kind === 'rotate' ? target.current.provider === 'external' :
        target.kind === 'new' && target.provider === 'external'
      const title = isMaster ? '輪替主版本' : target.kind === 'rotate' ? '輪替秘密' : '新增' + names[target.provider]
      return h('form', { class: 'panel stack narrow', autocomplete: 'off',
        onSubmit: (event: Event) => submit(event, target) }, [
        h('h2', title),
        isMaster ? h('p', '目前主版本 ' + target.version + '。變更影響全平台後續寫入，既有密文仍需原主金鑰。請保留舊版。') :
          h('p', p.ctx.organization.name + ' · ' + (target.kind === 'rotate' ?
            target.current.secretId + '（版本 ' + target.current.keyVersion + '）。舊版將失效，使用它的連線可能中斷，請更新連線並重新測試。' :
            '建立後只顯示識別碼與版本資訊，不會自動授權連線。')),
        h('label', [isMaster ? '已預置的目標版本代號（請勿輸入主金鑰）' : external ? '已核准的外部秘密參照' : '新秘密值',
          h('input', { ref: input, type: isMaster ? 'text' : 'password', required: true,
            autocomplete: 'off', spellcheck: false, autocapitalize: 'off' })]),
        h('label', { class: 'row' }, [h('input', { ref: confirmed, type: 'checkbox', required: true }),
          '我已取得授權並確認上述影響']),
        h('div', { class: 'row' }, [h('button', { type: 'submit', class: 'primary' }, '確認' + title), button('取消', close)]),
      ])
    }

    return () => scope.aborted ? null : h('section', { class: 'vault stack', 'aria-busy': busy.value }, [
      error.value && h('p', { class: 'notice', role: 'alert' }, error.value),
      h('div', { role: 'status' }, busy.value ? '正在處理…' : message.value),
      !(org() || platform()) ? h('p', '目前沒有 Vault 管理權限。') :
        edit.value ? editor(edit.value) : [
          button('重新讀取', load, false, busy.value),
          ready.value && org() && h('section', { class: 'panel stack' }, [
            h('h2', p.ctx.organization.name + ' · 組織秘密'),
            h('div', { class: 'row' }, (['builtin', 'external'] as const).map(provider =>
              button('新增' + names[provider], () => open({ kind: 'new', provider }), provider === 'builtin', busy.value))),
            !rows.value.length && h('p', '尚未建立秘密。'),
            ...rows.value.map(row => h('article', { key: row.secretId }, [
              h('div', [h('strong', names[row.provider]), h('div', '識別碼 ' + row.secretId),
                h('div', '版本 ' + row.keyVersion),
                row.rotatedAt && h('div', '上次輪替 ' + new Date(row.rotatedAt).toLocaleString('zh-TW'))]),
              h('button', { type: 'button', disabled: busy.value, 'aria-label': '輪替秘密 ' + row.secretId,
                onClick: () => rotate(row) }, '輪替秘密'),
            ])),
            cursor.value && button('載入更多', () => run(list), false, busy.value),
          ]),
          ready.value && platform() && master.value && h('section', { class: 'panel stack' }, [
            h('h2', '平台主金鑰'),
            h('div', { class: 'row' }, ['目前主版本 ' + master.value.version,
              button('輪替主版本', () => open({ kind: 'master', ...master.value! }), false, busy.value)]),
          ]),
        ],
    ])
  },
})
