export const REGION_INPUT_HINT = `Paste a GeoJSON Polygon or a Feature containing one.
FeatureCollection? Copy a Polygon feature's geometry (e.g. features[0].geometry).
Or paste a ring of [longitude, latitude] pairs:
[[-77,38],[-75,38],[-75,40],[-77,38]]
Use decimal degrees; repeat the first point to close the ring.`;

// Coordinate input only: no geocoding, network lookup, holes or multipolygons.
export function parseRegion(value:string):number[][] {
 const json=JSON.parse(value),ring=Array.isArray(json)?json:json?.type==='Polygon'&&json.coordinates?.length===1?json.coordinates[0]:json?.type==='Feature'&&json.geometry?.type==='Polygon'&&json.geometry.coordinates?.length===1?json.geometry.coordinates[0]:null;
 if(!Array.isArray(ring)||ring.length<3||ring.length>101||ring.some(p=>!Array.isArray(p)||p.length!==2||!p.every(Number.isFinite)||p[0]<-180||p[0]>180||p[1]<-90||p[1]>90))throw new Error('Use one GeoJSON Polygon exterior ring or longitude/latitude pairs (up to 100 vertices).');
 const result=ring.map(p=>p.slice());if(JSON.stringify(result[0])!==JSON.stringify(result.at(-1))){if(result.length>100)throw new Error('Regions support up to 100 vertices.');result.push(result[0].slice())}
 if(result.length<4||new Set(result.slice(0,-1).map(p=>JSON.stringify(p))).size<3)throw new Error('Choose at least three distinct region vertices.');return result;
}
