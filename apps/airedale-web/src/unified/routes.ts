import type { operations } from '@airedale/airedale-client/unified'
import { uuid, type Schema } from './api.ts'
import { pages, sections as groupTitles } from '../locales/navigation.ts'
import { partitions } from '../locales/routes.ts'
import { copy } from '../locales/home.ts'

export { pages, partitions }
export type Page = keyof typeof pages
export const queues = { todo: 'todo', handoffs: 'handover', reviews: 'review' } as const
export const deskPages = ['reports', 'tickets', ...Object.keys(queues)]
type BoardFilter = NonNullable<operations['readBoard']['parameters']['query']>['filter']
const boardFilters: readonly BoardFilter[] = ['all', 'requires_me', 'mine', 'exception']
export type Destination = {
  page: Page
  ticketId?: string
  workItemId?: operations['readWorkItem']['parameters']['path']['id']
  filter?: string
}

const tasks = {
  start: ['overview', 'spaces', 'home'],
  reporting: ['new', 'reports'],
  daily: ['board', 'todo', 'tickets', 'handoffs', 'reviews'],
  development: ['tasks', 'runs', 'cases', 'documents'],
  administration: ['workflow', 'context', 'knowledge', 'metrics'],
  settings: ['settings', 'sources', 'system', 'profile'],
} satisfies Partial<Record<keyof typeof groupTitles, Page[]>>

export function taskMenu(allowed: Set<Page>) {
  return Object.fromEntries(Object.entries(tasks).map(([group, keys]) =>
    [group, keys.filter(key => allowed.has(key))]))
}

export function publicRoute(hash: string) {
  const match = /^#\/(lookup|public)(?:\/([^/]+)(?:\/([^/]+))?)?$/.exec(hash)
  if (!match) return
  const [, mode, space = '', product = ''] = match
  if ((space && !uuid.test(space)) || (product && (mode !== 'public' || !uuid.test(product)))) return
  return { lookup: mode === 'lookup', space, product }
}

export function permitted(roles: Schema['Workspace']['roles'], platformAdmin: boolean, orgAdmin = false) {
  const allowed = new Set<Page>(['home', 'profile', 'overview', 'spaces'])
  const add = (...keys: Page[]) => keys.forEach(key => allowed.add(key))
  if (roles.includes('reporter') || roles.includes('developer')) add('new', 'reports')
  if (roles.includes('developer') || roles.includes('reviewer') || roles.includes('viewer'))
    add('board', 'tickets', 'knowledge', 'documents', 'metrics')
  if (roles.includes('developer')) add('todo', 'handoffs', 'tasks', 'cases')
  if (roles.includes('reviewer')) add('reviews')
  if (roles.includes('workspace_admin')) add('settings', 'sources', 'runs', 'workflow')
  if (orgAdmin || roles.some(r => ['workspace_admin', 'developer', 'reviewer'].includes(r))) add('context')
  if (platformAdmin || orgAdmin) add('system')
  return allowed
}

export type Partition = keyof typeof partitions
export function sectionsFor(page: 'settings' | 'system', orgAdmin: boolean): Partition[] {
  if (page === 'settings') return ['agents', 'workspace', 'members', 'integration', 'providers', 'policy', 'identity', 'retention']
  return orgAdmin ? ['workspace', 'members', 'integration', 'vault', 'retention'] : ['workspace', 'vault']
}

export function landing(allowed: Set<Page>, value: string | null): Page {
  return value === null && allowed.has('board') ? 'overview' : preferredPage(allowed, value)
}

export function preferredPage(allowed: Set<Page>, value: string | null): Page {
  return allowed.has(value as Page) ? value as Page : 'home'
}

export function resolve(hash: string, space: string, allowed: Set<Page>, orgAdmin = false): Destination | undefined {
  const [path, query, extra] = hash.split('?')
  if (extra !== undefined) return
  const [root, workspaceId, key, resourceId, ...rest] = path.split('/')
  if (root !== '#' || workspaceId !== space || !allowed.has(key as Page) || rest.length) return
  const params = new URLSearchParams(query)
  const filter = params.get('filter') ?? undefined
  if (key === 'board') {
    if (resourceId !== undefined && !uuid.test(resourceId)) return
    if (params.size && (params.size !== 1 || !boardFilters.some(value => value === filter))) return
    return { page: key, workItemId: resourceId, filter }
  }
  const ticketId = resourceId
  if (ticketId !== undefined && (!uuid.test(ticketId) || !deskPages.includes(key))) return
  if ((key === 'workflow' || key === 'context' || key === 'overview' || key === 'spaces') && params.size) return
  if (key === 'settings' || key === 'system') {
    if (key === 'settings' && filter && /^agents:[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(filter))
      return { page: key, filter }
    const section = filter ?? (key === 'settings' ? 'agents' : 'workspace')
    if (!sectionsFor(key, orgAdmin).includes(section as Partition)) return
    return { page: key, filter: section }
  }
  if (filter && !homeSections(allowed).some(s => s.actions.some(([, target, f]) => target === key && f === filter))) return
  return { page: key as Page, ticketId, filter }
}

export function homeSections(allowed: Set<Page>) {
  const sections: { title: string; actions: [string, Page, string?][] }[] = []
  if (allowed.has('board') || allowed.has('reviews') || allowed.has('tickets')) {
    sections.push({ title: groupTitles.daily, actions: [
      [pages.board, 'board'], [pages.todo, 'todo'], [copy.handoffs, 'handoffs'], [copy.reviews, 'reviews'],
      [copy.stuck, 'tasks', 'attention'], [copy.urgent, 'tickets', 'urgent'],
    ] })
  }
  if (allowed.has('reports')) sections.push({ title: copy.reporting, actions: [
    [copy.needsInput, 'reports', 'waiting_input'], [copy.needsConfirmation, 'reports', 'waiting_confirmation'], [copy.recent, 'reports'],
  ] })
  if (allowed.has('settings') || allowed.has('metrics') || allowed.has('system')) sections.push({ title: copy.administration, actions: [
    [pages.workflow, 'workflow'], [copy.overview, 'settings', 'workspace'], [copy.efficiency, 'metrics'], [copy.usage, 'metrics', 'usage'], [copy.sources, 'runs'],
    [pages.system, 'system'],
  ] })
  for (const section of sections) section.actions = section.actions.filter(([, page]) => allowed.has(page))
  return sections
}

export function defaultKey(user: string, space: string) {
  return 'airedale.home.' + user + '.' + space
}

export const desktopRoute = (pathname: string) => pathname === (import.meta.env?.BASE_URL ?? '/') + 'desktop/authorize'

export function desktopTransaction(search: string) {
  if (!search.startsWith('?transactionId=')) return
  return /^\?transactionId=([a-f\d]{8}-[a-f\d]{4}-7[a-f\d]{3}-[89ab][a-f\d]{3}-[a-f\d]{12})$/i.exec(search)?.[1].toLowerCase()
}
