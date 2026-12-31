import { h } from 'vue'

// One line set for navigation, statuses, tabs and tools. 24px grid, round ends.
const alert = 'M12 3L2 20h20zM12 9v4M12 16v1'
const check = 'M4 12l5 5L20 6'
const clock = 'M12 3a9 9 0 1 0 .01 0M12 7v6l4 2'
const person = 'M12 3a4 4 0 1 0 .01 0M4 21a8 8 0 0 1 16 0'
const spark = 'M12 2l3 7 7 3-7 3-3 7-3-7-7-3 7-3z'
const board = 'M4 5h4v14H4zM10 5h4v9h-4zM16 5h4v12h-4z'
const paths = {
  overview: 'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',
  spaces: 'M10 3a7 7 0 1 0 .01 0M15 15l6 6',
  context: 'M4 4h16v16H4zM9 4v16M12 9h5M12 13h5',
  workflow: 'M3 3h7v6H3zM14 15h7v6h-7zM10 6h7v9',
  home: 'M3 10l9-7 9 7v11h-6v-7H9v7H3z',
  new: 'M12 4v16M4 12h16',
  reports: 'M5 3h14v18H5zM9 8h6M9 12h6M9 16h4',
  todo: check,
  tickets: 'M4 5h16v14H4zM4 10h16M4 15h16',
  handoffs: alert,
  cases: 'M3 6h7l2 2h9v12H3z',
  tasks: spark,
  reviews: 'M10 3a7 7 0 1 0 .01 0M15 15l6 6',
  runs: clock,
  knowledge: 'M12 6L3 4v14l9 2 9-2V4zM12 6v14',
  documents: 'M6 3h9l4 4v14H6zM10 12h5M10 16h5',
  metrics: 'M4 4v16h17M9 15v-4M14 15V6M19 15V9',
  settings: 'M12 3a9 9 0 1 0 .01 0M12 9a3 3 0 1 0 .01 0',
  sources: 'M3 12h18M7 8l-4 4 4 4M17 8l4 4-4 4',
  system: 'M12 2l8 4v7l-8 9-8-9V6z',
  sliders: 'M4 7h5m4 0h7M4 17h9m4 0h3M9 4v6h4V4zM13 14v6h4v-6z',
  profile: person,
  switch: 'M4 8h16l-4-4M20 16H4l4 4',
  alert,
  back: 'M19 12H5M11 6l-6 6 6 6',
  board,
  chat: 'M4 5h16v11h-9l-4 4v-4H4z',
  check,
  clock,
  edit: 'M4 20l1-5L16 4l4 4L9 19zM13 7l4 4',
  file: 'M6 3h9l4 4v14H6zM15 3v4h4',
  key: 'M8 11a4 4 0 1 0 .01 0M11 13l9-9M16 8l3 3',
  link: 'M10 14a4 4 0 0 0 6 0l3-3a4 4 0 0 0-6-6l-1 1M14 10a4 4 0 0 0-6 0l-3 3a4 4 0 0 0 6 6l1-1',
  list: 'M9 6h11M9 12h11M9 18h11M4 6h1M4 12h1M4 18h1',
  lock: 'M5 11h14v10H5zM8 11V7a4 4 0 0 1 8 0v4',
  more: 'M5 12h.01M12 12h.01M19 12h.01',
  pause: 'M8 5v14M16 5v14',
  person,
  play: 'M7 4l12 8-12 8z',
  question: 'M12 3a9 9 0 1 0 .01 0M9.5 9.5a2.5 2.5 0 1 1 3.5 2.3c-.7.3-1 .8-1 1.7M12 17v.01',
  refresh: 'M20 11a8 8 0 0 0-14-4L3 10M3 4v6h6M4 13a8 8 0 0 0 14 4l3-3M21 20v-6h-6',
  review: 'M12 2l8 4v6c0 5-3.5 8-8 10-4.5-2-8-5-8-10V6zM9 12l2 2 4-4',
  spark,
  stop: 'M6 6h12v12H6z',
  tool: 'M14 6a4 4 0 0 1 5-3l-3 3 2 2 3-3a4 4 0 0 1-5 5l-8 9a2 2 0 0 1-3-3z',
}
export type Icon = keyof typeof paths

export const icon = (name: Icon, size = 16) => h('svg', {
  width: size, height: size, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor',
  'stroke-width': name === 'more' ? 3 : 1.7, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': true,
}, [h('path', { d: paths[name] })])
