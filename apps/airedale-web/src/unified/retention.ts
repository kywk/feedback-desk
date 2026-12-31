import { defineComponent, h, ref, shallowRef, watch, type PropType } from 'vue'
import type { operations } from '@airedale/airedale-client/unified'
import { ApiError, uuid } from './api.ts'
import { button } from './controls.ts'
import type { AdminContext } from './views.ts'
import { input } from './workspace-fields.ts'

type Policy = operations['readRetention']['responses'][200]['content']['application/json']
type Preview = operations['previewCleanup']['responses'][202]['content']['application/json']
type Receipt = operations['executeCleanup']['responses'][202]['content']['application/json']
type Actions = {
  policy: 'setRetention'
  'organization-policy': 'setOrganizationRetention'
  hold: 'holdResource'
  preview: 'previewCleanup'
  execute: 'executeCleanup'
}
type Change = {
  [K in keyof Actions]: [K, operations[Actions[K]]['requestBody']['content']['application/json']]
}[keyof Actions]

const ticket = /^[\da-f]{8}-[\da-f]{4}-7[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/i
const validDays = (days: number) => Number.isInteger(days) && days >= 1 && days <= 3650
const value = (event: Event) => (event.target as HTMLInputElement).value

function permitted(ctx: AdminContext) {
  const { workspace: w, organization: o, principal: p } = ctx
  return !ctx.signal.aborted && p.kind === 'human' && o.state === 'active' && w.state === 'active' &&
    o.organizationId === w.organizationId && p.organizationId === o.organizationId && p.workspaceId === w.workspaceId &&
    (ctx.page === 'system' ? ctx.orgAdmin : ctx.page === 'settings' && ctx.workspaceAdmin && w.roles.includes('workspace_admin'))
}

export const Retention = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup(props) {
    const state = shallowRef<Policy & { etag: string }>()
    const preview = shallowRef<Preview & { before: string; expires: number }>()
    const busy = ref(false), message = ref(''), error = ref(''), confirmed = ref(false)
    const days = ref(''), resource = ref(''), before = ref('')
    let timer: ReturnType<typeof setTimeout> | undefined
    let controller: AbortController

    function discard() {
      clearTimeout(timer)
      preview.value = undefined
      confirmed.value = false
    }
    function clear() {
      discard()
      state.value = undefined
      days.value = resource.value = before.value = message.value = ''
    }
    function expire() {
      discard()
      error.value = '預覽已過期，請重新預覽。'
    }
    async function run(change?: Change) {
      const ctx = props.ctx, signal = controller.signal
      if (signal.aborted || busy.value) return
      busy.value = true
      error.value = message.value = ''
      try {
        if (!permitted(ctx)) throw new ApiError(403)
        if (change) {
          const [action, body] = change
          if (!state.value || (action === 'organization-policy') !== (ctx.page === 'system')) throw new ApiError(403)
          const options = { method: action.endsWith('policy') ? 'PUT' as const : 'POST' as const,
            match: state.value.etag, expected: 202, body, signal }
          const path = '/retention/' + action
          discard()
          if (action === 'preview') {
            if (Number(days.value) !== state.value.days || resource.value.trim()) return
            const expires = Date.now() + 5 * 60_000
            const { data } = await ctx.request<Preview>(path, options)
            signal.throwIfAborted()
            if (!permitted(ctx)) throw new ApiError(403)
            if (!uuid.test(data.previewId) || !Number.isSafeInteger(data.count) || data.count < 0 || data.count > 100) throw new ApiError(502)
            if (expires <= Date.now()) return expire()
            preview.value = { ...data, before: body.before, expires }
            timer = setTimeout(expire, expires - Date.now())
            return
          }
          const { data } = await ctx.request<Receipt>(path, options)
          signal.throwIfAborted()
          if (!uuid.test(data.receiptId)) throw new ApiError(502)
          clear()
          message.value = '已受理，收據編號 ' + data.receiptId
        }
        const { data, etag } = await ctx.request<Policy>('/retention', { signal })
        signal.throwIfAborted()
        if (!permitted(ctx)) throw new ApiError(403)
        if (!/^"[^"\s]+"$/.test(etag) || !validDays(data.days) || !Array.isArray(data.holds) ||
          !data.holds.every(id => ticket.test(id))) throw new ApiError(502)
        state.value = { ...data, etag }
        days.value = ctx.page === 'system' ? '' : String(data.days)
      } catch (e) {
        if (signal.aborted) return
        const code = e instanceof ApiError ? e.status : 0
        clear()
        error.value = [401, 403, 404].includes(code) ? '權限或工作區已變更，請重新讀取。' :
          [409, 412, 428].includes(code) ? '設定或預覽已過期，請重新讀取。' :
          [400, 422].includes(code) ? '請重新讀取並核對輸入內容。' : '無法確認結果，請重新讀取並核對紀錄。'
      } finally {
        if (!signal.aborted) busy.value = false
      }
    }

    watch(() => props.ctx, (ctx, _, cleanup) => {
      const current = new AbortController()
      controller = current
      const stop = () => { current.abort(); clear() }
      ctx.signal.addEventListener('abort', stop, { once: true })
      cleanup(() => { ctx.signal.removeEventListener('abort', stop); stop() })
      busy.value = false
      void run()
    }, { immediate: true })

    return () => {
      const ctx = props.ctx, policy = state.value, plan = preview.value
      const org = ctx.page === 'system'
      const change = (...command: Change) => {
        if (!policy || policy !== state.value || ctx !== props.ctx) return
        const [action, body] = command
        if ('days' in body && !validDays(body.days)) return
        if (action === 'hold' && !ticket.test(body.resourceId)) return
        void run(command)
      }
      const id = resource.value.trim().toLowerCase()
      const cutoff = Date.parse(before.value)
      const pending = Number(days.value) !== policy?.days || !!id
      return h('div', { class: 'workspace-admin narrow stack', 'aria-busy': busy.value }, [
        error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
        message.value && h('p', { role: 'status' }, message.value),
        busy.value && h('p', { role: 'status' }, '正在處理保存設定…'),
        !busy.value && !policy && button('重新讀取', ctx.reload),
        policy && h('div', { class: 'stack', inert: busy.value }, [
          h('section', { class: 'ds-panel stack' }, [
            h('h2', org ? '組織預設保存期限 · ' + ctx.organization.name : '工作區保存期限 · ' + ctx.workspace.name),
            h('p', ctx.workspace.name + ' 目前生效的保存期限為 ' + policy.days + ' 天。工作區設定優先於組織預設。'),
            input(org ? '新的組織預設天數（1～3650）' : '保存天數（1～3650）', 'days', {
              type: 'number', min: 1, max: 3650, value: days.value,
              onInput(e: Event) { discard(); days.value = value(e) },
            }),
            button(org ? '儲存組織預設' : '儲存工作區設定', () =>
              change(org ? 'organization-policy' : 'policy', { days: Number(days.value) }), true, !validDays(Number(days.value))),
          ]),
          !org && h('section', { class: 'ds-panel stack' }, [
            h('h2', '保留工單（' + policy.holds.length + '）'),
            h('p', '輸入內建工單 ID 加入保留。解除保留後，工單將不再受保留政策保護。'),
            input('內建工單 ID（UUIDv7）', 'resource', { value: resource.value,
              onInput(e: Event) { discard(); resource.value = value(e) } }),
            button('加入保留', () => change('hold', { resourceId: id, held: true }), false,
              !ticket.test(id) || policy.holds.includes(id)),
            ...policy.holds.map(resourceId => h('div', { class: 'row', key: resourceId }, [
              h('code', resourceId), button('解除保留', () => change('hold', { resourceId, held: false })),
            ])),
          ]),
          !org && h('section', { class: 'ds-panel stack' }, [
            h('h2', '手動清理'),
            h('p', '每批最多清理 100 筆已過期、已滿保存天數且未認領的暫存上傳。既有附件與有版本的物件都會保留。'),
            input('只清理在此時間前到期的上傳（本機時間）', 'before', { type: 'datetime-local', value: before.value,
              onInput(e: Event) { discard(); before.value = value(e) } }),
            pending && h('p', '請先儲存或還原保存天數，並加入保留或清空工單 ID，再預覽清理。'),
            button('預覽清理', () => {
              if (cutoff <= Date.now()) change('preview', { before: new Date(cutoff).toISOString() })
            }, false, pending || !Number.isFinite(cutoff) || cutoff > Date.now()),
            plan && h('div', { class: 'stack' }, [
              h('p', { role: 'status' }, ctx.workspace.name + ' · 保存 ' + policy.days + ' 天 · ' + new Date(plan.before).toLocaleString() + ' 前到期，符合條件 ' + plan.count +
                ' 筆。預覽有效至 ' + new Date(plan.expires).toLocaleTimeString() + '。'),
              plan.count > 0 && input('我已核對清理範圍，了解執行後無法復原', 'confirm', { type: 'checkbox',
                checked: confirmed.value, onChange(e: Event) { confirmed.value = (e.target as HTMLInputElement).checked } }),
              plan.count > 0 && button('確認執行清理', () => {
                if (!confirmed.value || plan !== preview.value) return
                if (Date.now() >= plan.expires) return expire()
                change('execute', { previewId: plan.previewId })
              }, true, !confirmed.value),
            ]),
          ]),
        ]),
      ])
    }
  },
})
