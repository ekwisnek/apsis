import {setupISSOEM} from './iss-oem';
import {renderDISCOS} from './discos';
import type {DISCOSSummary} from './discos';
import './satnogs.css';
import {setupMonitoring} from './monitoring';
import {setupSavedLocations} from './saved-locations';
import {CesiumWidget,SkyAtmosphere,Color,Cartesian3,PointPrimitiveCollection,ScreenSpaceEventHandler,ScreenSpaceEventType,EllipsoidTerrainProvider,JulianDate} from '@cesium/engine';
import type {PointPrimitive,Cartesian2} from '@cesium/engine';
import 'cesium/Build/Cesium/Widgets/widgets.css';
import './style.css';
import './workbench.css';
import {accountRequest} from './accounts';
import {orbitClass,orbitClasses,orbitKeys} from './orbits';
import type {OrbitClass} from './orbits';
import {setupSSA} from './ssa-workspace';
import {ANALYSIS_GROUPS,SSA_TOOLS} from './analysis-tools';
import {setupInvestigations} from './investigation-ui';
import type {ObjectScope} from './investigation';
import {setupWorkspace} from './workspace';
import {setupHistoryWorkspace} from './history-workspace';
import {setupAnalysis} from './analysis';
import {renderTimeline,uniqueHistory,orbitalMetric} from './history';
import type {Metric} from './history';
import {renderEnrichment} from './enrichment';
import {renderSatNOGS} from './satnogs';
import type {SatNOGSDetails} from './satnogs';
import {configureOrbitalGlobe,addLocalEarthTexture,resetOrbitalView,MIN_ORBITAL_ALTITUDE,MAX_ORBITAL_ALTITUDE} from './earth';
import {ageText,freshness,matches,propagationMessage} from './freshness';
import type {CatalogRecord,History,Positions,EnrichmentObservation,Settings,Decision} from './types';

