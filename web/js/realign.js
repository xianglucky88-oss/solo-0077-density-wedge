import { save, imageURL } from './file.js';

const API = '/api/realign';
const $ = selector => document.querySelector(selector);
const statusNode = $('#status');
const conflictBox = $('#conflict-box');

let lastResult = null;
let lastOrderID = '';

function setStatus(text, kind = '') {
    statusNode.textContent = text;
    statusNode.className = kind;
}

function tag(cls, text) {
    const span = document.createElement('span');
    span.className = `tag ${cls}`;
    span.textContent = text;
    return span;
}

const CLASS_LABEL = {
    resolved: ['resolved', '可信(精度内)'],
    wide: ['wide', '范围过宽'],
    'clip-only': ['clip-only', '仅触限'],
    unconstrained: ['unresolved', '未锚定'],
};
const STATE_LABEL = {
    supported: ['supported', '可信'],
    below: ['below', '低密界外'],
    above: ['above', '高密界外'],
    unresolved: ['unresolved', '范围未决'],
    'clip-only': ['clip-only', '仅触限'],
};

function findCell(result, ch, x, y) {
    return result.cells.find(c => c.channel === ch && c.x === x && c.y === y) || null;
}
function findColumn(result, ch, col) {
    return result.columns.find(c => c.channel === ch && c.column === col) || null;
}
function fmt(v, digits = 4) {
    return typeof v === 'number' && Number.isFinite(v) ? v.toFixed(digits) : '—';
}

function clearConflict() {
    conflictBox.classList.remove('show');
    $('#conflict-evidence').innerHTML = '';
    $('#conflict-message').textContent = '';
}

function showConflict(body) {
    conflictBox.classList.add('show');
    $('#conflict-message').textContent = body.error || '证据无法共同满足';
    const ul = $('#conflict-evidence');
    ul.innerHTML = '';
    const ev = body?.conflict?.witness?.evidence || [];
    for (const e of ev) {
        const li = document.createElement('li');
        li.textContent = `[${e.kind}] ${e.id}${e.detail ? ' — ' + e.detail : ''}`;
        ul.appendChild(li);
    }
}

function renderCards(r) {
    const c = r.counts;
    const scene = c.scene || {};
    const cards = [
        ['参与求解读数', c.readings_used],
        ['剔除坏点', c.readings_rejected],
        ['触底 / 触顶', `${c.readings_clip_low} / ${c.readings_clip_high}`],
        ['可信胶片格(跨通道)', c.cells_resolved],
        ['范围过宽', c.cells_wide],
        ['仅触限格', c.cells_clip_only],
        ['场景可信像素', scene.supported || 0],
        ['场景未决/触限', `${(scene.unresolved || 0) + (scene['clip-only'] || 0)}`],
        ['界外(低/高密)', `${scene.below || 0} / ${scene.above || 0}`],
        ['片基 T R/G/B', `${fmt(r.base_transmission?.R, 3)}/${fmt(r.base_transmission?.G, 3)}/${fmt(r.base_transmission?.B, 3)}`],
    ];
    $('#cards').innerHTML = '';
    for (const [k, v] of cards) {
        const card = document.createElement('div');
        card.className = 'card';
        card.innerHTML = `<div class="k"></div><div class="v"></div>`;
        card.querySelector('.k').textContent = k;
        card.querySelector('.v').textContent = v;
        $('#cards').appendChild(card);
    }
    $('#order-label').textContent = `工单 ${r.order_id} · 精度半宽 ${r.precision}`;
}

function renderFixtures(r) {
    const tbody = $('#fixture-table tbody');
    tbody.innerHTML = '';
    const fixtures = [
        ['① 条纹×窄线 首张重合、移片分开', 12, 12],
        ['② 只剩触底读数', 2, 12],
        ['附：触顶单侧约束', 34, 21],
        ['③ 原片复核孤岛', 50, 24],
    ];
    for (const [name, x, y] of fixtures) {
        for (const ch of r.channels) {
            const c = findCell(r, ch, x, y);
            const tr = document.createElement('tr');
            if (ch !== 'R') tr.style.opacity = '0.85';
            const [tagCls, label] = CLASS_LABEL[c?.class] || ['wide', c?.class || '—'];
            tr.innerHTML = `<td class="wrap">${ch === 'R' ? name : ''}</td>
                <td>(${x},${y})</td><td>${ch}</td>
                <td>[${fmt(c?.t?.lo, 5)}, ${fmt(c?.t?.hi, 5)}]</td>
                <td>${fmt(c?.t?.mid, 5)}</td><td>${fmt(c?.t?.width / 2, 5)}</td>
                <td></td><td>${c ? c.evidence.length : 0}</td>`;
            const tdTag = tr.children[6];
            tdTag.appendChild(tag(tagCls, label));
            tbody.appendChild(tr);
        }
    }
}

