import { defineComponent, h, ref, shallowRef } from 'vue'
import { AccessError, type Client, type Schema } from '../api.ts'
import type { TicketCandidate } from '../agent-api.ts'
import { select, submissionKey, useTask } from '../forms.ts'
import { change, jobs, type Phase } from './Choices.ts'

type Props = { client: Client, id: string, ticketId: string, version: string, denied: (status: number) => void }

export function verifyChoices(tag: string, version: string) {
  if (tag !== JSON.stringify(version) && tag !== version) throw new AccessError(412)
}

export function ticketChoice(c: TicketCandidate): Schema['AgentChoice'] {
  const { role, phase } = c
  if (!phase || (role !== 'pm' && role !== 'rd' && role !== 'reviewer' && role !== 'qa') || !Number.isSafeInteger(c.policyVersion) ||
      c.policyVersion < 1 || !c.definitionId || !['consultation','execution'].includes(c.mode)) throw new AccessError(422)
  return { role, phase, policyVersion: c.policyVersion, definitionId: c.definitionId }
}

const Picker = defineComponent(({ client, id, ticketId, version, denied }: Props) => {
  const api = client.agents(id)
  const key = submissionKey()
  const { busy, run, notice, message } = useTask(denied)
  const options = shallowRef<TicketCandidate[]>([])
  const selected = ref('')
  let tag = ''
  function load() {
    run(async () => {
      selected.value = ''
      options.value = []
      const result = await api.choices(ticketId)
      verifyChoices(result.tag, version)
      tag = result.tag
      result.item.items.forEach(ticketChoice)
      options.value = result.item.items
      if (!options.value.length) message.value = '無符合條件的助手，請工作區管理員確認生效規則或改由人工處理。'
    })
  }
  function choose() {
    run(async () => {
      const candidate = options.value.find(c => c.definitionId === selected.value)
      if (!candidate) throw new AccessError(422)
      const input = ticketChoice(candidate)
      message.value = '指定未完成，請確認派工權限、配對與在途任務後重讀工單。'
      const decision = await api.choose(ticketId, input, tag, key(ticketId, input, tag))
      options.value = []
      message.value = '已指定助手，請重新整理工單。' + (decision.mode === 'consultation' ? '諮詢回覆是草稿，待人工確認。' : '')
    })
  }
  return () => h('div', { class: 'ai-selection' }, [
    h('button', { type: 'button', disabled: busy.value, onClick: load }, '指定 AI 助手'),
    notice(),
    !!options.value.length && h('div', { class: 'row' }, [
      select('生效規則內的助手', 'assistant', [['', '請選擇'], ...options.value.map(c => [c.definitionId,
        [c.name, jobs[c.phase as Phase]?.[1] ?? c.role, ({ basic: '基本', deep: '深入', development: '開發' } as Record<string,string>)[c.dataLevel] ?? c.dataLevel, c.mode === 'consultation' ? '諮詢草稿' : '執行'].join(' · ')])],
        { disabled: busy.value, value: selected.value, onChange: change(v => { selected.value = v }) }),
      h('button', { type: 'button', disabled: busy.value || !selected.value, onClick: choose }, '確認指定'),
    ]),
  ])
}, { props: ['client','id','ticketId','version','denied'] })

export const AgentSelection = defineComponent((props: Props) =>
  () => h(Picker, { ...props, key: [props.id, props.ticketId, props.version].join('/') }),
{ props: ['client','id','ticketId','version','denied'] })
