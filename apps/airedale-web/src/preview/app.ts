import { defineComponent, h, nextTick, reactive, ref, watch, type VNodeChild } from 'vue'
import { loginPoster } from '@airedale/ui'
import '@airedale/ui/style.css'
import '../unified/style.css'
import art from '../brand/login-art.webp'
import logo from '../brand/mark.svg'
import { Sidebar, groups } from '../unified/navigation.ts'
import { ReportForm, badge, button, field, mark, progress, select, nextStep, ticketState, origins, taskState } from '../unified/controls.ts'
import { icon, type Icon } from '../unified/icons.ts'
import { LoginPreferences } from '../unified/preferences.ts'
import { facts, tabList, tabPanel } from '../unified/layout.ts'
import { layoutSwitch, ticketBoard, ticketCard, ticketList, ticketRow } from '../unified/ticket-view.ts'
import { DecisionPreview } from './decision-preview.ts'
import { analysis, monitor, review, simulation } from './operations.ts'
import { lookup, pause, record, seed, submit, supplement, type Case, type Space, type Report } from './model.ts'
import '@airedale/ui/dogstack.css'

const scenarios = [
  '01 登入與公開入口',
  '02 首頁與我的報案',
  '03 新增報案',
  '04 詳情與對話',
  '05 處理工作台',
  '06 AI 分析',
  '07 人工審查',
  '08 任務監控',
  '09 工作區與 AI',
  '10 知識與報表',
  '11 人工決策中心',
]
const roles = ['報案人', '工程師', '管理者']
const key = 'airedale.preview.u104.v1'
function initial() {
  return {
    role: '',
    org: '晨光實驗室',
    workspace: '星港',
    spaces: { 星港: seed('星港') } as Record<string, Space>,
    page: '登入',
    ticket: '',
    back: '首頁',
    tab: '對話',
    scenario: scenarios[0],
    token: '',
    list: { filter: '全部來源', query: '', board: false, page: 0, scroll: 0 },
  }
}
const state = reactive<ReturnType<typeof initial>>(
  // 清除先前預覽曾寫入的團隊筆記，保留其餘工單狀態。
  JSON.parse(sessionStorage.getItem(key) || 'null', (name, value) => name === 'notes' ? undefined : value) ?? initial(),
)
watch(state, () => sessionStorage.setItem(key, JSON.stringify(state)), { flush: 'post', immediate: true })
const teamNotes = reactive(new Map<string, string[]>())
const space = () => state.spaces[state.workspace]
const team = () => ['工程師', '管理者'].includes(state.role)
const admin = () => state.role === '管理者'
const menu = () => groups(team(), admin())
const pages = () => Object.values(menu()).flat()
const visible = () => (!space().access ? [] : space().cases.filter((t) => team() || (state.role && t.own)))
const notice = ref('')
const epoch = ref(0)
const draft = reactive({ number: '', token: '', reply: '', note: '', login: roles[0] })
function clear() {
  Object.assign(draft, { number: '', token: '', reply: '', note: '' })
  notice.value = ''
  epoch.value++
}
function go(page: string) {
  clear()
  state.page = page
  state.ticket = ''
  state.token = ''
  state.tab = '對話'
  state.list = { filter: '全部來源', query: '', board: false, page: 0, scroll: 0 }
  if (typeof window !== 'undefined')
    nextTick(() => {
      window.scrollTo(0, 0)
      document.querySelector<HTMLElement>('h1')?.focus()
    })
}
function enter(role: string, workspace = state.workspace) {
  if (role !== state.role || workspace !== state.workspace) teamNotes.clear()
  state.role = role
  state.workspace = workspace
  state.spaces[workspace] ??= seed(workspace)
  const home = space().home[role]
  go(role ? (pages().includes(home) ? home : '首頁') : '登入')
}
function openTicket(t: Case, tab = '對話', token = '') {
  clear()
  state.list.scroll = globalThis.scrollY ?? 0
  state.back = state.page
  state.page = '工單詳情'
  state.ticket = t.ticketId
  state.token = token
  state.tab = tab
  t.unread = false
  if (typeof window !== 'undefined')
    nextTick(() => {
      window.scrollTo(0, 0)
      document.querySelector<HTMLElement>('h1')?.focus()
    })
}
function back() {
  const id = state.ticket
  clear()
  state.page = state.back
  state.ticket = ''
  state.token = ''
  nextTick(() => {
    document.querySelector<HTMLElement>('[data-ticket="' + id + '"]')?.focus({ preventScroll: true })
    window.scrollTo(0, state.list.scroll)
  })
}
export function reset(index = 0) {
  clear()
  teamNotes.clear()
  draft.login = roles[0]
  Object.assign(state, initial())
  state.scenario = scenarios[index]
  if (!index || index === 10) return
  enter(index < 4 ? roles[0] : index >= 8 ? roles[2] : roles[1])
  go(
    ['', '首頁', '我要報案', '首頁', '全部工單', '全部工單', '待審查', 'AI 任務', '工作區設定', '問題知識'][
      index
    ],
  )
  const tickets = space().cases
  if (index === 3) {
    const queued = submit(
      space(),
      crypto.randomUUID(),
      { summary: '無法下載電子收據', description: '訂單完成後，下載按鈕沒有反應。' },
      [],
    )
    openTicket(queued)
  }
  if (index === 5) openTicket(tickets[1], 'AI 分析')
  if (index === 6) openTicket(tickets[1], '人工審查')
  if (index === 7) openTicket(tickets[3], '任務監控')
}
function tools() {
  const s = space()
  return h('div', { class: 'tools row' }, [
    h('strong', '合成預覽 · 切換即重置'),
    select('情境（切換即重置）', state.scenario, scenarios, (v) => reset(scenarios.indexOf(v))),
    button('重置', () => {
      sessionStorage.removeItem('airedale.preview.sidebar')
      reset()
    }),
    state.role &&
      select('切換角色', state.role, roles, (v) => {
        const t = selected()
        enter(v)
        if (t && visible().includes(t)) {
          go(team() ? '全部工單' : '我的報案')
          openTicket(t)
        }
      }),
    state.role &&
      button(s.access ? '模擬撤權' : '恢復授權', () => {
        s.access = !s.access
        if (!s.access) {
          teamNotes.clear()
          for (const t of s.cases) if (t.control === 'active' && t.sourceState === 'open') pause(t, 'paused')
        }
        go('首頁')
      }),
  ])
}
const row = (...children: VNodeChild[]) => h('div', { class: 'row' }, children)
// Each line of plain text is its own paragraph.
const panel = (...children: VNodeChild[]) => h('section', { class: 'ds-panel stack' },
  children.map((child) => typeof child === 'string' ? h('p', child) : child))
