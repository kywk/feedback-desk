import { defineComponent, h, onBeforeUnmount, onMounted, onUnmounted, ref, shallowRef, type PropType } from 'vue'
import { observeAlbum } from './album-visibility.ts'
import type { album, Attachment } from './api'

export type Album = Awaited<ReturnType<typeof album>>
type Failure = (error: unknown) => void

function caption(name: string) {
  return h('span', { class: 'caption', title: name }, name)
}

// Object URLs belong to one mounted preview. Opening a remote file always reauthorizes it.
const Preview = defineComponent({
  props: {
    file: { type: Object as PropType<Attachment | File>, required: true },
    album: Object as PropType<Album>, full: Boolean,
    fail: Function as PropType<Failure>,
  },
  setup(props) {
    const file = props.file
    const type = file instanceof File ? file.type : file.mediaType
    const video = type.startsWith('video/')
    const image = /^image\/(png|jpeg|gif|webp|avif|bmp)$/i.test(type)
    const url = ref('')
    const failed = ref(false)
    let active = true
    async function download() {
      if (file instanceof File) return
      try {
        const blob = await props.album!.download(file)
        if (!active) return
        const link = document.createElement('a')
        link.href = URL.createObjectURL(blob.slice(0, blob.size, 'application/octet-stream'))
        link.download = file.name
        link.click()
        setTimeout(() => URL.revokeObjectURL(link.href), 1000)
      } catch (e) { if (active) props.fail?.(e) }
    }
    onMounted(async () => {
      if (!image && !video) return
      try {
        const blob = file instanceof File ? file : await props.album!.download(file)
        if (active) url.value = URL.createObjectURL(blob.slice(0, blob.size, type))
      } catch (e) {
        if (active) { failed.value = true; props.fail?.(e) }
      }
    })
    onUnmounted(() => {
      active = false
      if (url.value) URL.revokeObjectURL(url.value)
    })
    return () => [
      failed.value ? '無法讀取附件' : url.value && image ? h('img', { src: url.value, alt: file.name }) :
        url.value && video ? [h('video', { src: url.value, controls: props.full, preload: 'metadata',
          playsinline: true, autoplay: props.full }), !props.full && h('b', '▶')] :
          h('span', image || video ? '載入中…' : '檔案'),
      props.full && h('button', { type: 'button', onClick: download }, '下載附件'),
    ]
  },
})

export function picker(changed: () => void = () => {}) {
  const files = shallowRef<File[]>([])
  function add(list: FileList | null) {
    if (!list?.length) return
    files.value = [...files.value, ...Array.from(list)]
    changed()
  }
  return {
    files,
    render: () => h('div', {
      class: 'drop', onDragover: (e: DragEvent) => e.preventDefault(),
      onDrop: (e: DragEvent) => {
        e.preventDefault()
        if (!(e.currentTarget as HTMLElement).closest('fieldset:disabled')) add(e.dataTransfer?.files ?? null)
      },
    }, [
      h('label', ['選擇或拖曳附件至此', h('input', { type: 'file', multiple: true, onChange: (e: Event) => {
        const input = e.target as HTMLInputElement
        add(input.files)
        input.value = ''
      } })]),
      h('div', { class: 'tiles' }, files.value.map((file, i) => h('div', { class: 'tile', key: i }, [
        h(Preview, { file, key: files.value.length + '-' + i }), caption(file.name),
        h('button', { type: 'button', onClick: () => {
          files.value = files.value.filter((_, n) => n !== i)
          changed()
        } }, '移除'),
      ]))),
    ]),
  }
}

export function gallery(album: Album, fail: Failure, source: (a: Attachment) => string = a =>
  a.draftId ? '內部草稿' : a.commentId ? '留言附件' : '報案附件') {
  const index = ref(-1)
  const expanded = ref(false)
  const items = album.items
  function move(step: number) { index.value = (index.value + step + items.length) % items.length }
  function close() { index.value = -1 }
  function tiles(subset = items, compact = false, all = false) {
    const limit = all || (!compact && expanded.value) ? subset.length : 3
    return h('div', { class: compact ? 'tiles compact' : 'tiles' }, [
      ...subset.slice(0, limit).map(file => h('button', {
        type: 'button', class: 'tile', key: file.attachmentId, title: file.name,
        'aria-label': '開啟 ' + file.name, onClick: () => index.value = items.indexOf(file),
      }, [h(Preview, { file, album, fail }), !compact && caption(file.caption || file.name)])),
      !all && subset.length > 3 && h('button', { type: 'button',
        onClick: () => { if (compact) index.value = 3; else expanded.value = !expanded.value },
      }, compact ? '+' + (subset.length - 3) : expanded.value ? '收合' : '顯示全部'),
    ])
  }
  function lightbox() {
    const file = items[index.value]
    if (!file) return
    return h('dialog', {
      class: 'lightbox', 'aria-label': '附件預覽',
      onVnodeMounted: node => (node.el as HTMLDialogElement).showModal(),
      onCancel: close, onClick: (e: Event) => { if (e.target === e.currentTarget) close() },
      onKeydown: (e: KeyboardEvent) => {
        e.stopPropagation()
        if (e.key === 'ArrowLeft') move(-1)
        if (e.key === 'ArrowRight') move(1)
      },
    }, [h('div', [
      h('div', { class: 'tools' }, [
        h('button', { type: 'button', onClick: () => move(-1) }, '上一個'),
        (index.value + 1) + ' / ' + items.length,
        h('button', { type: 'button', onClick: () => move(1) }, '下一個'),
        h('button', { type: 'button', onClick: close }, '關閉'),
      ]),
      h(Preview, { file, album, full: true, fail, key: file.attachmentId }),
      h('strong', file.name), h('p', source(file)),
    ])])
  }
  return { tiles, lightbox }
}

const watchAlbum = observeAlbum(globalThis.IntersectionObserver)

export const RowAlbum = defineComponent({
  props: {
    load: { type: Function as PropType<() => Promise<Album>>, required: true },
    fail: { type: Function as PropType<Failure>, required: true },
  },
  setup(props) {
    const loaded = shallowRef<ReturnType<typeof gallery>>()
    const placeholder = shallowRef<HTMLElement>()
    const failed = ref(false)
    let active = true
    let stop: (() => void) | undefined

    async function load() {
      try {
        const result = await props.load()
        if (active) loaded.value = gallery(result, props.fail)
      } catch (e) {
        if (!active) return
        failed.value = true
        props.fail(e)
      }
    }
    onMounted(() => { stop = watchAlbum(placeholder.value!, load) })
    onBeforeUnmount(() => {
      active = false
      stop?.()
    })
    return () => {
      if (failed.value) return null
      if (!loaded.value) return h('div', { ref: placeholder, class: 'compact album-placeholder', 'aria-hidden': true })
      return [loaded.value.tiles(undefined, true), loaded.value.lightbox()]
    }
  },
})
