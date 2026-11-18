import {ENGINES} from './investigation';
import type {AnalysisSnapshot,InvestigationRun} from './investigation';
import type {SSATable} from './ssa-types';
import {historyMetrics,orbitalMetric} from './history';
import {sha256} from './ssa-import';

export type Change='only-a'|'only-b'|'changed'|'same';
export interface Difference {key:string;label:string;status:Change;a:string;b:string}
export interface Section {label:string;counts:Record<Change,number>;rows:Difference[];same:Difference[]}
export interface ResultComparison extends Section {rowsA:number;rowsB:number;omittedA:number|null;omittedB:number|null}
export interface Comparison {reasons:string[];notes:string[];inputs:Section;evidence:Section[];metrics:{key:string;label:string;a:string;b:string;delta:number|null}[];results:ResultComparison[]}
export const PREVIEW_LIMIT=50;
const encoder=new TextEncoder();
function canonical(value:unknown,depth=0):string {
 if(depth>100)throw new Error('Evidence exceeds the supported nesting depth.');
 if(typeof value==='number'&&!Number.isFinite(value))throw new Error('Cannot compare non-finite captured values.');
 if(value===null)return 'null';if(value===undefined)return 'undefined';
 if(Array.isArray(value))return '['+value.map(v=>canonical(v,depth+1)).join(',')+']';
 if(typeof value==='object')return '{'+Object.keys(value).sort().map(k=>JSON.stringify(k)+':'+canonical((value as Record<string,unknown>)[k],depth+1)).join(',')+'}';
 return JSON.stringify(value);
}
const fingerprint=(value:unknown)=>sha256(encoder.encode(canonical(value)));
function display(value:unknown):string {if(value===undefined)return 'Not recorded';if(value===null)return 'Unavailable';if(typeof value==='string')return value;if(Array.isArray(value)){const preview=value.slice(0,8).map(v=>typeof v==='object'?canonical(v):String(v)).join(', ');return `${value.length} entries: ${preview}${value.length>8?' …':''}`}return typeof value==='object'?canonical(value):String(value)}
function limited(value:unknown){const text=display(value);return text.length>1200?text.slice(0,1200)+' … [preview shortened]':text}
interface Item {label:string;content:Set<string>;preview:Set<string>}
type Inventory=Map<string,Item>;
function add(items:Inventory,key:string,label:string,value:unknown,preview=limited(value)){let item=items.get(key);if(!item){item={label,content:new Set(),preview:new Set()};items.set(key,item)}item.content.add(fingerprint(value));if(item.preview.size<3)item.preview.add(preview)}
function section(label:string,a:Inventory,b:Inventory):Section {
 const counts:Section['counts']={'only-a':0,'only-b':0,changed:0,same:0},rows:Difference[]=[],same:Difference[]=[];
 for(const key of [...new Set([...a.keys(),...b.keys()])].sort()){
  const left=a.get(key),right=b.get(key),status:Change=!left?'only-b':!right?'only-a':canonical([...left.content].sort())===canonical([...right.content].sort())?'same':'changed';counts[status]++;
  const target=status==='same'?same:rows;if(target.length<PREVIEW_LIMIT)target.push({key,label:left?.label??right!.label,status,a:left?[...left.preview].join('\n'):'Not recorded',b:right?[...right.preview].join('\n'):'Not recorded'});
 }return {label,counts,rows,same};
}
function fields(input:unknown):Inventory {
 const result:Inventory=new Map();let count=0;
 function visit(value:unknown,path:string,depth:number){if(depth>40||++count>2000)throw new Error('Inputs exceed the supported comparison limits.');if(value!==null&&typeof value==='object'&&!Array.isArray(value)){const keys=Object.keys(value).sort();if(keys.length){for(const k of keys)visit((value as Record<string,unknown>)[k],path?path+'.'+k:k,depth+1);return}}add(result,path,path.replaceAll('_',' '),value,path==='start'&&typeof value==='number'?new Date(value).toISOString():limited(value))}
 visit(input,'',0);return result;
}
function records(s:AnalysisSnapshot){return s.tool==='changes'?[]:s.tool==='history'?[s.evidence.object]:s.evidence.records}
function ids(s:AnalysisSnapshot){return records(s).map(r=>r.id).sort((a,b)=>a-b)}
function target(s:AnalysisSnapshot){return s.tool==='history'?s.inputs.object_id:s.tool==='passes'||s.tool==='changes'?0:['supgp','conjunctions','decay','anomalies','weather','related','sources'].includes(s.tool)?s.inputs.primary_id:0}
function timeWindow(s:AnalysisSnapshot){return s.tool==='history'?[s.inputs.from,s.inputs.to]:s.tool==='changes'?[Date.parse(s.inputs.since),Date.parse(s.inputs.until)]:s.tool==='passes'?[s.inputs.start,s.inputs.hours]:['decay','anomalies','weather'].includes(s.tool)?[s.inputs.from,s.inputs.to]:s.tool==='lifecycle'?[s.inputs.from,s.inputs.to,s.inputs.start]:s.tool==='launch-events'?[s.inputs.from,s.inputs.to]:['conjunctions','observation','revisit','supgp'].includes(s.tool)?[s.inputs.start,s.inputs.hours]:null}
function observer(s:AnalysisSnapshot){return s.tool==='passes'?s.inputs.place:s.tool==='observation'?{latitude:s.inputs.latitude,longitude:s.inputs.longitude,elevation:s.inputs.elevation}:s.tool==='revisit'?{polygon:s.inputs.polygon,elevation:s.inputs.elevation,grid_degrees:s.inputs.grid_degrees}:null}
function compatibility(a:AnalysisSnapshot,b:AnalysisSnapshot){const reasons:string[]=[];
 if(a.tool!==b.tool)reasons.push('Different analysis tools.');if(a.engine!==b.engine)reasons.push('Different calculation engines.');if(a.engine!==ENGINES[a.tool]||b.engine!==ENGINES[b.tool])reasons.push('An archived engine is unsupported for numeric deltas.');if(target(a)!==target(b))reasons.push('Different primary objects.');
 if(a.tool==='weather'&&b.tool==='weather'&&a.inputs.weather_context_version!==b.inputs.weather_context_version)reasons.push('Different weather context methods.');
 if(a.tool==='history'&&b.tool==='history'&&a.inputs.metric!==b.inputs.metric)reasons.push('Different history metrics or units.');
 if(canonical(ids(a))!==canonical(ids(b)))reasons.push('Different captured object scopes.');
 if(canonical(timeWindow(a))!==canonical(timeWindow(b)))reasons.push('Different absolute time windows.');
 if(canonical(observer(a))!==canonical(observer(b)))reasons.push('Different observing places or regional sampling geometry.');
 if(a.tool==='fleets'&&b.tool==='fleets'&&a.inputs.group_by!==b.inputs.group_by)reasons.push('Different grouping methods.');
 if(a.tool==='supgp'&&b.tool==='supgp'){
  const source=(s:typeof a)=>s.evidence.imports.filter(i=>i.kind==='supgp').flatMap(i=>i.data as import('./ssa-types').SupGPSolution[]).filter(v=>v.solution_id===s.inputs.supgp_solution_id).map(v=>({source:v.source,norad:v.norad_id,variant:v.omm.MANEUVER_TIME??null,post_maneuver:/\[PM\]/i.test(v.omm.OBJECT_NAME)}));
  if(canonical(source(a))!==canonical(source(b)))reasons.push('Different supplemental sources or maneuver variants.');
 }
 if(a.tool===b.tool&&!['history','passes','changes'].includes(a.tool)){const schema=(s:AnalysisSnapshot)=>s.tool==='history'||s.tool==='passes'||s.tool==='changes'?null:[s.output,...s.output.tables??[]].map(t=>({title:t.title,columns:t.columns}));if(canonical(schema(a))!==canonical(schema(b)))reasons.push('Different captured result schemas.')}
 return reasons;
}
function inventories(s:AnalysisSnapshot):Inventory[]{
 const elements:Inventory=new Map(),sources:Inventory=new Map(),context:Inventory=new Map(),facts:Inventory=new Map(),feeds:Inventory=new Map();
 const element=(id:number,epoch:string,omm:unknown,hash?:string)=>add(elements,`${id}:${hash??fingerprint(omm)}`,`NORAD ${id} · ${epoch}`,{epoch,omm},`${epoch}\nElement SHA-256: ${hash??'Not recorded'}\nContent SHA-256: ${fingerprint({epoch,omm})}`);
 const source=(kind:string,ref:{source:string;sha256:string;[key:string]:unknown})=>add(sources,canonical([kind,ref.source,ref.sha256]),`${kind} · ${ref.source}`,ref,`${ref.source}\nSHA-256: ${ref.sha256}\n${ref.observed_at??ref.imported_at??'Time not recorded'}\n${ref.filename??''}`);
 for(const r of records(s)){element(r.id,r.epoch,r.omm,r.element_sha256);add(context,String(r.id),`NORAD ${r.id}`,{name:r.omm.OBJECT_NAME,designator:r.omm.OBJECT_ID,types:r.types,facets:r.facets});for(const ref of r.sources??[])source('OMM',{...ref})}
 if(s.tool==='history')for(const h of s.evidence.history){element(s.inputs.object_id,h.epoch,h.omm,h.element_sha256);source('OMM',{source:h.source,sha256:h.sha256,filename:h.filename,imported_at:h.imported_at})}
 else if(s.tool==='changes')for(const ref of s.output.snapshots)source(ref.kind,{...ref});
 else if(s.tool!=='passes'){
  for(const h of s.evidence.history){element(s.inputs.primary_id,h.epoch,h.omm,h.element_sha256);source('OMM',{source:h.source,sha256:h.sha256,filename:h.filename,imported_at:h.imported_at})}
  for(const f of s.evidence.enrichment){source(f.kind,{source:f.source,sha256:f.sha256,filename:f.filename,observed_at:f.observed_at,source_url:f.source_url});const {id,row_number,decision,...content}=f;const reviewed=decision?{action:decision.action,reviewer:decision.reviewer,reason:decision.reason,decided_at:decision.decided_at}:undefined;add(facts,canonical([f.kind,f.source,f.record_key,f.observed_at,f.sha256]),`${f.kind} · ${f.source} · ${f.record_key}`,{...content,decision:reviewed})}
  for(const f of s.evidence.imports){const {data,...ref}=f;source(f.feed_kind??f.kind,{...ref,source:f.source??f.filename});const content=data.map(row=>{if(f.kind==='supgp'){const {solution_id,...portable}=row as import('./ssa-types').SupGPSolution;return fingerprint(portable)}return fingerprint(row)});add(feeds,canonical([f.feed_kind??f.kind,f.source??f.filename,f.sha256]),`${f.feed_kind??f.kind} · ${f.source??f.filename}`,content,`${data.length} captured rows\nComparison fingerprint: ${fingerprint(content)}`)}
 }
 return [elements,sources,context,facts,feeds];
}
interface Metric {label:string;value:unknown}
function metrics(s:AnalysisSnapshot):Map<string,Metric>{const m=new Map<string,Metric>(),put=(key:string,label:string,value:unknown)=>m.set(key,{label,value});
 if(s.tool==='history'){const selected=s.evidence.history.find(h=>h.element_sha256===s.inputs.selected_element_sha256);put('observations','Captured history observations',s.evidence.history.length);put('selected-metric',historyMetrics[s.inputs.metric],selected&&s.engine===ENGINES.history?orbitalMetric(selected,s.inputs.metric):null);put('selected-epoch','Selected element epoch',selected?.epoch??null)}
 else if(s.tool==='passes'){put('total','Total passes',s.output.total);put('failed','Unavailable objects',s.output.failed);put('count','Objects searched',s.output.count);put('returned','Captured pass rows',s.output.passes.length)}
 else if(s.tool==='changes'){put('total','Source-change events',s.output.total);put('baselines','Source baselines',s.output.baselines);put('returned','Captured change rows',s.output.changes.length)}
 else{put('total','Total results',s.output.total);put('failed','Unavailable / failed (tool-specific)',s.output.failed);for(const [key,value] of Object.entries(s.output.summary))put('summary.'+key,key.replaceAll('_',' '),value)}
 return m;
}
interface Table {key:string;title:string;columns:{key:string;label:string}[];rows:unknown[];total:number|null;preview:(row:any)=>string}
function tables(s:AnalysisSnapshot):Table[]{
 if(s.tool==='history'){const rows=s.evidence.history.filter(h=>(!s.inputs.from||Date.parse(h.epoch)>=Date.parse(s.inputs.from+'T00:00:00Z'))&&(!s.inputs.to||Date.parse(h.epoch)<Date.parse(s.inputs.to+'T00:00:00Z')+86400000)).map(h=>({epoch:h.epoch,element_sha256:h.element_sha256,source:h.source,source_sha256:h.sha256,value:orbitalMetric(h,s.inputs.metric)}));return [{key:'history',title:'Captured history observations',columns:[{key:'value',label:historyMetrics[s.inputs.metric]}],rows,total:rows.length,preview:r=>`${r.epoch} · ${r.source}\n${historyMetrics[s.inputs.metric]}: ${r.value}\nElement: ${r.element_sha256}`} ]}
 if(s.tool==='passes')return [{key:'passes',title:'Captured passes (including ground tracks)',columns:[],rows:s.output.passes,total:s.output.total,preview:r=>`NORAD ${r.id} · ${r.name}\n${new Date(r.start).toISOString()} → ${new Date(r.end).toISOString()}\nPeak elevation: ${r.maxElevation}° · ${r.track.length} track points`}];
 if(s.tool==='changes')return [{key:'changes',title:'Captured source changes',columns:[],rows:s.output.changes,total:s.output.total+s.output.baselines,preview:r=>`${r.kind} · NORAD ${r.object_id??'not recorded'} · ${r.source}\n${r.imported_at}\n${limited({before:r.before,after:r.after})}`}];
 return [s.output,...s.output.tables??[]].map((t:SSATable,index)=>({key:`ssa:${index}:${t.title}`,title:t.title,columns:t.columns,rows:t.rows,total:index===0?s.output.total:null,preview:r=>t.columns.map(c=>`${c.label}: ${limited(r[c.key])}`).join(' · ')}));
}
function compareTables(a:AnalysisSnapshot,b:AnalysisSnapshot):ResultComparison[]{const left=tables(a),right=tables(b);return [...new Set([...left.map(t=>t.key),...right.map(t=>t.key)])].map(key=>{const x=left.find(t=>t.key===key),y=right.find(t=>t.key===key),one:Inventory=new Map(),two:Inventory=new Map();
 // Include multiplicity, schema and complete captured row content, including tracks.
 for(const [table,target] of [[x,one],[y,two]] as const)if(table){const counts=new Map<string,number>();for(const row of table.rows){const digest=fingerprint({columns:table.columns,row}),n=counts.get(digest)??0;counts.set(digest,n+1);add(target,`${digest}:${n}`,'Captured result row',row,limited(table.preview(row)))}}
 return {...section(x?.title??y!.title,one,two),rowsA:x?.rows.length??0,rowsB:y?.rows.length??0,omittedA:x?.total===null||!x?null:Math.max(0,x.total-x.rows.length),omittedB:y?.total===null||!y?null:Math.max(0,y.total-y.rows.length)};});}
