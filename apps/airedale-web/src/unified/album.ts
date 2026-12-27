import { defineComponent, h, nextTick, onMounted, onUnmounted, ref, shallowRef, type PropType } from 'vue'
import { observeAlbum } from '../album-visibility.ts'
import { ApiError, id, type Schema } from './api.ts'
import { button } from './controls.ts'
import { album, type FileInfo } from './desk-data.ts'
import type { PageContext } from './views.ts'
import type { WorkspaceRequest } from './intake.ts'
import { image, video } from './upload.ts'
import './upload.css'

async function publicFiles(request: WorkspaceRequest, ticketId: string, signal: AbortSignal) {
  const files: FileInfo[] = []
  const seen = new Set<string>()
  let cursor = ''
  do {
    signal.throwIfAborted()
    const query: string = cursor ? '?' + new URLSearchParams({ cursor }) : ''
    const options = { method: 'GET', signal } as const
    const { data } = await request<Schema['ReportingAttachmentPage']>('/tickets/' + id(ticketId) + '/attachments' + query, options)
    signal.throwIfAborted()
    for (const file of data.items) {
      if (file.visibility !== 'public' || file.draftId) continue
      id(file.attachmentId)
      files.push(file)
    }
    cursor = data.nextCursor ?? ''
    if (seen.has(cursor)) throw new ApiError(503)
    seen.add(cursor)
  } while (cursor)
  return files
}

const observe = observeAlbum(globalThis.IntersectionObserver)

export const Album = defineComponent({
  props: {
    ctx: Object as PropType<PageContext>,
    request: Function as PropType<WorkspaceRequest>,
    signal: Object as PropType<AbortSignal>,
    ticketId: { type: String, required: true },
    compact: Boolean,
  },
  emits: ['denied'],
  setup(p, { emit }) {
    const scope = p.ctx ?? p
    if (!scope.request || !scope.signal) throw new ApiError(403)
    const request = scope.request
    const parent = scope.signal
    const root = ref<HTMLElement>()
    const dialog = ref<HTMLDialogElement>()
    const files = shallowRef<FileInfo[]>([])
    const thumbs = ref<Record<string, string>>({})
    const message = ref('載入附件中…')
    const index = ref(0)
    const url = ref('')
    const error = ref(false)
    const saving = ref(false)
    const controller = new AbortController()
    const signal = AbortSignal.any([parent, controller.signal])
    let stop: (() => void) | undefined
    let generation = 0
    let trigger: HTMLElement | null = null

    async function download(file: FileInfo) {
      signal.throwIfAborted()
      const path = '/tickets/' + id(p.ticketId) + '/attachments/' + id(file.attachmentId)
      const options = { download: true, signal }
      const { data } = await request<Blob>(path, options)
      signal.throwIfAborted()
      const type = image.test(file.mediaType) || video.test(file.mediaType) ? file.mediaType : 'application/octet-stream'
      return URL.createObjectURL(data.slice(0, data.size, type))
    }
    function reset() {
      generation++
      if (url.value) URL.revokeObjectURL(url.value)
      url.value = ''
      error.value = false
      saving.value = false
    }
    function clear() {
      reset()
      dialog.value?.close()
      Object.values(thumbs.value).forEach(src => URL.revokeObjectURL(src))
      thumbs.value = {}
      files.value = []
    }
    function denied(e: unknown) {
      if (signal.aborted) return true
      if (!(e instanceof ApiError) || ![401, 403, 404, 410].includes(e.status)) return false
      clear()
      message.value = '附件已撤回或無權讀取，請重新整理。'
      controller.abort()
      if (e.status === 401 || e.status === 403) emit('denied')
      return true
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
        if (!signal.aborted && current === generation) url.value = fresh
        else URL.revokeObjectURL(fresh)
      } catch (e) {
        if (!denied(e) && current === generation) error.value = true
      }
    }
    async function save(file: FileInfo) {
      if (saving.value) return
      saving.value = true
      const current = generation
      try {
        const fresh = await download(file)
        try {
          if (current !== generation || signal.aborted) return
          const link = document.createElement('a')
          link.href = fresh
          link.download = file.name
          link.click()
        } finally {
          setTimeout(() => URL.revokeObjectURL(fresh), 1000)
        }
      } catch (e) {
        if (!denied(e) && current === generation) {
          reset()
          error.value = true
        }
      } finally {
        if (current === generation) saving.value = false
      }
    }
    async function load() {
      try {
        const list = p.ctx ? await album(p.ctx, p.ticketId, signal) : await publicFiles(request, p.ticketId, signal)
        signal.throwIfAborted()
        files.value = list
        message.value = files.value.length ? '' : '沒有可檢視的附件'
        for (const f of files.value.slice(0, 3)) {
          if (!image.test(f.mediaType)) continue
          try {
            const src = await download(f)
            if (signal.aborted) {
              URL.revokeObjectURL(src)
              return
            }
            thumbs.value[f.attachmentId] = src
          } catch (e) { if (denied(e)) return }
        }
      } catch (e) { if (!denied(e)) message.value = '無法讀取附件，請重新整理。' }
    }
    parent.addEventListener('abort', clear, { signal: controller.signal })
    onMounted(() => {
      if (p.compact) stop = observe(root.value!, load)
      else load()
    })
    onUnmounted(() => {
      controller.abort()
      stop?.()
      clear()
    })

    return () => {
      const file = files.value[index.value]
      const many = files.value.length > 1
      const move = (step: number) => show(index.value + step)
      return h('div', { ref: root, class: 'row attachments', 'aria-label': '附件' }, [
        message.value && h('small', { role: 'status' }, message.value),
        ...files.value.slice(0, p.compact ? 3 : undefined).map((f, i) => {
          const name = (f.visibility === 'internal' ? '內部附件 ' : '附件 ') + f.name
          return h('button', {
            type: 'button', title: name, 'aria-label': name, onClick: (e: MouseEvent) => open(e, i),
          }, [
            thumbs.value[f.attachmentId] ? h('img', { src: thumbs.value[f.attachmentId], alt: '' }) : '▤',
            !p.compact && h('span', { class: 'upload-name' }, name),
          ])
        }),
        p.compact && files.value.length > 3 && h('button', { type: 'button', onClick: (e: MouseEvent) => open(e, 3) }, '另有 ' + (files.value.length - 3) + ' 件'),
        h('dialog', {
          ref: dialog, class: 'preview-file', 'aria-label': '附件預覽',
          onClick(e: MouseEvent) {
            if (e.target !== dialog.value) return
            const box = dialog.value!.getBoundingClientRect()
            if (e.clientX < box.left || e.clientX > box.right || e.clientY < box.top || e.clientY > box.bottom)
              dialog.value!.close()
          },
          onClose: () => { reset(); nextTick(() => trigger?.focus({ preventScroll: true })) },
          onKeydown(e: KeyboardEvent) {
            if (e.target instanceof HTMLVideoElement || !many || !['ArrowLeft', 'ArrowRight'].includes(e.key)) return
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
              video.test(file.mediaType) && h('video', { src: url.value, controls: true, playsinline: true }),
              button(saving.value ? '下載中…' : '下載附件', () => save(file), false, saving.value),
            ],
        ]),
      ])
    }
  },
})
