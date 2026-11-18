import type {CatalogRecord,History} from './types';
import type {SSAInputs,SSAEvidence,SSAImport,SSASnapshot,SupGPSolution} from './ssa-types';
import {sha256} from './ssa-import';
export function setupSupGPPicker(status:(message:string)=>void){
 const gp=document.getElementById('ssa-supgp-gp') as HTMLSelectElement,sup=document.getElementById('ssa-supgp-solution') as HTMLSelectElement,submit=document.querySelector<HTMLButtonElement>('#ssa-supgp-form button[type="submit"]')!;
 let object=0,version=0,history:History[]=[],solutions:SupGPSolution[]=[],source:SSAImport|undefined;
 const label=(s:SupGPSolution)=>`${s.omm.OBJECT_NAME} · ${String(s.omm.DATA_SOURCE??s.source)} · epoch ${s.omm.EPOCH} · imported ${s.imported_at}`;
 function paint(gpID?:number,supID?:number){gp.replaceChildren(...history.map(h=>new Option(`${h.epoch} · ${h.source} · element ${h.element_id}`,String(h.element_id))));sup.replaceChildren(...solutions.map(s=>new Option(label(s),String(s.solution_id))));if(gpID&&history.some(h=>h.element_id===gpID))gp.value=String(gpID);if(supID&&solutions.some(s=>s.solution_id===supID))sup.value=String(supID);gp.disabled=!history.length;sup.disabled=!solutions.length;submit.disabled=!history.length||!solutions.length}
 function clear(){version++;object=0;history=[];solutions=[];source=undefined;paint()}
 async function load(id:number,options:{gpID?:number;supID?:number;latest?:boolean;start?:number}={}){
  const previous=solutions.find(s=>s.solution_id===options.supID),ticket=++version;if(object!==id){history=[];solutions=[];source=undefined;paint()}object=id;submit.disabled=true;gp.disabled=true;sup.disabled=true;status('Loading retained GP history and supplemental solutions…');
  try{
   const [a,b]=await Promise.all([fetch(`/api/objects/${id}/history`),fetch(`/api/supgp?object=${id}`)]);if(!a.ok||!b.ok)throw new Error('Could not load retained orbital solutions.');const [h,imports]=await Promise.all([a.json() as Promise<History[]>,b.json() as Promise<SSAImport[]>]);if(ticket!==version)return;
   const unique=new Map<number,History>();for(const row of h)if(!unique.has(row.element_id))unique.set(row.element_id,row);history=[...unique.values()].sort((a,b)=>Date.parse(b.epoch)-Date.parse(a.epoch)||b.element_id-a.element_id);source=imports[0];solutions=source?.data as SupGPSolution[]??[];
   let candidates=solutions;if(options.latest&&previous)candidates=candidates.filter(s=>s.source===previous.source&&s.omm.OBJECT_NAME===previous.omm.OBJECT_NAME&&String(s.omm.DATA_SOURCE??'')===String(previous.omm.DATA_SOURCE??''));
   const newest=candidates.reduce((time,s)=>Math.max(time,Date.parse(s.imported_at)),0),start=options.start??Date.now();let current=candidates.filter(s=>Date.parse(s.imported_at)===newest);const nominal=current.filter(s=>!/\[PM\]/i.test(s.omm.OBJECT_NAME));if(!options.latest&&nominal.length)current=nominal;current.sort((a,b)=>Math.abs(Date.parse(a.omm.EPOCH)-start)-Math.abs(Date.parse(b.omm.EPOCH)-start)||b.solution_id-a.solution_id);
   const selectedGP=options.latest?history[0]?.element_id:options.gpID??history[0]?.element_id,selectedSup=options.latest?current[0]?.solution_id:options.supID??current[0]?.solution_id;paint(selectedGP,selectedSup);
   if(options.gpID&&!options.latest&&!history.some(h=>h.element_id===options.gpID)||options.supID&&!options.latest&&!solutions.some(s=>s.solution_id===options.supID))throw new Error('The previously selected solution is outside the returned history. Choose a retained solution again; captured runs can still reproduce offline.');
   if(options.latest&&previous&&!current.length)throw new Error('The captured SupGP source/variant is unavailable. Choose a source explicitly.');
   status(solutions.length?`${solutions.length} distinct SupGP solutions retained for this object${source?.truncated?' · selector limited to newest 200':''}. Choose both solutions and run the comparison.`:'No supplemental solution is retained for this catalog ID. Coverage depends on which supplemental feeds have been imported.');
  }catch(error){if(ticket===version){paint(Number(gp.value),Number(sup.value));status(error instanceof Error?error.message:'Could not load supplemental solutions.')}throw error}
 }
 async function evidence(primary:CatalogRecord,i:SSAInputs,latest:boolean):Promise<SSAEvidence>{
  await load(primary.id,{gpID:i.gp_element_id,supID:i.supgp_solution_id,latest,start:i.start});
  if(object!==primary.id)throw new Error('The selected object changed while loading.');const h=history.find(h=>h.element_id===Number(gp.value)),s=solutions.find(s=>s.solution_id===Number(sup.value));if(!h||!s)throw new Error('Choose both retained solutions.');i.gp_element_id=h.element_id;i.supgp_solution_id=s.solution_id;
  const data=[s],hash=sha256(new TextEncoder().encode(JSON.stringify(data))),selected:SSAImport={kind:'supgp',feed_kind:'supgp',source:'Selected retained SupGP evidence',source_url:'/api/supgp',filename:'selected-supgp.json',sha256:hash,observed_at:source?.observed_at,data};
  return structuredClone({records:[{...primary,epoch:h.epoch,omm:h.omm,element_id:h.element_id,element_sha256:h.element_sha256,imported_at:h.imported_at,sources:[{source:h.source,filename:h.filename,sha256:h.sha256,imported_at:h.imported_at}]}],history:[h],enrichment:[],imports:[selected]});
 }
 function hydrate(snapshot:SSASnapshot){version++;object=snapshot.inputs.primary_id;history=snapshot.evidence.history;source=snapshot.evidence.imports.find(s=>s.kind==='supgp');solutions=source?.data as SupGPSolution[]??[];paint(snapshot.inputs.gp_element_id,snapshot.inputs.supgp_solution_id)}
 clear();return {load,clear,evidence,hydrate};
}
