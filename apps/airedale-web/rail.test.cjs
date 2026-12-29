const assert = require('node:assert/strict')
const path = require('node:path')
const { suite } = require('./desk-browser.cjs')

suite('共用側欄尺寸、設定權限與鍵盤', async ({ page, width }) => {
  const preview = path.resolve(__dirname, '../../local/u104-preview')
  await page.route('**/*', route => {
    const { pathname } = new URL(route.request().url())
    return /^\/(preview\.html|assets\/[\w.-]+)$/.test(pathname)
      ? route.fulfill({ path: path.join(preview, pathname) }) : route.abort()
  })
  await page.goto('https://airedale.invalid/preview.html')
  await page.getByLabel('情境（切換即重置）').selectOption({ label: '05 處理工作台' })
  const rail = page.locator('nav.rail')
  const toggle = page.locator('.rail-toggle')
  const trigger = rail.getByRole('button', { name: '設定', exact: true })
  const menu = rail.locator('.rail-menu')
  const mobile = width <= 960
  if (mobile) await toggle.press('Enter')
  for (const compact of mobile ? [false] : [false, true]) {
    const size = compact ? 68 : 248
    assert.equal((await rail.boundingBox()).width, size)
    const image = await rail.locator('.brand img').boundingBox()
    assert.deepEqual([image.width, image.height], [38, 38])
    if (!mobile) {
      assert.equal(await toggle.getAttribute('aria-label'), compact ? '展開側欄' : '收合側欄')
      assert.equal(await toggle.getAttribute('aria-expanded'), String(!compact))
      assert.deepEqual(await toggle.boundingBox(), { x: size + 20, y: 14, width: 36, height: 36 })
      assert.equal((await page.locator('.bar').boundingBox()).height, 64)
      const icon = toggle.locator('svg')
      assert.deepEqual(await icon.boundingBox(), { x: size + 28, y: 22, width: 20, height: 20 })
      assert.equal(await icon.getAttribute('viewBox'), '0 0 20 20')
      assert.equal(await icon.getAttribute('stroke-width'), '1.6')
      assert.equal(await icon.locator('rect').getAttribute('width'), '14')
      assert.equal(await icon.locator('path').getAttribute('d'), 'M7.5 4v12')
    }
    assert.equal(await rail.locator('[aria-current=page]').getAttribute('aria-label'), '全部工單')
    await trigger.press('Enter')
    const box = await menu.boundingBox()
    assert.equal(box.width, 220)
    assert.ok(box.y >= 0 && box.y + box.height <= 800 && box.x + box.width <= width)
    if (compact) assert.ok(box.x >= size)
    else {
      assert.equal(box.x, 14)
      assert.equal((await trigger.boundingBox()).width, box.width)
    }
    assert.deepEqual(await menu.locator('button').allTextContents(), ['個人設定'])
    assert.deepEqual(await menu.evaluate(el => {
      const style = getComputedStyle(el)
      return [style.backgroundColor, style.color]
    }), ['rgb(255, 255, 255)', 'rgb(28, 41, 59)'])
    if (!compact) assert.equal((await trigger.boundingBox()).y - box.y - box.height, 8)
    assert.equal(await menu.locator('button:focus').count(), 1)
    await page.keyboard.press('Escape')
    assert.equal(await trigger.getAttribute('aria-expanded'), 'false')
    assert.ok(await trigger.evaluate(el => el === document.activeElement))
    await trigger.click()
    await rail.locator('.brand').click()
    assert.equal(await menu.count(), 0)
    if (mobile) {
      await toggle.press('Enter')
      await page.keyboard.press('Escape')
      await page.locator('.rail-toggle:focus').waitFor()
    } else if (!compact) {
      await rail.getByRole('button', { name: '全部工單', exact: true }).click()
      await toggle.press('Space')
    }
  }

  if (mobile) return
  await page.getByLabel('切換角色').selectOption({ label: '管理者' })
  await page.setViewportSize({ width, height: 170 })
  for (const compact of [true, false]) {
    await trigger.press('Enter')
    const box = await menu.boundingBox()
    assert.equal(box.x, compact ? 76 : 14)
    assert.ok(box.y >= 0 && box.y + box.height <= 170)
    assert.ok(await menu.evaluate(el => el.scrollHeight > el.clientHeight))
    assert.deepEqual(await menu.locator('button').allTextContents(), ['工作區設定', '整合與來源', '系統管理', '個人設定'])
    await page.keyboard.press('ArrowUp')
    assert.equal(await menu.locator(':focus').innerText(), '個人設定')
    assert.ok(await menu.evaluate(el => el.scrollTop > 0))
    await page.keyboard.press('Escape')
    if (compact) await toggle.press('Enter')
  }
})
