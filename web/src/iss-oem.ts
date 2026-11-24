import {Cartesian3, JulianDate, Matrix3, TimeInterval, Transforms} from '@cesium/engine';
import {json2satrec, propagate} from 'satellite.js';
import type {SSAImport, SupGPSolution} from './ssa-types';
import type {CatalogRecord, OMM} from './types';

interface Sample {
 epoch: string;
 issued_at: string;
 position_km: [number, number, number];
}
interface OEMSnapshot {
 data: Sample[];
 sha256: string;
}
interface Comparison {
 label: string;
 omm: OMM;
}

const issID = 25544;
const orbitWindow = 90 * 60_000;
const designatorMatches = (omm: OMM) => omm.NORAD_CAT_ID === issID &&
 (!omm.OBJECT_ID || omm.OBJECT_ID.replaceAll('-', '') === '1998067A');

function supportedWindow(omm: OMM, start: number, stop: number) {
 if (!designatorMatches(omm) || omm.EPHEMERIS_TYPE !== undefined && ![0, 2].includes(Number(omm.EPHEMERIS_TYPE))) return false;
 for (const [key, expected] of Object.entries({CENTER_NAME:'EARTH', REF_FRAME:'TEME', TIME_SYSTEM:'UTC', MEAN_ELEMENT_THEORY:'SGP4'})) {
  if (omm[key] !== undefined && omm[key] !== expected) return false;
 }
 const within = (key: string, test: (value: number) => boolean) => {
  const value = omm[key];
  return value === undefined || value === null || value === '' || typeof value === 'string' && test(Date.parse(value));
 };
 return within('VALID_FROM', value => value <= start) && within('VALID_TO', value => value >= stop) &&
  within('MANEUVER_TIME', value => stop < value || start >= value);
}

export async function compareISSOEM(record: CatalogRecord, snapshot: OEMSnapshot, candidates: SupGPSolution[]) {
 if (!designatorMatches(record.omm)) throw new Error('The current GP set does not match the ISS identity.');
 const gpEpoch = Date.parse(record.epoch);
 const first = Date.parse(snapshot.data[0]?.epoch);
 const last = Date.parse(snapshot.data.at(-1)?.epoch ?? '');
 const start = Math.max(first, Math.min(gpEpoch, last - orbitWindow));
 const samples = snapshot.data.filter(sample => {
  const time = Date.parse(sample.epoch);
  return time >= start && time <= start + orbitWindow;
 });
 if (!Number.isFinite(gpEpoch) || samples.length < 2) throw new Error('The NASA snapshot has too few samples in the comparison window.');
 const startTime = Date.parse(samples[0].epoch);
 const stopTime = Date.parse(samples[samples.length - 1].epoch);
 if (!supportedWindow(record.omm, startTime, stopTime)) throw new Error('The current GP set cannot be used for this comparison window.');
 const solutions: Comparison[] = [{label: 'Current GP', omm: record.omm}];
 const supgp = candidates.filter(s => !/\[PM\]/i.test(s.omm.OBJECT_NAME) && supportedWindow(s.omm, startTime, stopTime))
  .sort((a,b) => Math.abs(Date.parse(a.omm.EPOCH)-startTime) - Math.abs(Date.parse(b.omm.EPOCH)-startTime) || b.solution_id-a.solution_id)[0];
 if (supgp) solutions.push({label: 'Retained ISS SupGP', omm: supgp.omm});
 await Transforms.preloadIcrfFixed(new TimeInterval({
  start: JulianDate.fromDate(new Date(startTime)), stop: JulianDate.fromDate(new Date(stopTime)),
 }));
 const pairs = solutions.map(solution => ({...solution, rec: json2satrec(solution.omm as Parameters<typeof json2satrec>[0]), sum: 0, max: 0, count: 0}));
 for (const sample of samples) {
  const date = new Date(sample.epoch);
  const instant = JulianDate.fromDate(date);
  const inertialToFixed = Transforms.computeIcrfToFixedMatrix(instant);
  if (!inertialToFixed) throw new Error('The frame transformation is unavailable for the NASA sample times.');
  // EME2000 is treated as ICRF; both rotations use the UTC approximation for UT1.
  const nasa = Matrix3.multiplyByVector(inertialToFixed, new Cartesian3(...sample.position_km), new Cartesian3());
  const temeToFixed = Transforms.computeTemeToPseudoFixedMatrix(instant);
  for (const pair of pairs) {
   const state = propagate(pair.rec, date);
   if (!state?.position || pair.rec.error) continue;
   const {x,y,z} = state.position;
   const fixed = Matrix3.multiplyByVector(temeToFixed, new Cartesian3(x,y,z), new Cartesian3());
   const delta = Cartesian3.distance(nasa, fixed);
   if (!Number.isFinite(delta)) continue;
   pair.sum += delta * delta;
   pair.max = Math.max(pair.max, delta);
   pair.count++;
  }
 }
 return {samples, pairs};
}

