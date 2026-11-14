import {findPasses} from './passes';
import type {PassRequest,Pass} from './passes';
self.onmessage=async({data}:MessageEvent<PassRequest>)=>{
 const results:Pass[]=[];let failed=0,total=0;
 for(let i=0;i<data.records.length;i++){
  const result=findPasses(data.records[i],data.place,data.start,data.hours,data.minimum);if(result.failed)failed++;
  total+=result.passes.length;results.push(...result.passes);results.sort((a,b)=>a.start-b.start||a.id-b.id);results.length=Math.min(results.length,200);
  if(i%10===0){self.postMessage({type:'progress',done:i+1,count:data.records.length});await new Promise(resolve=>setTimeout(resolve,0))}
 }
 self.postMessage({type:'result',passes:results,failed,total,count:data.records.length,start:data.start});
};
