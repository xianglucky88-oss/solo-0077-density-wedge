const ns = 'http://www.w3.org/2000/svg';
export function calibrationGraph(svg, curves) {
    const maxDensity = Math.max(...curves.flatMap(curve => curve.map(p => p.density)));
    const minDensity = Math.min(0,...curves.flatMap(curve => curve.map(p => p.density)));
    const start = curves[0][0].stops;
    const end = curves[0].at(-1).stops;
    const point = p => [24+(p.stops-start)/(end-start)*308,122-(p.density-minDensity)/(maxDensity-minDensity)*101];
    const axis = document.createElementNS(ns,'path');
    axis.setAttribute('d','M24 15V122H336');
    axis.classList.add('axis');
    svg.replaceChildren(axis);
    curves.forEach((curve,c) => {
        const path = document.createElementNS(ns,'polyline');
        path.setAttribute('points',curve.map(p => point(p).join(',')).join(' '));
        path.classList.add(`channel-${c}`);
        svg.append(path);
    });
}
