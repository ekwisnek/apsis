import {orbitalMetric} from './history';
import type {SSAInputs,SSAEvidence,SSAResult,SSARow,SSATable,LifecycleReport} from './ssa-types';
const day=(t:number)=>new Date(t).toISOString().slice(0,10);
const columns=(items:[string,string][])=>items.map(([key,label])=>({key,label}));
const identityKey=(r:LifecycleReport)=>r.association==='matched'&&r.target_id?`catalog:${r.target_id}`:r.association==='unmatched'&&r.norad_id?`source:${r.norad_id}:${r.designator}`:'';
function disagreements(reports:LifecycleReport[]){
 const groups=new Map<string,Map<string,Set<string>>>();
 for(const r of reports){const key=identityKey(r);if(key&&r.date_day){const sources=groups.get(key)??new Map<string,Set<string>>(),days=sources.get(r.source)??new Set<string>();days.add(r.date_day);sources.set(r.source,days);groups.set(key,sources)}}
 const result=new Set<string>();for(const [key,sources] of groups){const lists=[...sources.values()];for(let a=0;a<lists.length;a++)for(let b=a+1;b<lists.length;b++)if(![...lists[a]].some(day=>lists[b].has(day)))result.add(key)}return result;
}
export function lifecycleAnalysis(i:SSAInputs,e:SSAEvidence):SSAResult{
 const evidence=e.imports.filter(s=>s.kind==='lifecycle').flatMap(s=>s.data as LifecycleReport[]);
 const reports=evidence.filter(r=>r.source_kind!=='space-track-tip'),conflicts=disagreements(reports),records=new Map(e.records.map(r=>[r.id,r])),search=(i.lifecycle_search??'').trim().toLowerCase(),view=i.lifecycle_view??'all',asof=day(i.start),maxAge=i.lifecycle_max_age_hours??72;
 const matches=(name:string,id:number|null)=>!search||`${name} ${id??''}`.toLowerCase().includes(search);
 const selected=reports.filter(r=>(!r.central_body||['Earth','EA'].includes(r.central_body))&&matches(r.name,r.norad_id)&&(!r.date_day||(!i.from||r.date_day>=i.from)&&(!i.to||r.date_day<=i.to)));
 const dated:SSARow[]=[],uncertain:SSARow[]=[],needsReview:SSARow[]=[],pastReports=new Set<number>();
 for(const r of selected){
  const linked=r.association==='matched'&&r.target_id!==null&&records.has(r.target_id),row:SSARow={object:r.name||r.record_key,norad:r.norad_id,event:r.event,date:r.date_text||'Not supplied',date_day:r.date_day||'Uncertain / undated',source:r.source,association:r.association==='matched'?'Identity matched':r.association==='unmatched'?'Source-only identifier':r.association==='rejected'?'Identity rejected':'Identity needs review',reason:r.reason,center:r.central_body||'Unknown',date_disagreement:conflicts.has(identityKey(r))?'Reported days disagree':'No established day disagreement',observed_at:r.observed_at,sha256:r.sha256};
  if(linked)row.action_norad=r.target_id;
  if(r.association==='matched'&&r.target_id!==null&&r.date_day&&r.date_day<=asof&&(!r.date_time||Date.parse(r.date_time)<=i.start)&&['Earth','EA'].includes(r.central_body))pastReports.add(r.target_id);
  if(r.association==='review'||r.association==='rejected'){needsReview.push(row);continue}
  if(!r.date_day)uncertain.push(row);else dated.push(row);
 }
 // Suppression uses all captured reports, not just the search/date-filtered list.
 // A historical date filter must not turn a reported terminal object into a current watch.
 for(const r of reports)if(r.association==='matched'&&r.target_id!==null&&r.date_day&&r.date_day<=asof&&(!r.date_time||Date.parse(r.date_time)<=i.start)&&['Earth','EA'].includes(r.central_body))pastReports.add(r.target_id);
 const watch:SSARow[]=[],stale:SSARow[]=[];let invalid=0,future=0,suppressed=0;
 for(const r of e.records){if(!matches(r.omm.OBJECT_NAME,r.id))continue;const perigee=orbitalMetric(r,'perigee'),age=(i.start-Date.parse(r.epoch))/3600000;if(!Number.isFinite(perigee)||perigee<=0||!Number.isFinite(age)){invalid++;continue}if(perigee>i.altitude_km)continue;if(age<0){future++;continue}if(pastReports.has(r.id)){suppressed++;continue}
 const row:SSARow={object:r.omm.OBJECT_NAME,norad:r.id,perigee_km:perigee,epoch:r.epoch,element_age_hours:age,context:age>maxAge?'Stale retained elements':reports.some(report=>report.association==='matched'&&report.target_id===r.id&&!report.date_day)?'Low mean perigee; uncertain terminal report needs review':'Low mean perigee; not a reentry prediction',action_norad:r.id};(age>maxAge?stale:watch).push(row);
 }
 dated.sort((a,b)=>String(b.date_day).localeCompare(String(a.date_day))||String(a.source).localeCompare(String(b.source))||String(a.object).localeCompare(String(b.object)));watch.sort((a,b)=>Number(a.perigee_km)-Number(b.perigee_km)||Number(a.norad)-Number(b.norad));stale.sort((a,b)=>Number(a.perigee_km)-Number(b.perigee_km)||Number(a.norad)-Number(b.norad));
 const reportColumns=columns([['object','Object'],['norad','Reported NORAD'],['event','Source-reported event'],['date','Reported date · UTC'],['source','Source'],['association','Identity association'],['date_disagreement','Day comparison'],['center','Central body']]),watchColumns=columns([['object','Object'],['norad','NORAD'],['perigee_km','Mean perigee · km'],['epoch','Element epoch'],['element_age_hours','Element age · h'],['context','Context']]);
 let rows:SSARow[]=dated,cols=reportColumns,title='Reported lifecycle events';
 if(view==='watch'){rows=watch;cols=watchColumns;title='Low-perigee watch'}else if(view==='uncertain'){rows=uncertain;title='Uncertain or undated reports — outside date filtering'}else if(view==='disagreements'){rows=dated.filter(r=>r.date_disagreement==='Reported days disagree');title='Source-reported day disagreements'}
 const tables:SSATable[]=[];
 const predictions=evidence.filter(r=>r.source_kind==='space-track-tip'&&matches(r.record_key,r.norad_id)&&(!i.from||r.date_day>=i.from)&&(!i.to||r.date_day<=i.to));
 if(view==='all'&&predictions.length)tables.push({
  title:'Space-Track reentry predictions',
  columns:columns([['norad','Reported NORAD'],['report','TIP report'],['estimate','Predicted reentry · UTC'],['issued','Report issued · UTC'],['window','Timing uncertainty · min'],['source','Source'],['sha256','Raw snapshot SHA-256']]),
  rows:predictions.slice(0,200).map(r=>({norad:r.norad_id,report:r.record_key,estimate:r.date_time??'',issued:r.prediction_issued_at??'',window:r.prediction_window_minutes??null,source:r.source,sha256:r.sha256}))
 });
 if(view==='all')tables.push({title:'Low-perigee watch',columns:watchColumns,rows:watch.slice(0,200)});
 tables.push({title:'Day comparison context — includes reports outside the date window',columns:reportColumns,rows:reports.filter(r=>conflicts.has(identityKey(r))).map(r=>({object:r.name,norad:r.norad_id,event:r.event,date:r.date_text,source:r.source,association:r.association,center:r.central_body||'Unknown',date_disagreement:'Reported days disagree'})).slice(0,200)},{title:'Stale low-perigee elements — historical context',columns:watchColumns,rows:stale.slice(0,200)},{title:'Identity associations requiring review — excluded from day comparison',columns:[...reportColumns,...columns([['reason','Association reason']])],rows:needsReview.slice(0,200)},{title:'Report provenance',columns:columns([['object','Object'],['source','Source'],['observed_at','Source snapshot'],['sha256','Raw snapshot SHA-256']]),rows:[...dated,...uncertain,...needsReview].slice(0,200)});
 return {title,columns:cols,rows:rows.slice(0,200),total:rows.length,failed:invalid,summary:{reported_rows:dated.length,uncertain_or_undated_rows:uncertain.length,identity_review_rows:needsReview.length,day_disagreement_groups:conflicts.size,watch_objects:watch.length,stale_low_perigee_objects:stale.length,source_reported_terminal_objects_excluded_from_watch:suppressed,future_epoch_low_perigee_objects_excluded:future,watch_threshold_km:i.altitude_km,maximum_watch_element_age_hours:maxAge,as_of_utc:new Date(i.start).toISOString()},notes:[
 'Source-reported decay, natural reentry, active deorbit and landing remain distinct. These are catalog reports, not independently verified events, forecasts or impact corridors.',
 'GCAT phase ends are interpreted with documented status codes. Known non-Earth centers are excluded; missing centers remain Unknown and do not suppress the watch list. Uncertain, scheduled and unsupported dates stay literal and are available in the uncertain/undated view without date placement.',
 'Day disagreement compares unqualified calendar days for compatible source-reported identifiers or matched catalog identities. Unknown dates and identity-review/rejected rows do not establish agreement or disagreement. Same-day timing differences are not assessed.',
 'The watch uses retained mean elements, positive perigee and a configurable element-age limit at the captured run UTC. Stale and future elements are not current watches. A matched Earth terminal report suppresses the watch when its dated event is no later than the run UTC.',
 'Date filters affect reported events, not the current orbital watch. Missing GP elements or disappearance from a feed never confirm reentry. Report-only objects remain visible without globe actions. Tables show at most 200 rows each; captured source evidence is capped at 10,000 reports and any truncation is disclosed.',
 ...(predictions.length?['Space-Track TIP predictions are time estimates. Timing uncertainty is supplied by Space-Track. Predictions are excluded from terminal event comparisons and low-perigee watch suppression.']:[])
 ],tables};
}

