// Build first, then set NODE_PATH to the isolated Playwright Core installation.
// SITE_DIR defaults to _site. Use CHROMIUM_EXECUTABLE for a local browser.
const assert = require('node:assert/strict');
const { test } = require('node:test');
const { resolve } = require('node:path');
const { chromium, webkit } = require('playwright-core');

test('website typography and interactive preview', async (t) => {
  const browser = process.env.WEBKIT_EXECUTABLE
    ? await webkit.launch({ executablePath: process.env.WEBKIT_EXECUTABLE })
    : await chromium.launch({ executablePath: process.env.CHROMIUM_EXECUTABLE });
  t.after(() => browser.close());
  const root = resolve(process.env.SITE_DIR || '_site');
  const errors = [];
  for (const width of [1440, 1280, 1279, 1160, 1024, 961, 960, 768, 390, 375, 320]) {
    const page = await browser.newPage({ viewport: { width, height: width < 768 ? 844 : 900 }, reducedMotion: 'reduce' });
    page.setDefaultTimeout(3500);
    page.on('pageerror', (e) => errors.push(e.message));
    await page.route('**/*', (route) => {
      const url = new URL(route.request().url());
      if (url.origin !== 'https://airedale.test') return route.abort();
      return route.fulfill({ path: resolve(root, '.' + url.pathname) });
    });
    await page.goto('https://airedale.test/index.html#workbench');
    const tabs = page.getByRole('tab');
    const demo = page.frameLocator('iframe');
    const headings = ['全部工單', '公開對話', '人工審查', '任務監控', '我要報案'];
    const screen = (i) => demo.getByRole('heading', { name: headings[i], exact: true }).waitFor();
    await screen(0);
    await demo.getByRole('button', { name: '看板', exact: true }).click();
    await demo.locator('.board').waitFor();
    await demo.getByRole('button', { name: '清單', exact: true }).click();
    for (const locale of ['en', 'zh-TW']) {
      if (locale === 'zh-TW') {
        if (width <= 960) await page.locator('#nav-toggle').click();
        await page.locator('[data-locale="zh-TW"]').click();
        await page.keyboard.press('Escape');
      }
      const metrics = await page.evaluate(() => {
        const el = (s) => document.querySelector(s);
        const css = (s) => getComputedStyle(el(s));
        return {
          overflow: document.documentElement.scrollWidth - innerWidth,
          header: el('header').offsetHeight,
          mark: ['width', 'height', 'borderRadius', 'paddingTop'].map((key) => css('.site-brand img')[key]),
          lines: ['.example dt', '.example dd', 'code'].map((s) => +parseFloat(css(s).lineHeight).toFixed(2)),
          titles: ['h1', 'h2'].map((s) => parseFloat(css(s).fontSize)),
          logo: el('.site-brand').innerText,
          left: [...document.querySelectorAll('.site-brand, main h1, main h2, [role=tablist]')]
            .map((item) => item.getBoundingClientRect().left),
          navFits: innerWidth <= 960 || el('.site-nav a:last-child').getBoundingClientRect().right
            <= el('.header-actions').getBoundingClientRect().left,
          underline: css('[role=tab][aria-selected=true]').borderBottomWidth,
          type: ['body', '.site-brand span', '.site-nav a', '.locale-btn', '.hero-lead', '.btn.lg',
            'h3', '.example dt', '.example dd', 'small', 'code', '[role=tab]'].map((s) => [+parseFloat(css(s).fontSize).toFixed(2), +css(s).fontWeight]),
        };
      });
      assert.equal(metrics.overflow, 0, width + locale);
      assert.equal(metrics.header, 64);
      assert.deepEqual(metrics.mark, ['34px', '34px', '10px', '0px']);
      assert.deepEqual(metrics.lines, [22.4, 22.4, 20.8]);
      assert.ok(Math.abs(metrics.titles[0] - Math.min(42.4, Math.max(28, 19.2 + width * .02))) < .01);
      assert.ok(Math.abs(metrics.titles[1] - Math.min(27.2, Math.max(20.8, 16.8 + width * .009))) < .01);
      assert.equal(metrics.logo, 'Airedale');
      assert.ok(metrics.left.every((x) => x === Math.max(24, (width - 1280) / 2)), JSON.stringify(metrics.left));
      assert.ok(metrics.navFits, width + locale);
      assert.equal(metrics.underline, '3px');
      assert.deepEqual(metrics.type, [[14,400], [20,750], [14,600], [12,600], [15.68,400],
        [14,600], [16,700], [16,700], [14,400], [12,400], [13,400], [14.4,600]]);
      assert.equal(await tabs.count(), 5);
      assert.equal(await tabs.first().innerText(), locale === 'en' ? 'Tickets' : '工單清單');
      await tabs.first().click();
      for (const [key, i] of [['ArrowRight',1], ['ArrowRight',2], ['ArrowRight',3], ['End',4], ['Home',0], ['ArrowLeft',4]]) {
        await page.keyboard.press(key);
        await screen(i);
        assert.ok(await tabs.nth(i).evaluate((el) => el.matches(':focus[aria-selected=true]')));
        assert.ok(await demo.locator('html').evaluate((el) => el.scrollWidth <= el.clientWidth), width + '/' + i);
      }
      if (process.env.SHOTS && [375,1440].includes(width)) {
        await page.keyboard.press('Home');
        await screen(0);
        await page.locator('#workbench').evaluate((el) => el.scrollIntoView());
        await page.screenshot({ path: resolve(process.env.SHOTS, width + locale + '.png') });
        await page.evaluate(() => window.scrollTo(0, 0));
        await page.screenshot({ path: resolve(process.env.SHOTS, width + locale + '-hero.png') });
      }
    }
    for (const i of [1, 2, 3, 4, 0]) {
      await tabs.nth(i).click();
      await screen(i);
    }
    await demo.getByLabel('切換角色').selectOption('管理者');
    await demo.getByRole('heading', { name: '首頁', exact: true }).waitFor();
    assert.equal(await page.evaluate(() => sessionStorage.getItem('airedale.preview.u104.v1')), null);
    await page.locator('#workbench a').click();
    await page.getByRole('heading', { name: '登入 Airedale' }).waitFor();
    await page.close();
    console.log(width, 'OK');
  }
  assert.deepEqual(errors, []);
});
