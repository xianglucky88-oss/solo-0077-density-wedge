// 调色件核心逻辑验收（Node，无浏览器依赖）：
// 1) 从生产 HTTP 下载的 pkg.json 与单文件 HTML 中“独立重开”；
// 2) 校验题目指定的四类标记像素码值与证据状态；
// 3) 模拟重开后调暗显示：蓝色渐变恢复层次，查询码与状态不变；
// 4) 超出首次裁区的子区标出缺数据。
const fs = require('fs');
const assert = require('assert');
const Grading = require('/workspace/web/js/grading.js');

const pkg = JSON.parse(fs.readFileSync('/tmp/grading-live/pkg.json', 'utf8'));
const html = fs.readFileSync('/tmp/grading-live/grading.html', 'utf8');

// ---- 验收夹具常量（与 internal/product/acceptance.go 一致）----
const CROP = { x: 72, y: 56, width: 56, height: 28 };
const BLACK = 256, WHITE = 65280;
const Q = [0.80, 0.55, 0.38], K = [0.15, 0.18, 0.21];
const acceptCode = (c, s) => Math.round(BLACK + (WHITE - BLACK) * Q[c] * Math.pow(10, -K[c] * (s + 3.5)));
const M1 = { x: 84, y: 64, w: 8, h: 6 };
const M2 = { x: 92, y: 64, w: 4, h: 6 };
const M3 = { x: 84, y: 74, w: 4, h: 4 };
const M4 = { x: 92, y: 74, w: 4, h: 4 };

let passed = 0;
const ok = (name, fn) => { fn(); passed++; console.log('  ✓', name); };

console.log('1. 独立重开：JSON 包与下载的单文件 HTML');
ok('JSON 包通过 schema 校验', () => Grading.core.validatePackage(pkg));
const reopenedFromHTML = Grading.core.extractPackageFromText(html);
ok('HTML 调色件可提取出同一 schema 的数据包', () => {
  assert.strictEqual(reopenedFromHTML.schema, Grading.SCHEMA);
  assert.strictEqual(reopenedFromHTML.crop.x, CROP.x);
  assert.strictEqual(reopenedFromHTML.codes, pkg.codes);
});

const codes = Grading.core.decodeCodes(pkg);
const status = Grading.core.decodeStatus(pkg);
const idx = (ox, oy, ch) => ((oy - CROP.y) * CROP.width + (ox - CROP.x)) * 3 + ch;

console.log('2. 标记像素：原扫描整数码与四类证据状态');
ok('裁区原点不为零', () => { assert.ok(CROP.x > 0 && CROP.y > 0); assert.deepStrictEqual(pkg.crop, CROP); });
ok('M1 红通道扫描触底：码 0 / 状态 3', () => {
  const i = idx(M1.x, M1.y, 0);
  assert.strictEqual(codes[i], 0);
  assert.strictEqual(status[i], 3);
});
ok('M1 蓝渐变低端 (84,64)：标尺内可信，码=构造码', () => {
  const i = idx(M1.x, M1.y, 2);
  assert.strictEqual(status[i], 0);
  assert.strictEqual(codes[i], acceptCode(2, 1.7));
});
ok('M1 蓝渐变高端 (91,64)：标尺内可信，码=构造码', () => {
  const i = idx(M1.x + M1.w - 1, M1.y, 2);
  assert.strictEqual(status[i], 0);
  assert.strictEqual(codes[i], acceptCode(2, 3.0));
});
ok('M2 相邻绿通道扫描触顶：码 65535 / 状态 4', () => {
  const i = idx(M2.x, M2.y, 1);
  assert.strictEqual(codes[i], 65535);
  assert.strictEqual(status[i], 4);
});
ok('M3 红通道尺上：状态 2，码在黑白位之间', () => {
  const i = idx(M3.x, M3.y, 0);
  assert.strictEqual(status[i], 2);
  assert.strictEqual(codes[i], acceptCode(0, 3.7));
  assert.ok(codes[i] > BLACK && codes[i] < WHITE);
});
ok('M4 蓝通道尺下：状态 1，码在黑白位之间', () => {
  const i = idx(M4.x, M4.y, 2);
  assert.strictEqual(status[i], 1);
  assert.strictEqual(codes[i], acceptCode(2, -4.3));
  assert.ok(codes[i] > BLACK && codes[i] < WHITE);
});

