import { createHash } from 'node:crypto'
import { readFile, writeFile } from 'node:fs/promises'
import { createRequire } from 'node:module'

const [, , service, mode] = process.argv
if (!['airedale', 'collie'].includes(service) || (mode && mode !== '--check')) {
  throw new Error('Usage: generate.mjs <airedale|collie> [--check]')
}

// Both package scripts still run under the root Makefile. Legacy consumers
// stay on the exact 253adb7 snapshots until their own migration.
const frozen = {
  airedale: '7ab46ce52a7c75791287a8ff7c68ad2ac7612f6f5f946201b0dd8aa95042d4c1',
  collie: 'd0f0486fac6d80f70912885b1addaff21b431457d5316b298b3f7b96b460052e',
}
const client = new URL(`./${service}-client/`, import.meta.url)
const legacy = await readFile(new URL('src/index.ts', client))
if (createHash('sha256').update(legacy).digest('hex') !== frozen[service]) {
  throw new Error(`${service}-client/src/index.ts must match 253adb7`)
}
if (service === 'collie') process.exit(0)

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