function renderColumns(r) {
    const tbody = $('#col12-table tbody');
    tbody.innerHTML = '';
    for (const ch of r.channels) {
        const c = findColumn(r, ch, 12);
        if (!c) continue;
        const p = c.prior || {};
        const tr = document.createElement('tr');
        tr.innerHTML = `<td>${ch}</td>
            <td>[${fmt(p.low, 4)}, ${fmt(p.high, 4)}]</td>
            <td>[${fmt(c.bias?.lo, 5)}, ${fmt(c.bias?.hi, 5)}]</td>
            <td>${fmt(c.bias?.mid, 5)}</td>`;
        tbody.appendChild(tr);
    }
}

function renderSteps(r) {
    const tbody = $('#step-table tbody');
    tbody.innerHTML = '';
    for (const s of r.steps) {
        const tv = r.channels.map(ch => fmt(s.transmission?.[ch], 4)).join('/');
        const dv = r.channels.map(ch => fmt(s.density?.[ch], 4)).join('/');
        const rv = r.channels.map(ch => {
            const v = s.residual?.[ch];
            return v === null || v === undefined ? '' : `${ch} ${v >= 0 ? '+' : ''}${Number(v).toFixed(4)}`;
        }).filter(Boolean).join('；') || '—';
        const tr = document.createElement('tr');
        tr.innerHTML = `<td>${s.label}</td><td>${s.stops >= 0 ? '+' : ''}${s.stops}</td>
            <td>${s.holdout ? '留验(不拟合)' : '拟合'}</td>
            <td>${s.trusted_cells}/${s.cells}</td><td>${tv}</td><td>${dv}</td><td>${rv}</td>`;
        tbody.appendChild(tr);
    }
}

function renderComponents(r) {
    const tbody = $('#component-table tbody');
    tbody.innerHTML = '';
    for (const c of r.components) {
        const tr = document.createElement('tr');
        tr.innerHTML = `<td>${c.id}</td><td>${c.cells.length}</td>
            <td class="wrap">[${c.columns.join(', ')}]</td>
            <td>${c.roles.join('/')}</td><td>${c.reading_count}</td>
            <td>${c.has_measured_column ? `是 [${c.measured_columns.join(',')}]` : '否'}</td>
            <td></td>`;
        tr.children[6].appendChild(tag(c.is_recheck_island ? 'clip-only' : 'resolved', c.is_recheck_island ? '是·孤岛' : '否'));
        tbody.appendChild(tr);
    }
}

function renderImages(r) {
    $('#img-trans').src = imageURL(r.transmission_png);
    $('#img-exp').src = imageURL(r.exposure_png);
    $('#img-ev').src = imageURL(r.evidence_png);
}

function render(r) {
    lastResult = r;
    lastOrderID = r.order_id;
    clearConflict();
    renderCards(r);
    renderFixtures(r);
    renderColumns(r);
    renderSteps(r);
    renderComponents(r);
    renderImages(r);
    $('#download-json').disabled = false;
    $('#download-md').disabled = !r.markdown;
    setStatus(`求解完成：${r.order_id}`, 'ok');
}

async function postWorkOrder(wo, { keepOnConflict = true } = {}) {
    setStatus('正在求解约束区间、重做校准与逆解…');
    try {
        const resp = await fetch(API, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(wo),
        });
        const body = await resp.json();
        if (resp.status === 422 && body.conflict) {
            showConflict(body);
            setStatus(`冲突工单 ${wo.id || ''} 无法共同满足；${keepOnConflict && lastResult ? '页面保留上一份成功校正的结果。' : ''}`, 'error');
            return null;
        }
        if (!resp.ok) {
            setStatus(`请求失败（${resp.status}）：${body.error || ''}`, 'error');
            return null;
        }
        render(body);
        return body;
    } catch (err) {
        setStatus('网络或服务错误：' + err.message, 'error');
        return null;
    }
}

async function loadSampleAndRun() {
    $('#run-sample').disabled = true;
    try {
        const resp = await fetch(`${API}/sample`);
        const wo = await resp.json();
        $('#custom-wo').value = JSON.stringify(wo, null, 2);
        await postWorkOrder(wo);
    } catch (err) {
        setStatus('载入内置工单失败：' + err.message, 'error');
    } finally {
        $('#run-sample').disabled = false;
    }
}

$('#run-sample').addEventListener('click', loadSampleAndRun);
$('#run-custom').addEventListener('click', async () => {
    let wo;
    try {
        wo = JSON.parse($('#custom-wo').value);
    } catch (err) {
        setStatus('工单 JSON 解析失败：' + err.message, 'error');
        return;
    }
    $('#run-custom').disabled = true;
    try {
        await postWorkOrder(wo);
    } finally {
        $('#run-custom').disabled = false;
    }
});
$('#download-json').addEventListener('click', () => {
    if (lastResult) save(`${lastOrderID}-realign-result.json`, JSON.stringify(lastResult, null, 2));
});
$('#download-md').addEventListener('click', () => {
    if (lastResult?.markdown) save(`${lastOrderID}-realign-report.md`, lastResult.markdown, 'text/markdown');
});

loadSampleAndRun();
