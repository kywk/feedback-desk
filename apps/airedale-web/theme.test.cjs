const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { test } = require('node:test')
const path = require('node:path')
const { suite } = require('./desk-browser.cjs')

const read = file => readFileSync(path.join(__dirname, file), 'utf8')
const preview = path.resolve(__dirname, '../../local/u104-preview')
const choice = page => page.evaluate(() => [localStorage.getItem('dogstack.theme'), document.documentElement.dataset.theme ?? null])
const ground = page => page.evaluate(() => getComputedStyle(document.body).backgroundColor)
const light = 'rgb(245, 247, 250)', dark = 'rgb(17, 22, 27)'

test('登入頁先行載入的深色底盤與 DogStack 相同，入口在樣式前套用主題', () => {
  const shared = read('../../packages/ui/src/dogstack.css')
  const copies = [...read('../../packages/ui/src/style.css').matchAll(/^  (--ds-(?:dark-\w[\w-]*|on-accent)): (.+);$/gm)]
  assert.equal(copies.length, 9)
  for (const [, name, value] of copies) assert.ok(shared.includes(`${name}: ${value};`), name)
  for (const file of ['dist/index.html', '../../local/u104-preview/preview.html']) {
    const html = read(file)
    const order = [html.indexOf('<meta name="color-scheme" content="light dark"'),
      html.search(/<script src="\.?\/theme\.js"><\/script>/), html.indexOf('type="module"')]
    assert.ok(order[0] > 0 && order[0] < order[1] && order[1] < order[2], file)
  }
  // The website stays light, so its embed fixes the theme and ships no switch.
  assert.match(read('../../site/embed/index.html'), /<html[^>]* data-theme="light">/)
  assert.doesNotMatch(read('../../site/embed/index.html'), /theme\.js/)
})

// Colors are read back from a canvas, so color-mix() and alpha need no parser.
function audit(selector) {
  const ctx = Object.assign(document.createElement('canvas'), { width: 1, height: 1 }).getContext('2d', { willReadFrequently: true })
  const paint = colors => {
    ctx.clearRect(0, 0, 1, 1)
    for (const color of colors) { ctx.fillStyle = color; ctx.fillRect(0, 0, 1, 1) }
    return [...ctx.getImageData(0, 0, 1, 1).data].slice(0, 3)
  }
  const luminance = rgb => rgb.map(v => (v /= 255) <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4)
    .reduce((sum, v, i) => sum + v * [.2126, .7152, .0722][i], 0)
  const ratio = (a, b) => { const [x, y] = [luminance(a), luminance(b)].sort((m, n) => n - m); return (x + .05) / (y + .05) }
  const layers = el => { const out = []; for (; el; el = el.parentElement) out.unshift(getComputedStyle(el).backgroundColor); return out }
  const found = []
  let texts = 0
  for (const el of document.querySelector(selector).querySelectorAll('*')) {
    // The login art keeps a light ground on purpose. Disabled controls are exempt from contrast.
    if (!el.checkVisibility({ visibilityProperty: true }) || el.closest('.login-poster, svg, option, :disabled')) continue
    const box = el.getBoundingClientRect()
    if (box.width < 2 || box.height < 2) continue
    const css = getComputedStyle(el), under = layers(el), name = el.localName + '.' + el.className + ' ' + el.textContent.slice(0, 20)
    if ([...el.childNodes].some(n => n.nodeType === 3 && n.data.trim()) || (el.matches('input, textarea, select') && el.type !== 'checkbox')) {
      texts++
      const value = ratio(paint([...under, css.color]), paint(under))
      if (value < 4.5) found.push(['文字', name, value.toFixed(2)])
    }
    // The move menu is a borderless action, identified by its label and arrow.
    if (el.matches('input:not([type=checkbox], [type=file]), textarea, select:not(.card-control)')) {
      const outside = layers(el.parentElement)
      const value = ratio(paint([...outside, css.borderTopColor]), paint(outside))
      if (value < 3) found.push(['框線', name, value.toFixed(2)])
    }
    if (box.width * box.height > 1500 && !el.matches('button.primary') && luminance(paint(under)) > .2) found.push(['淺色區塊', name])
  }
  return { found, texts }
}
async function readable(page, label, selector = 'body') {
  // A transition would be read halfway.
  await page.evaluate(() => Promise.all(document.getAnimations().map(a => a.finished.catch(() => {}))))
  const { found, texts } = await page.evaluate(audit, selector)
  assert.ok(texts > 3, label)
  assert.deepEqual(found, [], label)
}