console.log('3. 原显示设置下 M1 蓝色整体压白（显示边界档，非扫描读数）');
const frame0 = Grading.core.renderMainData(pkg, codes, status, 0, 'positive');
const blueAt = (x, y) => {
  const pi = (y - CROP.y) * CROP.width + (x - CROP.x);
  return frame0.data[pi * 4 + 2];
};
ok('M1 块全部蓝通道 8 位显示值=255（压白）', () => {
  for (let y = M1.y; y < M1.y + M1.h; y++)
    for (let x = M1.x; x < M1.x + M1.w; x++)
      assert.strictEqual(blueAt(x, y), 255, `(${x},${y}) B=${blueAt(x,y)}`);
});

console.log('4. 重开后调暗显示（EV=-2 停）恢复蓝色层次');
const frameDim = Grading.core.renderMainData(pkg, codes, status, -2, 'positive');
const dimBlue = [];
for (let x = M1.x; x < M1.x + M1.w; x++) {
  const pi = (M1.y - CROP.y) * CROP.width + (x - CROP.x);
  dimBlue.push(frameDim.data[pi * 4 + 2]);
}
ok('调暗后 M1 蓝渐变出现 ≥ 4 个不同层次且不再全白', () => {
  const levels = new Set(dimBlue);
  assert.ok(levels.size >= 4, `蓝色层次仅 ${levels.size} 种：${dimBlue}`);
  assert.ok(Math.max(...dimBlue) < 255, `最高仍压白：${Math.max(...dimBlue)}`);
  assert.ok(Math.max(...dimBlue) - Math.min(...dimBlue) >= 30, `层次跨度不足：${dimBlue}`);
  console.log('    蓝通道 8 位序列：', dimBlue.join(','));
});
ok('调暗不改变查询码与证据状态（同一码）', () => {
  for (const [ox, oy, ch, wantCode, wantSt] of [
    [M1.x, M1.y, 0, 0, 3],
    [M1.x, M1.y, 2, acceptCode(2, 1.7), 0],
    [M1.x + M1.w - 1, M1.y, 2, acceptCode(2, 3.0), 0],
    [M2.x, M2.y, 1, 65535, 4],
    [M3.x, M3.y, 0, acceptCode(0, 3.7), 2],
    [M4.x, M4.y, 2, acceptCode(2, -4.3), 1],
  ]) {
    const i = idx(ox, oy, ch);
    assert.strictEqual(codes[i], wantCode);
    assert.strictEqual(status[i], wantSt);
  }
});
ok('红绿扫描截断状态在调暗后仍保持', () => {
  assert.strictEqual(status[idx(M1.x, M1.y, 0)], 3);
  assert.strictEqual(status[idx(M2.x, M2.y, 1)], 4);
});
ok('调回 EV=0 的计算渲染与原设置一致（同一映射）', () => {
  const back = Grading.core.renderMainData(pkg, codes, status, 0, 'positive');
  assert.deepStrictEqual(back.data, frame0.data);
});

console.log('5. 子区选择与缺数据标注');
const sel = { x: 60, y: 50, w: 30, h: 20 }; // 覆盖裁区左上角外扩
const sub = Grading.core.buildSubregion(pkg, codes, status, sel, 0, 'positive');
ok('子区 60,50 30×20 中 348 像素超出裁区并标记缺数据', () => {
  assert.strictEqual(sub.width, 30); assert.strictEqual(sub.height, 20);
  assert.strictEqual(sub.inside, 252);
  assert.strictEqual(sub.missing, 348);
  assert.ok(sub.inter && sub.inter.w === 18 && sub.inter.h === 14);
});
const summary = Grading.core.summarize(pkg, status, sel);
ok('子区汇总只统计裁区内像素', () => {
  assert.strictEqual(summary.inside, 252);
  assert.strictEqual(summary.missing, 348);
});
const whole = Grading.core.summarize(pkg, status, { x: CROP.x, y: CROP.y, w: CROP.width, h: CROP.height });
ok('整裁区证据计数与包内状态网格一致', () => {
  const total = whole.counts.flat().reduce((a, b) => a + b, 0);
  assert.strictEqual(total, CROP.width * CROP.height * 3);
});

console.log(`\n全部 ${passed} 组核心验收通过`);
