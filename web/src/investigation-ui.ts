import {setupRunComparison} from './investigation-comparison';
import {setupInvestigationLibrary,focusInvestigationEditor} from './investigation-library';
import {currentAccount} from './accounts';
import {ANALYSIS_TOOLS} from './analysis-tools';
import {freshInvestigation,identifier,MAX_FILE_BYTES,MAX_RUNS,parseInvestigation,validateSnapshot} from './investigation';
import type {Investigation,InvestigationRun,InvestigationAdapter,AnalysisSnapshot} from './investigation';
import type {AnalysisTool} from './workspace';
const el=<T extends HTMLElement=HTMLElement>(id:string)=>document.getElementById(id) as T;
const label=(tool:AnalysisTool)=>ANALYSIS_TOOLS.find(item=>item.id===tool)?.label??tool;
const mode=(run:InvestigationRun)=>({captured:'Captured',reproduced:'Reproduced',latest:'Latest rerun'}[run.mode]);
const utc=(time:string)=>new Date(time).toISOString().replace('T',' ').slice(0,19)+' UTC';
function scope(snapshot:AnalysisSnapshot){
 if(snapshot.tool==='history')return `${snapshot.evidence.object.omm.OBJECT_NAME} · NORAD ${snapshot.inputs.object_id}`;
 if(snapshot.tool==='passes')return `${snapshot.evidence.records.length} objects · ${snapshot.inputs.place.latitude.toFixed(2)}°, ${snapshot.inputs.place.longitude.toFixed(2)}°`;
 if(snapshot.tool==='changes')return `${utc(snapshot.inputs.since)} → ${utc(snapshot.inputs.until)}`;
 const primary=snapshot.evidence.records.find(record=>record.id===snapshot.inputs.primary_id);
 return primary?`${primary.omm.OBJECT_NAME} · NORAD ${primary.id}`:snapshot.inputs.primary_id>0?`NORAD ${snapshot.inputs.primary_id}`:`Catalog scope: ${snapshot.evidence.records.length} objects`;
}


