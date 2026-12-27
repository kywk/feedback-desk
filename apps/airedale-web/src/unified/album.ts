import { defineComponent, h, nextTick, onMounted, onUnmounted, ref, shallowRef, type PropType } from 'vue'
import { observeAlbum } from '../album-visibility.ts'
import { id } from './api.ts'
import { button } from './controls.ts'
import { album, type FileInfo } from './desk-data.ts'
import type { PageContext } from './views.ts'

const observe = observeAlbum(globalThis.IntersectionObserver)
const image = /^image\/(png|jpeg|gif|webp)$/
const video = /^video\/(mp4|webm)$/

export const Album = defineComponent({
  props: {
    ctx: { type: Object as PropType<PageContext>, required: true },
    ticketId: { type: String, required: true },
    compact: Boolean,
  },
  setup(p) {
    const root = ref<HTMLElement>()
    const dialog = ref<HTMLDialogElement>()
    const files = shallowRef<FileInfo[]>([])
    const thumbs = ref<Record<string, string>>({})
    const message = ref('載入附件中…')
    const index = ref(0)
    const url = ref('')
    const error = ref(false)
    const controller = new AbortController()
    const signal = AbortSignal.any([p.ctx.signal, controller.signal])
    let stop: (() => void) | undefined
    let generation = 0
    let trigger: HTMLElement | null = null

    async function download(file: FileInfo) {
      const path = '/tickets/' + id(p.ticketId) + '/attachments/' + id(file.attachmentId)
      const { data } = await p.ctx.request<Blob>(path, { download: true })
      signal.throwIfAborted()
      const type = image.test(file.mediaType) || video.test(file.mediaType) ? file.mediaType : 'application/octet-stream'
      return URL.createObjectURL(data.slice(0, data.size, type))
    }
    function reset() {
      generation++
      if (url.value) URL.revokeObjectURL(url.value)
      url.value = ''
      error.value = false
    }
    function open(e: MouseEvent, i: number) {
      trigger = e.currentTarget as HTMLElement
      show(i)
    }
    async function show(i: number) {
      reset()
      const current = generation
      index.value = (i + files.value.length) % files.value.length
      if (!dialog.value?.open) dialog.value?.showModal()
      try {
        const fresh = await download(files.value[index.value])
        if (current === generation) url.value = fresh
        else URL.revokeObjectURL(fresh)
      } catch {
        if (current === generation) error.value = true
      }
    }
    async function load() {
      try {
        files.value = await album(p.ctx, p.ticketId, signal)
        message.value = files.value.length ? '' : '沒有可檢視的附件'
        for (const f of files.value.slice(0, 3)) {
          if (!image.test(f.mediaType)) continue
          try { thumbs.value[f.attachmentId] = await download(f) }
          catch { if (signal.aborted) return }
        }
      } catch { message.value = '無法讀取附件，請重新整理。' }
    }
    onMounted(() => {
      if (p.compact) stop = observe(root.value!, load)
      else load()
    })
    onUnmounted(() => {
      controller.abort()
      stop?.()
      reset()
      Object.values(thumbs.value).forEach(src => URL.revokeObjectURL(src))
    })

    return () => {
      const file = files.value[index.value]
      const many = files.value.length > 1
      const move = (step: number) => show(index.value + step)
      return h('div', { ref: root, class: 'row attachments', 'aria-label': '附件' }, [
        message.value && h('small', message.value),
        ...files.value.slice(0, p.compact ? 3 : undefined).map((f, i) => {
          const name = (f.visibility === 'internal' ? '內部附件 ' : '附件 ') + f.name
          return h('button', {
            title: name, 'aria-label': name, onClick: (e: MouseEvent) => open(e, i),
          }, [
            thumbs.value[f.attachmentId] ? h('img', { src: thumbs.value[f.attachmentId], alt: '' }) : '▤',
            !p.compact && name,
          ])
        }),
        p.compact && files.value.length > 3 && h('button', { onClick: (e: MouseEvent) => open(e, 3) }, '另有 ' + (files.value.length - 3) + ' 件'),
        h('dialog', {
          ref: dialog, class: 'preview-file', 'aria-label': '附件預覽',
          onClose: () => { reset(); nextTick(() => trigger?.focus({ preventScroll: true })) },
          onKeydown(e: KeyboardEvent) {
            if (!many || !['ArrowLeft', 'ArrowRight'].includes(e.key)) return
            e.preventDefault()
            move(e.key === 'ArrowLeft' ? -1 : 1)
          },
        }, file && [
          h('div', { class: 'row' }, [
            button('關閉預覽', () => dialog.value?.close()),
            many && button('上一件', () => move(-1)), many && button('下一件', () => move(1)),
          ]),
          h('h2', { 'aria-live': 'polite' }, (index.value + 1) + ' / ' + files.value.length + ' · ' +
            (file.visibility === 'internal' ? '內部附件 · ' : '') + file.name),
          file.caption && h('p', file.caption),
          error.value ? h('p', { role: 'alert' }, '無法取得附件，請重新開啟。') :
            !url.value ? h('p', { role: 'status' }, '讀取中…') : [
              image.test(file.mediaType) && h('img', { src: url.value, alt: file.name }),
              video.test(file.mediaType) && h('video', { src: url.value, controls: true }),
              h('a', { href: url.value, download: file.name }, '下載附件'),
            ],
        ]),
      ])
    }
  },
})
