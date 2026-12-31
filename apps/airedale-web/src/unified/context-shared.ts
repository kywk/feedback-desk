import { list as join, note, type Text } from '../locale.ts'
import { copy, categories, kinds } from '../locales/sdlc-ctx.ts'
import { h, onBeforeUnmount, ref, shallowRef, type VNodeChild } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button, field, select } from './controls.ts'
import { failure, post } from './work-data.ts'
import type { PageContext } from './views.ts'

export { categories, blocked, kinds } from '../locales/sdlc-ctx.ts'
export type Source = Schema['ContextSource']
export const keys = Object.keys(categories) as (keyof typeof categories)[]
export const source = (s: Source) => [kinds[s.kind], s.sourceId, s.version].join(' · ')
export const list = (items?: string[]) => items && join(items) || copy.none
export const lines = (v: string) => v.split('\n').map(x => x.trim()).filter(Boolean)
export function choice<K extends string>(name: string, labels: Record<K, string>, value: K, set: (v: K) => void) {
  return h('label', [name, select(name, value, Object.keys(labels).map(k => ({ value: k, label: labels[k as K] })), v => set(v as K))])
}
export function sources(items: Source[], label = copy.source) {
  return h('div', { class: 'stack' }, [
    ...items.map((s, i) => h('div', { class: 'row' }, [
      choice(copy.sourceType(label), kinds, s.kind, v => { s.kind = v }),
      field(label + ' ID', s.sourceId, v => { s.sourceId = v.trim() }),
      field(copy.sourceVersion(label), s.version, v => { s.version = v.trim() }),
      button(copy.remove(label), () => items.splice(i, 1)),
    ])),
    button(copy.add(label), () => items.push({ kind: 'evidence', sourceId: '', version: '' })),
  ])
}
export function checked(items: Source[]) {
  if (!items.length || items.some(s => !s.version || !id(s.sourceId)) ||
      new Set(items.map(source)).size !== items.length) throw new ApiError(400)
  return items
}
export function compare(before: string, after: string) {
  const a = before.split('\n'), b = after.split('\n')
  return h('div', { class: 'context-diff' }, [h('strong', copy.original), h('strong', copy.changed),
    ...Array.from({ length: Math.max(a.length, b.length) }, (_, i) => [
      h(a[i] === b[i] ? 'span' : 'del', a[i]), h(a[i] === b[i] ? 'span' : 'ins', b[i]),
    ])])
}
// Render only local text. Links, HTML and image references never become active markup.
export function markdown(text: string) {
  return h('div', { class: 'context-text' }, text.split(/\n{2,}/).map(part =>
    /^#{1,6} /.test(part) ? h('h3', part.replace(/^#+ /, '')) : h('p', part.split(/(\*\*[^*]+\*\*)/g)
      .map((s, i) => i % 2 ? h('strong', s.slice(2, -2)) : s))))
}
export function editor(value: string, set: (v: string) => void, signal: AbortSignal, load = set) {
  return [field(copy.markdown, value, set, true), h('label', [copy.loadMarkdown, h('input', {
    type: 'file', accept: '.md,.markdown,text/markdown', async onChange(e: Event) {
      const el = e.target as HTMLInputElement, file = el.files?.[0]
      if (!file) return
      const text = file.size <= 262144 ? await file.text().catch(() => '') : ''
      if (!el.isConnected || signal.aborted || el.files?.[0] !== file) return
      el.value = ''
      if (text.trim() && text.length <= 65536) load(text)
      else { el.setCustomValidity(copy.invalidFile); el.reportValidity(); el.setCustomValidity('') }
    },
  })]), h('details', [h('summary', copy.markdownPreview), markdown(value)])]
}

export type Session = {
  ctx: PageContext
  signal: AbortSignal
  read: <T>(path: string) => Promise<{ data: T; etag: string }>
  run: (job: () => Promise<void>) => void
  write: (path: string, match: string, body: unknown) => Promise<void>
}
type Render = () => VNodeChild

