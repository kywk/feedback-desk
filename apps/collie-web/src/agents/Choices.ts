import { h, ref, shallowRef, type VNodeChild } from 'vue'
import type { Schema, Client } from '../api.ts'
import type { Registry } from '../agent-api.ts'

if (typeof document !== 'undefined') void import('./settings.css')

export const jobs = {
  triage: ['pm', '需求分類（PM）'], analysis: ['rd', '技術分析（RD）'],
  repair: ['rd', '程式修復（RD）'], review: ['reviewer', '獨立審查'], verification: ['qa', '驗證（QA）'],
} as const
export type Phase = keyof typeof jobs
export type API = ReturnType<Client['agents']>
export type Grant = Schema['Grant'] & { serviceName?: string, kind?: string }
export type Target = Schema['AgentTarget']
export type Definition = Registry['definitions'][number]
export const change = (update: (v: string) => void) => (e: Event) => update((e.target as HTMLSelectElement).value)
export const details = (title: string, ...children: VNodeChild[]) =>
  h('details', [h('summary', title), ...children])

export function definitionName(d: Definition, data: Registry, grants: Grant[], targets: Target[] = []) {
  const p = data.providers.find(p => p.id === d.providerId)
  const grant = grants.find(g => g.grantId === p?.grantId)
  const target = targets.find(t => t.definitions.some(a => a.definitionId === d.id))
  return [grant?.serviceName, grant?.resourceRef ?? '授權不可用', target?.name, d.role.toUpperCase(), '助手 ' +
    (data.definitions.filter(a => a.providerId === d.providerId && a.role === d.role).indexOf(d) + 1),
    d.capabilities.join('、')].filter(Boolean).join(' · ')
}

export function confirmation() {
  const dialog = ref<HTMLDialogElement>()
  const prompt = shallowRef<{ title: string, body: string, accept: () => void, cancel?: () => void }>()
  function ask(title: string, body: string, accept: () => void) {
    prompt.value = { title, body, accept }
  }
  function approve(title: string, body: string) {
    return new Promise<boolean>(resolve => {
      prompt.value = { title, body, accept: () => resolve(true), cancel: () => resolve(false) }
    })
  }
  function render() {
    const p = prompt.value
    return p && h('dialog', { ref: dialog, 'aria-label': p.title, onClose: () => { p.cancel?.(); prompt.value = undefined },
      onVnodeMounted: () => dialog.value?.showModal() }, [
      h('h3', p.title), h('p', p.body), h('div', { class: 'row' }, [
        h('button', { autofocus: true, onClick: () => dialog.value?.close() }, '取消'),
        h('button', { class: 'primary', onClick: () => { dialog.value?.close(); p.accept() } }, '確認' + p.title),
      ]),
    ])
  }
  return { ask, approve, render }
}
