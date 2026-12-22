import { defineComponent, h } from 'vue'
import type { Schema } from './api.ts'
import { field, form } from './forms.ts'
import { SourceSettings } from './sources.ts'
import { AgentSettings } from './agent-settings.ts'
import { icon } from './icons.ts'
import { useTicketSession, type Props } from './workbench/session.ts'
import { useTicketList } from './workbench/TicketList.ts'
import { conversation } from './workbench/TicketDetail.ts'

export type { WorkbenchSection } from './workbench/session.ts'
export { columnOf } from './workbench/board-rules.ts'
export { supplementBlock } from './workbench/permissions.ts'

const missing: Record<string, string> = {
  credentials: '憑證', grants: '連線授權', members: '成員', sources: '來源', repositories: '程式庫',
  agents: '代理程式', verification: '身分驗證', ai: 'AI', repository_read: '程式庫讀取權',
  repository_write: '程式庫寫入權', git_push: '推送權', merge_request: '合併請求權',
}
type Board = Schema['Workbench']
export function readiness(space: Props['space'], info?: Board) {
  const gaps = [...new Set([...space.missing, ...(info?.missing ?? [])])]
  if (!info && !gaps.length) return null
  return h('aside', { class: 'readiness-bar' }, [
    h('span', { class: 'readiness-dot ' + (info?.aiConfigured ? 'dot-ok' : 'dot-warn'), 'aria-hidden': 'true' }),
    info && h('strong', info.aiConfigured ? 'AI 調度已就緒' : '未設定 AI，維持人工處理'),
    h('span', { class: 'readiness-meta' }, gaps.length ? '尚缺 ' + gaps.map(k => missing[k] ?? k).join('、') : '目前無設定缺項'),
  ])
}

export const Workbench = defineComponent((props: Props) => {
  const { queue, inspector, board, detail, page, busy, notice, run, message, activeSection, manager, mayReport,
    reporting, managing, start, report, action, viewMode, client, id, space } = useTicketSession(props)
  const list = useTicketList(queue)

  return () => {
    const info = board.value
    const currentSection = activeSection.value

    return h('div', { class: 'workbench-root' }, [
      readiness(space, info),
      notice(),

      currentSection === 'sources' && manager
        ? h(SourceSettings, {
            client,
            id,
            denied: props.denied,
            close: () => {
              managing.value = false
              props.onSelectSection?.('tickets')
              run(start)
            },
          })
        : currentSection === 'agents'
          ? (info && manager
              ? h(AgentSettings, { client, id, denied: props.denied })
              : h('section', { class: 'panel' }, [h('p', '僅工作區管理員可檢視與調整 AI 代理與政策設定。')]))
          : reporting.value
            ? h('section', { class: 'panel report-panel' }, [
                form(busy.value, report, [
                  h('h2', '直接報案（內建來源）'),
                  field('標題', 'summary', { placeholder: '簡述遇到的問題與影響範圍' }),
                  field('問題說明', 'description', { rows: 6, placeholder: '發生情境、重現步驟、預期結果與實際情形' }, true),
                  h('div', { class: 'row' }, [
                    h('button', { class: 'primary' }, '送出報案'),
                    action('取消', () => { reporting.value = false; message.value = '' }),
                  ]),
                ]),
              ])
            : info && detail.value
              ? conversation(inspector, info, detail.value)
              : [
                  h('div', { class: 'view-toolbar' }, [
                    h('div', [
                      h('h2', '多來源工單佇列'),
                      h('p', { class: 'toolbar-sub' }, '集中處理 Airedale、Jira、GitLab 與內建報案，支援列表檢視與看板拖曳狀態轉換。'),
                    ]),
                    h('div', { class: 'row compact' }, [
                      h('div', { class: 'view-switch', role: 'group', 'aria-label': '檢視模式切換' }, [
                        h('button', {
                          type: 'button',
                          class: 'switch-btn' + (viewMode.value === 'list' ? ' is-active' : ''),
                          'aria-pressed': viewMode.value === 'list',
                          onClick: () => { viewMode.value = 'list' },
                        }, [icon('list', 15), h('span', '列表')]),
                        h('button', {
                          type: 'button',
                          class: 'switch-btn' + (viewMode.value === 'board' ? ' is-active' : ''),
                          'aria-pressed': viewMode.value === 'board',
                          onClick: () => { viewMode.value = 'board' },
                        }, [icon('board', 15), h('span', '看板')]),
                      ]),
                      !props.section && info?.capabilities.includes('manage_sources') &&
                        action('來源設定', () => { managing.value = true }),
                      mayReport && info?.capabilities.includes('report') &&
                        action('＋ 直接報案', () => { reporting.value = true; message.value = '' }, 'primary'),
                    ]),
                  ]),
                  !props.section && info && manager &&
                    h(AgentSettings, { client, id, denied: props.denied }),
                  page.value ? list(page.value) : !busy.value && action('重新載入', () => run(start)),
                ],
    ])
  }
}, { props: ['client', 'space', 'denied', 'section', 'onSelectSection'] })