const title = (text: string) => h('h1', { tabindex: -1 }, text)
const heading = (text: string) => h('h2', text)
const notify = (message: string) => {
  notice.value = message
}
function create(original: Report, files: string[]) {
  const t = submit(space(), crypto.randomUUID(), original, files, !state.role)
  go('已受理')
  state.ticket = t.ticketId
  if ('ticketToken' in t.receipt) state.token = t.receipt.ticketToken
}
function selected() {
  if (state.role) return visible().find((t) => t.ticketId === state.ticket)
  return space().cases.find(
    (t) => t.ticketId === state.ticket && lookup(space(), t.displayKey, state.token) === t,
  )
}
function intake() {
  if (!space().access) return panel('無權存取此工作區')
  if (state.page === '已受理') {
    const t = selected()
    if (!t) return panel('限單憑證無效或已過期')
    return panel(
      title('已受理 · ' + t.displayKey),
      h('div', [badge(ticketState(t))]),
      '收據 ' + t.receipt.receiptId,
      state.token && h('strong', '限單憑證（僅本次顯示） ' + state.token),
      row(
        button('查看工單', () => openTicket(t, '對話', state.token), true),
        button('重送相同報案', () => {
          const old = submit(space(), t.receipt.operationId, t.original, t.files, !state.role)
          notify('沿用 ' + old.displayKey + ' · 未重複建單或派工')
        }),
      ),
    )
  }
  return [
    title(state.page),
    h('p', state.workspace + ' ／ 雲端主控台 · 請僅使用合成資料'),
    h(ReportForm, { send: create, attachmentHint: '貼上截圖或拖放影片、附件（僅記錄合成檔名）' }),
  ]
}
function publicPage() {
  if (state.page === '登入')
    return h('main', { class: 'login-shell' }, [
      loginPoster('Airedale', '報案、追蹤與團隊協作', art),
      h(LoginPreferences),
      h('section', { class: 'login-card' }, [
        tools(),
        title('登入 Airedale'),
        h('label', ['合成身分', select('合成身分', draft.login, roles, (v) => (draft.login = v))]),
        button('登入', () => enter(draft.login), true),
        row(
          button('公開報案', () => go('公開報案')),
          button('限單查詢', () => go('限單查詢')),
        ),
      ]),
    ])
  return h('main', { class: 'public stack' }, [
    row(
      h('img', { src: logo, width: 32, alt: 'Airedale' }),
      ...['登入', '公開報案', '限單查詢'].map((v) => button(v, () => go(v))),
    ),
    tools(),
    state.page === '限單查詢'
      ? panel(
          title('限單查詢'),
          field('單號', draft.number, (v) => (draft.number = v)),
          field('限單憑證', draft.token, (v) => (draft.token = v)),
          button(
            '查詢',
            () => {
              const t = lookup(space(), draft.number, draft.token)
              if (t) openTicket(t, '對話', draft.token)
              else notify('單號或憑證無效')
            },
            true,
          ),
        )
      : state.page === '工單詳情'
        ? detail()
        : intake(),
    feedback(),
  ])
}
function feedback() {
  return h('div', { role: 'status', class: 'notice' }, notice.value)
}
const failed = (t: Case) => team() && t.tasks.some((a) => a.state === 'failed') && badge(mark('alert', 'AI 任務失敗', 'danger'))
const view = (t: Case, tab: string) => ({
  open: () => openTicket(t, tab),
  note: ['附件 ' + t.files.length, ...t.files].join(' · '),
})
const ticket = (t: Case, tab = '對話') => ticketRow(t, { ...view(t, tab), extra: failed(t) })
function home() {
  const all = visible()
  const needs = team()
    ? all.filter((t) => t.sourceState === 'open')
    : all.filter((t) => t.waitingFor === 'reporter')
  return [
    title('首頁'),
    row(
      button('我要報案', () => go('我要報案'), true),
      button('我的報案', () => go('我的報案')),
      button('設定預設首頁', () => go('個人設定')),
    ),
    team() &&
      row(
        button('待人工介入', () => go('待人工介入')),
        button('待審查', () => go('待審查')),
        button('AI 任務', () => go('AI 任務')),
      ),
    panel(
      heading(team() ? '我的待辦' : '待補件與待驗收'),
      h('div', needs.map((t) => ticket(t))),
      !needs.length && '目前無待辦',
    ),
    admin() &&
      panel(
        heading('工作區概況'),
        '來源正常 · ' + all.length + ' 張工單 · AI 成本未知',
        button('查看報表', () => go('工作區營運與 AI 成效')),
      ),
    !team() &&
      panel(
        heading('最近報案'),
        h('div', all.filter((t) => !needs.includes(t)).slice(0, 3).map((t) => ticket(t))),
      ),
  ]
}
function list() {
  const l = state.list
  const p = state.page
  const tasks = ['AI 任務', '執行紀錄'].includes(p)
  const items = visible().filter((t) => {
    if (p === '我的報案' && !t.own) return false
    if (p === '待人工介入' && !['awaiting_human', 'paused'].includes(t.control)) return false
    if (p === '待審查' && (t.progress !== 'waiting_review' || t.decision)) return false
    if (p === '我的待辦' && t.sourceState !== 'open') return false
    if (p === '問題案例' && t.sourceState !== 'closed') return false
    if (tasks && !t.tasks.length) return false
    return (
      (l.filter === '全部來源' || l.filter === (t.sourceKind === 'builtin' ? '內建' : t.sourceKind)) &&
      (t.summary + t.displayKey).includes(l.query)
    )
  })
  const batch = items.slice(l.page * 3, l.page * 3 + 3)
  function move(step: number) {
    l.page += step
    nextTick(() => document.getElementById('count')?.focus())
  }
  const pager = (top: boolean) =>
    items.length > 3 &&
    h('div', { class: 'row pager' }, [
      top &&
        h(
          'strong',
          { id: 'count', tabindex: -1, class: 'grow page-summary' },
          '第 ' + (l.page + 1) + ' 頁 · 本頁 ' + batch.length + ' 筆' + (l.board ? ' · 各欄僅計本頁' : ''),
        ),
      l.page > 0 && button('上一頁', () => move(-1)),
      (l.page + 1) * 3 < items.length && button('下一頁', () => move(1)),
    ])
  const target = tasks ? '任務監控' : p === '待審查' || p === '待人工介入' ? '人工審查' : '對話'
  return [
    title(p),
    h('div', { class: 'ds-toolbar' }, [
      layoutSwitch(l.board, (board) => (l.board = board)),
      h('div', { class: 'ds-toolbar-end' }, [
        h('input', {
          type: 'search',
          'aria-label': '搜尋單號或標題',
          placeholder: '搜尋單號或標題',
          value: l.query,
          onInput: (e: Event) => {
            l.query = (e.target as HTMLInputElement).value
            l.page = 0
          },
        }),
        select('來源', l.filter, ['全部來源', '內建', 'jira', 'gitlab'], (v) => {
          l.filter = v
          l.page = 0
        }),
      ]),
    ]),
    pager(true),
    !batch.length
      ? h('p', { class: 'ds-empty' }, '沒有符合條件的工單')
      : l.board
        ? ticketBoard(batch, (t) => ticketCard(t, { ...view(t, target), extra: failed(t) }))
        : ticketList(batch.map((t) => ticket(t, target))),
    pager(false),
  ]
}
function conversation(t: Case) {
  const s = space()
  const report = t.original
  return panel(
    heading('報案原文'),
    h('p', report.description),
    ...[report.occurredAt, report.steps, report.expectedResult, report.impact, ...t.files]
      .filter(Boolean)
      .map((v) => h('small', v)),
    t.publishedSummary && h('div', { class: 'summary-note' }, [origins[t.publishedSummary.origin] + ' · 摘要', h('p', t.publishedSummary.text)]),
    heading('公開對話'),
    ...t.timeline.map((line) =>
      h('article', [h('strong', origins[line.origin]), h('p', line.text)]),
    ),
    t.sourceState === 'open' && [
      field('正式回覆 · 報案人與處理團隊可見', draft.reply, (v) => (draft.reply = v), true),
      row(
        button(
          team() ? '送出正式回覆' : '回覆並補件',
          () => {
            if (team()) record(t, draft.reply)
            else supplement(s, t, draft.reply)
            draft.reply = ''
          },
          true,
          !draft.reply.trim(),
        ),
        !team() && t.control === 'active' && button('要求真人', () => pause(t, 'awaiting_human')),
        !team() &&
          t.control !== 'manual_takeover' &&
          button('提出異議', () => {
            record(t, '對處理結果提出異議')
            pause(t, 'awaiting_human')
          }),
        t.progress === 'waiting_confirmation' &&
          !team() &&
          button('確認解決', () => {
            t.progress = 'completed'
            t.sourceState = 'closed'
            t.closureReason = 'confirmed'
            t.waitingFor = 'none'
            t.nextStep = '已結案'
            record(t, '已確認解決')
          }),
      ),
    ],
  )
}
const caseTabs: { key: string; label: string; icon: Icon }[] = [
  { key: '對話', label: '對話', icon: 'chat' },
  { key: '內部討論', label: '內部討論', icon: 'lock' },
  { key: 'AI 分析', label: 'AI 分析', icon: 'spark' },
  { key: '人工審查', label: '人工審查', icon: 'review' },
  { key: '任務監控', label: '任務監控', icon: 'clock' },
]
function detail() {
  const t = selected()
  if (!t) return panel('無權讀取此工單')
  const s = space()
  const leave = () => (state.back === '已受理' ? go(state.role ? '我的報案' : '限單查詢') : back())
  if (t.blockedVersion)
    return panel(title('版本不符，已停止復工'), '保留原始資料與收據，禁止寫入。', button('返回', leave))
  const internal = team() && state.tab !== '對話'
  return [
    row(
      h('button', { type: 'button', onClick: leave }, [icon('back'), '返回']),
      h('span', { class: 'ticket-key' }, t.displayKey),
      badge(ticketState(t)),
      t.tasks[0] && badge(taskState(t.tasks[0])),
    ),
    title(t.summary),
    t.classification &&
      h(
        'small',
        origins[t.classification.origin] + ' · 分級 ' +
          t.classification.severity +
          ' ／ ' +
          t.classification.priority +
          (t.priorityOverride ? ' · 人工覆寫 ' + t.priorityOverride : ''),
      ),
    nextStep(t),
    team() && tabList('case', '案件內容', caseTabs, state.tab, (tab) => {
      state.tab = tab
      notice.value = ''
    }),
    h('div', { class: 'ds-detail' }, [
      team() ? tabPanel('case', state.tab, work(s, t, internal)) : h('div', { class: 'stack' }, work(s, t, internal)),
      h('div', { class: 'stack' }, [
        h('details', { class: 'ds-panel progress', open: matchMedia('(min-width:961px)').matches }, [
          h('summary', '進度與責任'),
          ...progress(t),
        ]),
        state.role && t.sourceState === 'open' && simulation(s, t, notify, team()),
      ]),
    ]),
  ]
}
function work(s: Space, t: Case, internal: boolean): VNodeChild[] {
  if (!internal) return [conversation(t)]
  if (state.tab === 'AI 分析') return [analysis(s, t)]
  if (state.tab === '任務監控') return [monitor(t)]
  if (state.tab === '人工審查')
    return [
      review(s, t, admin()),
      row(
        button('查看待接手工單', () => go('待人工介入')),
        button('待審查佇列', () => go('待審查')),
      ),
    ]
  return [
    panel(
      heading('內部討論 · 僅處理團隊可見'),
      ...(teamNotes.get(t.ticketId) ?? []).map((n) => h('p', n)),
      field('內部草稿', draft.note, (v) => (draft.note = v), true),
      button(
        '新增內部筆記',
        () => {
          if (!team() || selected() !== t || !draft.note.trim()) return
          teamNotes.set(t.ticketId, [...(teamNotes.get(t.ticketId) ?? []), draft.note])
          draft.note = ''
        },
        true,
        !draft.note.trim(),
      ),
    ),
  ]
}
function settings() {
  const s = space()
  const p = state.page
  if (p === '個人設定')
    return panel(
      title(p),
      '預設首頁',
      select('預設首頁', s.home[state.role] ?? '首頁', pages(), (v) => (s.home[state.role] = v)),
      button('前往預設首頁', () => enter(state.role)),
    )
  if (p === '工作區設定')
    return panel(
      title('工作區與 AI'),
      facts([
        ['協作模式', '分析、追問與提案'],
        ['連線', badge(s.ai ? mark('check', '正常', 'success') : mark('pause', '停用'))],
        ['預算', '每月 500 點，成本未知'],
        ['缺少授權', '儲存庫寫入，人工流程可用'],
      ]),
      row(button(s.ai ? '停用 AI' : '啟用 AI', () => {
        s.ai = !s.ai
        if (!s.ai)
          for (const t of s.cases) if (t.control === 'active' && t.sourceState === 'open') pause(t, 'paused')
      }),
      button('前往人工處理', () => go('待人工介入'))),
    )
  if (p === '整合與來源') return panel(title(p), '內建 · 正常', 'Jira、GitLab · 僅合成資料')
  if (p === '系統管理')
    return panel(
      title(p),
      '工作區管理者 · 高風險方案核准',
      '工程師 · 人工接手及退回方案',
      '報案人 · 僅本人報案',
    )
  if (p === '問題知識' || p === '文件與規格')
    return panel(
      title(p),
      s.knowledge
        ? [
            heading('權限排查指南'),
            h('div', [badge(s.confirmed ? mark('check', '已確認知識', 'success') : mark('spark', 'AI 產生 · 知識候選', 'accent'))]),
            h('p', '先核對群組成員，再比對來源授權。引用 · AD-106'),
          ]
        : '無權查看引用與內容',
      row(s.knowledge && !s.confirmed && button('確認候選', () => (s.confirmed = true), true),
      button(s.knowledge ? '撤銷知識權限' : '恢復知識權限', () => (s.knowledge = !s.knowledge)),
      button('查看報表', () => go('工作區營運與 AI 成效'))),
    )
  if (p === '工作區營運與 AI 成效')
    return panel(
      title(p),
      '統計範圍 · 目前工作區全部可見工單',
      facts([
        ['逾期未回覆', visible().filter((t) => t.closureReason === 'expired').length + ' 張'],
        ['確認解決', visible().filter((t) => t.closureReason === 'confirmed').length + ' 張'],
        ['AI 完成分析', visible().filter((t) => t.classification).length + ' 張，成本未知'],
      ]),
      '逾期結案不計入確認解決。',
    )
  return list()
}
function screen() {
  if (!space().access) return panel(title('無權存取此工作區'), '已清除畫面，請切換工作區或恢復授權。')
  switch (state.page) {
    case '首頁':
      return home()
    case '已受理':
    case '我要報案':
      return intake()
    case '工單詳情':
      return detail()
    default:
      return pages().includes(state.page) ? settings() : panel('無權存取')
  }
}
export const Preview = defineComponent({
  setup() {
    return () => state.scenario === scenarios[10]
      ? h(DecisionPreview, { onExit: () => reset() }, { default: tools })
      : state.role
        ? h(
            Sidebar,
            {
              page: state.page,
              org: state.org,
              space: state.workspace,
              groups: space().access ? menu() : {},
              organizations: ['晨光實驗室', '遠山設計'],
              preferenceKey: 'airedale.preview.sidebar',
              spaces: state.org === '晨光實驗室' ? ['星港', '燈塔'] : ['山嵐', '溪谷'],
              onGo: go,
              onSpace: (v: string) => enter(state.role, v),
              onOrg: (v: string) => {
                state.org = v
                enter(state.role, v === '晨光實驗室' ? '星港' : '山嵐')
              },
              onLogout: () => {
                state.org = '晨光實驗室'
                enter('', '星港')
              },
            },
            { default: () => h('main', { class: 'stack', key: epoch.value }, [tools(), screen(), feedback()]) },
          )
        : publicPage()
  },
})
