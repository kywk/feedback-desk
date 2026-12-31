import { list, numbers } from '../locale.ts'
import { copy } from '../locales/sdlc-work.ts'
import { h, onBeforeUnmount, ref, shallowRef } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button, field, select, time } from './controls.ts'
import { readTicket } from './desk-data.ts'
import { facts } from './layout.ts'
import { post, sameTicket, workflow } from './work-data.ts'
import type { PageContext } from './views.ts'

type Ticket = Schema['TicketDetail']
type Preview = Schema['WorkflowTransferPreview']
type Run = (op: () => Promise<void>) => Promise<void>

const number = numbers()
export function canTransfer(ctx: PageContext, t: Ticket) {
  return ctx.principal.kind === 'human' && ctx.workspace.roles.includes('workspace_admin') &&
    ctx.workspace.roles.includes('developer') && !!t.workflowVersionId &&
    ['open', 'reopened'].includes(t.sourceState) && t.control !== 'blocked'
}
export function applicable(p: Preview) {
  return Date.parse(p.expiresAt) > Date.now() && p.impacts.every(i => !!i.targetNodeId && !i.reconciliationRequired)
}
export function transfer(ctx: PageContext, ticket: Ticket, match: string, signal: AbortSignal, run: Run, done: () => void) {
  const versions = shallowRef<Schema['WorkflowEditor']['versions']>()
  const target = ref(''), mappings = ref<Record<string, string>>({})
  const preview = shallowRef<Preview>(), reason = ref(''), agreed = ref(false), expired = ref(false)
  let timer: ReturnType<typeof setTimeout> | undefined
  function invalidate() {
    clearTimeout(timer)
    preview.value = undefined
    reason.value = ''
    agreed.value = expired.value = false
  }
  function close() {
    invalidate()
    versions.value = undefined
    mappings.value = {}
    target.value = ''
  }
  signal.addEventListener('abort', close, { once: true })
  onBeforeUnmount(() => { close(); signal.removeEventListener('abort', close) })
  async function verify() {
    const latest = await readTicket(ctx, ticket.ticketId, signal)
    if (!canTransfer(ctx, latest.ticket)) throw new ApiError(403)
    if (latest.etag !== match || !sameTicket(workflow(ticket), workflow(latest.ticket))) throw new ApiError(412)
  }
  async function open() {
    await verify()
    const { data } = await ctx.request<Schema['WorkflowEditor']>('/workflow/draft', { signal })
    signal.throwIfAborted()
    if (data.draft.workspaceId !== ctx.workspace.workspaceId) throw new ApiError(403)
    versions.value = data.versions.filter(v => v.workflowVersionId !== ticket.workflowVersionId)
    target.value = versions.value.find(v => v.workflowVersionId === data.draft.activeVersionId)?.workflowVersionId
      ?? versions.value[0]?.workflowVersionId ?? ''
  }
  function expire() {
    if (!preview.value) return
    const remaining = Date.parse(preview.value.expiresAt) - Date.now()
    if (remaining > 0) timer = setTimeout(expire, Math.min(remaining, 2147483647))
    else { invalidate(); expired.value = true }
  }
  const root = '/tickets/' + ticket.ticketId + '/workflow-'
  async function inspect() {
    invalidate()
    await verify()
    const body: Schema['PreviewWorkflowTransfer'] = { ticket: workflow(ticket), targetVersionId: id(target.value) }
    const rows = Object.entries(mappings.value).filter(([, to]) => to.trim()).map(([from, to]) => ({ from, to: to.trim() }))
    if (rows.length) body.mappings = rows
    const p = await post<Preview>(ctx.request, root + 'preview', match, body, 200, signal)
    if (!sameTicket(p.ticket, body.ticket) || p.targetVersionId !== body.targetVersionId ||
        p.receipt.state !== 'recorded') throw new ApiError(412)
    preview.value = p
    expire()
  }
  async function apply() {
    const p = preview.value
    if (!p || !agreed.value || !reason.value.trim() || !applicable(p)) return
    await verify()
    if (preview.value !== p || !applicable(p) || p.targetVersionId !== target.value) throw new ApiError(412)
    const { previewId, previewRevision, targetVersionId } = p
    const body: Schema['TransferTicketWorkflow'] = { ticket: workflow(ticket), targetVersionId,
      previewId, previewRevision, reason: reason.value.trim() }
    invalidate()
    const result = await post<Schema['WorkflowTransferResult']>(ctx.request, root + 'transfer', match, body, 200, signal)
    if (result.previewId !== previewId || result.ticket.ticketId !== ticket.ticketId ||
      result.ticket.workflowVersionId !== targetVersionId || result.receipt.state !== 'recorded') throw new ApiError(412)
    close()
    done()
  }
  function render() {
    const p = preview.value
    const nodes = new Set(ticket.workItems?.map(c => c.current.visit.nodeId))
    for (const row of p?.impacts ?? []) nodes.add(row.current.visit.nodeId)
    return [
      h('h3', copy.transfer),
      h('p', copy.migrationHint(ticket.workflowVersionId ?? copy.none)),
      !versions.value?.length ? h('p', copy.noVersions) : [
        select(copy.targetVersion, target.value, versions.value.map(v => ({ value: v.workflowVersionId,
          label: copy.version(v.version) + ' · ' + v.workflowVersionId })), v => { invalidate(); target.value = v; mappings.value = {} }),
        ...[...nodes].map(from => field(copy.targetId(from), mappings.value[from] ?? '', to => {
          invalidate()
          mappings.value[from] = to
        })),
        button(copy.preview, () => run(inspect)),
      ],
      expired.value && h('p', { role: 'alert' }, copy.expired),
      p && [
        h('p', copy.expires(time(p.expiresAt))),
        ...p.impacts.map(i => h('section', { class: 'ds-group' }, [
          h('h3', i.current.workItemId), facts([
            [copy.originalVisit, i.current.visit.nodeId + ' · ' + copy.sequence(i.current.visit.sequence) + ' · ' + i.current.visit.visitId],
            [copy.targetStage, i.targetNodeId || copy.unmapped], [copy.tasks, list(i.pendingTaskIds) || copy.none],
            [copy.invalidResults, list(i.invalidatedResults.map(r => r.resultId + ' v' + number(r.revision))) || copy.none],
            [copy.invalidApprovals, list(i.invalidatedApprovalIds) || copy.none], [copy.stopCheck, i.reconciliationRequired ? copy.reconciling : copy.nothing],
          ]),
        ])),
        !applicable(p) ? h('p', { role: 'alert' }, copy.mappingHint) : [
          field(copy.migrationReason, reason.value, v => { reason.value = v; agreed.value = false }, true),
          h('label', { class: 'ds-check' }, [h('input', { type: 'checkbox', checked: agreed.value,
            onChange: (e: Event) => { agreed.value = (e.target as HTMLInputElement).checked } }), copy.agreed]),
          button(copy.confirmMigration, () => run(apply), true, !reason.value.trim() || !agreed.value),
        ],
      ],
    ]
  }
  return { versions, open, close, render }
}
