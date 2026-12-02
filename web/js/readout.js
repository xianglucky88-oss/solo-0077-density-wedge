import { number } from './dom.js';
import { table } from './table.js';
export function showReport(out) {
    const values = out.calibration.observations.map(patch => [
        patch.label, `${number(patch.stops)} 停`, patch.density.map(v => number(v,4)).join(' / '),
        patch.holdout ? patch.residual.map(v => v == null ? '超界' : number(v,4)).join(' / ') : '拟合',
    ]);
    document.querySelector('#calibration').replaceChildren(table(['阶梯','曝光','红 / 绿 / 蓝密度','留验残差（停）'],values));
    document.querySelector('#coverage').textContent = `可信 ${out.counts[0]} · 低密界外 ${out.counts[1]} · 高密界外 ${out.counts[2]} · 触及扫描界限 ${out.counts[3]}`;
}
