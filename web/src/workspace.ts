import {ANALYSIS_TOOLS} from './analysis-tools';
import {currentAccount} from './accounts';
import type {AnalysisTool} from './analysis-tools';
export type {AnalysisTool} from './analysis-tools';
export type View='explore'|'analysis'|'investigations'|'profile'|'administration';
export function setupWorkspace(onView:(view:View)=>void){
 const tools:AnalysisTool[]=ANALYSIS_TOOLS.map(t=>t.id),views:View[]=['explore','analysis','investigations','profile','administration'];
 const tabViews=['explore','analysis','investigations'] as const;
 let current:View|undefined,tool:AnalysisTool='history',sessionDenied=false;
 const scrollPositions=new Map<string,number>();
 const stateKey=(view:View,name:AnalysisTool)=>view==='analysis'?`analysis/${name}`:view;
 function apply(){
  const account=currentAccount();
  document.getElementById('investigations-tab')!.hidden=sessionDenied||!account||account.must_change_password;
  const parts=location.hash.slice(1).split('/');const next:View=views.includes(parts[0] as View)?parts[0] as View:'explore';
  const nextTool=next==='analysis'?(tools.includes(parts[1] as AnalysisTool)?parts[1] as AnalysisTool:'history'):tool;
  const changed=next!==current||nextTool!==tool;
  const active=document.activeElement,previous=current&&document.getElementById(`${current}-view`);
  if(changed&&current)scrollPositions.set(stateKey(current,tool),window.scrollY);
  current=next;tool=nextTool;
  for(const view of views)document.getElementById(`${view}-view`)!.hidden=view!==current;
  const visibleSelection=tabViews.some(view=>view===current&&!document.getElementById(`${view}-tab`)!.hidden);
  for(const view of tabViews){const tab=document.getElementById(`${view}-tab`)!;const selected=view===current&&!tab.hidden;tab.setAttribute('aria-selected',String(selected));tab.tabIndex=selected||(!visibleSelection&&view==='explore')?0:-1}
  for(const name of tools){const active=name===tool;document.getElementById(`workspace-${name}`)!.hidden=!active;const button=document.querySelector<HTMLElement>(`[data-tool="${name}"]`)!;if(active)button.setAttribute('aria-current','page');else button.removeAttribute('aria-current')}
  (document.getElementById('analysis-tool-picker') as HTMLSelectElement).value=tool;
  if(changed){
   if(active&&previous?.contains(active)){const target=document.getElementById(current==='profile'?'account-button':`${current}-tab`);if(target&&!target.hidden)target.focus({preventScroll:true});else document.getElementById('account-button')?.focus({preventScroll:true})}
   const key=stateKey(current,tool);requestAnimationFrame(()=>{if(stateKey(current!,tool)===key)window.scrollTo({top:scrollPositions.get(key)??0,behavior:'instant'})});
   onView(current);document.dispatchEvent(new CustomEvent('apsis:view',{detail:{view:current,tool}}));
  }
 }
 function navigate(view:View,nextTool:AnalysisTool=tool){const hash=view==='analysis'?`#analysis/${nextTool}`:`#${view}`;if(location.hash!==hash)location.hash=hash;apply()}
 for(const view of tabViews)document.getElementById(`${view}-tab`)!.addEventListener('click',()=>navigate(view));
 document.querySelectorAll<HTMLElement>('[data-tool]').forEach(button=>button.addEventListener('click',()=>navigate('analysis',button.dataset.tool as AnalysisTool)));
 document.querySelector('.workspace-tabs')!.addEventListener('keydown',event=>{
  const e=event as KeyboardEvent;if(!['ArrowLeft','ArrowRight','Home','End'].includes(e.key))return;e.preventDefault();
  const visible=tabViews.filter(view=>!document.getElementById(`${view}-tab`)!.hidden);
  const index=Math.max(0,visible.findIndex(view=>document.activeElement?.id===`${view}-tab`));
  const next=e.key==='Home'?0:e.key==='End'?visible.length-1:(index+(e.key==='ArrowRight'?1:-1)+visible.length)%visible.length;
  navigate(visible[next]);document.getElementById(`${visible[next]}-tab`)!.focus();
 });
 document.getElementById('analysis-tool-picker')!.addEventListener('change',event=>navigate('analysis',(event.target as HTMLSelectElement).value as AnalysisTool));
 document.addEventListener('apsis:identity',()=>{sessionDenied=false;apply()});
 document.addEventListener('apsis:session-expired',()=>{sessionDenied=true;apply()});
 window.addEventListener('hashchange',apply);apply();
 return {navigate,get view(){return current!},get tool(){return tool}};
}
