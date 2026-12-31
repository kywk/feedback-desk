import { defineComponent, h, onBeforeUnmount, reactive, ref, shallowRef, type PropType } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button, field, select, time } from './controls.ts'
import { facts } from './layout.ts'
import { canTransfer, transfer } from './workflow-transfer.ts'
import { readTicket } from './desk-data.ts'
import { alerts, evidence, identifiers, state } from './work-content.ts'
import { checkResult, currentResults, failure, post, readCard, readOperation, sameTicket, workflow, type Snapshot } from './work-data.ts'
import type { PageContext } from './views.ts'

const milestones = {
  completed: '已完成', pending: '待完成', not_required: '不需要', delivered: '已交付', failed: '未通過',
  passed: '已通過', requested: '待驗收', accepted: '驗收通過', returned: '已退回', not_requested: '尚未送驗',
}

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
      const labels = { pending: '等待處理', accepted: '已受理', recorded: '已記錄', reconciling: '待對帳', failed: '失敗' }
      return [
        h('h3', '近期操作收據'),
        h('p', '請依操作編號核對本人操作。狀態未確認前勿重送。'),
        receipt.value && h('strong', { role: 'status' }, receipt.value.operationId + ' · ' + labels[receipt.value.state]),
        ...rows.map(r => button(r.action + ' · ' + time(r.updatedAt) + ' · ' + r.operationId, () => run(() => lookup(r.operationId)))),
        !rows.length && h('p', '目前沒有可見的操作收據。'),
      ]
    }
    const checked = shallowRef<Snapshot[]>()
    const error = ref('')
    const move = transfer(ctx, t, etag, signal, run, () => emit('reload', '整單流程已移轉。'))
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
        else if (e instanceof ApiError && [400, 422].includes(e.status)) error.value = failure(e)
        else emit('reload', failure(e))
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
      emit('reload', '已新增工作項目。')
    }
    async function inspect() {
      const snapshots: Snapshot[] = []
      for (const card of cards) snapshots.push(await readCard(ctx, card.current.workItemId, signal, card))
      await verify('request_confirmation')
      if (!currentResults(snapshots, workflow(t)).length) error.value = '缺少本輪有效成果，無法送驗。'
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
      const receipt = await post<Schema['ActionReceipt']>(ctx.request, '/tickets/' + t.ticketId + '/actions', etag, body, 202, signal)
      if (receipt.ticketId !== t.ticketId) throw new ApiError(403)
      if (receipt.state === 'reconciling' || receipt.state === 'stopping') {
        await readOperation(ctx.request, t.ticketId, receipt.operationId, signal)
        signal.throwIfAborted()
        emit('reload', '交付待查核，請核對操作收據，勿重送。')
        return
      }
      emit('reload', '交付已受理，請核對驗收與來源狀態。')
    }
    function createFields() {
      return [
        field('工作項目名稱', create.title, v => { create.title = v }),
        field('負責人 ID（選填）', create.owner, v => { create.owner = v }),
        field('程式庫 ID（逗號分隔，選填）', create.repos, v => { create.repos = v }),
        select('相依條件', create.mode, [{ value: 'all', label: '全部完成' }, { value: 'any', label: '任一完成' }], v => { create.mode = v }),
        ...cards.map(c => h('label', { class: 'ds-check' }, [
          h('input', { type: 'checkbox', checked: create.dependencies.includes(c.current.workItemId), onChange(e: Event) {
            create.dependencies = (e.target as HTMLInputElement).checked ? [...create.dependencies, c.current.workItemId]
              : create.dependencies.filter(key => key !== c.current.workItemId)
          } }), '相依於 ' + c.displayKey + ' · ' + c.title,
        ])),
        button('確認新增', () => run(add), true, !create.title.trim()),
      ]
    }
    function deliveryFields(rows: Snapshot[]) {
      const records = currentResults(rows, workflow(t))
      return [
        h('h3', '核對本輪成果與完整證據'),
        ...rows.map(({ item }) => h('section', { class: 'ds-group' }, [
          h('h3', item.displayKey + ' · ' + item.title), ...alerts(item),
          ...['work', 'results', 'runs', 'delivery', 'context'].flatMap(key => evidence(item, key)),
        ])),
        !!records.length && h('div', { class: 'stack', onInput: () => { confirmed.value = false } }, [
          field('交付目標', form.target, v => { form.target = v }),
          field('驗證結果', form.verification, v => { form.verification = v }, true),
          field('正式公開解答', form.body, v => { form.body = v }, true),
          ...records.map(({ version }) => {
            const key = version.resultId + '/' + version.revision
            return field('另行核准的公開成果 ' + key + '（留空不公開）', form.summaries[key] || '', v => { form.summaries[key] = v }, true)
          }),
        ]),
        !!records.length && h('label', { class: 'ds-check' }, [
          h('input', { type: 'checkbox', checked: confirmed.value,
            onChange: (e: Event) => { confirmed.value = (e.target as HTMLInputElement).checked } }),
          '已檢視全部必要成果與證據，確認交付、驗證及公開內容。',
        ]),
        !!records.length && button('正式交付並請求驗收', () => run(deliver), true,
          !confirmed.value || !form.body.trim() || !form.target.trim() || !form.verification.trim()),
      ]
    }
    return () => h('section', { class: 'ds-panel stack work-evidence' }, [
      h('h2', '工作項目與整單交付'),
      facts([['必要開發', milestones[delivery.development]], ['指定交付', milestones[delivery.delivery]],
        ['驗證', milestones[delivery.verification]], ['驗收', milestones[delivery.acceptance]],
        ['原單來源', t.sourceState === 'closed' ? '已結案' : '尚未結案']]),
      ...cards.map(c => h('div', { class: 'row', key: c.current.workItemId }, [
        button(c.displayKey + ' · ' + c.title, () => ctx.go('board', undefined, c.current.workItemId), false, busy.value),
        state(c), ...alerts(c), c.nextStep,
      ])),
      !cards.length && h('p', '沒有可見的工作項目。'),
      busy.value && h('p', { role: 'status' }, '核對版本與權限中…'),
      error.value && h('p', { role: 'alert' }, error.value),
      h('fieldset', { class: 'stack', disabled: busy.value }, [
        move.versions.value ? move.render() : receipts.value ? receiptFields(receipts.value) : creating.value ? createFields() : checked.value ? deliveryFields(checked.value) : h('div', { class: 'row' }, [
          ctx.workspace.roles.includes('developer') && button('查核操作收據', () => run(recent)),
          canTransfer(ctx, t) && button('移轉整單流程', () => run(move.open)),
          can('create_work_item') && button('新增工作項目', () => { creating.value = true; emit('editing', true) }),
          can('request_confirmation') && button('檢視證據與交付', () => run(inspect)),
        ]),
        (move.versions.value || creating.value || checked.value || error.value || receipts.value) && button(receipts.value ? '返回交付進度' : '取消', cancel),
      ]),
    ])
  },
})
