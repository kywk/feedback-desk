import { defineComponent, h, nextTick, onBeforeUnmount, ref, shallowRef } from 'vue'
import { button, select } from '../unified/controls.ts'
import { Desk } from '../unified/desk.ts'
import { Sidebar } from '../unified/navigation.ts'
import { pages, permitted, type Page } from '../unified/routes.ts'
import type { PageContext } from '../unified/views.ts'
import { roleNames } from '../locales/preview.ts'
import { decisions } from './decisions.ts'
import { copy } from '../locales/preview-decisions.ts'

// Synthetic people, like the rest of the case data.
const names = { engineer: '工程師', reviewer: '審查人員' }

export const DecisionPreview = defineComponent({
  emits: ['exit'],
  setup(_, { emit, slots }) {
    const fixture = decisions()
    const { workspaceId, organizationId, userId, space } = fixture
    const role = ref('engineer')
    const ctx = shallowRef<PageContext>()
    let version = 0, controller: AbortController
    const go: PageContext['go'] = (page, filter, ticketId) => {
      controller?.abort()
      version++
      controller = new AbortController()
      const roles: PageContext['workspace']['roles'] = role.value === 'engineer' ? ['developer'] : ['reviewer']
      const { signal } = controller
      ctx.value = {
        page: page === 'home' ? roles.includes('developer') ? 'todo' : 'reviews' : page,
        filter, ticketId, signal, go, desk: {}, allowed: permitted(roles, false),
        principal: { userId, workspaceId, organizationId, kind: 'human', displayName: names[role.value as keyof typeof names], platformAdmin: false },
        workspace: { workspaceId, organizationId, roles, autoTriage: true, missing: [], state: 'active', name: '決策演練', slug: 'demo' },
        request: fixture.connect(roles, signal),
      }
      if (typeof document !== 'undefined') nextTick(() => document.querySelector<HTMLElement>('h1')?.focus())
    }
    go('home')
    onBeforeUnmount(() => controller.abort())
    return () => {
      const context = ctx.value!
      const developer = context.allowed.has('todo')
      return h(Sidebar, {
        page: context.page, pageTitle: pages[context.page], org: '晨光實驗室', space: '決策演練', preferenceKey: 'airedale.preview.sidebar',
        organizations: ['晨光實驗室'], spaces: ['決策演練'],
        groups: developer ? { workbench: ['todo', 'handoffs'] } : { ai: ['reviews'] },
        onGo: (page: Page) => go(page), onLogout: () => emit('exit'),
      }, { default: () => h('main', { class: 'stack' }, [
        slots.default?.(),
        h('div', { class: 'tools row' }, [
          select(copy.switchRole, role.value, (['engineer', 'reviewer'] as const).map(value => ({ value, label: roleNames[value] })), value => { fixture.clearPrivate(); role.value = value; go('home') }),
          developer ? [
            button(space.ai ? copy.disableAi : copy.enableAi, () => { space.ai = !space.ai; go(context.page, undefined, context.ticketId) }),
            button(copy.simulateStop, () => { fixture.stop(); go(context.page, undefined, context.ticketId) }),
            h('small', copy.userId(userId)),
          ] : button(copy.simulateRevision, fixture.expire),
        ]),
        h('h1', { tabindex: -1 }, pages[context.page]),
        h(Desk, { key: version, ctx: context }),
      ]) })
    }
  },
})
