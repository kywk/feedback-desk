import { createRenderer, h } from 'vue'

// Minimal Vue host for lifecycle, focus return and access revocation. Layout is covered by browser QA.
export function mount(t, component, props) {
  const make = (tag, text = '') => ({ tag, text, children: [], props: {}, showModal() {}, close() {}, focus() {}, addEventListener() {} })
  const root = make('root')
  const renderer = createRenderer({
    createElement: tag => make(tag), createText: text => make('#text', text), createComment: () => make('#comment'),
    setText(el, text) { el.text = text }, setElementText(el, text) { el.text = text },
    patchProp(el, k, _, value) { el.props[k] = value },
    insert(el, parent, before) {
      el.parentElement = parent
      parent.children.splice(before ? parent.children.indexOf(before) : parent.children.length, 0, el)
    },
    remove(el) { const list = el.parentElement.children; list.splice(list.indexOf(el), 1) },
    parentNode: el => el.parentElement,
    nextSibling(el) { const list = el.parentElement.children; return list[list.indexOf(el) + 1] },
  })
  const all = el => [el, ...el.children.flatMap(all)]
  renderer.render(h(component, props), root)
  t.after(() => renderer.render(null, root))
  return {
    text: () => all(root).map(el => el.text).join(''),
    nodes: tag => all(root).filter(el => el.tag === tag),
    node: tag => all(root).find(el => el.tag === tag),
    click: text => all(root).find(el => el.tag === 'button' && (el.text || el.props['aria-label']) === text).props.onClick({ currentTarget: {} }),
  }
}
