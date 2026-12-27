import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import Ajv from 'ajv/dist/2020.js'
import addFormats from 'ajv-formats'
import config from '../vite.config.mjs'

const routes = JSON.parse(config.define.__ROUTES__)
const read = file => readFileSync(file, 'utf8')
const help = (...args) => execFileSync(process.execPath, ['dist/index.js', 'help', ...args], { encoding: 'utf8' })

test('單一入口與操作清單涵蓋移轉表，產物不含舊品牌', () => {
  assert.deepEqual(JSON.parse(read('package.json')).bin, { airedale: './dist/index.js' })
  assert.doesNotMatch(read('dist/index.js'), /collie/i)
  const usage = help()
  const validator = addFormats(new Ajv({ strict: false, ownProperties: true }))
  for (const line of read('../../contracts/unified/migration.tsv').trim().split('\n')) {
    const [, , , , target, caller] = line.split('\t')
    if (caller.split(',').includes('cli')) assert.ok(Object.hasOwn(routes, target), target)
  }
  for (const [name, route] of Object.entries(routes)) {
    validator.compile(route.input)
    if (route.output) validator.compile(route.output)
    else assert.equal(name, 'downloadAttachment')
    if (['startUpload', 'uploadContent', 'completeUpload'].includes(name)) continue
    assert.equal(usage.split('\n').filter(line => line.startsWith(name + '  ' + route.availability)).length, 1, name)
  }
  assert.match(usage, /switchWorkspace  local/)
  assert.match(usage, /createTicket  planned 尚未掛載/)
  for (const op of ['claimMcp', 'reportMcp']) assert.match(JSON.parse(help(op)).availability, /尚未掛載/)
})
