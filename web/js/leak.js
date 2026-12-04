import { table } from './table.js';
import { number } from './dom.js';

const api = '/api/leak-audit';
const $ = selector => document.querySelector(selector);
let report = null;

function imageURL(base64) {
  return `data:image/png;base64,${base64}`;
}

function tag(text, className) {
  const node = document.createElement('span');
  node.className = `tag ${className}`;
  node.textContent = text;
  return node;
}

function text(value) {
  return value === null || value === undefined || value === '' ? '—' : String(value);
}

function t3(values) {
  return values.map(v => number(v, 4)).join(' / ');
}

function renderWitnesses(items) {
  const rows = items.map(w => {
    const verdictClass = w.hard_leak ? 'tag-leak' : w.hard_clean ? 'tag-clean' : 'tag-ambiguous';
    const verdictText = w.verdict === 'leak' ? '确认漏光' : w.verdict === 'clean' ? '三色干净' : '不作硬判';
    return [
      w.id,
      `(${w.point.x}, ${w.point.y})`,
      t3(w.median_t),
      tag(verdictText, verdictClass),
      w.leak_channels?.length ? w.leak_channels.map(c => `C${c}`).join(', ') : '—',
      w.clean_channels?.length === 3 ? 'C1/C2/C3' : w.clean_channels?.map(c => `C${c}`).join(', ') || '—',
      w.reason,
    ];
  });
  $('#witnesses').replaceChildren(table(['见证点', '原扫描坐标', '中位线性透过率 R/G/B', '硬判', '漏光色', '干净色', '依据'], rows));
}

function renderCombinations(items) {
  const rows = items.map(c => {
    const impacts = document.createElement('div');
    for (const impact of c.stage_impacts || []) {
      if (!impact.stage_id.startsWith('H1')) continue;
      const line = document.createElement('div');
      line.append(tag(`${impact.stage_id}: ${impact.usable_pixels}/${impact.required_pixels}px`, impact.area_enough ? 'tag-ok' : 'tag-bad'));
      impacts.append(line);
    }
    const constraints = [
      ...(c.uncovered_witnesses || []).map(x => `未覆盖 ${x}`),
      ...(c.clean_violations || []).map(x => `压干净 ${x}`),
      ...(c.unsupported_seams || []).map(x => `无支持 ${x}`),
    ].join('；') || '全部约束满足';
    return [
      c.ids.join(' + '),
      c.size,
      tag(c.compatible ? '相容' : '不相容', c.compatible ? 'tag-compat' : 'tag-incompat'),
      number(c.scene_contaminated_pixels, 0),
      impacts.childNodes.length ? impacts : '—',
      constraints,
      (c.reasons || []).join('；'),
    ];
  });
  $('#combinations').replaceChildren(table(['夹缝组合', '条数', '结论', '组合污染场景像素', 'H1 面积影响', '约束检查', '说明'], rows));
}

function renderStages(items) {
  const rows = items.map(s => {
    const residual = s.residual || [];
    const residualText = residual.length ? residual.map(v => v === null ? '超尺' : number(v, 5)).join(' / ') : '—';
    const statusTag = tag(s.status === 'retained' ? '保留取样' : '弃用', s.status === 'retained' ? 'tag-ok' : 'tag-bad');
    const passTag = s.role === 'holdout'
      ? tag(s.pass ? '误差通过' : s.status === 'discarded' ? '未评估' : '未通过', s.pass ? 'tag-ok' : 'tag-bad')
      : '拟合阶';
    return [
      s.id,
      s.role === 'fit' ? '拟合' : '留出',
      statusTag,
      `${s.area.x},${s.area.y} ${s.area.width}×${s.area.height}`,
      number(s.stops, 2),
      `${s.usable_pixels}/${s.required_pixels}`,
      t3(s.median_t || [0, 0, 0]) || '—',
      residualText,
      passTag,
      s.reason || '—',
    ];
  });
  $('#stages').replaceChildren(table(['阶', '类型', '状态', '原扫描矩形', '记录停数', '可用/最低像素', '安全中位 T', 'RGB 留验残差（停）', '误差', '原因'], rows));
}

function renderContradictions(items) {
  const node = $('#contradictions');
  node.replaceChildren();
  if (!items || !items.length) return;
  const list = document.createElement('ul');
  for (const item of items) {
    const li = document.createElement('li');
    li.textContent = item;
    list.append(li);
  }
  node.append(list);
}

function render(r) {
  report = r;
  const banner = $('#banner');
  banner.className = `banner ${r.status}`;
  if (r.status === 'issued') {
    banner.textContent = `签发可信正片：保留 ${r.compatible_count} 个相容夹缝组合；通过留出阶 ${r.passed_holdouts.join('、')}。`;
  } else if (r.status === 'stopped') {
    banner.textContent = '停止签发：没有与全部硬证据相容的夹缝组合，见矛盾见证证据。';
  } else {
    banner.textContent = `不予可信正片：存在相容组合，但没有留出阶在规定误差内通过（${r.passed_holdouts.length ? r.passed_holdouts.join('、') : '无'}）。`;
  }
  $('#geometry').src = imageURL(r.images.geometry_png);
  $('#exposure').src = imageURL(r.images.exposure_png);
  $('#evidence').src = imageURL(r.images.evidence_png);
  $('#scan').src = imageURL(r.images.scan_crop_png);
  const s = r.scene;
  $('#scene-counts').textContent =
    `场景 ${s.width}×${s.height}：所有解释污染 ${s.all_explanations_contaminate} px；仅部分解释污染 ${s.partial_explanations_contaminate} px；所有夹缝均不污染 ${s.no_seam_contamination} px。` +
    ` 尺域按通道计数：可信 ${s.ruler_supported}、低密界外 ${s.ruler_below}、高密界外 ${s.ruler_above}、触界 ${s.ruler_clipped}（每像素三通道）。片内亮斑类别：${s.intrinsic_spot_class || '未标注'}。`;
  renderWitnesses(r.witnesses);
  renderCombinations(r.combinations);
  renderStages(r.stages);
  renderContradictions(r.contradictions);
  $('#status').textContent = '扫描核对完成';
}

async function run() {
  const button = $('#rerun');
  button.disabled = true;
  $('#status').textContent = '正在运行确定性扫描核对…';
  try {
    const sampleResponse = await fetch(`${api}/sample`);
    if (!sampleResponse.ok) throw new Error(`样例读取失败（${sampleResponse.status}）`);
    const input = await sampleResponse.json();
    const response = await fetch(api, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(input),
    });
    const body = await response.json();
    if (!response.ok) throw new Error(body.error || `审计请求失败（${response.status}）`);
    render(body);
  } catch (error) {
    $('#status').textContent = error.message;
    $('#banner').className = 'banner stopped';
    $('#banner').textContent = error.message;
  } finally {
    button.disabled = false;
  }
}

$('#rerun').addEventListener('click', run);
$('#download').addEventListener('click', () => {
  if (!report) return;
  const blob = new Blob([JSON.stringify(report, null, 2)], { type: 'application/json' });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = 'leak-audit-report.json';
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 4000);
});

run();
