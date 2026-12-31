import { h } from 'vue'
import { copy } from '../locales/shell.ts'
import { button } from './controls.ts'

const Loading = () => h('p', { role: 'status', class: 'pending' }, copy.loading)
// A replaced release removes old chunks. Offer a reload instead of a blank page.
export const failure = (text: string) => h('div', { role: 'alert', class: 'notice row' }, [text,
  button(copy.reload, () => location.reload())])
const Failed = () => failure(copy.loadFailed)
export const states = { delay: 200, loadingComponent: Loading, errorComponent: Failed }