async function read<T>(url: string): Promise<T> {
 const response = await fetch(url);
 if (!response.ok) throw new Error('Retained trajectory data could not be loaded.');
 return response.json();
}

export function setupISSOEM(container: HTMLElement, record: CatalogRecord) {
 container.innerHTML = `<details class="inspector-disclosure"><summary>NASA ISS trajectory</summary>
 <button class="subtle-button" type="button">Compare with NASA ephemeris</button>
 <div aria-live="polite"></div></details>`;
 const button = container.querySelector('button')!;
 const output = container.querySelector('div')!;
 const paragraph = (value: string) => {
  const p = document.createElement('p');
  p.className = 'hint';
  p.textContent = value;
  output.append(p);
 };
 button.addEventListener('click', async () => {
  button.disabled = true;
  output.textContent = 'Loading retained trajectories…';
  try {
   const [[snapshot], supplemental] = await Promise.all([
    read<OEMSnapshot[]>('/api/iss-oem'),
    read<SSAImport[]>('/api/supgp?object=25544').catch(() => []),
   ]);
   if (!snapshot?.data.length) throw new Error('No NASA ISS ephemeris has been pulled yet.');
   const candidates = supplemental.flatMap(source => source.data as SupGPSolution[]);
   const {samples,pairs} = await compareISSOEM(record, snapshot, candidates);
   if (!pairs[0].count) throw new Error('Current GP propagation failed at all NASA sample times.');
   output.replaceChildren();
   paragraph(`NASA Johnson Space Center · issued ${samples[0].issued_at}`);
   paragraph(`${samples[0].epoch} to ${samples.at(-1)!.epoch} · ${samples.length} published NASA samples`);
   const stats = document.createElement('dl');
   for (const pair of pairs) {
    const term = document.createElement('dt'), description = document.createElement('dd');
    term.textContent = pair.label;
    description.textContent = pair.count
     ? `${Math.sqrt(pair.sum/pair.count).toFixed(3)} km RMS · ${pair.max.toFixed(3)} km sampled max · ${pair.count}/${samples.length} samples · element epoch ${pair.omm.EPOCH}`
     : 'Propagation failed at all sample times.';
    stats.append(term, description);
   }
   output.append(stats);
   if (pairs.length < 2) paragraph('No retained nominal ISS SupGP solution was available for this window.');
   paragraph('3D separation at common epochs using an approximate EME2000 and TEME frame conversion. The values describe trajectory disagreement.');
   const provenance = document.createElement('details');
   const summary = document.createElement('summary'), hash = document.createElement('code');
   summary.textContent = 'NASA snapshot SHA-256';
   hash.textContent = snapshot.sha256;
   provenance.append(summary, hash);
   output.append(provenance);
  } catch (error) {
   output.textContent = error instanceof Error ? error.message : 'ISS trajectory comparison failed.';
  } finally {
   button.disabled = false;
  }
 });
}
