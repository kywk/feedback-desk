import type { components } from '@airedale/airedale-client/unified'

type Schema = components['schemas']
type Task = Schema['VisibleTask']
type Recovery = Schema['Recovery']
export type Report = Schema['DirectReport']
export type Case = Schema['TicketDetail'] & {
  receipt: Schema['PublicTicketReceipt']
  files: string[]
  own: boolean
  decision?: 'approved' | 'returned'
  priorityOverride?: Schema['Classification']['priority']
  executionVersion?: string
  evaluated?: string
  recovery?: Recovery
  blockedVersion?: boolean
  log: string[]
}
export type Space = {
  cases: Case[]
  ai: boolean
  access: boolean
  knowledge: boolean
  confirmed: boolean
  home: Record<string, string>
}
const id = () => crypto.randomUUID()
const now = () => new Date().toISOString()
const queued = (): Task => ({ taskId: id(), state: 'queued', dispatchedAt: now() })

export function submit(space: Space, key: string, original: Report, files: string[], guest = false) {
  if (!space.access) throw new Error('無權報案')
  const old = space.cases.find((t) => t.receipt.operationId === key)
  if (old) {
    if (
      JSON.stringify([old.original, old.files]) !== JSON.stringify([original, files]) ||
      guest !== 'ticketToken' in old.receipt
    )
      throw new Error('重送內容不符')
    return old
  }
  // 合成 UUIDv7，時間欄位與隨機尾碼僅用於預覽。
  const time = Date.now().toString(16).padStart(12, '0')
  const ticketId = time.slice(0, 8) + '-' + time.slice(8) + '-7' + id().slice(15)
  const base = {
    ticketId,
    displayKey: 'AD-' + (101 + space.cases.length),
    sourceRevision: '1',
    inputRevision: 'i1',
    controlVersion: 1,
    round: 1,
  }
  const receipt: Schema['TicketReceipt'] = {
    ...base,
    resourceId: ticketId,
    operationId: key,
    receiptId: id(),
    state: 'accepted',
  }
  const t: Case = {
    ...base,
    summary: original.summary,
    original: { ...original },
    files: [...files],
    own: !guest,
    receipt: guest
      ? { ...receipt, ticketToken: 'demo-' + id(), expiresAt: new Date(Date.now() + 86400000).toISOString() }
      : receipt,
    sourceKind: 'builtin',
    sourceState: 'open',
    unread: true,
    updatedAt: now(),
    attachmentCount: files.length,
    progress: 'received',
    control: space.ai ? 'active' : 'paused',
    allowedActions: ['help', 'supplement'],
    waitingFor: space.ai ? 'worker' : 'team',
    nextStep: space.ai ? '等待領件' : '人工接單',
    tasks: space.ai ? [queued()] : [],
    timeline: [],
    log: ['已受理'],
  }
  space.cases.unshift(t)
  return t
}

export function lookup(s: Space, number: string, token: string) {
  return (
    s.access &&
    s.cases.find(
      (t) =>
        t.displayKey === number &&
        'ticketToken' in t.receipt &&
        t.receipt.ticketToken === token &&
        Date.parse(t.receipt.expiresAt) > Date.now(),
    )
  )
}

export function record(t: Case, text: string, origin: 'human' | 'ai_generated' = 'human') {
  t.updatedAt = now()
  t.timeline.push({ at: t.updatedAt, progress: t.progress, origin, text })
}

export function current(t: Case) {
  return [t.inputRevision, t.sourceRevision, t.controlVersion, t.round].join('/')
}
export function ready(s: Space, t: Case) {
  return (
    t.sourceState === 'open' && s.access && s.ai && !t.blockedVersion && !t.recovery && t.control === 'active'
  )
}
export function claim(s: Space, t: Case) {
  if (!ready(s, t) || t.tasks[0]?.state !== 'queued') return false
  t.tasks[0] = { taskId: t.tasks[0].taskId, state: 'running', executionConfirmed: true, startedAt: now() }
  t.executionVersion = current(t)
  t.progress = 'analysis'
  t.nextStep = '等待分析結果'
  t.updatedAt = now()
  t.log.push('Worker 已領件')
  return true
}
export function publish(s: Space, t: Case, version: string, question = false) {
  if (
    !ready(s, t) ||
    version !== current(t) ||
    version !== t.executionVersion ||
    t.tasks[0]?.state !== 'running'
  )
    return false
  t.tasks[0] = { taskId: t.tasks[0].taskId, state: 'completed', receiptId: id() }
  t.classification = {
    kind: 'insufficient',
    priority: 'P1',
    severity: 'S2',
    confidence: 0.7,
    impact: '部分帳號無法完成操作',
    gaps: ['缺少重現時間與授權紀錄'],
    possibleMisunderstanding: true,
    needsAnalysis: true,
    rationale: '兩次重現結果一致，尚未排除權限差異。',
    origin: 'ai_generated',
  }
  t.priorityOverride = undefined
  t.evaluated = version
  t.publishedSummary = { origin: 'ai_generated', text: t.summary + '，需確認發生時間與使用環境。' }
  t.progress = question ? 'waiting_input' : 'waiting_review'
  t.waitingFor = question ? 'reporter' : 'reviewer'
  t.nextStep = question ? '補充發生時間' : '檢視方案'
  t.updatedAt = now()
  if (question) record(t, '請提供最近一次發生的時間與裝置。', 'ai_generated')
  t.log.push('分析已提交')
  return true
}

