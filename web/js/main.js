import { boot } from './editor.js';
import { showPlane } from './planes.js';
import { calibrationGraph } from './wedge-chart.js';
import { showReport, showLong } from './readout.js';
import { bytes,save } from './file.js';
const layer = document.querySelector('#layer');
const image = document.querySelector('#image');
const caption = document.querySelector('#caption');
let output;
function applyLayer() { if (output) showPlane(image,caption,output,layer.value); }
boot('/api/density-wedge', out => {
    output=out;
    applyLayer();
    calibrationGraph(document.querySelector('#curve'),out.calibration.curves);
    showReport(out);
    showLong(out);
});
layer.addEventListener('change',applyLayer);
document.querySelector('#save').addEventListener('click', () => {
    if (output) save(`${image.alt}.png`,bytes(output[layer.value]),'image/png');
});
document.querySelector('#report').addEventListener('click', () => {
    if (!output) return;
    const { calibration,counts,channel_counts,crop,display_min,display_max,long }=output;
    save('曝光标定报告.json',JSON.stringify({calibration,counts,channel_counts,crop,display_min,display_max,long},null,2));
});
