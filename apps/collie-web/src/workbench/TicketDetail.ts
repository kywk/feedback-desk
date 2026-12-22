import { defineAsyncComponent, h } from 'vue'
import type { Client, Schema } from '../api.ts'
import { actions, acceptance, canAccept } from '../control.ts'
import { field, form } from '../forms.ts'
import { icon } from '../icons.ts'
import { analysisView } from '../analysis.ts'
import { supplementBlock } from './permissions.ts'
import { controlLabels, date, statuses, statusTone } from './presentation.ts'
import type { TicketSession } from './session.ts'

const AgentSelection = defineAsyncComponent(() => import('../agents/Selection.ts').then(m => m.AgentSelection))

type Inspector = TicketSession['inspector']
type Current = Awaited<ReturnType<Client['detail']>>
type Board = Schema['Workbench']

function thread({ messages, busy, supplementDraft, supplement }: Inspector, current: Current, blocked?: string) {
  return h('section', { class: 'panel thread-panel' }, [
    h('div', { class: 'panel-head' }, [
      h('h3', '對話紀錄（' + messages.value.length + '）'),
    ]),
    messages.value.length
      ? h('div', { class: 'message-list' }, messages.value.map(m => h('article', {
          key: m.commentId,
          class: 'msg-card msg-' + m.visibility,
        }, [
          h('div', { class: 'row between msg-meta' }, [
            h('strong', m.authorRef),
            h('div', { class: 'row compact' }, [
              h('span', { class: 'badge ' + (m.visibility === 'internal' ? 'badge-accent' : 'badge-neutral') },
                m.visibility === 'internal' ? '內部團隊' : '公開給報案人'),
              h('time', { datetime: m.occurredAt }, date(m.occurredAt)),
            ]),
          ]),
          h('p', { class: 'prose' }, m.body),
        ])))
      : h('p', { class: 'muted' }, '尚無留言。'),
    h('div', { class: 'supplement-box' }, [
      blocked
        ? h('p', { class: 'blocked-note' }, blocked)
        : form(busy.value, data => supplement(current, data), [
            field('公開補件', 'body', {
              placeholder: '補充重現步驟或其他資訊，內容將公開給原單參與者。',
              value: supplementDraft.value,
              onInput: (event: Event) => { supplementDraft.value = (event.target as HTMLTextAreaElement).value },
            }, true),
            h('button', { class: 'primary' }, '送出公開補件'),
          ]),
    ]),
  ])
}

function nextStep(item: Current['item'], info: Board) {
  if (item.status === 'closed' || item.status === 'cancelled' || item.control === 'cancelled') return '處理已結束。'
  if (item.control === 'reconciling') return '由管理員查核外部操作，確認前請勿重派。'
  if (item.status === 'resolved' || item.progress === 'acceptance') return '請報案人確認修復結果。'
  if (item.control === 'manual_takeover') return '由接手人繼續處理。若有在途任務，請先查核停止與回收紀錄。'
  if (item.control === 'paused' || item.control === 'blocked') return '請負責人確認暫停或封鎖原因。'
  if (item.progress === 'approval') return '等待審查人員確認方案。'
  if (item.status === 'waiting') return '請相關人員查看對話並補充所需資料。'
  if (!info.aiConfigured) return '由團隊人工處理，可在對話中補件。'
  return '請負責人確認工單進度與待辦事項。'
}

