import { h } from 'vue'
import type { Analysis } from './agent-api.ts'
import { icon } from './icons.ts'

export const modes: Record<string, string> = {
  observe: '觀察', collaborative: '協作', controlled_repair: '受控修復', autonomous_repair: '自主修復',
}
const factors = {
  cause_or_requirement: '原因或需求', implementation: '實作', impact: '影響',
  scope_and_checks: '範圍與檢查', verification: '驗證',
}
const riskLabels: Record<string, { label: string, tone: string }> = {
  low: { label: '低風險', tone: 'ok' },
  medium: { label: '中風險', tone: 'warn' },
  medium_high: { label: '中高風險', tone: 'warn' },
  high: { label: '高風險', tone: 'danger' },
}
const decisionLabels: Record<string, string> = {
  auto_repair: '可自動修復',
  require_human_approval: '需人工審查核准',
  need_more_info: '需補充資訊',
  escalate: '升級人工處理',
}

const tagList = (label: string, items: string[], tone = 'neutral') => items.length
  ? h('div', { class: 'meta-chips' }, [
      h('span', { class: 'meta-chips-label' }, label),
      ...items.map(item => h('span', { class: 'chip chip-' + tone, key: item }, item)),
    ])
  : null

const bulletList = (label: string, items: string[]) => items.length
  ? h('div', { class: 'detail-list' }, [
      h('span', { class: 'detail-list-label' }, label),
      h('ul', items.map(item => h('li', { key: item }, item))),
    ])
  : null

export function analysisView(a: Analysis) {
  const { pm, rd, plan } = a
  const riskMeta = rd ? (riskLabels[rd.risk] ?? { label: rd.risk, tone: 'neutral' }) : null

  return h('section', { class: 'panel analysis-panel', 'aria-label': 'AI 內部分析' }, [
    h('div', { class: 'panel-head' }, [
      h('div', { class: 'panel-title-group' }, [
        icon('bot', 18),
        h('h2', '內部分析 · ' + (modes[a.mode] ?? a.mode)),
      ]),
      h('span', { class: 'badge badge-accent' }, '已送達追問 ' + a.deliveredRounds + ' 輪'),
    ]),
    h('div', { class: 'rev-strip' }, [
      h('code', '輸入 ' + a.inputRevision),
      h('code', '來源 ' + a.sourceRevision),
      h('code', '政策 ' + (a.policyRevision ?? '未設定')),
    ]),
    tagList('可用能力', a.capabilities, 'neutral'),
    tagList('設定缺項', a.gaps, 'warn'),

    h('div', { class: 'pipeline-grid' }, [
      h('article', { class: 'agent-card' }, [
        h('div', { class: 'agent-card-head' }, [
          h('span', { class: 'agent-role' }, 'PM 分診代理'),
          pm && h('span', { class: 'badge badge-neutral' }, pm.classification),
        ]),
        pm ? [
          h('h3', 'PM · ' + pm.classification + ' → ' + pm.nextAction),
          h('p', { class: 'prose' }, pm.summary),
          bulletList('待追問項目', pm.questions),
          tagList('佐證參照', pm.evidenceRefs, 'mono'),
          pm.delivery && h('small', { class: 'delivery-foot' }, [
            '送達狀態', pm.delivery.state, pm.delivery.operationId, pm.delivery.receiptRef,
          ].filter(Boolean).join(' · ')),
        ] : h('p', { class: 'muted' }, '尚無分析結果。'),
      ]),

      rd && h('article', { class: 'agent-card' }, [
        h('div', { class: 'agent-card-head' }, [
          h('span', { class: 'agent-role' }, 'RD 技術評估代理'),
          h('div', { class: 'row compact' }, [
            h('span', { class: 'score-pill' }, rd.total + ' / 10'),
            riskMeta && h('span', { class: 'badge badge-' + riskMeta.tone }, riskMeta.label),
            rd.independentReview && h('strong', { class: 'badge badge-warn' }, '需獨立審查'),
          ]),
        ]),
        h('h3', 'RD · ' + rd.total + '/10 · ' + rd.risk + ' · ' + (decisionLabels[rd.decision] ?? rd.decision)),
        h('p', { class: 'prose' }, rd.summary),
        h('div', { class: 'factor-grid' }, Object.entries(factors).map(([key, label]) => {
          const factor = rd.assessment[key]
          if (!factor) return null
          return h('div', { class: 'factor-row', key }, [
            h('div', { class: 'factor-top' }, [
              h('span', { class: 'factor-name' }, label),
              h('span', { class: 'factor-score' }, factor.score + '/2'),
            ]),
            h('div', { class: 'score-bar', 'aria-hidden': 'true' }, [
              h('span', { class: 'score-fill score-' + factor.score, style: { width: (factor.score / 2) * 100 + '%' } }),
            ]),
            h('p', { class: 'factor-reason' }, factor.reason),
            h('small', '證據 ' + (factor.evidence_refs.join('、') || '不足')),
          ])
        })),
        tagList('程式庫', rd.repositories, 'mono'),
        bulletList('尚缺資訊', rd.gaps),
        bulletList('建議變更', rd.proposedChanges),
        bulletList('驗證計畫', rd.verificationPlan),
        bulletList('驗收條件', rd.acceptanceCriteria),
      ]),
    ]),

    plan && h('div', { class: 'plan-block' }, [
      h('div', { class: 'panel-head' }, [
        h('div', { class: 'panel-title-group' }, [
          icon('branch', 17),
          h('h3', '方案 v' + plan.planRevision),
        ]),
        h('code', { class: 'digest-code' }, plan.planId + ' · ' + plan.digest.slice(0, 20) + '…'),
      ]),
      h('dl', { class: 'plan-spec' }, [
        h('dt', '變更範圍'), h('dd', plan.scope),
        h('dt', '執行策略'), h('dd', plan.strategy),
        h('dt', '驗證方式'), h('dd', plan.verification),
        h('dt', '驗收準則'), h('dd', plan.acceptance),
      ]),
      h('div', { class: 'targets-grid' }, plan.targets.map(t => h('article', { class: 'target-card', key: t.repositoryId + t.deployOrder }, [
        h('div', { class: 'row between' }, [
          h('strong', '順序 ' + t.deployOrder + ' · ' + t.repositoryId),
          h('code', '基底 ' + t.baseCommit + ' · 規則 v' + t.ruleVersion),
        ]),
        tagList('允許路徑', t.allowedPaths, 'mono'),
      ]))),
    ]),

    a.history.length > 0 && h('div', { class: 'history-block' }, [
      h('h3', '人工審查歷史（Human-in-the-Loop）'),
      ...a.history.map((x, idx) => h('article', { class: 'history-card', key: idx }, [
        h('div', { class: 'row between' }, [
          h('strong', [
            x.review.action === 'approve' ? '核准' : '退回',
            x.effective ? '有效' : '已失效',
            x.inputRevision,
            '方案 v' + x.review.planRevision,
            '政策 v' + x.review.policyRevision,
          ].join(' · ')),
          h('span', { class: 'badge ' + (x.review.action === 'approve' ? 'badge-ok' : 'badge-warn') },
            x.review.action === 'approve' ? '已核准' : '已退回'),
        ]),
        h('small', x.decidedAt + ' · ' + x.reviewerId),
        h('p', { class: 'prose' }, x.review.reason),
      ])),
    ]),
  ])
}
