// Run after npm ci: node scripts/orbits-calculations.cjs
const path=require('node:path'),fs=require('node:fs'),Module=require('node:module'),assert=require('node:assert/strict');
const web=path.resolve(__dirname,'..'),ts=require(path.join(web,'node_modules/typescript'));
const mod=new Module(path.join(web,'src/orbits.cjs'));mod.filename=path.join(web,'src/orbits.cjs');mod._compile(ts.transpileModule(fs.readFileSync(path.join(web,'src/orbits.ts'),'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS}}).outputText,mod.filename);
const {orbitClass}=mod.exports;
const n=alt=>Math.sqrt(398600.8/Math.pow(alt+6378.135,3))*86400/(2*Math.PI);
const orbit=(MEAN_MOTION,ECCENTRICITY=0,INCLINATION=0)=>({MEAN_MOTION,ECCENTRICITY,INCLINATION});
assert.equal(orbitClass(orbit(n(400),0.001,51.6)),'LEO');
assert.equal(orbitClass(orbit(n(1999.999))),'LEO');assert.equal(orbitClass(orbit(n(2000.001))),'MEO');
assert.equal(orbitClass(orbit(n(20200),0.01,55)),'MEO');
assert.equal(orbitClass(orbit(1440/1436.068,0.001,45)),'GEO');
assert.equal(orbitClass(orbit(1440/(1436.068+14),0.001)),'GEO');assert.equal(orbitClass(orbit(1440/(1436.068+16),0.001)),'Other');
assert.notEqual(orbitClass(orbit(1440/1436.068,0.01)),'GEO');
assert.equal(orbitClass(orbit(n(20000),0.25,63.4)),'HEO');assert.equal(orbitClass(orbit(n(20000),0.2499)),'MEO');
assert.equal(orbitClass(orbit(n(50000))),'Other');assert.equal(orbitClass(orbit(n(2000),0.01)),'Other');
for(const o of [orbit(0),orbit(NaN),orbit(-1),orbit(15,1),orbit(15,-0.1),orbit(15,0,181),orbit(100),orbit(n(400),0.8)])assert.equal(orbitClass(o),'Unknown');
assert.equal(orbitClass({MEAN_MOTION:'15.5',ECCENTRICITY:'0.001',INCLINATION:'51.6'}),'LEO');
console.log('PASS: exclusive orbit classification, altitude/period/eccentricity boundaries, inclined GEO, crossing/high orbits and invalid elements');
