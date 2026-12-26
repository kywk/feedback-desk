import { h, nextTick, ref, shallowRef } from 'vue'
import type { Attachment, Case, Draft, Message } from './api'
import { gallery, picker } from './media.ts'
import { button, date, type View } from './tickets.ts'

type Mode = '公開留言' | '內部討論' | '內部草稿' | '編輯留言'
type Run = (action: () => Promise<void>) => void

// Mark only a successfully loaded conversation. Rebuild all write handlers
// against the fresh ticket, without acknowledging any intervening activity.
export async function openThread(current: Case, build: (ticket: Case) => ReturnType<typeof thread>,
  active: () => boolean) {
  const value = await build(current)
  if (!active() || !current.markRead) return { current, value }
  await current.markRead()
  const updated = await current.reload()
  return { current: updated, value: await build(updated) }
}

// Keep album order and the original objects required by download authorization.
function entryFiles(entries: (Draft | Message)[], files: Attachment[]) {
  const groups = new Map<Draft | Message, Attachment[]>()
  const targets = new Map<string, Attachment[][]>()
  for (const entry of entries) {
    const group: Attachment[] = []
    groups.set(entry, group)
    for (const id of new Set(entry.attachmentIds)) {
      const buckets = targets.get(id)
      if (buckets) buckets.push(group)
      else targets.set(id, [group])
    }
  }
  for (const file of files) {
    for (const group of targets.get(file.attachmentId) ?? []) group.push(file)
  }
  return groups
}

