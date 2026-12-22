import { h, type VNode, type VNodeChild } from 'vue'
import { field as renderField, select as renderSelect } from '../forms.ts'
import type { Client } from '../api.ts'

export interface Editor {
  api: ReturnType<Client['agents']>
  key: (...parts: unknown[]) => string
  button: (label: string, onClick: () => void) => VNode
  editor: (label: string, submit: (data: FormData) => Promise<unknown>, children: VNodeChild[]) => VNode
  rowKey: (row: object) => string | undefined
}

// Initialize once so adding or removing rows preserves unsaved native form values.
function initial(attrs: Record<string, unknown>) {
  const { value, ...rest } = attrs
  if (value === undefined) return rest
  return { ...rest, onVnodeMounted(node: VNode) { (node.el as HTMLInputElement).value = String(value) } }
}
export const field = (label: string, name: string, attrs = {}, multiline = false) =>
  renderField(label, name, initial(attrs), multiline)
export const select = (label: string, name: string, choices: string[][], attrs = {}) =>
  renderSelect(label, name, choices, initial(attrs))

export const options = (...names: string[]) => names.map(n => [n, n])
export const enabled = (name: string, initial = false) => select('狀態', name, [['0', '停用'], ['1', '啟用']], { value: initial ? '1' : '0' })
export const number = (label: string, name: string, initial: number, min = 1, max = Number.MAX_SAFE_INTEGER) =>
  field(label, name, { type: 'number', value: initial, min, max })
export const group = (...items: VNodeChild[]) => h('div', { class: 'agent-grid' }, items)
export const uuid = { pattern: '[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}', placeholder: 'UUIDv7' }
export const list = (label: string, name: string, values: string[]) =>
  field(label, name, { required: false, value: values.join('\n'), rows: 2, placeholder: '每行一項' }, true)
