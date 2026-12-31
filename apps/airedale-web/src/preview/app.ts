import { defineComponent, h, nextTick, reactive, ref, watch, type VNodeChild } from 'vue'
import { loginPoster } from '@airedale/ui'
import '@airedale/ui/style.css'
import '../unified/style.css'
import art from '../brand/login-art.webp'
import logo from '../brand/mark.svg'
import { Sidebar, groups } from '../unified/navigation.ts'
import { ReportForm, badge, button, field, mark, progress, select, nextStep, ticketState, origins, taskState } from '../unified/controls.ts'
import { icon, type Icon } from '../unified/icons.ts'
import { DisplayButton } from '../unified/preferences.ts'
import { facts, tabList, tabPanel } from '../unified/layout.ts'
import { layoutSwitch, ticketBoard, ticketCard, ticketList, ticketRow } from '../unified/ticket-view.ts'
import { pages, type Page } from '../unified/routes.ts'
import { DecisionPreview } from './decision-preview.ts'
import { analysis, monitor, review, simulation } from './operations.ts'
import { lookup, pause, record, seed, submit, supplement, type Case, type Space, type Report } from './model.ts'
import '@airedale/ui/dogstack.css'
import { copy, places, roleNames, scenarios, tabs } from '../locales/preview.ts'
import { common } from '../locales/common.ts'
import { type Text, note } from '../locale.ts'

