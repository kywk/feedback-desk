import { copy, memoryCategories as categories, memoryScopes as scopes, memoryChanges as changes, memoryReviews as reviews, memoryStates as states, exportKinds as names } from '../locales/sdlc-ctx.ts'
import { h, reactive, ref } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button, field, select, time } from './controls.ts'
import { checked, choice, compare, editor, lines, list, markdown, source, sources, type Session, type Source } from './context-shared.ts'
import { facts } from './layout.ts'
import { validate } from './run-data.ts'
import { post } from './work-data.ts'
import type { AdminContext } from './views.ts'

type Proposal = Schema['MemoryProposal']
type Version = Schema['MemoryVersion']
function version(v: Version) {
  return h('details', [h('summary', [categories[v.category], scopes[v.scope], states[v.state], v.versionId].join(' · ')),
    markdown(v.markdown), facts([[copy.verified, time(v.lastVerifiedAt)], [copy.source, list(v.sources.map(source))],
      [copy.proposal, v.proposalVersionId], [copy.review, v.reviewId], [copy.replaces, list(v.replaces)], [copy.revision, v.revision]])])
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
  return () => h('details', [h('summary', previous ? copy.revise : copy.propose), h('div', { class: 'stack' }, [
    h('div', { class: 'row' }, [choice(copy.change, changes, d.action, x => { d.action = x }),
      choice(copy.category, categories, d.category, x => { d.category = x }),
      (s.ctx as AdminContext).orgAdmin ? choice(copy.appliesTo, scopes, d.scope, x => { d.scope = x }) : scopes[d.scope]]),
    d.action !== 'add' && select(copy.targetVersion, d.target, [{ value: '', label: copy.chooseActive }, ...active.map(x => x.versionId)], x => { d.target = x }),
    !['revoke', 'question'].includes(d.action) && editor(d.text, x => { d.text = x }, s.signal),
    field(copy.sourceRun, d.run, x => { d.run = x.trim() }), sources(d.evidence, copy.evidence),
    field(copy.proposalReason, d.reason, x => { d.reason = x }), field(copy.conflictIds, d.conflicts, x => { d.conflicts = x }, true),
    field(copy.questions, d.questions, x => { d.questions = x }, true),
    button(copy.sendReview, () => s.run(send)),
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
    facts([[copy.revision, revision], [copy.created, time(item.createdAt)], [copy.previousProposal, p.previousProposalVersionId || copy.none],
      [copy.ticket, p.expected.ticket.ticketId], [copy.workItem, p.expected.current.workItemId], [copy.run, p.runId],
      [copy.evidence, list(p.evidence.map(source))], [copy.reason, p.reason], [copy.target, target || copy.none], [copy.conflicts, list(p.conflicts)],
      [copy.openQuestions, list(p.openQuestions)], [copy.impacts, list(item.impacts)]]),
    compare(original?.markdown ?? (target ? copy.hiddenOriginal : ''), content || changes[c.action]),
    ...item.reviews.map(r => h('div', [h('p', [reviews[r.review.decision.action], r.reviewerId, time(r.reviewedAt), r.review.reason,
      r.reviewId, r.resultVersionId].filter(Boolean).join(' · ')),
      'targetVersionId' in r.review.decision && h('p', copy.mergeInto(r.review.decision.targetVersionId)),
      'markdown' in r.review.decision && markdown(r.review.decision.markdown)])),
    (p.scope === 'workspace' || (s.ctx as AdminContext).orgAdmin) && [
      revise?.(), item.state === 'pending' && h('div', { class: 'stack' }, [
        choice(copy.reviewDecision, reviews, d.action, x => { d.action = x }),
        d.action === 'merge' && select(copy.mergeTarget, d.target, [{ value: '', label: copy.chooseMerge }, ...active.map(x => x.versionId)], x => { d.target = x }),
        ['edit_approve', 'merge'].includes(d.action) && [editor(d.text, x => { d.text = x }, s.signal),
          compare(d.action === 'merge' ? active.find(x => x.versionId === d.target)?.markdown ?? '' : content, d.text)],
        field(copy.decisionReason, d.reason, x => { d.reason = x }), button(copy.confirm(reviews[d.action]), () => s.run(send)),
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
    h('div', { class: 'ds-toolbar' }, [field(copy.searchMemory, q.value, x => { q.value = x }), button(copy.search, () => search(q.value.trim()), false, q.value.length > 256)]),
    add?.(), view === 'search' ? active.length ? active.map(version) : h('p', copy.noMatches) :
      [h('h2', copy.proposals), rows.length ? rows.map(row => row()) : h('p', copy.noProposals),
        h('h2', copy.versions), ...versions.map(version)],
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
  return () => [h('p', copy.downloadAccess),
    receipt.value && h('p', { role: 'status' }, copy.exportReceipt(receipt.value)),
    data.targets.length ? data.targets.map(t => button(copy.exportVersion(names[t.kind], t.versionId), () => s.run(() => download(t)))) :
      h('p', copy.noExports)]
}
