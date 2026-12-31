import { messages } from '../locale.ts'

const zh = {
  tail: (id: string) => '末八碼 ' + id,
  rule: (n: number) => '存取規則 ' + n,
  removeRule: (n: number) => '移除規則 ' + n,
  name: '連線名稱',
  kind: '連線類型',
  endpoint: '已核准的 HTTPS 端點（不可含帳密或查詢參數）',
  auth: '驗證方式',
  secret: '保管庫憑證',
  chooseSecret: '請選擇憑證',
  external: '外部',
  noSecret: '請先到保管庫建立憑證。',
  enable: '啟用連線',
  onlyHere: '限目前工作區使用',
  endpointHint: '更換端點或停用會使既有授權失效。',
  resource: '資源識別（專案或程式庫路徑）',
  mode: '授權模式',
  allowed: '允許操作（至少一項）',
  action: '操作',
  effect: '效果',
  deny: '拒絕',
  allow: '允許',
  path: '相對路徑模式',
  riskFloor: '風險下限',
  sourceIds: '來源 ID',
  modules: '模組',
  keywords: '關鍵字',
  repository: '程式庫名稱',
  method: '取得方式',
  gitGrant: 'Git 授權',
  chooseGrant: '選擇具有讀取權的 Git 或 GitLab 授權',
  grantLost: '原授權已不可用。請另選授權，或保留原路徑並將全部規則改為拒絕。',
  instance: '已配對的首選 RD 執行個體 ID',
  baseBranch: '基底分支',
  purpose: '用途',
  optionalHint: '技術棧、來源 ID、模組與關鍵字皆為選填，每行一項。提交需推送授權，合併請求需對應授權。',
  stack: '技術棧',
  dependencies: '相依程式庫',
  addRule: '新增規則',
}

const en: typeof zh = {
  tail: (id: string) => 'ending in ' + id,
  rule: (n: number) => 'Access rule ' + n,
  removeRule: (n: number) => 'Remove rule ' + n,
  name: 'Connection name',
  kind: 'Connection type',
  endpoint: 'Approved HTTPS endpoint (no credentials or query parameters)',
  auth: 'Authentication',
  secret: 'Vault credential',
  chooseSecret: 'Choose a credential',
  external: 'External',
  noSecret: 'Create a credential in the vault first.',
  enable: 'Enable connection',
  onlyHere: 'Use in this workspace only',
  endpointHint: 'Changing the endpoint or disabling the connection invalidates existing grants.',
  resource: 'Resource identifier (project or repository path)',
  mode: 'Grant mode',
  allowed: 'Allowed actions (at least one)',
  action: 'Action',
  effect: 'Effect',
  deny: 'Deny',
  allow: 'Allow',
  path: 'Relative path pattern',
  riskFloor: 'Minimum risk',
  sourceIds: 'Source IDs',
  modules: 'Modules',
  keywords: 'Keywords',
  repository: 'Repository name',
  method: 'Access method',
  gitGrant: 'Git grant',
  chooseGrant: 'Choose a Git or GitLab grant with read access',
  grantLost: 'The original grant is no longer available. Choose another one, or keep the path and set every rule to deny.',
  instance: 'Paired preferred RD instance ID',
  baseBranch: 'Base branch',
  purpose: 'Purpose',
  optionalHint: 'Tech stack, source IDs, modules and keywords are optional, one per line. Commits need a push grant, and merge requests need their own grant.',
  stack: 'Tech stack',
  dependencies: 'Dependent repositories',
  addRule: 'Add rule',
}

export const copy = messages(zh, en)

export const actions = messages({ read: '讀取', sync: '同步', webhook: '接收 Webhook', comment: '留言', update: '更新',
  push: '推送', merge_request: '建立合併請求', discover: '探索', invoke: '呼叫', cancel: '取消任務', create_subproject: '建立子專案' 
}, { read: 'Read', sync: 'Sync', webhook: 'Receive webhooks', comment: 'Comment', update: 'Update',
  push: 'Push', merge_request: 'Create merge requests', discover: 'Discover', invoke: 'Invoke', cancel: 'Cancel tasks', create_subproject: 'Create subprojects' 
})

export const modes = messages({ api: 'API', webhook: 'Webhook', hybrid: '混合' }, { api: 'API', webhook: 'Webhook', hybrid: 'Hybrid' })

export const repoModes = messages({ remote: '遠端', local: '本機', external: '外部執行個體' }, { remote: 'Remote', local: 'Local', external: 'External instance' })

export const locator = messages({ remote: '程式庫網址（HTTPS 或 SSH，不含帳密）', local: '核准根目錄下的絕對路徑', external: '外部程式庫代號' }, { remote: 'Repository URL (HTTPS or SSH, no credentials)', local: 'Absolute path under an approved root', external: 'External repository code' })

export const ruleActions = messages({ read: '讀取', search: '搜尋', modify: '修改', command: '執行指令', test: '測試', commit: '提交', mr: '合併請求' }, { read: 'Read', search: 'Search', modify: 'Modify', command: 'Run commands', test: 'Test', commit: 'Commit', mr: 'Merge request' })