export async function thread(current: Case, team: boolean, viewer: string, run: Run,
  reload: () => Promise<void>, fail: (error: unknown) => void, previous: string[]) {
  const { messages, drafts } = await current.conversation(team)
  const album = await current.files(team)
  const ids = album.items.map(a => a.attachmentId)
  const known = new Set(previous)
  const fresh = ref(ids.some(id => !known.has(id)))
  const files = entryFiles([...messages, ...drafts], album.items)
  const media = gallery(album, fail, file => {
    const parent = file.draftId ? drafts.find(d => d.draftId === file.draftId) :
      messages.find(m => m.commentId === file.commentId)
    return parent ? [file.draftId ? '內部草稿' : '留言', parent.authorName, date(parent.occurredAt)].join(' · ') : '報案附件'
  })
  const albumPage = ref(false)
  let scroll = 0
  function toggle() {
    const panel = document.querySelector('dialog.panel')
    if (!albumPage.value) scroll = panel?.scrollTop ?? 0
    albumPage.value = !albumPage.value
    fresh.value = false
    nextTick(() => { if (panel) panel.scrollTop = albumPage.value ? 0 : scroll })
  }

  const mode = ref<Mode>('公開留言')
  const body = ref('')
  const editing = shallowRef<Draft | Message>()
  const retained = ref<string[]>([])
  let uploaded: string[] | undefined
  const input = picker(() => { uploaded = undefined })
  const confirm = shallowRef<{ title: string, action: () => Promise<unknown> }>()
  function ask(title: string, action: () => Promise<unknown>) {
    confirm.value = { title, action }
  }
  function write(action: () => Promise<unknown>) {
    confirm.value = undefined
    run(async () => {
      await action()
      await reload()
    })
  }
  function compose(item?: Draft | Message) {
    editing.value = item
    mode.value = !item ? '公開留言' : 'draftId' in item ? '內部草稿' : '編輯留言'
    body.value = item?.body ?? ''
    retained.value = item?.attachmentIds ?? []
    uploaded = undefined
    input.files.value = []
    nextTick(() => document.querySelector<HTMLTextAreaElement>('.compose textarea')?.focus())
  }
  function send() {
    const text = body.value
    if (!text.trim()) return
    const item = editing.value
    write(async () => {
      if (item && 'commentId' in item) return current.edit(item.commentId, text)
      uploaded ??= await current.upload(input.files.value)
      const attachmentIds = [...retained.value, ...uploaded]
      if (mode.value === '內部草稿') return current.save({ body: text, attachmentIds }, item?.draftId)
      return current.post({ body: text, attachmentIds, visibility: mode.value === '內部討論' ? 'internal' : 'public' })
    })
  }
  function entry(item: Message | Draft) {
    const draft = 'draftId' in item
    const manage = draft || (team ? item.authorKind === 'team' :
      item.authorKind === 'reporter' && item.authorRef === viewer)
    return h('article', { class: 'entry', key: draft ? item.draftId : item.commentId }, [
      h('strong', item.authorName), h('time', ' · ' + date(item.occurredAt)),
      !draft && item.visibility === 'internal' && h('small', '內部討論'),
      h('p', { class: 'original' }, item.body),
      media.tiles(files.get(item) ?? [], false, true),
      manage && h('div', { class: 'tools' }, [
        button('編輯', () => compose(item)),
        draft ? [
          button('捨棄', () => ask('捨棄草稿與附件', () => current.act(item.draftId, 'discard'))),
          button('公開發布', () => ask('公開發布草稿與附件', () => current.act(item.draftId, 'publish'))),
        ] : button('收回', () => ask('收回留言與附件', () => current.withdraw(item.commentId))),
      ]),
    ])
  }
  function render(view: View) {
    const panel = view === '面板'
    const albumView = () => [h('h2', '相簿（' + ids.length + '）'), media.tiles(album.items, false, panel)]
    const item = editing.value
    return [
      panel && albumPage.value ? albumView() : [
        !panel && ids.length > 0 && albumView(),
        h('div', { class: 'tools' }, [h('h2', '對話'), button('更新對話', () => {
          if (body.value || input.files.value.length) ask('放棄未儲存的內容並更新對話', async () => {})
          else run(reload)
        })]),
        ...messages.map(entry),
        team && h('section', { class: 'drafts' }, [h('h2', '內部草稿（僅團隊可見）'), ...drafts.map(entry)]),
        h('form', { class: 'compose', onSubmit: (e: Event) => { e.preventDefault(); send() } }, [
          team && !item && h('label', ['發送方式', h('select', {
            value: mode.value, onChange: (e: Event) => mode.value = (e.target as HTMLSelectElement).value as Mode,
          }, ['公開留言', '內部討論', '內部草稿'].map(m => h('option', m)))]),
          h('label', [mode.value, h('textarea', { rows: 3, required: true, value: body.value,
            onInput: (e: Event) => body.value = (e.target as HTMLTextAreaElement).value })]),
          item && 'draftId' in item && retained.value.map(id => h('div', [
            album.items.find(a => a.attachmentId === id)?.name,
            button('移除', () => retained.value = retained.value.filter(x => x !== id)),
          ])),
          mode.value !== '編輯留言' && input.render(),
          h('div', { class: 'tools' }, [
            item && button('取消編輯', () => compose()),
            h('button', { type: 'submit', class: 'primary', disabled: !body.value.trim() },
              mode.value === '內部草稿' ? '儲存草稿' : mode.value === '編輯留言' ? '儲存修改' : '送出' + mode.value),
          ]),
        ]),
      ],
      media.lightbox(),
      confirm.value && h('dialog', {
        onVnodeMounted: node => (node.el as HTMLDialogElement).showModal(),
        onCancel: () => confirm.value = undefined, onKeydown: (e: Event) => e.stopPropagation(),
      }, [h('h2', '確定要' + confirm.value.title + '嗎？'), h('div', { class: 'tools' }, [
        button('取消', () => confirm.value = undefined), button('確定', () => write(confirm.value!.action), true),
      ])]),
    ]
  }
  return { ids, render, albumPage, toggle, albumButton: () => button(albumPage.value ? '返回對話' :
    (fresh.value ? '新附件 · ' : '') + '相簿 ' + ids.length, toggle, fresh.value) }
}
