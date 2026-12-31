import { defineComponent, h, nextTick, onMounted, onUnmounted, ref, watch, type PropType } from 'vue'
import { image, maxBytes, mediaType, video } from './upload.ts'
import './upload.css'
import { copy } from '../locales/upload-picker.ts'
import { note } from '../locale.ts'

const Selection = defineComponent({
  props: { file: { type: File, required: true }, disabled: Boolean },
  emits: ['remove'],
  setup(p, { emit }) {
    const src = ref('')
    const type = note()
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
        const found = mediaType(head)
        type.value = () => found
        if (image.test(found) || video.test(found))
          src.value = URL.createObjectURL(file.slice(0, file.size, found))
      } catch {
        if (active) type.value = () => copy.unreadable
      }
    }, { immediate: true })
    return () => h('li', [
      src.value && (image.test(type.value)
        ? h('img', { src: src.value, alt: p.file.name })
        : h('video', { src: src.value, controls: true, playsinline: true, preload: 'metadata', 'aria-label': p.file.name })),
      h('div', [
        h('strong', { title: p.file.name }, p.file.name),
        h('small', (type.value || copy.detecting) + ' · ' + Math.ceil(p.file.size / 1024) + ' KiB'),
      ]),
      h('button', { type: 'button', disabled: p.disabled, 'aria-label': copy.removeFile(p.file.name),
        onClick: () => emit('remove') }, copy.remove),
    ])
  },
})

export const UploadPicker = defineComponent({
  props: { files: { type: Array as PropType<File[]>, required: true }, disabled: Boolean },
  emits: { change: (_files: File[]) => true },
  setup(p, { emit }) {
    const input = ref<HTMLInputElement>()
    const error = note()
    function add(files: FileList) {
      if (p.disabled || !files.length) return
      const incoming = Array.from(files)
      const invalid = incoming.find(f => !f.name.trim() || !f.size || f.size > maxBytes)
      error.value = invalid ? () => copy.invalid : ''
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
      h('label', [copy.label, h('input', {
        ref: input, type: 'file', multiple: true, disabled: p.disabled,
        onChange() {
          const el = input.value!
          if (el.files) add(el.files)
          el.value = ''
        },
      })]),
      h('small', { role: 'status' }, copy.hint(p.files.length)),
      error.value && h('p', { role: 'alert' }, error.value),
      !!p.files.length && h('ul', p.files.map((file, i) =>
        h(Selection, { file, disabled: p.disabled, onRemove: () => remove(i) }))),
    ])
  },
})
