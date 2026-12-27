import { h } from 'vue'
import { loginPoster } from '@airedale/ui'
import art from '../brand/login-art.png'
import mark from '../brand/mark.svg'
import { button, select } from './controls.ts'
import { homeSections, pages, pageFor, type Page, type Destination } from './routes.ts'
import { Desk, type DeskMemory } from './desk.ts'
import { Intake, type WorkspaceRequest } from './intake.ts'
import type { Schema } from './api.ts'

export const title = (label: string) => h('h1', { tabindex: -1 }, label)
export function loginView(error: string, submit: (body: Schema['LocalLogin']) => void, oidc: (providerId: string) => void) {
  return h('main', { class: 'login-shell' }, [
    loginPoster('Airedale', '報案、追蹤與團隊協作', art),
    h('section', { class: 'login-card' }, [
      h('img', { src: mark, alt: '', width: 44 }),
      title('登入 Airedale'),
      error && h('p', { class: 'notice', role: 'alert' }, error),
      h('form', { class: 'stack', onSubmit(e: Event) {
        e.preventDefault()
        const form = e.currentTarget as HTMLFormElement
        const data = new FormData(form)
        form.reset()
        submit({ login: String(data.get('login')).trim(), password: String(data.get('password')) })
      } }, [
        h('label', ['帳號', h('input', { name: 'login', autocomplete: 'username', required: true })]),
        h('label', ['密碼', h('input', { name: 'password', type: 'password', autocomplete: 'current-password', required: true })]),
        h('button', { type: 'submit', class: 'primary' }, '登入'),
      ]),
      h('details', [
        h('summary', '使用組織帳號登入（OIDC）'),
        h('form', { class: 'stack', onSubmit(e: Event) {
          e.preventDefault()
          oidc(String(new FormData(e.currentTarget as HTMLFormElement).get('provider')).trim())
        } }, [
          h('label', ['身分提供者 ID', h('input', { name: 'provider', required: true })]),
          h('button', { type: 'submit' }, '前往組織登入'),
        ]),
      ]),
      h('div', { class: 'row' }, [
        h('a', { href: '#/public' }, '公開報案'), h('a', { href: '#/lookup' }, '限單查詢'),
      ]),
    ]),
  ])
}

export type PageContext = Destination & {
  workspace: Schema['Workspace']
  principal: Schema['Principal']
  allowed: Set<Page>
  go: (page: Page, filter?: string, ticketId?: string) => void
  request: WorkspaceRequest
  signal: AbortSignal
  desk: DeskMemory
}

export function defaultKey(user: string, space: string) {
  return 'airedale.home.' + user + '.' + space
}

export function content(ctx: PageContext) {
  const { page, workspace, principal, allowed, go } = ctx
  if (page === 'new') return h(Intake, { space: workspace.workspaceId, product: workspace.defaultProductId, authorized: ctx.request,
    track: (ticketId: string) => go('reports', undefined, ticketId) })
  if (page === 'home' || page === 'profile') {
    const key = defaultKey(principal.userId, workspace.workspaceId)
    const preferred = localStorage.getItem(key) as Page
    return [
      h('div', { class: 'row' }, [
        h('strong', principal.displayName), h('span', workspace.name), h('div', { class: 'grow' }),
        allowed.has('new') && button('我要報案', () => go('new'), true),
      ]),
      page === 'home' && homeSections(allowed).map(section =>
        h('section', { class: 'panel stack' }, [
          h('h2', section.title),
          h('div', { class: 'row' }, section.actions.filter(([, target]) => allowed.has(target))
            .map(([label, target, filter]) => button(label, () => go(target, filter)))),
        ])),
      h('label', { class: 'narrow' }, ['預設首頁',
        select('預設首頁', pages[allowed.has(preferred) ? preferred : 'home'],
          Array.from(allowed, k => pages[k]), label => localStorage.setItem(key, pageFor(label)!)),
      ]),
    ]
  }
  return workspacePage(ctx)
}

// U2-03 consumes the scoped request and abort signal. Never retain credentials in page state.
function workspacePage(ctx: PageContext) {
  if (['tickets', 'reports', 'todo', 'handoffs'].includes(ctx.page)) return h(Desk, { ctx })
  return h('section', { class: 'panel stack' }, [
    ctx.filter && h('strong', homeSections(ctx.allowed).flatMap(s => s.actions)
      .find(([, page, filter]) => page === ctx.page && filter === ctx.filter)?.[0]),
    h('p', '此功能尚未開放。'),
    button('回工作區首頁', () => ctx.go('home')),
  ])
}
