// 端到端浏览器验收（Playwright + 本机 Chromium）：
// A. 直接打开服务端下载的单文件「胶片调色件.html」（模拟调色同事独立重开）；
// B. 在工作台页面走“验收场景 → 下载调色件 → 打开调色件”；
// C. 工作台 /grading.html 独立查看页打开 JSON 包。
// 断言题目全部验收点：非零原点裁区、红扫描触底、蓝仅显示压白且调暗恢复层次、
// 绿相邻扫描触顶，重开/调暗后查询同一码且截断状态保持，超裁区标缺数据。
const fs = require('fs');
const path = require('path');
const assert = require('assert');
const { chromium } = require('playwright');

const PKG = '/tmp/grading-live/pkg.json';
const STANDALONE_HTML = '/tmp/grading-live/grading.html';
const UI_HTML = '/tmp/grading-live/ui-downloaded.html';
const BASE = 'http://127.0.0.1:8090';

const CROP = { x: 72, y: 56, w: 56, h: 28 };
const BLACK = 256, WHITE = 65280;
const Q = [0.80, 0.55, 0.38], K = [0.15, 0.18, 0.21];
const acceptCode = (c, s) => Math.round(BLACK + (WHITE - BLACK) * Q[c] * Math.pow(10, -K[c] * (s + 3.5)));
const M1 = { x: 84, y: 64, w: 8, h: 6 };
const M2 = { x: 92, y: 64 };
const M3 = { x: 84, y: 74 };
const M4 = { x: 92, y: 74 };

function chromeEnv() {
  const dirs = [];
  const root = '/tmp/chrome-libs';
  const walk = d => {
    if (!fs.existsSync(d)) return;
    for (const name of fs.readdirSync(d)) {
      const p = path.join(d, name);
      const st = fs.statSync(p);
      if (st.isDirectory()) walk(p);
      else if (/\.so/.test(name)) dirs.push(path.dirname(p));
    }
  };
  walk(root);
  const uniq = [...new Set(dirs)];
  return { ...process.env, LD_LIBRARY_PATH: uniq.join(':') + (process.env.LD_LIBRARY_PATH ? ':' + process.env.LD_LIBRARY_PATH : '') };
}

const results = [];
function check(name, cond, extra) {
  if (!cond) throw new Error('断言失败：' + name + (extra ? ' :: ' + extra : ''));
  results.push(name);
  console.log('  ✓', name);
}
const sleep = ms => new Promise(r => setTimeout(r, ms));
// 工作台响应带严格 CSP（无 unsafe-eval）；Playwright 的 waitForFunction 轮询器
// 会在条件初次为假时用 eval 注入谓词而被 CSP 拦截，故 Node 侧用 CDP evaluate 轮询。
async function waitForTrue(page, fn, timeoutMs = 20000) {
  const deadline = Date.now() + timeoutMs;
  let lastError = '';
  while (Date.now() < deadline) {
    try { if (await page.evaluate(fn)) return true; }
    catch (e) { lastError = e.message.split('\n')[0]; }
    await sleep(150);
  }
  throw new Error('waitForTrue 超时：' + fn.toString().slice(0, 80) + (lastError ? ' / ' + lastError : ''));
}

async function readChannelRow(page, ox, oy, ch) {
  return page.evaluate(({ ox, oy, ch, crop }) => {
    const lx = ox - crop.x, ly = oy - crop.y;
    const canvas = document.querySelector('#g-main-canvas');
    const ctx = canvas.getContext('2d');
    const d = ctx.getImageData(lx, ly, 1, 1).data;
    return d[ch];
  }, { ox, oy, ch, crop: CROP });
}
async function readBlueRow(page, y, x0, x1) {
  return page.evaluate(({ y, x0, x1, crop }) => {
    const ly = y - crop.y;
    const canvas = document.querySelector('#g-main-canvas');
    const ctx = canvas.getContext('2d');
    const img = ctx.getImageData(x0 - crop.x, ly, x1 - x0 + 1, 1).data;
    const out = [];
    for (let i = 0; i < img.length; i += 4) out.push(img[i + 2]);
    return out;
  }, { y, x0, x1, crop: CROP });
}
async function queryAt(page, ox, oy) {
  await page.fill('#g-qx', String(ox));
  await page.fill('#g-qy', String(oy));
  await page.click('#g-q-query');
  await page.waitForSelector('#g-query-result .g-channel', { timeout: 5000 });
  return page.$$eval('#g-query-result .g-channel', cards => cards.map(c => c.innerText.replace(/\s+/g, ' ').trim()));
}
function cardForChannel(cards, namePrefix) {
  return cards.find(t => t.startsWith(namePrefix));
}
async function setEV(page, ev) {
  await page.evaluate(v => {
    const s = document.querySelector('#g-ev');
    s.value = String(v);
    s.dispatchEvent(new Event('input', { bubbles: true }));
  }, ev);
  await page.waitForTimeout(60);
}