export function pause(t: Case, control: 'manual_takeover' | 'awaiting_human' | 'paused') {
  if (t.sourceState !== 'open' || t.blockedVersion) return
  t.controlVersion++
  t.control = control
  t.progress = 'manual'
  t.waitingFor = 'team'
  t.updatedAt = now()
  t.nextStep = control === 'manual_takeover' ? '由工程師回覆' : '等待人工接手'
  t.log.push('已封鎖寫入及新派工')
  for (const [i, task] of t.tasks.entries()) {
    if (task.state === 'running' || task.state === 'queued') {
      t.tasks[i] = { taskId: task.taskId, state: 'stopping', blocked: true }
      t.log.push('已請求停止')
    }
  }
}
export function stopReceipt(t: Case) {
  if (t.recovery || t.blockedVersion || !t.tasks.some((a) => a.state === 'stopping')) return
  t.tasks = t.tasks.map((task) =>
    task.state === 'stopping'
      ? { taskId: task.taskId, state: 'stopped', blocked: true, stopReceiptId: id(), releaseReceiptId: id() }
      : task,
  )
  t.log.push('已取得停止及釋放收據')
}
export function canResume(s: Space, t: Case) {
  return (
    t.sourceState === 'open' &&
    s.access &&
    s.ai &&
    !t.blockedVersion &&
    !t.recovery &&
    t.control === 'manual_takeover' &&
    t.tasks.every((a) => ['stopped', 'completed', 'failed'].includes(a.state))
  )
}
export function dispatch(t: Case) {
  t.controlVersion++
  t.control = 'active'
  t.tasks.unshift(queued())
  t.progress = 'received'
  t.waitingFor = 'worker'
  t.nextStep = '等待領件'
  t.decision = undefined
  t.log.push('依最新輸入派工')
}
export function resume(s: Space, t: Case) {
  if (!canResume(s, t)) return false
  dispatch(t)
  return true
}
export function supplement(s: Space, t: Case, text: string) {
  if (t.sourceState !== 'open' || !s.access || !text.trim() || t.blockedVersion) return
  t.inputRevision = 'i' + (Number(t.inputRevision.slice(1)) + 1)
  record(t, text)
  if (ready(s, t)) {
    if (t.tasks.some((a) => a.state === 'running' || a.state === 'queued')) pause(t, 'paused')
    else dispatch(t)
  }
}

export function restart(t: Case, phase: 'claimed' | 'sent_unknown' | 'stopping' | 'committed_unacked') {
  if (t.recovery || t.blockedVersion || t.sourceState !== 'open') return
  const a = t.tasks[0]
  if (phase === 'committed_unacked') {
    if (a?.state !== 'completed') return
    t.recovery = { phase, retryAllowed: false, replayReceiptId: a.receiptId }
  } else {
    if (a?.state !== (phase === 'stopping' ? 'stopping' : 'running')) return
    t.progress = 'manual'
    t.waitingFor = 'team'
    t.nextStep = '核對停止及釋放收據'
    t.recovery = { phase, retryAllowed: false }
    t.tasks[0] = { state: 'reconciling', blocked: true, taskId: a.taskId }
  }
  t.log.push('重啟待對帳 · ' + phase)
}
export function reconcile(t: Case) {
  if (!t.recovery || t.blockedVersion) return
  const r = t.recovery
  if (r.phase === 'committed_unacked') {
    t.log.push('已補 ACK，沿用收據 ' + r.replayReceiptId)
  } else {
    if (t.control === 'active') pause(t, 'paused')
    t.nextStep = t.control === 'manual_takeover' ? '由工程師回覆' : '等待人工接手'
    t.tasks[0] = { state: 'stopping', blocked: true, taskId: t.tasks[0].taskId }
    t.recovery = undefined
    stopReceipt(t)
  }
  t.recovery = undefined
}
export function seed(name: string): Space {
  const s: Space = { cases: [], ai: true, access: true, knowledge: true, confirmed: false, home: {} }
  if (name !== '星港') return s
  const titles = [
    '搜尋結果未更新',
    '匯入欄位順序錯誤',
    '通知重複寄送',
    '清單篩選失效',
    '報表無法匯出',
    '成員無法開啟共用資料夾',
    '訂單明細未顯示',
  ]
  for (const [i, summary] of titles.entries()) {
    const t = submit(
      s,
      id(),
      { summary, description: '重新登入後仍遇到「' + summary + '」，已在兩台裝置重現。' },
      i === 6 ? ['明細畫面.png'] : [],
    )
    t.own = [0, 1, 4, 6].includes(i)
    if (i === 2) t.sourceKind = 'jira'
    if (i === 3) t.sourceKind = 'gitlab'
    if (t.sourceKind !== 'builtin')
      t.source = { connectionId: id(), externalId: 'EXT-' + i, sourceRevision: t.sourceRevision }
    claim(s, t)
    if (i === 3) {
      t.tasks.push({ taskId: id(), state: 'failed', receiptId: id() })
      continue
    }
    if (i === 2) {
      pause(t, 'awaiting_human')
      continue
    }
    publish(s, t, current(t), i === 6)
    if (i < 2) {
      t.progress = 'completed'
      t.sourceState = 'closed'
      t.closureReason = i ? 'expired' : 'confirmed'
      t.waitingFor = 'none'
      t.nextStep = '已結案'
    }
    if (i === 4) {
      t.progress = 'waiting_confirmation'
      t.waitingFor = 'reporter'
      t.nextStep = '請驗收'
    }
  }
  return s
}
