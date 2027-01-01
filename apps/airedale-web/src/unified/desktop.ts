import { defineComponent, h, nextTick, onMounted, onUnmounted, ref, shallowRef, watchEffect, type PropType } from 'vue'
import { dates } from '../locale.ts'
import { desktop as text } from '../locales/desktop.ts'
import { copy } from '../locales/shell.ts'
import { ApiError, request, type Schema } from './api.ts'
import { loginFrame, loginView, oidcChallenge } from './login.ts'
import { desktopTransaction } from './routes.ts'

type Resume = { transactionId: string; callback?: Schema['OidcCallback'] }
type Choice = Schema['DesktopConsent']['choice']
const grants = '/auth/desktop/grants'
const expiry = dates({ dateStyle: 'medium', timeStyle: 'medium' })
const pending = 'airedale.desktop.transaction'

async function stateDigest(state: string) {
  const bytes = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(state))
  return Array.from(new Uint8Array(bytes), byte => byte.toString(16).padStart(2, '0')).join('')
}

// The provider returns to the regular Web entry. Only the matching tab and challenge can resume.
export async function resumeDesktop(params: URLSearchParams): Promise<Resume | undefined> {
  const state = params.get('state')
  if (!state) return
  let saved
  try {
    saved = sessionStorage.getItem(pending)
    if (!saved) return
    sessionStorage.removeItem(pending)
  } catch { return }
  const [digest, transactionId] = saved.split(':')
  if (digest !== await stateDigest(state) || !desktopTransaction('?transactionId=' + transactionId)) {
    history.replaceState(null, '', import.meta.env.BASE_URL + 'desktop/authorize')
    return { transactionId: '' }
  }
  const code = params.get('code')
  history.replaceState(null, '', import.meta.env.BASE_URL + 'desktop/authorize?transactionId=' + encodeURIComponent(transactionId))
  const callback = code && !params.has('error') && params.getAll('code').length === 1 && params.getAll('state').length === 1
    ? { code, state } : undefined
  return { transactionId, callback }
}

function callbackUrl(raw: string, issuer: string, choice: Choice) {
  // Match the literal address before URL parsing can normalize host aliases or dot segments.
  if (typeof raw !== 'string' || !/^http:\/\/(127\.0\.0\.1|\[::1\]):[1-9]\d{0,4}\/duke\/callback\?[^#\s]+$/.test(raw))
    throw new ApiError(403)
  const params = new URL(raw).searchParams
  if (params.size !== 3 || params.get('iss') !== issuer || !params.get('state')?.trim() ||
      !(choice === 'approve' ? params.get('code')?.trim() : params.get('error') === 'access_denied'))
    throw new ApiError(403)
  return raw
}

export const Desktop = defineComponent({
  props: { resume: Object as PropType<Resume> },
  setup(props) {
    const transactionId = desktopTransaction(location.search)
    const controller = new AbortController()
    const { signal } = controller
    const grant = shallowRef<Schema['DesktopGrant']>()
    const busy = ref(false)
    const wrong = ref(false)
    const stopped = ref(false)
    const sending = ref(false)
    let token = '', match = '', account = '', deadline = 0
    let timer: number | undefined
    function stop() {
      controller.abort()
      clearTimeout(timer)
      token = match = account = ''
      grant.value = undefined
      stopped.value = true
    }
    function focus() {
      void nextTick(() => document.querySelector('h1')?.focus())
    }
    watchEffect(() => { document.title = copy.tab(text.heading) })

    async function start(input: Schema['LocalLogin'] | Schema['OidcCallback'] | string) {
      if (!transactionId || busy.value || signal.aborted) return
      busy.value = true
      wrong.value = false
      try {
        if (typeof input === 'string') {
          const challenge = await oidcChallenge(signal, input, true)
          const digest = await stateDigest(challenge.state)
          signal.throwIfAborted()
          sessionStorage.setItem(pending, digest + ':' + transactionId)
          location.assign(challenge.url)
          return
        }
        if ('login' in input) account = input.login
        const path = 'login' in input ? '/auth/local' : '/auth/oidc/callback'
        const { data: session } = await request<Schema['Session']>(signal, path,
          { desktopAuth: true, method: 'POST', body: input })
        signal.throwIfAborted()
        token = session.accessToken
        if (!token || !session.userId || !(Date.parse(session.expiresAt) > Date.now())) return stop()
        const { data, etag } = await request<Schema['DesktopGrant']>(signal, grants + '/' + transactionId,
          { desktopAuth: true, token })
        signal.throwIfAborted()
        deadline = Math.min(Date.parse(data.expiresAt), Date.parse(session.expiresAt))
        if (data.transactionId !== transactionId || data.issuer !== location.origin || !data.account.trim() ||
            !data.deviceName.trim() || data.clientId !== 'duke-desktop' || data.scope !== 'duke.session' ||
            !/^"[^"\s]+"$/.test(etag) || !(deadline > Date.now())) return stop()
        match = etag
        grant.value = data
        timer = window.setTimeout(stop, deadline - Date.now())
      } catch (e) {
        if (signal.aborted) return
        if (!token && typeof input !== 'string' && 'login' in input && e instanceof ApiError && e.status === 401)
          wrong.value = true
        else stop()
      } finally {
        busy.value = false
        focus()
      }
    }

    async function decide(choice: Choice) {
      const current = grant.value
      if (!current || sending.value || signal.aborted) return
      if (deadline <= Date.now()) return stop()
      sending.value = true
      grant.value = undefined
      try {
        const body: Schema['DesktopConsent'] = { transactionId: current.transactionId, choice }
        const { data } = await request<{ redirectUri: string }>(signal, grants,
          { desktopAuth: true, method: 'POST', token, match, body })
        if (signal.aborted || deadline <= Date.now()) return stop()
        token = ''
        location.replace(callbackUrl(data.redirectUri, current.issuer, choice))
      } catch { stop() }
    }
    onMounted(() => {
      window.addEventListener('pagehide', stop)
      window.addEventListener('popstate', stop)
      if (!transactionId || location.hash || window.top !== window ||
          (props.resume && (!props.resume.callback || props.resume.transactionId !== transactionId))) stop()
      else if (props.resume?.callback) void start(props.resume.callback)
      focus()
    })
    onUnmounted(() => {
      stop()
      window.removeEventListener('pagehide', stop)
      window.removeEventListener('popstate', stop)
    })
    return () => {
      if (stopped.value) return loginFrame(text.heading, [
        h('p', { role: 'alert', class: 'notice' }, sending.value ? text.unknown : text.failed),
      ])
      if (sending.value) return loginFrame(text.heading, [h('p', { role: 'status' }, text.sending)])
      const data = grant.value
      if (!data) return loginView({ account, busy: busy.value, error: wrong.value ? copy.wrongPassword : '' },
        start, start, text.purpose)
      const rows = [[text.issuer, data.issuer], [text.account, data.account], [text.device, data.deviceName],
        [text.client, data.clientId], [text.scope, data.scope], [text.expiry, expiry(new Date(deadline))]]
      return loginFrame(text.heading, [
        h('p', text.prompt),
        h('dl', rows.flatMap(([label, value]) => [h('dt', [h('strong', label)]), h('dd', [h('bdi', value)])])),
        h('button', { type: 'button', class: 'full', onClick: () => decide('deny') }, text.deny),
        h('button', { type: 'button', class: 'full primary', onClick: () => decide('approve') }, text.approve),
      ])
    }
  },
})