// Each projection owns its drafts. Replacing it aborts even a pending POST or file read.
export function projection(ctx: PageContext, load: (s: Session) => Promise<Render>, denied?: (e: unknown) => void) {
  const principalId = ctx.principal.userId, workspaceId = ctx.workspace.workspaceId
  const roles = ctx.workspace.roles.join()
  const render = shallowRef<Render>(), busy = ref(false), message = note()
  let active: AbortController | undefined
  function clear() {
    active?.abort()
    render.value = undefined
    message.value = ''
    busy.value = false
  }
  onBeforeUnmount(clear)
  ctx.signal.addEventListener('abort', clear, { once: true })
  onBeforeUnmount(() => ctx.signal.removeEventListener('abort', clear))
  function refresh(saved: Text = '') {
    clear()
    if (ctx.signal.aborted) return
    active = new AbortController()
    const signal = active.signal
    function guard() {
      signal.throwIfAborted()
      const { principal: p, workspace: w } = ctx
      if (principalId !== p.userId || workspaceId !== w.workspaceId || roles !== w.roles.join() ||
        p.kind !== 'human' || w.state !== 'active' || p.workspaceId !== w.workspaceId ||
        p.organizationId !== w.organizationId || !ctx.allowed.has(ctx.page)) throw new ApiError(403)
    }
    const revisions = new Map<string, string>()
    async function read<T>(path: string) {
      guard()
      const result = await ctx.request<T>(path, { signal })
      guard()
      if (!/^"[\x21\x23-\x7e]+"$/.test(result.etag)) throw new ApiError(428)
      revisions.set(path, result.etag)
      return result
    }
    // Workspace membership alone cannot detect revocation of a source.
    let checking = false
    async function verifySources() {
      if (busy.value || checking || signal.aborted || document.hidden) return
      checking = true
      try {
        for (const [path, etag] of revisions) {
          const result = await ctx.request(path, { signal })
          guard()
          if (result.etag !== etag) throw new ApiError(412)
        }
      } catch (e) {
        if (signal.aborted) return
        clear()
        message.value = () => failure(e)
        denied?.(e)
      } finally { checking = false }
    }
    if (typeof window !== 'undefined' && typeof document !== 'undefined' && typeof window.setInterval === 'function') {
      const timer = window.setInterval(verifySources, 60000)
      window.addEventListener('focus', verifySources, { signal })
      document.addEventListener('visibilitychange', verifySources, { signal })
      signal.addEventListener('abort', () => window.clearInterval(timer), { once: true })
    }
    async function run(job: () => Promise<void>) {
      if (busy.value || signal.aborted) return
      busy.value = true
      message.value = ''
      try { guard(); await job(); guard() }
      catch (e) {
        if (signal.aborted) return
        if (!(e instanceof ApiError && [400, 422].includes(e.status))) clear()
        message.value = () => failure(e)
        if (e instanceof ApiError && [401, 403, 404, 412].includes(e.status)) denied?.(e)
      } finally { if (!signal.aborted) busy.value = false }
    }
    async function write(path: string, match: string, body: unknown) {
      guard()
      const result = await post<Schema['VersionOutcome']>(ctx.request, path, match, body, 200, signal)
      guard()
      if (!result.receipt?.receiptId || result.receipt.state !== 'recorded') throw new ApiError(503)
      refresh(() => copy.recorded(result.versionId, result.receipt.receiptId))
    }
    void run(async () => {
      const view = await load({ ctx, signal, read, run, write })
      guard()
      render.value = view
      message.value = saved
    })
  }
  return { refresh, clear, view: () => [
    busy.value && h('p', { role: 'status' }, copy.checking),
    message.value && h('p', { role: 'status' }, message.value),
    render.value && h('div', { inert: busy.value, class: 'stack' }, [render.value()]),
    button(copy.reload, () => refresh(), false, busy.value),
  ] }
}
