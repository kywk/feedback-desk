import { messages } from '../locale.ts'

export const node = messages({
  disabled: '停用', unconfigured: '未配置', no_eligible: '無可派實例', unknown: '未知',
  offline: '離線', partial_offline: '部分離線', busy: '忙碌', online: '在線',
  service: '服務', shared: '共用池', reserved: '占用', available: '可用', queued: '排隊',
  observed: '最後觀測', missing: '未取得', alerts: '異常節點', none: '目前沒有異常節點。',
  trace: '查看執行監控', unmatched: '沒有相符的執行或排隊項目。',
}, {
  disabled: 'Disabled', unconfigured: 'Not configured', no_eligible: 'No eligible instances', unknown: 'Unknown',
  offline: 'Offline', partial_offline: 'Partially offline', busy: 'Busy', online: 'Online',
  service: 'Service', shared: 'Shared pool', reserved: 'Reserved', available: 'Available', queued: 'Queued',
  observed: 'Last observed', missing: 'Unavailable', alerts: 'Node alerts', none: 'No node alerts.',
  trace: 'View run monitor', unmatched: 'No matching runs or queued items.',
})