suite('主題在登入頁與側欄切換，記住選擇並跟隨系統', async ({ login, tickets, page, button, width, responses, session }) => {
  let attempts = 0
  responses['/auth/local'] = () => attempts++ ? { json: session } : { status: 401, json: {} }
  await page.emulateMedia({ colorScheme: 'dark' })
  const first = login('tickets', path => path ? { status: 503, json: {} } : { json: { items: tickets } }).catch(e => e)
  await page.getByRole('alert').filter({ hasText: '帳號或密碼不正確' }).waitFor()
  assert.equal(await ground(page), dark)
  assert.deepEqual(await choice(page), [null, null])
  await page.locator('[name=password]').fill('synthetic')
  await button('顯示設定').click()
  const group = page.getByRole('group', { name: '主題', exact: true })
  const pressed = () => group.locator('[aria-pressed=true]').innerText()
  assert.equal(await page.locator('.ds-prefs .ds-pref').count(), 2)
  assert.deepEqual(await group.getByRole('button').allTextContents(), ['系統', '淺色', '深色'])
  assert.equal(await pressed(), '系統')
  await readable(page, '登入')
  await button('淺色').click()
  assert.equal(await ground(page), light)
  assert.deepEqual(await choice(page), ['light', 'light'])
  assert.equal(await pressed(), '淺色')
  assert.ok(await group.isVisible())
  assert.deepEqual([await page.locator('[name=login]').inputValue(), await page.locator('[name=password]').inputValue()], ['qa', 'synthetic'])
  await page.keyboard.press('Escape')
  assert.ok(await group.isHidden())
  await button('登入').click()
  assert.equal(await first, undefined)

  // The choice carries into the workspace, where the same rows sit in the settings menu.
  assert.equal(await ground(page), light)
  if (width <= 960) await button('開啟側欄').click()
  await button('設定').press('Enter')
  assert.equal(await pressed(), '淺色')
  assert.equal(await page.locator('.ds-pref').count(), 2)
  const rail = page.locator('nav.rail')
  await group.getByRole('button', { name: '深色' }).press('Enter')
  assert.equal(await ground(page), dark)
  assert.deepEqual(await choice(page), ['dark', 'dark'])
  assert.ok(await group.isVisible())
  await readable(page, '設定選單', width <= 960 ? 'dialog.drawer' : 'body')
  // The rail is never lighter than a panel.
  const sum = color => color.match(/[\d.]+/g).slice(0, 3).reduce((a, b) => a + +b * (color.startsWith('color') ? 255 : 1), 0)
  assert.ok(sum(await rail.evaluate(el => getComputedStyle(el).backgroundColor)) < 26 + 33 + 40)
  await group.getByRole('button', { name: '系統' }).click()
  assert.deepEqual(await choice(page), [null, null])
  await page.emulateMedia({ colorScheme: 'light' })
  assert.equal(await ground(page), light)
  await group.getByRole('button', { name: '深色' }).click()
  await page.reload()
  await page.locator('[name=login]').waitFor()
  assert.equal(await ground(page), dark)
  await page.emulateMedia({ media: 'print' })
  await page.waitForFunction(value => getComputedStyle(document.body).backgroundColor === value, light)
})

