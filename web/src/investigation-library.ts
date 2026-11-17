import {accountRequest,currentAccount} from './accounts';
import {identifier,parseInvestigation} from './investigation';
import type {Investigation} from './investigation';

type Summary={id:string;title:string;run_count:number;bytes:number;revision:string;created_at:string;updated_at:string};
type Binding={id:string;revision:string;owner:number;version:number};
type Options={current:()=>Investigation;open:(document:Investigation)=>Promise<void>;remove:(documents:Set<Investigation>)=>void;status:(message:string)=>void;busy:(action:()=>Promise<void>)=>Promise<void>;pending:()=>boolean};
const el=<T extends HTMLElement=HTMLElement>(id:string)=>document.getElementById(id) as T;

export function setupInvestigationLibrary(options:Options){
 el('investigation-controls').insertAdjacentHTML('beforeend',`<section class="investigation-storage" aria-label="Private account storage"><p id="investigation-account-hint" class="hint"></p><div id="investigation-account-actions" class="investigation-actions" hidden><button id="investigation-save" type="button" class="subtle-button">Save to account</button><button id="investigation-save-copy" type="button" class="subtle-button" hidden>Save a copy</button><span id="investigation-save-state" role="status"></span></div><details id="investigation-library" hidden><summary>My saved investigations</summary><label for="investigation-saved-select">Saved investigation</label><select id="investigation-saved-select"></select><div class="investigation-actions"><button id="investigation-library-refresh" class="subtle-button" type="button">Refresh list</button><button id="investigation-saved-open" class="subtle-button" type="button">Open saved</button><button id="investigation-saved-delete" class="subtle-button" type="button">Delete saved</button></div><div id="investigation-delete-confirm" hidden><p id="investigation-delete-description"></p><button id="investigation-delete-yes" class="subtle-button" type="button">Delete from account</button> <button id="investigation-delete-no" class="subtle-button" type="button">Cancel</button></div></details></section>`);
 const bindings=new Map<Investigation,Binding>(),owners=new Map<Investigation,number>(),versions=new Map<Investigation,number>();
 let owner=currentAccount()?.id??null,generation=0,items:Summary[]=[],loaded=false,loading=false;
 const allowed=()=>owner!==null&&currentAccount()?.id===owner&&!currentAccount()?.must_change_password;
 const selected=()=>items.find(item=>item.id===el<HTMLSelectElement>('investigation-saved-select').value);
 const isDirty=(document:Investigation)=>{const binding=bindings.get(document);return !binding||binding.version!==(versions.get(document)??0)};
 function paint(){
  const signedIn=allowed(),document=options.current(),binding=bindings.get(document);
  el('investigation-account-actions').hidden=!signedIn;el('investigation-library').hidden=!signedIn;
  el('investigation-account-hint').textContent=signedIn?(document.runs.length?'Saved work is private to your account. Saving preserves the captured evidence; JSON export remains available.':'Capture a completed analysis run to enable saving. Saved work is private to your account.'):currentAccount()?.must_change_password?'Change your temporary password in Profile before saving investigations.':'Sign in to save investigations to your account. JSON import and export remain available.';
  el<HTMLButtonElement>('investigation-save').disabled=!signedIn||document.runs.length===0||!!binding&&!isDirty(document);
  el('investigation-save-copy').hidden=!binding;el<HTMLButtonElement>('investigation-save-copy').disabled=!signedIn||document.runs.length===0;
  el('investigation-save-state').textContent=binding?(isDirty(document)?'Unsaved changes':'Saved to your account'):document.runs.length?'Not saved to your account':'';
  el<HTMLButtonElement>('investigation-saved-open').disabled=!signedIn||!selected();el<HTMLButtonElement>('investigation-saved-delete').disabled=!signedIn||!selected();
  if(options.pending())el('investigation-controls').querySelectorAll<HTMLButtonElement|HTMLSelectElement>('.investigation-storage button,.investigation-storage select').forEach(control=>control.disabled=true);
 }
 function changed(){const document=options.current();versions.set(document,(versions.get(document)??0)+1);if(owner!==null)owners.set(document,owner);paint()}
 function drawList(){
  const select=el<HTMLSelectElement>('investigation-saved-select'),previous=select.value;
  select.replaceChildren(...items.map(item=>new Option(`${item.title} · ${item.run_count} run${item.run_count===1?'':'s'} · ${new Date(item.updated_at).toISOString().replace('T',' ').slice(0,19)} UTC`,item.id)));
  if(items.some(item=>item.id===previous))select.value=previous;
  if(!items.length)select.add(new Option('No saved investigations',''));
  el('investigation-delete-confirm').hidden=true;paint();
 }
 async function refresh(){
  if(!allowed()||loading)return;const ticket=generation;loading=true;
  try{const result=await accountRequest('/api/investigations','GET') as Summary[];if(ticket!==generation)return;items=result;loaded=true;drawList()}
  finally{loading=false}
 }
 async function save(copy:boolean){
  if(!allowed())throw new Error('Sign in to save investigations.');const ticket=generation,account=owner!;
  let document=options.current();
  if(copy){document=structuredClone(document);document.id=identifier();document.title=(document.title.slice(0,193)+' (copy)');document.created_at=document.updated_at=new Date().toISOString()}
  const submitted=JSON.stringify(document),version=versions.get(document)??0;parseInvestigation(submitted);
  const binding=copy?undefined:bindings.get(document);
  const result=await accountRequest(binding?`/api/investigations/${encodeURIComponent(binding.id)}`:'/api/investigations',binding?'PUT':'POST',JSON.parse(submitted),binding?{'If-Match':`"${binding.revision}"`}:{} ) as Summary;
  if(ticket!==generation)return;
  owners.set(document,account);bindings.set(document,{id:result.id,revision:result.revision,owner:account,version});
  if(copy)await options.open(document);
  if(ticket!==generation)return;
  await refresh();paint();options.status('Saved privately to your account. JSON export is still available.');
 }
 function reset(){
  generation++;items=[];loaded=false;loading=false;
  const privateDocuments=new Set(owners.keys());bindings.clear();owners.clear();versions.clear();options.remove(privateDocuments);
  el<HTMLSelectElement>('investigation-saved-select').replaceChildren();el<HTMLDetailsElement>('investigation-library').open=false;el('investigation-delete-confirm').hidden=true;paint();
 }
 document.addEventListener('apsis:identity',()=>{
  const next=currentAccount()?.id??null;if(next!==owner){owner=next;reset()}paint();
 });
 document.addEventListener('apsis:session-expired',()=>{owner=null;reset()});
 const perform=(action:()=>Promise<void>)=>void options.busy(action);
 el('investigation-save').onclick=()=>perform(()=>save(false));el('investigation-save-copy').onclick=()=>perform(()=>save(true));
 el('investigation-library').addEventListener('toggle',()=>{if((el('investigation-library') as HTMLDetailsElement).open&&!loaded)perform(refresh)});
 el('investigation-library-refresh').onclick=()=>perform(refresh);
 el('investigation-saved-select').onchange=()=>{el('investigation-delete-confirm').hidden=true;paint()};
 el('investigation-saved-open').onclick=()=>perform(async()=>{
  if(!allowed())return;const row=selected();if(!row)return;const ticket=generation;
  const result=await accountRequest(`/api/investigations/${encodeURIComponent(row.id)}`,'GET') as Summary&{document:Investigation};if(ticket!==generation)return;
  const {document:storedDocument,...summary}=result;items=items.map(item=>item.id===row.id?summary:item);
  const document=parseInvestigation(JSON.stringify(storedDocument));if(document.id!==row.id)throw new Error('Saved investigation identifier does not match.');
  owners.set(document,owner!);bindings.set(document,{id:row.id,revision:result.revision,owner:owner!,version:0});
  await options.open(document);if(ticket===generation){paint();options.status('Opened your saved investigation using its captured evidence.')}
 });
 el('investigation-saved-delete').onclick=()=>{const row=selected();if(!row)return;el('investigation-delete-description').textContent=`Delete “${row.title}” from your account? An open draft remains in this tab until you leave or sign out.`;el('investigation-delete-confirm').hidden=false};
 el('investigation-delete-no').onclick=()=>{el('investigation-delete-confirm').hidden=true};
 el('investigation-delete-yes').onclick=()=>perform(async()=>{
  if(!allowed())return;const row=selected();if(!row)return;const ticket=generation;
  await accountRequest(`/api/investigations/${encodeURIComponent(row.id)}`,'DELETE',{}, {'If-Match':`"${row.revision}"`});if(ticket!==generation)return;
  for(const [document,binding] of bindings)if(binding.id===row.id)bindings.delete(document);
  await refresh();paint();options.status('Deleted the saved investigation. Open drafts remain available in this tab.');
 });
 paint();return {paint,changed,isDirty,forget(document:Investigation){bindings.delete(document);owners.delete(document);versions.delete(document)},detach(document:Investigation){bindings.delete(document)}};
}
