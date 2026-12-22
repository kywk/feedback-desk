import { h, shallowRef } from 'vue'
import type { Client, Detail } from './api.ts'
import { field, form, select, submissionKey, value, type useTask } from './forms.ts'
import { states, uuid7, type Change, type Check } from './resolution-api.ts'

function lines(data: FormData, name: string) {
  return [...new Set(value(data, name).split('\n').map(line => line.trim()).filter(Boolean))]
}

export function useResolution(client: Client, workspace: string, task: ReturnType<typeof useTask>) {
  const { busy, run, message, active } = task
  const snapshot = shallowRef<Awaited<ReturnType<Client['resolution']>>>()
  const reset = () => { snapshot.value = undefined }
  const key = submissionKey()

  async function read(tid: string) {
    reset()
    const current = await client.resolution(workspace, tid)
    if (active()) snapshot.value = current
  }

  function render(ticket: Detail, canPost: boolean) {
    const current = snapshot.value
    const tid = ticket.ticketId
    const writable = canPost && ticket.control === 'active' && ticket.status &&
      !['closed', 'cancelled'].includes(ticket.status)
    function send(operation: Change) {
      if (!current || snapshot.value !== current || !writable) return
      run(async () => {
        reset()
        const token = key(tid, current.tag, operation)
        message.value = '請先查工單收據，避免重複送出。'
        const receipt = await client.resolveTicket(workspace, tid, current.tag, operation, token)
        message.value = '操作 ' + receipt.operationId + ' · ' + receipt.state + '，請查收據確認結果。'
        if (active()) await read(tid)
      })
    }
    const button = (label: string, click: () => void) =>
      h('button', { type: 'button', disabled: busy.value, onClick: click }, label)

    function checkView(check: Check) {
      const { planId, environmentId, state, deploymentDigest, evidenceDigest } = check
      const pair = { planId, environmentId }
      const verify = (mode: 'inspect' | 'whippet') => send({ path: 'verifications', body: { ...pair, mode } })
      const testable = writable && deploymentDigest && ['deployed', 'failed', 'inconclusive'].includes(state)
      return h('section', { class: 'source-form-section', key: planId + environmentId, 'aria-label': '方案 ' + planId + ' 環境 ' + environmentId }, [
        h('h4', [h('span', { class: 'badge badge-' + (state === 'passed' ? 'ok' : state === 'failed' ? 'danger' : 'neutral') }, states[state])]), h('p', '方案 ' + planId), h('p', '環境 ' + environmentId),
        writable && state !== 'verifying' && button('查證部署', () => verify('inspect')),
        testable && button('啟動 Whippet 實測', () => verify('whippet')),
        testable && deploymentDigest && h('details', [
          h('summary', '登錄人工實測（限未設定 Whippet）'),
          form(busy.value, data => {
            const coverage = lines(data, 'coverage')
            const result = value(data, 'result')
            if (!coverage.length || (result !== 'passed' && result !== 'failed' && result !== 'inconclusive'))
              return message.value = '請填寫實測範圍與結果。'
            send({ path: 'verifications', body: { ...pair, mode: 'manual', manual: {
              deploymentDigest, executedAt: new Date(value(data, 'executedAt')).toISOString(),
              coverage, proofId: value(data, 'proofId'), result,
            } } })
          }, [
            field('實測時間（本地時間）', 'executedAt', { type: 'datetime-local', step: 1 }),
            field('實測範圍（每行一項）', 'coverage', {}, true),
            field('佐證 ID', 'proofId', { pattern: uuid7.source, placeholder: 'UUID v7' }),
            select('實測結果', 'result', [['', '請選擇'], ['passed', '通過'], ['failed', '失敗'],
              ['inconclusive', '無法判定']], { required: true }),
            h('button', '送出人工實測'),
          ]),
        ]),
        writable && state === 'passed' && evidenceDigest && form(busy.value, data => {
          const summary = value(data, 'summary')
          const version = value(data, 'version')
          const steps = lines(data, 'steps')
          if (!summary || !version || !steps.length) return message.value = '請填寫摘要、版本與驗收步驟。'
          send({ path: 'invitations', body: { ...pair, evidenceDigest, summary, version, steps } })
        }, [
          h('p', '只填寫核准公開給本單報案人的內容，請勿包含內部參照或其他工單資訊。'),
          field('公開修復摘要', 'summary', {}, true), field('公開版本', 'version'),
          field('驗收步驟（每行一步）', 'steps', {}, true), h('button', { class: 'primary' }, '請求本單驗收'),
        ]),
      ])
    }

    return h('div', [
      button(current ? '更新案例與驗證' : '查看案例與驗證', () => run(() => read(tid))),
      current && h('section', { class: 'sources-shell', key: current.tag }, [
        h('h3', '共用案例'),
        h('p', writable ? '只列出可見工單。操作時會重新確認權限。' : '目前工單僅供查閱。'),
        ...current.item.cases.map(({ caseId, ticketIds }) => {
          const linked = ticketIds.includes(tid)
          return h('article', { class: 'source-form-section', key: caseId, 'aria-label': '案例 ' + caseId }, [
            h('strong', '案例 ' + caseId), h('p', '可見工單 ' + ticketIds.join('、')),
            writable && button(linked ? '解除本單關聯' : '確認關聯本單', () =>
              send({ path: 'case-links', body: { action: linked ? 'release' : 'confirm', caseId } })),
          ])
        }),
        writable && form(busy.value, data => {
          const title = value(data, 'title')
          if (!title) return message.value = '請填寫案例名稱。'
          send({ path: 'case-links', body: { action: 'create', title } })
        }, [field('案例名稱', 'title'), h('button', '建立案例並關聯本單')]),
        h('h3', '部署驗證'),
        !current.item.checks.length && h('p', '目前沒有可用的方案與環境。'),
        ...current.item.checks.map(checkView),
      ]),
    ])
  }
  return { reset, render }
}
