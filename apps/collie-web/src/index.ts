/// <reference types="vite/client" />
import { createApp, h } from 'vue'
import { authenticate, beginOidc, consumeCallback, type Schema } from './api.ts'
import { createAccess } from './access.ts'
import RetentionPanel from './retention/RetentionPanel.ts'
import { Administration } from './admin.ts'
import { Workbench, readiness } from './workbench.ts'
import '@airedale/ui/style.css'
import './style.css'

const access = createAccess()
const { view } = access
const provider = import.meta.env.VITE_COLLIE_OIDC_PROVIDER_ID
const roles: Record<Schema['Workspace']['roles'][number], string> = {
  workspace_admin: '工作區管理員',
  developer: '開發人員',
  reviewer: '審查人員',
  viewer: '檢視人員',
  reporter: '報案人',
}

function checkCallback() {
  const query = new URLSearchParams(location.search)
  if (['code', 'state', 'error'].some(key => query.has(key))) {
    history.replaceState(null, '', location.pathname)
    access.login(() => authenticate('finishOidc', consumeCallback(query)))
  }
}
checkCallback()

function submit(event: SubmitEvent) {
  event.preventDefault()
  const form = event.currentTarget as HTMLFormElement
  const data = new FormData(form)
  const login = String(data.get('login')).trim()
  const password = String(data.get('password'))
  form.querySelector<HTMLInputElement>('input[type=password]')!.value = ''
  access.login(() => authenticate('loginLocal', { login, password }))
}

function loginPanel() {
  return [
    h('h1', '登入 Collie'),
    h('form', { onSubmit: submit }, [
      h('label', ['帳號', h('input', { name: 'login', autocomplete: 'username', required: true })]),
      h('label', ['密碼', h('input', { type: 'password', name: 'password', autocomplete: 'current-password', required: true })]),
      h('button', { class: 'primary', disabled: view.busy }, '本機登入'),
    ]),
    h('form', { onSubmit(event: SubmitEvent) {
      event.preventDefault()
      const providerId = provider || String(new FormData(event.currentTarget as HTMLFormElement).get('provider'))
      access.run(async () => beginOidc(await authenticate('startOidc', { providerId })))
    } }, [
      !provider && h('label', ['OIDC 供應者 ID', h('input', {
        name: 'provider', required: true, placeholder: '請輸入管理員提供的 UUID',
        pattern: '[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}',
      })]),
      h('button', { disabled: view.busy }, '使用 OIDC 單一登入'),
    ]),
  ]
}

function picker(label: string, value: string, items: string[][], select: (id: string) => void) {
  return h('label', [label, h('select', {
    value, disabled: view.busy || !items.length,
    onChange: (event: Event) => select((event.target as HTMLSelectElement).value),
  }, [
    h('option', { value: '' }, items.length || view.busy ? '請選擇' + label : '沒有可用的' + label),
    ...items.map(([id, name, slug]) => h('option', { key: id, value: id }, name + '（' + slug + '）')),
  ])])
}

function workspacePanel(user: Schema['Principal']) {
  const current = view.workspace
  const client = access.client()!
  const org = view.org
  const denied = (status: number) => access.denied(client, org, current, status)
  async function created(id: string) {
    await access.selectOrg(org)
    if (view.org === org && view.workspaces.some(w => w.workspaceId === id)) await access.selectWorkspace(id)
    if (view.org === org) view.message = '工作區已建立。'
  }
  async function granted() {
    await access.refresh()
    if (view.org === org) view.message = '已更新連線設定。'
  }
  return [
    h('h1', current ? '工作台' : '選擇工作區'),
    h('p', user.displayName + (user.platformAdmin ? ' · 平台管理員' : '')),
    h('section', { class: 'picker' }, [
      picker('組織', view.org, view.organizations.map(o => [o.organizationId, o.name, o.slug]), access.selectOrg),
      view.org && picker('工作區', current?.workspaceId ?? '',
        view.workspaces.map(w => [w.workspaceId, w.name, w.slug]), access.selectWorkspace),
      h('button', { disabled: view.busy, onClick: access.refresh }, '重新整理權限'),
    ]),
    org && !view.busy && h(Administration, {
      key: org + ':' + current?.workspaceId, client, org, space: current, denied, created, granted,
    }),
    current && h('div', { class: 'row identity', 'aria-live': 'polite' }, [
      h('h2', current.name),
      h('strong', '我的工作區角色'),
      h('div', current.roles.map(role => roles[role]).filter(Boolean).join('、') || '未授予工作區角色'),
    ]),
    current?.roles.includes('workspace_admin') && !view.busy && h(RetentionPanel, {
      key: 'retention:' + current.workspaceId, workspaceId: current.workspaceId, token: client.retentionToken(), onDenied: denied,
    }),
    current && !current.roles.length && readiness(current),
    current && current.roles.length > 0 && !view.busy && h(Workbench, {
      key: current.workspaceId, client, space: current, denied,
    }),
  ]
}

window.addEventListener('pageshow', event => {
  if (event.persisted && view.user) access.refresh()
})
document.addEventListener('visibilitychange', () => {
  if (!document.hidden && view.user && !view.busy) {
    access.refresh()
  }
})

createApp({
  render: () => h('main', { class: view.user ? 'desk' : 'login' }, [
    h('header', [
      h('strong', 'Collie'),
      view.user && h('button', { disabled: view.busy, onClick: access.logout }, '登出'),
    ]),
    h('div', { role: 'status' }, view.busy ? '處理中…' : view.message),
    ...(view.user ? workspacePanel(view.user) : view.busy ? [] : loginPanel()),
  ]),
}).mount('#app')
