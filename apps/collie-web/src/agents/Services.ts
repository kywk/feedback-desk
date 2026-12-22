import { h, ref } from 'vue'
import type { Client, Schema } from '../api.ts'
import { field, form, select, submissionKey, useTask, value } from '../forms.ts'

export const services = {
  llm: '代管模型', mcp: 'MCP 領件', bridge: 'Bridge 領件', corgi: 'Corgi', a2a: '外部助手',
}
export const isAI = (kind: string) => Object.hasOwn(services, kind)

export function credentials(rows: Schema['Secret'][]) {
  return select('受管憑證', 'secret', [['', '請選擇已登記的憑證'], ...rows.map(s => [s.secretId,
    [s.provider === 'builtin' ? '內建' : '外部', s.rotatedAt?.slice(0, 10), '末碼 ' + s.secretId.slice(-8)].filter(Boolean).join(' · ')])], { required: true })
}

type Connection = Awaited<ReturnType<Client['connections']>>[number]
export function useServices(client: Client, org: string, task: ReturnType<typeof useTask>, reload: () => Promise<void>) {
  const { busy, run, message } = task
  const kind = ref<keyof typeof services>('llm')
  const latest = ref('')
  let key = submissionKey()
  const checks = { allowed: '通過', denied: '遭拒', unavailable: '無法連線', unknown: '尚未驗證' }
  function probe(c: Connection) {
    return h('button', { type: 'button', disabled: busy.value, onClick: () => run(async () => {
      message.value = c.name + ' 連線檢查未完成，請組織管理員確認端點。'
      const result = await client.probe(org, c.connectionId, crypto.randomUUID())
      message.value = c.name + ' · 網路' + checks[result?.transport ?? 'unknown'] +
        ' · 身分' + checks[result?.identity ?? 'unknown'] + ' · 派工權限' + checks[result?.invoke ?? 'unknown']
    }) }, '測試連線')
  }
  return function render(rows: Connection[], secrets: Schema['Secret'][], close: () => void) {
    return h('section', { class: 'ai-services' }, [
      h('h2', '連接 AI 服務'),
      h('p', '測試只檢查網路，不建立子專案或付費任務。測試後請至「連線授權」選擇工作區資源。'),
      ...rows.filter(c => isAI(c.kind)).map(c => h('div', { class: 'row' }, [h('strong', c.name), probe(c)])),
      h('details', [h('summary', '登記新憑證'), form(busy.value, data => {
        const secret = String(data.get('value') ?? '')
        data.delete('value')
        run(async () => {
          message.value = '憑證登記結果未確認，請先查核密鑰庫。'
          latest.value = await client.storeCredential(org, secret, crypto.randomUUID())
          await reload()
          message.value = '已登記憑證，請選擇末碼 ' + latest.value.slice(-8) + '。'
        })
      }, [
        field('金鑰（只送往組織密鑰庫）', 'value', { type: 'password', autocomplete: 'new-password',
          onVnodeMounted: (node: import('vue').VNode) => {
            const input = node.el as HTMLInputElement
            input.form?.addEventListener('formdata', () => { input.value = '' })
          } }),
        h('button', '存入密鑰庫'),
      ])]),
      !secrets.length ? h('p', '請組織管理員先在密鑰庫登記憑證，再重新開啟。') :
        form(busy.value, data => run(async () => {
          const input: Schema['ConnectionInput'] = {
            name: value(data, 'name'), kind: kind.value, endpoint: value(data, 'endpoint'), secretRef: value(data, 'secret'),
            ...(kind.value === 'a2a' && { authScheme: value(data, 'scheme') as 'bearer' | 'api_key' }),
          }
          message.value = '新增連線未完成，請組織管理員確認核准端點及憑證。'
          await client.connect(org, input, key(input))
          key = submissionKey()
          message.value = '連線已新增，請重新整理清單。'
          await reload()
          message.value = '連線已新增，請測試連線。'
        }), [
          select('服務類型', 'kind', Object.entries(services), { value: kind.value,
            onChange: (e: Event) => { kind.value = (e.target as HTMLSelectElement).value as keyof typeof services } }),
          field('服務名稱', 'name'), field('核准端點', 'endpoint', { type: 'url', pattern: 'https://[^@?# ]+' }),
          kind.value === 'a2a' && select('認證方式', 'scheme', [['bearer', 'Bearer'], ['api_key', 'API Key']]),
          credentials(secrets), h('button', { class: 'primary' }, '新增組織連線'),
        ]),
      h('button', { disabled: busy.value, onClick: close }, '返回'),
    ])
  }
}
