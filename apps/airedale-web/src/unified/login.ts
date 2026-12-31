import { h } from 'vue'
import { loginPoster } from '@airedale/ui'
import art from '../brand/login-art.webp'
import mark from '../brand/mark.svg'
import type { Schema } from './api.ts'
import { DisplayButton } from './preferences.ts'
import { copy } from '../locales/login.ts'

export const title = (label: string) => h('h1', { tabindex: -1 }, label)
export type LoginState = { error: string; account: string; busy: boolean }

export function loginView({ error, account, busy }: LoginState, submit: (body: Schema['LocalLogin']) => void, oidc: (providerId: string) => void) {
  return h('main', { class: 'login-shell' }, [
    loginPoster('Airedale', copy.tagline, art),
    h(DisplayButton),
    h('section', { class: 'login-card' }, [
      h('img', { src: mark, alt: '', width: 44 }),
      title(copy.heading),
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
        h('label', [copy.account, h('input', { name: 'login', autocomplete: 'username', autocapitalize: 'none', spellcheck: false, required: true, defaultValue: account, readonly: busy })]),
        h('label', [copy.password, h('input', { name: 'password', type: 'password', autocomplete: 'current-password', required: true, readonly: busy })]),
        h('button', { type: 'submit', class: 'primary', disabled: busy }, busy ? copy.signingIn : copy.signIn),
      ]),
      h('details', [
        h('summary', copy.useOidc),
        h('form', { class: 'stack', onSubmit(e: Event) {
          e.preventDefault()
          if (busy) return
          oidc(String(new FormData(e.currentTarget as HTMLFormElement).get('provider')).trim())
        } }, [
          h('label', [copy.provider, h('input', { name: 'provider', required: true })]),
          h('button', { type: 'submit', disabled: busy }, copy.continueOidc),
        ]),
      ]),
      h('div', { class: 'row' }, [
        h('a', { href: '#/public' }, copy.publicReport), h('a', { href: '#/lookup' }, copy.lookup),
      ]),
    ]),
  ])
}
