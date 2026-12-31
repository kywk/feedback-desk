import { defineComponent, h, onBeforeUnmount, ref, shallowRef, type PropType } from 'vue'
import type { operations } from '@airedale/airedale-client/unified'
import type { AdminContext as PageContext } from './views.ts'
import { ApiError } from './api.ts'
import './metrics.css'

type Report = operations['readReport']['responses'][200]['content']['application/json']
type Metric = Report['metrics'][number]

const operationsGroup = {
  title: '工單營運',
  note: '新增只計首次受理。結案與重開按事件計，處理時間取已結束輪次。逾期結案不算確認解決。',
  labels: { new: '新增', active: '期末處理中', closed: '結案', reopened: '重開', confirmed: '報案人確認解決',
    expired: '逾期結案', handling_seconds: '平均處理時間' },
}
const quality = {
  title: 'AI 成效與品質',
  note: '追蹤本期受理輪次至期末。修正與推翻以有初判的輪次為準，推翻須有明確否決。確認解決率只計明確答覆。人工接手不代表 AI 失敗。',
  labels: { triage_rate: 'AI 初判率', auto_answer_rate: 'AI 自動發布解答率', resolution_rate: '報案人確認解決率',
    takeover_rate: '人工接手率', correction_rate: '人工修正率', overturn_rate: '判斷遭推翻比例', retriage_rate: '重判率' },
}
const usage = {
  title: 'AI 執行與成本',
  note: '時間按嘗試計，失敗率以終止嘗試為分母。費用按收據分幣別，每案成本只計有該幣別費用的案件。成本覆蓋率為有費用紀錄的計費嘗試占比，缺額不補零。',
  labels: { queue_seconds: '平均排隊時間', execution_seconds: '平均執行時間', failure_rate: '失敗率',
    canceled: '取消次數', retries: '重試次數', tokens: 'Token 用量', cost_coverage: '成本覆蓋率',
    cost: '已知模型費用', cost_per_case: '每案已知成本' },
}
const repair = {
  title: '修復成效',
  note: '依序以完成修復輪次、已決審查及有明確回應的驗收為分母。',
  labels: { repair_success_rate: '修復成功率', review_return_rate: '審查退回率', acceptance_rate: '驗收通過率' },
}

const number = new Intl.NumberFormat('zh-TW', { maximumSignificantDigits: 15 })
const average = new Intl.NumberFormat('zh-TW', { maximumSignificantDigits: 6 })
const percent = new Intl.NumberFormat('zh-TW', { style: 'percent', maximumFractionDigits: 2 })
function ratio(value: number) {
  if (value > 0 && value < 0.0001) return '<0.01%'
  if (value < 1 && value > 0.9999) return '>99.99%'
  return percent.format(value)
}
function result(m: Metric) {
  if (m.value == null || m.denominator === 0) return '無資料'
  if (m.unit === 'ratio') return ratio(m.value)
  if (m.unit === 'seconds') return average.format(m.value) + ' 秒'
  if (m.name === 'cost_per_case') return average.format(m.value)
  return number.format(m.value) + (m.unit === 'tokens' ? ' Token' : '')
}

function table(title: string, note: string, rows: [string, Metric][]) {
  if (!rows.length) return
  return h('section', { class: 'ds-panel metrics-group' }, [
    h('h2', title), h('p', note),
    h('table', { 'aria-label': title }, [
      h('thead', h('tr', ['指標', '數值', '分子／分母', '覆蓋率'].map(label => h('th', { scope: 'col' }, label)))),
      h('tbody', rows.map(([label, m]) => h('tr', [
        h('th', { scope: 'row' }, label),
        h('td', [
          result(m),
          m.unit === 'ratio' && m.value != null && m.denominator !== 0 &&
            h('span', { class: 'metrics-track', 'aria-hidden': 'true' }, h('span', { style: { width: m.value * 100 + '%' } })),
        ]),
        h('td', [m.numerator, m.denominator].map(v => v == null ? '—' : number.format(v)).join(' / ')),
        h('td', m.coverage == null ? '—' : ratio(m.coverage)),
      ]))),
    ]),
  ])
}

function tables(report: Report, usageFirst: boolean) {
  const groups = usageFirst ? [usage, operationsGroup, quality, repair] : [operationsGroup, quality, usage, repair]
  const sections = groups.map(({ title, note, labels }) => {
    const rows: [string, Metric][] = []
    for (const [name, label] of Object.entries(labels)) {
      for (const m of report.metrics.filter(row => row.name === name)) {
        rows.push([m.group.startsWith('currency:') ? label + '（' + m.unit + '）' : label, m])
      }
    }
    return table(title, note, rows)
  })
  for (const [prefix, title] of Object.entries({ 'type:': '類型', 'severity:': '嚴重程度', 'product:': '產品' })) {
    const rows = report.metrics.filter(m => m.name === 'distribution' && m.group.startsWith(prefix))
    sections.push(table(title + '分布', '期內處理或期末仍在處理的工單，每案計一次。', rows.map(m => {
      const label = m.group.slice(prefix.length)
      return [label === 'unknown' ? '未分類' : label, m]
    })))
  }
  return sections
}

