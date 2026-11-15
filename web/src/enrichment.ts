import type {EnrichmentObservation} from './types';
import {ageText} from './freshness';
import {countryFlag} from './flags';
const escape=(value:unknown)=>String(value??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]!));
const labels:Record<string,string>={object_type:'Object type',ownership:'Country / ownership',owner:'Owner / operator',owner_state:'Owner state',launch_date:'Launch date',operational_status:'Operational status',launch_site:'Launch site',decay_date:'Decay date',name:'Source name',alternate_name:'Alternate name',gcat_id:'GCAT identifier',international_designator:'International designator',manufacturer:'Manufacturer',gcat_type:'GCAT type code',gcat_status:'GCAT phase-end event code',parent:'Parent identifier',mass:'Launch mass (kg)',dry_mass:'Dry mass (kg)',orbit_category:'Orbit category code',launch_vehicle:'Launch vehicle'};
const sourceName=(o:EnrichmentObservation)=>`${o.kind.toUpperCase()} · ${o.source}`;
function operationalStatus(status:string,content:string){
 const state:Record<string,string>={Operational:'active','Extended mission':'active','Partially operational':'limited','Backup/standby':'standby',Spare:'standby',Nonoperational:'inactive',Decayed:'unknown',Unknown:'unknown'};
 const indicator=Object.hasOwn(state,status)?state[status]:'unknown';
 return `<span class="operational-status" data-operational-state="${indicator}" title="Catalog-reported status, not live telemetry."><span class="status-led" aria-hidden="true"></span><span>${content}</span></span>`;
}

