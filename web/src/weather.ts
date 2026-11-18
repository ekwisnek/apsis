import type {SSAInputs,SSAEvidence,SSAResult,SSARow,WeatherSample,WeatherEvent} from './ssa-types';
import {orbitalMetric,uniqueHistory} from './history';

const columns=(items:[string,string][])=>items.map(([key,label])=>({key,label}));
const day=86400000;

/** Version 2 is explicit in captured inputs; legacy runs retain their old method. */
export function historicalWeatherAnalysis(input:SSAInputs,e:SSAEvidence):SSAResult {
 const history=uniqueHistory(e.history.filter(h=>(!input.from||h.epoch.slice(0,10)>=input.from)&&(!input.to||h.epoch.slice(0,10)<=input.to))).sort((a,b)=>Date.parse(a.epoch)-Date.parse(b.epoch)||a.element_id-b.element_id);
 const fallbackStart=history.length?Date.parse(history[0].epoch):input.start-day*30,fallbackEnd=history.length?Date.parse(history.at(-1)!.epoch)+1:input.start+1;
 const from=input.from?Date.parse(input.from):fallbackStart,to=input.to?Date.parse(input.to)+day:fallbackEnd;
 const observations:(WeatherSample & {source:string;hash:string;feed:string})[]=[],bulletins:(WeatherEvent & {source:string;hash:string})[]=[];
 for(const source of e.imports.filter(s=>s.kind==='weather'))for(const raw of source.data as (WeatherSample|WeatherEvent)[]){
  const provenance={source:source.source??source.filename,hash:raw.snapshot_sha256??source.sha256};
  if(raw.value_kind==='bulletin')bulletins.push({...raw,...provenance});else observations.push({...raw,...provenance,feed:source.feed_kind??'import'});
 }
 observations.sort((a,b)=>Date.parse(a.observed_at)-Date.parse(b.observed_at)||a.source.localeCompare(b.source));
 bulletins.sort((a,b)=>Date.parse(a.issued_at)-Date.parse(b.issued_at)||a.product_id.localeCompare(b.product_id));
 const events=bulletins.filter(b=>Date.parse(b.issued_at)>=from&&Date.parse(b.issued_at)<to||b.valid_from!==undefined&&b.valid_to!==undefined&&Date.parse(b.valid_from)<to&&Date.parse(b.valid_to)>=from);
 const samples=observations.filter(s=>Date.parse(s.observed_at)>=from&&Date.parse(s.observed_at)<to);
 const kp=observations.filter(s=>s.kp!==undefined),flux=observations.filter(s=>s.f107_sfu!==undefined);
 // Preserve each source in the time series; the contextual value is an explicit
 // nearest-time selection, preferring definitive GFZ only at an equal distance.
 function nearest(list:typeof observations,time:number,maximum:number){
  let lo=0,hi=list.length;while(lo<hi){const mid=(lo+hi)>>>1;if(Date.parse(list[mid].observed_at)<time)lo=mid+1;else hi=mid}
  let best:typeof list[number]|undefined,bestDistance=Infinity;
  for(let j=lo-1;j>=0&&time-Date.parse(list[j].observed_at)<=maximum;j--)choose(list[j]);
  for(let j=lo;j<list.length&&Date.parse(list[j].observed_at)-time<=maximum;j++)choose(list[j]);
  function choose(s:typeof list[number]){const distance=Math.abs(Date.parse(s.observed_at)-time);if(distance<bestDistance||distance===bestDistance&&(s.quality==='def'&&best?.quality!=='def'||s.quality===best?.quality&&s.source.localeCompare(best?.source??'')<0)){best=s;bestDistance=distance}}
  return best;
 }
 const rows:SSARow[]=history.map(h=>{
  const time=Date.parse(h.epoch),k=nearest(kp,time,3*3600000),f=nearest(flux,time,day);
  const issued=events.filter(b=>b.issued_at.slice(0,10)===h.epoch.slice(0,10));
  const intervals=events.filter(b=>b.category!=='Cancellation'&&b.valid_from!==undefined&&b.valid_to!==undefined&&Date.parse(b.valid_from)<=time&&Date.parse(b.valid_to)>=time);
  const label=(b:typeof events[number])=>`${b.product_id}${b.serial_number?` #${b.serial_number}`:''}`;
  const labels=(items:typeof events)=>items.slice(0,20).map(label).join(', ')+(items.length>20?` (+${items.length-20} more)`: '');
  return {epoch:h.epoch,perigee_km:orbitalMetric(h,'perigee'),apogee_km:orbitalMetric(h,'apogee'),kp:k?.kp??null,kp_time:k?.observed_at??null,kp_quality:k?.quality??'Not supplied',kp_source:k?.source??null,kp_snapshot:k?.hash??null,f107_sfu:f?.f107_sfu??null,f107_time:f?.observed_at??null,f107_source:f?.source??null,f107_snapshot:f?.hash??null,issued_bulletins:labels(issued),declared_intervals:labels(intervals),action_norad:input.primary_id,action_time:time};
 });
 const eventRows:SSARow[]=events.map(b=>({issued_at:b.issued_at,category:b.category,product_id:b.product_id,message_code:b.message_code??null,serial_number:b.serial_number??null,headline:b.headline,valid_from:b.valid_from??null,valid_to:b.valid_to??null,begin_at:b.begin_at??null,threshold_at:b.threshold_at??null,message:b.message,source:b.source,snapshot_sha256:b.hash}));
 const series:SSARow[]=samples.map(s=>({observed_at:s.observed_at,kp:s.kp??null,f107_sfu:s.f107_sfu??null,quality:s.quality??'Not supplied',interval_seconds:s.interval_seconds??null,source:s.source,snapshot_sha256:s.hash}));
 const matched=rows.filter(r=>r.kp!==null||r.f107_sfu!==null).length;
 return {title:'Historical space-weather context',columns:columns([['epoch','Element epoch · UTC'],['perigee_km','Perigee · km'],['kp','Kp'],['kp_time','Kp interval start · UTC'],['kp_quality','Kp quality'],['kp_source','Kp source'],['f107_sfu','F10.7 · sfu'],['f107_time','Flux time · UTC'],['f107_source','Flux source'],['issued_bulletins','NOAA bulletins issued that UTC day'],['declared_intervals','Declared NOAA intervals containing epoch']]),rows:rows.slice(0,200),total:rows.length,failed:0,
 summary:{element_epochs:history.length,epochs_with_weather:matched,epochs_without_weather:history.length-matched,weather_samples:samples.length,noaa_bulletins:events.length,maximum_kp:samples.some(s=>s.kp!==undefined)?Math.max(...samples.filter(s=>s.kp!==undefined).map(s=>s.kp!)):null,range_from:new Date(from).toISOString(),range_through:new Date(to-1).toISOString(),first_sample:samples[0]?.observed_at??null,last_sample:samples.at(-1)?.observed_at??null,provider_rows_truncated:e.imports.some(s=>s.kind==='weather'&&s.truncated)},
 notes:[
 'Kp and flux are matched independently to the nearest retained sample within three hours and 24 hours respectively. Equal-distance Kp ties prefer definitive GFZ values; source identity, quality and raw snapshot hashes remain in captured evidence. No interpolation fills gaps.',
 'Kp timestamps identify interval starts; these values describe a three-hour interval, not an instantaneous sensor measurement. GFZ def = definitive, pre = preliminary, unknown = status unavailable. NOAA observations are not relabeled definitive.',
 'Bulletins issued on an element’s UTC day are annotations, including bulletins issued later that day. Declared intervals are shown separately and do not establish that a warning remained operationally active after amendments or cancellation.',
 'Watches and warnings describe expected conditions; alerts report thresholds. Bulletin issue, validity, begin and threshold times remain distinct. Unparsed dates and severity remain in the original message; no duration or severity is inferred.',
 'Each table displays at most 200 rows; totals and metrics use all captured rows. API truncation is disclosed separately. Missing history or observations is not evidence of quiet conditions.',
 'Temporal association does not establish the cause of an orbital change. No atmospheric-density, drag, reentry or operational-impact forecast is computed.'
 ],tables:[{title:'Retained NOAA bulletins',columns:columns([['issued_at','Issued · UTC'],['category','Type'],['product_id','Product'],['serial_number','Serial'],['headline','Headline'],['valid_from','Valid from · UTC'],['valid_to','Valid to · UTC'],['threshold_at','Threshold reached · UTC'],['message','Original bulletin'],['snapshot_sha256','Raw snapshot SHA-256']]),rows:eventRows.slice(0,200)},{title:'Observed index time series',columns:columns([['observed_at','Sample / interval start · UTC'],['kp','Kp'],['f107_sfu','F10.7 · sfu'],['quality','Quality'],['source','Source'],['snapshot_sha256','Raw snapshot SHA-256']]),rows:series.slice(0,200)}]};
}