export function compareRuns(a:InvestigationRun,b:InvestigationRun):Comparison {
 const x=a.snapshot,y=b.snapshot,reasons=compatibility(x,y),input=section('Captured inputs',fields(x.inputs),fields(y.inputs)),left=inventories(x),right=inventories(y),evidence=['Element sets','Source snapshots & provenance','Catalog context','Enrichment facts & associations','Provider-file contents'].map((label,i)=>section(label,left[i],right[i]));
 const am=metrics(x),bm=metrics(y),matched=x.tool===y.tool;
 const outputMetrics=[...new Set([...am.keys(),...bm.keys()])].map(key=>{const l=am.get(key),r=bm.get(key),numeric=matched&&!reasons.length&&l&&r&&l.label===r.label&&!/(^|_)(id|ids|norad)($|_)/i.test(key.split('.').at(-1)!)&&typeof l.value==='number'&&typeof r.value==='number';return {key,label:l?.label===r?.label?l!.label:`${l?.label??'Not recorded in A'} / ${r?.label??'Not recorded in B'}`,a:limited(l?.value),b:limited(r?.value),delta:numeric&&Number.isFinite((r!.value as number)-(l!.value as number))?(r!.value as number)-(l!.value as number):null}});
 const notes=['B − A is descriptive; it does not establish improved accuracy or the cause of a change.','Evidence identifiers are supplied provenance references, not source authentication. Stored content is also compared; instance-local database IDs are excluded from evidence identity.','Result rows match by exact recorded content and multiplicity. No pass/encounter association or floating-point tolerance is inferred. Only captured subsets can be compared.'];
 if(input.counts.changed+input.counts['only-a']+input.counts['only-b'])notes.push('Inputs differ. Inspect thresholds and settings before interpreting result changes.');
 return {reasons,notes,inputs:input,evidence,metrics:outputMetrics,results:matched?compareTables(x,y):[]};
}
