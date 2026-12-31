import { list } from '../locale.ts'
import { copy } from '../locales/sdlc-work.ts'
import { h } from 'vue'
import { icon } from './icons.ts'
import { events, kinds, type Definition, type Node } from './workflow-data.ts'

export const title = (n: Node) => n.kind === 'stage' ? n.name : kinds[n.kind] + ' · ' + n.nodeId

export function diagram(d: Definition, selected: number, focus: (index: number) => void, board: boolean) {
  const nodes = d.nodes.map((n, i) => {
    const processor = n.kind === 'stage' && n.processor
    const role = processor && h('small', { class: 'row' }, [
      icon(processor.type === 'human' ? 'person' : 'spark'),
      processor.type === 'human' ? copy.human + ' · ' + processor.role : copy.ai + ' · ' + list(processor.roles),
    ])
    const select = h('button', { type: 'button', 'aria-pressed': selected === i, onClick: () => focus(i) },
      n.nodeId === d.entryNodeId ? copy.entryNode(title(n)) : title(n))
    if (board) return processor && h('section', { class: 'ds-lane', 'data-ink': processor.type === 'human' ? 'amber' : 'blue' }, [
      h('header', { class: 'ds-lane-head' }, [h('div', { class: 'ds-lane-title' }, [h('h3', title(n))]), role]), select,
    ])
    return h('div', { class: 'wf-node' }, [select, role,
      h('small', list(d.edges.filter(e => e.from === n.nodeId).map(e =>
        (e.condition ? copy.conditional : copy.edge)(events[e.event], e.to)))),
    ])
  })
  if (board) return h('div', { class: 'ds-board' }, nodes)
  // Each connection gets its own track. Back edges and self-loops land above the destination centre.
  const width = 28 + d.edges.length * 8
  return h('div', { class: 'wf-map' }, [
    h('svg', { width, height: nodes.length * 124, 'aria-hidden': true, fill: 'none', stroke: 'currentColor' }, [
      h('defs', [h('marker', { id: 'wf-arrow', markerWidth: 6, markerHeight: 8, refX: 5, refY: 4, orient: 'auto' },
        [h('path', { d: 'M0 0L5 4 0 8', stroke: 'currentColor' })])]),
      ...d.edges.map((e, i) => {
        const from = d.nodes.findIndex(n => n.nodeId === e.from), to = d.nodes.findIndex(n => n.nodeId === e.to)
        return from >= 0 && to >= 0 && h('path', {
          d: 'M' + width + ' ' + (from * 124 + 70) + 'H' + (8 + i * 8) + 'V' + (to * 124 + 40) + 'H' + (width - 2),
          'marker-end': 'url(#wf-arrow)', 'stroke-dasharray': e.condition ? '4 3' : undefined,
          stroke: selected === from ? 'var(--color-brand-primary)' : 'var(--ds-muted)', 'stroke-width': selected === from ? 2 : 1,
        })
      }),
    ]), h('div', nodes),
  ])
}
