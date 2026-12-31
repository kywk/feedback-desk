import { h, ref, shallowRef } from 'vue'
import type { operations } from '@airedale/airedale-client/unified'
import { id, uuid, type WorkspaceRequest } from './api.ts'
import { button, field } from './controls.ts'

type Subscription = operations['readSubscription']['responses'][200]['content']['application/json']
type Notifications = operations['listNotifications']['responses'][200]['content']['application/json']
type Run = (action: () => Promise<string | void>, refresh?: () => Promise<void>) => void
const states = { pending: '等待傳送', delivered: '已送達', quarantined: '已隔離' }

export function notifications(send: WorkspaceRequest, run: Run) {
  const endpoint = ref('')
  const lookup = ref('')
  const subscription = shallowRef<Subscription>()
  const page = shallowRef<Notifications>()
  const reason = ref('')
  const confirming = ref(false)
  let subscriptionTag = '', listTag = ''
  let pending: { endpointRef: string; key: string } | undefined

  function clear() {
    subscription.value = page.value = undefined
    subscriptionTag = listTag = reason.value = ''
    confirming.value = false
  }

  async function read() {
    clear()
    const sid = id(lookup.value)
    const { data, etag } = await send<Subscription>('/subscriptions/' + sid)
    if (data.subscriptionId !== sid) throw new Error()
    subscription.value = data
    subscriptionTag = etag
  }

  async function create() {
    const endpointRef = id(endpoint.value)
    if (pending?.endpointRef !== endpointRef) pending = { endpointRef, key: crypto.randomUUID() }
    const { data } = await send<Subscription>('/subscriptions', {
      method: 'POST', expected: 202, body: { endpointRef }, key: pending.key,
    })
    if (data.endpointRef !== endpointRef) throw new Error()
    lookup.value = id(data.subscriptionId)
    pending = undefined
    endpoint.value = ''
    await read()
    return '訂閱已受理，請保存訂閱 ID 以供日後查詢。'
  }

  async function list(cursor?: string) {
    page.value = undefined
    reason.value = listTag = ''
    const path = '/subscriptions/' + id(lookup.value) + '/notifications'
    const { data, etag } = await send<Notifications>(path + (cursor ? '?' + new URLSearchParams({ cursor }) : ''))
    page.value = data
    listTag = etag
  }

  async function replay(eventId: string) {
    if (!listTag || !reason.value.trim() || !subscription.value?.enabled ||
      !page.value?.items.some(item => item.eventId === eventId && item.state === 'quarantined')) return
    const path = '/subscriptions/' + id(lookup.value) + '/notifications/' + id(eventId) + '/replay'
    const match = listTag, body = { reason: reason.value.trim() }
    page.value = undefined
    reason.value = ''
    await send(path, { method: 'POST', body, match, expected: 202 })
    await list()
    return '重送已受理，請重新查詢確認送達狀態。'
  }

  async function revoke() {
    if (!confirming.value || !subscription.value?.enabled || !subscriptionTag) return
    const match = subscriptionTag
    clear()
    await send('/subscriptions/' + id(lookup.value), { method: 'DELETE', expected: 202, match })
    await read()
    return '撤銷訂閱已受理。'
  }

  function render() {
    const sub = subscription.value, events = page.value
    return h('section', { class: 'ds-panel stack' }, [
      h('h2', '我的通知訂閱'),
      field('已核准並驗證的端點 ID', endpoint.value, v => { endpoint.value = v.trim().toLowerCase() }),
      button('建立訂閱', () => run(create), true, !uuid.test(endpoint.value)),
      field('訂閱 ID', lookup.value, v => { clear(); lookup.value = v.trim().toLowerCase() }),
      button('查詢訂閱', () => run(read), false, !uuid.test(lookup.value)),
      sub && h('div', { class: 'stack' }, [
        h('p', (sub.enabled ? '已啟用' : '已撤銷') + ' · 端點 ' + sub.endpointRef),
        sub.enabled && h('div', { class: 'row' }, [
          button('查詢通知', () => run(() => list())),
          subscriptionTag && (confirming.value ? [
            button('確認撤銷訂閱', () => run(revoke, read)),
            button('取消', () => { confirming.value = false }),
          ] : button('撤銷訂閱', () => { confirming.value = true })),
        ]),
      ]),
      events && h('div', { class: 'stack' }, [
        !events.items.length && h('p', '目前沒有通知。'),
        listTag && events.items.some(e => e.state === 'quarantined') &&
          field('重送原因', reason.value, v => { reason.value = v }),
        ...events.items.map(e => h('div', { key: e.eventId, class: 'stack' }, [
          h('span', states[e.state] + ' · 已嘗試 ' + e.attempts + ' 次 · ' + e.eventId),
          e.state === 'quarantined' && listTag && button('重送通知', () => run(() => replay(e.eventId), list),
            false, !reason.value.trim()),
        ])),
        events.nextCursor && button('下一頁通知', () => run(() => list(events.nextCursor))),
      ]),
    ])
  }
  return { render, clear }
}