export function setupInvestigations(tool:()=>AnalysisTool,navigate:(tool:AnalysisTool)=>void,review:()=>void){
 el('investigation-controls').innerHTML=`<div class="investigation-fields"><div><label for="investigation-select">Open drafts</label><select id="investigation-select"></select></div><div><label for="investigation-title">Investigation title</label><input id="investigation-title" maxlength="200" required value="Untitled investigation"></div><div class="investigation-notes"><label for="investigation-notes">Notes</label><textarea id="investigation-notes" maxlength="20000" rows="4" placeholder="Question, assumptions, and findings"></textarea></div></div><div id="investigation-storage-host"></div><div class="investigation-actions"><button id="investigation-new" class="subtle-button" type="button">New investigation</button><button id="investigation-capture" class="subtle-button" type="button">Capture current analysis</button><button id="investigation-export" class="subtle-button" type="button">Export JSON</button><button id="investigation-import" class="subtle-button" type="button">Import JSON</button><input id="investigation-file" class="sr-only" type="file" accept="application/json,.json" aria-label="Import investigation JSON"></div><p id="investigation-status" role="status" class="hint"></p><h2>Captured runs</h2><p id="investigation-run-count" class="hint"></p><div class="investigation-run-picker"><label for="investigation-run">Captured run</label><select id="investigation-run"></select></div><div class="investigation-run-scroll"><table id="investigation-run-table" class="analysis-table"><caption>Choose a run to inspect its evidence.</caption><thead><tr><th scope="col">Analysis</th><th scope="col">Mode</th><th scope="col">Completed · UTC</th><th scope="col">Action</th></tr></thead><tbody id="investigation-runs"></tbody></table></div><dl id="investigation-run-summary" class="investigation-run-summary"></dl><div class="investigation-actions"><button id="investigation-compare" class="subtle-button" type="button" hidden>Compare runs</button><button id="investigation-open" class="subtle-button" type="button">Open in Analysis</button><button id="investigation-reproduce" class="subtle-button" type="button">Reproduce run</button><button id="investigation-latest" class="subtle-button" type="button">Rerun with latest</button></div><details><summary>Source references & timestamps</summary><pre id="investigation-evidence"></pre></details><p class="hint">Reproduce uses captured evidence. Rerun with latest reads currently retained catalog/history/source data and adds a run. Changes remain local until saved. Exports contain at most 10 runs and 64 MiB.</p>`;
 const adapters=new Map<AnalysisTool,InvestigationAdapter>(),documents:Investigation[]=[freshInvestigation()];
 let document=documents[0],selectedRun:string|undefined,library:ReturnType<typeof setupInvestigationLibrary>|undefined,working=false;
 let capture: {snapshot:AnalysisSnapshot;ticket:number}|undefined;
 let comparison:ReturnType<typeof setupRunComparison>|undefined;
 const currentRun=()=>document.runs.find(run=>run.id===selectedRun);
 function status(text:string){el('investigation-status').textContent=text;el('analysis-investigation-status').textContent=text}
 function metadata(){
  const title=el<HTMLInputElement>('investigation-title').value.trim(),notes=el<HTMLTextAreaElement>('investigation-notes').value;
  if(title!==document.title||notes!==document.notes){document.title=title;document.notes=notes;document.updated_at=new Date().toISOString();library?.changed()}
  const option=el<HTMLSelectElement>('investigation-select').selectedOptions[0];if(option)option.text=document.title||'Untitled investigation';comparison?.update();
 }
 function references(snapshot:AnalysisSnapshot){
  const refs=snapshot.tool==='history'?snapshot.evidence.history.map(h=>({source:h.source,sha256:h.sha256})):snapshot.tool==='passes'?snapshot.evidence.records.flatMap(r=>r.sources||[]):snapshot.tool==='changes'?snapshot.output.snapshots:[...snapshot.evidence.records.flatMap(r=>r.sources||[]),...snapshot.evidence.history.map(h=>({source:h.source,sha256:h.sha256})),...snapshot.evidence.imports.map(i=>({source:i.filename,sha256:i.sha256})),...snapshot.evidence.enrichment.map(o=>({source:o.source,sha256:o.sha256}))];
  return [...new Map(refs.map(ref=>[ref.source+'\0'+ref.sha256,{source:ref.source,sha256:ref.sha256}])).values()];
 }
 function paint(){
  library?.paint();comparison?.update();
  el<HTMLSelectElement>('investigation-select').replaceChildren(...documents.map(d=>new Option((d.title||'Untitled investigation')+(library?.isDirty(d)&&d.runs.length?' · draft':''),d.id)));
  el<HTMLSelectElement>('investigation-select').value=document.id;el<HTMLInputElement>('investigation-title').value=document.title;el<HTMLTextAreaElement>('investigation-notes').value=document.notes;
  if(!document.runs.some(run=>run.id===selectedRun))selectedRun=document.runs.at(-1)?.id;
  el<HTMLSelectElement>('investigation-run').replaceChildren(...document.runs.map((run,i)=>new Option(`${i+1}. ${label(run.snapshot.tool)} · ${mode(run)} · ${utc(run.snapshot.completed_at)}`,run.id)));el<HTMLSelectElement>('investigation-run').value=selectedRun??'';
  el('investigation-run-count').textContent=document.runs.length?`${document.runs.length} captured run${document.runs.length===1?'':'s'}. Each retains its own inputs and evidence.`:'No captured runs yet. Add a completed result from Analysis.';
  const rows=el('investigation-runs');rows.replaceChildren();
  for(const run of document.runs){
   const row=window.document.createElement('tr');row.dataset.runId=run.id;if(run.id===selectedRun)row.classList.add('active');
   for(const value of [label(run.snapshot.tool),mode(run),utc(run.snapshot.completed_at)]){const cell=window.document.createElement('td');cell.textContent=value;if(row.children.length===0){const context=window.document.createElement('small');context.className='investigation-run-context';context.textContent=scope(run.snapshot);cell.append(context)}row.append(cell)}
   const action=window.document.createElement('td'),button=window.document.createElement('button');button.type='button';button.disabled=working;button.className='subtle-button';button.textContent='Review';button.dataset.reviewRun=run.id;button.setAttribute('aria-pressed',String(run.id===selectedRun));button.onclick=()=>{selectedRun=run.id;paint()};action.append(button);row.append(action);rows.append(row);
  }
  const run=currentRun();for(const id of ['investigation-open','investigation-reproduce','investigation-latest','investigation-export'])el<HTMLButtonElement>(id).disabled=working||!run;
  const summary=el('investigation-run-summary');summary.replaceChildren();
  if(!run){el('investigation-evidence').textContent='No captured runs yet.';return}
  const snapshot=run.snapshot,sources=references(snapshot);
  const fields=[['Analysis',label(snapshot.tool)],['Target / scope',scope(snapshot)],['Run mode',mode(run)],['Engine',snapshot.engine],['Started',utc(snapshot.started_at)],['Completed',utc(snapshot.completed_at)],['Source snapshots',String(sources.length)]];
  if(run.derived_from)fields.push(['Derived from run',run.derived_from]);
  for(const [name,value] of fields){const dt=window.document.createElement('dt'),dd=window.document.createElement('dd');dt.textContent=name;dd.textContent=value;summary.append(dt,dd)}
  el('investigation-evidence').textContent=JSON.stringify({investigation_id:document.id,created_at:document.created_at,updated_at:document.updated_at,run_id:run.id,mode:run.mode,derived_from:run.derived_from,engine:snapshot.engine,started_at:snapshot.started_at,completed_at:snapshot.completed_at,element_sets:snapshot.tool==='history'?new Set(snapshot.evidence.history.map(h=>h.element_sha256)).size:snapshot.tool==='changes'?undefined:snapshot.evidence.records.length,source_snapshots:sources.length,references:sources.slice(0,30),additional_references:Math.max(0,sources.length-30)},null,2);
 }
 function adapter(name:AnalysisTool){const value=adapters.get(name);if(!value)throw new Error('The catalog is still loading. Try again when it is ready.');return value}
 async function busy(action:()=>Promise<void>){
  if(working)return;working=true;comparison?.update();
  const controls=window.document.querySelectorAll<HTMLButtonElement|HTMLSelectElement>('#investigation-controls button,#investigation-controls select,#investigations-library-host button,#analysis-capture-form button,#analysis-capture-form select,#analysis-add-investigation');controls.forEach(control=>control.disabled=true);
  try{await action()}catch(error){status(error instanceof Error?error.message:'Investigation operation failed.')}finally{working=false;controls.forEach(control=>control.disabled=false);paint()}
 }
 function append(snapshot:AnalysisSnapshot,mode:InvestigationRun['mode'],derived?:string){
  metadata();if(!document.title)throw new Error('Give the investigation a title before capturing.');if(document.runs.length>=MAX_RUNS)throw new Error('This investigation already has 10 runs. Start a new investigation.');validateSnapshot(snapshot);
  const run:InvestigationRun={id:identifier(),mode,...(derived?{derived_from:derived}:{}),snapshot:structuredClone(snapshot)};
  const next={...document,runs:[...document.runs,run]};if(new Blob([JSON.stringify(next,null,2)]).size>MAX_FILE_BYTES)throw new Error('This capture would exceed 64 MiB. Start an investigation with a smaller object scope.');
  document.runs.push(run);document.updated_at=new Date().toISOString();selectedRun=run.id;library?.changed();paint();status(`Captured ${label(snapshot.tool)} run. Save to your account or export JSON to keep this investigation.`);
 }
 async function choose(loaded:Investigation){
  const existing=documents.find(d=>d.id===loaded.id);
  if(existing&&existing!==loaded){if(library!.isDirty(existing)){existing.id=identifier();library!.detach(existing)}else{documents.splice(documents.indexOf(existing),1);library!.forget(existing)}}
  if(!documents.includes(loaded))documents.push(loaded);document=loaded;selectedRun=loaded.runs.at(-1)?.id;paint();
 }
 function syncIdentity(){
  const signedIn=library!.allowed();
  const host=el(signedIn?'investigations-editor':'investigation-portable-host');if(el('investigation-controls').parentElement!==host)host.append(el('investigation-controls'));
  el('investigation-panel').hidden=signedIn;el('investigation-capture').hidden=signedIn;
  el('investigations-content').hidden=!signedIn;el('investigations-guard').hidden=signedIn;
  el('investigations-guard-message').textContent=currentAccount()?.must_change_password?'Change your temporary password in Profile to access saved investigations.':'Sign in to browse your saved work. Public analysis and portable JSON remain available.';
  el('analysis-review-investigation').hidden=!signedIn;el('analysis-add-investigation').textContent=signedIn?'Add to investigation':'Capture for export';
  comparison?.update();capture=undefined;el('analysis-capture-form').hidden=true;el<HTMLSelectElement>('analysis-capture-target').replaceChildren();el<HTMLInputElement>('analysis-capture-title').value='Untitled investigation';
 }
 for(const id of ['investigation-title','investigation-notes'])el(id).addEventListener('input',metadata);
 el('investigation-new').onclick=()=>{metadata();document=freshInvestigation();documents.push(document);selectedRun=undefined;library?.changed();paint();status('New draft. Add a completed analysis run to begin saving.')};
 el('investigation-select').onchange=()=>{document=documents.find(d=>d.id===el<HTMLSelectElement>('investigation-select').value)!;selectedRun=undefined;paint();status('Choose a captured run to review.')};
 el('investigation-run').onchange=()=>{selectedRun=el<HTMLSelectElement>('investigation-run').value;paint()};
 el('investigation-capture').onclick=()=>void busy(async()=>{const ticket=library!.ticket(),target=document,snapshot=await adapter(tool()).capture();if(ticket===library!.ticket()&&target===document)append(snapshot,'captured')});
 el('investigation-open').onclick=()=>void busy(async()=>{const run=currentRun();if(!run)return;navigate(run.snapshot.tool);await adapter(run.snapshot.tool).open(structuredClone(run.snapshot));status('Reviewing captured evidence in Analysis. Saved work is unchanged.')});
 for(const [id,action] of [['investigation-reproduce','reproduce'],['investigation-latest','latest']] as const)el(id).onclick=()=>void busy(async()=>{const ticket=library!.ticket(),target=document,run=currentRun();if(!run)return;status(action==='reproduce'?'Reproducing captured evidence…':'Rerunning with current data…');navigate(run.snapshot.tool);const result=await adapter(run.snapshot.tool).run(structuredClone(run.snapshot),action);if(ticket!==library!.ticket()||target!==document)return;append(result,action==='reproduce'?'reproduced':'latest',run.id)});
 el('investigation-export').onclick=()=>void busy(async()=>{metadata();parseInvestigation(JSON.stringify(document));const blob=new Blob([JSON.stringify(document,null,2)],{type:'application/json'});if(blob.size>MAX_FILE_BYTES)throw new Error('Export exceeds 64 MiB.');const url=URL.createObjectURL(blob),link=window.document.createElement('a');link.href=url;link.download=`${document.title.replace(/[^a-zA-Z0-9_-]+/g,'-').slice(0,80)||'investigation'}.apsis.json`;link.click();setTimeout(()=>URL.revokeObjectURL(url),1000);status('Exported investigation JSON. Keep this file to reopen your work.')});
 el('investigation-import').onclick=()=>el<HTMLInputElement>('investigation-file').click();
 el('investigation-file').onchange=()=>void busy(async()=>{const input=el<HTMLInputElement>('investigation-file'),file=input.files?.[0];input.value='';if(!file)return;if(file.size>MAX_FILE_BYTES)throw new Error('Investigation file exceeds 64 MiB.');const ticket=library!.ticket(),imported=parseInvestigation(await file.text());if(ticket!==library!.ticket())return;if(documents.some(d=>d.id===imported.id))imported.id=identifier();await choose(imported);library?.changed();if(!library?.allowed()){const run=currentRun()!;navigate(run.snapshot.tool);await adapter(run.snapshot.tool).open(structuredClone(run.snapshot))}status('Imported investigation. Captured evidence is ready to review; stored catalog records are unchanged.')});
 library=setupInvestigationLibrary({current:()=>document,status,busy,pending:()=>working,open:choose,
  remove(privateDocuments){for(let i=documents.length-1;i>=0;i--)if(privateDocuments.has(documents[i]))documents.splice(i,1);if(!documents.includes(document)){if(!documents.length)documents.push(freshInvestigation());document=documents[0];selectedRun=undefined}paint()}
 });
 comparison=setupRunComparison({documents:()=>documents,current:()=>document,allowed:()=>library!.allowed(),pending:()=>working,ticket:()=>library!.ticket(),open:run=>void busy(async()=>{navigate(run.snapshot.tool);await adapter(run.snapshot.tool).open(structuredClone(run.snapshot));status('Reviewing comparison run in Analysis. Captured evidence is unchanged.')})});
 el('analysis-review-investigation').onclick=()=>{review();requestAnimationFrame(focusInvestigationEditor)};
 el('analysis-add-investigation').onclick=()=>void busy(async()=>{
  const captureTicket=library!.ticket(),snapshot=await adapter(tool()).capture();if(captureTicket!==library!.ticket())return;validateSnapshot(snapshot);
  if(!library!.allowed()){append(snapshot,'captured');el<HTMLDetailsElement>('investigation-panel').open=true;return}
  const ticket=library!.ticket();await library!.refresh();if(ticket!==library!.ticket())return;
  capture={snapshot:structuredClone(snapshot),ticket};
  const target=el<HTMLSelectElement>('analysis-capture-target'),options=[new Option('New investigation','new')];
  for(const draft of documents)if(draft.runs.length||draft.notes||draft.title!=='Untitled investigation')options.push(new Option(`Open draft: ${draft.title||'Untitled investigation'}${library!.isDirty(draft)?' · unsaved changes':''}`,`draft:${draft.id}`));
  for(const saved of library!.summaries()){const dirty=documents.some(d=>library!.binding(d)?.id===saved.id&&library!.isDirty(d));options.push(new Option(`Saved: ${saved.title} · ${saved.run_count} runs${dirty?' · includes open draft changes':''}`,`saved:${saved.id}`))}
  target.replaceChildren(...options);
  const binding=library!.binding(document),preferred=binding&&!library!.isDirty(document)?`saved:${binding.id}`:`draft:${document.id}`;if(options.some(option=>option.value===preferred))target.value=preferred;
  el('analysis-capture-name').hidden=target.value!=='new';el('analysis-capture-form').hidden=false;status(`${label(snapshot.tool)} result captured. Choose an investigation to add and save this run.`);
 });
 el('analysis-capture-target').onchange=()=>{el('analysis-capture-name').hidden=el<HTMLSelectElement>('analysis-capture-target').value!=='new'};
 el('analysis-capture-cancel').onclick=()=>{capture=undefined;el('analysis-capture-form').hidden=true;status('Capture canceled. The analysis is unchanged.')};
 el('analysis-capture-form').onsubmit=event=>{event.preventDefault();void busy(async()=>{
  const pending=capture;if(!pending||!library!.allowed()||pending.ticket!==library!.ticket())throw new Error('Choose a result again after signing in.');
  metadata();const target=el<HTMLSelectElement>('analysis-capture-target').value;
  if(target==='new'){const title=el<HTMLInputElement>('analysis-capture-title').value.trim();if(!title)throw new Error('Give the new investigation a title.');const draft=freshInvestigation();draft.title=title;await choose(draft)}
  else if(target.startsWith('draft:')){const draft=documents.find(d=>d.id===target.slice(6));if(!draft)throw new Error('This draft is no longer open. Choose another investigation.');await choose(draft)}
  else if(target.startsWith('saved:')){const id=target.slice(6),draft=documents.find(d=>library!.binding(d)?.id===id&&library!.isDirty(d));await choose(draft??await library!.read(id))}
  else throw new Error('Choose an investigation.');
  if(pending.ticket!==library!.ticket()||!library!.allowed())return;
  append(pending.snapshot,'captured');capture=undefined;el('analysis-capture-form').hidden=true;
  try{await library!.save();if(pending.ticket===library!.ticket())status(`Added ${label(pending.snapshot.tool)} to “${document.title}” and saved privately. Review it in Investigations.`)}catch(error){throw new Error(`${error instanceof Error?error.message:'Could not save.'} The captured run remains in your open draft; review it in Investigations.`)}
 })};
 window.document.addEventListener('apsis:identity',syncIdentity);window.document.addEventListener('apsis:session-expired',syncIdentity);
 syncIdentity();paint();return {register(name:AnalysisTool,value:InvestigationAdapter){adapters.set(name,value)}};
}
