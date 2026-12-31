import { h, nextTick, ref, shallowRef, type VNodeChild } from 'vue'
import { ApiError } from './api.ts'
import { button } from './controls.ts'
import { actions, control, labels, originOf, readRun, receipts, type Action, type Origin, type Run, type Snapshot } from './run-data.ts'
import { RunContext } from './context-run.ts'
import { runView } from './run-view.ts'
import type { PageContext } from './views.ts'
import { failure } from './work-data.ts'

type Decision = {
  enter: (run: Run) => Promise<void>
  render: () => VNodeChild
  saving: () => boolean
  leave: () => void
}

// A missing response gives us no operation ID. Never use the idempotency key as a receipt lookup.
const unresolved = new WeakMap<PageContext, Map<string, { revision: number; action: Action }>>()

export function useRunDialog(ctx: PageContext, signal: AbortSignal, failed: (e: unknown) => void,
  back: () => void, decision?: Decision) {
  const dialog = ref<HTMLDialogElement>(), link = ref<HTMLButtonElement>()
  const current = shallowRef<Snapshot>(), visible = ref(false), busy = ref(false), inDecision = ref(false)
  const notice = ref(''), confirm = ref<Action>()
  const unknown = unresolved.get(ctx) ?? new Map<string, { revision: number; action: Action }>()
  unresolved.set(ctx, unknown)
  let controller: AbortController | undefined
  let origin: Origin | undefined, scroll = 0
  function locked(action: Action) {
    if (!origin) return true
    const entry = unknown.get(origin.runId)
    return !!entry && (action !== 'reconcile' || action === entry.action)
  }
  function clear() {
    controller?.abort()
    controller = origin = undefined
    visible.value = busy.value = inDecision.value = false
    current.value = confirm.value = undefined
    notice.value = ''
  }
  signal.addEventListener('abort', clear, { once: true })
  function fail(e: unknown) {
    clear()
    failed(e)
  }
  async function load(action?: Action) {
    const before = current.value, active = controller?.signal
    if (!origin || !active || active.aborted || busy.value || action && !before) return
    busy.value = true
    confirm.value = undefined
    current.value = undefined
    notice.value = ''
    try {
      if (action && before) {
        if (locked(action)) throw new ApiError(409)
        try {
          const receipt = await control(ctx, before, action, active)
          active.throwIfAborted()
          notice.value = '已記錄申請 · 收據 ' + receipt.receiptId
        } catch (e) {
          if (active.aborted || e instanceof ApiError && e.status < 500) throw e
          unknown.set(origin.runId, { revision: before.data.run.revision, action })
        }
      }
      const unresolvedAction = unknown.get(origin.runId)
      let ids: string[] = []
      if (unresolvedAction) {
        try { ids = await receipts(ctx, origin, active) }
        catch (e) {
          if (active.aborted || e instanceof ApiError && [401, 403, 404].includes(e.status)) throw e
        }
      }
      const fresh = await readRun(ctx, origin, active)
      active.throwIfAborted()
      origin = originOf(fresh.data.run)
      if (unresolvedAction) {
        const { revision, action } = unresolvedAction
        if (fresh.data.events.some(e => e.revision > revision && e.kind === 'control' && e.action === action))
          unknown.delete(origin.runId)
        notice.value = '上次操作結果不明，已重讀執行。請核對事件與原收據，勿重複送出。' +
          (ids.length ? '此執行的可見收據 ' + ids.join('、') : '查無可核對的收據。')
      }
      current.value = fresh
    } catch (e) { if (!active.aborted) fail(e) }
    finally { if (!active.aborted) busy.value = false }
  }
  function open(target: Origin) {
    clear()
    if (signal.aborted) return
    controller = new AbortController()
    origin = target
    visible.value = true
    nextTick(() => dialog.value?.showModal())
    return load()
  }
  async function enter() {
    const run = current.value?.data.run
    if (!run?.decision || !decision || busy.value) return
    scroll = dialog.value?.scrollTop ?? 0
    inDecision.value = true
    confirm.value = undefined
    await decision.enter(run)
  }
  async function resume(message = '') {
    if (!inDecision.value) return
    decision?.leave()
    inDecision.value = false
    await load()
    if (message && current.value) notice.value = message
    await nextTick()
    if (dialog.value) {
      dialog.value.scrollTop = scroll
      const target = link.value ?? dialog.value.querySelector?.('button')
      target?.focus({ preventScroll: true })
    }
  }
  function close() {
    if (inDecision.value) {
      if (!decision?.saving()) void resume()
      return
    }
    if (writing) return
    clear()
    back()
  }
  let writing = false
  async function send(a: Action) {
    if (writing || locked(a) || !current.value || !actions(current.value.data.run).includes(a)) return
    writing = true
    try { await load(a) } finally { writing = false }
  }
  function render(label: string, extra?: VNodeChild) {
    if (!visible.value) return
    const d = current.value?.data, a = confirm.value
    return h('dialog', { ref: dialog, class: 'decision-run', 'aria-label': inDecision.value ? '人工決策中心' : '對應執行',
      onKeydown: (e: KeyboardEvent) => { if (e.key === 'Escape') e.stopPropagation() },
      onCancel: (e: Event) => { e.preventDefault(); close() } }, [
      h('div', { class: 'stack' }, [
        h('div', { class: 'row' }, [h('h2', inDecision.value ? '人工決策中心' : '執行監控中心'),
          button(inDecision.value ? '返回執行' : label, close, false, inDecision.value ? decision?.saving() : busy.value && writing)]),
        inDecision.value ? decision?.render() : [
          busy.value && h('p', { role: 'status' }, '重驗執行中…'),
          notice.value && h('p', { role: 'status' }, notice.value),
          d && [
            h('div', { class: 'row' }, [
              button('重新查核執行', () => load()),
              decision && d.run.decision && h('button', { type: 'button', ref: link, onClick: enter }, '查看對應決策'),
              ...actions(d.run).map(key => button(labels[key], () => { confirm.value = key }, false,
                locked(key))),
            ]),
            a && h('div', { class: 'row' }, [h('strong', a === 'reconcile' ? '只查核原嘗試，不會重派。' :
              a === 'reassign' ? '重新驗權並申請新的嘗試。' : '將封鎖舊寫入並請求停止，仍須確認回收。'),
              button('確認' + labels[a], () => send(a)), button('取消', () => { confirm.value = undefined })]),
            h(RunContext, { ctx, detail: d, fail, key: d.run.reservation.runId }), ...runView(d), extra,
          ],
        ],
      ]),
    ])
  }
  return { open, clear, render, resume }
}
