import { h, ref } from 'vue'
import type { Registry } from '../agent-api.ts'
import { value } from '../forms.ts'
import { field, select, group, options, number, uuid, type Editor } from './fields.ts'
import { definitionInput } from './inputs.ts'

export function useAgentRegistry(ctx: Editor, pair: (f: FormData) => Promise<void>,
  revoke: (instance: Registry['instances'][number]) => void) {
  const { api, editor, button, key } = ctx
  const role = ref('pm')
  return function agents(data: Registry) {
    const external = data.definitions.filter(d => data.providers.some(p =>
      p.enabled && p.kind === 'external' && p.id === d.providerId))
    return [
      h('h3', '提供者'), h('p', '使用既有 invoke 授權，不輸入連線金鑰。'),
      editor('登記提供者', f => {
        const input = { grantId: value(f, 'grantId'), protocol: value(f, 'protocol') }
        return api.provider(input, key('provider', input))
      }, [group(field('授權 ID', 'grantId', uuid),
        select('協定', 'protocol', options('responses', 'chat_completions', 'mcp', 'bridge', 'a2a_1.0')))]),
      ...data.providers.map(p => h('small', [p.protocol, p.kind, p.enabled ? '啟用' : '停用', p.id, '授權 ' + p.grantId].join(' · '))),
      h('h3', '角色定義'),
      editor('建立角色定義', f => {
        const input = definitionInput(f, role.value)
        return api.define(input, key('define', input))
      }, [
        group(select('角色', 'role', options('pm', 'rd', 'reviewer', 'qa'), { value: role.value,
          onChange: (e: Event) => { role.value = (e.target as HTMLSelectElement).value } }),
        select('提供者', 'providerId', data.providers.filter(p => p.enabled).map(p => [p.id, p.protocol + ' · ' + p.id]), { required: true }),
        number('同角色指引版本', 'revision', 1, 1, 2147483647)),
        h('p', role.value === 'pm' ? '必要能力 · text' : '必要能力 · text、read'),
        h('div', { class: 'row' }, ['image', 'structured', 'search', 'command', 'test',
          ...(role.value === 'pm' ? ['read'] : role.value === 'rd' ? ['modify', 'commit', 'mr'] : [])]
          .map(a => h('label', { class: 'check', key: a }, [h('input', { type: 'checkbox', name: 'ability', value: a }), a]))),
      ]),
      ...data.definitions.map(d => h('small', [d.role, d.id, '提供者 ' + d.providerId, '指引 v' + d.instructionRevision, d.capabilities.join('、')].join(' · '))),
      h('h3', '外部實例'),
      external.length ? editor('建立實例並發碼', pair, [group(select('外部角色', 'definition', external.map(d => [d.id, d.role + ' · ' + d.id])),
        field('實例名稱', 'instanceName', { pattern: '[a-zA-Z0-9][a-zA-Z0-9._\\-]{0,62}' }),
        number('並行數', 'concurrency', 1, 1, 2147483647))]) : h('p', '先建立 MCP 或 Bridge 角色才能配對。'),
      ...data.instances.map(i => h('article', { key: i.id }, [
        h('strong', i.instanceName + ' · ' + i.state + ' · v' + i.version),
        h('p', i.id + ' · 並行 ' + i.concurrency + ' · 最近連線 ' + (i.lastSeenAt || '無')),
        h('small', '定義 ' + i.definitionId),
        i.state !== 'revoked' && button('撤銷實例', () => revoke(i)),
      ])),
    ]
  }
}
