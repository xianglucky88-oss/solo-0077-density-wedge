import { imageURL } from './file.js';
const layers = {positive:'校正后的曝光图', scan:'扫描取景', evidence:'证据图'};
export function showPlane(node, title, report, layer) {
    node.src = imageURL(report[layer]);
    node.alt = layers[layer];
    title.textContent = `${layers[layer]} · ${report.width} × ${report.height}`;
}
