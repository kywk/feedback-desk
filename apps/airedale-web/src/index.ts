import { computed, createApp, h, nextTick, ref, shallowRef, watch } from 'vue'
import { album, ApiError, login, readTicket, submission, uuid, type Project, type Ticket } from './api'
import { button, collection, date, detail, type View } from './tickets'
import { useTicketPages } from './ticket-pages'
import { picker, RowAlbum } from './media'
import { openThread, thread } from './thread'
import { choices, workflow } from './workflow'
import { loginPoster } from '@airedale/ui'
import '@airedale/ui/style.css'
import mark from './brand/mark.svg'
import art from './brand/login-art.png'
import './style.css'

const entries = ['公開報案', '限單查詢', '登入'] as const
const paths = {
  公開報案: 'M12 5v14M5 12h14',
  限單查詢: 'M16 16l5 5M18 10a8 8 0 1 1-16 0 8 8 0 1 1 16 0',
  登入: 'M14 4h6v16h-6M3 12h12M10 7l5 5-5 5',
  案件: 'M4 5h16v14H4zM8 10h8M8 14h5',
  新增報案: 'M12 5v14M5 12h14',
}

function icon(d: string) {
  return h('svg', {
    width: 20, height: 20, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor',
    'stroke-width': 1.8, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': true,
  }, [h('path', { d })])
}

type Screen = typeof entries[number] | '案件' | '新增報案' | '已受理'

function field(label: string, name: string, attrs: Record<string, unknown> = {}) {
  return h('label', { key: name }, [label, h(name === 'description' ? 'textarea' : 'input',
    { name, required: true, autocomplete: 'off', ...attrs })])
}

const messages: Record<number, string> = {
  400: '請確認輸入格式。', 401: '登入資訊或憑證無效，請重新確認。',
  403: '目前無權執行此操作。', 404: '找不到專案或案件，或您沒有查看權限。',
  409: '這次操作可能已受理，請先確認，避免重複送單。',
  412: '案件已更新，請重新開啟。', 422: '請檢查欄位內容。',
  413: '附件過大，請縮小後重試。', 428: '無法確認版本，請重新讀取。', 429: '操作過於頻繁，請稍後再試。',
}

