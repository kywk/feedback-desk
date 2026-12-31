import type { operations } from '@airedale/airedale-client/unified'
import { uuid, type Schema } from './api.ts'

export const pages = {
  home: '首頁', new: '我要報案', reports: '我的報案',
  board: '工作看板', workflow: '工作流程', context: '規範與記憶',
  todo: '我的待辦', tickets: '全部工單', handoffs: '待人工介入', cases: '問題案例',
  tasks: 'AI 任務', reviews: '待審查', runs: '執行紀錄',
  knowledge: '問題知識', documents: '文件與規格', metrics: '工作區營運與 AI 成效',
  settings: '工作區設定', sources: '整合與來源', system: '系統管理', profile: '個人設定',
} as const
export type Page = keyof typeof pages
export const queues = { todo: 'todo', handoffs: 'handover', reviews: 'review' } as const
export const deskPages = ['reports', 'tickets', ...Object.keys(queues)]
type BoardFilter = NonNullable<operations['readBoard']['parameters']['query']>['filter']
const boardFilters: readonly BoardFilter[] = ['all', 'mine', 'exception']
export type Destination = {
  page: Page
  ticketId?: string
  workItemId?: operations['readWorkItem']['parameters']['path']['id']
  filter?: string
}

const tasks = {
  '': ['home'],
  報案中心: ['new', 'reports'],
  日常工作: ['board', 'todo', 'tickets', 'handoffs', 'reviews'],
  開發與驗證: ['tasks', 'runs', 'cases', 'documents'],
  工作區管理: ['workflow', 'context', 'knowledge', 'metrics'],
  設定: ['settings', 'sources', 'system', 'profile'],
} satisfies Record<string, Page[]>

export function taskMenu(allowed: Set<Page>) {
  return Object.fromEntries(Object.entries(tasks).map(([group, keys]) =>
    [group, keys.filter(key => allowed.has(key)).map(key => pages[key])]))
}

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
    add('board', 'tickets', 'knowledge', 'documents', 'metrics')
  if (roles.includes('developer')) add('todo', 'handoffs', 'tasks', 'cases')
  if (roles.includes('reviewer')) add('reviews')
  if (roles.includes('workspace_admin')) add('settings', 'sources', 'runs', 'workflow')
  if (orgAdmin || roles.some(r => ['workspace_admin', 'developer', 'reviewer'].includes(r))) add('context')
  if (platformAdmin || orgAdmin) add('system')
  return allowed
}

export function pageFor(label: string) {
  return (Object.keys(pages) as Page[]).find(key => pages[key] === label)
}

export const partitions = {
  agents: '資源總覽', workspace: '概況與範本', members: '成員與角色', integration: '連線與授權',
  providers: 'AI 服務與 Agent', policy: 'AI 政策與預算', retention: '保存與清理', identity: '權杖與通知', vault: '秘密與主金鑰',
}
export type Partition = keyof typeof partitions
export function sectionsFor(page: 'settings' | 'system', orgAdmin: boolean): Partition[] {
  if (page === 'settings') return ['agents', 'workspace', 'members', 'integration', 'providers', 'policy', 'identity', 'retention']
  return orgAdmin ? ['workspace', 'members', 'integration', 'vault', 'retention'] : ['workspace', 'vault']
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
  if ((key === 'workflow' || key === 'context') && params.size) return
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
    sections.push({ title: '日常工作', actions: [
      ['工作看板', 'board'],
      ['我的待辦', 'todo'], ['待接手', 'handoffs'], ['待核准', 'reviews'],
      ['AI 失敗或停滯', 'tasks', 'attention'], ['重大及逾期案件', 'tickets', 'urgent'],
    ] })
  }
  if (allowed.has('reports')) sections.push({ title: '報案中心', actions: [
    ['待補件', 'reports', 'waiting_input'], ['待驗收', 'reports', 'waiting_confirmation'], ['最近報案', 'reports'],
  ] })
  if (allowed.has('settings') || allowed.has('metrics') || allowed.has('system')) sections.push({ title: '工作區管理', actions: [
    ['工作流程', 'workflow'], ['工作區概況', 'settings', 'workspace'], ['處理效率', 'metrics'], ['AI 用量與成本', 'metrics', 'usage'], ['來源健康', 'runs'],
    ['系統管理', 'system'],
  ] })
  for (const section of sections) section.actions = section.actions.filter(([, page]) => allowed.has(page))
  return sections
}

export function defaultKey(user: string, space: string) {
  return 'airedale.home.' + user + '.' + space
}
