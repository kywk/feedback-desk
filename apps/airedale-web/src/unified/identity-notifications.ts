import { h, ref, shallowRef } from 'vue'
import type { operations } from '@airedale/airedale-client/unified'
import { id, uuid, type WorkspaceRequest } from './api.ts'
import { button, field } from './controls.ts'
import { copy, states } from '../locales/identity-notifications.ts'
import { common } from '../locales/common.ts'
import type { Text } from '../locale.ts'

type Subscription = operations['readSubscription']['responses'][200]['content']['application/json']
type Notifications = operations['listNotifications']['responses'][200]['content']['application/json']
type Run = (action: () => Promise<Text | void>, refresh?: () => Promise<void>) => void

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
    return () => copy.subscribed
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
    return () => copy.replayed
  }

  async function revoke() {
    if (!confirming.value || !subscription.value?.enabled || !subscriptionTag) return
    const match = subscriptionTag
    clear()
    await send('/subscriptions/' + id(lookup.value), { method: 'DELETE', expected: 202, match })
    await read()
    return () => copy.unsubscribed
  }

  function render() {
    const sub = subscription.value, events = page.value
    return h('section', { class: 'ds-panel stack' }, [
      h('h2', copy.title),
      field(copy.endpointId, endpoint.value, v => { endpoint.value = v.trim().toLowerCase() }),
      button(copy.create, () => run(create), true, !uuid.test(endpoint.value)),
      field(copy.id, lookup.value, v => { clear(); lookup.value = v.trim().toLowerCase() }),
      button(copy.find, () => run(read), false, !uuid.test(lookup.value)),
      sub && h('div', { class: 'stack' }, [
        h('p', (sub.enabled ? common.enabled : common.revoked) + copy.endpoint(sub.endpointRef)),
        sub.enabled && h('div', { class: 'row' }, [
          button(copy.list, () => run(() => list())),
          subscriptionTag && (confirming.value ? [
            button(copy.confirmRevoke, () => run(revoke, read)),
            button(common.cancel, () => { confirming.value = false }),
          ] : button(copy.revoke, () => { confirming.value = true })),
        ]),
      ]),
      events && h('div', { class: 'stack' }, [
        !events.items.length && h('p', copy.empty),
        listTag && events.items.some(e => e.state === 'quarantined') &&
          field(copy.reason, reason.value, v => { reason.value = v }),
        ...events.items.map(e => h('div', { key: e.eventId, class: 'stack' }, [
          h('span', states[e.state] + copy.attempts(e.attempts, e.eventId)),
          e.state === 'quarantined' && listTag && button(copy.replay, () => run(() => replay(e.eventId), list),
            false, !reason.value.trim()),
        ])),
        events.nextCursor && button(copy.next, () => run(() => list(events.nextCursor))),
      ]),
    ])
  }
  return { render, clear }
}
