export function client(path) {
    async function request(url, init) {
        const response = await fetch(url, init);
        const body = await response.json();
        if (!response.ok) throw new Error(body.error || `请求失败（${response.status}）`);
        return body;
    }
    const post = (url, value) => request(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(value),
    });
    return {
        sample: () => request(`${path}/sample`),
        run: value => post(path, value),
        wedgeSample: () => request(`${path}/work-order-sample`),
        locate: value => post(`${path}/locate`, value),
        confirm: (order, candidateId) => post(`${path}/locate/confirm`, {
            order,
            candidate_id: candidateId,
        }),
    };
}
