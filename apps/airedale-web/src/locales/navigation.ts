import { messages } from '../locale.ts'

export const pages = messages({
  overview: '工作總覽', spaces: '所有工作區', board: '工作看板', workflow: '工作流程', context: '規範與記憶',
  home: '首頁', new: '我要報案', reports: '我的報案',
  todo: '我的待辦', tickets: '全部工單', handoffs: '待人工介入', cases: '問題案例',
  tasks: 'AI 任務', reviews: '待審查', runs: '執行紀錄',
  knowledge: '問題知識', documents: '文件與規格', metrics: '工作區營運與 AI 成效',
  settings: '工作區設定', sources: '整合與來源', system: '系統管理', profile: '個人設定',
}, {
  overview: 'Work overview', spaces: 'All workspaces', board: 'Work board', workflow: 'Workflow', context: 'Rules and memory',
  home: 'Home', new: 'New report', reports: 'My reports',
  todo: 'My queue', tickets: 'All tickets', handoffs: 'Needs handoff', cases: 'Problem cases',
  tasks: 'AI tasks', reviews: 'Pending review', runs: 'Runs',
  knowledge: 'Knowledge', documents: 'Documents and specs', metrics: 'Operations and AI',
  settings: 'Workspace settings', sources: 'Integrations', system: 'System admin', profile: 'Personal settings',
})

export const sections = messages({
  daily: '日常工作', development: '開發與驗證', administration: '工作區管理',
  start: '', reporting: '報案中心', workbench: '處理工作台', ai: 'AI 協作',
  knowledge: '知識庫', analytics: '報表與統計', settings: '設定',
}, {
  daily: 'Daily work', development: 'Development and verification', administration: 'Workspace administration',
  start: '', reporting: 'Reporting', workbench: 'Workbench', ai: 'AI collaboration',
  knowledge: 'Knowledge base', analytics: 'Analytics', settings: 'Settings',
})

export const copy = messages({
  productHome: 'Airedale 工作區首頁',
  main: '主導覽',
  title: '導覽',
  close: '關閉導覽',
  switchSpace: '切換組織與工作區',
  backToChoice: '返回選區管理',
  drawerClose: '關閉側欄',
  drawerOpen: '開啟側欄',
  expand: '展開側欄',
  collapse: '收合側欄',
  at: (page: string) => '／ ' + page,
  signOut: '登出',
}, {
  productHome: 'Airedale workspace home',
  main: 'Main navigation',
  title: 'Navigation',
  close: 'Close navigation',
  switchSpace: 'Switch organization or workspace',
  backToChoice: 'Back to workspace list',
  drawerClose: 'Close sidebar',
  drawerOpen: 'Open sidebar',
  expand: 'Expand sidebar',
  collapse: 'Collapse sidebar',
  at: page => '/ ' + page,
  signOut: 'Sign out',
})
