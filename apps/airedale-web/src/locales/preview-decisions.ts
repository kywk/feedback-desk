import { messages } from '../locale.ts'

const zh = {
  switchRole: '切換角色',
  disableAi: '停用 AI',
  enableAi: '啟用 AI',
  simulateStop: '模擬停止及釋放收據',
  userId: (value?: string | number) => '本人 ID · ' + value,
  simulateRevision: '模擬方案改版',
}

const en: typeof zh = {
  switchRole: 'Switch role',
  disableAi: 'Disable AI',
  enableAi: 'Enable AI',
  simulateStop: 'Simulate stop and release receipts',
  userId: (value?: string | number) => 'Your ID · ' + value,
  simulateRevision: 'Simulate plan revision',
}

export const copy = messages(zh, en)
