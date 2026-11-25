import {json2satrec, propagate, gstime, eciToEcf} from 'satellite.js';
import type {SatRec} from 'satellite.js';
import type {OMM, WorkerRequest, Positions} from './types';

const worker = self as unknown as {onmessage:((event:MessageEvent<WorkerRequest>)=>void)|null;postMessage:(value:Positions,transfer:Transferable[])=>void};
let elements: (OMM | undefined)[] = [];
let records: (SatRec | null | undefined)[] = [];
const overrides = new Map<number, SatRec | null>();

function initialize(omm: OMM) {
 try {
  return json2satrec(omm as Parameters<typeof json2satrec>[0]);
 } catch {
  return null;
 }
}

worker.onmessage = ({data}) => {
 if (data.type === 'override') {
  if (data.record === null) overrides.delete(data.index);
  else overrides.set(data.index, initialize(data.record.omm));
  return;
 }
 if (data.type === 'init') {
  overrides.clear();
  elements = data.elements;
  records = new Array(elements.length);
  return;
 }
 const {start, end} = data.range ?? {start: 0, end: elements.length};
 const date = new Date(data.time), gmst = gstime(date);
 const positions = new Float64Array((end - start) * 3);
 positions.fill(NaN);
 const errors = new Uint8Array(end - start);
 for (let index = start; index < end; index++) {
  const omm = elements[index];
  if (omm) {
   records[index] = initialize(omm);
   elements[index] = undefined;
  }
  const rec = overrides.has(index) ? overrides.get(index) : records[index];
  const offset = index - start;
  try {
   if (!rec) throw new Error('invalid elements');
   const result = propagate(rec, date);
   if (!result?.position || rec.error) throw new Error('propagation failed');
   const {x, y, z} = eciToEcf(result.position, gmst);
   if (!Number.isFinite(x) || !Number.isFinite(y) || !Number.isFinite(z)) throw new Error('invalid position');
   positions[offset * 3] = x * 1000;
   positions[offset * 3 + 1] = y * 1000;
   positions[offset * 3 + 2] = z * 1000;
  } catch {
   errors[offset] = rec?.error || 255;
  }
 }
 worker.postMessage({type:'positions', positions, errors, start, time:data.time, version:data.version}, [positions.buffer, errors.buffer]);
};
