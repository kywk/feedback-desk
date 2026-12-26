// Share one observer across rows. A queued entry can arrive after unmount.
export function observeAlbum(Observer: typeof IntersectionObserver | undefined) {
  const pending = new WeakMap<Element, () => void>()
  const observer = Observer && new Observer(entries => {
    for (const { target, isIntersecting } of entries) {
      if (!isIntersecting) continue
      const load = pending.get(target)
      if (!load) continue
      stop(target)
      load()
    }
  }, { rootMargin: '200px 0px' })

  function stop(target: Element) {
    if (pending.delete(target)) observer?.unobserve(target)
  }

  return (target: Element, load: () => void) => {
    if (observer) {
      pending.set(target, load)
      observer.observe(target)
    } else {
      load()
    }
    return () => stop(target)
  }
}