createApp({
  setup() {
    const screen = ref<Screen>('公開報案')
    const busy = ref(false)
    const error = ref('')
    const auth = shallowRef<Awaited<ReturnType<typeof login>>>()
    const projects = shallowRef<Project[]>([])
    const project = ref('')
    const projectSelect = ref<HTMLSelectElement>()
    const ticketPages = useTicketPages(cursor => auth.value!.ticketPage(project.value, cursor))
    const { rows } = ticketPages
    const pageSummary = ref<HTMLElement>()
    const board = ref(false)
    const view = ref<View>('詳情')
    const selected = shallowRef<Awaited<ReturnType<typeof readTicket>>>()
    const result = shallowRef<Awaited<ReturnType<ReturnType<typeof submission>>>>()
    let pending: ReturnType<typeof submission> | undefined
    const attachments = picker(() => { pending = undefined })
    const conversation = shallowRef<Awaited<ReturnType<typeof thread>>>()
    const currentProject = computed(() => projects.value.find(p => p.workspaceId === project.value))
    const team = () => !!currentProject.value?.roles?.some(r => r !== 'reporter')
    let expiry: number | undefined
    let opener: HTMLElement | undefined

    const notice = ref('')
    const actions = workflow(run,
      ticket => choices(ticket, currentProject.value?.roles ?? [], !auth.value, auth.value?.session.userId),
      async ticket => {
        if (selected.value?.data === ticket) return selected.value
        if (!auth.value || !rows.value.some(row => row === ticket)) throw new ApiError(403)
        return readTicket(project.value, ticket.ticketId, auth.value.token)
      },
      async (current, accepted) => {
        notice.value = accepted ? '已受理驗收結果，請以最新案件狀態為準。' : '已記錄操作。'
        const detailOpen = selected.value === current
        const account = auth.value
        const list = rows.value
        if (detailOpen) {
          conversation.value = undefined
          selected.value = undefined
        }
        try {
          const updated = await current.reload()
          if (auth.value !== account || rows.value !== list) return
          if (detailOpen) await load(updated)
          else updateRow(updated.data)
        } catch (e) {
          ticketPages.clear()
          throw e
        }
      }, ticket => {
        if (selected.value?.data.ticketId === ticket.ticketId) {
          conversation.value = undefined
          selected.value = undefined
          opener = undefined
        }
        rows.value = rows.value.filter(row => row.ticketId !== ticket.ticketId)
        notice.value = '已刪除案件 ' + ticket.displayKey
        // Wait for run() to re-enable the fieldset before restoring focus.
        watch(busy, () => projectSelect.value?.focus(), { once: true, flush: 'post' })
      })

    function updateRow(data: Ticket) {
      rows.value = rows.value.map(row => row.ticketId === data.ticketId ?
        { ...row, ...data, assigneeId: data.assigneeId, assigneeName: data.assigneeName } : row)
    }

    watch([notice, busy], ([value, working], _, cleanup) => {
      if (!value || working) return
      const timer = setTimeout(() => { notice.value = '' }, 3000)
      cleanup(() => clearTimeout(timer))
    })

    const menu = ref<'pages' | 'account'>()
    function dismiss(restoreFocus = true) {
      if (!menu.value) return
      if (restoreFocus) document.querySelector<HTMLElement>('header [aria-expanded=true]')?.focus()
      menu.value = undefined
    }
    function toggle(kind: 'pages' | 'account') {
      if (menu.value === kind) return dismiss()
      menu.value = kind
      nextTick(() => document.querySelector<HTMLElement>('header .open button')?.focus())
    }
    document.addEventListener('click', event => {
      if (event.target instanceof Element && !event.target.closest('header .open, header [aria-expanded]')) {
        dismiss(document.activeElement === document.body || !!document.activeElement?.closest('header .open'))
      }
    }, true)
    matchMedia('(max-width: 800px)').addEventListener('change', () => dismiss())

    function navigate(target: Screen) {
      dismiss()
      if (busy.value) return
      if (!auth.value) clearTimeout(expiry)
      actions.clear()
      notice.value = ''
      conversation.value = undefined
      selected.value = undefined
      opener = undefined
      result.value = undefined
      pending = undefined
      attachments.files.value = []
      screen.value = target
      error.value = ''
    }

    function clearSession() {
      auth.value = undefined
      projects.value = []
      project.value = ''
      ticketPages.clear()
      board.value = false
      busy.value = false
      navigate('登入')
    }

    function deny(status: number) {
      actions.clear()
      notice.value = ''
      conversation.value = undefined
      selected.value = undefined
      ticketPages.clear()
      pending = undefined
      if (auth.value && status === 401) clearSession()
      if (result.value?.receipt) {
        clearTimeout(expiry)
        result.value = undefined
        screen.value = '限單查詢'
      }
    }

    function mediaError(e: unknown) {
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) {
        deny(e.status)
        error.value = messages[e.status]
      } else error.value = '附件讀取失敗，請重新整理。'
    }

    async function run(action: () => Promise<void>) {
      if (busy.value) return
      if (auth.value && Date.parse(auth.value.session.expiresAt) <= Date.now()) return expire()
      if (result.value?.receipt && Date.parse(result.value.receipt.expiresAt) <= Date.now()) {
        deny(401)
        error.value = messages[401]
        return
      }
      busy.value = true
      notice.value = ''
      error.value = ''
      try {
        await action()
      } catch (e) {
        const status = e instanceof ApiError ? e.status : 0
        if ([401, 403, 404, 412, 428].includes(status)) deny(status)
        error.value = messages[status] || '無法確認結果，請稍後再試。'
      } finally {
        busy.value = false
        if (auth.value && Date.parse(auth.value.session.expiresAt) <= Date.now()) expire()
      }
    }

    function scheduleExpiry() {
      const deadline = auth.value?.session.expiresAt ?? result.value?.receipt?.expiresAt
      if (!deadline) return
      const delay = Date.parse(deadline) - Date.now()
      if (delay > 0) expiry = window.setTimeout(scheduleExpiry, Math.min(delay, 2_147_483_647))
      else if (auth.value) expire()
      else {
        deny(401)
        error.value = messages[401]
      }
    }

    function expire() {
      if (busy.value) {
        deny(403)
        return
      }
      clearSession()
      error.value = '登入已逾時，請重新登入。'
    }

    async function refresh() {
      ticketPages.clear()
      const account = auth.value!
      projects.value = await account.projects()
      if (!projects.value.some(p => p.workspaceId === project.value))
        project.value = projects.value[0]?.workspaceId ?? ''
      if (project.value) await ticketPages.first()
    }

    async function load(current: Awaited<ReturnType<typeof readTicket>>, previous?: string[], mark = false) {
      selected.value = current
      conversation.value = undefined
      updateRow(current.data)
      try {
        const build = (ticket: typeof current) => thread(ticket, team(), auth.value?.session.userId ?? ticket.data.reporterRef,
          run, reload, mediaError, previous ?? current.data.attachmentIds ?? [])
        const opened = await openThread(current, build, () => mark && selected.value === current)
        if (selected.value !== current) return
        selected.value = opened.current
        updateRow(opened.current.data)
        conversation.value = opened.value
      } catch (e) {
        if (!(e instanceof ApiError && e.status === 404)) throw e
        // T06 can serve the ticket before child routes are registered. Revalidate access first.
        const checked = await current.reload()
        if (selected.value === current) {
          selected.value = checked
          error.value = '目前無法載入對話與附件。'
        }
      }
    }

    async function reload() {
      const current = selected.value
      if (!current) return
      const previous = conversation.value?.ids
      conversation.value = undefined
      const updated = await current.reload()
      if (selected.value === current) await load(updated, previous)
    }

    function open(id: string, token = auth.value?.token, trigger?: HTMLElement) {
      if (!token) return
      opener = trigger ?? (document.activeElement instanceof HTMLElement ? document.activeElement : undefined)
      return run(async () => {
        view.value = '詳情'
        const list = rows.value
        const before = rows.value.find(row => row.ticketId === id)
        const current = await readTicket(project.value, id, token)
        if (rows.value === list && (auth.value?.token === token || !auth.value)) await load(current, before?.attachmentIds, true)
      })
    }

    function close() {
      if (busy.value) return
      const id = selected.value?.data.ticketId
      actions.clear()
      notice.value = ''
      conversation.value = undefined
      selected.value = undefined
      error.value = ''
      nextTick(() => {
        if (opener?.isConnected) opener.focus()
        else (document.querySelector<HTMLElement>(`button[data-ticket="${id}"]`) ??
          document.querySelector<HTMLElement>('main button, main input'))?.focus()
        opener = undefined
      })
    }

    function markRead() {
      const current = selected.value
      if (!current?.markRead) return
      run(() => load(current, conversation.value?.ids, true))
    }

    function submit(event: Event) {
      event.preventDefault()
      if (busy.value) return
      const form = event.target as HTMLFormElement
      const fields = new FormData(form)
      const get = (name: string) => String(fields.get(name) ?? '')
      if (screen.value === '登入') {
        run(async () => {
          form.reset()
          auth.value = await login({ login: get('login').trim(), password: get('password') })
          project.value = ''
          scheduleExpiry()
          screen.value = '案件'
          await refresh()
        })
        return
      }
      if (!auth.value) project.value = get('project').trim()
      if (screen.value === '限單查詢') {
        const token = get('token').trim()
        const ticketId = get('ticket').trim()
        const input = form.elements.namedItem('token') as HTMLInputElement
        input.value = ''
        open(ticketId, token)
        return
      }
      const summary = get('summary')
      const description = get('description')
      if (!summary.trim() || !description.trim()) {
        error.value = '請填寫標題與問題說明。'
        return
      }
      run(async () => {
        pending ??= submission(project.value, {
          summary, description, reporterName: get('reporterName').trim() || undefined,
          category: get('category').trim() || undefined,
        }, auth.value?.token, attachments.files.value)
        result.value = await pending()
        attachments.files.value = []
        pending = undefined
        screen.value = '已受理'
        if (result.value.receipt) scheduleExpiry()
      })
    }

    function entry() {
      const mode = screen.value
      const lookup = mode === '限單查詢'
      const signingIn = mode === '登入'
      const action = signingIn ? '登入' : lookup ? '查詢案件' : '送出報案'
      return h('form', { class: signingIn ? 'login-form' : 'sheet', key: mode, onSubmit: submit, onInput: () => { pending = undefined } }, [
        h('h1', signingIn ? '登入 Airedale' : mode),
        h('p', signingIn ? '使用本機帳號查看授權專案與案件。' : lookup ?
          '請輸入受理時取得的三項資料，僅能查看該案。' :
          auth.value ? currentProject.value?.name :
          '無須登入。送出後請保存限單憑證，方便日後查詢。'),
        signingIn ? [
          field('帳號', 'login', { autocomplete: 'username', pattern: '.*\\S.*' }),
          field('密碼', 'password', { type: 'password', autocomplete: 'current-password' }),
        ] : [
          !auth.value && field('專案 ID', 'project', { pattern: uuid.source, defaultValue: project.value || undefined,
            placeholder: '請填入專案提供的 UUID' }),
          lookup ? [
            field('案件 ID', 'ticket', { pattern: uuid.source }),
            field('限單憑證', 'token', { type: 'password', pattern: '\\S+' }),
          ] : [
            field('標題', 'summary', { placeholder: '簡短描述發生的問題' }),
            field('問題說明', 'description', { rows: 6, placeholder: '您做了哪些操作？預期和實際結果有何不同？' }),
            attachments.render(),
            h('div', { class: 'pair' }, [field('報案人（選填）', 'reporterName', { required: false }),
              field('分類（選填）', 'category', { required: false })]),
          ],
        ],
        h('div', { class: 'tools' }, [auth.value && button('返回案件', back), h('button', { class: 'primary', type: 'submit' }, action)]),
      ])
    }

    function back() {
      navigate('案件')
      run(refresh)
    }

    function receipt() {
      const { ticketId, receipt } = result.value!
      return h('section', { class: 'sheet' }, [
        h('h1', '報案已受理'), h('p', receipt ? '限單憑證只顯示這一次。請先妥善保存以下資料，再繼續報案。' :
          '案件可能需要一點時間才會出現在清單中。'),
        h('dl', [
          h('dt', '專案 ID'), h('dd', project.value), h('dt', '案件 ID'), h('dd', ticketId),
          receipt && [h('dt', '案件編號'), h('dd', receipt.displayKey),
            h('dt', '限單憑證'), h('dd', { class: 'secret' }, receipt.ticketToken),
            h('dt', '有效期限'), h('dd', date(receipt.expiresAt))],
        ]),
        h('div', { class: 'tools' }, [
          button('查看案件', () => open(ticketId, receipt?.ticketToken)),
          auth.value && button('返回案件', back),
          button('繼續報案', () => navigate(auth.value ? '新增報案' : '公開報案'), true),
        ]),
      ])
    }

    async function turnPage(move: () => Promise<void>) {
      await run(move)
      await nextTick()
      const target = error.value ? document.querySelector<HTMLElement>('main .error') : pageSummary.value
      target?.focus()
      target?.scrollIntoView({ block: 'start' })
    }

    function cases() {
      const previous = ticketPages.number.value > 1
      const paginated = previous || ticketPages.hasNext.value
      const label = '第 ' + ticketPages.number.value + ' 頁'
      function pager(top: boolean) {
        return h('div', { class: 'case-pager', role: 'group', 'aria-label': top ? '案件分頁上方' : '案件分頁下方' }, [
          top && h('p', { ref: pageSummary, class: 'page-summary', tabindex: -1 },
            label + ' · 本頁 ' + rows.value.length + ' 筆' + (board.value ? ' · 各欄僅計本頁' : '')),
          previous && button('上一頁', () => turnPage(ticketPages.previous)),
          !top && h('span', label),
          ticketPages.hasNext.value && button('下一頁', () => turnPage(ticketPages.next)),
        ])
      }
      return [
        h('div', { class: 'tools' }, [
          h('h1', '我的案件'), projects.value.length > 0 && h('select', {
            ref: projectSelect, value: project.value, 'aria-label': '專案',
            onChange: (event: Event) => {
              project.value = (event.target as HTMLSelectElement).value
              run(refresh)
            },
          }, projects.value.map(p => h('option', { value: p.workspaceId }, p.name))),
          project.value && h('div', { class: 'quick-report' }, [button('新增報案', () => navigate('新增報案'), true)]),
        ]),
        h('div', { class: 'tools view-tabs', role: 'group', 'aria-label': '案件檢視' }, [
          ...[false, true].map(isBoard => h('button', {
            type: 'button', class: board.value === isBoard ? 'primary' : '',
            'aria-pressed': board.value === isBoard, onClick: () => { board.value = isBoard },
          }, isBoard ? '看板' : '清單')),
          button('重新整理', () => run(refresh)),
        ]),
        paginated && pager(true),
        (rows.value.length > 0 || (!busy.value && !error.value)) && (!project.value ? h('p', { class: 'empty' }, '尚無可用專案。') :
          collection(rows.value, board.value, (id, trigger) => open(id, undefined, trigger), row => [actions.controls(row), row.attachmentCount > 0 && selected.value?.data.ticketId !== row.ticketId && h(RowAlbum, {
            key: project.value + row.ticketId + row.version,
            load: () => album(project.value, row.ticketId, auth.value!.token, team()),
            fail: mediaError,
          })])),
        paginated && rows.value.length > 0 && pager(false),
      ]
    }

    window.addEventListener('keydown', event => {
      if (event.key === 'Escape' && menu.value) return dismiss()
      if (event.key === 'Tab' && !event.defaultPrevented && !event.shiftKey && !event.altKey && !event.ctrlKey && !event.metaKey) {
        // WebKit can skip buttons when focus starts on the dialog itself.
        const target = event.target
        let first: HTMLElement | null = null
        if (target instanceof HTMLDialogElement && target.open)
          first = target.querySelector('button:enabled, input:enabled, select:enabled, textarea:enabled')
        else if (target === document.body && !document.querySelector('dialog[open]'))
          first = document.querySelector('header .pages-toggle:enabled')?.getClientRects().length
            ? document.querySelector('header .pages-toggle') : document.querySelector('header nav button:enabled')
        if (first) {
          event.preventDefault()
          first.focus()
        }
      }
      if (event.key === 'Escape' && selected.value && view.value === '單頁') close()
    })
    window.addEventListener('pageshow', event => { if (event.persisted) location.reload() })

    return () => {
      const alert = error.value ? h('p', { class: 'error', role: 'alert', tabindex: -1 }, error.value) :
        (busy.value || notice.value) && h('p', { class: busy.value ? 'notice' : 'success-toast', role: 'status' }, busy.value ? '處理中…' : notice.value)
      const single = selected.value && view.value === '單頁'
      if (screen.value === '登入') return h('fieldset', { disabled: busy.value }, [
        h('main', { class: 'login-shell' }, [
          loginPoster('Airedale', '報案與案件追蹤', art),
          h('section', { class: 'login-card' }, [
            alert, entry(),
            h('nav', { 'aria-label': '其他入口' }, [
              button('公開報案', () => navigate('公開報案')),
              button('限單查詢', () => navigate('限單查詢')),
            ]),
          ]),
        ]),
      ])
      const signedIn = !!auth.value
      const pages: readonly (keyof typeof paths)[] = !signedIn ? entries :
        project.value ? ['案件', '新增報案'] : ['案件']
      const home = () => {
        if (single) close()
        else if (screen.value === (signedIn ? '案件' : '公開報案')) dismiss()
        else if (signedIn) back()
        else navigate('公開報案')
      }
      return h('fieldset', { disabled: busy.value }, [
        h('header', [
          !single && h('button', {
            class: 'pages-toggle', 'aria-label': '切換導覽選單', 'aria-expanded': menu.value === 'pages',
            onClick: () => toggle('pages'),
          }, [icon('M3 6h18M3 12h18M3 18h18')]),
          h('button', { class: 'brand', onClick: home }, [h('img', { src: mark, alt: '' }), 'Airedale']),
          !single && h('nav', { class: menu.value === 'pages' ? 'open' : '', 'aria-label': '主導覽' },
            pages.map(mode => h('button', {
              'aria-current': screen.value === mode ? 'page' : undefined,
              onClick: () => {
                if (screen.value === mode) dismiss()
                else if (mode === '案件') home()
                else navigate(mode)
              },
            }, [icon(paths[mode]), mode]))),
          !single && auth.value && h('div', { class: 'account' }, [
            h('button', { 'aria-label': '更多功能', 'aria-expanded': menu.value === 'account',
              onClick: () => toggle('account') }, [
              h('span', auth.value.session.displayName), icon('M6 9l6 6 6-6'),
            ]),
            menu.value === 'account' && h('div', { class: 'open' }, [
              h('strong', '個人'),
              button('登出', () => run(async () => {
                const account = auth.value!
                clearSession()
                busy.value = true
                try { await account.logout() }
                catch { error.value = '已清除本頁資料，但無法確認伺服器是否已登出。' }
              })),
            ]),
          ]),
        ]),
        h('main', [
          !selected.value && alert,
          !single && (screen.value === '案件' ? cases() : screen.value === '已受理' ? receipt() : entry()),
          selected.value && detail(selected.value.data, view.value, v => {
            if (conversation.value?.albumPage.value) conversation.value.toggle()
            view.value = v
          }, close,
            selected.value.markRead ? markRead : undefined, alert, conversation.value, actions.controls(selected.value.data)),
          actions.dialog(error.value),
        ]),
      ])
    }
  },
}).mount('#app')
