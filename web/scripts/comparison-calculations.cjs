const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const web=path.resolve(__dirname,'..'),ts=require(path.join(web,'node_modules/typescript'));
require.extensions['.ts']=(module,filename)=>module._compile(ts.transpileModule(fs.readFileSync(filename,'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,filename);
const {compareRuns,PREVIEW_LIMIT}=require(path.join(web,'src/run-comparison.ts'));
const {ENGINES}=require(path.join(web,'src/investigation.ts'));
const date='2026-11-13T18:04:46.804800Z',hash='a'.repeat(64),otherHash='b'.repeat(64);
const omm={OBJECT_NAME:'TEST',NORAD_CAT_ID:25544,EPOCH:date,MEAN_MOTION:15.5,ECCENTRICITY:0.0004,INCLINATION:51.6,RA_OF_ASC_NODE:100,ARG_OF_PERICENTER:30,MEAN_ANOMALY:60,BSTAR:0.0001,MEAN_MOTION_DOT:0.00001,MEAN_MOTION_DDOT:0};
const ref={source:'Public GP',filename:'fixture.ndjson',sha256:hash,imported_at:date},record={id:25544,element_id:1,element_sha256:hash,epoch:date,omm,types:['Payload'],facets:{},sources:[ref],imported_at:date};
const h={element_id:1,element_sha256:hash,epoch:date,omm,...ref};
const history={id:'a',mode:'captured',snapshot:{tool:'history',engine:ENGINES.history,started_at:date,completed_at:date,inputs:{object_id:25544,metric:'perigee',from:'',to:'',selected_element_sha256:hash},evidence:{object:record,history:[h]}}};
let a=structuredClone(history),b=structuredClone(history);b.id='b';const frozen=JSON.stringify([a,b]);let result=compareRuns(a,b);assert.deepEqual(result.reasons,[]);assert(result.metrics.filter(m=>m.delta!==null).every(m=>m.delta===0));assert(result.evidence.every(s=>s.counts.changed+s.counts['only-a']+s.counts['only-b']===0));assert.equal(JSON.stringify([a,b]),frozen);
// Evidence content changes cannot hide behind a copied source/element hash.
b.snapshot.evidence.history[0].omm.MEAN_MOTION=15.6;result=compareRuns(a,b);assert.equal(result.evidence[0].counts.changed,1);assert.notEqual(result.metrics.find(m=>m.key==='selected-metric').delta,0);
// Instance-local element IDs and property order are not portable evidence identity.
b=structuredClone(a);b.snapshot.evidence.object.element_id=999;b.snapshot.evidence.history[0].element_id=999;b.snapshot.evidence.history[0].omm=Object.fromEntries(Object.entries(omm).reverse());result=compareRuns(a,b);assert.equal(result.evidence[0].counts.same,1);assert.equal(result.evidence[0].counts.changed,0);
b.snapshot.inputs.metric='period';result=compareRuns(a,b);assert(result.reasons.some(r=>r.includes('metrics')));assert(result.metrics.every(m=>m.delta===null));
b=structuredClone(a);b.snapshot.engine='archived';assert(compareRuns(a,b).metrics.every(m=>m.delta===null));a.snapshot.engine='archived';assert(compareRuns(a,b).metrics.every(m=>m.delta===null));a=structuredClone(history);
b=structuredClone(a);b.snapshot.inputs.from='2026-11-01';assert(compareRuns(a,b).reasons.some(r=>r.includes('time windows')));
b=structuredClone(a);b.snapshot.inputs.object_id=999;b.snapshot.evidence.object.id=999;assert(compareRuns(a,b).metrics.every(m=>m.delta===null));
const point={id:25544,name:'TEST',epoch:date,start:Date.parse(date),end:Date.parse(date)+60000,peak:Date.parse(date)+30000,maxElevation:30,openStart:false,openEnd:false,track:[[0,0],[1,1]]};
const pass={id:'pass-a',mode:'captured',snapshot:{tool:'passes',engine:ENGINES.passes,started_at:date,completed_at:date,inputs:{scope:{mode:'objects',object_ids:[25544]},place:{latitude:0,longitude:0,elevation:0},start:Date.parse(date),hours:1,minimum:10,stale_hours:72},evidence:{records:[record]},output:{passes:[point,structuredClone(point)],total:5,count:1,failed:0}}};
a=structuredClone(pass);b=structuredClone(pass);b.snapshot.output.passes.pop();b.snapshot.output.total=4;result=compareRuns(a,b);assert.equal(result.results[0].counts['only-a'],1);assert.equal(result.results[0].counts.same,1);assert.equal(result.results[0].omittedA,3);assert.equal(result.results[0].omittedB,3);assert.equal(result.metrics.find(m=>m.key==='total').delta,-1);
b=structuredClone(a);b.snapshot.output.passes[0].track[1][0]+=0.00000001;result=compareRuns(a,b);assert.equal(result.results[0].counts['only-a'],1);assert.equal(result.results[0].counts['only-b'],1);
b=structuredClone(a);b.snapshot.inputs.minimum=20;assert.deepEqual(compareRuns(a,b).reasons,[]);assert(compareRuns(a,b).notes.some(n=>n.includes('Inputs differ')));
b.snapshot.inputs.place.longitude=1;assert(compareRuns(a,b).reasons.some(n=>n.includes('places')));b=structuredClone(a);b.snapshot.evidence.records=[];assert(compareRuns(a,b).reasons.some(n=>n.includes('scopes')));
// Provider payloads and fact contents are compared independently of claimed hashes.
const inputs={scope:{mode:'objects',object_ids:[25544]},primary_id:25544,start:Date.parse(date),hours:1,from:'',to:'',group_by:'owner'};
const ssa={id:'ssa',mode:'captured',snapshot:{tool:'weather',engine:ENGINES.weather,started_at:date,completed_at:date,inputs,evidence:{records:[record],history:[h],enrichment:[],imports:[{kind:'weather',filename:'weather.json',sha256:hash,data:[{observed_at:date,kp:3}]}]},output:{title:'Weather',columns:[{key:'kp',label:'Kp'}],rows:[{kp:3}],total:1,failed:0,summary:{maximum_kp:3,object_id:25544,unavailable:null}}}};
a=structuredClone(ssa);b=structuredClone(ssa);b.snapshot.evidence.imports[0].data[0].kp=4;b.snapshot.output.summary.maximum_kp=4;result=compareRuns(a,b);assert.equal(result.evidence[4].counts.changed,1);assert.equal(result.metrics.find(m=>m.key==='summary.maximum_kp').delta,1);assert.equal(result.metrics.find(m=>m.key==='summary.object_id').delta,null);assert.equal(result.metrics.find(m=>m.key==='summary.unavailable').delta,null);
b.snapshot.output.columns[0].label='Other units';assert(compareRuns(a,b).metrics.every(m=>m.delta===null));
a=structuredClone(ssa);b=structuredClone(ssa);b.snapshot.evidence.imports[0].sha256=otherHash;result=compareRuns(a,b);assert.equal(result.evidence[1].counts['only-a'],1);assert.equal(result.evidence[1].counts['only-b'],1);
// All counts remain complete when previews are bounded.
a=structuredClone(pass);b=structuredClone(pass);a.snapshot.output.passes=Array.from({length:130},(_,i)=>({...point,start:point.start+i}));b.snapshot.output.passes=[];a.snapshot.output.total=130;b.snapshot.output.total=0;result=compareRuns(a,b);assert.equal(result.results[0].counts['only-a'],130);assert.equal(result.results[0].rows.length,PREVIEW_LIMIT);
result=compareRuns(history,pass);assert.equal(result.results.length,0);assert(result.metrics.every(m=>m.delta===null));
console.log('PASS frozen comparisons: exact evidence content, portable identities, compatible metrics, missing values, duplicate rows, tracks, truncated output, bounded previews and unchanged originals');

const {SSA_TOOLS}=require(path.join(web,'src/analysis-tools.ts'));
for(const tool of SSA_TOOLS){const run=structuredClone(ssa);run.snapshot.tool=tool;run.snapshot.engine=ENGINES[tool];const result=compareRuns(run,structuredClone(run));assert.deepEqual(result.reasons,[],tool);assert(result.metrics.filter(m=>m.delta!==null).every(m=>m.delta===0),tool)}
a=structuredClone(ssa);a.snapshot.output.tables=[{title:'Subset without total',columns:[],rows:[]}];assert.equal(compareRuns(a,a).results[1].omittedA,null);
a=structuredClone(history);a.snapshot.evidence.object.omm.EXTRA=Infinity;assert.throws(()=>compareRuns(a,a),/non-finite/);

a=structuredClone(ssa);b=structuredClone(ssa);a.snapshot.tool=b.snapshot.tool='fleets';b.snapshot.inputs.primary_id=999;assert.deepEqual(compareRuns(a,b).reasons,[]);a.snapshot.output.summary.NORAD_CAT_ID=25544;b.snapshot.output.summary.NORAD_CAT_ID=999;assert.equal(compareRuns(a,b).metrics.find(m=>m.key==='summary.NORAD_CAT_ID').delta,null);
