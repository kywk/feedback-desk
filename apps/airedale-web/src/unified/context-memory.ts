import { h, reactive, ref } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button, field, select, time } from './controls.ts'
import { checked, choice, compare, editor, lines, list, markdown, source, sources, type Session, type Source } from './context-shared.ts'
import { facts } from './layout.ts'
import { validate } from './run-data.ts'
import { post } from './work-data.ts'
import type { AdminContext } from './views.ts'

const categories = { decision: '專案決策', domain_rule: '領域規則', engineering: '工程經驗' }
const scopes = { workspace: '工作區', organization: '組織共用' }
const changes = { add: '新增', amend: '修改', replace: '取代', revoke: '撤銷', question: '標疑' }
const reviews = { approve: '核准', edit_approve: '修改後核准', merge: '合併', return: '退回', reject: '拒絕' }
const states = { pending: '待審', returned: '已退回', approved: '已核准', rejected: '已拒絕', merged: '已合併',
  active: '有效', reconfirm: '待重新確認', superseded: '已取代', revoked: '已撤銷' }
type Proposal = Schema['MemoryProposal']
type Version = Schema['MemoryVersion']
function version(v: Version) {
  return h('details', [h('summary', [categories[v.category], scopes[v.scope], states[v.state], v.versionId].join(' · ')),
    markdown(v.markdown), facts([['最後驗證', time(v.lastVerifiedAt)], ['來源', list(v.sources.map(source))],
      ['提案', v.proposalVersionId], ['審查', v.reviewId], ['取代', list(v.replaces)], ['修訂', v.revision]])])
}

function proposal(s: Session, match: string, active: Version[], previous?: Proposal) {
  const p = previous?.proposal, change = p?.change
  const d = reactive({ action: change?.action ?? 'add', category: p?.category ?? 'decision', scope: p?.scope ?? 'workspace',
    target: change && 'targetVersionId' in change ? change.targetVersionId : '',
    text: change && 'markdown' in change ? change.markdown : '', run: p?.runId ?? '', reason: p?.reason ?? '',
    evidence: structuredClone(p?.evidence ?? []) as Source[], conflicts: p?.conflicts.join('\n') ?? '', questions: p?.openQuestions.join('\n') ?? '' })
  async function send() {
    const { action, category, scope, target, text, reason } = d
    const runId = id(d.run)
    const evidence = checked(d.evidence)
    if (!reason.trim() || scope === 'organization' && !(s.ctx as AdminContext).orgAdmin ||
      action !== 'add' && !active.some(v => v.versionId === target)) throw new ApiError(400)
    const change: Schema['MemoryDraft'] = action === 'add' ? { action, markdown: text } :
      action === 'question' || action === 'revoke' ? { action, targetVersionId: target } :
        { action, targetVersionId: target, markdown: text }
    if ('markdown' in change && (!text.trim() || text.length > 65536)) throw new ApiError(400)
    const { data: { run } } = await s.ctx.request<Schema['RunDetail']>('/runs/' + runId, { signal: s.signal })
    s.signal.throwIfAborted()
    validate(run)
    if (run.reservation.runId !== runId || p && p.expected.ticket.ticketId !== run.context.ticket.ticketId) throw new ApiError(403)
    const body: Schema['ProposeMemory'] = { change, category, scope, reason, expected: run.context, runId, evidence,
      conflicts: lines(d.conflicts).map(id), openQuestions: lines(d.questions),
      ...(previous && { previousProposalVersionId: previous.proposalVersionId }) }
    await s.write('/memory/proposals', match, body)
  }
  return () => h('details', [h('summary', previous ? '修訂退回提案' : '新增記憶提案'), h('div', { class: 'stack' }, [
    h('div', { class: 'row' }, [choice('變更', changes, d.action, x => { d.action = x }),
      choice('分類', categories, d.category, x => { d.category = x }),
      (s.ctx as AdminContext).orgAdmin ? choice('適用範圍', scopes, d.scope, x => { d.scope = x }) : scopes[d.scope]]),
    d.action !== 'add' && select('目標版本', d.target, [{ value: '', label: '選擇有效目標版本' }, ...active.map(x => x.versionId)], x => { d.target = x }),
    !['revoke', 'question'].includes(d.action) && editor(d.text, x => { d.text = x }, s.signal),
    field('來源執行 ID', d.run, x => { d.run = x.trim() }), sources(d.evidence, '證據'),
    field('提案理由', d.reason, x => { d.reason = x }), field('衝突版本 ID（每行一筆）', d.conflicts, x => { d.conflicts = x }, true),
    field('未決事項（每行一筆）', d.questions, x => { d.questions = x }, true),
    button('送交人工審查', () => s.run(send)),
  ])])
}

