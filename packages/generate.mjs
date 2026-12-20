import { createHash } from 'node:crypto'
import { readFile, writeFile } from 'node:fs/promises'
import { createRequire } from 'node:module'

const [, , service, mode] = process.argv
if (!['airedale', 'collie'].includes(service) || (mode && mode !== '--check')) {
  throw new Error('Usage: generate.mjs <airedale|collie> [--check]')
}

// Resolve the generator from the client that pins its version.
const client = new URL(`./${service}-client/`, import.meta.url)
const require = createRequire(client)
const { default: openapiTS, astToString } = require('openapi-typescript')
const { parse } = require('yaml')
const source = new URL(`../contracts/${service}/openapi.yaml`, import.meta.url)
const raw = await readFile(source, 'utf8')
const contract = parse(raw)
const post = contract.paths['/api/v1/workspaces/{workspaceId}/tickets'].post
const example = post.requestBody.content['application/json'].example
if (post.operationId !== 'createTicket' || !example) {
  throw new Error('Missing createTicket example')
}

const digest = createHash('sha256').update(raw)
if (service === 'collie') {
  const { resolutionPaths } = await import('./collie-client/r9.mjs')
  const paths = resolutionPaths()
  for (const path of Object.keys(paths)) {
    if (Object.hasOwn(contract.paths, path)) throw Error('Duplicate Collie path: ' + path)
  }
  Object.assign(contract.paths, paths)
  digest.update(JSON.stringify(paths))
}
const hash = digest.digest('hex')
const types = astToString(await openapiTS(contract))
const content = `// Generated from contracts/${service}/openapi.yaml${service === 'collie' ? ' and resolved R9 paths' : ''}. Do not edit.
// SHA-256: ${hash}
${types}
export type CreateTicket = operations['createTicket']['requestBody']['content']['application/json']
export const createTicketExample = ${JSON.stringify(example, null, 2)} satisfies CreateTicket
`
const output = new URL('src/index.ts', client)
if (mode === '--check') {
  if (await readFile(output, 'utf8') !== content) {
    throw new Error(`${service}-client is stale. Run pnpm --filter @airedale/${service}-client generate`)
  }
} else {
  await writeFile(output, content)
}
