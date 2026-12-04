import { imageURL } from './file.js';
const layers = {positive:'校正后的曝光图', scan:'扫描取景', evidence:'证据图'};
const longLayers = {positive:'还原实际曝光图', scan:'扫描取景', evidence:'证据图（绿可信·橙待查）'};
export function showPlane(node, title, report, layer) {
    const names = report.long ? longLayers : layers;
    node.src = imageURL(report[layer]);
    node.alt = names[layer];
    title.textContent = `${names[layer]} · ${report.width} × ${report.height}`;
}
