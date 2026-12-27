import { uuid, type Schema } from './api.ts'

export const pages = {
  home: '首頁', new: '我要報案', reports: '我的報案',
  todo: '我的待辦', tickets: '全部工單', handoffs: '待人工介入', cases: '問題案例',
  tasks: 'AI 任務', reviews: '待審查', runs: '執行紀錄',
  knowledge: '問題知識', documents: '文件與規格', metrics: '工作區營運與 AI 成效',
  settings: '工作區設定', sources: '整合與來源', system: '系統管理', profile: '個人設定',
} as const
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

export function permitted(roles: Schema['Workspace']['roles'], platformAdmin: boolean) {
  const allowed = new Set<Page>(['home', 'profile'])
  const add = (...keys: Page[]) => keys.forEach(key => allowed.add(key))
  if (roles.includes('reporter') || roles.includes('developer')) add('new', 'reports')
  if (roles.includes('developer') || roles.includes('reviewer') || roles.includes('viewer'))
    add('tickets', 'cases', 'knowledge', 'documents')
  if (roles.includes('developer')) add('todo', 'handoffs', 'tasks')
  if (roles.includes('reviewer')) add('reviews')
  if (roles.includes('workspace_admin')) add('settings', 'sources', 'metrics', 'tasks', 'runs')
  if (platformAdmin) add('system')
  return allowed
}

export function pageFor(label: string) {
  return (Object.keys(pages) as Page[]).find(key => pages[key] === label)
}

export function resolve(hash: string, space: string, allowed: Set<Page>): Destination | undefined {
  const [path, query] = hash.split('?')
  const [root, workspaceId, key, ticketId, ...rest] = path.split('/')
  if (root !== '#' || workspaceId !== space || !allowed.has(key as Page) || rest.length) return
  if (ticketId !== undefined && (!uuid.test(ticketId) || !deskPages.includes(key))) return
  const filter = new URLSearchParams(query).get('filter') ?? undefined
  if (filter && !homeSections(allowed).some(s => s.actions.some(([, target, f]) => target === key && f === filter))) return
  return { page: key as Page, ticketId, filter }
}

export function homeSections(allowed: Set<Page>) {
  const sections: { title: string; actions: [string, Page, string?][] }[] = []
  if (allowed.has('todo') || allowed.has('reviews') || allowed.has('tickets')) {
    sections.push({ title: '處理工作台', actions: [
      ['我的待辦', 'todo'], ['待接手', 'handoffs'], ['待核准', 'reviews'],
      ['AI 失敗或停滯', 'tasks', 'attention'], ['重大及逾期案件', 'tickets', 'urgent'],
    ] })
  }
  if (allowed.has('reports')) sections.push({ title: '報案中心', actions: [
    ['待補件', 'reports', 'waiting_input'], ['待驗收', 'reports', 'waiting_confirmation'], ['最近報案', 'reports'],
  ] })
  if (allowed.has('settings')) sections.push({ title: '工作區管理', actions: [
    ['工作區概況', 'settings'], ['處理效率', 'metrics'], ['AI 用量與成本', 'metrics', 'usage'], ['來源健康', 'sources'],
  ] })
  return sections
}
