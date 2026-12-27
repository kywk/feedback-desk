import { defineComponent, h, nextTick, onMounted, onUnmounted, ref, watch, type PropType } from 'vue'
import { image, maxBytes, mediaType, video } from './upload.ts'
import './upload.css'

const Selection = defineComponent({
  props: { file: { type: File, required: true }, disabled: Boolean },
  emits: ['remove'],
  setup(p, { emit }) {
    const src = ref('')
    const type = ref('')
    watch(() => p.file, async (file, _, cleanup) => {
      let active = true
      cleanup(() => {
        active = false
        if (src.value) URL.revokeObjectURL(src.value)
        src.value = ''
      })
      type.value = ''
      try {
        const head = await file.slice(0, 512).arrayBuffer()
        if (!active) return
        type.value = mediaType(head)
        if (image.test(type.value) || video.test(type.value))
          src.value = URL.createObjectURL(file.slice(0, file.size, type.value))
      } catch {
        if (active) type.value = '無法讀取檔案'
      }
    }, { immediate: true })
    return () => h('li', [
      src.value && (image.test(type.value)
        ? h('img', { src: src.value, alt: p.file.name })
        : h('video', { src: src.value, controls: true, playsinline: true, preload: 'metadata', 'aria-label': p.file.name })),
      h('div', [
        h('strong', { title: p.file.name }, p.file.name),
        h('small', (type.value || '辨識中…') + ' · ' + Math.ceil(p.file.size / 1024) + ' KiB'),
      ]),
      h('button', { type: 'button', disabled: p.disabled, 'aria-label': '移除 ' + p.file.name,
        onClick: () => emit('remove') }, '移除'),
    ])
  },
})

export const UploadPicker = defineComponent({
  props: { files: { type: Array as PropType<File[]>, required: true }, disabled: Boolean },
  emits: { change: (_files: File[]) => true },
  setup(p, { emit }) {
    const input = ref<HTMLInputElement>()
    const error = ref('')
    function add(files: FileList) {
      if (p.disabled || !files.length) return
      const incoming = Array.from(files)
      const invalid = incoming.find(f => !f.name.trim() || !f.size || f.size > maxBytes)
      error.value = invalid ? '這批檔案尚未加入。請確認檔名、內容不為空且每件不超過 32 MiB。' : ''
      if (!invalid) emit('change', [...p.files, ...incoming])
    }
    function paste(e: ClipboardEvent) {
      if (!e.clipboardData?.files.length) return
      e.preventDefault()
      add(e.clipboardData.files)
    }
    function drag(e: DragEvent) {
      if (!e.dataTransfer?.types.includes('Files')) return
      e.preventDefault()
      if (e.type === 'drop') add(e.dataTransfer.files)
    }
    const listeners = new AbortController()
    onMounted(() => {
      const target = input.value!.form ?? input.value!.parentElement!
      const options = { signal: listeners.signal }
      target.addEventListener('paste', paste, options)
      target.addEventListener('dragover', drag, options)
      target.addEventListener('drop', drag, options)
    })
    onUnmounted(() => listeners.abort())
    function remove(i: number) {
      if (p.disabled) return
      error.value = ''
      emit('change', p.files.filter((_, index) => index !== i))
      nextTick(() => input.value?.focus({ preventScroll: true }))
    }
    return () => h('div', { class: 'upload-picker' }, [
      h('label', ['附件（選填）', h('input', {
        ref: input, type: 'file', multiple: true, disabled: p.disabled,
        onChange() {
          const el = input.value!
          if (el.files) add(el.files)
          el.value = ''
        },
      })]),
      h('small', { role: 'status' }, '可貼上截圖或拖放檔案，每件最多 32 MiB。已選 ' + p.files.length + ' 件'),
      error.value && h('p', { role: 'alert' }, error.value),
      !!p.files.length && h('ul', p.files.map((file, i) =>
        h(Selection, { file, disabled: p.disabled, onRemove: () => remove(i) }))),
    ])
  },
})
