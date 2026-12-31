import { defineComponent, h, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch, type PropType } from 'vue'
import { ApiError, id, uuid, type Schema } from './api.ts'
import type { WorkspaceRequest } from './intake.ts'
import { button, field, origins, time } from './controls.ts'
import { icon } from './icons.ts'
import { commentStatus, postExternal, draftBlocked, privateRows, permitted, prepare, type Command } from './thread-data.ts'
import { uploadFiles } from './upload.ts'
import { UploadPicker } from './upload-picker.ts'
import './detail-thread.css'

const labels = {
  reply: '公開回覆', supplement: '補件', internal: '新增內部留言', draft: '儲存草稿',
  publish: '公開發布草稿', discard: '捨棄草稿', edit: '編輯留言', withdraw: '撤回留言',
  claim: '接單', assign: '指派', takeover: '人工接手', handoff: '交接', request_confirmation: '提出解答並請求驗收',
  close: '人工結案', reopen: '重開案件', share: '設定分享',
}
const controls = ['claim', 'assign', 'takeover', 'handoff', 'request_confirmation', 'close', 'reopen', 'share'] as const
const impacts = {
  takeover: '接手整單後維持自動化暫停。在途任務須等候停止確認。',
  close: '結案後將停止派工，無法繼續留言或補件。',
  reopen: '重開案件不會自動交回 AI。',
  assign: '指派負責人不會解除暫停。',
  handoff: '交接說明僅供內部查閱，交接不會解除暫停。',
  claim: '將由你負責這張工單。',
  share: '請確認是否允許分享此工單。',
  discard: '草稿與附件將一併移除。',
  publish: '下列內容與全部草稿附件將公開給報案人。',
  withdraw: '撤回後，留言與附件將不再顯示。',
  supplement: '公開給報案人與團隊。補件會更新處理依據。',
  request_confirmation: '解答將公開給報案人，案件進入待驗收。',
}

