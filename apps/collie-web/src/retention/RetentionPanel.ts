import { statusNotice } from '../notice.ts'
import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { AccessError } from '../api.ts'
import { retentionApi, uuid, type Item, type Policy, type Preview, type Summary } from './api.ts'
import './panel.css'

const labels = new Map(Object.entries({
  log: '執行紀錄', artifact: '產出檔案', analysis: '分析結果', audit: '稽核紀錄', ticket: '工單',
  'retention.policy': '更新工作區政策', 'retention.organization-policy': '更新組織政策',
  'retention.hold': '變更案件保留', 'retention.preview': '預覽清理', 'retention.execute': '執行清理',
  'retention.scheduled': '定期清理', 'retention.purge': '清理項目',
}))
const id = (value: string) => uuid.test(value) ? value : '—'
const time = (value: string) => new Date(value).toLocaleString('zh-TW', { timeZone: 'Asia/Taipei' })
const bytes = (n: number) => Number(n).toLocaleString('zh-TW') + ' 位元組'
const schedule = (enabled: boolean) => enabled ? '允許定期清理' : '定期清理關閉'

function items(title: string, list: Item[]) {
  return [
    h('h3', title + '（' + list.length + ' 筆）'),
    h('ul', { class: 'records' }, list.map(item => h('li', [
      h('strong', [labels.get(item.category) ?? '其他', ' · ', bytes(item.bytes)]),
      h('small', '項目 ' + id(item.id)), h('small', '工單 ' + id(item.caseId)),
    ]))),
  ]
}

