import { Engineering } from './delivery.ts'
import { readDelivery } from './delivery-data.ts'
import { text as engineering } from '../locales/delivery.ts'
import { note } from '../locale.ts'
import { copy, milestones } from '../locales/sdlc-work.ts'
import { defineComponent, h, onBeforeUnmount, reactive, ref, shallowRef, type PropType } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button, field, select, time } from './controls.ts'
import { facts } from './layout.ts'
import { canTransfer, transfer } from './workflow-transfer.ts'
import { readTicket } from './desk-data.ts'
import { alerts, evidence, identifiers, state } from './work-content.ts'
import { checkResult, currentResults, failure, post, readCard, readOperation, sameTicket, workflow, type Snapshot } from './work-data.ts'
import type { PageContext } from './views.ts'


export const Delivery = defineComponent({
  props: {
    ctx: { type: Object as PropType<PageContext>, required: true },
    ticket: { type: Object as PropType<Schema['TicketDetail']>, required: true },
    etag: { type: String, required: true },
    signal: { type: Object as PropType<AbortSignal>, required: true },
  },
  emits: ['denied', 'reload', 'editing'],
  setup(p, { emit }) {
    const { ctx, ticket: t, etag } = p
    const controller = new AbortController()
    const signal = AbortSignal.any([controller.signal, p.signal])
    onBeforeUnmount(() => controller.abort())
    const cards = t.workItems!, delivery = t.delivery!
    const can = (action: 'create_work_item' | 'request_confirmation') => ctx.workspace.roles.includes('developer')
      && t.allowedActions.includes(action) && ['open', 'reopened'].includes(t.sourceState)
      && !['blocked', 'awaiting_human'].includes(t.control)
    const expanded = ref(false)
    const busy = ref(false), creating = ref(false), confirmed = ref(false)
    const create = reactive({ title: '', mode: 'all', dependencies: [] as string[], owner: '', repos: '' })
    const form = reactive({ body: '', target: '', verification: '', summaries: {} as Record<string, string> })
    const receipts = shallowRef<Schema['OperationReceipt'][]>()
    const receipt = shallowRef<Schema['OperationReceipt']>()
    async function recent() {
      const { data } = await ctx.request<Schema['OperationReceiptPage']>('/tickets/' + t.ticketId + '/receipts?limit=20', { signal })
      signal.throwIfAborted()
      if (data.items.some(r => r.ticketId && r.ticketId !== t.ticketId)) throw new ApiError(403)
      receipts.value = data.items
    }
    async function lookup(operationId: string) {
      const data = await readOperation(ctx.request, t.ticketId, operationId, signal)
      if (!signal.aborted) receipt.value = data
    }
    function receiptFields(rows: Schema['OperationReceipt'][]) {
      const labels = { pending: copy.queued, accepted: copy.received, recorded: copy.logged, reconciling: copy.reconciling, failed: copy.failed }
      return [
        h('h3', copy.recent),
        h('p', copy.receiptHint),
        receipt.value && h('strong', { role: 'status' }, receipt.value.operationId + ' · ' + labels[receipt.value.state]),
        ...rows.map(r => button(r.action + ' · ' + time(r.updatedAt) + ' · ' + r.operationId, () => run(() => lookup(r.operationId)))),
        !rows.length && h('p', copy.noReceipts),
      ]
    }
    const checked = shallowRef<Snapshot[]>()
    const error = note()
    const move = transfer(ctx, t, etag, signal, run, () => emit('reload', () => copy.transferred))
    function cancel() {
      move.close()
      receipts.value = receipt.value = undefined
      checked.value = undefined
      confirmed.value = creating.value = false
      error.value = ''
      Object.assign(form, { body: '', target: '', verification: '', summaries: {} })
      Object.assign(create, { title: '', mode: 'all', dependencies: [], owner: '', repos: '' })
      emit('editing', false)
    }
    async function run(op: () => Promise<void>) {
      if (busy.value || signal.aborted) return
      busy.value = true
      error.value = ''
      emit('editing', true)
      try {
        await op()
      } catch (e) {
        if (signal.aborted) return
        if (e instanceof ApiError && [401, 403, 404].includes(e.status)) emit('denied')
        else if (e instanceof ApiError && [400, 422].includes(e.status)) error.value = () => failure(e)
        else emit('reload', () => failure(e))
      } finally { busy.value = false }
    }
    async function verify(action: 'create_work_item' | 'request_confirmation') {
      const latest = await readTicket(ctx, t.ticketId, signal)
      if (!can(action) || !latest.ticket.allowedActions.includes(action) || latest.etag !== etag ||
          !sameTicket(workflow(t), workflow(latest.ticket))) throw new ApiError(412)
    }
    async function add() {
      const body: Schema['CreateWorkItem'] = { ticket: workflow(t), title: create.title.trim(),
        dependencies: { mode: create.mode === 'any' ? 'any' : 'all', itemIds: [...create.dependencies] },
        assigneeId: create.owner.trim() ? id(create.owner.trim()) : undefined, repositoryIds: identifiers(create.repos) }
      await verify('create_work_item')
      const result = await post<Schema['WorkItemResult']>(ctx.request, '/tickets/' + t.ticketId + '/work-items', etag, body, 201, signal)
      checkResult(ctx, result, t.ticketId)
      emit('reload', () => copy.added)
    }
    async function inspect() {
      if ((await readDelivery(ctx, t, signal)).data.planId) {
        expanded.value = true
        return
      }
      const snapshots: Snapshot[] = []
      for (const card of cards) snapshots.push(await readCard(ctx, card.current.workItemId, signal, card))
      await verify('request_confirmation')
      if (!currentResults(snapshots, workflow(t)).length) error.value = () => copy.noResults
      checked.value = snapshots
    }
    async function deliver() {
      if (!checked.value || !confirmed.value) return
      const records = currentResults(checked.value, workflow(t))
      if (!records.length) throw new ApiError(412)
      const publicResults = records.flatMap(({ version }) => {
        const summary = form.summaries[version.resultId + '/' + version.revision]?.trim()
        return summary ? [{ version, summary }] : []
      })
      const body: Schema['Control'] = { action: 'request_confirmation', body: form.body.trim(),
        delivery: { confirmed: true, results: records.map(r => r.version), target: form.target.trim(),
          verification: form.verification.trim(), publicResults: publicResults.length ? publicResults : undefined } }
      for (const { item, etag: previous } of checked.value) {
        const fresh = await readCard(ctx, item.current.workItemId, signal, item)
        if (!previous || fresh.etag !== previous) throw new ApiError(412)
      }
      await verify('request_confirmation')
      if ((await readDelivery(ctx, t, signal)).data.planId) throw new ApiError(412)
      const receipt = await post<Schema['ActionReceipt']>(ctx.request, '/tickets/' + t.ticketId + '/actions', etag, body, 202, signal)
      if (receipt.ticketId !== t.ticketId) throw new ApiError(403)
      if (receipt.state === 'reconciling' || receipt.state === 'stopping') {
        await readOperation(ctx.request, t.ticketId, receipt.operationId, signal)
        signal.throwIfAborted()
        emit('reload', () => copy.checkDelivery)
        return
      }
      emit('reload', () => copy.deliveryReceived)
    }
    function createFields() {
      return [
        field(copy.name, create.title, v => { create.title = v }),
        field(copy.owner, create.owner, v => { create.owner = v }),
        field(copy.repos, create.repos, v => { create.repos = v }),
        select(copy.dependency, create.mode, [{ value: 'all', label: copy.allCompleted }, { value: 'any', label: copy.anyCompleted }], v => { create.mode = v }),
        ...cards.map(c => h('label', { class: 'ds-check' }, [
          h('input', { type: 'checkbox', checked: create.dependencies.includes(c.current.workItemId), onChange(e: Event) {
            create.dependencies = (e.target as HTMLInputElement).checked ? [...create.dependencies, c.current.workItemId]
              : create.dependencies.filter(key => key !== c.current.workItemId)
          } }), copy.depends(c.displayKey, c.title),
        ])),
        button(copy.confirmAdd, () => run(add), true, !create.title.trim()),
      ]
    }
    function deliveryFields(rows: Snapshot[]) {
      const records = currentResults(rows, workflow(t))
      return [
        h('h3', copy.verifyResults),
        ...rows.map(({ item }) => h('section', { class: 'ds-group' }, [
          h('h3', item.displayKey + ' · ' + item.title), ...alerts(item),
          ...['work', 'results', 'runs', 'delivery', 'context'].flatMap(key => evidence(item, key)),
        ])),
        !!records.length && h('div', { class: 'stack', onInput: () => { confirmed.value = false } }, [
          field(copy.destination, form.target, v => { form.target = v }),
          field(copy.verificationResult, form.verification, v => { form.verification = v }, true),
          field(copy.publicAnswer, form.body, v => { form.body = v }, true),
          ...records.map(({ version }) => {
            const key = version.resultId + '/' + version.revision
            return field(copy.publicResult(key), form.summaries[key] || '', v => { form.summaries[key] = v }, true)
          }),
        ]),
        !!records.length && h('label', { class: 'ds-check' }, [
          h('input', { type: 'checkbox', checked: confirmed.value,
            onChange: (e: Event) => { confirmed.value = (e.target as HTMLInputElement).checked } }),
          copy.confirmEvidence,
        ]),
        !!records.length && button(copy.deliver, () => run(deliver), true,
          !confirmed.value || !form.body.trim() || !form.target.trim() || !form.verification.trim()),
      ]
    }
    return () => h('section', { class: 'ds-panel stack work-evidence' }, [
      h('h2', copy.progress),
      !expanded.value && facts([[copy.development, milestones[delivery.development]], [copy.specified, milestones[delivery.delivery]],
        [copy.verification, milestones[delivery.verification]], [copy.acceptance, milestones[delivery.acceptance]],
        [copy.source, t.sourceState === 'closed' ? copy.closed : copy.open]]),
      !expanded.value && cards.map(c => h('div', { class: 'row', key: c.current.workItemId }, [
        button(c.displayKey + ' · ' + c.title, () => ctx.go('board', undefined, c.current.workItemId), false, busy.value),
        state(c), ...alerts(c), c.nextStep,
      ])),
      !cards.length && h('p', copy.noItems),
      busy.value && h('p', { role: 'status' }, copy.checking),
      error.value && h('p', { role: 'alert' }, error.value),
      expanded.value ? h(Engineering, { ctx, ticket: t, etag, signal, onDenied: () => emit('denied'),
        onClose: () => { expanded.value = false; cancel() }, onReload: (msg: () => string) => emit('reload', msg) }) :
      h('fieldset', { class: 'stack', disabled: busy.value }, [
        move.versions.value ? move.render() : receipts.value ? receiptFields(receipts.value) : creating.value ? createFields() : checked.value ? deliveryFields(checked.value) : h('div', { class: 'row' }, [
          ctx.workspace.roles.some(role => role === 'developer' || role === 'reviewer') &&
            button(engineering.title, () => { expanded.value = true; emit('editing', true) }),
          ctx.workspace.roles.includes('developer') && button(copy.receipts, () => run(recent)),
          canTransfer(ctx, t) && button(copy.migrate, () => run(move.open)),
          can('create_work_item') && button(copy.add, () => { creating.value = true; emit('editing', true) }),
          can('request_confirmation') && button(copy.inspect, () => run(inspect)),
        ]),
        (move.versions.value || creating.value || checked.value || error.value || receipts.value) && button(receipts.value ? copy.backProgress : copy.cancel, cancel),
      ]),
    ])
  },
})
