import { defineComponent, h, onBeforeUnmount, ref, shallowRef, type PropType } from 'vue'
import type { operations } from '@airedale/airedale-client/unified'
import type { AdminContext as PageContext } from './views.ts'
import { Anomalies } from './anomalies.ts'
import { report as t } from '../locales/operations.ts'
import { facts, tabList, tabPanel, type Tab } from './layout.ts'
import { watchAccess } from './operations.ts'
import { ApiError, type Schema } from './api.ts'
import './metrics.css'
import { copy, operationsGroup, quality, repair, usage } from '../locales/metrics.ts'
import { locale, numbers, note } from '../locale.ts'

type Report = operations['readReport']['responses'][200]['content']['application/json']
type Metric = Report['metrics'][number]


const number = numbers({ maximumSignificantDigits: 15 })
const average = numbers({ maximumSignificantDigits: 6 })
const percent = numbers({ style: 'percent', maximumFractionDigits: 2 })
function ratio(value: number) {
  if (value > 0 && value < 0.0001) return '<0.01%'
  if (value < 1 && value > 0.9999) return '>99.99%'
  return percent(value)
}
function result(m: Metric | Schema['SdlcMetric']) {
  if (m.value == null || m.denominator === 0) return copy.noData
  if (m.unit === 'ratio') return ratio(m.value)
  if (m.unit === 'seconds') return copy.seconds(average(m.value))
  if (m.name === 'cost_per_case') return average(m.value)
  return number(m.value) + (m.unit === 'tokens' ? ' ' + copy.tokens : '')
}