function review(s: Session, match: string, item: Proposal, versions: Version[]) {
  const { proposal: p, proposalVersionId, revision } = item, c = p.change
  const active = versions.filter(x => x.state === 'active' && x.scope === p.scope)
  const target = 'targetVersionId' in c ? c.targetVersionId : ''
  const original = versions.find(x => x.versionId === target)
  const content = 'markdown' in c ? c.markdown : ''
  const d = reactive({ action: 'approve' as keyof typeof reviews, target: '', text: content, reason: '' })
  const revise = item.state === 'returned' ? proposal(s, match, active, item) : undefined
  async function send() {
    const { action, reason, text: markdown, target: targetVersionId } = d
    if (!reason.trim() || item.state !== 'pending' || action === 'merge' && !active.some(x => x.versionId === targetVersionId) ||
        ['edit_approve', 'merge'].includes(action) && !markdown.trim()) throw new ApiError(400)
    const decision: Schema['MemoryDecision'] = action === 'merge' ? { action, targetVersionId, markdown } :
      action === 'edit_approve' ? { action, markdown } : { action }
    await s.write('/memory/reviews', match, { proposalVersionId, revision, decision, reason } satisfies Schema['ReviewMemory'])
  }
  return () => h('details', { key: proposalVersionId }, [
    h('summary', [states[item.state], changes[c.action], categories[p.category], scopes[p.scope], proposalVersionId].join(' · ')),
    facts([['修訂', revision], ['建立', time(item.createdAt)], ['前次提案', p.previousProposalVersionId || '無'],
      ['工單', p.expected.ticket.ticketId], ['工作項目', p.expected.current.workItemId], ['執行', p.runId],
      ['證據', list(p.evidence.map(source))], ['理由', p.reason], ['目標', target || '無'], ['衝突', list(p.conflicts)],
      ['未決事項', list(p.openQuestions)], ['後續影響', list(item.impacts)]]),
    compare(original?.markdown ?? (target ? '原版不可見' : ''), content || changes[c.action]),
    ...item.reviews.map(r => h('div', [h('p', [reviews[r.review.decision.action], r.reviewerId, time(r.reviewedAt), r.review.reason,
      r.reviewId, r.resultVersionId].filter(Boolean).join(' · ')),
      'targetVersionId' in r.review.decision && h('p', '合併目標 ' + r.review.decision.targetVersionId),
      'markdown' in r.review.decision && markdown(r.review.decision.markdown)])),
    (p.scope === 'workspace' || (s.ctx as AdminContext).orgAdmin) && [
      revise?.(), item.state === 'pending' && h('div', { class: 'stack' }, [
        choice('審查決定', reviews, d.action, x => { d.action = x }),
        d.action === 'merge' && select('合併目標', d.target, [{ value: '', label: '選擇合併版本' }, ...active.map(x => x.versionId)], x => { d.target = x }),
        ['edit_approve', 'merge'].includes(d.action) && [editor(d.text, x => { d.text = x }, s.signal),
          compare(d.action === 'merge' ? active.find(x => x.versionId === d.target)?.markdown ?? '' : content, d.text)],
        field('裁決理由', d.reason, x => { d.reason = x }), button('確認' + reviews[d.action], () => s.run(send)),
      ]),
    ],
  ])
}

export async function memory(s: Session, view: 'search' | 'review', query: string, search: (q: string) => void) {
  const q = ref(query), params = new URLSearchParams({ view })
  if (query) params.set('q', query)
  const { data, etag } = await s.read<Schema['MemoryCatalog']>('/memory?' + params)
  if (data.view !== view || view === 'review' && !s.ctx.workspace.roles.includes('workspace_admin')) throw new ApiError(403)
  const active = data.matches.filter(v => v.state === 'active')
  const versions = [...new Map([...active, ...data.history].map(v => [v.versionId, v])).values()]
  const rows = view === 'review' ? data.proposals.map(p => review(s, etag, p, versions)) : []
  const add = view === 'search' && (s.ctx.workspace.roles.includes('developer') || (s.ctx as AdminContext).workspaceAdmin)
    ? proposal(s, etag, active) : undefined
  return () => [
    h('div', { class: 'ds-toolbar' }, [field('搜尋記憶', q.value, x => { q.value = x }), button('搜尋', () => search(q.value.trim()), false, q.value.length > 256)]),
    add?.(), view === 'search' ? active.length ? active.map(version) : h('p', '沒有符合的有效記憶。') :
      [h('h2', '提案與審查紀錄'), rows.length ? rows.map(row => row()) : h('p', '沒有可見提案。'),
        h('h2', '正式版本歷程'), ...versions.map(version)],
  ]
}

export async function exportsView(s: Session) {
  const { data, etag } = await s.read<Schema['MarkdownSources']>('/markdown')
  const receipt = ref('')
  async function download(target: Schema['MarkdownTarget']) {
    const result = await post<Schema['MarkdownExport']>(s.ctx.request, '/markdown/export', etag,
      { target, format: 'markdown' } satisfies Schema['ExportMarkdown'], 200, s.signal)
    s.signal.throwIfAborted()
    if (result.target.kind !== target.kind || result.target.versionId !== target.versionId ||
      result.receipt.state !== 'recorded') throw new ApiError(403)
    const link = document.createElement('a')
    link.download = target.kind + '-' + id(target.versionId) + '.md'
    link.href = URL.createObjectURL(new Blob([result.markdown], { type: 'text/markdown;charset=utf-8' }))
    try { link.click(); receipt.value = result.receipt.receiptId }
    finally { setTimeout(() => URL.revokeObjectURL(link.href), 0) }
  }
  const names = { rule: '規範', memory: '記憶', handoff: '交接' }
  return () => [h('p', '限下載目前獲授權的版本。每次匯出都會重新驗權。'),
    receipt.value && h('p', { role: 'status' }, '匯出收據 ' + receipt.value),
    data.targets.length ? data.targets.map(t => button('匯出' + names[t.kind] + ' · ' + t.versionId, () => s.run(() => download(t)))) :
      h('p', '目前沒有可匯出版本。')]
}
