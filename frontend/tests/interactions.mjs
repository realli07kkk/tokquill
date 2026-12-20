import assert from 'node:assert/strict'

// 在原有性能采样之后执行，不把新增页面访问算进长表内存口径。
export async function checkInteractions({ page, open, button, shortcut }) {
  await page.emulateMedia({ colorScheme: 'light', reducedMotion: 'no-preference' })
  await page.setViewportSize({ width: 1240, height: 815 })
  await open()
  const chart = page.locator('.overview .chart')
  for (const style of ['pulse', 'butterfly', 'stream', 'matrix', 'sparkboard']) {
    if (await chart.getAttribute('data-chart-style') !== style) {
      await chart.locator('.style-trigger').click()
      await chart.locator('.style-option[data-style="' + style + '"]').click()
    }
    const target = i => chart.locator('.slot-zone[data-i="' + i + '"], .cell[data-i="' + i + '"], .zone[data-i="' + i + '"]').last()
    const point = async i => {
      const r = await target(i).boundingBox()
      return [r.x + r.width / 2, r.y + r.height / 2]
    }
    const first = await point(0), last = await point(23), middle = await point(12)
    await page.mouse.move(...first)
    await page.mouse.down()
    await page.mouse.move(...middle, { steps: 4 })
    assert.equal(await chart.getAttribute('data-active-index'), '12', style)
    await page.mouse.move(last[0] + 85, last[1] + 90)
    assert.equal(await chart.getAttribute('data-active-index'), '23', style + ' 越界夹紧')
    await page.mouse.move(...middle)
    await page.mouse.up()
    await page.mouse.move(0, 0)
    assert.equal(await chart.getAttribute('data-locked'), 'true')
    assert.equal(await chart.getAttribute('data-active-index'), '12')
    assert(await chart.locator('[tabindex="0"][data-i="12"]').evaluate(el => document.activeElement === el))
    if (style !== 'sparkboard') assert.match(await chart.locator('.tip').innerText(), /缓存读取/)
    await page.keyboard.press('ArrowRight')
    assert.equal(await chart.getAttribute('data-active-index'), '13')
    // 按住拖动被系统打断时，恢复此前的锁定位置。
    await page.mouse.move(...last)
    await page.mouse.down()
    await page.mouse.move(...first)
    await chart.evaluate(el => {
      el.dispatchEvent(new PointerEvent('pointercancel', { bubbles: true, pointerId: 1 }))
    })
    assert.equal(await chart.getAttribute('data-active-index'), '13')
    await page.mouse.move(0, 0)
    await page.mouse.up()
    assert.equal(await chart.getAttribute('data-scrubbing'), null)
    await page.keyboard.press('Escape')
    assert.equal(await chart.getAttribute('data-locked'), null)
  }
  await page.setViewportSize({ width: 940, height: 618 })
  await open('?long')
  const label = page.locator('.breakdown tbody button').first()
  await label.waitFor()
  assert(await label.evaluate(el => el.clientWidth > 0 && el.scrollWidth > el.clientWidth &&
    getComputedStyle(el).textOverflow === 'ellipsis' && el.title === el.textContent.trim()),
    '窄窗长名称保留完整标题，行内显示省略号')
  await page.getByRole('combobox', { name: '筛选 Agent' }).click()
  await page.getByRole('option', { name: 'Codex', exact: true }).click()
  const percent = page.locator('.breakdown .pct').filter({ hasText: '100.0%' })
  await percent.waitFor()
  assert(await percent.evaluate(el => el.offsetHeight <= 24 && el.scrollWidth <= el.clientWidth),
    '占比达到 100.0% 时仍完整显示在同一行')
  await open()
  await button('设置').click()
  const previews = page.getByRole('radiogroup', { name: '总览图表样式' }).getByRole('radio')
  const preview = page.locator('.chart-preview .chart')
  for (let i = 0; i < 5; i++) {
    await previews.nth(i).check()
    for (const height of [815, 618]) {
      await page.setViewportSize({ width: 940, height })
      const fits = await preview.evaluate(async el => {
        await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))
        const parent = el.getBoundingClientRect()
        const targets = el.querySelectorAll('.chart-svg, .slot-zone, .cell, .mini-svg, .zone')
        return targets.length > 0 && Array.from(targets).every(target => {
          const box = target.getBoundingClientRect()
          if (target.matches('.slot-zone,.zone')) {
            const svg = target.ownerSVGElement.getBoundingClientRect()
            if (box.bottom > svg.bottom + 1 || box.height < svg.height * 0.6) return false
          }
          return box.bottom <= parent.bottom + 1 && box.height > 0
        })
      })
      assert(fits, '预览图及拖动热区不应超出卡片：' + i + ' / ' + height)
    }
  }
  await previews.first().check()
}
