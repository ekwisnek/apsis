import {ANALYSIS_TOOLS} from './analysis-tools';
import type {AnalysisTool} from './analysis-tools';
export type {AnalysisTool} from './analysis-tools';
export type View='explore'|'analysis';
export function setupWorkspace(onView:(view:View)=>void){
 const tools:AnalysisTool[]=ANALYSIS_TOOLS.map(t=>t.id);
 let current:View|undefined,tool:AnalysisTool='history';
 const scrollPositions=new Map<string,number>();
 const stateKey=(view:View,name:AnalysisTool)=>view==='explore'?view:`analysis/${name}`;
 function apply(){
  const parts=location.hash.slice(1).split('/');const next:View=parts[0]==='analysis'?'analysis':'explore';
  const nextTool=next==='analysis'?(tools.includes(parts[1] as AnalysisTool)?parts[1] as AnalysisTool:'history'):tool;
  const changed=next!==current||nextTool!==tool;
  const active=document.activeElement,previous=current&&document.getElementById(`${current}-view`);
  if(changed&&current)scrollPositions.set(stateKey(current,tool),window.scrollY);
  current=next;tool=nextTool;
  for(const view of ['explore','analysis'] as const){const active=view===current;document.getElementById(`${view}-view`)!.hidden=!active;const tab=document.getElementById(`${view}-tab`)!;tab.setAttribute('aria-selected',String(active));tab.tabIndex=active?0:-1}
  for(const name of tools){const active=name===tool;document.getElementById(`workspace-${name}`)!.hidden=!active;const button=document.querySelector<HTMLElement>(`[data-tool="${name}"]`)!;if(active){button.setAttribute('aria-current','page');const group=button.closest('details');if(group)group.open=true}else button.removeAttribute('aria-current')}
  (document.getElementById('analysis-tool-picker') as HTMLSelectElement).value=tool;
  if(changed){if(active&&previous?.contains(active))document.getElementById(`${current}-tab`)!.focus({preventScroll:true});const key=stateKey(current,tool);requestAnimationFrame(()=>{if(stateKey(current!,tool)===key)window.scrollTo({top:scrollPositions.get(key)??0,behavior:'instant'})});onView(current);document.dispatchEvent(new CustomEvent('apsis:view',{detail:{view:current,tool}}))}
 }
 function navigate(view:View,nextTool:AnalysisTool=tool){const hash=view==='analysis'?`#analysis/${nextTool}`:'#explore';if(location.hash!==hash)location.hash=hash;apply()}
 for(const view of ['explore','analysis'] as const)document.getElementById(`${view}-tab`)!.addEventListener('click',()=>navigate(view));
 document.querySelectorAll<HTMLElement>('[data-tool]').forEach(button=>button.addEventListener('click',()=>navigate('analysis',button.dataset.tool as AnalysisTool)));
 document.querySelector('.workspace-tabs')!.addEventListener('keydown',event=>{const e=event as KeyboardEvent;if(!['ArrowLeft','ArrowRight','Home','End'].includes(e.key))return;e.preventDefault();const target=e.key==='Home'?'explore':e.key==='End'?'analysis':current==='explore'?'analysis':'explore';navigate(target);document.getElementById(`${target}-tab`)!.focus()});
 document.getElementById('analysis-tool-picker')!.addEventListener('change',event=>navigate('analysis',(event.target as HTMLSelectElement).value as AnalysisTool));
 window.addEventListener('hashchange',apply);apply();
 return {navigate,get view(){return current!},get tool(){return tool}};
}
