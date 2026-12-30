import { createHash } from 'node:crypto'
import { readFile, writeFile } from 'node:fs/promises'
import { createRequire } from 'node:module'

const [, , service, mode] = process.argv
if (service !== 'airedale' || process.argv.length > 4 || (mode !== undefined && mode !== '--check')) {
  throw new Error('Usage: generate.mjs airedale [--check]')
}

const client = new URL('./airedale-client/', import.meta.url)
const require = createRequire(client)
const { default: openapiTS, astToString } = require('openapi-typescript')
const { parse } = require('yaml')
const source = new URL('../contracts/unified/openapi.yaml', import.meta.url)
const raw = await readFile(source, 'utf8')
const contract = parse(raw)
const post = contract.paths['/api/v1/workspaces/{workspaceId}/tickets'].post
const { direct, external } = post.requestBody.content['application/json'].examples
if (post.operationId !== 'createTicket' || !direct?.value || !external?.value) {
  throw new Error('Missing createTicket example')
}

const hash = createHash('sha256').update(raw).digest('hex')
const types = astToString(await openapiTS(contract))
const content = `// Generated from contracts/unified/openapi.yaml. Do not edit.
// SHA-256: ${hash}
${types}
export type CreateTicket = operations['createTicket']['requestBody']['content']['application/json']
export type DirectReport = components['schemas']['DirectReport']
export type ExternalReference = components['schemas']['ExternalReference']
export type SourceEvent = components['schemas']['SourceEvent']
export type WorkflowEvent = components['schemas']['WorkflowEvent']
export const externalReferenceExample = ${JSON.stringify(external.value, null, 2)} satisfies ExternalReference
export const createTicketExample = ${JSON.stringify(direct.value, null, 2)} satisfies CreateTicket
`
const output = new URL('src/unified.ts', client)
if (mode === '--check') {
  if (await readFile(output, 'utf8') !== content) {
    throw new Error(`airedale-client/src/unified.ts is stale. Run pnpm --filter @airedale/airedale-client generate`)
  }
} else {
  await writeFile(output, content)
}
