// 可选的离线界面回归。使用本机已有的 Playwright，不启动服务、不访问真实工作区。
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { build } from 'vite'

const { chromium } = createRequire(import.meta.url)('playwright')
const { output } = await build({
  root: import.meta.dirname + '/..',
  logLevel: 'error',
  build: { write: false, rolldownOptions: { input: import.meta.dirname + '/preview.html' } },
})
const types = { js: 'text/javascript', css: 'text/css', html: 'text/html' }
const browser = await chromium.launch()
try {
  const page = await browser.newPage({
    viewport: { width: 940, height: 618 },
    locale: 'zh-CN',
    colorScheme: 'light',
  })
  const errors = []
  page.on('pageerror', (err) => errors.push(err.message))
  page.setDefaultTimeout(4000)
  await page.route('**/*', (route) => {
    const url = new URL(route.request().url())
    const asset = output.find((f) => '/' + f.fileName === url.pathname)
    if (url.hostname !== 'tokquill.test' || !asset) return route.abort()
    return route.fulfill({
      contentType: types[asset.fileName.split('.').at(-1)],
      body: asset.code ?? asset.source,
    })
  })
  const open = (query = '') => page.goto('https://tokquill.test/tests/preview.html' + query)
  const mod = (await page.evaluate(() => navigator.platform.includes('Mac'))) ? 'Meta' : 'Control'
  const shortcut = (key) => page.keyboard.press(mod + '+' + key)
  const button = (name) => page.getByRole('button', { name, exact: true })
  const dates = page.getByRole('radiogroup', { name: '统计日期' }).getByRole('radio')

  await open()
  await dates.first().focus()
  await page.keyboard.press('ArrowRight')
  assert(await dates.nth(1).isChecked())
  assert.equal(await page.locator('header').evaluate((el) => el.offsetHeight), 60)
  await dates.last().check()
  await page.getByLabel('开始日').fill('')
  await page.getByRole('alert').waitFor()
  await button('设置').click()
  assert.equal(await page.getByRole('alert').count(), 0)
  await shortcut('1')
  await page.getByRole('alert').waitFor()
  await dates.first().check()
  await shortcut(',')
  await page.getByRole('heading', { name: '设置', exact: true }).waitFor()
  await button('切换深色').click()
  await page.reload()
  await page.locator('.shell.dark').waitFor()
  await button('切换浅色').click()
  const overflow = (selector) => page.locator(selector).evaluate((el) =>
    [el.scrollWidth - el.clientWidth, el.scrollHeight - el.clientHeight],
  )
  assert.deepEqual(await overflow('.content'), [0, 0])
  assert.deepEqual(await overflow('.breakdown'), [0, 0])
  const bars = page.locator('.slot')
  await bars.first().focus()
  await page.keyboard.press('End')
  assert(await bars.last().evaluate((el) => el === document.activeElement))
  assert.match(await page.locator('.tip').innerText(), /1,336,800/)
  await page.keyboard.press('Escape')
  assert.equal(await page.locator('.tip').count(), 0)
  await dates.nth(2).check()
  assert.equal(await bars.count(), 30)
  assert.equal(await page.locator('.slot[tabindex="0"]').count(), 1)
  await open('?partial&long')
  await page.getByText('已知小计 · 192/224', { exact: true }).first().waitFor()
  assert.equal(await page.getByRole('alert').count(), 0)
  await page.getByRole('radio', { name: '模型' }).check()
  await page.locator('.breakdown button').first().click()
  await page.locator('.chips button').click()
  assert.equal(await page.locator('.chips').count(), 0)
  await open('?incomplete')
  await page.getByText(/部分来源尚未完成扫描/).waitFor()
  assert.equal(await page.locator('.summary .quality').count(), 0)
  await open('?retry')
  await button('重试').click()
  await page.locator('.figure').waitFor()
  await open('?empty')
  await button('配置来源').click()
  await page.getByRole('heading', { name: '内置 Agent' }).waitFor()
  assert.deepEqual(errors, [])
  console.log('桌面界面合成回归通过')
} finally {
  await browser.close()
}
