import { uuid, type Schema } from './api.ts'
import { pages } from '../locales/navigation.ts'
import { partitions } from '../locales/routes.ts'
import { copy } from '../locales/home.ts'

export { pages, partitions }
export type Page = keyof typeof pages
export const queues = { todo: 'todo', handoffs: 'handover', reviews: 'review' } as const
export const deskPages = ['reports', 'tickets', ...Object.keys(queues)]
export type Destination = { page: Page; ticketId?: string; filter?: string }

export function publicRoute(hash: string) {
  const match = /^#\/(lookup|public)(?:\/([^/]+)(?:\/([^/]+))?)?$/.exec(hash)
  if (!match) return
  const [, mode, space = '', product = ''] = match
  if ((space && !uuid.test(space)) || (product && (mode !== 'public' || !uuid.test(product)))) return
  return { lookup: mode === 'lookup', space, product }
}

export function permitted(roles: Schema['Workspace']['roles'], platformAdmin: boolean, orgAdmin = false) {
  const allowed = new Set<Page>(['home', 'profile'])
  const add = (...keys: Page[]) => keys.forEach(key => allowed.add(key))
  if (roles.includes('reporter') || roles.includes('developer')) add('new', 'reports')
  if (roles.includes('developer') || roles.includes('reviewer') || roles.includes('viewer'))
    add('tickets', 'knowledge', 'documents', 'metrics')
  if (roles.includes('developer')) add('todo', 'handoffs', 'tasks', 'cases')
  if (roles.includes('reviewer')) add('reviews')
  if (roles.includes('workspace_admin')) add('settings', 'sources', 'runs')
  if (platformAdmin || orgAdmin) add('system')
  return allowed
}

export type Partition = keyof typeof partitions
export function sectionsFor(page: 'settings' | 'system', orgAdmin: boolean): Partition[] {
  if (page === 'settings') return ['workspace', 'members', 'integration', 'providers', 'policy', 'identity', 'retention']
  return orgAdmin ? ['workspace', 'members', 'integration', 'vault', 'retention'] : ['workspace', 'vault']
}

export function preferredPage(allowed: Set<Page>, value: string | null): Page {
  return allowed.has(value as Page) ? value as Page : 'home'
}

export function resolve(hash: string, space: string, allowed: Set<Page>, orgAdmin = false): Destination | undefined {
  const [path, query] = hash.split('?')
  const [root, workspaceId, key, ticketId, ...rest] = path.split('/')
  if (root !== '#' || workspaceId !== space || !allowed.has(key as Page) || rest.length) return
  if (ticketId !== undefined && (!uuid.test(ticketId) || !deskPages.includes(key))) return
  const filter = new URLSearchParams(query).get('filter') ?? undefined
  if (key === 'settings' || key === 'system') {
    const section = filter ?? 'workspace'
    if (!sectionsFor(key, orgAdmin).includes(section as Partition)) return
    return { page: key, filter: section }
  }
  if (filter && !homeSections(allowed).some(s => s.actions.some(([, target, f]) => target === key && f === filter))) return
  return { page: key as Page, ticketId, filter }
}

export function homeSections(allowed: Set<Page>) {
  const sections: { title: string; actions: [string, Page, string?][] }[] = []
  if (allowed.has('todo') || allowed.has('reviews') || allowed.has('tickets')) {
    sections.push({ title: copy.workbench, actions: [
      [pages.todo, 'todo'], [copy.handoffs, 'handoffs'], [copy.reviews, 'reviews'],
      [copy.stuck, 'tasks', 'attention'], [copy.urgent, 'tickets', 'urgent'],
    ] })
  }
  if (allowed.has('reports')) sections.push({ title: copy.reporting, actions: [
    [copy.needsInput, 'reports', 'waiting_input'], [copy.needsConfirmation, 'reports', 'waiting_confirmation'], [copy.recent, 'reports'],
  ] })
  if (allowed.has('settings') || allowed.has('metrics') || allowed.has('system')) sections.push({ title: copy.administration, actions: [
    [copy.overview, 'settings'], [copy.efficiency, 'metrics'], [copy.usage, 'metrics', 'usage'], [copy.sources, 'runs'],
    [pages.system, 'system'],
  ] })
  for (const section of sections) section.actions = section.actions.filter(([, page]) => allowed.has(page))
  return sections
}

export function defaultKey(user: string, space: string) {
  return 'airedale.home.' + user + '.' + space
}
