import { defineComponent, h, nextTick, onMounted, onUnmounted, ref, type PropType } from 'vue'
import { button, select, type Option } from './controls.ts'
import mark from '../brand/mark.svg'

const icons = {
  首頁: 'M3 10l9-7 9 7v11h-6v-7H9v7H3z',
  我要報案: 'M12 4v16M4 12h16',
  我的報案: 'M5 3h14v18H5zM9 8h6M9 12h6M9 16h4',
  我的待辦: 'M4 12l5 5L20 6',
  全部工單: 'M4 5h16v14H4zM4 10h16M4 15h16',
  待人工介入: 'M12 3L2 20h20zM12 9v4M12 16v1',
  問題案例: 'M3 6h7l2 2h9v12H3z',
  AI任務: 'M12 2l3 7 7 3-7 3-3 7-3-7-7-3 7-3z',
  待審查: 'M10 3a7 7 0 1 0 .01 0M15 15l6 6',
  執行紀錄: 'M12 3a9 9 0 1 0 .01 0M12 7v6l4 2',
  問題知識: 'M12 6L3 4v14l9 2 9-2V4zM12 6v14',
  文件與規格: 'M6 3h9l4 4v14H6zM10 12h5M10 16h5',
  工作區營運與AI成效: 'M4 4v16h17M9 15v-4M14 15V6M19 15V9',
  工作區設定: 'M12 3a9 9 0 1 0 .01 0M12 9a3 3 0 1 0 .01 0',
  整合與來源: 'M3 12h18M7 8l-4 4 4 4M17 8l4 4-4 4',
  系統管理: 'M12 2l8 4v7l-8 9-8-9V6z',
  個人設定: 'M12 3a4 4 0 1 0 .01 0M4 21a8 8 0 0 1 16 0',
  切換組織與工作區: 'M4 8h16l-4-4M20 16H4l4 4',
}
export function groups(team: boolean, admin: boolean) {
  return {
    '': ['首頁'],
    報案中心: ['我要報案', '我的報案'],
    處理工作台: team ? ['我的待辦', '全部工單', '待人工介入', '問題案例'] : [],
    'AI 協作': team ? ['AI 任務', '待審查', '執行紀錄'] : [],
    知識庫: team ? ['問題知識', '文件與規格'] : [],
    報表與統計: team ? ['工作區營運與 AI 成效'] : [],
    設定: [...(admin ? ['工作區設定', '整合與來源', '系統管理'] : []), '個人設定'],
  }
}
export const Sidebar = defineComponent({
  props: {
    page: { type: String, required: true },
    org: { type: String, required: true },
    space: { type: String, required: true },
    groups: { type: Object as PropType<Record<string, string[]>>, required: true },
    preferenceKey: { type: String, default: 'airedale.sidebar' },
    organizations: { type: Array as PropType<Option[]>, required: true },
    spaceName: String,
    canChoose: Boolean,
    spaces: { type: Array as PropType<Option[]>, required: true },
  },
  emits: ['go', 'org', 'space', 'logout', 'choose'],
  setup(p, { emit, slots }) {
    const mobile = matchMedia('(max-width:960px)')
    const wide = matchMedia('(min-width:1280px)')
    const drawer = ref<HTMLDialogElement>()
    const toggle = ref<HTMLButtonElement>()
    const narrow = ref(mobile.matches)
    const preference = () => sessionStorage.getItem(p.preferenceKey)
    const compact = ref(preference() ? preference() === 'compact' : !wide.matches)
    const picker = ref<HTMLDialogElement>()
    function resize() {
      drawer.value?.close()
      picker.value?.close()
      narrow.value = mobile.matches
      if (!preference()) compact.value = !wide.matches
    }
    for (const query of [mobile, wide]) {
      onMounted(() => query.addEventListener('change', resize))
      onUnmounted(() => query.removeEventListener('change', resize))
    }
    let navigating = false
    const pickerTrigger = ref<HTMLButtonElement>()
    function switchNav() {
      if (narrow.value) {
        navigating = false
        drawer.value?.showModal()
      } else {
        compact.value = !compact.value
        sessionStorage.setItem(p.preferenceKey, compact.value ? 'compact' : 'full')
      }
    }
    function link(label: string, click: () => void, small: boolean) {
      const d = icons[label.replaceAll(' ', '') as keyof typeof icons]
      return h(
        'button',
        {
          ref: label === '切換組織與工作區' ? pickerTrigger : undefined,
          title: label,
          'aria-label': label,
          'aria-current': p.page === label ? 'page' : undefined,
          onClick: () => {
            navigating = true
            drawer.value?.close()
            click()
          },
        },
        [
          h(
            'svg',
            {
              width: 20,
              height: 20,
              viewBox: '0 0 24 24',
              fill: 'none',
              stroke: 'currentColor',
              'stroke-width': 1.7,
              'stroke-linecap': 'round',
              'stroke-linejoin': 'round',
              'aria-hidden': true,
            },
            [h('path', { d })],
          ),
          !small && label,
        ],
      )
    }
    const choices = () => [
      select('組織', p.org, p.organizations, (v) => emit('org', v)),
      select('工作區', p.space, p.spaces, (v) => emit('space', v)),
      p.canChoose && button('返回選區管理', () => emit('choose')),
    ]
    const nav = (small: boolean) =>
      h('nav', { class: ['rail', { compact: small }], 'aria-label': '主導覽' }, [
        h(
          'button',
          {
            class: 'brand',
            'aria-label': 'Airedale 工作區首頁',
            onClick: () => {
              navigating = true
              drawer.value?.close()
              emit('go', '首頁')
            },
          },
          [h('img', { src: mark, alt: '', width: 32 }), !small && 'Airedale'],
        ),
        narrow.value && button('關閉導覽', () => drawer.value?.close()),
        small ? link('切換組織與工作區', () => picker.value?.showModal(), true) : choices(),
        ...Object.entries(p.groups).flatMap(([name, items]) =>
          items.length
            ? [
                name && !small && h('small', name),
                ...items.map((item) => link(item, () => emit('go', item), small)),
              ]
            : [],
        ),
      ])
    return () =>
      h('div', { class: 'layout' }, [
        narrow.value
          ? h(
              'dialog',
              {
                ref: drawer,
                class: 'drawer',
                'aria-label': '導覽',
                onClose: () => {
                  if (!navigating) nextTick(() => toggle.value?.focus())
                },
                onClick: (e: MouseEvent) => {
                  if (e.target === drawer.value) drawer.value?.close()
                },
              },
              [nav(false)],
            )
          : nav(compact.value),
        h('dialog', { ref: picker, onClose: () => pickerTrigger.value?.focus(), 'aria-label': '切換組織與工作區' }, [
          h('div', { class: 'stack' }, [...choices(), button('完成', () => picker.value?.close())]),
        ]),
        h('div', { class: 'body' }, [
          h('header', { class: 'bar' }, [
            h(
              'button',
              {
                ref: toggle,
                'aria-label': '切換側欄',
                'aria-expanded': narrow.value ? undefined : !compact.value,
                onClick: switchNav,
              },
              '☰',
            ),
            h('strong', p.spaceName ?? p.space),
            h('span', '／ ' + p.page),
            h('div', { class: 'grow' }),
            button('登出', () => emit('logout')),
          ]),
          slots.default?.(),
        ]),
      ])
  },
})
