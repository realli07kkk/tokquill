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
  const heat = page.locator('.heatmap-card')
  const cells = heat.locator('button.cell:not(.out)')
  const checkCursor = async cell => {
    const offsets = await cell.evaluate(async target => {
      const cursor = target.closest('.weeks').querySelector('.heat-cursor')
      await Promise.all(cursor.getAnimations().map(a => a.finished))
      const box = cursor.getBoundingClientRect(), rect = target.getBoundingClientRect()
      return ['left', 'top', 'right', 'bottom'].map(edge => box[edge] - rect[edge])
    })
    assert(offsets.every(d => Math.abs(d) < 0.25), '热力图游标四边偏移：' + offsets.join(', '))
  }
  await button('历史').click()
  await cells.last().focus()
  assert.equal(await heat.locator('button.cell[tabindex="0"]').count(), 1)
  await page.keyboard.press('ArrowLeft')
  assert(await cells.nth(-8).evaluate(el => document.activeElement === el))
  assert.match(await heat.locator('.tip').innerText(), /无事件/)
  await page.keyboard.press('ArrowDown')
  const chosen = cells.nth(-7)
  const date = await chosen.getAttribute('data-date')
  assert.equal(await heat.locator('[aria-current=date]').getAttribute('data-date'), date)
  await checkCursor(chosen)
  await button('定位 ' + date).waitFor()
  await cells.last().hover()
  assert.match(await heat.locator('.tip').innerText(), /133\.68 万 token/)
  assert.equal(await heat.locator('[aria-current=date]').getAttribute('data-date'), date)
  await checkCursor(cells.last())
  await page.mouse.move(0, 0)
  assert((await heat.locator('.tip').innerText()).includes(date))
  await page.keyboard.press('Home')
  assert(await cells.first().evaluate(el => document.activeElement === el))
  await page.keyboard.press('End')
  assert(await cells.last().evaluate(el => document.activeElement === el))
  await page.keyboard.press('Escape')
  assert.equal(await heat.locator('[aria-current=date]').count(), 0)
  // 非整数格宽时，右侧列最容易暴露逐格累积的定位误差。
  const wednesday = heat.locator('button.cell[data-w="46"][data-d="2"]')
  for (const width of [940, 1813, 2240]) {
    await page.setViewportSize({ width, height: 815 })
    await wednesday.hover()
    await checkCursor(wednesday)
  }
  await page.setViewportSize({ width: 1240, height: 815 })
  await page.getByRole('radio', { name: '近 30 天' }).check()
  await heat.locator('.heatmap-wrap.wide').waitFor()
  await cells.last().hover()
  await checkCursor(cells.last())
  for (const [query, text] of [['zero', '零用量'], ['output-only', '用量未知'], ['partial', '已知小计'], ['zero&partial', '已知小计']]) {
    await open('?' + query)
    await button('历史').click()
    await cells.last().focus()
    assert((await heat.locator('.tip').innerText()).includes(text))
  }
  const capsule = page.locator('header .scan-capsule')
  await open()
  assert.equal(await capsule.locator('.spin').count(), 0)
  assert.equal(await capsule.locator('.scan-message').textContent(), '', '自动空扫静默')
  await button('重新扫描').click()
  await capsule.getByText('新增 0 条事件').waitFor()
  await open('?new-events')
  await capsule.getByText('新增 19 条事件').waitFor()
  await page.keyboard.press('Escape')
  await capsule.locator('time').waitFor()
  await open('?slow&incomplete')
  await capsule.getByText('扫描中，已新增 8 条').waitFor()
  await capsule.locator('.scan-issue').click()
  await button('停止扫描').click()
  await capsule.getByText('已停止扫描').waitFor()
  assert.equal(await capsule.locator('.spin').count(), 0)
  assert(await capsule.locator('.scan-issue').isVisible())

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
  await open('?empty&builtins&mixed')
  await button('配置第一个来源').click()
  await page.getByRole('group', { name: 'Antigravity', exact: true }).getByRole('button', { name: '授权并采集' }).click()
  await page.locator('.setup-steps.incomplete').waitFor()
  assert.equal(await button('查看总览').count(), 0)
  assert(await capsule.locator('.scan-issue').isVisible())
  for (const query of ['?empty', '?empty&slow', '?empty&missing']) {
    await open(query)
    const guide = page.locator('.setup-steps')
    await guide.locator('[aria-current=step]').filter({ hasText: '选择来源' }).waitFor()
    await button('配置第一个来源').click()
    await guide.locator('[aria-current=step]').filter({ hasText: '授权目录' }).waitFor()
    await button('授权并采集').first().click()
    if (query.includes('slow')) {
      await guide.getByText(/首次扫描中/).waitFor()
      await button('停止扫描').click()
      await guide.getByText(/扫描已停止/).waitFor()
      assert.equal(await guide.locator('.passed').count(), 2)
    } else if (query.includes('missing')) {
      await page.getByRole('dialog').waitFor()
      assert.equal(await guide.locator('.passed').count(), 1)
      await button('取消').click()
    } else {
      await guide.getByText(/首次扫描完成/).waitFor()
      assert.equal(await guide.locator('.passed').count(), 3)
      await guide.getByRole('button', { name: '查看总览' }).click()
      assert.equal(await guide.count(), 0)
    }
  }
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
  const reduce = page.getByRole('switch', { name: '减少动态效果' })
  await reduce.check()
  await page.reload()
  await page.locator('.shell.reduce-motion').waitFor()
  await button('设置').click()
  assert(await reduce.isChecked())
  await reduce.uncheck()
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.getByText('系统已开启').waitFor()
  assert(await reduce.isChecked() && await reduce.isDisabled())
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  await page.getByText('系统已开启').waitFor({ state: 'hidden' })
  const save = button('保存')
  const boxBefore = await save.boundingBox()
  await page.getByLabel('自动扫描间隔').fill('17')
  await save.click()
  await save.filter({ hasText: '已保存' }).waitFor()
  assert.equal((await save.boundingBox()).width, boxBefore.width)
  assert.equal(await page.locator('.activity span').count(), 0)

  // 测试替身只记录类型和次数，不访问系统剪贴板。
  await page.addInitScript(() => {
    window.copies = []
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: async text => {
        if (window.failCopy) throw Error('blocked')
        window.copies.push(/^\d+$/.test(text) ? 'total' : text.startsWith('/') ? 'path' : 'report')
      } },
    })
    document.execCommand = () => false
  })
  await open()
  const copyTotal = button('复制总 Token 精确值')
  await copyTotal.click()
  await page.locator('.copy-figure.confirmed').waitFor()
  await button('明细').click()
  const row = page.locator('.tablewrap tbody tr[data-index]').first()
  await row.locator('.copy-path').click()
  await row.locator('.copy-path.copied').waitFor()
  assert.equal(await page.locator('.copy-path.copied').count(), 1)
  await row.click()
  const drawer = page.locator('dialog.request-drawer')
  const report = drawer.getByRole('button', { name: '复制统计' })
  const path = drawer.getByRole('button', { name: '复制完整路径' })
  const width = (await report.boundingBox()).width
  await report.click()
  assert.equal((await report.boundingBox()).width, width)
  await path.click()
  assert.deepEqual(await page.evaluate(() => window.copies), ['total', 'path', 'report', 'path'])
  await page.evaluate(() => { window.failCopy = true })
  await report.click()
  await drawer.getByText('复制失败，请手动选择文本').waitFor()
  assert.equal(await drawer.locator('.confirmed').count(), 0)
  await page.keyboard.press('Escape')
  await drawer.waitFor({ state: 'hidden' })
  await shortcut('k')
  const search = page.locator('.palette-search')
  await search.waitFor()
  assert.equal(await search.evaluate(el => getComputedStyle(el, '::after').animationIterationCount), '1')
  await page.keyboard.press('Escape')
}
