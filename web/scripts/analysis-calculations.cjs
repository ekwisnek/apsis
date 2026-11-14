// Run after npm ci: node scripts/analysis-calculations.cjs
const path=require('node:path');
const web=path.resolve(__dirname,'..');
const fs=require('node:fs'),ts=require(path.join(web,'node_modules/typescript')),assert=require('node:assert/strict');
const Module=require('node:module');
function load(name){const mod=new Module(web+'/src/'+name+'.cjs');mod.filename=web+'/src/'+name+'.cjs';mod.paths=Module._nodeModulePaths(web+'/src');mod._compile(ts.transpileModule(fs.readFileSync(web+'/src/'+name+'.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,mod.filename);return mod.exports}
const {findPasses}=load('passes'),{orbitalMetric,uniqueHistory}=load('history');const sat=require(path.join(web,'node_modules/satellite.js'));
const omm={OBJECT_NAME:'TEST',NORAD_CAT_ID:25544,EPOCH:'2026-11-13T18:04:46.804800Z',MEAN_MOTION:15.5,ECCENTRICITY:0.0004,INCLINATION:51.6,RA_OF_ASC_NODE:100,ARG_OF_PERICENTER:30,MEAN_ANOMALY:60,BSTAR:0.0001,MEAN_MOTION_DOT:0.00001,MEAN_MOTION_DDOT:0};
const record={id:25544,epoch:omm.EPOCH,omm};const start=Date.parse(omm.EPOCH);const rec=sat.json2satrec(omm),p=sat.propagate(rec,new Date(start)).position,g=sat.eciToGeodetic(p,sat.gstime(new Date(start)));
const place={latitude:g.latitude*180/Math.PI,longitude:g.longitude*180/Math.PI,elevation:0};
const result=findPasses(record,place,start,24,10);assert(!result.failed);assert(result.passes.length>2);assert(result.passes[0].openStart);assert(result.passes[0].maxElevation>85);
const elev=t=>{const d=new Date(t);return sat.ecfToLookAngles({latitude:g.latitude,longitude:g.longitude,height:0},sat.eciToEcf(sat.propagate(rec,d).position,sat.gstime(d))).elevation*180/Math.PI};
for(const pass of result.passes){assert(pass.start>=start&&pass.end<=start+86400000);assert(pass.peak>=pass.start&&pass.peak<=pass.end);assert(pass.track.length>0);if(!pass.openStart)assert(Math.abs(elev(pass.start)-10)<0.02);if(!pass.openEnd)assert(Math.abs(elev(pass.end)-10)<0.02);assert(Math.abs(pass.maxElevation-elev(pass.peak))<0.01)}
const shorter=findPasses(record,place,start,1,10);assert(!shorter.failed&&shorter.passes.length>0);
assert(findPasses({...record,omm:{...omm,MEAN_MOTION:0}},place,start,1,10).failed);
assert(Math.abs(orbitalMetric({omm},'period')-92.9032)<0.001);assert(orbitalMetric({omm},'apogee')>orbitalMetric({omm},'perigee'));assert.equal(orbitalMetric({omm},'inclination'),51.6);
console.log('PASS: pass crossings, peaks, clipped windows, ground tracks, unavailable propagation and orbital metrics',result.passes.length);

const timeline=uniqueHistory([{element_id:2,epoch:'2026-11-14',omm},{element_id:1,epoch:'2026-11-13',omm},{element_id:2,epoch:'2026-11-14',omm},{element_id:3,epoch:'2026-11-14',omm}]);assert.deepEqual(timeline.map(h=>h.element_id),[1,2,3]);console.log('PASS: deduplicated source observations and retained same-epoch revisions');
