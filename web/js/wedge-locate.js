import { client } from './http.js';
import { status } from './status.js';
import { element, button, number } from './dom.js';
import { table } from './table.js';
import { imageURL } from './file.js';

const SVG_NS = 'http://www.w3.org/2000/svg';

function directionText(dir) {
    return dir === -1 ? '反向阅读（调头）' : '正向阅读';
}

function badge(text, ok) {
    return element('span', text, `badge ${ok ? 'ok' : 'bad'}`);
}

// 在原扫描坐标上绘制工单圈选框与聚焦候选的全部槽位（含缺失格编号）。
function drawOverlay(container, order, result, focus) {
    const img = container.querySelector('#wedge-scan');
    const svg = container.querySelector('#wedge-svg');
    const caption = container.querySelector('#wedge-caption');
    const draw = () => {
        if (!img.naturalWidth) return;
        const width = img.naturalWidth, height = img.naturalHeight;
        svg.setAttribute('viewBox', `0 0 ${width} ${height}`);
        svg.replaceChildren();

        const rect = (r, cls, label, title) => {
            const node = document.createElementNS(SVG_NS, 'rect');
            node.setAttribute('x', r.x);
            node.setAttribute('y', r.y);
            node.setAttribute('width', r.width);
            node.setAttribute('height', r.height);
            node.classList.add(cls);
            if (title) {
                const t = document.createElementNS(SVG_NS, 'title');
                t.textContent = title;
                node.append(t);
            }
            svg.append(node);
            if (label) {
                const text = document.createElementNS(SVG_NS, 'text');
                text.setAttribute('x', r.x + r.width / 2);
                text.setAttribute('y', Math.max(10, r.y + 11));
                text.setAttribute('text-anchor', 'middle');
                text.classList.add('slot-label');
                text.textContent = label;
                svg.append(text);
            }
        };

        // 工单圈出的窄条包络（白色虚线）。
        for (const s of order.strips || []) {
            rect(s.rect, 'hint-rect', s.label || '圈出窄条',
                `工单圈选 ${s.label || ''} x=${s.rect.x} y=${s.rect.y} ${s.rect.width}×${s.rect.height}`);
        }
        // 独立参考阶定位块（绿色）。
        for (const r of order.references || []) {
            if (r.area && r.area.width) {
                rect(r.area, 'ref-rect', r.label,
                    `独立参考阶 ${r.label} 记录 ${r.stops} 停；定位块 x=${r.area.x} y=${r.area.y}`);
            }
        }

        if (focus) {
            rect(focus.strip, 'candidate-strip', null,
                `候选 ${focus.id} 条带包络 x=${focus.strip.x} y=${focus.strip.y} ${focus.strip.width}×${focus.strip.height}`);
            for (const s of focus.slots) {
                const cls = s.state === 'missing' ? 'slot-missing'
                    : s.state === 'reference' ? 'slot-reference' : 'slot-fit';
                const label = s.state === 'missing' ? `缺#${s.index}`
                    : s.state === 'reference' ? `核#${s.index}` : `${s.index}`;
                rect(s.rect, cls, label,
                    `槽位 #${s.index}（${s.state}）x=${s.rect.x} y=${s.rect.y} ${s.rect.width}×${s.rect.height}；归属 ${number(s.stops, 2)} 停`);
            }
            caption.textContent = `候选 ${focus.id} · ${focus.axis === 'horizontal' ? '水平条' : '垂直条'} · ${directionText(focus.direction)} · 阶距 ${number(focus.pitch, 2)}px · ${focus.slot_count} 格位 / ${focus.fit_count} 拟合阶`;
        } else {
            caption.textContent = `原扫描坐标 ${width}×${height}；未选择候选`;
        }
    };
    if (img.complete && img.naturalWidth) draw();
    else img.addEventListener('load', draw, { once: true });
}

function slotTable(candidate) {
    const rows = candidate.slots.map(s => [
        s.index,
        ({ fit: '拟合', missing: '缺失（保留编号）', reference: '独立核对' })[s.state] || s.state,
        `${s.rect.x}, ${s.rect.y}`,
        `${s.rect.width}×${s.rect.height}`,
        number(s.center.x, 1), number(s.center.y, 1),
        number(s.stops, 2),
        s.density ? s.density.map(v => number(v, 3)).join(' / ') : '—',
    ]);
    return table(['编号', '状态', '块左上 x,y', '块尺寸', '中心 x', '中心 y', '归属停数', 'R/G/B 密度'], rows);
}