async function runViewerAcceptance(page, label) {
  console.log(`\n[${label}] 调色件查看器验收`);
  await page.waitForSelector('#g-work:not([hidden])', { timeout: 10000 });
  const meta = await page.textContent('#g-pkg-meta');
  check(`${label} 元信息含非零原点裁区`, meta.includes('x=72 y=56 56×28'), meta);

  // 原设置：M1 蓝全部压白（画布来自包内首次成片 PNG 的精确绘制）。
  const blue0 = await readBlueRow(page, M1.y, M1.x, M1.x + M1.w - 1);
  check(`${label} 原显示下 M1 蓝通道全为 255（显示压白）`, blue0.every(v => v === 255), JSON.stringify(blue0));
  const r0 = await readChannelRow(page, M1.x, M1.y, 0);
  check(`${label} M1 红通道原显示为边界白档 255（由扫描触底端点档映射）`, r0 === 255, String(r0));

  // 查询 M1：红触底 + 蓝可信码。
  let cards = await queryAt(page, M1.x, M1.y);
  const redCard = cardForChannel(cards, '红 R');
  const blueCard = cardForChannel(cards, '蓝 B');
  check(`${label} M1 红查询给原码 0 与“扫描触底”状态`,
    redCard && redCard.includes('0') && redCard.includes('扫描触底') && redCard.includes('≤ 黑位 256'), redCard);
  check(`${label} M1 蓝查询给同一构造码 ${acceptCode(2, 1.7)} 与“标尺内·可信”`,
    blueCard && blueCard.includes(String(acceptCode(2, 1.7))) && blueCard.includes('标尺内 · 可信'), blueCard);

  // 相邻 M2：绿触顶。
  cards = await queryAt(page, M2.x, M2.y);
  const greenCard = cardForChannel(cards, '绿 G');
  check(`${label} M2 相邻绿像素查询给码 65535 与“扫描触顶”`,
    greenCard && greenCard.includes('65535') && greenCard.includes('扫描触顶') && greenCard.includes('≥ 白位 65280'), greenCard);

  // M3/M4 四类状态齐全。
  cards = await queryAt(page, M3.x, M3.y);
  const m3red = cardForChannel(cards, '红 R');
  check(`${label} M3 标为尺上`, m3red && m3red.includes('尺上'), m3red);
  cards = await queryAt(page, M4.x, M4.y);
  const m4blue = cardForChannel(cards, '蓝 B');
  check(`${label} M4 标为尺下`, m4blue && m4blue.includes('尺下'), m4blue);

  // 调暗显示：蓝色层次恢复。
  await setEV(page, -2);
  const blueDim = await readBlueRow(page, M1.y, M1.x, M1.x + M1.w - 1);
  const levels = new Set(blueDim);
  check(`${label} 调暗后蓝渐变恢复 ≥4 层次且最高不再压白`,
    levels.size >= 4 && Math.max(...blueDim) < 255 && Math.max(...blueDim) - Math.min(...blueDim) >= 30,
    JSON.stringify(blueDim));
  check(`${label} 调暗后蓝序列与核心映射一致`, JSON.stringify(blueDim) === JSON.stringify([124, 137, 151, 164, 178, 191, 205, 219]), JSON.stringify(blueDim));

  // 调暗后查询仍给同一码、同一证据状态；红绿截断保持。
  cards = await queryAt(page, M1.x, M1.y);
  const redAfter = cardForChannel(cards, '红 R');
  const blueAfter = cardForChannel(cards, '蓝 B');
  check(`${label} 调暗后 M1 红仍是码 0/扫描触底`, redAfter.includes('0') && redAfter.includes('扫描触底'), redAfter);
  check(`${label} 调暗后 M1 蓝仍给同一码`, blueAfter.includes(String(acceptCode(2, 1.7))) && blueAfter.includes('标尺内 · 可信'), blueAfter);
  cards = await queryAt(page, M2.x, M2.y);
  const greenAfter = cardForChannel(cards, '绿 G');
  check(`${label} 调暗后 M2 绿扫描触顶保持`, greenAfter.includes('65535') && greenAfter.includes('扫描触顶'), greenAfter);

  // 子区超出裁区 → 缺数据。
  await page.fill('#g-sx', '60'); await page.fill('#g-sy', '50');
  await page.fill('#g-sw', '30'); await page.fill('#g-sh', '20');
  await page.click('#g-sel-apply');
  await page.waitForTimeout(80);
  const subMeta = await page.textContent('#g-sub-meta');
  check(`${label} 超裁区子区标出 348 缺数据像素`, subMeta.includes('348') && subMeta.includes('缺数据'), subMeta);
  const summaryText = await page.textContent('#g-summary');
  check(`${label} 子区证据汇总表完整渲染（裁区内 252 / 缺数据 348）`,
    summaryText.includes('252') && summaryText.includes('348') && summaryText.includes('标尺内'),
    summaryText.replace(/\s+/g, ' ').slice(0, 220));
  const subCanvas = await page.$('#g-sub-canvas');
  const subW = await subCanvas.evaluate(c => c.width);
  check(`${label} 子区画布按原坐标尺寸 30×20 渲染`, subW === 30, String(subW));

  // 查询裁区外坐标 → 缺数据卡片。
  await page.fill('#g-qx', '10'); await page.fill('#g-qy', '10');
  await page.click('#g-q-query');
  await page.waitForTimeout(50);
  const qr = await page.textContent('#g-query-result');
  check(`${label} 裁区外查询给缺数据`, qr.includes('缺数据') && qr.includes('首次反求裁区'), qr.slice(0, 120));

  // 恢复原设置 → 画布回到首次成片 PNG 的精确蓝白档。
  await page.click('#g-ev-reset');
  await page.waitForTimeout(80);
  const evVal = await page.inputValue('#g-ev');
  const blueReset = await readBlueRow(page, M1.y, M1.x, M1.x + M1.w - 1);
  check(`${label} 恢复原设置 EV=0 且 M1 蓝恢复首次成片全白`, evVal === '0' && blueReset.every(v => v === 255), `ev=${evVal} ${JSON.stringify(blueReset)}`);
}