export const Thread = defineComponent({
  props: {
    ticket: { type: Object as PropType<Schema['TicketDetail'] | Schema['PublicTicket']>, required: true },
    messages: { type: Array as PropType<Schema['ReportingMessage'][]>, required: true },
    request: { type: Function as PropType<WorkspaceRequest>, required: true },
    signal: { type: Object as PropType<AbortSignal>, required: true },
    etag: { type: String, required: true },
    team: Boolean,
    pending: Boolean,
    developer: Boolean,
    comments: Object as PropType<Map<string, string>>,
  },
  emits: ['reload', 'denied'],
  setup(p, { emit }) {
    const local = new AbortController()
    const signal = AbortSignal.any([local.signal, p.signal])
    const ticket = p.ticket
    const projected = 'publicProgress' in ticket
    const team = !projected && p.team
    const match = p.etag
    const external = !projected && ticket.sourceKind !== 'builtin'
    const operation = ref(external ? p.comments?.get(ticket.ticketId) : undefined)
    const reconciling = ref(false)
    const status = ref('')
    const command = shallowRef<Command>()
    const saved = shallowRef<Schema['ReportingDraft'][]>([])
    const attachments = shallowRef(new Map<string, Schema['ReportingAttachment']>())
    const notes = shallowRef<Schema['ReportingHandoff'][]>([])
    const files = shallowRef<File[]>([])
    const retained = ref<string[]>([])
    const body = ref('')
    const assignee = ref('')
    const checked = ref(false)
    const busy = ref(false)
    const error = ref('')
    const draftError = ref('')
    const hidden = ref(signal.aborted)
    const retry = shallowRef<ReturnType<typeof prepare>>()
    let trigger: HTMLElement | null = null

    function clear() {
      command.value = undefined
      retry.value = undefined
      body.value = assignee.value = error.value = ''
      files.value = []
      retained.value = []
    }
    function hide() {
      hidden.value = true
      saved.value = []
      attachments.value = new Map()
      notes.value = []
      clear()
    }
    signal.addEventListener('abort', hide, { once: true })
    // The editor and private requests belong to a single detail snapshot.
    watch([() => p.ticket, () => p.etag, () => p.team, () => p.signal], () => local.abort(), { flush: 'sync' })
    onBeforeUnmount(() => local.abort())

    function failed(e: unknown, reading = false) {
      if (signal.aborted || hidden.value) return
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) {
        local.abort()
        p.comments?.delete(ticket.ticketId)
        emit('denied')
      } else if (!reading && e instanceof ApiError && [409, 412, 428].includes(e.status)) {
        local.abort()
        emit('reload', '案件已更新，請確認最新內容後再操作。')
      } else if (!reading && command.value) {
        if (e instanceof ApiError && e.status < 500) retry.value = undefined
        error.value = retry.value ? '送出結果未確認，可用同一操作鍵重試。' : '未能送出，請檢查內容與附件。'
      } else draftError.value = '無法讀取團隊資料，請重新讀取。'
    }
    async function observe(reconcile = false) {
      if (busy.value || !operation.value || signal.aborted || (reconcile && !p.developer)) return
      busy.value = true
      status.value = '正在核對來源留言…'
      reconciling.value = false
      try {
        const state = await commentStatus(p.request, ticket.ticketId, operation.value, signal, reconcile)
        if (signal.aborted) return
        if (state === 'recorded' || state === 'failed') {
          p.comments?.delete(ticket.ticketId)
          local.abort()
          emit('reload', state === 'recorded' ? '來源已記錄公開留言。' : '留言失敗，請核對原單。')
          return
        }
        reconciling.value = state === 'reconciling'
        status.value = '留言結果尚未確認，請勿重送。'
      } catch (e) {
        status.value = '無法確認留言結果，請重新查詢，勿重送。'
        if (e instanceof ApiError && ([401, 403, 404].includes(e.status)
          || (reconcile && [409, 412, 428].includes(e.status)))) failed(e)
      } finally { busy.value = false }
    }

    onMounted(async () => {
      if (!p.pending && operation.value) return observe()
      if (p.pending || !team || ticket.sourceKind !== 'builtin' || hidden.value) return
      try {
        const read = <K extends 'drafts' | 'attachments' | 'handoffs'>(key: K) =>
          privateRows(p.request, ticket.ticketId, signal, key)
        const items = (await read('drafts')).filter(d => d.state === 'draft')
        if (hidden.value) return
        if (items.some(d => d.attachmentIds.length)) {
          const rows = await read('attachments')
          if (hidden.value) return
          attachments.value = new Map(rows.filter(a => a.visibility === 'internal' && a.draftId).map(a => [a.attachmentId, a]))
          if (items.some(d => d.attachmentIds.some(a => attachments.value.get(a)?.draftId !== d.draftId)))
            throw new ApiError(409)
        }
        saved.value = [...new Map(items.map(d => [d.draftId, d])).values()]
        if (p.developer) {
          const history = await read('handoffs')
          if (!hidden.value) notes.value = history
        }
      } catch (e) { failed(e, true) }
    })

    async function download(aid: string) {
      const file = attachments.value.get(aid)
      if (!file || busy.value) return
      busy.value = true
      try {
        const path = '/tickets/' + id(ticket.ticketId) + '/attachments/' + id(aid)
        const { data } = await p.request<Blob>(path, { download: true, signal })
        if (signal.aborted || hidden.value) return
        const link = document.createElement('a')
        link.href = URL.createObjectURL(data.slice(0, data.size, 'application/octet-stream'))
        link.download = file.name
        link.click()
        setTimeout(() => URL.revokeObjectURL(link.href), 1000)
      } catch (e) { failed(e, true) } finally { busy.value = false }
    }

    function open(cmd: Command) {
      if (busy.value || hidden.value || !can(cmd)) return
      trigger = document.activeElement as HTMLElement | null
      clear()
      command.value = cmd
      if (cmd.kind === 'edit') body.value = cmd.message.body
      if (cmd.kind === 'draft' && cmd.draft) {
        body.value = cmd.draft.body
        retained.value = [...cmd.draft.attachmentIds]
      }
      checked.value = cmd.kind === 'request_confirmation' && !projected && !!ticket.preventAutoClose
    }
    function cancel() {
      if (busy.value) return
      clear()
      nextTick(() => trigger?.focus())
    }
    const can = (cmd: Command) => !p.pending && !operation.value && permitted(ticket, team, cmd)
    function action(cmd: Command, label = labels[cmd.kind], primary = false) {
      return can(cmd) && button(label, () => open(cmd), primary, busy.value || !/^"[^"\s]+"$/.test(match))
    }
    async function submit(cmd: Command) {
      if (busy.value || signal.aborted || hidden.value || command.value !== cmd) return
      busy.value = true
      error.value = ''
      try {
        if (external) {
          const op = await postExternal(p.request, ticket, match, body.value, signal)
          if (signal.aborted) return
          operation.value = op
          p.comments?.set(ticket.ticketId, op)
          clear()
          busy.value = false
          await observe()
          return
        }
        if (!retry.value) {
          const added = files.value.length ? await uploadFiles(p.request, files.value, signal) : []
          signal.throwIfAborted()
          if (hidden.value) return
          retry.value = prepare(p.request, ticket, team, match, cmd, {
            body: body.value, attachmentIds: [...retained.value, ...added], assigneeId: assignee.value.trim(), checked: checked.value,
          }, signal)
        }
        const state = await retry.value()
        if (signal.aborted || hidden.value) return
        local.abort()
        emit('reload', state === 'stopping' ? '已受理，AI 停止中。' : state === 'reconciling' ? '已受理，等待對帳。' : '已送出。')
      } catch (e) {
        if ((external || projected || ticket.workflowVersionId) && !signal.aborted && (!(e instanceof ApiError) || e.status >= 500)) {
          local.abort()
          emit('reload', '無法確認留言結果，請先核對原單，勿重送。')
        } else failed(e)
      } finally { busy.value = false }
    }

    function editor(cmd: Command) {
      const kind = cmd.kind
      const attach = ['reply', 'supplement', 'internal', 'draft'].includes(kind)
      const text = attach || ['edit', 'request_confirmation', 'handoff'].includes(kind)
      const assign = kind === 'assign' || kind === 'handoff'
      const internal = kind === 'draft' || kind === 'internal' || ('message' in cmd && cmd.message.visibility === 'internal')
      const audience = external ? '公開至來源原單，所有可讀取原單的人都能看到。' : internal ? '僅團隊可見' : '公開給報案人與團隊'
      const hint = kind in impacts ? impacts[kind as keyof typeof impacts] : audience
      const draft = 'draft' in cmd && cmd.draft
      const submitLabel = kind === 'draft' ? labels.draft : (text ? '送出' : '確認') + labels[kind]
      const invalid = (text && !body.value.trim()) || (assign && !uuid.test(assignee.value.trim()))
      return h('dialog', {
        class: 'thread-editor', 'aria-label': labels[kind],
        onVnodeMounted: node => (node.el as HTMLDialogElement).showModal(),
        onCancel(e: Event) { e.preventDefault(); cancel() },
      }, [
        h('form', { class: 'stack', onSubmit(e: Event) {
          e.preventDefault()
          if (!invalid) submit(cmd)
        } }, [
          h('h2', labels[kind]), h('strong', ticket.displayKey + ' · ' + hint),
          draft && h('p', [
            '草稿來源 · ' + origins[draft.origin],
            kind === 'publish' && h('strong', '　發布後 · ' + origins[draft.origin === 'ai_generated' ? 'ai_confirmed' : draft.origin]),
            kind === 'draft' && draft.origin === 'ai_generated' && '。修改文字或加入附件後將標示為「AI 輔助編輯」，儲存後仍須確認發布。',
          ]),
          !projected && ['close', 'takeover', 'reopen'].includes(kind) && h('p',
            ticket.summary + ' · 第 ' + ticket.round + ' 輪 · ' + ticket.nextStep),
          h('fieldset', { class: 'stack', disabled: busy.value || !!retry.value }, [
            cmd.kind === 'withdraw' && [h('small', audience), h('p', cmd.message.body)],
            (cmd.kind === 'publish' || cmd.kind === 'discard') && [h('p', cmd.draft.body), ...cmd.draft.attachmentIds.map(aid => h('small', '附件 · ' + attachments.value.get(aid)?.name))],
            assign && field('負責人使用者 ID（UUID）', assignee.value, v => assignee.value = v),
            text && field(kind === 'handoff' ? '交接說明' : labels[kind] + '內容', body.value, v => body.value = v, true),
            ...retained.value.map(aid => button('移除原附件 ' + attachments.value.get(aid)?.name, () => {
              retained.value = retained.value.filter(v => v !== aid)
            })),
            !external && attach && h(UploadPicker, { files: files.value, disabled: busy.value || !!retry.value, onChange: (v: File[]) => files.value = v }),
            (kind === 'request_confirmation' || kind === 'share') && h('label', { class: 'row' }, [
              h('input', { type: 'checkbox', checked: checked.value, onChange: (e: Event) => checked.value = (e.target as HTMLInputElement).checked }),
              kind === 'share' ? '允許分享（取消勾選即停止分享）' : '禁止逾期自動結案',
            ]),
          ]),
          error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
          h('div', { class: 'row' }, [
            button('取消', cancel, false, busy.value),
            h('button', { class: 'primary', disabled: busy.value || invalid },
              busy.value ? '送出中…' : retry.value ? '重試送出' : submitLabel),
          ]),
        ]),
      ])
    }

    function conversation(visibility: 'public' | 'internal') {
      const visible = p.messages.filter(m => m.visibility === visibility)
      const items = [...new Map(visible.map(m => [m.commentId, m])).values()]
      const internal = visibility === 'internal'
      const waiting = !internal && (projected ? ticket.publicProgress.stage : ticket.progress) === 'waiting_input' && can({ kind: 'supplement' })
      return h('section', { class: ['ds-panel stack thread-section', { private: internal }] }, [
        h('h2', internal ? [icon('lock'), '內部討論'] : '公開對話'),
        ...items.map(m => h('article', { class: 'stack', key: m.commentId }, [
          h('div', [h('strong', m.authorName), h('small', ' · ' + origins[m.origin] + ' · ' + time(m.occurredAt))]),
          h('p', m.body),
          !!m.attachmentIds?.length && h('small', '附件 ' + m.attachmentIds.length + ' 件，請見案件相簿'),
          can({ kind: 'edit', message: m }) && h('div', { class: 'row' }, [
            action({ kind: 'edit', message: m }), action({ kind: 'withdraw', message: m }),
          ]),
        ])),
        !items.length && h('p', '尚無留言'),
        waiting && h('strong', '請針對追問補充資料，可一併附上檔案。'),
        h('div', { class: 'row' }, internal ? [action({ kind: 'internal' })] : [
          action({ kind: 'reply' }, labels.reply, !waiting), action({ kind: 'supplement' }, labels.supplement, waiting),
        ]),
      ])
    }

    return () => hidden.value ? null : [
      conversation('public'),
      external && operation.value && h('section', { class: 'ds-panel stack' }, [
        h('p', { role: 'status' }, status.value),
        h('small', '留言操作編號 · ' + operation.value),
        button('查詢留言結果', () => observe(), false, busy.value),
        p.developer && reconciling.value && button('留言對帳', () => observe(true), false, busy.value),
      ]),
      !external && team && conversation('internal'),
      !p.pending && team && ticket.sourceKind === 'builtin' && h('section', { class: 'ds-panel stack thread-section private' }, [
        h('h2', [icon('lock'), '團隊草稿']), h('small', '僅團隊可見，發布後內容及附件將公開。'),
        draftError.value && h('p', { role: 'alert' }, draftError.value),
        ...saved.value.map(draft => h('article', { key: draft.draftId, class: 'stack' }, [
          h('div', [h('strong', draft.authorName), h('small', ' · ' + origins[draft.origin] + ' · ' + time(draft.occurredAt))]),
          h('p', draft.body),
          draftBlocked(ticket, draft) && h('small', '案件目前未開放 AI 草稿審查，無法編輯或發布。'),
          ...draft.attachmentIds.map(aid => button('下載私人附件 · ' + attachments.value.get(aid)?.name, () => download(aid), false, busy.value)),
          h('div', { class: 'row' }, [action({ kind: 'draft', draft }, '編輯草稿'),
            action({ kind: 'publish', draft }), action({ kind: 'discard', draft })]),
        ])),
        action({ kind: 'draft' }, '新增草稿'),
      ]),
      team && notes.value.length > 0 && h('section', { class: 'ds-panel stack thread-section private' }, [
        h('h2', [icon('lock'), '內部交接紀錄']),
        ...notes.value.map(note => h('article', { key: note.handoffId }, [
          h('strong', note.authorName + ' · ' + time(note.occurredAt)), h('p', note.body),
          note.scope && h('p', note.scope === 'item' ? '單卡與相依項目' : '整單'),
          note.current && h('p', '工作項目 ' + note.current.workItemId + ' · 造訪 ' + note.current.visit.visitId),
          note.decision && h('p', '決策 ' + note.decision.decisionId + ' · 第 ' + note.decision.round + ' 輪 · v' + note.decision.revision),
          note.runId && h('p', '執行 ' + note.runId),
          note.assigneeId && h('small', '交接給 ' + note.assigneeId),
        ])),
      ]),
      team && controls.some(kind => can({ kind })) && h('section', { class: 'ds-panel stack thread-section' }, [
        h('h2', '人工處理'), h('div', { class: 'row' }, controls.map(kind =>
          action({ kind }, kind === 'takeover' && ticket.workflowVersionId ? '接手整單' : labels[kind]))),
      ]),
      command.value && editor(command.value),
    ]
  },
})
