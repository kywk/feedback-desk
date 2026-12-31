import { createApp, watch } from 'vue'
import { locale } from '../locale.ts'
import { copy } from '../locales/preview.ts'
import { Preview } from './app.ts'

watch(locale, () => { document.title = copy.documentTitle }, { immediate: true })
createApp(Preview).mount('#app')
