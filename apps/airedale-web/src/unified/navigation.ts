import { computed, defineComponent, h, nextTick, onMounted, onUnmounted, ref, type PropType } from 'vue'
import { button, select, type Option } from './controls.ts'
import { icon } from './icons.ts'
import { Preferences } from './preferences.ts'
import type { Page } from './routes.ts'
import { common } from '../locales/common.ts'
import { copy, pages, sections } from '../locales/navigation.ts'
import mark from '../brand/mark.svg'

const panelPaths = {
  'panel-close': 'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2ZM9 3v18m6-12-3 3 3 3',
  'panel-open': 'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2ZM9 3v18m4-12 3 3-3 3',
}
export type Groups = Partial<Record<keyof typeof sections, Page[]>>
export function groups(team: boolean, admin: boolean): Groups {
  return {
    start: ['home'],
    reporting: ['new', 'reports'],
    workbench: team ? ['todo', 'tickets', 'handoffs', 'cases'] : [],
    ai: team ? ['tasks', 'reviews', 'runs'] : [],
    knowledge: team ? ['knowledge', 'documents'] : [],
    analytics: team ? ['metrics'] : [],
    settings: [...(admin ? ['settings', 'sources', 'system'] as const : []), 'profile'],
  }
}
export const Sidebar = defineComponent({
  props: {
    // Pages without an entry, such as in the preview, bring their own title.
    page: { type: String, required: true },
    pageTitle: { type: String, required: true },
    org: { type: String, required: true },
    space: { type: String, required: true },
    groups: { type: Object as PropType<Groups>, required: true },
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
    const drawerOpen = ref(false)
    const expanded = computed(() => narrow.value ? drawerOpen.value : !compact.value)
    const settings = ref<HTMLElement>()
    const settingsOpen = ref(false)
    function dismiss(event: Event) {
      const target = event.target as Node
      // Safari does not focus a clicked button. Focus falls back to the drawer around the menu.
      if (event.type === 'focusin' && target.contains(settings.value ?? null)) return
      if (!settings.value?.contains(target)) settingsOpen.value = false
    }
    function escape(event: KeyboardEvent) {
      if (event.key !== 'Escape' || !settingsOpen.value) return
      event.preventDefault()
      settingsOpen.value = false
      settings.value?.querySelector('button')?.focus()
    }
    onMounted(() => document.addEventListener('keydown', escape))
    onUnmounted(() => document.removeEventListener('keydown', escape))
    for (const event of ['pointerdown', 'focusin']) {
      onMounted(() => document.addEventListener(event, dismiss))
      onUnmounted(() => document.removeEventListener(event, dismiss))
    }
    function resize() {
      settingsOpen.value = false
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
        drawerOpen.value = true
      } else {
        compact.value = !compact.value
        sessionStorage.setItem(p.preferenceKey, compact.value ? 'compact' : 'full')
      }
    }
    function toggleSettings(event: MouseEvent) {
      settingsOpen.value = !settingsOpen.value
      if (settingsOpen.value && event.detail === 0)
        nextTick(() => settings.value?.querySelector<HTMLButtonElement>('.rail-menu button')?.focus())
    }
    function moveFocus(event: KeyboardEvent) {
      if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
      const items = Array.from((event.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>(':scope > button'))
      const index = items.indexOf(event.target as HTMLButtonElement)
      if (index < 0) return
      event.preventDefault()
      items.at((index + (event.key === 'ArrowDown' ? 1 : -1)) % items.length)?.focus()
    }
    function link(name: Page | 'menu' | 'switch', click: (event: MouseEvent) => void, small: boolean) {
      const trigger = name === 'menu'
      const label = trigger ? sections.settings : name === 'switch' ? copy.switchSpace : pages[name]
      const current = trigger ? p.groups.settings?.some(page => page === p.page) && !settingsOpen.value : p.page === name
      return h(
        'button',
        {
          ref: name === 'switch' ? pickerTrigger : undefined,
          'aria-expanded': trigger ? settingsOpen.value : undefined,
          'aria-label': label,
          'aria-current': current ? (trigger ? 'location' : 'page') : undefined,
          onClick: trigger ? click : (event: MouseEvent) => {
            settingsOpen.value = false
            navigating = true
            drawer.value?.close()
            click(event)
          },
        },
        [
          icon(trigger ? 'sliders' : name, 20),
          !small && label,
        ],
      )
    }
    const choices = () => [
      select(common.organization, p.org, p.organizations, (v) => emit('org', v)),
      select(common.workspace, p.space, p.spaces, (v) => emit('space', v)),
      p.canChoose && button(copy.backToChoice, () => emit('choose')),
    ]
    const nav = (small: boolean) =>
      h('nav', { class: ['rail', { compact: small }], 'aria-label': copy.main }, [
        h(
          'button',
          {
            class: 'brand',
            'aria-label': copy.productHome,
            onClick: () => {
              navigating = true
              drawer.value?.close()
              emit('go', 'home')
            },
          },
          [h('img', { src: mark, alt: '', width: 38, height: 38 }), !small && 'Airedale'],
        ),
        h('div', { class: 'rail-links' }, [
          narrow.value && button(copy.close, () => drawer.value?.close()),
          small ? link('switch', () => picker.value?.showModal(), true) : choices(),
          ...(Object.keys(p.groups) as (keyof Groups)[]).flatMap(name => {
            const items = p.groups[name]!
            return name !== 'settings' && items.length
              ? [
                  sections[name] && !small && h('small', sections[name]),
                  ...items.map((item) => link(item, () => emit('go', item), small)),
                ]
              : []
          }),
        ]),
        !!p.groups.settings?.length && h('div', { class: 'rail-footer', ref: settings }, [
          link('menu', toggleSettings, small),
          settingsOpen.value && h('div', { class: 'rail-menu', onKeydown: moveFocus, role: 'group', 'aria-label': sections.settings },
            [...p.groups.settings.map(item => link(item, () => emit('go', item), false)), h(Preferences)]),
        ]),
      ])
    return () =>
      h('div', { class: 'layout' }, [
        narrow.value
          ? h(
              'dialog',
              {
                ref: drawer,
                class: 'drawer',
                'aria-label': copy.title,
                onClose: () => {
                  drawerOpen.value = false
                  settingsOpen.value = false
                  if (!navigating) nextTick(() => toggle.value?.focus())
                },
                onClick: (e: MouseEvent) => {
                  if (e.target === drawer.value) drawer.value?.close()
                },
              },
              [nav(false)],
            )
          : nav(compact.value),
        h('dialog', { ref: picker, onClose: () => pickerTrigger.value?.focus(), 'aria-label': copy.switchSpace }, [
          h('div', { class: 'stack' }, [...choices(), button(common.complete, () => picker.value?.close())]),
        ]),
        h('div', { class: 'body' }, [
          h('header', { class: 'bar' }, [
            h(
              'button',
              {
                ref: toggle,
                class: 'rail-toggle',
                'aria-label': narrow.value ? (drawerOpen.value ? copy.drawerClose : copy.drawerOpen) : compact.value ? copy.expand : copy.collapse,
                'aria-expanded': expanded.value,
                onClick: switchNav,
              },
              h('svg', {
                width: 22, height: 22, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor',
                'stroke-width': 1.8, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': true,
              }, [
                h('path', { d: panelPaths[expanded.value ? 'panel-close' : 'panel-open'] }),
              ]),
            ),
            h('strong', p.spaceName ?? p.space),
            h('span', copy.at(p.pageTitle)),
            h('div', { class: 'grow' }),
            button(copy.signOut, () => emit('logout')),
          ]),
          slots.default?.(),
        ]),
      ])
  },
})
