import type {OMM} from './types';
// Exclusive display categories, derived from mean elements, not mission intent.
// HEO means highly elliptical here; GEO includes near-circular inclined
// geosynchronous orbits and is not a claim of geostationary operation.
export const orbitClasses={
 LEO:{label:'Low Earth orbit',color:'#71d6d0'},
 MEO:{label:'Medium Earth orbit',color:'#79aaff'},
 GEO:{label:'Near-circular geosynchronous',color:'#e6b566'},
 HEO:{label:'Highly elliptical orbit',color:'#df8cce'},
 Other:{label:'Other / crossing / high orbit',color:'#b2c978'},
 Unknown:{label:'Unclassified elements',color:'#a2abb8'},
} as const;
export type OrbitClass=keyof typeof orbitClasses;
export const orbitKeys=Object.keys(orbitClasses) as OrbitClass[];
export function orbitClass(o:OMM):OrbitClass {
 const n=Number(o.MEAN_MOTION),e=Number(o.ECCENTRICITY),i=Number(o.INCLINATION);
 if(!Number.isFinite(n)||n<=0||!Number.isFinite(e)||e<0||e>=1||!Number.isFinite(i)||i<0||i>180)return 'Unknown';
 const a=Math.cbrt(398600.8/Math.pow(n*2*Math.PI/86400,2)),perigee=a*(1-e)-6378.135,apogee=a*(1+e)-6378.135;
 if(!Number.isFinite(a)||perigee<0)return 'Unknown';
 if(e>=0.25)return 'HEO';
 if(Math.abs(1440/n-1436.068)<=15&&e<0.01)return 'GEO';
 if(apogee<=2000)return 'LEO';
 if(perigee>=2000&&apogee<35786)return 'MEO';
 return 'Other';
}
