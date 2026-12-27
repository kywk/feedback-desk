import { defineComponent, h, nextTick, onBeforeUnmount, ref, shallowRef } from 'vue'
import { button, select } from '../unified/controls.ts'
import { Desk } from '../unified/desk.ts'
import { Sidebar } from '../unified/navigation.ts'
import { pages, pageFor, permitted } from '../unified/routes.ts'
import type { PageContext } from '../unified/views.ts'
import { decisions } from './decisions.ts'

export const DecisionPreview = defineComponent({
  emits: ['exit'],
  setup(_, { emit, slots }) {
    const fixture = decisions()
    const { workspaceId, organizationId, userId, space } = fixture
    const role = ref('工程師')
    const ctx = shallowRef<PageContext>()
    let version = 0, controller: AbortController
    const go: PageContext['go'] = (page, filter, ticketId) => {
      controller?.abort()
      version++
      controller = new AbortController()
      const roles: PageContext['workspace']['roles'] = role.value === '工程師' ? ['developer'] : ['reviewer']
      const { signal } = controller
      ctx.value = {
        page: page === 'home' ? roles.includes('developer') ? 'todo' : 'reviews' : page,
        filter, ticketId, signal, go, desk: {}, allowed: permitted(roles, false),
        principal: { userId, workspaceId, organizationId, kind: 'human', displayName: role.value, platformAdmin: false },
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
        page: pages[context.page], org: '晨光實驗室', space: '決策演練', preferenceKey: 'airedale.preview.sidebar',
        organizations: ['晨光實驗室'], spaces: ['決策演練'],
        groups: developer ? { 處理工作台: [pages.todo, pages.handoffs] } : { 'AI 協作': [pages.reviews] },
        onGo: (name: string) => go(pageFor(name)!), onLogout: () => emit('exit'),
      }, { default: () => h('main', { class: 'stack' }, [
        slots.default?.(),
        h('div', { class: 'tools row' }, [
          select('切換角色', role.value, ['工程師', '審查人員'], value => { fixture.clearPrivate(); role.value = value; go('home') }),
          developer ? [
            button(space.ai ? '停用 AI' : '啟用 AI', () => { space.ai = !space.ai; go(context.page, undefined, context.ticketId) }),
            button('模擬停止及釋放收據', () => { fixture.stop(); go(context.page, undefined, context.ticketId) }),
            h('small', '本人 ID · ' + userId),
          ] : button('模擬方案改版', fixture.expire),
        ]),
        h('h1', { tabindex: -1 }, pages[context.page]),
        h(Desk, { key: version, ctx: context }),
      ]) })
    }
  },
})
