import { client } from './http.js';
import { status } from './status.js';

const editor = document.querySelector('#source');
const toggle = document.querySelector('#compute');
const report = status(document.querySelector('#status'));
const upload = document.querySelector('#upload');
const maxJSON = 32 * 1024 * 1024;
let active = false;
let input;
let derived;

export function boot(path, render, options = value => value) {
    const api = client(path);
    async function process(work, replace) {
        if (active) return;
        active = true;
        toggle.disabled = true;
        report('计算中…');
        try {
            const next = await work();
            const payload = options(next);
            const output = await api.run(payload);
            input = next;
            derived = output;
            if (replace) editor.value = JSON.stringify(next);
            render(output, payload);
            report('计算完成');
        } catch (error) {
            report(error.message, true);
        } finally {
            active = false;
            toggle.disabled = false;
        }
    }
    const recompute = () => process(() => {
        if (editor.value.length > maxJSON) throw new Error('输入超过体积上限');
        try { return JSON.parse(editor.value); }
        catch { throw new Error('请检查项目 JSON 格式'); }
    }, false);
    toggle.addEventListener('click', recompute);
    document.querySelector('#sample').addEventListener('click', () => process(api.sample, true));
    const demoLong = document.querySelector('#sample-long');
    if (demoLong) demoLong.addEventListener('click', () => process(api.sampleLong, true));
    upload.addEventListener('change', () => {
        const file = upload.files[0];
        upload.value = '';
        if (!file) return;
        if (file.size > maxJSON) return report('文件超过体积上限', true);
        return process(async () => {
            try { return JSON.parse(await file.text()); }
            catch { throw new Error('所选文件不是有效的项目 JSON'); }
        }, true);
    });
    process(api.sample, true);
    return { recompute, current: () => input, output: () => derived };
}
