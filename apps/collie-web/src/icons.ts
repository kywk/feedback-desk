import { h } from 'vue'

type IconName =
  | 'more' | 'inbox' | 'sources' | 'agents' | 'retention' | 'admin'
  | 'plus' | 'refresh' | 'logout' | 'back' | 'check' | 'close'
  | 'bot' | 'human' | 'shield' | 'alert' | 'search' | 'menu'
  | 'external' | 'clock' | 'layers' | 'branch' | 'activity' | 'spark'
  | 'list' | 'board' | 'sidebarToggle' | 'chevrons' | 'building' | 'settings'

const paths: Record<IconName, string[]> = {
  more: ['M5 12h.1M12 12h.1M19 12h.1'],
  inbox: ['M3 13h5l2 3h4l2-3h5', 'M5 5h14l2 8v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-6z'],
  sources: ['M4 6h16', 'M4 12h16', 'M4 18h16', 'M8 4v4', 'M16 10v4', 'M10 16v4'],
  agents: ['M12 3v3', 'M6 9a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2z', 'M9 12h.01', 'M15 12h.01', 'M9 15h6'],
  retention: ['M12 8v4l3 2', 'M3.05 11a9 9 0 1 1 .5 4m-.5 5v-5h5'],
  admin: ['M12 3l7 4v5c0 5-3.5 8.5-7 9-3.5-.5-7-4-7-9V7z', 'M9 12l2 2 4-4'],
  plus: ['M12 5v14', 'M5 12h14'],
  refresh: ['M21 12a9 9 0 0 1-15.4 6.36', 'M3 12a9 9 0 0 1 15.4-6.36', 'M21 4v5h-5', 'M3 20v-5h5'],
  logout: ['M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4', 'M16 17l5-5-5-5', 'M21 12H9'],
  back: ['M19 12H5', 'M12 19l-7-7 7-7'],
  check: ['M5 13l4 4L19 7'],
  close: ['M18 6L6 18', 'M6 6l12 12'],
  bot: ['M12 2v3', 'M5 8a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2z', 'M9 12h.01', 'M15 12h.01'],
  human: ['M12 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8z', 'M5 20a7 7 0 0 1 14 0'],
  shield: ['M12 3l7 3v6c0 4.5-3 7.5-7 9-4-1.5-7-4.5-7-9V6z'],
  alert: ['M12 9v4', 'M12 17h.01', 'M10.3 3.9L1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z'],
  search: ['M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16z', 'M21 21l-4.35-4.35'],
  menu: ['M4 6h16', 'M4 12h16', 'M4 18h16'],
  external: ['M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6', 'M15 3h6v6', 'M10 14L21 3'],
  clock: ['M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20z', 'M12 6v6l4 2'],
  layers: ['M12 2L2 7l10 5 10-5-10-5z', 'M2 17l10 5 10-5', 'M2 12l10 5 10-5'],
  branch: ['M6 3v12', 'M18 9a3 3 0 1 0 0-6 3 3 0 0 0 0 6z', 'M6 21a3 3 0 1 0 0-6 3 3 0 0 0 0 6z', 'M18 9a9 9 0 0 1-9 9'],
  activity: ['M22 12h-4l-3 9L9 3l-3 9H2'],
  spark: ['M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9z'],
  list: ['M8 6h13', 'M8 12h13', 'M8 18h13', 'M3 6h.01', 'M3 12h.01', 'M3 18h.01'],
  board: ['M3 4h5v16H3z', 'M10 4h5v10h-5z', 'M17 4h4v14h-4z'],
  sidebarToggle: ['M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z', 'M9 3v18'],
  chevrons: ['M7 15l5 5 5-5', 'M7 9l5-5 5 5'],
  building: ['M4 21V5a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v16', 'M9 7h2', 'M9 11h2', 'M9 15h2', 'M16 11h2a2 2 0 0 1 2 2v8', 'M2 21h20'],
  settings: ['M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z', 'M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.6.85 1 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z'],
}

export function icon(name: IconName, size = 16) {
  return h('svg', {
    class: 'ui-icon',
    width: size,
    height: size,
    viewBox: '0 0 24 24',
    fill: 'none',
    stroke: 'currentColor',
    'stroke-width': 1.75,
    'stroke-linecap': 'round',
    'stroke-linejoin': 'round',
    'aria-hidden': 'true',
  }, paths[name].map(d => h('path', { d })))
}