export default defineComponent({
  props: { workspaceId: { type: String, required: true }, token: { type: String, required: true } },
  emits: { denied: (status: number) => true },
  setup(props, { emit }) {
    const summary = shallowRef<Summary>()
    const preview = shallowRef<Preview>()
    const cleaned = shallowRef<Item[]>()
    const busy = ref(false)
    const message = ref('')
    const dialog = ref<HTMLDialogElement>()
    const opened = ref(false)
    let controller: AbortController | undefined
    let timer: ReturnType<typeof setTimeout> | undefined

    function discard() {
      clearTimeout(timer)
      dialog.value?.close()
      preview.value = undefined
    }

    function reset() {
      controller?.abort()
      discard()
      summary.value = cleaned.value = undefined
      message.value = ''
      busy.value = false
    }

    async function run(job: (api: ReturnType<typeof retentionApi>) => Promise<void>) {
      if (busy.value || !opened.value || !props.token || !props.workspaceId) return
      discard()
      cleaned.value = undefined
      message.value = ''
      busy.value = true
      const current = controller = new AbortController()
      try {
        await job(retentionApi(props.workspaceId, props.token, current.signal))
      } catch (error) {
        if (current.signal.aborted) return
        const status = error instanceof AccessError ? error.status : 0
        if ([401, 403, 404].includes(status)) {
          reset()
          message.value = '登入或權限已變更，請重新確認。'
          emit('denied', status)
          return
        }
        message.value += ({
          400: '請檢查輸入格式。',
          409: '資料已變更或預覽已失效，請重新整理後再預覽。',
          503: '保存服務暫時無法使用，請稍後重新整理。',
        }[status] ?? '無法確認最新狀態，請重新整理並核對稽核紀錄。')
      } finally {
        if (!current.signal.aborted) busy.value = false
      }
    }

    function refresh() {
      run(async api => {
        summary.value = undefined
        summary.value = await api('')
      })
    }
    watch(() => [props.workspaceId, props.token], () => {
      reset()
      if (opened.value) refresh()
    }, { flush: 'sync' })
    onBeforeUnmount(reset)

    function save(action: 'policy' | 'organization-policy' | 'hold', body: object) {
      run(async api => {
        if ((await api(action, body)).ok !== true) throw new Error()
        message.value = '已儲存。'
        summary.value = undefined
        summary.value = await api('')
      })
    }

    function prepare() {
      run(async api => {
        const result = await api('preview', {})
        const delay = Date.parse(result.expiresAt) - Date.now()
        if (!(delay > 0)) throw new AccessError(409)
        if (!result.previewId || !result.items.every(item => item.category === 'log' &&
          uuid.test(item.id) && uuid.test(item.caseId) && Number.isSafeInteger(item.bytes))) throw new Error()
        preview.value = result
        timer = setTimeout(() => {
          discard()
          message.value = '預覽已過期，請重新預覽。'
        }, Math.min(delay, 300000))
      })
    }

    function execute() {
      const plan = preview.value
      if (!dialog.value?.open || !plan?.items.length) return
      run(async api => {
        if (Date.parse(plan.expiresAt) <= Date.now()) throw new AccessError(409)
        cleaned.value = (await api('execute', { previewId: plan.previewId })).items
        message.value = '清理完成。'
        summary.value = undefined
        summary.value = await api('')
      })
    }

    function button(label: string, onClick: () => void, style = '') {
      return h('button', { type: 'button', disabled: busy.value, class: style, onClick }, label)
    }

    function editor(policy: Policy, org = false) {
      const scope = org ? '組織' : '工作區'
      return h('form', { class: 'source-form-section source-form-grid', key: scope, onSubmit(event: SubmitEvent) {
        event.preventDefault()
        const data = new FormData(event.currentTarget as HTMLFormElement)
        save(org ? 'organization-policy' : 'policy', {
          category: 'log', days: Number(data.get('days')), enabled: data.get('enabled') === 'yes',
        })
      } }, [
        h('label', [scope + '保存天數', h('input', {
          type: 'number', name: 'days', required: true, min: 1, max: 3650, value: policy.days,
        })]),
        h('label', [scope + '定期清理', h('select', { name: 'enabled', value: policy.enabled ? 'yes' : 'no' }, [
          h('option', { value: 'no' }, '關閉'), h('option', { value: 'yes' }, '允許'),
        ])]),
        h('button', { class: 'primary', disabled: busy.value }, '儲存' + scope + '政策'),
      ])
    }

    function content(data: Summary) {
      const log = data.categories.find(c => c.category === 'log' && c.cleanable)
      const org = data.organizationPolicy
      const plan = preview.value
      return [
        h('div', { class: 'usage' }, data.categories.map(c => h('article', { class: 'source-form-section', key: c.category }, [
          h('strong', labels.get(c.category) ?? '其他'),
          h('p', Number(c.count) + ' 筆 · ' + bytes(c.bytes)),
          h('small', (c.days === null ? '長期保存' : '保存 ' + Number(c.days) + ' 天') +
            ' · ' + (c.cleanable ? schedule(c.enabled) : '僅統計')),
        ]))),
        h('h3', '執行紀錄保存政策'),
        h('p', '目前採用' + (data.workspaceOverride ? '工作區設定' : '組織預設值') +
          '。工作區設定優先，組織預設值適用於所有未自訂的工作區。定期清理還需啟用伺服器排程。'),
        data.canManageOrganization === true && log ? editor(org, true)
          : h('p', '組織預設值為 ' + Number(org.days) + ' 天，' + schedule(org.enabled) + '。'),
        log && editor(log),
        h('h3', '案件保留'),
        h('form', { class: 'source-form-section source-form-grid', onSubmit(event: SubmitEvent) {
          event.preventDefault()
          const caseId = String(new FormData(event.currentTarget as HTMLFormElement).get('caseId')).toLowerCase()
          save('hold', { caseId, held: true })
        } }, [
          h('label', ['工單 UUID', h('input', { name: 'caseId', required: true, pattern: uuid.source, autocomplete: 'off' })]),
          h('button', { disabled: busy.value }, '保留案件'),
        ]),
        ...data.holds.map(caseId => h('div', { class: 'row' }, [
          h('span', id(caseId)), button('解除保留', () => save('hold', { caseId, held: false })),
        ])),
        !data.holds.length && h('p', '目前沒有保留案件。'),
        h('h3', '手動清理'),
        h('p', '僅清理已結案且符合期限的失敗或取消執行輸出。保留案件會略過。每批最多 500 筆，清理後可再次預覽。關閉定期清理後仍可手動清理。'),
        log && h('div', { class: 'row' }, [button('預覽清理', prepare)]),
        plan && [
          ...items('預計清理', plan.items),
          !plan.items.length && h('p', '目前沒有可清理的項目。'),
          h('p', '有效期限（台灣時間）' + time(plan.expiresAt)),
          h('div', { class: 'row' }, [
            button('取消預覽', discard),
            plan.items.length > 0 && button('清理所列項目', () => dialog.value?.showModal(), 'danger'),
          ]),
          h('dialog', { ref: dialog, 'aria-label': '確認清理' }, [
            h('h2', '確定要清理這 ' + plan.items.length + ' 筆執行紀錄嗎？'),
            h('p', '清理後無法復原。請確認已核對預覽清單。'),
            h('div', { class: 'row' }, [button('返回清單', () => dialog.value?.close()), button('確認清理', execute, 'danger')]),
          ]),
        ],
        h('h3', '清理稽核（最近 100 筆，台灣時間）'),
        data.audit.length ? h('ul', { class: 'records' }, data.audit.map(entry => h('li', [
          h('strong', labels.get(entry.action) ?? '保存操作'), h('p', time(entry.at)),
          h('small', '操作者 ' + id(entry.actorId)), h('small', '對象 ' + id(entry.target)),
        ]))) : h('p', '尚無稽核紀錄。'),
      ]
    }

    return () => h('details', { class: 'retention panel', onToggle(event: Event) {
      opened.value = (event.target as HTMLDetailsElement).open
      if (opened.value) refresh()
      else reset()
    } }, [
      h('summary', '資料保存與清理'),
      opened.value && h('section', { class: 'sources-shell' }, [
        h('div', { class: 'row heading' }, [h('h2', '工作區用量'), button('重新整理用量', refresh)]),
        statusNotice(busy.value ? '處理中…' : message.value),
        cleaned.value && items('實際清理', cleaned.value),
        summary.value && content(summary.value),
      ]),
    ])
  },
})
