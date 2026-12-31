import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch, type PropType, type VNodeChild } from 'vue'
import type { operations } from '@airedale/airedale-client/unified'
import { ApiError, uuid, type Schema, type Options } from './api.ts'
import { button } from './controls.ts'
import type { AdminContext } from './views.ts'
import { analysisEditor, budgetEditor, rolePicker, rulesEditor, type Role } from './policy-editor.ts'
import './policy.css'

type Budget = operations['replaceBudget']['requestBody']['content']['application/json']
type Rule = Schema['AgentRuleView']
type Snapshot<T> = { data: T; etag: string }
const unique = (values: unknown[]) => new Set(values).size === values.length
const validCurrency = (code: string) => /^[A-Z]{3}$/.test(code)
function definitions(rows: Schema['AnalysisPolicy']['routes'] | Rule['candidates']) {
  const ids = rows.map(r => r.definitionId.toLowerCase())
  return ids.every(id => uuid.test(id)) && unique(ids)
}

function meter(m: Schema['AgentMeter']) {
  const source = m.source === 'managed' ? '代管' : m.source === 'external' ? '外部' : m.source === 'corgi' ? 'Corgi' : '其他'
  const unit = m.unit === 'tokens' ? 'Token' : '費用'
  const code = m.currency && validCurrency(m.currency) ? m.currency : ''
  const value = m.quality === 'unknown' || m.amount === null ? '未知' :
    (m.quality === 'estimated' ? '估算' : '實測') + ' ' + m.amount + (unit === 'Token' ? '' : ' ' + code + '（億分之一）')
  return h('li', [m.trial ? '試跑' : '正式', ' · ', source, ' · ', unit, ' ', value,
    uuid.test(m.attemptId) && h('small', '執行 ID ' + m.attemptId)])
}

