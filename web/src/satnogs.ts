import {ageText} from './freshness';

interface Attribution {title:string;creator:string;source_url:string;license_id:string;license_url:string;changes:string;notice:string}
interface Provenance {source:string;sha256:string;observed_at:string;imported_at:string;source_url:string;filename:string}
interface RecordData {record_id:string;sat_id:string;norad_cat_id:number|null;norad_follow_id:number|null;association:string;attribution:Attribution;provenance:Provenance;original:Record<string,unknown>;[key:string]:unknown}
export interface SatNOGSDetails {format:'apsis-satnogs-object';version:1;norad_id:number;attribution:Attribution;satellites:RecordData[];transmitters:RecordData[];identity_conflicts:number;truncated:boolean;notices:string[]}
const esc=(value:unknown)=>String(value??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]!));
function link(value:unknown,label?:string){
 const text=String(value??'');if(!text)return '—';
 try{const url=new URL(text);if(['https:','http:'].includes(url.protocol)&&!url.username&&!url.password)return `<a href="${esc(url.href)}" target="_blank" rel="noopener noreferrer">${esc(label??text)}</a>`}catch{}
 return esc(text);
}
function frequency(low:unknown,high:unknown){
 if(typeof low!=='number'&&typeof high!=='number')return 'Not supplied';
 const hz=(v:unknown)=>typeof v==='number'?`${v.toLocaleString('en-US',{maximumFractionDigits:6})} Hz`:'Unknown';
 return low===high||high==null?hz(low):`${hz(low)} – ${hz(high)}`;
}
function credit(a:Attribution){return `<p class="hint">${esc(a.creator)} · ${link(a.source_url,a.title)} · ${link(a.license_url,'CC BY-SA 4.0')}<br>${esc(a.changes)}<br>${esc(a.notice)}</p>`}
function fields(record:RecordData,items:[string,string][]){return `<dl>${items.filter(([key])=>record[key]!=null&&record[key]!=='').map(([key,label])=>`<dt>${esc(label)}</dt><dd>${key==='website'||key==='citation'||key==='iaru_coordination_url'?link(record[key]):esc(record[key])}</dd>`).join('')}</dl>`}
function provenance(record:RecordData){const p=record.provenance;return `<p class="hint">${esc(record.association)}<br>Source ${esc(p.source)} · snapshot ${esc(p.observed_at)} (${esc(ageText(p.observed_at,Date.now()))} old)<br>Imported ${esc(p.imported_at)}<br>${p.source_url?link(p.source_url):'Offline source file'} · ${esc(p.filename)}<br>SHA-256 <code>${esc(p.sha256)}</code></p><details><summary>Original SatNOGS record & attribution</summary><pre>${esc(JSON.stringify({attribution:record.attribution,original:record.original},null,2))}</pre></details>`}

export function renderSatNOGS(data:SatNOGSDetails):string{
 const satellites=data.satellites,confirmed=data.transmitters.filter(r=>!r.association.startsWith('Conflicting')),conflicts=data.transmitters.filter(r=>r.association.startsWith('Conflicting'));
 const satelliteCards=satellites.map(r=>`<article class="enrichment-source"><h4>${esc(r.name??r.sat_id)}</h4>${fields(r,[['sat_id','SatNOGS ID'],['names','Alternate names'],['status','SatNOGS catalog status'],['operator','Reported operator'],['countries','Reported countries'],['launched','Reported launch time'],['deployed','Reported deployment time'],['decayed','Reported decay time'],['updated','Source review time'],['website','Mission website'],['citation','Original citation'],['reception_status','Source reception classification']])}${provenance(r)}</article>`).join('');
 const transmitterCards=confirmed.map(r=>`<article class="enrichment-source"><h4>${esc(r.description??r.uuid)}</h4><dl><dt>Downlink range</dt><dd>${esc(frequency(r.downlink_low,r.downlink_high))}</dd><dt>Uplink range</dt><dd>${esc(frequency(r.uplink_low,r.uplink_high))}</dd></dl>${fields(r,[['uuid','Transmitter ID'],['sat_id','SatNOGS satellite ID'],['mode','Downlink mode'],['uplink_mode','Uplink mode'],['baud','Baud rate'],['type','Transmitter type'],['service','Radio service'],['status','Source-listed transmitter status'],['unconfirmed','Source marks unconfirmed'],['invert','Inverted'],['updated','Source review time'],['iaru_coordination','IARU coordination status'],['iaru_coordination_url','IARU reference'],['citation','Original citation']])}${provenance(r)}</article>`).join('');
 return `<details class="inspector-disclosure" id="satnogs-details"><summary>SatNOGS · satellite & radio details <span>${satellites.length+confirmed.length}</span></summary>${credit(data.attribution)}${data.notices.map(n=>`<p class="hint">${esc(n)}</p>`).join('')}${data.truncated?'<p class="source-conflict">Response limited to 1,000 source records; the download has the same limit.</p>':''}${!satellites.length&&!confirmed.length?'<p class="hint">No matching satellite or transmitter metadata is retained for this NORAD ID.</p>':''}${satelliteCards}${transmitterCards}${conflicts.length?`<details><summary>Conflicting transmitter associations · ${conflicts.length}</summary>${conflicts.map(r=>`<article class="enrichment-source"><h4>${esc(r.description??r.uuid)}</h4><p class="source-conflict">${esc(r.association)}</p>${provenance(r)}</article>`).join('')}</details>`:''}<a href="/api/objects/${data.norad_id}/satnogs?download=1" download>Download SatNOGS JSON with attribution</a></details>`;
}
