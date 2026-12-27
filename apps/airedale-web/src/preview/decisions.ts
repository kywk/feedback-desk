import { ApiError, type Options, type Schema } from '../unified/api.ts'
import { canResume, current, dispatch, pause, resume, seed, stopReceipt, submit, type Case } from './model.ts'

const id = (): string => crypto.randomUUID()
type Roles = Schema['Workspace']['roles']

// Per-scenario memory only. Never persist assistant text or use a network fallback.
export function decisions() {
  const notes: Schema['ReportingHandoff'][] = []
  const drafts = new Map<string, Schema['ReportingDraft'][]>()
  const space = seed('決策演練')
  const userId = id(), workspaceId = id(), organizationId = id()
  function add(summary: string, description: string, running = false) {
    const t = submit(space, id(), { summary, description }, [])
    if (!running) t.tasks = []
    t.waitingFor = 'team'
    return t
  }
  const guide = add('匯入資料缺少日期', 'AI 無法判定日期格式，請指導分析方向。')
  pause(guide, 'awaiting_human')
  guide.assigneeId = userId
  guide.nextStep = '指導 AI 或接手'
  const help = add('報表下載中斷', '報案人要求真人協助，已要求停止自動處理。', true)
  pause(help, 'awaiting_human')
  const plan = add('群組權限未同步', '重新登入後仍無法讀取共用資料夾。')
  plan.progress = 'waiting_review'
  plan.waitingFor = 'reviewer'
  plan.nextStep = '審查修復方案'
  plan.review = {
    planId: id(), planRevision: '1', inputRevision: plan.inputRevision, policyRevision: '1',
    bases: [{ repositoryId: id(), revision: 'a'.repeat(40) }], risk: 'R3',
    summary: '修正群組同步時的成員比對', evidence: ['重現紀錄 AD-103', '獨立審查確認權限範圍'],
    impact: '影響所有共用資料夾成員，核准只記錄決策。', actions: ['approve', 'request_changes', 'reject'],
  }
  function connect(roles: Roles, signal: AbortSignal) {
    const developer = roles.includes('developer'), reviewer = roles.includes('reviewer')
    const workbench: Schema['Workbench'] = {
      workspaceId, aiConfigured: space.ai, missing: space.ai ? ['repository_write'] : ['ai', 'repository_write'],
      capabilities: developer ? ['assign', 'takeover', 'comment', ...(space.ai ? ['analyze' as const] : [])] : ['comment'],
    }
    function allowed(t: Case) {
      const actions: Case['allowedActions'] = reviewer && t.review ? [...t.review.actions] : []
      if (developer) {
        actions.push('assign', 'takeover')
        if (t.control === 'manual_takeover') actions.push('reply')
        if (space.ai && t === guide && t.control === 'awaiting_human') actions.push('guide')
        if (canResume(space, t)) actions.push('return_ai')
      }
      return actions
    }
    function handle(path: string, options: Options) {
      signal.throwIfAborted()
      options.signal?.throwIfAborted()
      const [route, query] = path.split('?')
      const params = new URLSearchParams(query)
      const read = !options.method || options.method === 'GET'
      if (read && route === '/workbench') return workbench
      if (read && route === '/tickets' && developer) {
        return { items: space.cases.filter(t => (!params.has('assigneeId') || t.assigneeId === userId) &&
          (!params.has('awaitingHuman') || t.control === 'awaiting_human') &&
          (!params.has('sourceKind') || t.sourceKind === params.get('sourceKind')) &&
          (t.displayKey + t.summary).includes(params.get('keyword') ?? '') &&
          (!params.has('unread') || t.unread) && (!params.has('progress') || t.progress === params.get('progress'))) }
      }
      if (read && route === '/decisions') {
        const kind = params.get('kind')
        if (kind === 'review' ? !reviewer : !developer) throw new ApiError(403)
        const rows = space.cases.filter(t => kind === 'todo' ? t.assigneeId === userId
          : kind === 'review' ? !!t.review : t.control === 'awaiting_human')
        const start = Number(params.get('cursor')), end = start + Number(params.get('limit') || 50)
        return { items: rows.slice(start, end).map(t => ({
          ticketId: t.ticketId, background: t.summary, suggestion: t.review?.summary ?? t.nextStep,
          reason: t.original.description, risk: t.review?.risk ?? 'R1',
          impact: t.review?.impact ?? (t === guide ? '指導將依新輸入重新分析' : '指派不解除暫停'),
          kind: t.review ? 'review' : t.control === 'awaiting_human' ? 'handover' : 'todo',
        })), nextCursor: end < rows.length ? String(end) : undefined }
      }
      const [, root, ticketId, resource] = route.split('/')
      const t = space.cases.find(item => item.ticketId === ticketId)
      if (root !== 'tickets' || !t) throw new ApiError(404)
      const { sourceRevision, inputRevision, round } = t
      const actions = allowed(t)
      if (read) {
        if (!resource) return { ...t, allowedActions: actions, review: reviewer ? t.review : undefined }
        if (resource === 'drafts') return { items: developer ? drafts.get(ticketId) ?? [] : [] }
        if (resource === 'handoffs') return { items: developer && t === guide ? notes : [] }
        if (['messages', 'attachments'].includes(resource)) return { items: [] }
        if (resource === 'resolution' && developer) return {
          ticketId, inputRevision, cases: [], deliveries: [], checks: [],
        } satisfies Schema['ResolutionResolution']
        if (resource === 'analysis') return {
          ticketId, sourceRevision, inputRevision, mode: 'collaborative', capabilities: workbench.capabilities,
          gaps: [], deliveredRounds: 0, history: [],
        } satisfies Schema['AnalysisAnalysis']
        throw new ApiError(404)
      }
      if (options.match !== tag(t)) throw new ApiError(412)
      const receipt = { operationId: id(), resourceId: ticketId, state: 'recorded' }
      if (resource === 'read-position') {
        t.unread = false
        return receipt
      }
      if (resource === 'drafts' && actions.includes('reply') && options.method === 'POST' && route.endsWith('/drafts')) {
        const { body } = options.body as Schema['ReportingDraftInput']
        const draftId = id()
        drafts.set(ticketId, [...drafts.get(ticketId) ?? [], {
          draftId, body, state: 'draft', origin: 'human', authorRef: userId, authorName: '工程師',
          occurredAt: new Date().toISOString(), attachmentIds: [], revision: '1',
        }])
        return { ...receipt, resourceId: draftId }
      }
      if (resource === 'assist' && developer && t.control === 'manual_takeover') {
        const { kind } = options.body as { kind: string }
        return { kind, method: 'local_rules', inputRevision, body: kind === 'draft'
          ? '已收到您的回報，請補充最近一次發生時間。' : '請比對最近一次成功與失敗的操作紀錄。' }
      }
      const cmd = options.body as Schema['Control']
      if (resource !== 'actions' || !actions.includes(cmd.action)) throw new ApiError(403)
      switch (cmd.action) {
        case 'assign':
          t.assigneeId = cmd.assigneeId
          break
        case 'takeover':
          pause(t, 'manual_takeover')
          t.review = undefined
          break
        case 'guide':
          if (!cmd.body.trim()) throw new ApiError(422)
          notes.push({ handoffId: id(), authorRef: userId, authorName: '工程師',
            occurredAt: new Date().toISOString(), body: cmd.body })
          t.inputRevision = 'i' + (Number(inputRevision.slice(1)) + 1)
          dispatch(t)
          break
        case 'return_ai':
          if (!resume(space, t)) throw new ApiError(409)
          break
        case 'approve':
        case 'request_changes':
        case 'reject': {
          const r = t.review
          if (!r || !cmd.reason.trim() || cmd.planId !== r.planId || cmd.planRevision !== r.planRevision ||
              cmd.policyRevision !== r.policyRevision || cmd.inputRevision !== inputRevision ||
              JSON.stringify(cmd.bases) !== JSON.stringify(r.bases)) throw new ApiError(409)
          receipt.resourceId = r.planId
          t.review = undefined
          t.progress = 'manual'
          t.waitingFor = 'team'
          t.nextStep = { approve: '已核准方案', reject: '已拒絕方案', request_changes: '等待修改方案' }[cmd.action]
          break
        }
        default: throw new ApiError(403)
      }
      if (['takeover', 'guide', 'return_ai'].includes(cmd.action)) t.sourceRevision = String(Number(sourceRevision) + 1)
      t.unread = false
      t.updatedAt = new Date().toISOString()
      return { ...receipt, ticketId, sourceRevision: t.sourceRevision, inputRevision: t.inputRevision,
        controlVersion: t.controlVersion, round, control: t.control, receiptId: id(), state: t.tasks.some(task => task.state === 'stopping') && cmd.action === 'takeover' ? 'stopping' : 'accepted' }
    }
    function tag(t: Case) {
      return '"' + [current(t), t.assigneeId, t.unread, t.review?.planRevision, t.tasks[0]?.state, drafts.get(t.ticketId)?.length].join('-') + '"'
    }
    return async function request<T>(path: string, options: Options = {}) {
      const data = handle(path, options)
      const t = space.cases.find(item => path === '/tickets/' + item.ticketId)
      return { data: structuredClone(data) as T, etag: t ? tag(t) : '"preview"' }
    }
  }
  return { userId, workspaceId, organizationId, connect, space,
    clearPrivate() { drafts.clear(); notes.length = 0 },
    expire() { if (plan.review) plan.review.planRevision = String(Number(plan.review.planRevision) + 1) },
    stop() { stopReceipt(help) },
  }
}
