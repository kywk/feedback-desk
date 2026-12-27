import { computed, shallowRef } from 'vue'
import { ApiError } from './unified/api.ts'

export function useTicketPages<Row>(read: (cursor: string | null) => Promise<{ items: Row[]; nextCursor?: string | null }>) {
  const rows = shallowRef<Row[]>([])
  // Keep only the cursor used to enter each page after the first.
  const history = shallowRef<string[]>([])
  const continuation = shallowRef<string | null>(null)
  const number = computed(() => history.value.length + 1)
  const hasNext = computed(() => continuation.value !== null)

  function clear() {
    rows.value = []
    history.value = []
    continuation.value = null
  }

  async function load(path: string[]) {
    const before = rows.value
    const page = await read(path.at(-1) ?? null)
    if (rows.value !== before) return
    const next = page.nextCursor ?? null
    if (next !== null && (!next || path.includes(next))) throw new ApiError(503)
    rows.value = page.items
    history.value = path
    continuation.value = next
  }

  async function next() {
    if (continuation.value) await load([...history.value, continuation.value])
  }

  async function previous() {
    if (history.value.length) await load(history.value.slice(0, -1))
  }

  return { rows, number, hasNext, clear, load, path: () => [...history.value], first: () => load([]), next, previous }
}