function value(o:EnrichmentObservation,field:string){
 const names=[...new Set((o.names?.[field]||[]).map(n=>n.name))];
 const text=escape(names.length?names.join(' / '):o.fields[field]);
 if(field==='operational_status')return operationalStatus(o.fields[field],text);
 const isCountry=(o.kind==='satcat'&&field==='ownership')||(o.kind==='gcat'&&field==='owner_state');
 const flag=isCountry?countryFlag(o.kind,o.fields[field]):null;
 const content=flag?`<span class="country-value"><img class="country-flag" src="${flag.src}" alt="${escape(flag.label)}" title="${escape(flag.label)}" data-country-flag="${flag.iso||'generic'}" width="24" height="18" loading="lazy"><span>${text}</span></span>`:text;
 return content+(names.length?`<small>Code: ${escape(o.fields[field])}</small>`:'');
}
function reviewForm(o:EnrichmentObservation){
 return `<details class="review-controls"><summary>${o.decision?'Change association decision':'Review association'}</summary><form data-observation="${o.id}"><p>Decisions are attributed to your signed-in account.</p><label>Reason / supporting evidence<textarea name="reason" required minlength="3" maxlength="2000" rows="3"></textarea></label><div class="review-buttons"><button type="button" data-review-action="approve">Approve for this object</button><button type="button" data-review-action="reject">Reject association</button></div><p role="status" class="hint"></p></form></details>`;
}
function decision(o:EnrichmentObservation){
 const d=o.decision;
 return `${d?`<p class="decision-note">${escape(d.action)} · NORAD ${d.object_id}<br>${escape(d.reviewer)} · ${escape(d.decided_at)}<br>${escape(d.reason)}</p>`:''}<button type="button" class="subtle-button" data-review-history="${o.id}">Decision history</button><div class="decision-history" hidden></div>`;
}
function provenance(o:EnrichmentObservation){
 return `<div class="enrichment-provenance"><span>${escape(o.filename)} · row ${o.row_number}</span><span>Snapshot ${escape(o.observed_at)} · ${escape(ageText(o.observed_at,Date.now()))} old at current UTC</span><span>Imported ${escape(o.imported_at)} · ${escape(ageText(o.imported_at,Date.now()))} ago</span><span>${escape(o.reason)}</span>${o.source_url?`<span>Fetched ${escape(o.fetched_at)}</span><span>${escape(o.source_url)}</span>`:''}${o.kind==='gcat'?'<span>Data from GCAT · J. McDowell · planet4589.org/space/gcat</span>':''}<details><summary>Original source fields & file hash</summary><dl>${Object.entries(o.payload).map(([key,v])=>`<dt>${escape(key)}</dt><dd>${escape(v)||'—'}</dd>`).join('')}</dl><code>${escape(o.sha256)}</code></details></div>`;
}
function definitions(o:EnrichmentObservation){
 const entries=Object.entries(o.names||{});if(!entries.length)return '';
 return `<details class="enrichment-provenance"><summary>Code definitions & attribution</summary>${entries.map(([field,names])=>`<h4>${escape(labels[field]||field)}</h4>${names.map(n=>`<p>${escape(n.name)} (${escape(n.code)})<br>${escape(n.namespace)} · ${escape(n.source)}<br>Snapshot ${escape(n.observed_at)}<br><code>${escape(n.sha256)}</code></p>`).join('')}`).join('')}</details>`;
}
export function renderEnrichment(observations:EnrichmentObservation[]):string {
 const confirmed=observations.filter(o=>o.status==='matched'),review=observations.filter(o=>o.status!=='matched');
 const fields=['object_type','ownership','owner','launch_date','operational_status'];
 const overview=fields.flatMap(field=>{
  const facts=confirmed.filter(o=>o.fields[field]);if(!facts.length)return [];
  const values=[...new Set(facts.map(o=>o.fields[field]))];
  return [`<dt>${escape(labels[field])}</dt><dd>${values.length===1?value(facts[0],field):(field==='operational_status'?'<span class="operational-status source-conflict" data-operational-state="limited" title="Source records report conflicting operational statuses."><span class="status-led" aria-hidden="true"></span><span>Sources differ</span></span>':'<span class="source-conflict">Sources differ</span>')}<small>${values.length===1?escape([...new Set(facts.map(sourceName))].join(' / ')):'Compare source values below'}</small></dd>`];
 }).join('');
 const sourceAges=confirmed.map(o=>Date.parse(o.observed_at)).filter(Number.isFinite),oldest=Math.min(...sourceAges);
 const snapshotAge=sourceAges.length?`<p class="snapshot-age">Oldest enrichment snapshot: ${escape(ageText(new Date(oldest).toISOString(),Date.now()))} old at current UTC.</p>`:'';
 const sources=confirmed.length?`<details class="inspector-disclosure" id="source-comparison"><summary>Sources & comparisons <span>${confirmed.length}</span></summary><div>${confirmed.map(o=>`<article class="enrichment-source"><h4>${escape(sourceName(o))}</h4><dl>${Object.keys(o.fields).map(field=>`<dt>${escape(labels[field]||field)}</dt><dd>${value(o,field)}</dd>`).join('')}</dl>${definitions(o)}${provenance(o)}${o.decision?decision(o)+reviewForm(o):''}</article>`).join('')}</div></details>`:'';
 const extra=confirmed.some(o=>Object.keys(o.fields).some(k=>!fields.includes(k)));
 const identifiers=extra?`<details class="inspector-disclosure" id="identifiers"><summary>Names & identifiers</summary><div>${confirmed.map(o=>{
  const ids=Object.entries(o.fields).filter(([k])=>['name','alternate_name','gcat_id','international_designator'].includes(k));
  return ids.length?`<article class="enrichment-source"><h4>${escape(sourceName(o))}</h4><dl>${ids.map(([k,v])=>`<dt>${escape(labels[k])}</dt><dd>${escape(v)}</dd>`).join('')}</dl></article>`:'';
 }).join('')}</div></details>`:'';
 const reviews=review.length?`<details class="inspector-disclosure" id="enrichment-review"><summary>Identity review <span>${review.filter(o=>o.status!=='rejected').length} pending</span></summary><p class="hint">Unconfirmed or rejected associations are excluded from the overview. Decisions retain the reviewer, evidence, and original source observation.</p>${review.map(o=>`<article class="enrichment-source"><h4>${escape(sourceName(o))} · ${escape(o.record_key)}</h4><p>${escape(o.reason)}</p><p>Candidate NORAD IDs: ${o.candidates.map(escape).join(', ')||'None'}</p>${decision(o)}${reviewForm(o)}${provenance(o)}</article>`).join('')}</details>`:'';
 return `<h3>Object overview</h3>${overview?`<dl class="object-overview">${overview}</dl>${snapshotAge}`:`<p class="hint">${review.length?'No confirmed enrichment. Associations can be reviewed below.':'No enrichment for this object yet.'}</p>`}${identifiers}${sources}${reviews}`;
}
