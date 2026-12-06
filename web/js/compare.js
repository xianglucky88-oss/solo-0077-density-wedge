import { table } from './table.js';
import { element, number } from './dom.js';
import { status } from './status.js';
import { save, bytes } from './file.js';

const API = '/api/temp-compare';
const $ = selector => document.querySelector(selector);
const statusOut = status($('#status'));

const VERDICT = {
    exceed: ['温差超限 · 所有对齐均超门限', 'badge-exceed'],
    within: ['未超限 · 所有对齐均未超', 'badge-within'],
    'alignment-dependent': ['结论随对齐不同', 'badge-alignment-dependent'],
    'out-of-ruler': ['存在对齐使检查段落尺外', 'badge-out-of-ruler'],
};
const OUTCOME = {
    exceed: ['超限', 'win-exceed'],
    within: ['未超限', 'win-within'],
    'out-of-ruler': ['尺外', 'win-out-of-ruler'],
};
const STATE = ['可信', '低密界外', '高密界外', '扫描触界'];
const CH = ['红', '绿', '蓝'];

let workOrder = null;
let report = null;

function badge(text, cls = 'badge-muted') {
    return element('span', text, `badge ${cls}`);
}
function verdictBadge(v) {
    const [label, cls] = VERDICT[v] || [v || '—', 'badge-muted'];
    return badge(label, cls);
}
function lines(items) {
    const box = element('div');
    for (const item of items) {
        box.append(element('div', item));
    }
    return box;
}
function clear(node) { node.replaceChildren(); }

function renderBanner(r) {
    const host = $('#banner');
    clear(host);
    if (r.status === 'conflict') {
        const box = element('div', '', 'banner banner-conflict');
        box.append(element('strong', '没有完整配对：'),
            document.createTextNode(`工单「${r.title}」的控制斑记录无法建立一一完整配对，已停止温差判读。`));
        host.append(box);
    } else {
        const box = element('div', '', 'banner banner-complete');
        box.append(element('strong', '配对完整：'),
            document.createTextNode(`找到 ${r.pairing.feasible_ranges.length} 段获得完整配对支持的偏移范围，温差判读已按全部可行对齐完成。`));
        host.append(box);
    }
}

function renderPairing(r) {
    const host = $('#pairing');
    clear(host);
    const p = r.pairing;
    host.append(element('p', p.convention, 'hint'));

    for (const ss of p.shared_spots || []) {
        const callout = element('div', '', 'callout');
        callout.append(element('strong', `共用实物斑 ${ss.second}：`));
        callout.append(document.createTextNode(ss.note));
        host.append(callout);
    }
    for (const cf of r.conflicts || []) {
        host.append(element('div', cf.message, 'conflict-box'));
    }

    const rangeRows = (p.feasible_ranges || []).map(rg => {
        const supports = (rg.matching_indexes || []).map(idx => {
            const m = p.matchings[idx];
            if (!m) return `#${idx}`;
            const pairs = m.pairs.map(e => `${e.first}→${e.second}`).join('，');
            return `配对 #${idx}（${m.pairs.length} 对，一一对应）：${pairs}`;
        });
        return [
            `[${number(rg.lo, 4)}, ${number(rg.hi, 4)}] 停（宽 ${number(rg.hi - rg.lo, 4)}）`,
            rg.matching_indexes.join(', '),
            lines(supports),
        ];
    });
    host.append(table(['全部可行 δ 范围', '支持配对索引', '相应控制斑对应（每个第一份斑一处、实物斑不重复）'], rangeRows));

    const matchingRows = (p.matchings || []).map(m => {
        const pairLines = m.pairs.map(e =>
            `${e.first}→${e.second}：实测 δ=${number(e.offset, 3)}±${number(e.tolerance, 2)}（区间 [${number(e.interval[0], 3)}, ${number(e.interval[1], 3)}]）`);
        return [
            `#${m.index}`,
            m.supported ? badge('完整支持', 'badge-pass') : badge('不支持', 'badge-fail'),
            m.interval ? `[${number(m.interval[0], 4)}, ${number(m.interval[1], 4)}]` : '—',
            lines(pairLines),
            m.conflict ? element('div', m.conflict.message) : '—',
        ];
    });
    host.append(element('h3', `枚举的 ${(p.matchings || []).length} 条一一完整配对（含被否决的歧义分配）`));
    host.append(table(['配对', '结果', '交集 δ 区间', '候选对与停数允差', '冲突记录'], matchingRows));

    const readingRows = (p.control_readings || []).map(c => [
        c.side === 'first' ? '第一份' : '第二份',
        c.id + (c.damaged ? '（标签污损）' : ''),
        c.label || '—',
        c.density.map(v => number(v, 3)).join(' / '),
        c.stops.map(v => number(v, 3)).join(' / '),
        c.state.map(s => STATE[s] || s).join(' / '),
    ]);
    host.append(element('h3', '控制斑反求证据（仅用于对齐，未参与拟合阶）'));
    host.append(table(['份', '斑号', '标签', '密度 R/G/B', '反求停 R/G/B', '状态 R/G/B'], readingRows));
}