function table(title: string, note: string, rows: [string, Metric][]) {
  if (!rows.length) return
  return h('section', { class: 'ds-panel metrics-group' }, [
    h('h2', title), h('p', note),
    h('table', { 'aria-label': title }, [
      h('thead', h('tr', [copy.metric, copy.value, copy.fraction, copy.coverage].map(label => h('th', { scope: 'col' }, label)))),
      h('tbody', rows.map(([label, m]) => h('tr', [
        h('th', { scope: 'row' }, label),
        h('td', [
          result(m),
          m.unit === 'ratio' && m.value != null && m.denominator !== 0 &&
            h('span', { class: 'metrics-track', 'aria-hidden': 'true' }, h('span', { style: { width: m.value * 100 + '%' } })),
        ]),
        h('td', [m.numerator, m.denominator].map(v => v == null ? '—' : number(v)).join(' / ')),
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
        rows.push([m.group.startsWith('currency:') ? copy.withUnit(label, m.unit) : label, m])
      }
    }
    return table(title, note, rows)
  })
  for (const [prefix, title] of Object.entries({ 'type:': copy.type, 'severity:': copy.severity, 'product:': copy.product })) {
    const rows = report.metrics.filter(m => m.name === 'distribution' && m.group.startsWith(prefix))
    sections.push(table(copy.distribution(title), copy.distributionHint, rows.map(m => {
      const label = m.group.slice(prefix.length)
      return [label === 'unknown' ? copy.unclassified : label, m]
    })))
  }
  return sections
}

type Section = Schema['SdlcMetric']['section']
const sections = ['delivery', 'human', 'agent', 'usage', 'quality', 'knowledge'] as const
const icons = ['clock', 'person', 'spark', 'metrics', 'review', 'knowledge'] as const
const amount = numbers({ maximumFractionDigits: 6 })

function cost(c: Schema['SdlcCost']) {
  const money = (v: number | null) => v === null ? t.unknown : amount(v / 1_000_000) + ' ' + c.currency
  return h('article', { class: 'stack', key: c.currency }, [
    h('h3', c.currency),
    facts([[t.known, number(c.known)], [t.missing, number(c.unknown)], [t.billable, number(c.known + c.unknown)],
      [t.coverage, c.coverage === null ? copy.noData : ratio(c.coverage)],
      [t.subtotal, money(c.known ? c.knownMicros : null)],
      [t.total, money(c.known && !c.unknown ? c.totalMicros : null)]]),
  ])
}

function history(data: Schema['SdlcReport'], section: Section, change: (key: Section) => void) {
  const tabs: Tab<Section>[] = sections.map((key, i) => ({ key, label: t.sections[key], icon: icons[i] }))
  const rows = data.metrics.filter(m => m.section === section)
  const costs = section === 'usage' ? data.costs : []
  return [
    tabList('history', t.history, tabs, section, change),
    tabPanel('history', section, [
      h('section', { class: 'ds-panel stack' }, [
        h('h2', t.history), h('p', t.basis[section]),
        !rows.length && !costs.length && h('p', { class: 'ds-empty' }, copy.empty),
        ...rows.map(m => h('article', { class: 'stack' }, [
          h('div', { class: 'row' }, [h('h3', t.names[m.name]), h('strong', m.numerator === null ? copy.noData : result(m))]),
          facts([[copy.fraction, (m.numerator === null ? t.unknown : number(m.numerator)) + ' / ' + number(m.denominator)],
            [t.definition, m.definition], ...(m.groupId ? [[t.group, m.groupId] as [string, string]] : [])]),
        ])),
        ...costs.map(cost),
      ]),
    ]),
  ]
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
    const section = ref<Section>(ctx.filter === 'usage' ? 'usage' : 'delivery')
    const zone = ref('UTC'), busy = ref(false), error = note()
    let end = Math.floor(Date.now() / 60000) * 60000
    let start = end - 30 * 86400000
    const from = ref(wallTime(start, zone.value)), until = ref(wallTime(end, zone.value))
    const cycle = new AbortController()
    const signal = AbortSignal.any([cycle.signal, ctx.signal])
    signal.addEventListener('abort', () => { report.value = undefined }, { once: true })
    onBeforeUnmount(() => cycle.abort())

    function authorized() {
      const { principal, workspace, allowed } = ctx
      return ctx.page === 'metrics' && allowed.has('metrics') && principal.kind === 'human' && workspace.state === 'active' &&
        !!principal.userId && !!principal.workspaceId && !!principal.organizationId &&
        workspace.roles.some(role => ['developer', 'reviewer', 'viewer'].includes(role)) &&
        principal.workspaceId === workspace.workspaceId && principal.organizationId === workspace.organizationId
    }
    async function load() {
      if (signal.aborted || busy.value) return
      report.value = undefined
      error.value = ''
      if (!authorized()) {
        error.value = () => copy.denied
        return
      }
      const a = instant(from.value, zone.value, start), b = instant(until.value, zone.value, end)
      if (!(a < b)) {
        error.value = () => copy.invalid
        return
      }
      busy.value = true
      try {
        const query = new URLSearchParams({ from: new Date(a).toISOString(), until: new Date(b).toISOString(), includeSdlc: 'true' })
        const { data } = await ctx.request<Report>('/reports?' + query, { signal })
        if (signal.aborted) return
        if (!authorized()) throw new ApiError(403)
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
          ? () => copy.noAccess : () => copy.failed
      } finally {
        busy.value = false
      }
    }
    void load()
    watchAccess(signal, () => { if (report.value) void load() })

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
      const periodTime = new Intl.DateTimeFormat(locale.value, {
        dateStyle: 'short', timeStyle: 'short', hourCycle: 'h23', timeZone: zone.value,
      })
      return h('div', { class: 'stack' }, [
        h('section', { class: 'ds-panel stack' }, [
          h('h2', copy.period(zone.value)),
          h('form', { class: 'row filters', onSubmit(e: Event) { e.preventDefault(); void load() } }, [
            field(copy.from, from), field(copy.until, until),
            h('button', { class: 'primary', disabled: busy.value }, copy.load),
          ]),
          h('p', { role: 'status' }, busy.value ? copy.loading : data
            ? data.sdlc || data.metrics.length ? copy.hint : copy.empty
            : copy.defaultHint),
          data && h('small', [copy.shared,
            h('time', { datetime: data.from }, periodTime.format(Date.parse(data.from))), copy.to,
            h('time', { datetime: data.until }, periodTime.format(Date.parse(data.until)))]),
          error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
        ]),
        data?.sdlc && history(data.sdlc, section.value, key => section.value = key),
        data?.sdlc && h(Anomalies, { ctx, report: data.sdlc, onDenied(e: unknown) {
          report.value = undefined
          error.value = e instanceof ApiError && [401, 403, 404].includes(e.status) ? () => copy.noAccess : () => copy.failed
        } }),
        data && (data.sdlc ? data.metrics.length > 0 && h('details', { class: 'stack' },
          [h('summary', t.base), ...tables(data, ctx.filter === 'usage')]) : tables(data, ctx.filter === 'usage')),
      ])
    }
  },
})
