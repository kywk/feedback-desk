import { defineComponent, h, onBeforeUnmount, onMounted, ref } from 'vue'

// Only standalone acknowledgements expire. Receipts, instructions and combined errors stay inline.
const confirmations = new Set([
  '已儲存。', '清理完成。', '已啟用。', '已新增服務。', '已重讀服務狀態。',
  '工作區已建立。', '已更新連線設定。', '工作區已建立（預覽）。',
  '已更新連線設定（預覽）。', '已重新整理預覽權限（合成範例）。',
])

const Confirmation = defineComponent({
  props: { text: { type: String, required: true } },
  setup(props) {
    const visible = ref(true)
    let timer: number
    onMounted(() => { timer = window.setTimeout(() => { visible.value = false }, 3000) })
    onBeforeUnmount(() => clearTimeout(timer))
    return () => visible.value ? h('div', { class: 'success-toast', role: 'status' }, props.text) : null
  },
})

export function statusNotice(text: string, className?: string, key: string | number = text) {
  return confirmations.has(text)
    ? h(Confirmation, { key, text })
    : h('div', { role: 'status', class: className }, text)
}
