import type {CatalogRecord,Settings} from './types';
export type Freshness='fresh'|'aging'|'stale'|'future'|'unknown';
export function freshness(epoch:string,now:number,settings:Settings):Freshness {
 const hours=(now-Date.parse(epoch))/3600000;
 if(!Number.isFinite(hours))return 'unknown';
 if(hours<0)return 'future';if(hours<=settings.fresh_hours)return 'fresh';if(hours<=settings.stale_hours)return 'aging';return 'stale';
}
export function ageText(epoch:string,now:number):string {
 const hours=(now-Date.parse(epoch))/3600000;
 if(!Number.isFinite(hours))return 'Unknown';
 const amount=Math.abs(hours),value=amount<48?`${amount.toFixed(1)} hours`:`${(amount/24).toFixed(1)} days`;
 return hours<0?`${value} in future`:value;
}
export function matches(record:CatalogRecord,type:string,age:string,now:number,settings:Settings,facets:Record<string,string>={}):boolean {
 const types=record.types?.length?record.types:['Unknown'];
 return (!type||types.includes(type))&&(!age||freshness(record.epoch,now,settings)===age)&&Object.entries(facets).every(([field,value])=>!value||(value==='__unknown__'?!(record.facets?.[field]?.length):record.facets?.[field]?.includes(value)));
}
export function propagationMessage(code:number):string {
 return ({0:'Position available',1:'Eccentricity is outside the propagation model’s range.',2:'Mean motion is outside the propagation model’s range.',3:'Perturbed eccentricity is outside the model’s range.',4:'The orbital geometry cannot be propagated.',6:'The propagation model reports a decayed orbit.',255:'The elements could not produce a valid position.'} as Record<number,string>)[code]||'The propagation model could not calculate a position.';
}
