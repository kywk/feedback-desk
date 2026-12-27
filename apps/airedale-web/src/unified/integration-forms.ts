import { h, reactive, ref } from 'vue'
import { button, field, select } from './controls.ts'
import { uuid, type Schema } from './api.ts'

type Connection = Schema['Connection']
type Grant = Schema['Grant']
type Config = Schema['AnalysisRepositoryInput']
type Rule = Schema['AnalysisRule']
export const kinds = { jira: 'Jira', gitlab: 'GitLab', git: 'Git', llm: 'LLM', mcp: 'MCP',
  bridge: 'Bridge', corgi: 'Corgi', a2a: 'A2A', whippet: 'Whippet' }
export const actions = { read: '讀取', sync: '同步', webhook: '接收 Webhook', comment: '留言', update: '更新',
  push: '推送', merge_request: '建立合併請求', discover: '探索', invoke: '呼叫', cancel: '取消任務', create_subproject: '建立子專案' }
export const modes = { api: 'API', webhook: 'Webhook', hybrid: '混合' }
const keys = <T extends object>(o: T) => Object.keys(o) as (keyof T & string)[]
function choice<T extends string>(label: string, value: T, names: Record<T, string>, change: (v: T) => void) {
  return h('label', [label, select(label, value, keys(names).map(value => ({ value, label: names[value] })),
    v => change(v as T))])
}
function check(label: string, checked: boolean, change: (v: boolean) => void) {
  return h('label', { class: 'integration-check' }, [
    h('input', { type: 'checkbox', checked, onChange: (e: Event) => change((e.target as HTMLInputElement).checked) }), label,
  ])
}
function safeUrl(value: string, ssh = false) {
  if (!/^https:\/\//.test(value) && !(ssh && value.startsWith('ssh://'))) return false
  if (/[?#%\\\s]/.test(value) || !URL.canParse(value)) return false
  const url = new URL(value)
  return !!url.hostname && !url.username && !url.password
}
export function connectionForm(space: string, secrets: Schema['Secret'][], old?: Connection) {
  const d = reactive<Schema['ConnectionInput']>({ kind: old?.kind ?? 'git', name: old?.name ?? '',
    endpoint: old?.endpoint ?? '', secretRef: old?.secretRef ?? '', authScheme: old?.authScheme ?? 'bearer' })
  const enabled = ref(old?.enabled ?? true), personal = ref(true)
  return {
    body() {
      if (!d.name.trim() || !safeUrl(d.endpoint) || !secrets.some(s => s.secretId === d.secretRef)) return
      const base = { name: d.name.trim(), endpoint: d.endpoint, secretRef: d.secretRef,
        ...(d.kind === 'a2a' && { authScheme: d.authScheme }) }
      return old ? { ...base, enabled: enabled.value } satisfies Schema['UpdateConnection']
        : { ...base, kind: d.kind, ...(personal.value && { privateWorkspaceId: space }) } satisfies Schema['ConnectionInput']
    },
    render: () => [
      field('連線名稱', d.name, v => d.name = v),
      old ? h('strong', kinds[d.kind]) : choice('連線類型', d.kind, kinds, v => d.kind = v),
      field('已核准的 HTTPS 端點（不可含帳密或查詢參數）', d.endpoint, v => d.endpoint = v.trim()),
      d.kind === 'a2a' && choice('驗證方式', d.authScheme!, { bearer: 'Bearer', api_key: 'API Key' }, v => d.authScheme = v),
      h('label', ['保管庫憑證', select('保管庫憑證', String(secrets.findIndex(s => s.secretId === d.secretRef)),
        [{ value: '-1', label: '請選擇憑證' }, ...secrets.map((s, i) => ({ value: String(i),
          label: (s.provider === 'builtin' ? '內建' : '外部') + ' · 末八碼 ' + s.secretId.slice(-8) }))],
        v => d.secretRef = secrets[Number(v)]?.secretId ?? '')]),
      !secrets.length && h('p', '請先到保管庫建立憑證。'),
      old ? check('啟用連線', enabled.value, v => enabled.value = v)
        : check('限目前工作區使用', personal.value, v => personal.value = v),
      old && (old.endpoint !== d.endpoint || !enabled.value) && h('p', { role: 'alert' }, '更換端點或停用會使既有授權失效。'),
    ],
  }
}

export function grantForm(c: Connection) {
  const d = reactive<Schema['GrantInput']>({ connectionId: c.connectionId, resourceRef: '', mode: 'api', actions: [] })
  return {
    body: () => d.resourceRef.trim() && d.actions.length ? { ...d, resourceRef: d.resourceRef.trim() } : undefined,
    render: () => [
      field('資源識別（專案或程式庫路徑）', d.resourceRef, v => d.resourceRef = v),
      choice('授權模式', d.mode!, modes, v => d.mode = v),
      h('fieldset', [h('legend', '允許操作（至少一項）'), h('div', { class: 'row' },
        keys(actions).map(a => check(actions[a], d.actions.includes(a),
          yes => d.actions = yes ? [...d.actions, a] : d.actions.filter(x => x !== a))))]),
    ],
  }
}

const defaultRule = (): Rule => ({ action: 'read', effect: 'deny', pathPattern: '', riskFloor: 0,
  sources: [], modules: [], keywords: [] })
const ruleActions = { read: '讀取', search: '搜尋', modify: '修改', command: '執行指令', test: '測試', commit: '提交', mr: '合併請求' }
function lines(label: string, items: string[], update: (items: string[]) => void) {
  return field(label, items.join('\n'), v => update(v ? v.split('\n') : []), true)
}
function rule(r: Rule, i: number, rules: Rule[]) {
  return h('fieldset', { class: 'stack' }, [
    h('legend', '存取規則 ' + (i + 1)),
    choice('操作', r.action, ruleActions, v => r.action = v),
    choice('效果', r.effect, { deny: '拒絕', allow: '允許' }, v => r.effect = v),
    field('相對路徑模式', r.pathPattern, v => r.pathPattern = v),
    h('label', ['風險下限', select('風險下限', String(r.riskFloor), ['0', '1', '2', '3', '4'], v => r.riskFloor = Number(v))]),
    lines('來源 ID', r.sources, v => r.sources = v),
    lines('模組', r.modules, v => r.modules = v),
    lines('關鍵字', r.keywords, v => r.keywords = v),
    rules.length > 1 && button('移除規則 ' + (i + 1), () => rules.splice(i, 1)),
  ])
}
export const repoModes = { remote: '遠端', local: '本機', external: '外部執行個體' }
const locator = { remote: '程式庫網址（HTTPS 或 SSH，不含帳密）', local: '核准根目錄下的絕對路徑', external: '外部程式庫代號' }
export function repositoryForm(grants: Grant[], repos: Schema['AnalysisRepository'][], old?: Schema['AnalysisRepository']) {
  const d = reactive<Config>(old ? structuredClone(old.config) : { name: '', purpose: '', mode: 'remote', locator: '',
    baseBranch: '', stack: [], dependencies: [], rules: [defaultRule()] })
  const available = grants.filter(g => !g.revokedAt && g.actions.includes('read') && g.mode !== 'webhook')
  return {
    body() {
      if (![d.name, d.purpose, d.locator, d.baseBranch].every(v => v.trim()) || !d.rules.length ||
          d.rules.some(r => !r.pathPattern.trim() || r.sources.some(s => !uuid.test(s)))) return
      if (d.mode === 'remote') {
        if (!safeUrl(d.locator, true)) return
        const grant = available.find(g => g.grantId === d.grantId)
        const disabling = old && old.config.grantId === d.grantId && old.config.locator === d.locator &&
          d.rules.every(r => r.effect === 'deny')
        if (!disabling && (!grant || d.rules.some(r => r.effect === 'allow' &&
          ((r.action === 'commit' && !grant.actions.includes('push')) ||
           (r.action === 'mr' && !grant.actions.includes('merge_request')))))) return
      }
      if (d.mode === 'external' && !uuid.test(d.instanceId ?? '')) return
      return d
    },
    render: () => [
      field('程式庫名稱', d.name, v => d.name = v),
      choice('取得方式', d.mode, repoModes, v => {
        d.mode = v
        d.locator = ''
        delete d.grantId
        delete d.instanceId
      }),
      d.mode === 'remote' && h('label', ['Git 授權', select('Git 授權', d.grantId ?? '',
        [{ value: '', label: '選擇具有讀取權的 Git 或 GitLab 授權' }, ...available.map(g => ({
          value: g.grantId, label: g.resourceRef + ' · ' + g.grantId.slice(-8),
        }))], v => d.grantId = v)]),
      d.mode === 'remote' && d.grantId && !available.some(g => g.grantId === d.grantId) &&
        h('p', '原授權已不可用。請另選授權，或保留原路徑並將全部規則改為拒絕。'),
      d.mode === 'external' && field('已配對的首選 RD 執行個體 ID', d.instanceId ?? '', v => d.instanceId = v.trim()),
      field(locator[d.mode], d.locator, v => d.locator = v),
      field('基底分支', d.baseBranch, v => d.baseBranch = v),
      field('用途', d.purpose, v => d.purpose = v),
      h('p', '技術棧、來源 ID、模組與關鍵字皆為選填，每行一項。提交需推送授權，合併請求需對應授權。'),
      lines('技術棧', d.stack, v => d.stack = v),
      h('fieldset', [h('legend', '相依程式庫'), ...repos.filter(r => r.repositoryId !== old?.repositoryId)
        .map(({ repositoryId: rid, config }) => check(config.name, d.dependencies.includes(rid),
          yes => d.dependencies = yes ? [...d.dependencies, rid] : d.dependencies.filter(x => x !== rid)))]),
      ...d.rules.map((r, i) => rule(r, i, d.rules)),
      button('新增規則', () => d.rules.push(defaultRule())),
    ],
  }
}
