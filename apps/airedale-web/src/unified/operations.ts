import { onBeforeUnmount } from 'vue'
import type { AdminContext } from './views.ts'
import { uuid } from './api.ts'

export function watchAccess(signal: AbortSignal, refresh: () => void) {
  if (typeof window === 'undefined' || typeof document === 'undefined') return
  const check = () => { if (!signal.aborted && !document.hidden) refresh() }
  const timer = window.setInterval(check, 60000)
  window.addEventListener('focus', check, { signal })
  document.addEventListener('visibilitychange', check, { signal })
  const stop = () => window.clearInterval(timer)
  signal.addEventListener('abort', stop, { once: true })
  onBeforeUnmount(stop)
}

export function ticketPage(ctx: AdminContext, ticketId: string) {
  if (!uuid.test(ticketId)) return
  if (ctx.allowed.has('tickets')) return 'tickets'
  if (ctx.allowed.has('reports')) return 'reports'
}
