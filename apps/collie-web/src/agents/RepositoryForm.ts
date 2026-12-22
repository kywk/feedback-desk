import { h, ref, shallowRef } from 'vue'
import type { Registry, Repository } from '../agent-api.ts'
import type { Schema } from '../api.ts'

import { field, select, group, options, number, list, type Editor } from './fields.ts'
import { repositoryInput } from './inputs.ts'

function multi(title: string, name: string, selected: string[], choices: string[][]) {
  const options = [...choices, ...selected.filter(v => !choices.some(([id]) => id === v)).map(v => [v, '原有項目（目前不可見）'])]
  return h('fieldset', [h('legend', title), ...options.map(([id, label]) =>
    h('label', { class: 'check', key: id }, [h('input', { name, type: 'checkbox', value: id, checked: selected.includes(id) }), label]))])
}

const blank = (): Repository['config'] => ({
  name: '', mode: 'remote', locator: '', baseBranch: 'main', purpose: '', stack: [], dependencies: [], rules: [],
})

export function useRepositoryForm(ctx: Editor, run: (job: () => Promise<void>) => void) {
  const { api, editor, button, key, rowKey } = ctx
  const editing = shallowRef<Awaited<ReturnType<typeof api.repository>>>()
  const mode = ref('remote')
  const rules = ref<Repository['config']['rules']>([])
  function edit(current?: typeof editing.value) {
    editing.value = current
    mode.value = current?.item.config.mode ?? 'remote'
    rules.value = current?.item.config.rules ?? []
  }

  function repositoryForm(rows: Repository[], grants: Schema['Grant'][], instances: Registry['instances'], sources: Schema['SourceSummary'][]) {
    const current = editing.value
    const c = current?.item.config ?? blank()
    return [
      ...rows.map(r => h('div', { class: 'row' }, [h('strong', r.config.name + ' · v' + r.ruleVersion),
        h('small', r.repositoryId), button('編輯規則', () => run(async () => edit(await api.repository(r.repositoryId))))])),
      h('h3', current ? '編輯 ' + c.name + ' · v' + current.item.ruleVersion : '新增程式庫'),
      current && button('取消編輯', () => edit()),
      h('div', { key: current?.tag + ':' + current?.item.repositoryId }, [editor(current ? '發布新版規則' : '登記程式庫', f => {
        const config = repositoryInput(f, mode.value, rules.value)
        return current ? api.replace(current.item.repositoryId, config, current.tag) : api.create(config, key('repo', config))
      }, [
        group(field('名稱', 'name', { value: c.name }),
          select('管理方式', 'mode', [['remote', 'HTTPS／SSH'], ['local', '核准本機目錄'], ['external', '外部實例']],
            { value: mode.value, onChange: (e: Event) => { mode.value = (e.target as HTMLSelectElement).value } }),
          field('位置', 'locator', { value: c.locator, placeholder: '不得包含帳密或查詢參數' }),
          mode.value === 'remote' && select('程式庫授權', 'grantId', [['','請選擇'], ...grants.filter(g => g.actions.includes('read')).map(g => [g.grantId,g.resourceRef])], { required: true, value: c.grantId }),
          mode.value === 'external' && select('配對實例', 'instanceId', [['','請選擇'], ...instances.filter(i => i.state === 'paired').map(i => [i.id,i.instanceName])], { required: true, value: c.instanceId }),
          field('基底分支', 'baseBranch', { value: c.baseBranch }), field('用途', 'purpose', { value: c.purpose })),
        group(list('技術', 'stack', c.stack), multi('相依程式庫', 'dependencies', c.dependencies, rows.filter(r => r.repositoryId !== current?.item.repositoryId).map(r => [r.repositoryId,r.config.name]))),
        h('p', '請至少新增一條規則，發布時全量替換。拒絕優先，未明確允許即拒絕。來源、模組、關鍵字留空表示不限。'),
        ...rules.value.map((r, i) => h('article', { key: rowKey(r) }, [
          group(select('動作', 'action' + i, options('read', 'search', 'modify', 'command', 'test', 'commit', 'mr'), { value: r.action }),
            select('效果', 'effect' + i, [['deny', '拒絕'], ['allow', '允許']], { value: r.effect }),
            field('相對路徑', 'path' + i, { value: r.pathPattern, placeholder: 'src/**' }), number('風險下限', 'risk' + i, r.riskFloor, 0, 4)),
          group(multi('來源', 'sources' + i, r.sources, sources.map(s => [s.connectionId,s.name])), list('模組', 'modules' + i, r.modules), list('關鍵字', 'keywords' + i, r.keywords)),
          button('移除規則', () => rules.value.splice(i, 1)),
        ])),
        button('新增規則', () => rules.value.push({ action: 'read', effect: 'deny', pathPattern: '', riskFloor: 0, sources: [], modules: [], keywords: [] })),
      ])]),
    ]
  }

  return { edit, repositoryForm }
}