// The workspace zone is available only after the first read. Resolve wall time
// against that zone, checking the round trip for skipped daylight-saving times.
function wallTime(ms: number, zone: string) {
  const parts = new Intl.DateTimeFormat('en', {
    timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
  }).formatToParts(ms)
  const { year, month, day, hour, minute } = Object.fromEntries(parts.map(p => [p.type, p.value]))
  return year.padStart(4, '0') + '-' + month + '-' + day + 'T' + hour + ':' + minute
}
function instant(input: string, zone: string, previous: number) {
  if (input === wallTime(previous, zone)) return previous
  const target = Date.parse(input + 'Z')
  if (!Number.isFinite(target)) return NaN
  let ms = target
  for (let i = 0; i < 3; i++) {
    const local = wallTime(ms, zone)
    if (local === input) return ms
    ms += target - Date.parse(local + 'Z')
  }
  return NaN
}

export const Metrics = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true } },
  setup({ ctx }) {
    const report = shallowRef<Report>()
    const zone = ref('UTC'), busy = ref(false), error = ref('')
    let end = Math.floor(Date.now() / 60000) * 60000
    let start = end - 30 * 86400000
    const from = ref(wallTime(start, zone.value)), until = ref(wallTime(end, zone.value))
    const cycle = new AbortController()
    const signal = AbortSignal.any([cycle.signal, ctx.signal])
    signal.addEventListener('abort', () => { report.value = undefined }, { once: true })
    onBeforeUnmount(() => cycle.abort())

    async function load() {
      if (signal.aborted || busy.value) return
      report.value = undefined
      error.value = ''
      if (ctx.principal.kind !== 'human' || ctx.workspace.state !== 'active' ||
          !ctx.workspace.roles.some(role => ['developer', 'reviewer', 'viewer'].includes(role))) {
        error.value = '沒有此工作區的報表閱讀權限。'
        return
      }
      const a = instant(from.value, zone.value, start), b = instant(until.value, zone.value, end)
      if (!(a < b)) {
        error.value = '請輸入有效的工作區時間，起點須早於終點。'
        return
      }
      busy.value = true
      try {
        const query = new URLSearchParams({ from: new Date(a).toISOString(), until: new Date(b).toISOString() })
        const { data } = await ctx.request<Report>('/reports?' + query, { signal })
        if (signal.aborted) return
        if (Date.parse(data.from) !== a || Date.parse(data.until) !== b || !data.timeZone || !Array.isArray(data.metrics))
          throw new Error()
        from.value = wallTime(a, data.timeZone)
        until.value = wallTime(b, data.timeZone)
        start = a
        end = b
        zone.value = data.timeZone
        report.value = data
      } catch (e) {
        if (!signal.aborted) error.value = e instanceof ApiError && [401, 403, 404].includes(e.status)
          ? '目前無法存取此工作區報表。' : '無法讀取報表，請檢查期間後重新查詢。'
      } finally {
        busy.value = false
      }
    }
    void load()

    function field(label: string, value: typeof from) {
      return h('label', [label, h('input', {
        type: 'datetime-local', required: true, value: value.value, disabled: busy.value,
        onInput(e: Event) {
          value.value = (e.target as HTMLInputElement).value
          report.value = undefined
          error.value = ''
        },
      })])
    }
    return () => {
      if (signal.aborted) return null
      const data = report.value
      return h('div', { class: 'stack' }, [
        h('section', { class: 'ds-panel stack' }, [
          h('h2', '統計期間（' + zone.value + '）'),
          h('form', { class: 'row filters', onSubmit(e: Event) { e.preventDefault(); void load() } }, [
            field('起點（含）', from), field('終點（不含）', until),
            h('button', { class: 'primary', disabled: busy.value }, '查詢報表'),
          ]),
          h('p', { role: 'status' }, busy.value ? '正在讀取報表…' : data
            ? data.metrics.length ? '僅統計目前可讀的工單。無資料表示缺少依據或分母為零，— 表示未提供。' : '此期間無資料。'
            : '預設為最近 30 天。變更期間後請按「查詢報表」。'),
          data && h('small', ['各表共用期間（含起點，不含終點） ',
            h('time', { datetime: data.from }, data.from.replace('T', ' ')), ' 至 ',
            h('time', { datetime: data.until }, data.until.replace('T', ' '))]),
          error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
        ]),
        data && tables(data, ctx.filter === 'usage'),
      ])
    }
  },
})
