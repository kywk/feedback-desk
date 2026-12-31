import { h } from 'vue'
import { badge, button, mark, select, origins, taskState } from '../unified/controls.ts'
import {
  canResume,
  claim,
  current,
  pause,
  publish,
  ready,
  reconcile,
  restart,
  resume,
  stopReceipt,
  type Case,
  type Space,
} from './model.ts'

export function simulation(s: Space, t: Case, notify: (text: string) => void, team: boolean) {
  const a = t.tasks[0]
  const running = a?.state === 'running'
  const valid = ready(s, t) && (!running || current(t) === t.executionVersion)
  return h('section', { class: 'ds-panel stack' }, [
    h('h2', '合成事件'),
    h('div', { class: 'row' }, [
      a?.state === 'queued' && button('Worker 領件', () => claim(s, t), true, !valid),
      running && button('完成分析', () => publish(s, t, current(t)), true, !valid),
      running && button('AI 追問', () => publish(s, t, current(t), true), false, !valid),
      button('模擬晚到結果', () => notify(publish(s, t, '舊版本') ? '已發布' : '已拒絕晚到結果，未發布或重派')),
      a?.state === 'stopping' && button('收到停止收據', () => stopReceipt(t)),
      a?.state === 'stopping' && button('停止失聯', () => restart(t, 'stopping')),
      team && t.recovery && button('取得對帳收據', () => reconcile(t), true),
    ]),
    running && !valid && h('strong', '版本或權限已變更，請由工程師接手。'),
    t.recovery && badge(mark('question', '待對帳 · 禁止重試與發布', 'warning')),
    team &&
      a?.state === 'stopped' &&
      h('small', '停止收據 ' + a.stopReceiptId + ' · 釋放收據 ' + a.releaseReceiptId),
  ])
}

export function analysis(s: Space, t: Case) {
  const c = t.classification
  const stale = t.evaluated !== current(t)
  return h('section', { class: 'ds-panel stack' }, [
    h('h2', 'AI 分析'),
    h('span', s.ai ? '協作模式 · 可追問、提案，缺少程式寫入權' : 'AI 已停用 · 僅人工處理'),
    !c
      ? '尚無分析結果'
      : [
          h('strong', origins[c.origin] + ' · 資訊不足 · ' + c.severity + ' · ' + c.priority),
          h('details', [
            h('summary', '信心、風險與證據'),
            h('p', '信心 ' + c.confidence * 10 + '/10 · ' + c.rationale),
            h('p', 'R3 權限變更 · ' + c.impact),
            h('p', '假設 · 群組權限未同步。缺證 · ' + c.gaps.join('、')),
            h('p', '引用 · 原始描述 ' + t.displayKey + (s.knowledge ? '、權限排查指南 §2' : '')),
            h('small', '分析員 A · 模擬模型 01 · 輸入版本 ' + t.evaluated),
          ]),
          stale || t.recovery || t.sourceState !== 'open'
            ? h('p', { class: 'notice' }, '結果已過期，拒絕套用。請重讀最新輸入並重新分析。')
            : h('label', [
                '覆寫優先度',
                select('優先度', t.priorityOverride ?? c.priority, ['P0', 'P1', 'P2', 'P3'], (v) => {
                  if (t.evaluated !== current(t) || t.recovery) return
                  t.priorityOverride = v as typeof c.priority
                  t.log.push('人工覆寫優先度 ' + v)
                }),
              ]),
          t.priorityOverride && h('strong', '人工覆寫 · ' + t.priorityOverride),
          t.sourceState === 'open' &&
            button('模擬來源更新', () => {
              t.sourceRevision = String(Number(t.sourceRevision) + 1)
              if (t.source) t.source.sourceRevision = t.sourceRevision
            }),
          stale &&
            t.sourceState === 'open' &&
            (t.control === 'manual_takeover'
              ? button('依最新輸入重新分析', () => resume(s, t), true, !canResume(s, t))
              : button('重讀最新輸入並接手', () => pause(t, 'manual_takeover'), false, !!t.recovery)),
        ],
  ])
}

export function review(s: Space, t: Case, admin: boolean) {
  const decide = (value: string) => {
    if (!ready(s, t) || current(t) !== t.evaluated || t.decision) return
    t.decision = value
    t.log.push(value)
    t.waitingFor = 'team'
    t.nextStep = value === '方案已核准' ? '等待獨立 AI 審查' : '由團隊修訂方案'
  }
  return h('section', { class: 'ds-panel stack' }, [
    h('h2', '人工審查'),
    h('div', { class: 'row' }, [
      t.sourceState === 'open' &&
        t.control !== 'manual_takeover' &&
        button('接手', () => pause(t, 'manual_takeover'), true),
      t.control === 'manual_takeover' && button('交回 AI', () => resume(s, t), true, !canResume(s, t)),
    ]),
    t.control === 'manual_takeover' && !canResume(s, t) && '需啟用 AI、完成停止及對帳後才能交回。',
    t.decision ||
      (t.progress === 'waiting_review' &&
        h('details', [
          h('summary', 'R3 高風險方案 · 展開證據與決策影響'),
          h('p', 'AI 草擬 · 調整群組授權。依據為原單重現步驟，可能影響所有成員。核准後仍須獨立 AI 審查。'),
          current(t) !== t.evaluated || !ready(s, t)
            ? '已阻擋決策，請重讀並確認授權。'
            : h('div', { class: 'row' }, [
                button('退回方案', () => decide('方案已退回')),
                admin ? button('確認核准方案', () => decide('方案已核准')) : '缺少高風險核准權限',
              ]),
        ])),
  ])
}

export function monitor(t: Case) {
  const a = t.tasks[0]
  return h('section', { class: 'ds-panel stack' }, [
    h('h2', '任務監控'),
    t.tasks.length > 1 && '平行任務與歷次執行',
    h('span', '成本未知 · 無計費收據'),
    ...t.tasks.map((task) =>
      h('div', { class: 'row' }, [
        h('strong', task.taskId.slice(0, 8)),
        badge(taskState(task)),
        task.state === 'failed' && '測試環境無回應，尚無安全重派證明',
        'receiptId' in task && h('small', '收據 ' + task.receiptId),
        task.state === 'failed' && h('button', { disabled: true }, '重試'),
      ]),
    ),
    h('div', { class: 'row' }, [
      !t.recovery &&
        a?.state === 'running' && [
          button('領件後重啟', () => restart(t, 'claimed')),
          button('已送未回重啟', () => restart(t, 'sent_unknown')),
        ],
      !t.recovery && a?.state === 'stopping' && button('取消中重啟', () => restart(t, 'stopping')),
      !t.recovery &&
        a?.state === 'completed' &&
        button('提交未 ACK 重啟', () => restart(t, 'committed_unacked')),
      button('錯版復工', () => {
        t.blockedVersion = true
      }),
    ]),
    t.recovery && h('button', { disabled: true }, '待對帳，禁止重試'),
    h('h2', '執行紀錄'),
    ...t.log.map((line) => h('small', line)),
  ])
}
