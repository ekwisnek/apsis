import {ageText} from './freshness';
import type {SatNOGSDetails} from './satnogs';

export interface DISCOSSummary {
 format:'apsis-discos-derived-v1';norad_id:number;attribution:SatNOGSDetails['attribution'];
 profiles:{mass_band:string;size_band:string;observed_at:string;sha256:string}[];
 identity_conflicts:number;notice:string;
}
const esc=(value:unknown)=>String(value??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]!));
export function renderDISCOS(data:DISCOSSummary):string {
 if(!data.profiles.length&&!data.identity_conflicts)return '';
 return `<details class="inspector-disclosure" id="discos-details"><summary>ESA DISCOS · physical context</summary><p class="hint">Derived from ESA DISCOS</p>${data.profiles.map(p=>`<article class="enrichment-source"><h4>Apsis-derived physical bands</h4><dl><dt>Mass band</dt><dd>${esc(p.mass_band)}</dd><dt>Largest reported dimension band</dt><dd>${esc(p.size_band)}</dd></dl><p class="hint">Snapshot ${esc(p.observed_at)} · ${esc(ageText(p.observed_at,Date.now()))} old</p><details><summary>Source snapshot hash</summary><code>${esc(p.sha256)}</code></details></article>`).join('')}${data.identity_conflicts?`<p class="source-conflict">${data.identity_conflicts} source association(s) withheld because international designators disagree.</p>`:''}<p class="hint">Coarse physical context; not a collision or reentry risk assessment.</p><details class="enrichment-provenance"><summary>Source & attribution</summary><p class="hint">${esc(data.notice)}</p><p class="hint">${esc(data.attribution.notice)}</p><p class="hint">${esc(data.attribution.changes)} <a href="https://discosweb.esoc.esa.int/" target="_blank" rel="noopener noreferrer">ESA DISCOS source and access terms</a></p></details></details>`;
}