export const Policy = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup(props) {
    const denied = ref(false)
    const role = ref<Role>('pm')
    const usage = shallowRef<Schema['AgentMeterPage']>()
    const usageBusy = ref(false), usageError = ref('')
    const seen = new Set<string>()
    const ctx = props.ctx
    const allowed = () => !denied.value && props.ctx === ctx && !ctx.signal.aborted &&
      ctx.workspaceAdmin && ctx.principal.kind === 'human' && ctx.workspace.state === 'active'

    function revoke() {
      denied.value = true
      usage.value = undefined
      analysis.clear()
      budget.clear()
      rules.clear()
    }
    function lost(e: unknown) {
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) revoke()
      return !allowed()
    }

    function section<T>(read: () => Promise<Snapshot<T>>) {
      const current = shallowRef<Snapshot<T>>()
      const busy = ref(false), message = ref('')
      function clear() { current.value = undefined }
      async function load(note = '') {
        if (!allowed()) return
        busy.value = true
        clear()
        message.value = ''
        try {
          const result = await read()
          if (!allowed()) return
          if (!/^"[^"\s]+"$/.test(result.etag)) throw new ApiError(428)
          current.value = result
          message.value = note
        } catch (e) {
          if (!lost(e)) message.value = '無法讀取最新版本，請重新讀取。'
        } finally { busy.value = false }
      }
      async function save(path: string, options: Options, note: string) {
        if (!allowed() || busy.value || !current.value) return
        busy.value = true
        message.value = ''
        try {
          await ctx.request(path, { ...options, match: current.value.etag, key: crypto.randomUUID() })
        } catch (e) {
          if (lost(e)) return
          if (e instanceof ApiError && [400, 422].includes(e.status)) {
            message.value = '設定未通過驗證，請核對數值、角色定義、能力與工具權限。'
            busy.value = false
            return
          }
          note = e instanceof ApiError && [409, 412, 428].includes(e.status)
            ? '版本或設定衝突，已重讀。請核對後重新編輯。' : '儲存結果不明，已重讀。請核對目前設定。'
        }
        await load(note)
      }
      function panel(title: string, render: (data: T) => VNodeChild[], header?: VNodeChild) {
        return h('section', { class: 'ds-panel stack' }, [
          h('h2', title), header,
          h('div', { role: 'status' }, busy.value ? '處理中…' : message.value),
          current.value ? h('fieldset', { disabled: busy.value, class: 'policy-body stack' }, render(current.value.data))
            : !busy.value && button('重新讀取' + title, () => load()),
        ])
      }
      return { current, clear, busy, message, load, save, panel }
    }

    const analysis = section(() => ctx.request<Schema['AnalysisPolicyView']>('/analysis-policy'))
    const budget = section(() => ctx.request<Budget>('/budget'))
    const rules = section(async () => {
      const target = role.value
      const read = (state: string) => ctx.request<Rule>('/agent-rules?role=' + target + '&phase=' + target + '&state=' + state)
      const [draft, active] = await Promise.all([read('draft'), read('active')])
      if (draft.etag !== active.etag || [draft, active].some(r => r.data.role !== target || r.data.phase !== target))
        throw new ApiError(409)
      return { data: { draft: draft.data, active: active.data }, etag: draft.etag }
    })
    // Keep the reviewed server snapshot separate from editable fields.
    const policy = ref<Schema['AnalysisPolicy']>()
    const limits = ref<Budget>()
    const candidates = ref<Rule['candidates']>([])
    watch(analysis.current, r => { policy.value = r && structuredClone(r.data.policy) }, { flush: 'sync' })
    watch(budget.current, r => { limits.value = r && structuredClone(r.data) }, { flush: 'sync' })
    watch(rules.current, r => { candidates.value = r ? structuredClone(r.data.draft.candidates) : [] }, { flush: 'sync' })

    async function readUsage(cursor = '') {
      if (usageBusy.value || !allowed()) return
      usageBusy.value = true
      usageError.value = ''
      if (!cursor) seen.clear()
      try {
        const { data } = await ctx.request<Schema['AgentMeterPage']>('/agent-usage' +
          (cursor ? '?' + new URLSearchParams({ cursor }) : ''))
        if (!allowed()) return
        if (data.nextCursor && seen.has(data.nextCursor)) throw new ApiError(409)
        if (data.nextCursor) seen.add(data.nextCursor)
        usage.value = data
      } catch (e) {
        if (!lost(e)) {
          usage.value = undefined
          usageError.value = '無法讀取用量，請從第一頁重試。'
        }
      } finally { usageBusy.value = false }
    }
    if (allowed()) {
      ctx.signal.addEventListener('abort', revoke, { once: true })
      onBeforeUnmount(() => {
        ctx.signal.removeEventListener('abort', revoke)
        revoke()
      })
      void analysis.load()
      void budget.load()
      void rules.load()
      void readUsage()
    }

    function form(label: string, children: VNodeChild[], submit: () => void) {
      return h('form', { class: 'stack', onSubmit(e: Event) { e.preventDefault(); submit() } },
        [...children, h('button', { type: 'submit', class: 'primary' }, label)])
    }
    function ruleView({ draft, active }: { draft: Rule; active: Rule }) {
      const rows = candidates.value
      const changed = JSON.stringify(rows) !== JSON.stringify(draft.candidates)
      const canActivate = !changed && draft.version > active.version
      return [
        h('p', '生效版 ' + active.version + ' · 草稿版 ' + draft.version),
        h('details', [h('summary', '檢視生效候選（' + active.candidates.length + '）'),
          ...active.candidates.map(c => h('p', [c.definitionId, ' · 順序 ' + c.priority, c.fallback ? ' · 備援' : '',
            ' · ' + c.dataLevel + ' · ' + c.tokenLimit + ' Token · ' + c.costLimit + ' ' + c.currency + '（億分之一）',
            ' · 工具 ' + (c.tools.join('、') || '無'), ' · 程式庫 ' + (c.repositoryIds.join('、') || '無'),
            ' · 能力 ' + c.capabilities.join('、'), ' · 類型 ' + (c.ticketTypes.join('、') || '不限')])),
        ]),
        form('儲存規則草稿', rulesEditor(role.value, rows, budget.current.value?.data.currency ?? 'USD'), () => {
          if (draft !== rules.current.value?.data.draft) return
          const clean = rows.map(c => ({
            ...c, tools: c.tools.map(s => s.trim()), capabilities: c.capabilities.map(s => s.trim()),
            repositoryIds: c.repositoryIds.map(s => s.trim()), ticketTypes: c.ticketTypes.map(s => s.trim()),
          }))
          if (!definitions(clean) || !unique(clean.map(c => c.priority)) || clean.some(c =>
            !validCurrency(c.currency) || c.repositoryIds.some(id => !uuid.test(id)) ||
            [c.tools, c.capabilities, c.repositoryIds, c.ticketTypes].some(a => a.includes('') || !unique(a)))) {
            rules.message.value = '請核對定義與程式庫 ID、幣別及清單。候選定義和優先順序不可重複。'
            return
          }
          void rules.save('/agent-rules', { method: 'POST', body: {
            role: draft.role, phase: draft.phase, candidates: clean,
          } }, '已儲存草稿，請核對後啟用。')
        }),
        changed && h('p', '切換角色會捨棄未儲存的修改。'),
        button('啟用草稿版 ' + draft.version, () => {
          if (canActivate && draft === rules.current.value?.data.draft &&
              JSON.stringify(candidates.value) === JSON.stringify(draft.candidates))
            void rules.save('/agent-rules/activate', { method: 'POST', body: {
            role: draft.role, phase: draft.phase, version: draft.version,
          } }, '已送出啟用要求，請核對生效版。')
        }, false, !canActivate),
      ]
    }
    return () => {
      if (!allowed()) return h('p', { role: 'alert' }, '無權管理此工作區的 AI 設定。')
      const page = usage.value
      return h('div', { class: 'policy stack' }, [
        h('p', 'AI 停用、缺少可用路由或預算不足時，仍可人工處理工單。'),
        !ctx.workspace.autoTriage && h('p', { class: 'notice' }, '工作區已關閉自動初判，啟用分析政策仍不會派工。'),
        analysis.panel('AI 分析政策', view => {
          const p = policy.value!
          return [
            h('p', '目前版本 ' + view.policyRevision + ' · ' + (view.policy.enabled ? '已啟用' : '已停用')),
            form('儲存分析政策', analysisEditor(p), () => {
              if (view !== analysis.current.value?.data) return
              if (!definitions(p.routes) || !/^(0|[1-9]\d{0,11})(\.\d{1,8})?$/.test(p.costLimit)) {
                analysis.message.value = '定義 ID 必須有效且不重複，費用限非負數，整數最多 12 位、小數最多 8 位。'
                return
              }
              void analysis.save('/analysis-policy', { method: 'PUT', body: p }, '已儲存分析政策。')
            }),
          ]
        }),
        rules.panel('角色派工規則', ruleView, h('fieldset', { class: 'policy-body', disabled: rules.busy.value },
          [rolePicker('規則角色', role.value, v => {
            if (rules.busy.value || role.value === v) return
            role.value = v
            void rules.load()
          })])),
        budget.panel('工作區預算', () => [form('儲存預算', budgetEditor(limits.value!), () => {
          if (!validCurrency(limits.value!.currency)) {
            budget.message.value = '請輸入三碼英文字母幣別。'
            return
          }
          void budget.save('/budget', { method: 'PUT', body: limits.value, expected: 202 }, '預算變更已受理，請核對最新上限。')
        })]),
        h('section', { class: 'ds-panel stack' }, [
          h('h2', 'AI 用量'),
          h('div', { role: 'status' }, usageBusy.value ? '讀取中…' : usageError.value),
          page && (page.items.length ? h('ul', page.items.map(meter)) : h('p', '尚無用量紀錄。')),
          h('div', { class: 'row' }, [
            button('重讀第一頁', () => readUsage(), false, usageBusy.value),
            page?.nextCursor && button('下一頁用量', () => readUsage(page.nextCursor!), false, usageBusy.value),
          ]),
        ]),
      ])
    }
  },
})
