import { readFileSync } from 'node:fs'
import { parse } from 'yaml'

// Resolve the two local documents before merging paths. ID has different
// constraints in R7 and R9, so nested references follow their owning document.
export function resolutionPaths() {
  const read = file => parse(readFileSync(new URL('../../contracts/agents/' + file, import.meta.url), 'utf8'))
  const r7 = read('r7.openapi.yaml')
  const r9 = read('r9.openapi.yaml')

  function expand(value, doc) {
    if (!value || typeof value !== 'object') return value
    if (Array.isArray(value)) return value.map(item => expand(item, doc))
    if (value.$ref) {
      const match = /^(r7\.openapi\.yaml)?#\/components\/(schemas|parameters|responses)\/(\w+)$/.exec(value.$ref)
      if (!match || Object.keys(value).length !== 1) throw Error('Unsupported reference: ' + value.$ref)
      const owner = match[1] ? r7 : doc
      const target = owner.components[match[2]]?.[match[3]]
      if (!target) throw Error('Missing reference: ' + value.$ref)
      return expand(target, owner)
    }
    return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, expand(item, doc)]))
  }

  return expand(r9.paths, r9)
}