(async () => {
  if (!fs.existsSync(STANDALONE_HTML)) throw new Error('缺少 ' + STANDALONE_HTML + '（先运行服务端下载）');
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox', '--disable-dev-shm-usage'], env: chromeEnv() });
  const consoleErrors = [];
  const attach = page => {
    page.on('pageerror', e => consoleErrors.push('pageerror: ' + e.message));
    page.on('console', msg => {
      if (msg.type() === 'error') {
        const t = msg.text();
        if (!/favicon\.ico|Failed to load resource.*favicon/.test(t)) consoleErrors.push('console: ' + t);
      }
    });
  };

  // A. 下载的单文件 HTML 直接 file:// 重开（全新上下文 = 独立接手）。
  {
    const ctx = await browser.newContext();
    const page = await ctx.newPage();
    attach(page);
    await page.goto('file://' + STANDALONE_HTML, { waitUntil: 'load' });
    await page.waitForFunction(() => window.Grading && document.querySelector('#g-work'), { timeout: 10000 });
    await runViewerAcceptance(page, 'A-单文件HTML');
    // 再次重开（reload）确认状态不依赖会话。
    await page.reload({ waitUntil: 'load' });
    await page.waitForSelector('#g-work:not([hidden])', { timeout: 10000 });
    await setEV(page, -2);
    const blue = await readBlueRow(page, M1.y, M1.x, M1.x + M1.w - 1);
    check('A-reload 重开后调暗仍恢复蓝层次', new Set(blue).size >= 4 && Math.max(...blue) < 255, JSON.stringify(blue));
    cards: {
      const cards = await queryAt(page, M1.x, M1.y);
      const red = cardForChannel(cards, '红 R');
      check('A-reload 重开后红触底状态保持', red.includes('扫描触底') && red.includes('0'), red);
    }
    await ctx.close();
  }

  // B. 工作台主页面：验收场景 → 下载 HTML → 用头部“打开调色件”重开 JSON 包。
  {
    const ctx = await browser.newContext();
    const page = await ctx.newPage();
    attach(page);
    await page.goto(BASE + '/', { waitUntil: 'networkidle' });
    await waitForTrue(page, () => {
      const i = document.querySelector('#image');
      return !!(i && i.complete && i.naturalWidth > 0);
    });
    check('B 工作台自动载入内置样例', true);
    check('B 初始调色件视图保持隐藏', !(await page.isVisible('#grading-view')));

    await page.click('#acceptance');
    await waitForTrue(page, () => (document.querySelector('#caption')?.textContent || '').includes('56 × 28'));
    check('B 验收场景完成首次反求（56×28 裁区）', true);

    const [download] = await Promise.all([
      page.waitForEvent('download', { timeout: 30000 }),
      page.click('#download-grading'),
    ]);
    await download.saveAs(UI_HTML);
    const uiHtml = fs.readFileSync(UI_HTML, 'utf8');
    check('B 下载按钮产出单文件 HTML 调色件', uiHtml.startsWith('<!doctype html>') && uiHtml.includes('__GRADING_PACKAGE_B64__') && uiHtml.includes('grading-root'), `${uiHtml.length} bytes`);

    // 用工作台头部打开控件重开 JSON 调色件。
    await page.setInputFiles('#grading-file', PKG);
    await page.waitForSelector('#grading-view:not([hidden]) #g-work:not([hidden])', { timeout: 10000 });
    check('B 打开调色件时工作台主视图已隐藏、调色件视图可见',
      !(await page.isVisible('#workbench-view')) && (await page.isVisible('#grading-view')));
    await runViewerAcceptance(page, 'B-工作台重开');

    // 工作台打开控件也能重开刚下载的单文件 HTML 调色件（内嵌 Base64 数据包）。
    await page.setInputFiles('#g-file', UI_HTML);
    await waitForTrue(page, () => (document.querySelector('#g-pkg-meta')?.textContent || '').includes('x=72 y=56 56×28'));
    const htmlReopenCards = await queryAt(page, M2.x, M2.y);
    const htmlReopenGreen = cardForChannel(htmlReopenCards, '绿 G');
    check('B 工作台可重开下载的单文件 HTML 调色件且证据一致',
      htmlReopenGreen && htmlReopenGreen.includes('65535') && htmlReopenGreen.includes('扫描触顶'), htmlReopenGreen);

    await page.click('#g-close');
    await waitForTrue(page, () => {
      const g = document.querySelector('#grading-view');
      const w = document.querySelector('#workbench-view');
      return g.hasAttribute('hidden') && !w.hasAttribute('hidden');
    });
    check('B 返回校正台后工作台视图恢复', await page.isVisible('#workbench-view'));
    await ctx.close();
  }

  // C. 工作台自带的 /grading.html 独立查看页。
  {
    const ctx = await browser.newContext();
    const page = await ctx.newPage();
    attach(page);
    await page.goto(BASE + '/grading.html', { waitUntil: 'networkidle' });
    await page.waitForSelector('#g-empty', { timeout: 10000 });
    check('C /grading.html 独立查看页显示空态且工作区隐藏',
      (await page.isVisible('#g-empty')) && !(await page.isVisible('#g-work')));
    await page.setInputFiles('#g-file', PKG);
    await page.waitForSelector('#g-work:not([hidden])', { timeout: 10000 });
    const meta = await page.textContent('#g-pkg-meta');
    check('C 查看页打开 JSON 包并显示裁区', meta.includes('x=72 y=56 56×28'), meta);
    const cards = await queryAt(page, M2.x, M2.y);
    const green = cardForChannel(cards, '绿 G');
    check('C 查看页 M2 绿触顶可查询', green.includes('65535') && green.includes('扫描触顶'), green);
    await ctx.close();
  }

  await browser.close();
  if (consoleErrors.length) {
    console.log('\n浏览器控制台错误：');
    consoleErrors.forEach(e => console.log('  !', e));
    if (consoleErrors.some(e => e.startsWith('pageerror:'))) process.exit(2);
  }
  console.log(`\n浏览器验收全部通过（${results.length} 项断言）`);
})().catch(e => { console.error('\n浏览器验收失败：', e); process.exit(1); });
