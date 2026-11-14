import {json2satrec, propagate, gstime, eciToEcf} from 'satellite.js';
import type {SatRec} from 'satellite.js';
import type {WorkerRequest, Positions} from './types';
const worker = self as unknown as {onmessage:((event:MessageEvent<WorkerRequest>)=>void)|null;postMessage:(value:Positions,transfer:Transferable[])=>void};
let records: (SatRec|null)[] = [];
const overrides=new Map<number,SatRec|null>();
worker.onmessage = ({data}) => {
 if(data.type==='override'){if(data.record===null)overrides.delete(data.index);else{try{overrides.set(data.index,json2satrec(data.record.omm as Parameters<typeof json2satrec>[0]))}catch{overrides.set(data.index,null)}};return}
 if(data.type==='init') {
 overrides.clear();
  records=data.records.map(r=>{try{return json2satrec(r.omm as Parameters<typeof json2satrec>[0])}catch{return null}});
  return;
 }
 const date=new Date(data.time), gmst=gstime(date);
 const positions=new Float64Array(records.length*3);positions.fill(NaN);let failed=0;
 const errors=new Uint8Array(records.length);
 records.forEach((base,i)=>{
 const rec=overrides.has(i)?overrides.get(i):base;
  try {
   if(!rec)throw new Error('invalid elements');
   const result=propagate(rec,date);
   if(!result || !result.position || rec.error)throw new Error('propagation failed');
   const p=eciToEcf(result.position,gmst);
   if(![p.x,p.y,p.z].every(Number.isFinite))throw new Error('invalid position');
   positions.set([p.x*1000,p.y*1000,p.z*1000],i*3);
  } catch {failed++;errors[i]=rec?.error||255}
 });
 worker.postMessage({type:'positions',positions,errors,time:data.time,version:data.version,failed},[positions.buffer,errors.buffer]);
};
