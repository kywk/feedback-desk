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
import { copy } from '../locales/preview-operations.ts'
import { common } from '../locales/common.ts'
import { list, type Text } from '../locale.ts'

export function simulation(s: Space, t: Case, notify: (text: Text) => void, team: boolean) {
  const a = t.tasks[0]
  const running = a?.state === 'running'
  const valid = ready(s, t) && (!running || current(t) === t.executionVersion)
  return h('section', { class: 'ds-panel stack' }, [
    h('h2', copy.events),
    h('div', { class: 'row' }, [
      a?.state === 'queued' && button(copy.claim, () => claim(s, t), true, !valid),
      running && button(copy.finish, () => publish(s, t, current(t)), true, !valid),
      running && button(copy.ask, () => publish(s, t, current(t), true), false, !valid),
      button(copy.late, () => notify(publish(s, t, 'outdated') ? () => copy.published : () => copy.lateRejected)),
      a?.state === 'stopping' && button(copy.stopReceived, () => stopReceipt(t)),
      a?.state === 'stopping' && button(copy.stopLost, () => restart(t, 'stopping')),
      team && t.recovery && button(copy.reconciled, () => reconcile(t), true),
    ]),
    running && !valid && h('strong', copy.changed),
    t.recovery && badge(mark('question', copy.recovery, 'warning')),
    team &&
      a?.state === 'stopped' &&
      h('small', copy.receipts(a.stopReceiptId, a.releaseReceiptId)),
  ])
}

export function analysis(s: Space, t: Case) {
  const c = t.classification
  const stale = t.evaluated !== current(t)
  return h('section', { class: 'ds-panel stack' }, [
    h('h2', copy.analysis),
    h('span', s.ai ? copy.modeOn : copy.modeOff),
    !c
      ? copy.noAnalysis
      : [
          h('strong', origins[c.origin] + copy.insufficient + c.severity + ' · ' + c.priority),
          h('details', [
            h('summary', copy.evidence),
            h('p', copy.confidence(c.confidence * 10) + ' · ' + c.rationale),
            h('p', copy.risk + c.impact),
            h('p', copy.assumption('群組權限未同步。') + copy.gaps(list(c.gaps))),
            h('p', copy.references(list([copy.original(t.displayKey), ...(s.knowledge ? ['權限排查指南 §2'] : [])]))),
            h('small', '分析員 A · 模擬模型 01' + copy.input(t.evaluated ?? '')),
          ]),
          stale || t.recovery || t.sourceState !== 'open'
            ? h('p', { class: 'notice' }, copy.stale)
            : h('label', [
                copy.overrideLabel,
                select(common.priority, t.priorityOverride ?? c.priority, ['P0', 'P1', 'P2', 'P3'], (v) => {
                  if (t.evaluated !== current(t) || t.recovery) return
                  t.priorityOverride = v as typeof c.priority
                  t.log.push('人工覆寫優先度 ' + v)
                }),
              ]),
          t.priorityOverride && h('strong', copy.overridden(t.priorityOverride)),
          t.sourceState === 'open' &&
            button(copy.sourceUpdate, () => {
              t.sourceRevision = String(Number(t.sourceRevision) + 1)
              if (t.source) t.source.sourceRevision = t.sourceRevision
            }),
          stale &&
            t.sourceState === 'open' &&
            (t.control === 'manual_takeover'
              ? button(copy.again, () => resume(s, t), true, !canResume(s, t))
              : button(copy.rereadAndTake, () => pause(t, 'manual_takeover'), false, !!t.recovery)),
        ],
  ])
}

export function review(s: Space, t: Case, admin: boolean) {
  const decide = (value: 'approved' | 'returned') => {
    if (!ready(s, t) || current(t) !== t.evaluated || t.decision) return
    t.decision = value
    t.log.push(value === 'approved' ? '方案已核准' : '方案已退回')
    t.waitingFor = 'team'
    t.nextStep = value === 'approved' ? '等待獨立 AI 審查' : '由團隊修訂方案'
  }
  return h('section', { class: 'ds-panel stack' }, [
    h('h2', copy.review),
    h('div', { class: 'row' }, [
      t.sourceState === 'open' &&
        t.control !== 'manual_takeover' &&
        button(copy.takeOver, () => pause(t, 'manual_takeover'), true),
      t.control === 'manual_takeover' && button(copy.returnToAi, () => resume(s, t), true, !canResume(s, t)),
    ]),
    t.control === 'manual_takeover' && !canResume(s, t) && copy.returnHint,
    t.decision ? copy[t.decision] :
      (t.progress === 'waiting_review' &&
        h('details', [
          h('summary', copy.plan),
          h('p', 'AI 草擬 · 調整群組授權。依據為原單重現步驟，可能影響所有成員。核准後仍須獨立 AI 審查。'),
          current(t) !== t.evaluated || !ready(s, t)
            ? copy.blocked
            : h('div', { class: 'row' }, [
                button(copy.returnPlan, () => decide('returned')),
                admin ? button(copy.approve, () => decide('approved')) : copy.noApproval,
              ]),
        ])),
  ])
}

export function monitor(t: Case) {
  const a = t.tasks[0]
  return h('section', { class: 'ds-panel stack' }, [
    h('h2', copy.monitor),
    t.tasks.length > 1 && copy.parallel,
    h('span', copy.cost),
    ...t.tasks.map((task) =>
      h('div', { class: 'row' }, [
        h('strong', task.taskId.slice(0, 8)),
        badge(taskState(task)),
        task.state === 'failed' && copy.noProof,
        'receiptId' in task && h('small', copy.receipt(task.receiptId)),
        task.state === 'failed' && h('button', { disabled: true }, copy.retry),
      ]),
    ),
    h('div', { class: 'row' }, [
      !t.recovery &&
        a?.state === 'running' && [
          button(copy.restartClaimed, () => restart(t, 'claimed')),
          button(copy.restartSent, () => restart(t, 'sent_unknown')),
        ],
      !t.recovery && a?.state === 'stopping' && button(copy.restartStopping, () => restart(t, 'stopping')),
      !t.recovery &&
        a?.state === 'completed' &&
        button(copy.restartCommitted, () => restart(t, 'committed_unacked')),
      button(copy.wrongVersion, () => {
        t.blockedVersion = true
      }),
    ]),
    t.recovery && h('button', { disabled: true }, copy.noRetry),
    h('h2', copy.log),
    ...t.log.map((line) => h('small', line)),
  ])
}
