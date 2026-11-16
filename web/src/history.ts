import type {History} from './types';
export const historyMetrics={perigee:'Mean perigee · km',apogee:'Mean apogee · km',inclination:'Inclination · °',period:'Period · min'};
export type Metric=keyof typeof historyMetrics;
export function orbitalMetric(h:Pick<History,'omm'>,key:Metric){
 const n=h.omm.MEAN_MOTION,e=h.omm.ECCENTRICITY;
 const a=Math.cbrt(398600.8/Math.pow(n*2*Math.PI/86400,2));
 return key==='period'?1440/n:key==='inclination'?h.omm.INCLINATION:a*(key==='perigee'?1-e:1+e)-6378.135;
}
export function uniqueHistory(history:History[]){return [...new Map(history.map(h=>[h.element_id,h])).values()].sort((a,b)=>Date.parse(a.epoch)-Date.parse(b.epoch)||a.element_id-b.element_id)}
export function renderTimeline(history:History[],metric:Metric='perigee',chosen?:number){
 const rows=uniqueHistory(history);if(!rows.length)return '<p class="hint">No orbital observations available.</p>';
 const values=rows.map(h=>orbitalMetric(h,metric));const low=Math.min(...values),high=Math.max(...values),first=Date.parse(rows[0].epoch),last=Date.parse(rows.at(-1)!.epoch);
 const xy=rows.map((h,i)=>[25+250*(Date.parse(h.epoch)-first)/(last-first||1),85-65*(values[i]-low)/(high-low||1)]);
 const found=rows.findIndex(h=>h.element_id===chosen);const index=found<0?rows.length-1:found;
 return `<label for="history-metric">HISTORY METRIC</label><select id="history-metric">${Object.entries(historyMetrics).map(([key,label])=>`<option value="${key}" ${key===metric?'selected':''}>${label}</option>`).join('')}</select><svg id="history-chart" viewBox="0 0 300 115" role="img" aria-label="${historyMetrics[metric]}, ${rows.length} retained element sets"><text x="0" y="12">${high.toFixed(2)}</text><text x="0" y="105">${low.toFixed(2)}</text><polyline points="${xy.map(p=>p.join(',')).join(' ')}"/>${xy.map(([x,y],i)=>`<circle cx="${x}" cy="${y}" r="${i===index?5:3}"/>`).join('')}</svg><label for="history-scrub">RETAINED ELEMENT SET · ${rows.length} observations</label><input id="history-scrub" type="range" min="0" max="${rows.length-1}" value="${index}" ${rows.length===1?'disabled':''}><p id="history-value" class="hint">${new Date(rows[index].epoch).toISOString()}<br>${values[index].toFixed(3)} ${historyMetrics[metric].split(' · ')[1]}</p><button class="subtle-button" data-history="${rows[index].element_id}">View selected epoch</button><p class="hint">${rows.length===1?'Only one element set is retained. Import additional snapshots to reveal trends. ':''}Points are retained element sets, not a continuous measured trajectory. Same-epoch revisions remain separate. Mean perigee/apogee use WGS-72 constants and are approximate. Selecting an epoch uses that set for the selected object; other objects retain their latest elements.</p>`;
}