function renderSegments(r) {
    const host = $('#segments');
    clear(host);
    if (!(r.segments || []).length) {
        host.append(element('p', '没有完整配对，按工单规则停止温差判读，不产出检查段结论。', 'hint'));
        return;
    }
    for (const seg of r.segments) {
        const block = element('div', '', 'section-block');
        const head = element('h3', `${seg.id} · ${seg.label}  `);
        head.append(verdictBadge(seg.overall_verdict));
        block.append(head);
        const rows = seg.cells.map(c => {
            const winItems = (c.windows || []).map(w => {
                const [label, cls] = OUTCOME[w.outcome] || [w.outcome, ''];
                const li = element('li', `δ[${number(w.offset[0], 3)}, ${number(w.offset[1], 3)}] → ${label}`, `win-${w.outcome === 'out-of-ruler' ? 'out-of-ruler' : w.outcome}`);
                return li;
            });
            const ul = document.createElement('ul');
            ul.className = 'win-list';
            for (const li of winItems) ul.append(li);
            return [
                `${c.channel_name}色`,
                number(c.gate, 3),
                Number.isFinite(c.first_slope) ? number(c.first_slope, 4) : '尺外',
                `[${number(c.min_diff, 4)}, ${number(c.max_diff, 4)}]`,
                verdictBadge(c.verdict),
                ul,
            ];
        });
        block.append(table(['颜色', '门限（密度/停）', '第一标尺每停密度变化', '反差差绝对值范围', '逐色判读', '对齐分区'], rows));
        host.append(block);
    }
}

function renderScene(r) {
    const host = $('#scene');
    clear(host);
    if (!(r.scene_points || []).length) {
        host.append(element('p', '工单未提供场景取样点。', 'hint'));
        return;
    }
    const rows = [];
    for (const sp of r.scene_points) {
        for (const ch of sp.channels) {
            const ranges = (ch.converted || []).map(cr =>
                `δ[${number(cr.offset[0], 2)}, ${number(cr.offset[1], 2)}]：s₁ ∈ [${number(cr.low, 3)}, ${number(cr.high, 3)}]`);
            rows.push([
                sp.id + (sp.name ? ` · ${sp.name}` : '') + (ch.channel === 0 && sp.out_of_ruler ? ' ' : ''),
                CH[ch.channel],
                `${number(ch.first_stops, 3)}（${STATE[ch.first_state] || ch.first_state}）`,
                `${number(ch.second_stops, 3)}（${STATE[ch.second_state] || ch.second_state}）`,
                lines(ranges.length ? ranges : ['—']),
            ]);
        }
    }
    const tableNode = table(['取样点', '颜色', '第一份反求（第一刻度）', '第二份反求（本刻度）', '第二份换算到第一刻度的全部可行范围'], rows);
    host.append(tableNode);
    const outPoints = (r.scene_points || []).filter(p => p.out_of_ruler);
    if (outPoints.length) {
        host.append(element('p', `尺外取样点：${outPoints.map(p => p.id).join('、')}——读数已按界外状态保留，可在下方原片框中按原片位置核对。`, 'hint'));
    }
}

function drawScan(canvas, b64, copy, rects) {
    if (!b64) return;
    const img = new Image();
    img.onload = () => {
        canvas.width = img.naturalWidth;
        canvas.height = img.naturalHeight;
        const ctx = canvas.getContext('2d');
        ctx.drawImage(img, 0, 0);
        ctx.lineWidth = 2;
        ctx.font = '11px system-ui, sans-serif';
        for (const item of rects) {
            const rc = item.rect;
            ctx.strokeStyle = item.color;
            ctx.strokeRect(rc.x + 1, rc.y + 1, rc.width - 2, rc.height - 2);
            if (item.label) {
                const text = item.label;
                const w = ctx.measureText(text).width + 6;
                ctx.fillStyle = 'rgba(15,13,12,.78)';
                ctx.fillRect(rc.x, Math.max(0, rc.y - 14), w, 13);
                ctx.fillStyle = item.color;
                ctx.fillText(text, rc.x + 3, Math.max(10, rc.y - 3));
            }
        }
    };
    img.src = `data:image/png;base64,${b64}`;
}

