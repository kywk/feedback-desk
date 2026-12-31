import { messages } from '../locale.ts'

export const partitions = messages({
  agents: '資源總覽', workspace: '概況與範本', members: '成員與角色', integration: '連線與授權',
  providers: 'AI 服務與 Agent', policy: 'AI 政策與預算', retention: '保存與清理', identity: '權杖與通知', vault: '秘密與主金鑰',
}, {
  agents: 'Resources', workspace: 'Overview', members: 'Members', integration: 'Connections',
  providers: 'AI services', policy: 'AI policy', retention: 'Retention', identity: 'Access tokens', vault: 'Secrets',
})
