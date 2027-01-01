// Join the historical inventory to the current operation instead of copying policies.
const fs = require('node:fs')
const yaml = require('yaml')
const read = file => fs.readFileSync(__dirname + '/' + file, 'utf8')
const doc = yaml.parse(read('openapi.yaml'))
require('./duke.cjs')(doc)
const rows = read('migration.tsv').trim().split('\n').slice(1).map(row => row.split('\t'))
const output = (...row) => console.log(row.join('\t'))
output('source', 'method', 'path', 'operation', 'target', 'caller', 'newMethod', 'newPath',
  'access', 'idempotency', 'precondition', 'errors', 'newCallers', 'cases', 'wave', 'status')
function list(path, method, op) {
  const previous = rows.filter(row => row[4] === op.operationId)
  if (!previous.length) previous.push(['-', '-', '-', '-', op.operationId, '-'])
  const params = (op.parameters ?? []).map(p => p.$ref ? doc.components.parameters[p.$ref.split('/').pop()] : p)
  const version = params.some(p => p.name === 'If-Match') ? 'strong If-Match'
    : ({ reportMcp: 'tool ifMatch', claimMcp: 'attempt + lease', ackDelivery: 'lease',
        reportCleanup: 'attempt + lease', notifyTicketStatus: 'visibleRevision' })[op.operationId] || '-'
  for (const row of previous) {
    output(...row, method.toUpperCase(), path, op['x-access'], op['x-idempotency'] || 'event-id',
      version, Object.keys(op.responses).filter(code => !code.startsWith('2')).join(','),
      op['x-callers']?.join(',') || 'subscriber', op['x-acceptance'].join(','), op['x-wave'], op['x-status'])
  }
}
for (const [path, methods] of Object.entries(doc.paths)) {
  for (const [method, op] of Object.entries(methods)) list(path, method, op)
}
list('webhooks.ticketStatus', 'post', doc.webhooks.ticketStatus.post)