suite('正式頁面深色對比與看板狀態', async ({ login, tickets, page, button, workspace }) => {
  await page.emulateMedia({ colorScheme: 'dark' })
  workspace.roles = ['developer', 'reviewer', 'workspace_admin']
  tickets[0].allowedActions = ['takeover', 'close']
  const ticket = { ...tickets[0], unread: false, original: { summary: '合成原文', description: '合成內容' },
    waitingFor: 'team', nextStep: '接手', tasks: [], timeline: [], attachmentCount: 0 }
  const message = (commentId, visibility) => ({ commentId, visibility, authorName: '甲', occurredAt: ticket.updatedAt, body: '合成對話', origin: 'human' })
  await login('tickets', path => {
    if (!path) return { json: { items: tickets.slice(0, 4) } }
    if (path.endsWith('/analysis')) return { json: { ticketId: ticket.ticketId, inputRevision: '1', sourceRevision: '1', gaps: ['缺少設定'],
      pm: { summary: '合成摘要', risk: 'R3', missing: [], evidenceRefs: [] } } }
    if (path.endsWith('/messages')) return { json: { items: [message('a', 'public'), message('b', 'internal')] } }
    if (/\/(drafts|resolution)$/.test(path)) return { json: { items: [], ticketId: ticket.ticketId, cases: [], deliveries: [] } }
    return { json: ticket }
  })
  await readable(page, '清單')
  await page.locator('[data-ticket]').first().hover()
  await readable(page, '清單移入')
  await button('看板').click()
  await readable(page, '看板')
  await page.locator('.ds-card[draggable=true]').first().evaluate(el =>
    el.dispatchEvent(new DragEvent('dragstart', { bubbles: true, dataTransfer: new DataTransfer() })))
  await page.locator('[data-drop]').first().waitFor()
  await readable(page, '看板拖放')
  await page.locator('.ds-card[draggable=true]').first().evaluate(el => el.dispatchEvent(new DragEvent('dragend', { bubbles: true })))
  await page.getByLabel('移動 QA-0').selectOption({ index: 1 })
  await page.locator('dialog.board-move').waitFor()
  await readable(page, '移動對話框', 'dialog.board-move')
  await page.keyboard.press('Escape')
  await button('開啟 QA-0 詳情').click()
  await page.getByRole('tab', { name: '高風險' }).waitFor()
  await page.getByText('合成對話').first().waitFor()
  for (const name of ['案件與對話', 'AI 分析與修復', '關聯與知識']) {
    await page.getByRole('tab', { name }).click()
    await readable(page, name, 'dialog.ticket-detail')
  }
  await button('面板').click()
  await page.locator('dialog.floating').waitFor()
  await readable(page, '右下面板', 'dialog.floating')
  await button('返回清單').click()
  // The mocks answer nothing here, so these pages also show their error states.
  for (const place of ['home', 'new', 'cases', 'knowledge', 'metrics', 'runs', 'tasks', 'profile', 'sources',
    ...['workspace', 'members', 'integration', 'providers', 'policy', 'identity', 'retention'].map(f => 'settings?filter=' + f)]) {
    await page.evaluate(hash => { location.hash = hash }, '#/' + workspace.workspaceId + '/' + place)
    await page.locator('main[aria-busy=false]').waitFor()
    await page.waitForLoadState('networkidle')
    await readable(page, place)
  }
})

suite('合成預覽各情境深色對比', async ({ page, button }) => {
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.route('**/*', route => {
    const { pathname } = new URL(route.request().url())
    return /^\/(preview\.html|theme\.js|assets\/[\w.-]+)$/.test(pathname)
      ? route.fulfill({ path: path.join(preview, pathname) }) : route.abort()
  })
  await page.goto('https://airedale.invalid/preview.html')
  const scenario = page.getByLabel('情境（切換即重置）')
  const names = await scenario.locator('option').allTextContents()
  assert.equal(names.length, 11)
  for (const [index, name] of names.entries()) {
    await scenario.selectOption({ index })
    await page.locator('h1').waitFor()
    await readable(page, name)
  }
})
