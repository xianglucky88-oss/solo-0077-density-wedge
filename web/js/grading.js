/*
 * 胶片调色件独立查看器（经典脚本，UMD）。
 * core 部分为纯数据/渲染逻辑，可在 Node 中 require 做验收；
 * mount 部分依赖 DOM，供工作台 index.html、/grading.html 与下载的
 * 单文件 HTML 调色件共用。
 */
(function (root, factory) {
  const api = factory();
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  if (root) root.Grading = api;
})(typeof window !== 'undefined' ? window : (typeof globalThis !== 'undefined' ? globalThis : this), function () {
  'use strict';

  const SCHEMA = 'density-wedge/grading-package';
  const SCHEMA_VERSION = 1;

  // 与 internal/film/grading.go 的 Status* 常量一一对应。
  const STATUS = [
    { code: 0, key: 'supported', label: '标尺内 · 可信', color: '#2f9e76', evidence: [28, 96, 78] },
    { code: 1, key: 'below', label: '尺下（低于标尺低端）', color: '#5b8cff', evidence: [72, 123, 232] },
    { code: 2, key: 'above', label: '尺上（高于标尺高端）', color: '#f7a93f', evidence: [247, 169, 63] },
    { code: 3, key: 'scan-bottom', label: '扫描触底（原码 ≤ 黑位）', color: '#e84461', evidence: [232, 68, 97] },
    { code: 4, key: 'scan-top', label: '扫描触顶（原码 ≥ 白位）', color: '#d63384', evidence: [232, 68, 97] },
  ];
  const CHANNELS = ['红 R', '绿 G', '蓝 B'];
  const EVIDENCE_GROUP_RGB = [
    [28, 96, 78], [72, 123, 232], [247, 169, 63], [232, 68, 97],
  ];

  function b64ToBytes(b64) {
    const bin = atob(b64);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  }
  function packageFromB64(b64) {
    return JSON.parse(new TextDecoder().decode(b64ToBytes(b64)));
  }
  function decodeCodes(pkg) {
    const bytes = b64ToBytes(pkg.codes);
    const count = pkg.width * pkg.height * 3;
    const codes = new Uint16Array(count);
    const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
    for (let i = 0; i < count; i++) codes[i] = view.getUint16(i * 2, true);
    return codes;
  }
  function decodeStatus(pkg) { return b64ToBytes(pkg.status); }
  function clamp01(v) { return Math.max(0, Math.min(1, v)); }

  // 复刻 Go film.evaluate + fit.lookup 的反解，仅用于“改显示曝光”的
  // 正片重映射；证据状态以包内 Status 字节为权威。
  function invertStops(pkg, code, ch) {
    const curve = pkg.calibration.curves[ch];
    if (code <= pkg.black) {
      return { stops: curve[curve.length - 1].stops, status: 3, density: null };
    }
    if (code >= pkg.white) {
      return { stops: curve[0].stops, status: 4, density: null };
    }
    const transmission = (code - pkg.black) / (pkg.white - pkg.black);
    const density = Math.log10(pkg.calibration.base.median[ch] / transmission);
    if (density < curve[0].density) {
      return { stops: curve[0].stops, status: 1, density };
    }
    const last = curve.length - 1;
    if (density > curve[last].density) {
      return { stops: curve[last].stops, status: 2, density };
    }
    let lo = 0, hi = curve.length;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (curve[mid].density < density) lo = mid + 1; else hi = mid;
    }
    const index = lo;
    if (index === 0) return { stops: curve[0].stops, status: 0, density };
    const a = curve[index - 1], b = curve[index];
    const stops = a.stops + (b.stops - a.stops) * (density - a.density) / (b.density - a.density);
    return { stops, status: 0, density };
  }

  // ev 为显示曝光补偿（停）：负值调暗；ev=0 与首次成片同一映射。
  function tone16(stops, pkg, ev) {
    const t = clamp01((stops + ev - pkg.display_min) / (pkg.display_max - pkg.display_min));
    return Math.round(t * 65535);
  }
  function displayChannel(pkg, code, ch, ev) {
    const inv = invertStops(pkg, code, ch);
    return Object.assign({}, inv, { v16: tone16(inv.stops, pkg, ev || 0) });
  }

  function pixelColor(pkg, codes, statusArr, pxIndex, mode, ev) {
    const out = [0, 0, 0];
    if (mode === 'evidence') {
      const sts = [statusArr[pxIndex * 3], statusArr[pxIndex * 3 + 1], statusArr[pxIndex * 3 + 2]];
      let group = 0;
      if (sts.some(s => s === 3 || s === 4)) group = 3;
      else if (sts.some(s => s === 2)) group = 2;
      else if (sts.some(s => s === 1)) group = 1;
      return EVIDENCE_GROUP_RGB[group];
    }
    for (let ch = 0; ch < 3; ch++) {
      out[ch] = Math.round(displayChannel(pkg, codes[pxIndex * 3 + ch], ch, ev).v16 / 257);
    }
    return out;
  }

  function renderMainData(pkg, codes, statusArr, ev, mode) {
    const width = pkg.width, height = pkg.height;
    const data = new Uint8ClampedArray(width * height * 4);
    for (let y = 0; y < height; y++) {
      for (let x = 0; x < width; x++) {
        const pi = y * width + x;
        const rgb = pixelColor(pkg, codes, statusArr, pi, mode, ev);
        const di = pi * 4;
        data[di] = rgb[0]; data[di + 1] = rgb[1]; data[di + 2] = rgb[2]; data[di + 3] = 255;
      }
    }
    return { width, height, data };
  }

  // sel 为原扫描坐标矩形 {x,y,w,h}；与首次裁区不相交的部分画缺数据底纹。
  function buildSubregion(pkg, codes, statusArr, sel, ev, mode) {
    const width = sel.w, height = sel.h;
    const data = new Uint8ClampedArray(width * height * 4);
    let inside = 0;
    for (let sy = 0; sy < height; sy++) {
      for (let sx = 0; sx < width; sx++) {
        const ox = sel.x + sx, oy = sel.y + sy;
        const lx = ox - pkg.crop.x, ly = oy - pkg.crop.y;
        const di = (sy * width + sx) * 4;
        if (lx >= 0 && ly >= 0 && lx < pkg.width && ly < pkg.height) {
          inside++;
          const pi = ly * pkg.width + lx;
          const rgb = pixelColor(pkg, codes, statusArr, pi, mode, ev);
          data[di] = rgb[0]; data[di + 1] = rgb[1]; data[di + 2] = rgb[2]; data[di + 3] = 255;
        } else {
          const hatch = ((sx + sy) % 10) < 2;
          const c = hatch ? [86, 72, 64] : [33, 28, 26];
          data[di] = c[0]; data[di + 1] = c[1]; data[di + 2] = c[2]; data[di + 3] = 255;
        }
      }
    }
    const ix0 = Math.max(sel.x, pkg.crop.x) - sel.x;
    const iy0 = Math.max(sel.y, pkg.crop.y) - sel.y;
    const ix1 = Math.min(sel.x + sel.w, pkg.crop.x + pkg.width) - sel.x;
    const iy1 = Math.min(sel.y + sel.h, pkg.crop.y + pkg.height) - sel.y;
    return {
      width, height, data, inside, missing: width * height - inside,
      inter: ix1 > ix0 && iy1 > iy0 ? { x: ix0, y: iy0, w: ix1 - ix0, h: iy1 - iy0 } : null,
    };
  }

  function summarize(pkg, statusArr, sel) {
    const counts = [[0, 0, 0, 0, 0], [0, 0, 0, 0, 0], [0, 0, 0, 0, 0]];
    const rx0 = Math.max(sel.x, pkg.crop.x);
    const ry0 = Math.max(sel.y, pkg.crop.y);
    const rx1 = Math.min(sel.x + sel.w, pkg.crop.x + pkg.width);
    const ry1 = Math.min(sel.y + sel.h, pkg.crop.y + pkg.height);
    let inside = 0;
    for (let oy = ry0; oy < ry1; oy++) {
      for (let ox = rx0; ox < rx1; ox++) {
        const lx = ox - pkg.crop.x, ly = oy - pkg.crop.y;
        const pi = ly * pkg.width + lx;
        for (let ch = 0; ch < 3; ch++) counts[ch][statusArr[pi * 3 + ch]]++;
        inside++;
      }
    }
    return { counts, inside, missing: sel.w * sel.h - inside };
  }

  function extractPackageFromText(text) {
    const b64Match = text.match(/window\.__GRADING_PACKAGE_B64__\s*=\s*"([A-Za-z0-9+/=\s]+?)";/);
    if (b64Match) return packageFromB64(b64Match[1].replace(/\s/g, ''));
    const marker = 'window.__GRADING_PACKAGE__ = ';
    const start = text.indexOf(marker);
    if (start >= 0) {
      const begin = start + marker.length;
      let depth = 0, inStr = false, esc = false;
      for (let i = begin; i < text.length; i++) {
        const ch = text[i];
        if (inStr) {
          if (esc) esc = false;
          else if (ch === '\\') esc = true;
          else if (ch === '"') inStr = false;
        } else if (ch === '"') inStr = true;
        else if (ch === '{') depth++;
        else if (ch === '}') { depth--; if (depth === 0) return JSON.parse(text.slice(begin, i + 1)); }
      }
    }
    try { return JSON.parse(text); } catch (e) { throw new Error('所选文件不是有效的调色件（缺少调色件数据）'); }
  }

  function validatePackage(pkg) {
    if (!pkg || typeof pkg !== 'object') throw new Error('调色件内容为空');
    if (pkg.schema !== SCHEMA) throw new Error(`不是调色件文件（schema=${pkg.schema || '未知'}）`);
    if (!pkg.crop || !pkg.calibration || !Array.isArray(pkg.calibration.curves)) {
      throw new Error('调色件缺少裁区或原校准数据');
    }
    if (pkg.width * pkg.height * 3 !== b64ToBytes(pkg.codes).length / 2) {
      throw new Error('调色件码值网格与裁区尺寸不符');
    }
    return true;
  }

  const core = {
    SCHEMA, SCHEMA_VERSION, STATUS, CHANNELS,
    packageFromB64, decodeCodes, decodeStatus, validatePackage, extractPackageFromText,
    invertStops, tone16, displayChannel, renderMainData, buildSubregion, summarize,
  };

  // ---------------- DOM 查看器 ----------------

  function h(tag, attrs, kids) {
    // 宽容调用形式：h(tag, children) 或 h(tag, text)。
    if (attrs == null) attrs = {};
    if (Array.isArray(attrs)) { kids = attrs; attrs = {}; }
    if (typeof attrs === 'string' || typeof attrs === 'number') { kids = String(attrs); attrs = {}; }
    const node = document.createElement(tag);
    if (attrs) {
      for (const [key, value] of Object.entries(attrs)) {
        if (value === null || value === undefined || value === false) continue;
        if (key === 'class') node.className = value;
        else if (key === 'text') node.textContent = value;
        else if (key === 'html') node.innerHTML = value;
        else if (key.startsWith('on') && typeof value === 'function') node.addEventListener(key.slice(2).toLowerCase(), value);
        else if (key === 'dataset') Object.assign(node.dataset, value);
        else if (key === 'style' && typeof value === 'object') Object.assign(node.style, value);
        else node.setAttribute(key, value === true ? '' : String(value));
      }
    }
    if (kids != null) {
      (Array.isArray(kids) ? kids : [kids]).forEach(kid => {
        if (kid == null) return;
        node.append(kid instanceof Node ? kid : document.createTextNode(String(kid)));
      });
    }
    return node;
  }

  function downloadText(name, text, type) {
    const url = URL.createObjectURL(new Blob([text], { type }));
    const a = document.createElement('a');
    a.href = url; a.download = name;
    document.body.append(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 4000);
  }

  function drawCurve(svg, curves) {
    const NS = 'http://www.w3.org/2000/svg';
    const all = curves.flatMap(c => c.map(k => k.density));
    const maxD = Math.max(...all);
    const minD = Math.min(0, ...all);
    const start = curves[0][0].stops;
    const end = curves[0][curves[0].length - 1].stops;
    const X = s => 24 + (s - start) / (end - start) * 308;
    const Y = d => 122 - (d - minD) / (maxD - minD) * 101;
    svg.replaceChildren();
    const axis = document.createElementNS(NS, 'path');
    axis.setAttribute('d', 'M24 15V122H336');
    axis.setAttribute('class', 'g-axis');
    svg.append(axis);
    curves.forEach((curve, c) => {
      const poly = document.createElementNS(NS, 'polyline');
      poly.setAttribute('points', curve.map(k => `${X(k.stops).toFixed(1)},${Y(k.density).toFixed(1)}`).join(' '));
      poly.setAttribute('class', `g-ch-${c}`);
      svg.append(poly);
    });
  }

  function mount(rootEl, options) {
    options = options || {};
    const state = {
      pkg: null, codes: null, status: null,
      ev: 0, mode: 'positive', sel: null, query: null,
      drag: null, dragStart: null, moved: false,
      positiveImg: null, positiveReady: false,
    };

    const errorBox = h('div', { class: 'g-error', id: 'g-error', role: 'alert' });
    const metaBox = h('div', { class: 'g-coords', id: 'g-pkg-meta' }, '尚未打开调色件');
    const fileInput = h('input', { id: 'g-file', type: 'file', class: 'g-hidden-file', accept: '.json,.html,application/json,text/html' });
    const openBtn = h('button', { type: 'button', id: 'g-open', class: 'primary', onclick: () => fileInput.click() }, '打开调色件');
    const jsonBtn = h('button', { type: 'button', id: 'g-download-json', onclick: downloadJSON }, '下载数据包');
    const closeBtn = options.embedded ? h('button', { type: 'button', id: 'g-close', onclick: () => options.onClose && options.onClose() }, '返回校正台') : null;

    const emptyBox = h('div', { class: 'g-empty', id: 'g-empty' }, [
      h('div', { class: 'big' }, '打开工作台下载的调色件'),
      h('p', { text: '选择 .json 调色件包，或直接选择下载的单文件「胶片调色件.html」。' }),
      h('p', { text: '调色件只含首次反求裁区、原校准与逐像素证据；无需原扫描文件、工单或阶梯图。' }),
      h('p', { style: { marginTop: '.8rem' } }, [openBtn]),
    ]);

    const evSlider = h('input', { id: 'g-ev', type: 'range', min: '-4', max: '4', step: '0.1', value: '0' });
    const evOut = h('output', { id: 'g-ev-out', class: 'g-ev-readout' }, '0.0 停');
    const evReset = h('button', { type: 'button', id: 'g-ev-reset', onclick: resetDisplay }, '恢复原设置');
    const modeSelect = h('select', { id: 'g-mode', onchange: e => { state.mode = e.target.value; renderMain(); renderSub(); } }, [
      h('option', { value: 'positive', text: '校正正片（显示曝光可调）' }),
      h('option', { value: 'evidence', text: '逐通道证据状态图' }),
    ]);

    const mainCanvas = h('canvas', { id: 'g-main-canvas', width: '1', height: '1', 'aria-label': '调色件正片画布' });
    const hoverBox = h('p', { class: 'g-coords', id: 'g-hover' }, '把指针移到影像上查看原扫描坐标；单击查询，拖拽选择子区');
    const legend = h('div', { class: 'g-legend', id: 'g-legend' });
    STATUS.forEach(st => legend.append(h('span', { class: 'g-chip' }, [
      h('span', { class: 'g-dot', style: { background: st.color } }), st.label,
    ])));

    const qx = h('input', { id: 'g-qx', type: 'number', step: '1', placeholder: 'X' });
    const qy = h('input', { id: 'g-qy', type: 'number', step: '1', placeholder: 'Y' });
    const queryBtn = h('button', { type: 'button', class: 'primary', id: 'g-q-query', onclick: runQueryFromInputs }, '查询');
    const queryResult = h('div', { id: 'g-query-result' });

    const sx = h('input', { id: 'g-sx', type: 'number', step: '1' });
    const sy = h('input', { id: 'g-sy', type: 'number', step: '1' });
    const sw = h('input', { id: 'g-sw', type: 'number', step: '1', min: '1' });
    const sh = h('input', { id: 'g-sh', type: 'number', step: '1', min: '1' });
    const selApply = h('button', { type: 'button', id: 'g-sel-apply', class: 'primary', onclick: applySelection }, '应用子区');
    const selClear = h('button', { type: 'button', id: 'g-sel-clear', onclick: clearSelection }, '清除子区');
    const subCanvas = h('canvas', { id: 'g-sub-canvas', width: '1', height: '1' });
    const subMeta = h('p', { class: 'g-sub-meta', id: 'g-sub-meta' });
    const summaryTable = h('table', { class: 'g-table', id: 'g-summary' });

    const curveSvg = h('svg', { id: 'g-curve', viewBox: '0 0 350 135', role: 'img', 'aria-label': '红绿蓝通道密度与曝光曲线' });
    const calMeta = h('div', { class: 'g-sub-meta', id: 'g-cal-meta' });

    const work = h('div', { class: 'grading-grid', id: 'g-work', hidden: true }, [
      h('div', { class: 'grading-col' }, [
        h('section', { class: 'g-card' }, [
          h('h2', { text: '正片显示' }),
          h('div', { class: 'g-controls' }, [
            h('div', { class: 'g-row' }, [h('label', { for: 'g-mode', text: '图层' }), modeSelect]),
            h('div', { class: 'g-row' }, [h('label', { for: 'g-ev', text: '显示曝光补偿' }), evSlider, evOut, evReset]),
            h('p', { class: 'g-stage-hint', text: '负值调暗显示，只重映射正片，不改写查询码与证据；回到 0.0 停即恢复首次成片对应像素。' }),
          ]),
          h('div', { class: 'g-stage-wrap' }, [mainCanvas]),
          hoverBox,
          legend,
        ]),
        h('section', { class: 'g-card' }, [
          h('h2', { text: '按原扫描坐标选子区' }),
          h('div', { class: 'g-query-grid' }, [
            h('label', { class: 'g-field' }, ['原扫描 X', sx]),
            h('label', { class: 'g-field' }, ['原扫描 Y', sy]),
            h('label', { class: 'g-field' }, ['宽', sw]),
            h('label', { class: 'g-field' }, ['高', sh]),
          ]),
          h('div', { class: 'g-row', style: { marginTop: '.55rem' } }, [selApply, selClear]),
          h('div', { class: 'g-sub-canvas-wrap' }, [subCanvas]),
          subMeta,
          summaryTable,
        ]),
      ]),
      h('div', { class: 'grading-col' }, [
        h('section', { class: 'g-card' }, [
          h('h2', { text: '位置证据查询' }),
          h('div', { class: 'g-query-grid' }, [
            h('label', { class: 'g-field' }, ['原扫描 X', qx]),
            h('label', { class: 'g-field' }, ['原扫描 Y', qy]),
            queryBtn,
          ]),
          queryResult,
          h('p', { class: 'g-note', text: '查询码是调色件内首次反求记录的原扫描整数码（标尺内且未触界时与首次读入相差至多一码）。显示用的 0/65535 边界档不算确定的扫描读数；尺上、尺下、扫描触顶、扫描触底分别只给对应证据状态。' }),
        ]),
        h('section', { class: 'g-card' }, [
          h('h2', { text: '原来的校准' }),
          curveSvg,
          calMeta,
        ]),
      ]),
    ]);

    const app = h('div', { class: 'grading-app' }, [
      h('header', { class: 'grading-head' }, [
        h('div', {}, [
          h('h1', { text: '调色件独立查看器' }),
          metaBox,
        ]),
        h('div', { class: 'grading-actions' }, [openBtn, jsonBtn, closeBtn, fileInput]),
      ]),
      errorBox,
      emptyBox,
      work,
    ]);
    rootEl.replaceChildren(app);

    function setError(message) { errorBox.textContent = message || ''; }

    function downloadJSON() {
      if (!state.pkg) return;
      downloadText('胶片调色件数据包.json', JSON.stringify(state.pkg, null, 2), 'application/json');
    }

    function resetDisplay() {
      state.ev = 0;
      evSlider.value = '0';
      evOut.textContent = '0.0 停';
      renderMain();
      renderSub();
    }

    evSlider.addEventListener('input', () => {
      state.ev = Number(evSlider.value);
      evOut.textContent = `${state.ev.toFixed(1)} 停`;
      renderMain();
      renderSub();
    });

    fileInput.addEventListener('change', () => {
      const file = fileInput.files && fileInput.files[0];
      fileInput.value = '';
      if (file) loadFile(file).catch(err => setError(err.message));
    });
    rootEl.addEventListener('dragover', e => { e.preventDefault(); });
    rootEl.addEventListener('drop', e => {
      e.preventDefault();
      const file = e.dataTransfer.files && e.dataTransfer.files[0];
      if (file) loadFile(file).catch(err => setError(err.message));
    });

    async function loadFile(file) {
      setError('');
      const text = await file.text();
      const pkg = core.extractPackageFromText(text);
      openPackage(pkg);
    }

    function openPackage(pkg) {
      core.validatePackage(pkg);
      setError('');
      state.pkg = pkg;
      state.codes = core.decodeCodes(pkg);
      state.status = core.decodeStatus(pkg);
      state.ev = 0; state.mode = 'positive'; state.sel = null; state.query = null;
      state.drag = null; state.dragStart = null; state.moved = false;
      state.positiveReady = false;
      evSlider.value = '0'; evOut.textContent = '0.0 停'; modeSelect.value = 'positive';

      mainCanvas.width = pkg.width; mainCanvas.height = pkg.height;
      emptyBox.hidden = true; work.hidden = false;

      const c = pkg.crop;
      metaBox.innerHTML = '';
      metaBox.append(
        h('span', { class: 'grading-badge ok', text: `${pkg.schema} v${pkg.schema_version}` }),
        h('span', { class: 'grading-badge', text: `裁区（原扫描坐标）x=${c.x} y=${c.y} ${c.width}×${c.height}` }),
        h('span', { class: 'grading-badge', text: `码值网格 ${pkg.width}×${pkg.height}` }),
      );
      calMeta.textContent = `扫描黑位 ${pkg.black} · 白位 ${pkg.white}；原显示曝光窗 ${pkg.display_min}…${pkg.display_max} 停；拟合标尺停数 ${pkg.calibration.curves[0][0].stops}…${pkg.calibration.curves[0][pkg.calibration.curves[0].length - 1].stops}。校准曲线逐通道保留，改显示曝光始终使用这套原校准。`;
      drawCurve(curveSvg, pkg.calibration.curves);

      // 原设置下的权威首次成片：直接使用包内 16 位正片 PNG，保证逐像素复原。
      state.positiveImg = new Image();
      state.positiveImg.onload = () => { state.positiveReady = true; renderMain(); renderSub(); };
      state.positiveImg.src = `data:image/png;base64,${pkg.positive_png}`;

      // 默认子区就是首次裁区本身；默认查询裁区中心。
      sx.value = String(c.x); sy.value = String(c.y); sw.value = String(c.width); sh.value = String(c.height);
      state.sel = { x: c.x, y: c.y, w: c.width, h: c.height };
      qx.value = String(c.x + Math.floor(pkg.width / 2));
      qy.value = String(c.y + Math.floor(pkg.height / 2));

      renderMain();
      renderSub();
      runQueryFromInputs();
    }

    function putFrame(canvas, frame) {
      canvas.width = frame.width; canvas.height = frame.height;
      const ctx = canvas.getContext('2d');
      ctx.imageSmoothingEnabled = false;
      ctx.putImageData(new ImageData(frame.data, frame.width, frame.height), 0, 0);
      return ctx;
    }

    function drawOverlay(ctx) {
      const pkg = state.pkg;
      if (state.query && state.query.inside) {
        const lx = state.query.ox - pkg.crop.x, ly = state.query.oy - pkg.crop.y;
        ctx.strokeStyle = '#ffd1a5'; ctx.lineWidth = 1;
        ctx.beginPath();
        ctx.arc(lx + 0.5, ly + 0.5, Math.max(2, Math.min(pkg.width, pkg.height) * 0.08), 0, Math.PI * 2);
        ctx.stroke();
      }
      const rect = state.drag || state.sel;
      if (rect) {
        const rx = rect.x - pkg.crop.x, ry = rect.y - pkg.crop.y;
        ctx.strokeStyle = '#edab72'; ctx.lineWidth = 1; ctx.setLineDash([3, 2]);
        ctx.strokeRect(rx + 0.5, ry + 0.5, rect.w, rect.h);
        ctx.setLineDash([]);
      }
    }

    function renderMain() {
      if (!state.pkg) return;
      const ctx = mainCanvas.getContext('2d');
      ctx.imageSmoothingEnabled = false;
      if (state.mode === 'positive' && state.ev === 0 && state.positiveReady) {
        ctx.clearRect(0, 0, mainCanvas.width, mainCanvas.height);
        ctx.drawImage(state.positiveImg, 0, 0, mainCanvas.width, mainCanvas.height);
      } else {
        const frame = core.renderMainData(state.pkg, state.codes, state.status, state.ev, state.mode);
        ctx.putImageData(new ImageData(frame.data, frame.width, frame.height), 0, 0);
      }
      drawOverlay(ctx);
    }

    function renderSub() {
      if (!state.pkg || !state.sel) return;
      const frame = core.buildSubregion(state.pkg, state.codes, state.status, state.sel, state.ev, state.mode);
      const ctx = putFrame(subCanvas, frame);
      // 原设置下，子区落在裁区内的部分直接绘制包内首次成片 PNG 的对应源矩形，
      // 保证调回原设置时同一子区逐像素恢复首次成片；裁区外仍是缺数据底纹。
      if (state.mode === 'positive' && state.ev === 0 && state.positiveReady && frame.inter) {
        const c = state.pkg.crop, sel = state.sel, inter = frame.inter;
        const srcX = inter.x + (sel.x - c.x);
        const srcY = inter.y + (sel.y - c.y);
        ctx.imageSmoothingEnabled = false;
        ctx.drawImage(state.positiveImg, srcX, srcY, inter.w, inter.h, inter.x, inter.y, inter.w, inter.h);
      }
      if (frame.inter) {
        ctx.strokeStyle = '#edab72'; ctx.lineWidth = 1; ctx.setLineDash([3, 2]);
        ctx.strokeRect(frame.inter.x + 0.5, frame.inter.y + 0.5, frame.inter.w, frame.inter.h);
        ctx.setLineDash([]);
      }
      // 缺数据带标注。
      ctx.fillStyle = '#ff988b';
      ctx.font = '12px system-ui, sans-serif';
      ctx.textBaseline = 'middle';
      const labelBand = (x, y, w, h) => {
        if (w >= 26 && h >= 14) ctx.fillText('缺数据', x + 4, y + h / 2);
      };
      const sel = state.sel, c = state.pkg.crop;
      if (sel.y < c.y) labelBand(0, 0, sel.w, c.y - sel.y);
      if (sel.y + sel.h > c.y + c.height) labelBand(0, c.y + c.height - sel.y, sel.w, sel.y + sel.h - c.y - c.height);
      if (sel.x < c.x) labelBand(0, Math.max(0, c.y - sel.y), c.x - sel.x, c.height);
      if (sel.x + sel.w > c.x + c.width) labelBand(c.x + c.width - sel.x, Math.max(0, c.y - sel.y), sel.x + sel.w - c.x - c.width, c.height);

      subMeta.textContent = `子区为原扫描坐标 x=${sel.x} y=${sel.y} ${sel.w}×${sel.h}；裁区内 ${frame.inside} 像素，超出首次裁区 ${frame.missing} 像素已标为缺数据。`;
      renderSummary();
    }

    function renderSummary() {
      const { counts, inside, missing } = core.summarize(state.pkg, state.status, state.sel);
      const head = h('tr', {}, [h('th', { text: '通道' }), ...STATUS.map(st => h('th', { text: st.short || st.label.split('（')[0] }))]);
      const bodyRows = CHANNELS.map((name, ch) => h('tr', {}, [
        h('td', { text: name }),
        ...counts[ch].map((n, i) => h('td', { style: { color: STATUS[i].color }, text: String(n) })),
      ]));
      const foot = h('tr', {}, [
        h('td', { text: `合计裁区内 ${inside} · 缺数据 ${missing}` }),
        h('td', { colspan: '5', text: '计数来自首次反求证据，不随显示曝光变化' }),
      ]);
      summaryTable.replaceChildren();
      const thead = h('thead', {}, [head]);
      const tbody = h('tbody', {}, bodyRows);
      const tfoot = h('tfoot', {}, [foot]);
      summaryTable.append(thead, tbody, tfoot);
    }

    function channelDetail(pkg, code, ch, st) {
      const curve = pkg.calibration.curves[ch];
      if (st === 3) {
        return `原扫描整数码 ${code} ≤ 黑位 ${pkg.black}：扫描触底，读数已截断、失去可信度；正片仅借用曲线高端端点档 ${curve[curve.length - 1].stops} 停作显示，该显示档不是确定的扫描读数。`;
      }
      if (st === 4) {
        return `原扫描整数码 ${code} ≥ 白位 ${pkg.white}：扫描触顶，读数已截断、失去可信度；正片仅借用曲线低端端点档 ${curve[0].stops} 停作显示，该显示档不是确定的扫描读数。`;
      }
      const inv = core.invertStops(pkg, code, ch);
      if (st === 1) {
        return `原扫描整数码 ${code}（在黑白位之间）；密度 ${inv.density.toFixed(4)} 低于标尺低端 ${curve[0].density.toFixed(4)}：尺下外推，端点反解约 ${inv.stops.toFixed(2)} 停，仅作证据状态，不算确定读数。`;
      }
      if (st === 2) {
        return `原扫描整数码 ${code}（在黑白位之间）；密度 ${inv.density.toFixed(4)} 高于标尺高端 ${curve[curve.length - 1].density.toFixed(4)}：尺上外推，端点反解约 ${inv.stops.toFixed(2)} 停，仅作证据状态，不算确定读数。`;
      }
      return `原扫描整数码 ${code}；密度 ${inv.density.toFixed(4)} 落在拟合标尺内，原校准插值反解 ${inv.stops.toFixed(3)} 停：标尺内可信。`;
    }

    function renderQuery(ox, oy) {
      const pkg = state.pkg, c = pkg.crop;
      queryResult.replaceChildren();
      if (ox < c.x || oy < c.y || ox >= c.x + c.width || oy >= c.y + c.height) {
        state.query = { ox, oy, inside: false };
        queryResult.append(h('div', { class: 'g-channel' }, [
          h('div', { class: 'g-channel-head' }, [
            h('span', { class: 'g-channel-name', text: `原扫描坐标 (${ox}, ${oy})` }),
            h('span', { class: 'g-status', style: { color: '#ff988b' }, text: '缺数据' }),
          ]),
          h('p', { class: 'g-evidence-detail g-missing', text: `该位置在首次反求裁区 ${c.x},${c.y} ${c.width}×${c.height} 之外；调色件交件范围只限首次裁区，没有该位置的扫描证据。` }),
        ]));
        renderMain();
        return;
      }
      const lx = ox - c.x, ly = oy - c.y;
      state.query = { ox, oy, inside: true };
      const pi = ly * pkg.width + lx;
      CHANNELS.forEach((name, ch) => {
        const code = state.codes[pi * 3 + ch];
        const st = state.status[pi * 3 + ch];
        const meta = STATUS[st];
        queryResult.append(h('div', { class: 'g-channel' }, [
          h('div', { class: 'g-channel-head' }, [
            h('span', { class: 'g-channel-name', style: { color: ['#fb765c', '#9bc08b', '#6da8f4'][ch] }, text: name }),
            h('span', { class: 'g-code', text: String(code) }),
            h('span', { class: 'g-status', style: { color: meta.color }, text: meta.label }),
          ]),
          h('p', { class: 'g-evidence-detail', text: channelDetail(pkg, code, ch, st) }),
        ]));
      });
      renderMain();
    }

    function runQueryFromInputs() {
      if (!state.pkg) return;
      const ox = Math.trunc(Number(qx.value));
      const oy = Math.trunc(Number(qy.value));
      if (!Number.isFinite(ox) || !Number.isFinite(oy)) { setError('请输入有效的原扫描 X、Y 整数坐标'); return; }
      setError('');
      renderQuery(ox, oy);
    }

    function readRectInputs() {
      const x = Math.trunc(Number(sx.value)), y = Math.trunc(Number(sy.value));
      const w = Math.trunc(Number(sw.value)), h = Math.trunc(Number(sh.value));
      if ([x, y, w, h].some(v => !Number.isFinite(v))) throw new Error('子区坐标与宽高必须是整数');
      if (w < 1 || h < 1 || w > 2048 || h > 2048 || w * h > 4000000) throw new Error('子区宽高须在 1–2048 且面积不超过 400 万像素');
      return { x, y, w, h };
    }
    function applySelection() {
      if (!state.pkg) return;
      try {
        state.sel = readRectInputs();
        setError('');
        renderSub(); renderMain();
      } catch (e) { setError(e.message); }
    }
    function clearSelection() {
      if (!state.pkg) return;
      const c = state.pkg.crop;
      sx.value = String(c.x); sy.value = String(c.y); sw.value = String(c.width); sh.value = String(c.height);
      state.sel = { x: c.x, y: c.y, w: c.width, h: c.height };
      setError('');
      renderSub(); renderMain();
    }

    // 画布指针：悬停坐标、单击查询、拖拽框选子区（坐标全部换算回原扫描系）。
    function eventLocal(e) {
      const rect = mainCanvas.getBoundingClientRect();
      return {
        fx: (e.clientX - rect.left) / rect.width * mainCanvas.width,
        fy: (e.clientY - rect.top) / rect.height * mainCanvas.height,
      };
    }
    mainCanvas.addEventListener('pointermove', e => {
      if (!state.pkg) return;
      const p = eventLocal(e);
      const ox = state.pkg.crop.x + Math.floor(p.fx);
      const oy = state.pkg.crop.y + Math.floor(p.fy);
      if (state.dragStart) {
        const dx = p.fx - state.dragStart.fx, dy = p.fy - state.dragStart.fy;
        if (Math.hypot(dx, dy) > 2) state.moved = true;
        if (state.moved) {
          const x0 = state.dragStart.ox, y0 = state.dragStart.oy;
          const x1 = ox, y1 = oy;
          state.drag = { x: Math.min(x0, x1), y: Math.min(y0, y1), w: Math.abs(x1 - x0) + 1, h: Math.abs(y1 - y0) + 1 };
          renderMain();
        }
      }
      hoverBox.textContent = `原扫描坐标 (${ox}, ${oy}) · 裁区局部 (${Math.floor(p.fx)}, ${Math.floor(p.fy)})`;
    });
    mainCanvas.addEventListener('pointerdown', e => {
      if (!state.pkg) return;
      const p = eventLocal(e);
      mainCanvas.setPointerCapture(e.pointerId);
      state.dragStart = { fx: p.fx, fy: p.fy, ox: state.pkg.crop.x + Math.floor(p.fx), oy: state.pkg.crop.y + Math.floor(p.fy) };
      state.moved = false; state.drag = null;
    });
    mainCanvas.addEventListener('pointerup', e => {
      if (!state.pkg || !state.dragStart) return;
      const p = eventLocal(e);
      const ox = state.pkg.crop.x + Math.floor(p.fx), oy = state.pkg.crop.y + Math.floor(p.fy);
      if (state.moved && state.drag) {
        const sel = state.drag;
        sx.value = String(sel.x); sy.value = String(sel.y); sw.value = String(sel.w); sh.value = String(sel.h);
        state.sel = sel; state.drag = null; state.dragStart = null;
        renderSub(); renderMain();
      } else {
        state.drag = null; state.dragStart = null;
        qx.value = String(ox); qy.value = String(oy);
        renderQuery(ox, oy);
      }
    });
    mainCanvas.addEventListener('pointercancel', () => { state.drag = null; state.dragStart = null; renderMain(); });

    return {
      openPackage, loadFile, pickFile: () => fileInput.click(),
      setError,
      show: () => { rootEl.scrollIntoView({ block: 'start' }); },
      resetDisplay,
      state,
    };
  }

  function bootStandalone() {
    const root = document.getElementById('grading-root');
    if (!root) return null;
    const controller = mount(root, { standalone: true });
    const b64 = globalThis.__GRADING_PACKAGE_B64__;
    if (b64) controller.openPackage(core.packageFromB64(b64));
    return controller;
  }

  return { core, mount, bootStandalone, SCHEMA, STATUS, CHANNELS };
});