const roles = ['reporter', 'engineer', 'admin'] as const
const roleOptions = () => roles.map(value => ({ value, label: roleNames[value] }))
const pageName = (page: string) => Object.hasOwn(pages, page) ? pages[page as Page] : places[page as keyof typeof places] ?? ''
const key = 'airedale.preview.u104.v2'
function initial() {
  return {
    role: '',
    org: '晨光實驗室',
    workspace: '星港',
    spaces: { 星港: seed('星港') } as Record<string, Space>,
    page: 'login',
    ticket: '',
    back: 'home',
    tab: 'chat',
    scenario: 0,
    token: '',
    list: { filter: 'all', query: '', board: false, page: 0, scroll: 0 },
  }
}
const state = reactive<ReturnType<typeof initial>>(
  // 清除先前預覽曾寫入的團隊筆記，保留其餘工單狀態。
  JSON.parse(sessionStorage.getItem(key) || 'null', (name, value) => name === 'notes' ? undefined : value) ?? initial(),
)
watch(state, () => sessionStorage.setItem(key, JSON.stringify(state)), { flush: 'post', immediate: true })
const teamNotes = reactive(new Map<string, string[]>())
const space = () => state.spaces[state.workspace]
const team = () => ['engineer', 'admin'].includes(state.role)
const admin = () => state.role === 'admin'
const menu = () => groups(team(), admin())
const allowed = () => Object.values(menu()).flat() as string[]
const visible = () => (!space().access ? [] : space().cases.filter((t) => team() || (state.role && t.own)))
const notice = note()
const epoch = ref(0)
const draft = reactive({ number: '', token: '', reply: '', note: '', login: roles[0] as string })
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
  state.tab = 'chat'
  state.list = { filter: 'all', query: '', board: false, page: 0, scroll: 0 }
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
  go(role ? (allowed().includes(home) ? home : 'home') : 'login')
}
function openTicket(t: Case, tab = 'chat', token = '') {
  clear()
  state.list.scroll = globalThis.scrollY ?? 0
  state.back = state.page
  state.page = 'ticket'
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
  state.scenario = index
  if (!index || index === 10) return
  enter(index < 4 ? roles[0] : index >= 8 ? roles[2] : roles[1])
  go(
    ['', 'home', 'new', 'home', 'tickets', 'tickets', 'reviews', 'tasks', 'settings', 'knowledge'][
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
  if (index === 5) openTicket(tickets[1], 'analysis')
  if (index === 6) openTicket(tickets[1], 'review')
  if (index === 7) openTicket(tickets[3], 'monitor')
}
function tools() {
  const s = space()
  return h('div', { class: 'tools row' }, [
    h('strong', copy.synthetic),
    select(copy.scenario, String(state.scenario), scenarios.map((label, i) => ({ value: String(i), label })), (v) => reset(Number(v))),
    button(copy.reset, () => {
      sessionStorage.removeItem('airedale.preview.sidebar')
      reset()
    }),
    state.role &&
      select(copy.switchRole, state.role, roleOptions(), (v) => {
        const t = selected()
        enter(v)
        if (t && visible().includes(t)) {
          go(team() ? 'tickets' : 'reports')
          openTicket(t)
        }
      }),
    state.role &&
      button(s.access ? copy.revoke : copy.restore, () => {
        s.access = !s.access
        if (!s.access) {
          teamNotes.clear()
          for (const t of s.cases) if (t.control === 'active' && t.sourceState === 'open') pause(t, 'paused')
        }
        go('home')
      }),
  ])
}
const row = (...children: VNodeChild[]) => h('div', { class: 'row' }, children)
// Each line of plain text is its own paragraph.
const panel = (...children: VNodeChild[]) => h('section', { class: 'ds-panel stack' },
  children.map((child) => typeof child === 'string' ? h('p', child) : child))
const title = (text: string) => h('h1', { tabindex: -1 }, text)
const heading = (text: string) => h('h2', text)
const notify = (message: Text) => {
  notice.value = message
}
function create(original: Report, files: string[]) {
  const t = submit(space(), crypto.randomUUID(), original, files, !state.role)
  go('accepted')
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
  if (!space().access) return panel(copy.noAccess)
  if (state.page === 'accepted') {
    const t = selected()
    if (!t) return panel(copy.tokenInvalid)
    return panel(
      title(copy.acceptedKey(t.displayKey)),
      h('div', [badge(ticketState(t))]),
      copy.receipt(t.receipt.receiptId),
      state.token && h('strong', copy.token(state.token)),
      row(
        button(copy.openTicket, () => openTicket(t, 'chat', state.token), true),
        button(copy.resend, () => {
          const old = submit(space(), t.receipt.operationId, t.original, t.files, !state.role)
          notify(() => copy.reused(old.displayKey))
        }),
      ),
    )
  }
  return [
    title(pageName(state.page)),
    h('p', state.workspace + copy.place),
    h(ReportForm, { send: create, attachmentHint: copy.dropHint }),
  ]
}
function publicPage() {
  if (state.page === 'login')
    return h('main', { class: 'login-shell' }, [
      loginPoster('Airedale', copy.poster, art),
      h(DisplayButton),
      h('section', { class: 'login-card' }, [
        tools(),
        title(copy.signInTitle),
        h('label', [copy.identity, select(copy.identity, draft.login, roleOptions(), (v) => (draft.login = v))]),
        button(pageName('login'), () => enter(draft.login), true),
        row(
          button(pageName('public'), () => go('public')),
          button(pageName('lookup'), () => go('lookup')),
        ),
      ]),
    ])
  return h('main', { class: 'public stack' }, [
    h(DisplayButton),
    row(
      h('img', { src: logo, width: 32, alt: 'Airedale' }),
      ...['login', 'public', 'lookup'].map((v) => button(pageName(v), () => go(v))),
    ),
    tools(),
    state.page === 'lookup'
      ? panel(
          title(pageName('lookup')),
          field(copy.number, draft.number, (v) => (draft.number = v)),
          field(copy.credential, draft.token, (v) => (draft.token = v)),
          button(
            copy.lookUp,
            () => {
              const t = lookup(space(), draft.number, draft.token)
              if (t) openTicket(t, 'chat', draft.token)
              else notify(() => copy.lookupFailed)
            },
            true,
          ),
        )
      : state.page === 'ticket'
        ? detail()
        : intake(),
    feedback(),
  ])
}
function feedback() {
  return h('div', { role: 'status', class: 'notice' }, notice.value)
}
const failed = (t: Case) => team() && t.tasks.some((a) => a.state === 'failed') && badge(mark('alert', copy.taskFailed, 'danger'))
const view = (t: Case, tab: string) => ({
  open: () => openTicket(t, tab),
  note: [copy.files(t.files.length), ...t.files].join(' · '),
})
const ticket = (t: Case, tab = 'chat') => ticketRow(t, { ...view(t, tab), extra: failed(t) })
function home() {
  const all = visible()
  const needs = team()
    ? all.filter((t) => t.sourceState === 'open')
    : all.filter((t) => t.waitingFor === 'reporter')
  return [
    title(pages.home),
    row(
      button(pages.new, () => go('new'), true),
      button(pages.reports, () => go('reports')),
      button(copy.setHome, () => go('profile')),
    ),
    team() &&
      row(
        button(pages.handoffs, () => go('handoffs')),
        button(pages.reviews, () => go('reviews')),
        button(pages.tasks, () => go('tasks')),
      ),
    panel(
      heading(team() ? pages.todo : copy.needsReporter),
      h('div', needs.map((t) => ticket(t))),
      !needs.length && copy.nothingToDo,
    ),
    admin() &&
      panel(
        heading(copy.spaceOverview),
        copy.overview(all.length),
        button(copy.viewReport, () => go('metrics')),
      ),
    !team() &&
      panel(
        heading(copy.recent),
        h('div', all.filter((t) => !needs.includes(t)).slice(0, 3).map((t) => ticket(t))),
      ),
  ]
}
function list() {
  const l = state.list
  const p = state.page
  const tasks = ['tasks', 'runs'].includes(p)
  const items = visible().filter((t) => {
    if (p === 'reports' && !t.own) return false
    if (p === 'handoffs' && !['awaiting_human', 'paused'].includes(t.control)) return false
    if (p === 'reviews' && (t.progress !== 'waiting_review' || t.decision)) return false
    if (p === 'todo' && t.sourceState !== 'open') return false
    if (p === 'cases' && t.sourceState !== 'closed') return false
    if (tasks && !t.tasks.length) return false
    return (
      (l.filter === 'all' || l.filter === t.sourceKind) &&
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
          copy.page(l.page + 1, batch.length) + (l.board ? copy.boardNote : ''),
        ),
      l.page > 0 && button(common.previousPage, () => move(-1)),
      (l.page + 1) * 3 < items.length && button(common.nextPage, () => move(1)),
    ])
  const target = tasks ? 'monitor' : p === 'reviews' || p === 'handoffs' ? 'review' : 'chat'
  return [
    title(pageName(p)),
    h('div', { class: 'ds-toolbar' }, [
      layoutSwitch(l.board, (board) => (l.board = board)),
      h('div', { class: 'ds-toolbar-end' }, [
        h('input', {
          type: 'search',
          'aria-label': copy.searchLabel,
          placeholder: copy.searchLabel,
          value: l.query,
          onInput: (e: Event) => {
            l.query = (e.target as HTMLInputElement).value
            l.page = 0
          },
        }),
        select(common.source, l.filter, [{ value: 'all', label: copy.allSources }, { value: 'builtin', label: common.builtin }, 'jira', 'gitlab'], (v) => {
          l.filter = v
          l.page = 0
        }),
      ]),
    ]),
    pager(true),
    !batch.length
      ? h('p', { class: 'ds-empty' }, copy.noMatch)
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
    heading(copy.original),
    h('p', report.description),
    ...[report.occurredAt, report.steps, report.expectedResult, report.impact, ...t.files]
      .filter(Boolean)
      .map((v) => h('small', v)),
    t.publishedSummary && h('div', { class: 'summary-note' }, [origins[t.publishedSummary.origin] + copy.summary, h('p', t.publishedSummary.text)]),
    heading(copy.conversation),
    ...t.timeline.map((line) =>
      h('article', [h('strong', origins[line.origin]), h('p', line.text)]),
    ),
    t.sourceState === 'open' && [
      field(copy.replyLabel, draft.reply, (v) => (draft.reply = v), true),
      row(
        button(
          team() ? copy.sendReply : copy.sendInfo,
          () => {
            if (team()) record(t, draft.reply)
            else supplement(s, t, draft.reply)
            draft.reply = ''
          },
          true,
          !draft.reply.trim(),
        ),
        !team() && t.control === 'active' && button(copy.askPerson, () => pause(t, 'awaiting_human')),
        !team() &&
          t.control !== 'manual_takeover' &&
          button(copy.dispute, () => {
            record(t, '對處理結果提出異議')
            pause(t, 'awaiting_human')
          }),
        t.progress === 'waiting_confirmation' &&
          !team() &&
          button(copy.confirmFixed, () => {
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
  { key: 'chat', get label() { return tabs.chat }, icon: 'chat' },
  { key: 'internal', get label() { return tabs.internal }, icon: 'lock' },
  { key: 'analysis', get label() { return tabs.analysis }, icon: 'spark' },
  { key: 'review', get label() { return tabs.review }, icon: 'review' },
  { key: 'monitor', get label() { return tabs.monitor }, icon: 'clock' },
]
function detail() {
  const t = selected()
  if (!t) return panel(copy.ticketDenied)
  const s = space()
  const leave = () => (state.back === 'accepted' ? go(state.role ? 'reports' : 'lookup') : back())
  if (t.blockedVersion)
    return panel(title(copy.versionTitle), copy.versionHint, button(copy.back, leave))
  const internal = team() && state.tab !== 'chat'
  return [
    row(
      h('button', { type: 'button', onClick: leave }, [icon('back'), copy.back]),
      h('span', { class: 'ticket-key' }, t.displayKey),
      badge(ticketState(t)),
      t.tasks[0] && badge(taskState(t.tasks[0])),
    ),
    title(t.summary),
    t.classification &&
      h(
        'small',
        origins[t.classification.origin] + copy.severity +
          t.classification.severity +
          copy.slash +
          t.classification.priority +
          (t.priorityOverride ? copy.override(t.priorityOverride) : ''),
      ),
    nextStep(t),
    team() && tabList('case', copy.caseContent, caseTabs, state.tab, (tab) => {
      state.tab = tab
      notice.value = ''
    }),
    h('div', { class: 'ds-detail' }, [
      team() ? tabPanel('case', state.tab, work(s, t, internal)) : h('div', { class: 'stack' }, work(s, t, internal)),
      h('div', { class: 'stack' }, [
        h('details', { class: 'ds-panel progress', open: matchMedia('(min-width:961px)').matches }, [
          h('summary', copy.progress),
          ...progress(t),
        ]),
        state.role && t.sourceState === 'open' && simulation(s, t, notify, team()),
      ]),
    ]),
  ]
}
function work(s: Space, t: Case, internal: boolean): VNodeChild[] {
  if (!internal) return [conversation(t)]
  if (state.tab === 'analysis') return [analysis(s, t)]
  if (state.tab === 'monitor') return [monitor(t)]
  if (state.tab === 'review')
    return [
      review(s, t, admin()),
      row(
        button(copy.toHandoffs, () => go('handoffs')),
        button(copy.toReviews, () => go('reviews')),
      ),
    ]
  return [
    panel(
      heading(copy.internalTitle),
      ...(teamNotes.get(t.ticketId) ?? []).map((n) => h('p', n)),
      field(copy.internalDraft, draft.note, (v) => (draft.note = v), true),
      button(
        copy.addNote,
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
  if (p === 'profile')
    return panel(
      title(pageName(p)),
      copy.defaultHome,
      select(copy.defaultHome, s.home[state.role] ?? 'home', allowed().map(value => ({ value, label: pageName(value) })), (v) => (s.home[state.role] = v)),
      button(copy.openHome, () => enter(state.role)),
    )
  if (p === 'settings')
    return panel(
      title(copy.spaceAndAi),
      facts([
        [copy.mode, copy.modeValue],
        [copy.connection, badge(s.ai ? mark('check', copy.ok, 'success') : mark('pause', common.disable))],
        [copy.budget, copy.budgetValue],
        [copy.missing, copy.missingValue],
      ]),
      row(button(s.ai ? copy.disableAi : copy.enableAi, () => {
        s.ai = !s.ai
        if (!s.ai)
          for (const t of s.cases) if (t.control === 'active' && t.sourceState === 'open') pause(t, 'paused')
      }),
      button(copy.toManual, () => go('handoffs'))),
    )
  if (p === 'sources') return panel(title(pageName(p)), copy.builtinOk, copy.externalNote)
  if (p === 'system')
    return panel(
      title(pageName(p)),
      copy.adminScope,
      copy.engineerScope,
      copy.reporterScope,
    )
  if (p === 'knowledge' || p === 'documents')
    return panel(
      title(pageName(p)),
      s.knowledge
        ? [
            heading('權限排查指南'),
            h('div', [badge(s.confirmed ? mark('check', copy.confirmed, 'success') : mark('spark', copy.candidate, 'accent'))]),
            h('p', '先核對群組成員，再比對來源授權。引用 · AD-106'),
          ]
        : copy.noKnowledge,
      row(s.knowledge && !s.confirmed && button(copy.confirmCandidate, () => (s.confirmed = true), true),
      button(s.knowledge ? copy.revokeKnowledge : copy.restoreKnowledge, () => (s.knowledge = !s.knowledge)),
      button(copy.viewReport, () => go('metrics'))),
    )
  if (p === 'metrics')
    return panel(
      title(pageName(p)),
      copy.scope,
      facts([
        [copy.expired, copy.tickets(visible().filter((t) => t.closureReason === 'expired').length)],
        [copy.confirmFixed, copy.tickets(visible().filter((t) => t.closureReason === 'confirmed').length)],
        [copy.analyzedLabel, copy.analyzed(visible().filter((t) => t.classification).length)],
      ]),
      copy.expiredHint,
    )
  return list()
}
function screen() {
  if (!space().access) return panel(title(copy.noAccess), copy.cleared)
  switch (state.page) {
    case 'home':
      return home()
    case 'accepted':
    case 'new':
      return intake()
    case 'ticket':
      return detail()
    default:
      return allowed().includes(state.page) ? settings() : panel(copy.forbidden)
  }
}
export const Preview = defineComponent({
  setup() {
    return () => state.scenario === 10
      ? h(DecisionPreview, { onExit: () => reset() }, { default: tools })
      : state.role
        ? h(
            Sidebar,
            {
              page: state.page,
              pageTitle: pageName(state.page),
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
