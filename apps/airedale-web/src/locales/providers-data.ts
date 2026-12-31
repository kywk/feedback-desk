import { messages } from '../locale.ts'

export const capabilities = messages({
  text: '文字', image: '圖片', structured: '結構化輸出', read: '讀取', search: '搜尋',
  command: '指令', test: '測試', modify: '修改', commit: '提交', mr: '合併請求',
}, {
  text: 'Text', image: 'Images', structured: 'Structured output', read: 'Read', search: 'Search',
  command: 'Commands', test: 'Test', modify: 'Modify', commit: 'Commit', mr: 'Merge requests',
})

export const protocols = messages({
  responses: 'Responses', chat_completions: 'Chat Completions', mcp: '互動 MCP',
  bridge: '常駐 Bridge', 'a2a_1.0': 'A2A 1.0',
}, {
  responses: 'Responses', chat_completions: 'Chat Completions', mcp: 'Interactive MCP',
  bridge: 'Resident Bridge', 'a2a_1.0': 'A2A 1.0',
})

export const kinds = messages({ managed: '代管模型', external: '外部 Agent', corgi: 'Corgi' }, { managed: 'Managed model', external: 'External agent', corgi: 'Corgi' })
