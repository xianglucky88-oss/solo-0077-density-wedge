import './grading.js';
import { boot } from './editor.js';
import { showPlane } from './planes.js';
import { calibrationGraph } from './wedge-chart.js';
import { showReport } from './readout.js';
import { bytes,save,downloadBlob } from './file.js';
import { status } from './status.js';

const layer = document.querySelector('#layer');
const image = document.querySelector('#image');
const caption = document.querySelector('#caption');
const reportStatus = status(document.querySelector('#status'));
let output;

function applyLayer() { if (output) showPlane(image,caption,output,layer.value); }
const session = boot('/api/density-wedge', out => {
    output=out;
    applyLayer();
    calibrationGraph(document.querySelector('#curve'),out.calibration.curves);
    showReport(out);
});
layer.addEventListener('change',applyLayer);
document.querySelector('#save').addEventListener('click', () => {
    if (output) save(`${image.alt}.png`,bytes(output[layer.value]),'image/png');
});
document.querySelector('#report').addEventListener('click', () => {
    if (!output) return;
    const { calibration,counts,channel_counts,crop,display_min,display_max }=output;
    save('曝光标定报告.json',JSON.stringify({calibration,counts,channel_counts,crop,display_min,display_max},null,2));
});

// ---- 调色件：在工作台内独立重开 -------------------------------------------------
const workbenchView = document.querySelector('#workbench-view');
const gradingView = document.querySelector('#grading-view');
const grading = window.Grading.mount(document.querySelector('#grading-root'), {
    embedded: true,
    onClose: () => {
        gradingView.hidden = true;
        workbenchView.hidden = false;
    },
});

function showGrading() {
    workbenchView.hidden = true;
    gradingView.hidden = false;
}

document.querySelector('#open-grading').addEventListener('click', () => {
    showGrading();
    grading.pickFile();
});

const headerGradingFile = document.querySelector('#grading-file');
headerGradingFile.addEventListener('change', () => {
    const file = headerGradingFile.files && headerGradingFile.files[0];
    headerGradingFile.value = '';
    if (!file) return;
    showGrading();
    grading.loadFile(file).catch(error => grading.setError(error.message));
});

// 下载自包含单文件 HTML 调色件（数据 + 查看器内联，可由工作台或双击独立重开）。
document.querySelector('#download-grading').addEventListener('click', async event => {
    const input = session.current();
    if (!input) { reportStatus('计算结果尚未就绪，请稍候再下载调色件', true); return; }
    const button = event.currentTarget;
    button.disabled = true;
    reportStatus('正在生成调色件…');
    try {
        const response = await fetch('/api/density-wedge/grading?format=html', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(input),
        });
        if (!response.ok) {
            const problem = await response.json().catch(() => null);
            throw new Error(problem?.error || `调色件生成失败（${response.status}）`);
        }
        const blob = await response.blob();
        downloadBlob('胶片调色件.html', blob);
        reportStatus('调色件已下载：胶片调色件.html，可用“打开调色件”在工作台重开，或直接双击打开');
    } catch (error) {
        reportStatus(error.message, true);
    } finally {
        button.disabled = false;
    }
});

// 载入题目指定的验收场景（非零原点裁区 + 红触底/蓝显示压白/绿触顶标记）。
document.querySelector('#acceptance').addEventListener('click', async () => {
    const button = document.querySelector('#acceptance');
    button.disabled = true;
    reportStatus('正在载入验收场景…');
    try {
        const response = await fetch('/api/density-wedge/acceptance');
        if (!response.ok) throw new Error(`验收场景读取失败（${response.status}）`);
        const project = await response.json();
        await session.load(project);
        reportStatus('验收场景已载入并完成首次反求：可下载调色件，或打开调色件按坐标查验标记像素');
    } catch (error) {
        reportStatus(error.message, true);
    } finally {
        button.disabled = false;
    }
});
