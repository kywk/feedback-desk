import { count, messages } from '../locale.ts'

const zh = {
  accepted: (label: string) => '已受理' + label + '。',
  round: (round: number, revision: string) => '第 ' + round + ' 輪 · 輸入版本 ' + revision,
  receipts: (n: number) => '已核對畫面上的 ' + n + ' 筆任務收據，送出時由伺服器再次確認。',
  confirm: (label: string) => '確認' + label,
  draftSaved: '已儲存團隊草稿，尚未公開。',
  acceptedStopping: '已受理，AI 停止中。',
  acceptedReconciling: '已受理，等待對帳。',
  changed: '案件或授權條件已更新，請重新核對。',
  uncertain: '結果未確認，請核對最新紀錄。',
  assistantTeam: '內部助手 · 本機規則，僅團隊可見',
  preparing: '正在整理建議…',
  adopt: '採用並編修',
  savedAsDraft: '儲存為人工草稿，仍須另行確認發布。',
  noReceipts: '目前沒有待核對的可見任務。',
  guidance: '內部指導方向',
  teamDraft: '團隊草稿',
  close: '關閉',
  saveDraft: '儲存團隊草稿',
  heading: '自動作業與人工決策',
  assignOnly: '指派只變更負責人，不會解除暫停。',
  notAllowed: '尚未開放交回 AI，請核對授權、政策與分析能力。',
  notSettled: '任務尚未結束或待核對停止與釋放收據，暫時無法交回 AI。',
  takeOverFirst: '請先人工接手，確認停止與對帳後才能交回 AI。',
  assistant: '內部助手 · 本機規則',
  assistantHint: '不外送、不公開，維持人工接手。',
}

const en: typeof zh = {
  accepted: (label: string) => 'Accepted · ' + label,
  round: (round: number, revision: string) => 'Round ' + round + ' · Input version ' + revision,
  receipts: (n: number) => count(n, 'task receipt') + ' on this page checked. The server confirms again when you send.',
  confirm: (label: string) => label,
  draftSaved: 'Team draft saved. It is not public yet.',
  acceptedStopping: 'Accepted. AI is stopping.',
  acceptedReconciling: 'Accepted. Waiting for reconciliation.',
  changed: 'The case or its authorization changed. Check it again.',
  uncertain: 'The result is unconfirmed. Check the latest records.',
  assistantTeam: 'Internal assistant · Local rules, visible to the team only',
  preparing: 'Preparing a suggestion…',
  adopt: 'Use and edit',
  savedAsDraft: 'Saves as a manual draft. You still have to confirm publishing.',
  noReceipts: 'There are no visible tasks to check.',
  guidance: 'Internal guidance',
  teamDraft: 'Team draft',
  close: 'Close',
  saveDraft: 'Save team draft',
  heading: 'Automation and human decisions',
  assignOnly: 'Assigning only changes the assignee. It does not resume automation.',
  notAllowed: 'Returning to AI is not available yet. Check grants, policy and analysis capabilities.',
  notSettled: 'Tasks are still running, or their stop and release receipts need checking. The case cannot return to AI yet.',
  takeOverFirst: 'Take over first. The case can return to AI once the stop and reconciliation are confirmed.',
  assistant: 'Internal assistant · Local rules',
  assistantHint: 'Nothing is sent out or published. The case stays with you.',
}

export const copy = messages(zh, en)

export const labels = messages({ pause: '暫停自動作業', guide: '指導 AI', return_ai: '交回 AI', analysis: '分析案件', draft: '草擬回覆' }, { pause: 'Pause automation', guide: 'Guide AI', return_ai: 'Return to AI', analysis: 'Analyze case', draft: 'Draft reply' })

export const impact = messages({
  pause: '封鎖舊結果並要求停止在途任務。指派負責人不會解除暫停。',
  guide: '方向只記入內部交接紀錄。系統會更新輸入版本並重新派工分析。',
  return_ai: '解除暫停並依最新輸入重新分析。系統會重驗停止與對帳紀錄、權限、政策及預算。',
}, {
  pause: 'Blocks earlier results and asks running tasks to stop. Assigning someone does not resume automation.',
  guide: 'The guidance is recorded in the internal handover notes only. The system updates the input version and dispatches a new analysis.',
  return_ai: 'Resumes automation and analyzes the latest input again. The system rechecks stop and reconciliation records, permissions, policy and budget.',
})
