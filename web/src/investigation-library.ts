import {accountRequest,currentAccount} from './accounts';
import {identifier,parseInvestigation} from './investigation';
import type {Investigation} from './investigation';

export type InvestigationSummary={id:string;title:string;run_count:number;bytes:number;revision:string;created_at:string;updated_at:string};
type Binding={id:string;revision:string;owner:number;version:number};
type Options={current:()=>Investigation;open:(document:Investigation)=>Promise<void>;remove:(documents:Set<Investigation>)=>void;status:(message:string)=>void;busy:(action:()=>Promise<void>)=>Promise<void>;pending:()=>boolean};
const el=<T extends HTMLElement=HTMLElement>(id:string)=>document.getElementById(id) as T;
export function focusInvestigationEditor(){
 if(el('investigations-view').hidden||el('investigations-content').hidden)return;
 const editor=el('investigations-editor'),header=document.querySelector('header')!;
 editor.focus({preventScroll:true});window.scrollTo({top:Math.max(0,editor.getBoundingClientRect().top+window.scrollY-header.getBoundingClientRect().height-16),behavior:'instant'});
}


export function setupInvestigationLibrary(options:Options){
 el('investigation-storage-host').insertAdjacentHTML('beforeend',`<section class="investigation-storage" aria-label="Private account storage"><p id="investigation-account-hint" class="hint"></p><div id="investigation-account-actions" class="investigation-actions" hidden><button id="investigation-save" type="button" class="subtle-button">Save to account</button><button id="investigation-save-copy" type="button" class="subtle-button" hidden>Save a copy</button><span id="investigation-save-state" role="status"></span></div></section>`);
 el('investigations-library-host').innerHTML=`<h2>Saved investigations</h2><label for="investigation-library-search">Find saved work</label><input id="investigation-library-search" type="search" placeholder="Investigation title" autocomplete="off"><button id="investigation-library-refresh" class="subtle-button" type="button">Refresh list</button><p id="investigation-library-count" class="hint" role="status"></p><div class="investigation-list-scroll"><table class="investigation-list"><caption class="sr-only">Your private saved investigations</caption><thead><tr><th scope="col">Investigation</th><th scope="col">Action</th></tr></thead><tbody id="investigation-library-rows"></tbody></table></div><p id="investigation-library-empty" class="hint">No saved investigations. Add a completed run from Analysis to begin.</p><div class="investigation-actions"><button id="investigation-saved-delete" class="subtle-button" type="button" disabled>Delete selected saved work</button></div><div id="investigation-delete-confirm" hidden><p id="investigation-delete-description"></p><button id="investigation-delete-yes" class="subtle-button" type="button">Delete from account</button> <button id="investigation-delete-no" class="subtle-button" type="button">Cancel</button></div>`;
 const bindings=new Map<Investigation,Binding>(),owners=new Map<Investigation,number>(),versions=new Map<Investigation,number>();
 let owner=currentAccount()?.id??null,generation=0,items:InvestigationSummary[]=[],loaded=false,refreshing:Promise<void>|undefined,selectedId='';
 const allowed=()=>owner!==null&&currentAccount()?.id===owner&&!currentAccount()?.must_change_password;
 const selected=()=>items.find(item=>item.id===selectedId);
 const isDirty=(document:Investigation)=>{const binding=bindings.get(document);return !binding||binding.version!==(versions.get(document)??0)};
 function paint(){
  const signedIn=allowed(),document=options.current(),binding=bindings.get(document);
  el('investigations-library-host').querySelectorAll<HTMLButtonElement|HTMLSelectElement>('button,select').forEach(control=>control.disabled=options.pending()||!signedIn);
  el('investigation-account-actions').hidden=!signedIn;
  el('investigation-account-hint').textContent=signedIn?(document.runs.length?'Save notes and new runs when you’re ready.':'Add a completed analysis run to enable saving. Saved work is private to your account.'):currentAccount()?.must_change_password?'Change your temporary password in Profile before saving investigations.':'Sign in to save investigations to your account. JSON import and export remain available.';
  el<HTMLButtonElement>('investigation-save').disabled=!signedIn||document.runs.length===0||!!binding&&!isDirty(document);
  el('investigation-save-copy').hidden=!binding;el<HTMLButtonElement>('investigation-save-copy').disabled=!signedIn||document.runs.length===0;
  el('investigation-save-state').textContent=binding?(isDirty(document)?'Unsaved changes':'Saved to your account'):document.runs.length?'Not saved to your account':'';
  el<HTMLButtonElement>('investigation-saved-delete').disabled=options.pending()||!signedIn||!selected();
  if(options.pending())for(const root of [el('investigation-controls'),el('investigations-library-host')])root.querySelectorAll<HTMLButtonElement|HTMLSelectElement>('button,select').forEach(control=>control.disabled=true);
 }
 function changed(){const document=options.current();versions.set(document,(versions.get(document)??0)+1);if(owner!==null)owners.set(document,owner);paint()}
 function drawList(){
  const query=el<HTMLInputElement>('investigation-library-search').value.trim().toLowerCase(),visible=items.filter(item=>item.title.toLowerCase().includes(query));
  const rows=el('investigation-library-rows');rows.replaceChildren();
  for(const item of visible){
   const row=window.document.createElement('tr');row.dataset.investigationId=item.id;if(item.id===selectedId)row.classList.add('active');
   const title=window.document.createElement('td'),name=window.document.createElement('strong'),info=window.document.createElement('small');name.textContent=item.title;info.textContent=`${item.run_count} run${item.run_count===1?'':'s'} · ${new Date(item.updated_at).toISOString().replace('T',' ').slice(0,19)} UTC`;title.append(name,info);
   const action=window.document.createElement('td'),button=window.document.createElement('button');button.type='button';button.className='subtle-button';button.dataset.openInvestigation=item.id;button.textContent='Open';button.setAttribute('aria-label',`Open ${item.title}`);button.onclick=()=>void options.busy(async()=>{const document=await read(item.id);await options.open(document);drawList();focusInvestigationEditor();options.status('Opened saved work. Choose a captured run to review or open in Analysis.')});action.append(button);row.append(title,action);rows.append(row);
  }
  el('investigation-library-count').textContent=query?`${visible.length} of ${items.length} saved investigations`:`${items.length} saved investigation${items.length===1?'':'s'}`;
  el('investigation-library-empty').hidden=visible.length>0;el('investigation-library-empty').textContent=items.length?'No saved titles match your search.':'No saved investigations. Add a completed run from Analysis to begin.';
  el('investigation-delete-confirm').hidden=true;paint();
 }
 async function refresh(){
  if(!allowed())return;if(refreshing)return refreshing;const ticket=generation;
  const task=(async()=>{const result=await accountRequest('/api/investigations','GET') as InvestigationSummary[];if(ticket!==generation)return;items=result;loaded=true;if(!items.some(item=>item.id===selectedId))selectedId='';drawList()})();
  refreshing=task;try{await task}finally{if(ticket===generation)refreshing=undefined}
 }
 async function read(id:string){
  if(!allowed())throw new Error('Sign in to open private investigations.');const ticket=generation;
  const result=await accountRequest(`/api/investigations/${encodeURIComponent(id)}`,'GET') as InvestigationSummary&{document:Investigation};
  if(ticket!==generation)throw new Error('Your account session changed. Open the investigation again after signing in.');
  const {document:stored,...summary}=result,document=parseInvestigation(JSON.stringify(stored));if(document.id!==id)throw new Error('Saved investigation identifier does not match.');
  items=items.some(item=>item.id===id)?items.map(item=>item.id===id?summary:item):[summary,...items];selectedId=id;
  owners.set(document,owner!);bindings.set(document,{id,revision:result.revision,owner:owner!,version:0});return document;
 }
 async function save(copy=false){
  if(!allowed())throw new Error('Sign in to save investigations.');const ticket=generation,account=owner!;
  let document=options.current();
  if(copy){document=structuredClone(document);document.id=identifier();document.title=document.title.slice(0,193)+' (copy)';document.created_at=document.updated_at=new Date().toISOString()}
  const submitted=JSON.stringify(document),version=versions.get(document)??0;parseInvestigation(submitted);const binding=copy?undefined:bindings.get(document);
  const result=await accountRequest(binding?`/api/investigations/${encodeURIComponent(binding.id)}`:'/api/investigations',binding?'PUT':'POST',JSON.parse(submitted),binding?{'If-Match':`"${binding.revision}"`}:{} ) as InvestigationSummary;
  if(ticket!==generation)throw new Error('Your account session changed. Sign in to reopen saved work.');
  owners.set(document,account);bindings.set(document,{id:result.id,revision:result.revision,owner:account,version});selectedId=result.id;
  if(copy)await options.open(document);
  if(ticket!==generation)return;await refresh();paint();options.status('Saved privately to your account. JSON export is still available.');
 }
 function reset(){
  generation++;items=[];loaded=false;refreshing=undefined;selectedId='';
  const privateDocuments=new Set(owners.keys());bindings.clear();owners.clear();versions.clear();options.remove(privateDocuments);
  el<HTMLInputElement>('investigation-library-search').value='';drawList();options.status('Account workspace changed. Private work can be reopened after signing in.');
 }
 document.addEventListener('apsis:identity',()=>{const next=currentAccount()?.id??null;if(next!==owner){owner=next;reset()}paint()});
 document.addEventListener('apsis:session-expired',()=>{owner=null;reset()});
 const refreshVisible=()=>{if(location.hash.split('/')[0]==='#investigations'&&allowed()&&!loaded)void refresh().catch(error=>options.status(error instanceof Error?error.message:'Could not load saved investigations.'))};
 document.addEventListener('apsis:view',refreshVisible);document.addEventListener('apsis:identity',refreshVisible);
 el('investigation-save').onclick=()=>void options.busy(()=>save());el('investigation-save-copy').onclick=()=>void options.busy(()=>save(true));
 el('investigation-library-refresh').onclick=()=>void options.busy(refresh);el('investigation-library-search').oninput=drawList;
 el('investigation-saved-delete').onclick=()=>{const row=selected();if(!row)return;el('investigation-delete-description').textContent=`Delete “${row.title}” from your account? Its open draft stays in this tab until you leave or sign out.`;el('investigation-delete-confirm').hidden=false};
 el('investigation-delete-no').onclick=()=>{el('investigation-delete-confirm').hidden=true};
 el('investigation-delete-yes').onclick=()=>void options.busy(async()=>{
  if(!allowed())return;const row=selected();if(!row)return;const ticket=generation;
  await accountRequest(`/api/investigations/${encodeURIComponent(row.id)}`,'DELETE',{}, {'If-Match':`"${row.revision}"`});if(ticket!==generation)return;
  for(const [document,binding] of bindings)if(binding.id===row.id)bindings.delete(document);
  await refresh();paint();options.status('Deleted the saved investigation. Open drafts remain available in this tab.');
 });
 drawList();refreshVisible();
 return {paint,changed,isDirty,refresh,read,save,allowed,ticket:()=>generation,summaries:()=>items,binding:(document:Investigation)=>bindings.get(document),forget(document:Investigation){bindings.delete(document);owners.delete(document);versions.delete(document)},detach(document:Investigation){bindings.delete(document)}};
}
