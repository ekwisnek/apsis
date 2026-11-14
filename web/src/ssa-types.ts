import type {SSATool} from './analysis-tools';
import type {CatalogRecord,History,EnrichmentObservation} from './types';
import type {ObjectScope} from './investigation';
export interface SSAInputs {include_sources:boolean;scope:ObjectScope;primary_id:number;start:number;hours:number;distance_km:number;residual_km:number;inclination_degrees:number;altitude_km:number;minimum:number;latitude:number;longitude:number;elevation:number;sun_altitude:number;from:string;to:string;group_by:'owner'|'ownership'|'orbit';polygon:number[][];grid_degrees:number}
export interface WeatherSample {observed_at:string;kp?:number;f107_sfu?:number}
export interface ConjunctionReport {primary_id:number;secondary_id:number;tca:string;miss_distance_km:number;relative_speed_km_s?:number;collision_probability?:number;maximum_probability?:number;created_at?:string}
export interface SSAImport {feed_kind?:string;source?:string;source_url?:string;imported_at?:string;observed_at?:string;truncated?:boolean;kind:'weather'|'conjunctions';filename:string;sha256:string;data:WeatherSample[]|ConjunctionReport[]}
export interface SSAEvidence {records:CatalogRecord[];history:History[];enrichment:EnrichmentObservation[];imports:SSAImport[]}
export type SSARow=Record<string,string|number|boolean|null>;
export interface SSATable {title:string;columns:{key:string;label:string}[];rows:SSARow[]}
export interface SSAResult extends SSATable {summary:Record<string,string|number|boolean|null>;total:number;failed:number;notes:string[];tables?:SSATable[]}
export interface SSASnapshot {tool:SSATool;engine:string;started_at:string;completed_at:string;inputs:SSAInputs;evidence:SSAEvidence;output:SSAResult}
export const SSA_ENGINE='apsis-earth-ssa/1;satellite.js/6.0.1';