function checkTable(candidate) {
    if (!candidate.checks || candidate.checks.length === 0) {
        return element('p', '该候选无独立参考核对记录。');
    }
    const rows = candidate.checks.map(c => [
        c.label,
        number(c.stops, 2),
        c.snapped_index < 0 ? '未吸附' : `#${c.snapped_index}`,
        number(c.snap_error, 2),
        c.residual.map(v => number(v, 4)).join(' / '),
        badge(c.pass ? '通过' : '不通过', c.pass),
        c.reason || '',
    ]);
    return table(['核对阶', '记录停数', '吸附格', '吸附误差px', '残差 R/G/B（停）', '结论', '原因'], rows);
}

export function initWedge(path, publish) {
    const api = client(path);
    const source = document.querySelector('#wedge-source');
    const result = document.querySelector('#wedge-result');
    const statusNode = status(document.querySelector('#wedge-status'));
    const upload = document.querySelector('#wedge-upload');
    let order = null;
    let last = null;
    let focusId = null;

    function renderOverlay() {
        const host = result.querySelector('#wedge-overlay-host');
        if (!host || !order) return;
        const focus = last ? (last.candidates.find(c => c.id === focusId) || last.selected || last.tied?.[0] || last.candidates[0]) : null;
        drawOverlay(result, order, last, focus);
    }

    function renderCandidates() {
        const list = result.querySelector('#wedge-candidate-list');
        if (!list || !last) return;
        list.replaceChildren();
        const tiedIds = new Set((last.tied || []).map(c => c.id));
        for (const c of last.candidates) {
            const card = element('div', null, `cand-card${tiedIds.has(c.id) ? ' tied' : ''}${c.id === focusId ? ' focused' : ''}`);
            const head = element('div', null, 'cand-head');
            const title = element('strong', `${c.rank}. ${c.id}`);
            head.append(title);
            head.append(badge(c.checks_passed ? '核对通过' : '核对未过', c.checks_passed));
            if (tiedIds.has(c.id)) head.append(badge('同分待确认', false));
            card.append(head);
            const meta = element('div', null, 'cand-meta');
            meta.textContent = `${c.source} · ${c.axis === 'horizontal' ? '水平' : '垂直'} · ${directionText(c.direction)} · 阶距 ${number(c.pitch, 2)}px · ${c.slot_count} 格位 · 可信拟合 ${c.fit_count} · 最大核对残差 ${number(c.max_residual, 4)} 停`;
            card.append(meta);
            if (c.reasons && c.reasons.length) {
                card.append(element('div', c.reasons.join('；'), 'cand-reasons'));
            }
            const actions = element('div', null, 'actions cand-actions');
            const viewBtn = button('在原位坐标查看', () => {
                focusId = c.id;
                renderCandidates();
                renderOverlay();
                result.querySelector('#wedge-coords').replaceChildren(slotTable(c), checkTable(c));
            });
            actions.append(viewBtn);
            if (last.status === 'ambiguous' && tiedIds.has(c.id)) {
                const confirmBtn = button('确认采用此候选并发布逆解', () => confirmCandidate(c.id), 'primary');
                actions.append(confirmBtn);
            }
            card.append(actions);
            list.append(card);
        }
    }

    function renderAll(confirmedId) {
        result.replaceChildren();
        // 原位坐标图
        const figure = element('figure', null, 'wedge-figure');
        const host = element('div', null, 'scan-overlay');
        host.id = 'wedge-overlay-host';
        const img = document.createElement('img');
        img.id = 'wedge-scan';
        img.alt = '工单原扫描图与阶梯槽位坐标叠加';
        img.src = imageURL(order.scan);
        const svg = document.createElementNS(SVG_NS, 'svg');
        svg.id = 'wedge-svg';
        svg.setAttribute('role', 'img');
        svg.setAttribute('aria-label', '原扫描坐标槽位叠加图');
        host.append(img, svg);
        const caption = element('figcaption', null, '');
        caption.id = 'wedge-caption';
        figure.append(host, caption);
        result.append(figure);

        if (last) {
            const bannerText = last.status === 'ready'
                ? `仲裁结论：唯一最优候选 ${last.selected.id}，已用拟合阶建立曝光尺并通过 ${last.selected.checks.length} 处独立核对，逆解已发布到主视图。`
                : last.status === 'ambiguous'
                    ? `仲裁结论：${last.tied.length} 个候选同分且槽位归属不同。下图与坐标表给出原位位置，请人工确认；确认前未发布新逆解。`
                    : '仲裁结论：没有候选满足全部闸门，请检查工单阶距范围、容差或圈选框。';
            const banner = element('p', bannerText, `wedge-banner ${last.status}`);
            result.append(banner);
        }

        const listWrap = element('details', null, '');
        listWrap.open = last && last.candidates.length <= 12;
        listWrap.append(element('summary', `候选列表（${last ? last.candidates.length : 0}）`));
        const list = element('div', null, 'cand-list');
        list.id = 'wedge-candidate-list';
        listWrap.append(list);
        result.append(listWrap);

        const coords = element('div', null, 'wedge-coords');
        coords.id = 'wedge-coords';
        result.append(coords);

        renderCandidates();
        renderOverlay();
        const focus = last ? (last.candidates.find(c => c.id === focusId) || last.selected || last.tied?.[0] || last.candidates[0]) : null;
        if (focus) coords.replaceChildren(element('h3', `候选 ${focus.id} 的原位槽位坐标`), slotTable(focus), element('h3', '独立核对阶验证（不参与拟合）'), checkTable(focus));
        if (confirmedId) statusNode(`已确认候选 ${confirmedId} 并发布新逆解，主曝光图已更新。`);
    }

    async function loadSample() {
        try {
            statusNode('正在载入定位核验工单…');
            const o = await api.wedgeSample();
            order = o;
            source.value = JSON.stringify(o, null, 2);
            last = null;
            focusId = null;
            renderAll();
            statusNode('已载入核验图（倒置条 + 亮斑盖中间格 + 旁边干扰条），开始查找…');
            await run();
        } catch (error) {
            statusNode(error.message, true);
        }
    }

    async function run() {
        let parsed;
        try {
            parsed = JSON.parse(source.value);
        } catch {
            statusNode('工单 JSON 格式不正确', true);
            return;
        }
        order = parsed;
        statusNode('正在原扫描坐标搜索连续槽位并仲裁…');
        try {
            const res = await api.locate(parsed);
            last = res;
            focusId = res.selected?.id || res.tied?.[0]?.id || res.candidates[0]?.id || null;
            renderAll();
            if (res.status === 'ready' && res.report) {
                publish(res.report);
                const layer = document.querySelector('#layer');
                if (layer) layer.value = 'positive';
                const s = res.selected;
                statusNode(`完成：选定 ${s.id}（${directionText(s.direction)}，阶距 ${number(s.pitch, 1)}px，可信拟合 ${s.fit_count} 阶，${s.checks.length} 处独立核对全部通过，最大残差 ${number(s.max_residual, 4)} 停）；逆解已发布。`);
            } else if (res.status === 'ambiguous') {
                statusNode(`歧义：${res.tied.length} 个同分候选归属不同，已显示原位坐标；请在候选卡片中确认后发布。`, true);
            } else {
                statusNode('未找到通过全部闸门的候选：' + (res.warnings || []).join('；'), true);
            }
        } catch (error) {
            statusNode(error.message, true);
        }
    }

    async function confirmCandidate(id) {
        if (!order) return;
        statusNode(`人工确认候选 ${id}，正在发布新逆解…`);
        try {
            const report = await api.confirm(order, id);
            publish(report);
            const layer = document.querySelector('#layer');
            if (layer) layer.value = 'positive';
            focusId = id;
            renderAll(id);
        } catch (error) {
            statusNode(error.message, true);
        }
    }

    document.querySelector('#wedge-sample').addEventListener('click', loadSample);
    document.querySelector('#wedge-run').addEventListener('click', run);
    upload.addEventListener('change', () => {
        const file = upload.files[0];
        upload.value = '';
        if (!file) return;
        if (file.size > 32 * 1024 * 1024) return statusNode('文件超过体积上限', true);
        const reader = new FileReader();
        reader.onload = () => {
            source.value = String(reader.result || '');
            run();
        };
        reader.onerror = () => statusNode('工单文件读取失败', true);
        reader.readAsText(file);
    });

    loadSample();
}
