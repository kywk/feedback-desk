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
  const read = (file) => require('node:fs').readFileSync(resolve(root, file));
  const html = read('index.html').toString();
  // Even a currently overridden html or control rule can change fallback glyphs.
  assert.doesNotMatch(read('styles.css').toString(),
    /(?:font-smoothing|font-synthesis(?:-[\w-]+)?|text-rendering)\s*:/i);
  const assets = ['styles.css', 'frame.css', 'app.js'].map((file) => {
    const hash = require('node:crypto').createHash('sha256').update(read(file)).digest('hex').slice(0, 12);
    return `./${file}?v=${hash}`;
  });
  assert.deepEqual([...html.matchAll(/(?:href|src)="(\.\/[^"]+\.(?:css|js)[^"]*)"/g)].map(m => m[1]), assets);
  const errors = [];
  for (const width of [1440, 1280, 1279, 1160, 1024, 961, 960, 901, 900, 768, 390, 375, 320]) {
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
    const headings = {
      en: ['All tickets', 'Public conversation', 'Human review', 'Task monitoring', 'New report'],
      'zh-TW': ['全部工單', '公開對話', '人工審查', '任務監控', '我要報案'],
    };
    let language = 'en';
    const screen = (i) => demo.getByRole('heading', { name: headings[language][i], exact: true }).waitFor();
    await screen(0);
    assert.equal(await demo.locator('html').getAttribute('lang'), 'en');
    await demo.getByRole('button', { name: 'Board', exact: true }).click();
    await demo.locator('.ds-board').waitFor();
    for (const locale of ['en', 'zh-TW']) {
      if (locale === 'zh-TW') {
        await tabs.first().click();
        await screen(0);
        await demo.getByRole('button', { name: 'Board', exact: true }).click();
        if (width < 1280) {
          await page.locator('#nav-toggle').click();
          assert.ok(await page.locator('.frame-links a').first().evaluate(el => el.matches(':focus')));
          assert.ok(await page.locator('.nav-demo-btn').isVisible());
        }
        await page.locator('[data-locale="zh-TW"]').click();
        language = locale;
        await page.keyboard.press('Escape');
        if (width < 1280) {
          assert.ok(await page.locator('#nav-toggle').evaluate(el => el.matches(':focus[aria-expanded=false]')));
          assert.ok(await page.locator('.frame-actions').isHidden());
        }
        // The demo follows the website in place and keeps the view.
        await demo.getByRole('button', { name: '看板', exact: true, pressed: true }).waitFor();
        await demo.locator('.ds-board').waitFor();
        assert.equal(await demo.locator('html').getAttribute('lang'), 'zh-TW');
        assert.match(await demo.locator('.tools').evaluate(el => getComputedStyle(el, '::before').content), /預覽角色/);
        await demo.getByRole('button', { name: '清單', exact: true }).click();
      }
      if (width === 1440) {
        const rendering = await page.evaluate(() => {
          const all = selector => [...document.querySelectorAll(selector)];
          const github = document.querySelector('.nav-github-btn');
          const native = getComputedStyle(document.documentElement);
          const properties = ['text-rendering', '-webkit-font-smoothing', '-moz-osx-font-smoothing',
            'font-synthesis-weight', 'font-synthesis-style', 'font-synthesis-small-caps'];
          return {
            overrides: all('body, .frame-bar a, .frame-bar span, button, input, select, textarea')
              .filter(el => properties.some(key => getComputedStyle(el).getPropertyValue(key) !== native.getPropertyValue(key))
                || getComputedStyle(el).fontFamily !== getComputedStyle(document.body).fontFamily)
              .map(el => el.outerHTML),
            github: [...github.children].map(el => el.localName),
            after: getComputedStyle(github, '::after').content,
            icons: all('.frame-bar a svg').map(el => {
              const css = getComputedStyle(el);
              return [css.width, css.height, css.margin];
            }),
            header: all('.frame-brand, .frame-links a, .frame-actions a, .locale-btn').map(el => {
              const css = getComputedStyle(el);
              return [css.fontSize, css.fontWeight, +parseFloat(css.lineHeight).toFixed(2), css.letterSpacing, el.offsetHeight];
            }),
          };
        });
        assert.deepEqual(rendering.overrides, [], locale);
        assert.deepEqual(rendering.github, ['svg', 'span']);
        assert.equal(rendering.after, 'none');
        assert.deepEqual(rendering.icons, Array(7).fill(['18px', '18px', '0px']));
        assert.deepEqual(rendering.header, [
          ['20px', '700', 32, '-0.5px', 34],
          ...Array(5).fill(['14px', '600', 22.4, 'normal', 40]),
          ...Array(2).fill(['12px', '600', 19.2, 'normal', 30]),
          ...Array(2).fill(['14px', '600', 22.4, 'normal', 36]),
        ]);
      }
      const metrics = await page.evaluate(() => {
        const el = (s) => document.querySelector(s);
        const css = (s) => getComputedStyle(el(s));
        const poster = el('.hero-poster').getBoundingClientRect();
        return {
          children: [...el('.frame-bar').children].map(el => el.className),
          frames: [...document.querySelectorAll('header > div, main > *, footer > div')].map(el =>
            [el.matches('.site-frame'), el.getBoundingClientRect().width]),
          poster: [poster.width, innerWidth - poster.right],
          toggle: el('.frame-toggle').offsetWidth > 0,
          overflow: document.documentElement.scrollWidth - innerWidth,
          header: el('header').offsetHeight,
          mark: ['width', 'height', 'borderRadius', 'paddingTop'].map((key) => css('.frame-brand img')[key]),
          lines: ['.example dt', '.example dd', 'code'].map((s) => +parseFloat(css(s).lineHeight).toFixed(2)),
          titles: ['h1', 'h2'].map((s) => parseFloat(css(s).fontSize)),
          logo: el('.frame-brand').innerText,
          left: [...document.querySelectorAll('.frame-brand, main h1, main h2, [role=tablist]')]
            .map((item) => item.getBoundingClientRect().left),
          navFits: innerWidth < 1280 || el('.frame-links a:last-child').getBoundingClientRect().right
            <= el('.frame-actions').getBoundingClientRect().left,
          underline: css('[role=tab][aria-selected=true]').borderBottomWidth,
          type: ['body', '.frame-brand span', '.frame-links a', '.locale-btn', '.hero-lead', '.btn.lg',
            'h3', '.example dt', '.example dd', 'small', 'code', '[role=tab]'].map((s) => [+parseFloat(css(s).fontSize).toFixed(2), +css(s).fontWeight]),
        };
      });
      assert.equal(metrics.overflow, 0, width + locale);
      const frameWidth = Math.min(1280, width - 48);
      assert.deepEqual(metrics.children, ['frame-brand', 'frame-links', 'frame-actions', 'frame-toggle']);
      assert.deepEqual(metrics.frames, Array(7).fill([true, frameWidth]));
      assert.ok(Math.abs(metrics.poster[0] - (width <= 900 ? frameWidth : (frameWidth - 48) * .45)) < .05);
      assert.ok(Math.abs(metrics.poster[1] - (width - frameWidth) / 2) < .05);
      assert.equal(metrics.toggle, width < 1280);
      assert.equal(metrics.header, 64);
      assert.deepEqual(metrics.mark, ['34px', '34px', '10px', '0px']);
      assert.deepEqual(metrics.lines, [22.4, 22.4, 20.8]);
      assert.ok(Math.abs(metrics.titles[0] - Math.min(42.4, Math.max(28, 19.2 + width * .02))) < .01);
      assert.ok(Math.abs(metrics.titles[1] - Math.min(27.2, Math.max(20.8, 16.8 + width * .009))) < .01);
      assert.equal(metrics.logo, 'Airedale');
      assert.ok(metrics.left.every((x) => x === Math.max(24, (width - 1280) / 2)), JSON.stringify(metrics.left));
      assert.ok(metrics.navFits, width + locale);
      assert.equal(metrics.underline, '3px');
      assert.deepEqual(metrics.type, [[14,400], [20,700], [14,600], [12,600], [15.68,400],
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
    await demo.getByLabel('切換角色').selectOption({ label: '管理者' });
    await demo.getByRole('heading', { name: '首頁', exact: true }).waitFor();
    assert.equal(await page.evaluate(() => sessionStorage.getItem('airedale.preview.u104.v2')), null);
    assert.equal(await page.evaluate(() => localStorage.getItem('dogstack.locale')), null);
    if (width === 390) {
      await page.setViewportSize({ width, height: 300 });
      const toggle = page.locator('#nav-toggle');
      await toggle.click();
      await page.locator('.frame-links a[href="#architecture"]').click();
      await page.locator('#architecture[open]').waitFor();
      assert.ok(await page.locator('.frame-links').isHidden());
      await toggle.click();
      await page.mouse.click(8, 200);
      assert.ok(await page.locator('.frame-actions').isHidden());
      await page.setViewportSize({ width, height: 844 });
    }
    await page.locator('#workbench a').click();
    await page.getByRole('heading', { name: '登入 Airedale' }).waitFor();
    await page.close();
    console.log(width, 'OK');
  }
  assert.deepEqual(errors, []);
});