const el=<T extends HTMLElement=HTMLElement>(id:string)=>document.getElementById(id) as T;
const escape=(value:unknown)=>String(value??'—').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]!));
const dateText=(value:string|number)=>new Date(value).toISOString().replace('T',' ').replace(/\.\d+Z$/,' UTC');
let catalog:CatalogRecord[]=[],selected:number|null=null,paused=false,simulationTime=Date.now(),busy=false,version=0,selectionToken=0;
let settings:Settings={fresh_hours:72,stale_hours:336};
let analysis:ReturnType<typeof setupAnalysis>|undefined;
let ssa:ReturnType<typeof setupSSA>|undefined;
let historyMetric:Metric='perigee';
let imageryWarning='';
let viewer:CesiumWidget,positions:Float64Array|undefined,errors:Uint8Array|undefined;
let shown:boolean[]=[],histories:History[]=[],observations:EnrichmentObservation[]=[];
let historical:{element:History;previousTime:number;previousPaused:boolean;captured?:boolean}|null=null;
const worker=new Worker(new URL('./propagation.worker.ts',import.meta.url),{type:'module'});
const points:(PointPrimitive|undefined)[]=[];
const pointCollections:PointPrimitiveCollection[]=[];
const firstBatchSize=256, laterBatchSize=1024, pointsPerCollection=2048, initialFrameBudgetMs=6;
let initialRender:{time:number;version:number;next:number;processed:Uint8Array;count:number;failed:number}|undefined;
let visiblePoints=0, markedFirstPoints=false;
let focusRequested:number|null=null,globeRequest=0;
document.querySelector('.analysis-navigation')!.innerHTML=`<label class="analysis-tool-mobile" for="analysis-tool-picker">Analysis tool<select id="analysis-tool-picker">${ANALYSIS_GROUPS.map(g=>`<optgroup label="${g.label}">${g.tools.map(([id,label])=>`<option value="${id}">${label}</option>`).join('')}</optgroup>`).join('')}</select></label>${ANALYSIS_GROUPS.map(g=>`<section class="analysis-category"><h3>${g.label}</h3>${g.tools.map(([id,label,description])=>`<button type="button" data-tool="${id}">${label}<small>${description}</small></button>`).join('')}</section>`).join('')}`;
for(const tool of SSA_TOOLS){const section=document.createElement('section');section.id=`workspace-${tool}`;section.hidden=true;section.innerHTML='<p class="hint">Loading analysis tools…</p>';el('ssa-tools').append(section)}
const workspace=setupWorkspace(view=>{if(!viewer)return;viewer.useDefaultRenderLoop=view==='explore';if(view==='explore')requestAnimationFrame(()=>viewer.resize())});
const selectedRecord=()=>selected===null?null:catalog[selected];
const historyWorkspace=setupHistoryWorkspace(()=>catalog,selectedRecord,(id,element,captured)=>showOnGlobe(id,undefined,element,captured));
const investigations=setupInvestigations(()=>workspace.tool,tool=>workspace.navigate('analysis',tool),()=>workspace.navigate('investigations'));
investigations.register('history',historyWorkspace.adapter);
document.addEventListener('apsis:view',event=>{const {view,tool}=(event as CustomEvent).detail;if(view==='analysis'&&tool==='history')historyWorkspace.ensureSelection()});
function filteredCatalog(){const query=el<HTMLInputElement>('search').value.toLowerCase().trim();return catalog.filter((r,i)=>shown[i]&&(!query||r.omm.OBJECT_NAME.toLowerCase().includes(query)||String(r.id).includes(query)))}
const facetFields=['ownership','owner','operational_status','launch_year'] as const;
let filterLabels:Record<string,Record<string,string>>={};
let ageHelpPinned=false;
function setAgeHelp(open:boolean){const tooltip=document.getElementById('age-tooltip'),button=document.getElementById('age-info');if(tooltip)tooltip.hidden=!open;if(button)button.setAttribute('aria-expanded',String(open))}
function populateFacetFilters(){
 for(const field of facetFields){
  const select=el<HTMLSelectElement>(`${field}-filter`),previous=select.value,all=select.options[0].text;
  const values=new Set(catalog.flatMap(r=>r.facets?.[field]||[]));
  const label=(value:string)=>{const name=filterLabels[field]?.[value];return name&&name!==value?`${name} (${value})`:value};
  const sorted=Array.from(values).sort((a,b)=>field==='launch_year'?Number(b)-Number(a):label(a).localeCompare(label(b)));
  select.replaceChildren(new Option(all,''),...sorted.map(value=>new Option(label(value),value)));
  if(catalog.some(r=>!r.facets?.[field]?.length))select.add(new Option('Unknown / not enriched','__unknown__'));
  if(previous&&!Array.from(select.options).some(o=>o.value===previous))select.add(new Option(previous==='__unknown__'?'Unknown / not enriched':label(previous),previous));
  select.value=previous;
 }
}
const orbitColors=Object.fromEntries(orbitKeys.map(key=>[key,Color.fromCssColorString(orbitClasses[key].color)])) as Record<OrbitClass,Color>;
const enabledOrbits=new Set<OrbitClass>(orbitKeys);
function exploreScope():ObjectScope{return {mode:'query',query:{search:el<HTMLInputElement>('search').value,type:el<HTMLSelectElement>('type-filter').value,age:el<HTMLSelectElement>('freshness-filter').value,facets:Object.fromEntries(facetFields.map(field=>[field,el<HTMLSelectElement>(`${field}-filter`).value])),orbits:Array.from(enabledOrbits),settings:structuredClone(settings)}}}
let catalogOrbits:OrbitClass[]=[];
function orbitAt(index:number){return selected===index&&historical?orbitClass(historical.element.omm):catalogOrbits[index]}
function renderOrbitControls(){
 el('orbit-options').innerHTML=orbitKeys.map(key=>`<label class="orbit-option"><input type="checkbox" value="${key}" ${enabledOrbits.has(key)?'checked':''}><i class="orbit-swatch" style="background:${orbitClasses[key].color}"></i><span>${key}<small>${orbitClasses[key].label}</small></span><span class="orbit-total" data-orbit-count="${key}">0</span></label>`).join('');
 el('orbit-legend').innerHTML=orbitKeys.map(key=>`<span title="${orbitClasses[key].label}"><i class="orbit-swatch" style="background:${orbitClasses[key].color}"></i>${key}</span>`).join('');
}
renderOrbitControls();
function activeRecord():CatalogRecord|null {
 if(selected===null)return null;const current=catalog[selected];
 return historical?{...current,epoch:historical.element.epoch,omm:historical.element.omm}:current;
}
function setTime(time:number){simulationTime=time;version++;tick()}
function globeTime(){return initialRender?.version===version?initialRender.time:simulationTime}
function updateAge(){
 const r=activeRecord();if(!r)return;
 el('age').textContent=ageText(r.epoch,globeTime());
 const state=freshness(r.epoch,Date.now(),settings);
 el('freshness').className=`freshness ${state}`;
 el('freshness').textContent=`${state==='future'?'Future epoch':state[0].toUpperCase()+state.slice(1)} at current UTC · ${ageText(r.epoch,Date.now())}`;
 el('propagation-status').textContent=errors&&selected!==null&&errors[selected]?`Position unavailable at simulation time. ${propagationMessage(errors[selected])} Element age may affect model validity.`:'';
}
function beginInitialRender(){
 initialRender={time:simulationTime,version,next:0,processed:new Uint8Array(catalog.length),count:0,failed:0};
 positions=new Float64Array(catalog.length*3).fill(NaN);
 errors=new Uint8Array(catalog.length);
 points.forEach(point=>{if(point)point.show=false});
 visiblePoints=0;
 viewer.clock.currentTime=JulianDate.fromDate(new Date(simulationTime));
 renderCount();
}
function tick(){
 const displayTime=globeTime();
 el('clock').textContent=dateText(displayTime);el('analysis-time').textContent=`Simulation: ${dateText(displayTime)} · ${paused?'Paused':'Running'}`;updateAge();
 if(busy||!catalog.length)return;
 if(!initialRender){
  busy=true;
  worker.postMessage({type:'tick',time:simulationTime,version});
  return;
 }
 if(initialRender.version!==version)beginInitialRender();
 const progress=initialRender;
 const priority=focusRequested??selected;
 const batchEnd=Math.min(progress.next+(progress.next===0?firstBatchSize:laterBatchSize),catalog.length);
 const prioritize=priority!==null&&!progress.processed[priority]&&priority>=batchEnd;
 const start=prioritize?priority:progress.next;
 const end=prioritize?start+1:batchEnd;
 if(!prioritize)progress.next=end;
 if(focusRequested!==null&&progress.processed[focusRequested])focusGlobe();
 busy=true;
 worker.postMessage({type:'tick',time:progress.time,version,range:{start,end}});
}
function renderCount(){
 let failed=initialRender?.failed??0;
 if(!initialRender&&errors)for(const error of errors)if(error)failed++;
 const processed=initialRender?.count??errors?.length??0;
 const progress=initialRender?` · Loading globe (${processed.toLocaleString()} of ${catalog.length.toLocaleString()})`:'';
 el('render-count').textContent=`${(processed-failed).toLocaleString()} propagated · ${visiblePoints.toLocaleString()} shown${failed?` · ${failed.toLocaleString()} unavailable`:''}${progress}`;
}
function stylePoint(index:number){
 const point=points[index];
 if(!point)return;
 point.color=orbitColors[orbitAt(index)];
 point.pixelSize=index===selected?9:3;
 point.outlineWidth=index===selected?2:0;
}
const pointPosition=new Cartesian3();
function positionPoint(index:number){
 let point=points[index];
 const valid=positions&&Number.isFinite(positions[index*3]);
 if(valid&&positions){
  const offset=index*3;
  Cartesian3.fromElements(positions[offset],positions[offset+1],positions[offset+2],pointPosition);
  if(point)point.position=pointPosition;
  else{
   const group=Math.floor(index/pointsPerCollection);
   const collection=pointCollections[group]??=viewer.scene.primitives.add(new PointPrimitiveCollection());
   point=points[index]=collection.add({id:index,position:pointPosition,outlineColor:Color.WHITE,show:false});
   stylePoint(index);
  }
 }
 if(point&&initialRender){
  const visible=!!valid&&shown[index];
  visiblePoints+=Number(visible)-Number(point.show);
  point.show=visible;
 }
}
function focusGlobe(){
 if(focusRequested===null)return;
 const index=focusRequested;
 focusRequested=null;
 const point=points[index];
 if(!point||!positions||!Number.isFinite(positions[index*3]))return;
 const p=viewer.scene.ellipsoid.cartesianToCartographic(point.position);
 viewer.camera.flyTo({destination:Cartesian3.fromRadians(p.longitude,p.latitude,Math.max(MIN_ORBITAL_ALTITUDE,Math.min(MAX_ORBITAL_ALTITUDE,p.height+23_000_000))),orientation:{heading:0,pitch:-Math.PI/2,roll:0},duration:1});
}
function nextGlobeFrame(callback:()=>void){
 if(document.hidden)setTimeout(callback,0);
 else requestAnimationFrame(callback);
}
function receivePositions(data:Positions){
 if(data.version!==version){busy=false;tick();return}
 if(initialRender&&positions&&errors){
  applyInitialBatch(data,0);
  return;
 }
 busy=false;
 positions=data.positions;errors=data.errors;
 viewer.clock.currentTime=JulianDate.fromDate(new Date(data.time));
 for(let index=0;index<catalog.length;index++)positionPoint(index);
 updateVisibility();updateAge();focusGlobe();
}
function applyInitialBatch(data:Positions,offset:number){
 if(data.version!==version){busy=false;tick();return}
 const progress=initialRender!, batchPositions=positions!, batchErrors=errors!;
 const deadline=performance.now()+initialFrameBudgetMs;
 while(offset<data.errors.length){
  const index=data.start+offset, xyz=offset*3;
  batchPositions[index*3]=data.positions[xyz];
  batchPositions[index*3+1]=data.positions[xyz+1];
  batchPositions[index*3+2]=data.positions[xyz+2];
  batchErrors[index]=data.errors[offset];
  if(!progress.processed[index]){
   progress.processed[index]=1;
   progress.count++;
   if(data.errors[offset])progress.failed++;
  }
  positionPoint(index);
  offset++;
  if(offset%16===0&&performance.now()>=deadline)break;
 }
 if(!markedFirstPoints&&visiblePoints){
  markedFirstPoints=true;
  performance.mark('apsis:globe-first-points');
 }
 if(focusRequested!==null&&progress.processed[focusRequested])focusGlobe();
 if(progress.count===catalog.length){
  initialRender=undefined;
  performance.mark('apsis:globe-ready');
 }
 renderCount();
 updateAge();
 el('notice').textContent=imageryWarning;
 if(offset<data.errors.length&&initialRender){
  nextGlobeFrame(()=>applyInitialBatch(data,offset));
 }else{
  busy=false;
  if(initialRender)tick();
 }
}
function updateVisibility(){
 const type=el<HTMLSelectElement>('type-filter').value,age=el<HTMLSelectElement>('freshness-filter').value;
 const facets=Object.fromEntries(facetFields.map(field=>[field,el<HTMLSelectElement>(`${field}-filter`).value]));
 const counts=Object.fromEntries(orbitKeys.map(key=>[key,0])) as Record<OrbitClass,number>;
 shown=catalog.map((r,i)=>{const key=orbitAt(i);counts[key]++;return enabledOrbits.has(key)&&matches(r,type,age,Date.now(),settings,facets)});
 for(const key of orbitKeys)el('orbit-options').querySelector<HTMLElement>(`[data-orbit-count="${key}"]`)!.textContent=counts[key].toLocaleString();
 el('orbit-selection').textContent=enabledOrbits.size===orbitKeys.length?'All selected':enabledOrbits.size?`${enabledOrbits.size} selected`:'None selected';
 visiblePoints=0;
 points.forEach((point,index)=>{
  if(!point)return;
  point.show=shown[index]&&!!positions&&Number.isFinite(positions[index*3]);
  if(point.show)visiblePoints++;
 });
 renderCount();
 el('filter-chips').innerHTML=['type','freshness',...facetFields].flatMap(field=>{const select=el<HTMLSelectElement>(`${field}-filter`);if(!select.value)return [];const text=select.selectedOptions[0]?.text||select.value;return [`<button data-clear="${field}" title="Remove ${escape(text)} filter" aria-label="Remove ${escape(text)} filter">${escape(text)} ×</button>`]}).join('');
}
function list(){
 const query=el<HTMLInputElement>('search').value.toLowerCase().trim();
 const matches=catalog.map((r,i)=>({r,i})).filter(({r,i})=>shown[i]&&(!query||r.omm.OBJECT_NAME.toLowerCase().includes(query)||String(r.id).includes(query)));
 el('results').innerHTML=matches.slice(0,80).map(({r,i})=>`<button class="object ${selected===i?'active':''}" data-index="${i}" aria-pressed="${selected===i}"><span>${escape(r.omm.OBJECT_NAME)}</span><small>NORAD ${r.id} <b>${orbitAt(i)}</b></small></button>`).join('');
 el('result-count').textContent=matches.length>80?`Showing 80 of ${matches.length.toLocaleString()} matches`:`${matches.length.toLocaleString()} matches`;
 el('analysis-scope').textContent=`Explore scope: ${matches.length.toLocaleString()} matching ${matches.length===1?'object':'objects'}`;el('analysis-selection').textContent=selected===null?'No Explore object selected':`Explore selection: ${catalog[selected].omm.OBJECT_NAME} · NORAD ${catalog[selected].id}`;analysis?.refreshContext();
 if(selected!==null){const hidden=document.getElementById('selection-filtered');if(hidden)hidden.textContent=shown[selected]?'':'Selected object is hidden by the active filters.'}
}
function pause(value:boolean){paused=value;el('pause').textContent=paused?'Resume':'Pause';el('pause').setAttribute('aria-pressed',String(paused))}
function orbitalFields(){
 const r=activeRecord();if(!r)return;const o=r.omm;
 el('orbital-fields').innerHTML=`<dt>Epoch (UTC)</dt><dd>${escape(dateText(r.epoch))}</dd><dt>Inclination</dt><dd>${o.INCLINATION.toFixed(4)}°</dd><dt>Period</dt><dd>${(1440/o.MEAN_MOTION).toFixed(2)} min</dd><dt>Eccentricity</dt><dd>${o.ECCENTRICITY.toFixed(7)}</dd><dt>Mean motion</dt><dd>${o.MEAN_MOTION.toFixed(6)} rev/day</dd>`;
 el('history-mode').textContent=historical?`${historical.captured?'Captured':'Historical'} elements · selected object only. Enrichment remains current.`:'';
 const restore=document.getElementById('return-latest');if(restore)restore.hidden=!historical;
 updateAge();
}
function restoreHistory(redraw=true){
 if(!historical||selected===null)return;
 const previous=historical;historical=null;version++;
 worker.postMessage({type:'override',index:selected,record:null});simulationTime=previous.previousTime;pause(previous.previousPaused);stylePoint(selected);
 if(redraw){el('details').querySelector('h2')!.textContent=catalog[selected].omm.OBJECT_NAME;el('details').querySelector('.designation')!.textContent=catalog[selected].omm.OBJECT_ID??'—';orbitalFields();updateVisibility();list();tick();el('history-timeline').innerHTML=renderTimeline(histories,historyMetric)}
}
function chooseHistory(id:number){
 if(selected===null)return;const element=histories.find(h=>h.element_id===id);if(!element)return;
 historical={element,captured:element.element_id<0,previousTime:historical?.previousTime??simulationTime,previousPaused:historical?.previousPaused??paused};
 version++;worker.postMessage({type:'override',index:selected,record:activeRecord()});pause(true);simulationTime=Date.parse(element.epoch);stylePoint(selected);orbitalFields();updateVisibility();list();tick();
 if(document.getElementById('history-scrub')){const rows=uniqueHistory(histories),index=rows.findIndex(h=>h.element_id===id);el<HTMLInputElement>('history-scrub').value=String(index);el('history-value').textContent=`${dateText(element.epoch)} · ${orbitalMetric(element,historyMetric).toFixed(3)}`;el('history-timeline').querySelector<HTMLButtonElement>('[data-history]')!.dataset.history=String(id);el('history-chart').querySelectorAll('circle').forEach((circle,i)=>circle.setAttribute('r',i===index?'5':'3'))}
}
async function select(index:number){
 analysis?.clearTrack();ssa?.clearOverlay();
 restoreHistory(false);
 const previous=selected;
 ageHelpPinned=false;
 selected=index;if(previous!==null)stylePoint(previous);stylePoint(index);histories=[];observations=[];
 const token=++selectionToken,r=catalog[index];
 el('details').innerHTML=`<span class="tag">NORAD ${r.id}</span><h2>${escape(r.omm.OBJECT_NAME)}</h2><p class="designation">${escape(r.omm.OBJECT_ID)}</p><div class="object-analysis-actions"><button id="analyze-object" class="subtle-button" type="button">Analyze object</button><button id="analyze-object-passes" class="subtle-button" type="button">Find passes</button></div><p id="selection-filtered" class="hint"></p><div class="age"><div class="age-label"><span>Element-set age at simulation time</span><span class="age-help"><button id="age-info" type="button" aria-label="About element-set age" aria-describedby="age-tooltip" aria-expanded="false">i</button><span id="age-tooltip" class="age-tooltip" role="tooltip" hidden>Displayed age uses simulation time. Freshness uses current UTC, including during historical playback.<br><br>Fresh: ≤${settings.fresh_hours} hours. Aging: ≤${settings.stale_hours} hours. Stale: older. Future epochs are reported separately. These age indicators do not guarantee positional accuracy.<small id="freshness"></small></span></span></div><strong id="age"></strong></div><p id="history-mode" class="hint"></p><p id="propagation-status" role="status" class="hint"></p><section id="enrichment" aria-live="polite"><p class="hint">Loading enrichment…</p></section><section id="satnogs" aria-live="polite"></section><section id="discos" aria-live="polite"></section>${r.id===25544?'<section id="iss-oem"></section>':''}<details class="inspector-disclosure"><summary>Orbital elements</summary><dl id="orbital-fields"></dl></details><details class="inspector-disclosure"><summary>Orbital history & sources</summary><button id="analyze-history" class="subtle-button" type="button">Open full history</button><button id="return-latest" class="subtle-button" hidden>Return to latest elements</button><div id="history-timeline"></div><div id="history" aria-live="polite">Loading provenance…</div></details>`;
 if(r.id===25544)setupISSOEM(el('iss-oem'),r);
 orbitalFields();list();void loadEnrichment(r.id,token);void loadSatNOGS(r.id,token);void loadDISCOS(r.id,token);
 try{
  const response=await fetch(`/api/objects/${r.id}/history`);if(!response.ok)throw new Error('History unavailable');
  const history:History[]=await response.json();if(selectionToken!==token)return;histories=history;el('history-timeline').innerHTML=renderTimeline(history,historyMetric);
  const grouped=new Map<number,History[]>();for(const h of history)grouped.set(h.element_id,[...(grouped.get(h.element_id)||[]),h]);
  el('history').innerHTML=Array.from(grouped,([id,rows])=>`<div class="observation"><strong>${escape(dateText(rows[0].epoch))}</strong><button class="subtle-button" data-history="${id}">Visualize at epoch</button>${rows.map(h=>`<span>${escape(h.source)} · ${escape(h.filename)}</span><span>Imported ${escape(dateText(h.imported_at))}</span><details><summary>File SHA-256</summary><code>${escape(h.sha256)}</code></details>`).join('')}</div>`).join('')||'No observations';
 }catch{if(selectionToken===token)el('history').textContent='Could not load orbital history.'}
}
async function showOnGlobe(id:number,time?:number,element?:number,captured?:History|CatalogRecord){
 const request=++globeRequest,index=catalog.findIndex(r=>r.id===id);
 if(index<0){el('analysis-notice').textContent='This source record has no orbital elements in the current catalog.';return}
 el('analysis-notice').textContent='';workspace.navigate('explore');await select(index);if(request!==globeRequest||selected!==index)return;
 if(captured){
  const reference='id' in captured?captured.sources?.[0]:captured;
  const frozen:History={element_id:-Date.now(),epoch:captured.epoch,omm:structuredClone(captured.omm),element_sha256:captured.element_sha256,source:reference?.source??'Investigation capture',filename:reference?.filename??'Investigation evidence',sha256:reference?.sha256??'',imported_at:reference?.imported_at??new Date().toISOString()};
  histories.push(frozen);chooseHistory(frozen.element_id);if(time!==undefined)setTime(time);el('details').querySelector('h2')!.textContent=frozen.omm.OBJECT_NAME;el('details').querySelector('.designation')!.textContent=frozen.omm.OBJECT_ID??'—';el('history-timeline').innerHTML=renderTimeline(histories,historyMetric,frozen.element_id);
 }else if(element!==undefined)chooseHistory(element);else if(time!==undefined){pause(true);setTime(time)}
 focusRequested=index;tick();
}
async function loadDISCOS(id:number,token:number){
 try{
  const response=await fetch(`/api/objects/${id}/discos`);if(!response.ok)throw new Error('DISCOS context unavailable');
  const data=await response.json() as DISCOSSummary;if(selectionToken!==token)return;
  el('discos').innerHTML=renderDISCOS(data);
 }catch{if(selectionToken===token)el('discos').innerHTML='<p class="hint">ESA DISCOS context could not be loaded. Select the object again to retry.</p>'}
}
async function loadSatNOGS(id:number,token:number){
 try{
  const response=await fetch(`/api/objects/${id}/satnogs`);if(!response.ok)throw new Error('SatNOGS metadata unavailable');
  const data=await response.json() as SatNOGSDetails;if(selectionToken!==token)return;
  el('satnogs').innerHTML=renderSatNOGS(data);
 }catch{if(selectionToken===token)el('satnogs').innerHTML='<p class="hint">SatNOGS details could not be loaded. Select the object again to retry.</p>'}
}
async function loadEnrichment(id:number,token:number){
 try{
  const response=await fetch(`/api/objects/${id}/enrichment`);if(!response.ok)throw new Error('Enrichment unavailable');
  const result:EnrichmentObservation[]=await response.json();if(selectionToken!==token)return;observations=result;el('enrichment').innerHTML=renderEnrichment(result);
 }catch{if(selectionToken===token)el('enrichment').innerHTML='<p class="hint">Could not load enrichment. Select the object again to retry.</p>'}
}
async function submitReview(form:HTMLFormElement,action:string){
 if(!form.reportValidity()||selected===null)return;
 const token=selectionToken,r=catalog[selected],data=new FormData(form),status=form.querySelector<HTMLElement>('[role="status"]')!;
 const controls=form.querySelectorAll<HTMLButtonElement>('button');controls.forEach(b=>b.disabled=true);status.textContent='Saving decision…';
 try{
  await accountRequest('/api/reviews','POST',{observation_id:Number(form.dataset.observation),object_id:r.id,action,reason:data.get('reason')});
  await loadEnrichment(r.id,token);
  const catalogResponse=await fetch('/api/catalog');if(!catalogResponse.ok)throw new Error('Decision saved, but classification refresh failed. Reload to update filters.');
  const updated:CatalogRecord[]=await catalogResponse.json();const metadata=new Map(updated.map(o=>[o.id,o]));catalog.forEach(o=>{o.types=metadata.get(o.id)?.types||[];o.facets=metadata.get(o.id)?.facets||{}});populateFacetFilters();updateVisibility();list();
 }catch(error){if(selectionToken===token)status.textContent=error instanceof Error?error.message:'Could not save decision';controls.forEach(b=>b.disabled=false)}
}
async function reviewHistory(button:HTMLButtonElement){
 const token=selectionToken,target=button.nextElementSibling as HTMLElement;
 try{const response=await fetch(`/api/reviews/${button.dataset.reviewHistory}`);if(!response.ok)throw new Error();const history:Decision[]=await response.json();if(token!==selectionToken)return;target.innerHTML=history.map(d=>`<p>${escape(d.action)} · NORAD ${d.object_id}<br>${escape(d.reviewer)} · ${escape(d.decided_at)}<br>${escape(d.reason)}</p>`).join('')||'No manual decisions';target.hidden=false}catch{target.textContent='Could not load decision history.';target.hidden=false}
}
async function start(){
 performance.mark('apsis:catalog-request');
 const catalogPromise=fetch('/api/catalog').then(async response=>{
  if(!response.ok)throw new Error('Could not load the catalog. Check the database and reload.');
  performance.mark('apsis:catalog-headers');
  const records:CatalogRecord[]=await response.json();
  performance.mark('apsis:catalog-parsed');
  return records;
 });
 const settingsPromise=fetch('/api/settings').then(response=>{
  if(!response.ok)throw new Error('Could not load freshness settings');
  return response.json();
 });
 const labelsPromise=fetch('/api/filter-labels').then(response=>response.ok?response.json():{}).catch(()=>({}));
 const loaded=Promise.all([catalogPromise,settingsPromise,labelsPromise]);
 viewer=new CesiumWidget('globe',{baseLayer:false,skyBox:false,skyAtmosphere:new SkyAtmosphere(),scene3DOnly:true,terrainProvider:new EllipsoidTerrainProvider(),shouldAnimate:false});
 viewer.scene.backgroundColor=Color.fromCssColorString('#080e18');viewer.scene.globe.baseColor=Color.fromCssColorString('#183c4c');
 configureOrbitalGlobe(viewer);viewer.useDefaultRenderLoop=workspace.view==='explore';
 void addLocalEarthTexture(viewer).catch(error=>{imageryWarning='Earth imagery is unavailable. The catalog remains usable.';el('notice').textContent=imageryWarning;console.warn('Earth texture could not be loaded',error)});
 [catalog,settings,filterLabels]=await loaded;
 catalogOrbits=catalog.map(r=>orbitClass(r.omm));populateFacetFilters();el('count').textContent=catalog.length.toLocaleString();
 let firstBatchReceived=false;
 worker.onmessage=({data}:MessageEvent<Positions>)=>{
  if(!firstBatchReceived){
   firstBatchReceived=true;
   performance.mark('apsis:globe-first-batch');
  }
  if(!initialRender){receivePositions(data);return}
  // Apply one bounded batch per frame and keep at most one batch in flight.
  nextGlobeFrame(()=>receivePositions(data));
 };
 worker.postMessage({type:'init',elements:catalog.map(record=>record.omm)});
 analysis=setupAnalysis(viewer,filteredCatalog,(id,time,captured)=>showOnGlobe(id,time,undefined,captured),()=>simulationTime,settings.stale_hours,{explore:()=>workspace.navigate('explore'),passes:()=>workspace.navigate('analysis','passes'),selected:selectedRecord,scope:exploreScope});
 investigations.register('passes',analysis.passAdapter);investigations.register('changes',analysis.digestAdapter);
 ssa=setupSSA(viewer,{catalog:()=>catalog,filtered:filteredCatalog,scope:exploreScope,selected:selectedRecord,time:()=>simulationTime,show:(id,time,record)=>showOnGlobe(id,time,undefined,record),navigate:(view,tool)=>workspace.navigate(view,tool),register:(tool,adapter)=>investigations.register(tool,adapter)});
 setupSavedLocations();
 setupMonitoring(async(id,kind,analyze)=>{const index=catalog.findIndex(record=>record.id===id);if(index<0)throw new Error('This object is not in the Explore catalog. Its captured alert evidence remains available.');if(analyze){await select(index);ssa!.openPrimary(kind==='conjunction'?'conjunctions':kind==='low-perigee'?'decay':'anomalies',catalog[index])}else await showOnGlobe(id)},()=>selectedRecord()?.id);

 workspace.navigate(workspace.view,workspace.tool);
 const handler=new ScreenSpaceEventHandler(viewer.scene.canvas);
 handler.setInputAction((event:{position:Cartesian2})=>{if(ssa?.pick(event.position)||analysis?.pick(event.position))return;const hit=viewer.scene.pick(event.position);if(hit&&Number.isInteger(hit.id))void select(hit.id)},ScreenSpaceEventType.LEFT_CLICK);
 if(!catalog.length){updateVisibility();list();tick();el('notice').textContent='No objects yet. Import an OMM snapshot or configure catalog pulls to begin.';el('render-count').textContent='Empty catalog';return}
 beginInitialRender();updateVisibility();list();tick();
}
worker.onerror=()=>{busy=false;el('notice').textContent='Propagation worker failed. Reload to retry.'};
el('search').addEventListener('input',list);
el('analyze-catalog').addEventListener('click',()=>analysis?.openPasses());
el('orbit-options').addEventListener('change',event=>{const input=event.target as HTMLInputElement;const key=input.value as OrbitClass;if(!orbitKeys.includes(key))return;if(input.checked)enabledOrbits.add(key);else enabledOrbits.delete(key);updateVisibility();list()});
for(const [id,all] of [['orbits-all',true],['orbits-none',false]] as const)el(id).addEventListener('click',()=>{enabledOrbits.clear();if(all)orbitKeys.forEach(key=>enabledOrbits.add(key));renderOrbitControls();updateVisibility();list()});
el('filter-toggle').addEventListener('click',()=>{const panel=el('filters');panel.hidden=!panel.hidden;el('filter-toggle').setAttribute('aria-expanded',String(!panel.hidden));el('filter-toggle').textContent=panel.hidden?'Show filters':'Hide filters'});
for(const id of ['type-filter','freshness-filter',...facetFields.map(field=>`${field}-filter`)])el(id).addEventListener('change',()=>{updateVisibility();list()});
el('filter-chips').addEventListener('click',event=>{const button=(event.target as HTMLElement).closest<HTMLElement>('[data-clear]');if(button){el<HTMLSelectElement>(`${button.dataset.clear}-filter`).value='';updateVisibility();list()}});
el('results').addEventListener('click',event=>{const button=(event.target as HTMLElement).closest<HTMLElement>('[data-index]');if(button)void select(Number(button.dataset.index))});
el('details').addEventListener('click',event=>{
 const button=(event.target as HTMLElement).closest<HTMLButtonElement>('button');if(!button)return;
 if(button.id==='age-info'){ageHelpPinned=!ageHelpPinned;setAgeHelp(ageHelpPinned)}
 if(button.dataset.history)chooseHistory(Number(button.dataset.history));
 if(button.id==='return-latest')restoreHistory();
 if((button.id==='analyze-object'||button.id==='analyze-history')&&selected!==null){void historyWorkspace.setObject(catalog[selected]);workspace.navigate('analysis','history')}
 if(button.id==='analyze-object-passes'&&selected!==null)analysis?.openPasses(catalog[selected]);
 if(button.dataset.reviewAction){const form=button.closest<HTMLFormElement>('form')!;void submitReview(form,button.dataset.reviewAction)}
 if(button.dataset.reviewHistory)void reviewHistory(button);
});
el('details').addEventListener('pointerover',event=>{if((event.target as HTMLElement).closest('.age-help'))setAgeHelp(true)});
el('details').addEventListener('pointerout',event=>{const helper=(event.target as HTMLElement).closest('.age-help');if(helper&&!helper.contains(event.relatedTarget as Node)&&!ageHelpPinned&&!helper.contains(document.activeElement))setAgeHelp(false)});
el('details').addEventListener('focusin',event=>{if((event.target as HTMLElement).closest('.age-help'))setAgeHelp(true)});
el('details').addEventListener('focusout',event=>{const helper=(event.target as HTMLElement).closest('.age-help');if(helper&&!helper.contains(event.relatedTarget as Node)&&!ageHelpPinned)setAgeHelp(false)});
document.addEventListener('pointerdown',event=>{if(!(event.target as HTMLElement).closest('.age-help')){ageHelpPinned=false;setAgeHelp(false)}});
document.addEventListener('keydown',event=>{if(event.key==='Escape'){ageHelpPinned=false;setAgeHelp(false)}});
el('details').addEventListener('change',event=>{if((event.target as HTMLElement).id==='history-metric'){historyMetric=(event.target as HTMLSelectElement).value as Metric;el('history-timeline').innerHTML=renderTimeline(histories,historyMetric,historical?.element.element_id)}});
el('details').addEventListener('input',event=>{if((event.target as HTMLElement).id==='history-scrub'){const h=uniqueHistory(histories)[Number((event.target as HTMLInputElement).value)];if(h)chooseHistory(h.element_id)}});
el('details').addEventListener('click',event=>{const chart=(event.target as HTMLElement).closest('#history-chart');if(chart){const rows=uniqueHistory(histories),rect=chart.getBoundingClientRect(),fraction=Math.max(0,Math.min(1,((event as MouseEvent).clientX-rect.left)/rect.width*300/250-0.1));const first=Date.parse(rows[0].epoch),last=Date.parse(rows.at(-1)!.epoch),target=first+fraction*(last-first);const h=rows.reduce((a,b)=>Math.abs(Date.parse(a.epoch)-target)<Math.abs(Date.parse(b.epoch)-target)?a:b);chooseHistory(h.element_id)}});
el('details').addEventListener('submit' ,event=>event.preventDefault());
el('pause').addEventListener('click',()=>pause(!paused));
el('live').addEventListener('click',()=>setTime(Date.now()));
el('snapshot').addEventListener('click',()=>{if(catalog.length){const epochs=catalog.map(r=>Date.parse(r.epoch)).sort((a,b)=>a-b);setTime(epochs[Math.floor(epochs.length/2)])}});
el('reset').addEventListener('click',()=>{if(viewer)resetOrbitalView(viewer)});
let previous=performance.now();setInterval(()=>{const now=performance.now();if(!paused)simulationTime+=now-previous;previous=now;tick()},1000);
setInterval(()=>{if(catalog.length){updateVisibility();list()}},60000);
start().catch(error=>{el('notice').textContent=error instanceof Error?error.message:'Could not initialize globe';console.error(error)});