function inspector(ctx: Inspector, info: Board, item: Current['item']) {
  const { space, analysis, control, client, tracking, apply, action, busy } = ctx
  const result = analysis.value
  const review = result?.plan && result.policyRevision ? {
    planId: result.plan.planId, planRevision: result.plan.planRevision, policyRevision: result.policyRevision,
  } : undefined
  const ctrl = controlLabels[item.control] ?? { label: item.control, tone: 'neutral' }
  const allowed = actions(item, space, info)
    .filter(name => !tracking.pendingStop.value || !['analyze', 'return_ai'].includes(name))
    .filter(name => review || (name !== 'approve' && name !== 'reject'))
  const reviewActions = allowed.filter(n => n === 'approve' || n === 'reject')
  const flowActions = allowed.filter(n => n !== 'approve' && n !== 'reject')
  return h('aside', { class: 'detail-inspector', 'aria-label': '工單控制與歷程' }, [
    h('section', { class: 'panel inspector-card' }, [
      h('div', { class: 'panel-head' }, [
        h('div', { class: 'panel-title-group' }, [
          icon('human', 17),
          h('h3', '人工介入與控制權'),
        ]),
        h('span', { class: 'badge badge-' + ctrl.tone }, ctrl.label),
      ]),
      h('dl', { class: 'kv-list' }, [
        h('dt', '下一步'), h('dd', tracking.pendingStop.value ? '等待管理員查核停止與回收。' : nextStep(item, info)),
        h('dt', '受派人員'), h('dd', item.assigneeId ?? '尚未指派'),
        h('dt', '版本標記'), h('dd', h('code', 'v' + item.version)),
      ]),

      reviewActions.length > 0 && h('div', { class: 'hitl-review-box' }, [
        h('p', { class: 'hitl-review-title' }, '待審查修復方案（v' + review?.planRevision + '）'),
        h('div', { class: 'row' }, reviewActions.map(name =>
          action(control.labels[name], () => { control.selected.value = name }, name === 'approve' ? 'primary' : 'danger'),
        )),
      ]),

      flowActions.length > 0 && h('div', { class: 'action-cluster' }, [
        h('div', { class: 'row' }, flowActions.map(name =>
          action(control.labels[name], () => { control.selected.value = name }),
        )),
      ]),

      control.dialog(item, apply, reason => apply({ reason }), tracking.task.value?.item.taskId, review),
      canAccept(item, space, client.userId) && h('div', { class: 'accept-box' }, [
        h('h4', '報案人最終驗收'),
        acceptance(busy.value, apply),
      ]),
    ]),

    ctx.internal && info.aiConfigured && item.progress !== 'acceptance' && item.control === 'active' &&
      ['new', 'open', 'in_progress', 'waiting'].includes(item.status ?? '') && !tracking.pendingStop.value &&
      h(AgentSelection, { key: item.ticketId + ':' + item.version, client, id: ctx.id,
        ticketId: item.ticketId, version: item.version, denied: ctx.denied }),

    h('section', { class: 'panel inspector-card tracking-card' }, [
      tracking.render(item.ticketId, busy.value, () => { control.selected.value = 'stop' }),
    ]),
  ])
}

export function conversation(ctx: Inspector, info: Board, current: Current) {
  const { space, analysis, internal, engineer, client, id, run, load, filters, read, source, action, resolution } = ctx
  const { item } = current
  const blocked = supplementBlock(info, space, item)
  const result = analysis.value
  const ctrl = controlLabels[item.control] ?? { label: item.control, tone: 'neutral' }
  return h('div', { class: 'detail-layout' }, [
    h('div', { class: 'detail-main' }, [
      h('section', { class: 'panel ticket-hero' }, [
        h('div', { class: 'row between' }, [
          h('div', { class: 'row compact' }, [
            action('← 返回清單', () => run(() => load(filters.value)), 'ghost'),
            h('code', { class: 'hero-key' }, item.displayKey),
            item.externalId && h('code', { class: 'external-id' }, item.externalId),
          ]),
          action('重新讀取', () => run(() => read(item.ticketId))),
        ]),
        h('div', { class: 'badge-strip' }, [
          h('span', { class: 'source-tag source-' + (item.sourceKind ?? 'builtin') }, source(item)),
          item.status && h('span', { class: 'badge badge-' + statusTone(item.status) }, statuses[item.status] ?? item.status),
          h('span', { class: 'badge badge-' + ctrl.tone }, ctrl.label),
          item.sourceState && h('span', { class: 'badge badge-neutral' }, '原單 ' + item.sourceState),
        ]),
        h('h2', { class: 'ticket-heading' }, item.summary),
        item.progress && h('p', { class: 'progress-banner' }, item.progress),
        h('article', { class: 'ticket-body' }, item.description),
        h('div', { class: 'rev-strip' }, [
          h('span', '報案人 ' + item.reporterRef),
          h('code', '版本 v' + item.version),
          item.sourceRevision && h('code', '來源修訂 ' + item.sourceRevision),
          item.inputRevision && h('code', '輸入修訂 ' + item.inputRevision),
        ]),
      ]),

      internal && h('div', { class: 'analysis-trigger-bar' }, [
        action(result ? '更新內部分析' : '查看內部分析', () => run(async () => {
          analysis.value = undefined
          analysis.value = await client.agents(id).analysis(item)
        })),
      ]),
      result && analysisView(result),

      engineer && h('section', { class: 'panel' }, [
        h('div', { class: 'panel-head' }, [
          h('div', { class: 'panel-title-group' }, [
            icon('layers', 17),
            h('h3', '共用案例與部署驗證'),
          ]),
        ]),
        resolution.render(item, info.capabilities.includes('comment')),
      ]),

      thread(ctx, current, blocked),
    ]),
    inspector(ctx, info, item),
  ])
}
