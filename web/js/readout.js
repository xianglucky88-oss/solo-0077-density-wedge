import { number, element } from './dom.js';
import { table } from './table.js';
const CHANNELS = ['红', '绿', '蓝'];
const interval = v => `[${number(v[0], 3)} ~ ${number(v[1], 3)}]`;
export function showReport(out) {
    const values = out.calibration.observations.map(patch => [
        patch.label, `${number(patch.stops)} 停`, patch.density.map(v => number(v,4)).join(' / '),
        patch.holdout ? patch.residual.map(v => v == null ? '超界' : number(v,4)).join(' / ') : '拟合',
    ]);
    document.querySelector('#calibration').replaceChildren(table(['阶梯','曝光','红 / 绿 / 蓝密度','留验残差（停）'],values));
    document.querySelector('#coverage').textContent = out.long
        ? `可信 ${out.long.counts[0]} · 待查 ${out.long.counts[1]}`
        : `可信 ${out.counts[0]} · 低密界外 ${out.counts[1]} · 高密界外 ${out.counts[2]} · 触及扫描界限 ${out.counts[3]}`;
}
export function showLong(out) {
    const panel = document.querySelector('#long');
    const legend = document.querySelector('#legend');
    if (!out.long) {
        panel.hidden = true;
        legend.textContent = '证据图颜色：绿色可信，蓝色低密界外，橙色高密界外，红色触及扫描界限。';
        return;
    }
    const lg = out.long;
    panel.hidden = false;
    legend.textContent = '证据图颜色：绿色可信，橙色待查（等效档越短尺、区间多段或没有证据）。';
    const segments = lg.segments.map((segs, c) => [
        CHANNELS[c],
        segs.length ? segs.map(s => `[${number(s.low, 3)} ~ ${number(s.high, 3)}]`).join('；') : '无证据',
        segs.length ? segs.map(s => s.source).join('；') : '—',
    ]);
    document.querySelector('#long-segments').replaceChildren(
        element('h3', `场景 ${number(lg.scene_duration)}s · 各色感光偏移可行区间（停）与校准出处`),
        table(['通道', '可行区间', '校准出处'], segments));
    const nodes = [];
    for (const n of lg.nodes) {
        const state = n.verified ? '通过' : `未核验：${n.note}`;
        if (!n.explanations.length) {
            nodes.push([`${number(n.duration)}s`, state, '—', '—', '—', '—']);
            continue;
        }
        for (const ex of n.explanations) {
            nodes.push([
                `${number(n.duration)}s`, state,
                `${ex.id} 留 ${ex.kept.join('·')} 剔 ${ex.dropped.join('·') || '无'}${ex.pass ? '' : '（验收未过）'}`,
                ex.shift.map(interval).join(' '),
                Object.entries(ex.meter).map(([k, m]) => `${k} ${interval(m)}`).join(' '),
                ex.acceptance.length ? ex.acceptance.map(a => `${a.label}${a.pass ? '✓' : '✗'}`).join(' ') : '无验收阶',
            ]);
        }
    }
    document.querySelector('#long-nodes').replaceChildren(
        element('h3', '时长节点与解释（留片最多的整块试片组合）'),
        table(['节点', '核验', '解释', '感光偏移 红/绿/蓝', '共同测光误差', '验收阶'], nodes));
    const strips = lg.strips.map(s => [
        s.label + (s.accept ? '（验收）' : ''),
        `${number(s.duration)}s`,
        `${number(s.stops)} 停`,
        s.equivalent.map(v => number(v, 3)).join(' / '),
        s.on_ruler.map(v => v ? '✓' : '越尺').join(' / '),
    ]);
    document.querySelector('#long-strips').replaceChildren(
        element('h3', '试片测量（短曝等效档）'),
        table(['试片', '时长', '标称档', '等效档 红/绿/蓝', '在尺 红/绿/蓝'], strips));
}
