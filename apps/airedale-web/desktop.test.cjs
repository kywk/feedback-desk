const assert = require('node:assert/strict')
const path = require('node:path')
const { suite } = require('./desk-browser.cjs')

const issuer = 'https://airedale.invalid'
const transactionId = '019abcd0-0000-7000-8000-000000000001'
const entry = issuer + '/desktop/authorize?transactionId=' + transactionId
const grants = '/api/v2/auth/desktop/grants'
const callback = 'http://127.0.0.1:51820/duke/callback'

suite('D1 本機與 OIDC 登入後明示決定，拒絕不安全的回呼', async ({ page, button, session, width }) => {
  const choice = width === 768 ? 'deny' : 'approve'
  const unsafe = width === 1280
  const query = new URLSearchParams({ iss: issuer, state: 'opaque +&=',
    ...(choice === 'deny' ? { error: 'access_denied' } : { code: 'once' }) })
  const redirectUri = (unsafe ? callback.replace('127.0.0.1', '127.1') : callback) + '?' + query
  const calls = []
  await page.context().addCookies([{ url: issuer, name: 'desktop_transaction', value: 'proof', httpOnly: true, secure: true }])
  // WebKit 的攔截標頭可能省略 Cookie，逐筆記錄瀏覽器實際使用的授權請求設定。
  await page.addInitScript(grants => {
    const fetch = window.fetch
    window.grantRequests = []
    window.fetch = (input, init) => {
      const url = new URL(input instanceof Request ? input.url : input, document.baseURI)
      if (url.pathname.startsWith(grants)) {
        const { method, mode, credentials } = init ?? {}
        window.grantRequests.push({ origin: location.origin, url: url.href, method, mode, credentials })
      }
      return fetch(input, init)
    }
  }, grants)
  await page.route('**/*', async route => {
    const req = route.request()
    const url = new URL(req.url())
    const key = url.pathname
    if (url.origin === 'https://provider.invalid')
      return route.fulfill({ contentType: 'text/html',
        body: '<script>location.replace("https://airedale.invalid/?code=temporary&state=challenge")</script>' })
    if (url.origin !== issuer) {
      calls.push('callback')
      assert.equal(req.url(), redirectUri)
      assert.equal(req.headers().authorization, undefined)
      assert.equal(req.headers().referer, undefined)
      return route.fulfill({ contentType: 'text/html', body: 'OK' })
    }
    if (key === '/' || key === '/desktop/authorize' || /^\/(theme\.js|assets\/[\w.-]+)$/.test(key))
      return route.fulfill({ path: path.join(__dirname, 'dist', key === '/' || key === '/desktop/authorize' ? 'index.html' : key) })
    calls.push(key)
    if (key === '/api/v2/auth/oidc/start')
      return route.fulfill({ json: { authorizationUrl: 'https://provider.invalid/?state=challenge', state: 'challenge' } })
    if (key === '/api/v2/auth/oidc/callback') {
      assert.deepEqual(req.postDataJSON(), { code: 'temporary', state: 'challenge' })
      return route.fulfill({ json: session })
    }
    if (key === '/api/v2/auth/local') return route.fulfill({ json: session })
    const headers = await req.allHeaders()
    assert.deepEqual(await page.evaluate(() => window.grantRequests.shift()), {
      origin: issuer, url: req.url(), method: key === grants ? 'POST' : 'GET',
      mode: 'same-origin', credentials: 'same-origin',
    })
    const cookies = await page.context().cookies(req.url())
    const proof = cookies.filter(cookie => cookie.name === 'desktop_transaction')
    assert.equal(proof.length, 1)
    assert.equal(proof[0].value, 'proof')
    assert.equal(proof[0].httpOnly, true)
    assert.equal(proof[0].secure, true)
    if (page.context().browser().browserType().name() !== 'webkit' || headers.cookie !== undefined)
      assert.match(headers.cookie, /(?:^|;\s*)desktop_transaction=proof(?:;|$)/)
    assert.equal(headers.authorization, 'Bearer ' + session.accessToken)
    if (key === grants + '/' + transactionId) return route.fulfill({
      headers: { ETag: '"grant"' }, json: { transactionId, issuer, account: 'QA user', deviceName: 'QA device',
        clientId: 'duke-desktop', scope: 'duke.session', expiresAt: session.expiresAt },
    })
    assert.equal(key, grants)
    assert.equal(headers.origin, issuer)
    assert.equal(headers.accept, 'application/json')
    assert.equal(headers['if-match'], '"grant"')
    assert.ok(headers['idempotency-key'])
    assert.deepEqual(req.postDataJSON(), { transactionId, choice })
    return route.fulfill({ json: { redirectUri } })
  })
  await page.goto(entry + '&transactionId=' + transactionId)
  await page.getByRole('alert').waitFor()
  assert.deepEqual(calls, [])
  await page.goto(entry)
  if (choice === 'deny') {
    await page.locator('summary').click()
    await page.locator('[name=provider]').fill(transactionId)
    await button('前往組織登入').click()
  } else {
    await page.locator('[name=login]').fill('qa')
    await page.locator('[name=password]').fill('test-password')
    await button('登入').click()
  }
  await page.getByText('QA device').waitFor()
  assert.equal(page.url(), entry)
  assert.match(await page.locator('dl').innerText(), /QA user/)
  assert.doesNotMatch(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage])), /synthetic|temporary|challenge|test-password/)
  assert.equal(calls.includes(grants), false)
  await button(choice === 'deny' ? '拒絕' : '同意').click()
  if (unsafe) await page.getByRole('alert').waitFor()
  else await page.waitForURL(url => url.href === redirectUri)
  assert.equal(calls.filter(key => key === grants).length, 1)
  assert.equal(calls.includes('callback'), !unsafe)
})