function renderScans(r, wo) {
    $('#cap-first').textContent = `第一份原片：${r.first_copy_name}（蓝框阶梯 / 橙框片基 / 绿框控制斑 / 紫框场景点）`;
    $('#cap-second').textContent = `第二份原片：${r.second_copy_name}（绿框实物斑含污损标签候选 / 紫框场景点）`;
    const stepsA = wo.first?.steps || [];
    const stepsB = wo.second?.steps || [];
    const controls = wo.controls || [];
    const spots = wo.spots || [];
    const points = wo.scene_points || [];
    const firstRects = [{ rect: wo.first.base, color: '#ffd1a5', label: '片基' }];
    stepsA.forEach(s => firstRects.push({ rect: s.area, color: '#6da8f4', label: s.label }));
    controls.forEach(c => firstRects.push({ rect: c.area, color: '#7ee0a8', label: c.id }));
    points.forEach(p => firstRects.push({ rect: p.first, color: '#c79bff', label: p.id }));
    const secondRects = [{ rect: wo.second.base, color: '#ffd1a5', label: '片基' }];
    stepsB.forEach(s => secondRects.push({ rect: s.area, color: '#6da8f4', label: s.label }));
    spots.forEach(s => secondRects.push({ rect: s.area, color: s.damaged ? '#ff988b' : '#7ee0a8', label: s.id + (s.damaged ? '?' : '') }));
    points.forEach(p => secondRects.push({ rect: p.second, color: '#c79bff', label: p.id }));
    drawScan($('#scan-first'), r.first_scan, wo.first, firstRects);
    drawScan($('#scan-second'), r.second_scan, wo.second, secondRects);
}

function renderAll() {
    renderBanner(report);
    renderPairing(report);
    renderSegments(report);
    renderScene(report);
    renderScans(report, workOrder);
}

async function postWork(order) {
    statusOut('比对计算中…');
    let body;
    try {
        const resp = await fetch(API, {
            method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(order),
        });
        body = await resp.json();
        if (!resp.ok) {
            statusOut(body.error || `比对失败（${resp.status}）`, true);
            return;
        }
    } catch (error) {
        statusOut(`请求或响应解析失败：${error.message}`, true);
        return;
    }
    report = body;
    try {
        renderAll();
    } catch (error) {
        console.error('渲染对比结果失败', error);
        statusOut(`结果已计算，但页面渲染出错：${error.message}`, true);
        return;
    }
    statusOut(`计算完成：${body.title || workOrder.title}`);
}

async function loadScenario(name) {
    statusOut('载入验收工单…');
    const resp = await fetch(`${API}/case?name=${encodeURIComponent(name)}`);
    if (!resp.ok) {
        statusOut('验收工单加载失败', true);
        return;
    }
    workOrder = await resp.json();
    $('#source').value = JSON.stringify(workOrder, null, 2);
    await postWork(workOrder);
}

$('#scenario').addEventListener('change', e => loadScenario(e.target.value));
$('#run').addEventListener('click', async () => {
    const text = $('#source').value.trim();
    if (text) {
        try {
            const parsed = JSON.parse(text);
            workOrder = parsed;
            await postWork(parsed);
            return;
        } catch (error) {
            statusOut('文本框中的工单 JSON 无法解析，改为载入所选场景', true);
        }
    }
    await loadScenario($('#scenario').value);
});
$('#download-wo').addEventListener('click', () => {
    if (workOrder) save(`双药温工单-${$('#scenario').value}.json`, JSON.stringify(workOrder, null, 2));
});
document.querySelectorAll('[data-download]').forEach(btn => btn.addEventListener('click', () => {
    if (!report) return;
    const side = btn.dataset.download;
    const b64 = report[`${side}_scan`];
    if (b64) save(`双药温对比-${side}-原片.png`, bytes(b64), 'image/png');
}));
$('#accept-all').addEventListener('click', async () => {
    const host = $('#acceptance');
    host.replaceChildren(element('p', '正在通过生产路由运行六份验收工单…', 'hint'));
    const resp = await fetch(`${API}/acceptance`);
    const data = await resp.json();
    clear(host);
    const summary = element('p', `浏览器验收：${data.passed}/${data.total} 份通过`, 'hint');
    if (data.passed !== data.total) summary.dataset.level = 'error';
    host.append(summary);
    for (const res of data.results) {
        const row = element('div', '', 'accept-row');
        row.append(badge(res.ok ? '通过' : '失败', res.ok ? 'badge-pass' : 'badge-fail'));
        row.append(element('strong', res.name));
        row.append(element('span', res.title || ''));
        if (!res.ok) {
            const box = element('div', '', 'conflict-box');
            box.textContent = res.fails.join('\n');
            host.append(row, box);
        } else {
            host.append(row);
        }
    }
});

loadScenario($('#scenario').value);
