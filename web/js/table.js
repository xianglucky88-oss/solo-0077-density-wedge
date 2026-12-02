import { element } from './dom.js';

export function table(headings, rows) {
    const node = element('table');
    const head = node.createTHead().insertRow();
    for (const title of headings) {
        const cell = element('th', title);
        cell.scope = 'col';
        head.append(cell);
    }
    const body = node.createTBody();
    for (const row of rows) {
        const line = body.insertRow();
        for (const item of row) {
            const cell = line.insertCell();
            if (item instanceof Node) cell.append(item);
            else cell.textContent = item ?? '—';
        }
    }
    return node;
}
