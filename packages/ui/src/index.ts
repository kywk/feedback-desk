import { defineComponent, h, type PropType } from 'vue'

type Ticket = { summary: string; description: string; issueType?: string }

export const TicketPreview = defineComponent({
  props: {
    service: { type: String, required: true },
    ticket: { type: Object as PropType<Ticket>, required: true },
  },
  setup(props) {
    return () => h('main', { class: 'ticket-preview' }, [
      h('header', [h('strong', props.service), h('span', '契約範例')]),
      h('h1', '建立工單'),
      h('code', 'POST /api/v1/workspaces/{workspaceId}/tickets'),
      h('dl', [
        h('dt', '摘要'), h('dd', props.ticket.summary),
        h('dt', '說明'), h('dd', props.ticket.description),
        h('dt', '問題類型'), h('dd', props.ticket.issueType ?? '未指定'),
      ]),
      h('footer', 'createTicket · 僅預覽，未送出工單'),
    ])
  },
})

export function loginPoster(product: string, tagline: string, src: string) {
  return h('div', { class: 'login-poster' }, [
    h('img', { src, alt: '' }),
    h('strong', product),
    h('span', tagline),
  ])
}
