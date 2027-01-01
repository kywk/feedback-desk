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
  for (const op of ['switchWorkspace', 'createTicket', 'claimMcp', 'reportMcp']) {
    const { availability, wave } = routes[op]
    const detail = JSON.parse(help(op)).availability
    assert.ok(usage.includes(op + '  ' + detail + '  '), op)
    if (availability === 'planned') assert.equal(detail, 'planned 尚未掛載 ' + wave)
    else if (op === 'reportMcp') assert.match(detail, /^local .*依授權列出報案工具.*逐次驗權/)
    else if (op === 'claimMcp') assert.match(detail, /^local .*有效配對實例.*逐次驗權.*合成 PM/)
    else assert.equal(detail, 'local 本機已掛載')
  }
})

test('Duke 僅公開已掛載的能力查詢', () => {
  const usage = help().split('\n').map(line => line.split('  ')[0])
  for (const row of read('../../contracts/unified/duke.tsv').trim().split('\n').slice(1)) {
    const [name, , , , status] = row.split('\t')
    const visible = name === 'readClientCapabilities' && status === 'local'
    assert.equal(Object.hasOwn(routes, name), visible, name)
    assert.equal(usage.includes(name), visible, name)
  }
})

test('U6 連線與程式庫已掛載，密鑰管理限 Web 與 API', () => {
  for (const name of [
    'listConnections', 'createConnection', 'readConnection', 'updateConnection', 'probeConnection',
    'listConnectionGrants', 'grantConnection', 'readConnectionGrant', 'revokeConnectionGrant',
    'listRepositories', 'createRepository', 'readRepository', 'replaceRepository',
  ]) assert.equal(routes[name].availability, 'local', name)
  for (const name of ['listSecrets', 'createSecret', 'readSecret', 'rotateSecret', 'readMasterKey', 'rotateMasterKey'])
    assert.equal(Object.hasOwn(routes, name), false, name)
  assert.equal(routes.createRepository.status, 201)
  assert.equal(routes.listRepositories.output.type, 'array')
  assert.equal(Object.hasOwn(routes.probeConnection.input.properties, 'body'), false)
  assert.ok(routes.probeConnection.input.required.includes('If-Match'))
})

test('U7 依契約公開來源與案例操作', () => {
  assert.deepEqual(Object.keys(routes).filter(name => routes[name].wave === 'U7').sort(), [
    'changeCaseLink', 'createSource', 'deleteSource', 'importSource', 'listSources',
    'listVisibleSources', 'readSource', 'updateSource',
  ])
  for (const route of Object.values(routes).filter(route => route.wave === 'U7'))
    assert.equal(route.availability, 'local')
  for (const name of ['bindExternalAccount', 'listExternalAccounts', 'readExternalAccount', 'unbindExternalAccount'])
    assert.equal(Object.hasOwn(routes, name), false, name)
})

test('U9 保存與清理只供管理入口，不打包到 CLI', () => {
  const bundle = read('dist/index.js')
  for (const name of [
    'readRetention', 'setRetention', 'setOrganizationRetention', 'holdResource', 'previewCleanup', 'executeCleanup',
    'readRetentionForReceiver', 'setRetentionForReceiver', 'holdResourceForReceiver',
    'previewCleanupForReceiver', 'executeCleanupForReceiver',
  ]) {
    assert.equal(Object.hasOwn(routes, name), false, name)
    assert.equal(bundle.includes(name), false, name)
  }
})
