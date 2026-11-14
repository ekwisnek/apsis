import {json2satrec,propagate,gstime,eciToEcf,ecfToLookAngles,eciToGeodetic} from 'satellite.js';
import type {CatalogRecord} from './types';
export interface Place {latitude:number;longitude:number;elevation:number}
export interface Pass {id:number;name:string;start:number;end:number;peak:number;maxElevation:number;epoch:string;openStart:boolean;openEnd:boolean;track:number[][]}
export interface PassRequest {records:CatalogRecord[];place:Place;start:number;hours:number;minimum:number}
export function findPasses(record:CatalogRecord,place:Place,start:number,hours:number,minimum:number):{passes:Pass[];failed:boolean}{
 const passes:Pass[]=[];let failed=false;
 try{
  const rec=json2satrec(record.omm as Parameters<typeof json2satrec>[0]);const observer={latitude:place.latitude*Math.PI/180,longitude:place.longitude*Math.PI/180,height:place.elevation/1000};
  const elevation=(t:number)=>{const date=new Date(t),p=propagate(rec,date);if(!p?.position||rec.error)throw new Error('Propagation unavailable');return ecfToLookAngles(observer,eciToEcf(p.position,gstime(date))).elevation*180/Math.PI};
  const until=start+hours*3600000,step=30000;let previous=elevation(start),began:number|null=previous>=minimum?start:null,best=previous,peak=start;
  const crossing=(lo:number,hi:number,rising:boolean)=>{for(let k=0;k<12;k++){const mid=(lo+hi)/2;if((elevation(mid)>=minimum)===rising)hi=mid;else lo=mid}return (lo+hi)/2};
  const finish=(end:number,openEnd:boolean)=>{
   if(began===null)return;
   let lo=Math.max(began,peak-step),hi=Math.min(end,peak+step);for(let i=0;i<18;i++){const a=lo+(hi-lo)/3,b=hi-(hi-lo)/3;if(elevation(a)<elevation(b))lo=a;else hi=b}const maximum=(lo+hi)/2;
   const track:number[][]=[];for(let t=began;t<=end;t+=Math.max(1000,(end-began)/90)){const d=new Date(t),p=propagate(rec,d);if(!p?.position||rec.error)throw new Error('Propagation unavailable');const g=eciToGeodetic(p.position,gstime(d));track.push([g.longitude*180/Math.PI,g.latitude*180/Math.PI])}
   passes.push({id:record.id,name:record.omm.OBJECT_NAME,start:began,end,peak:maximum,maxElevation:elevation(maximum),epoch:record.epoch,openStart:began===start,openEnd,track});began=null;
  };
  for(let t=Math.min(start+step,until);t<=until;t=Math.min(t+step,until)){
   const current=elevation(t);
   if(previous<minimum&&current>=minimum){began=crossing(t-step,t,true);best=current;peak=t}
   if(began!==null&&current>best){best=current;peak=t}
   if(previous>=minimum&&current<minimum)finish(crossing(t-step,t,false),false);
   previous=current;if(t===until)break;
  }
  if(began!==null)finish(until,true);
 }catch{failed=true}
 return {passes:failed?[]:passes,failed};
}