export function addDecaySourceContext(result:SSAResult,e:SSAEvidence){
 const reports=e.enrichment.filter(o=>(!o.fields.central_body||['Earth','EA'].includes(o.fields.central_body))&&(o.fields.lifecycle_event||o.fields.decay_date)).map(o=>({object:o.fields.name||o.record_key,source:o.source,event:o.fields.lifecycle_event||'Reported decay',date:o.fields.lifecycle_date||o.fields.decay_date||'Not supplied',date_day:o.fields.lifecycle_day||(/^\d{4}-\d\d-\d\d$/.test(o.fields.decay_date??'')?o.fields.decay_date:''),association:o.status,center:o.fields.central_body||'Unknown',observed_at:o.observed_at,sha256:o.sha256}));
 const days=new Set(reports.filter(r=>r.association==='matched'&&r.date_day&&['Earth','EA'].includes(r.center)).map(r=>r.date_day));
 result.summary.source_reported_event_rows=reports.length;result.summary.reported_day_disagreement=days.size>1;
 result.tables=[{title:'Source-reported lifecycle context',columns:columns([['source','Source'],['event','Reported event'],['date','Reported date · UTC'],['association','Identity association'],['center','Central body'],['observed_at','Snapshot'],['sha256','Raw snapshot SHA-256']]),rows:reports.slice(0,200)}];
 result.notes.push('Lifecycle reports preserve source uncertainty and identity associations. An identity match does not independently confirm an event. GCAT phase-end dates are not generic decay dates.');return result;
}
