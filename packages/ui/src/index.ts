import { h } from 'vue'

export function loginPoster(product: string, tagline: string, src: string) {
  return h('div', { class: 'login-poster' }, [
    h('img', { src, alt: '' }),
    h('strong', product),
    h('span', tagline),
  ])
}
