import { h } from 'vue'

export function loginPoster(product: string, tagline: string, src: string) {
  return h('div', { class: 'login-poster ds-art' }, [
    h('img', { src, alt: '' }),
    h('strong', product),
    h('span', tagline),
  ])
}
