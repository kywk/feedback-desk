import { h } from 'vue'
import { loginPoster } from '@airedale/ui'
import art from '../brand/login-art.webp'
import mark from '../brand/mark.svg'
import type { Schema } from './api.ts'
import { LoginPreferences } from './preferences.ts'

export const title = (label: string) => h('h1', { tabindex: -1 }, label)
export type LoginState = { error: string; account: string; busy: boolean }

export function loginView({ error, account, busy }: LoginState, submit: (body: Schema['LocalLogin']) => void, oidc: (providerId: string) => void) {
  return h('main', { class: 'login-shell' }, [
    loginPoster('Airedale', '報案、追蹤與團隊協作', art),
    h(LoginPreferences),
    h('section', { class: 'login-card' }, [
      h('img', { src: mark, alt: '', width: 44 }),
      title('登入 Airedale'),
      error && h('p', { class: 'notice', role: 'alert' }, error),
      h('form', { class: 'stack', onSubmit(e: Event) {
        e.preventDefault()
        if (busy) return
        const form = e.currentTarget as HTMLFormElement
        const data = new FormData(form)
        // The account may be corrected after a failure. Never keep the password.
        form.querySelector<HTMLInputElement>('[name=password]')!.value = ''
        submit({ login: String(data.get('login')).trim(), password: String(data.get('password')) })
      } }, [
        h('label', ['帳號', h('input', { name: 'login', autocomplete: 'username', autocapitalize: 'none', spellcheck: false, required: true, value: account, readonly: busy })]),
        h('label', ['密碼', h('input', { name: 'password', type: 'password', autocomplete: 'current-password', required: true, readonly: busy })]),
        h('button', { type: 'submit', class: 'primary', disabled: busy }, busy ? '登入中…' : '登入'),
      ]),
      h('details', [
        h('summary', '使用組織帳號登入（OIDC）'),
        h('form', { class: 'stack', onSubmit(e: Event) {
          e.preventDefault()
          if (busy) return
          oidc(String(new FormData(e.currentTarget as HTMLFormElement).get('provider')).trim())
        } }, [
          h('label', ['身分提供者 ID', h('input', { name: 'provider', required: true })]),
          h('button', { type: 'submit', disabled: busy }, '前往組織登入'),
        ]),
      ]),
      h('div', { class: 'row' }, [
        h('a', { href: '#/public' }, '公開報案'), h('a', { href: '#/lookup' }, '限單查詢'),
      ]),
    ]),
  ])
}
