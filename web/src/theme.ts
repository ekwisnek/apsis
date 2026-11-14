type Theme='light'|'dark';
const key='apsis.theme',system=window.matchMedia('(prefers-color-scheme: light)');
function stored():Theme|null {try{const value=localStorage.getItem(key);return value==='light'||value==='dark'?value:null}catch{return null}}
let preference=stored();
function apply(theme:Theme){
 document.documentElement.dataset.theme=theme;
 document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')?.setAttribute('content',theme==='light'?'#f5f7fa':'#080e18');
 const button=document.getElementById('theme-toggle');if(button){const label=`Switch to ${theme==='light'?'dark':'light'} mode`;button.setAttribute('aria-label',label);button.setAttribute('title',label)}
}
const preferred=()=>preference??(system.matches?'light':'dark');
apply(preferred());
document.getElementById('theme-toggle')?.addEventListener('click',()=>{preference=document.documentElement.dataset.theme==='light'?'dark':'light';try{localStorage.setItem(key,preference)}catch{}apply(preference)});
system.addEventListener('change',()=>{if(!preference)apply(preferred())});
window.addEventListener('storage',event=>{if(event.key===key||event.key===null){preference=stored();apply(preferred())}});
