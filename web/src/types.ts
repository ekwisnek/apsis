export interface OMM { OBJECT_NAME: string; OBJECT_ID?: string; EPOCH: string; NORAD_CAT_ID: number; MEAN_MOTION: number; ECCENTRICITY: number; INCLINATION: number; RA_OF_ASC_NODE: number; ARG_OF_PERICENTER: number; MEAN_ANOMALY: number; BSTAR: number; MEAN_MOTION_DOT: number; MEAN_MOTION_DDOT: number; [key:string]: unknown }
export interface SourceReference {source:string;filename:string;sha256:string;imported_at:string}
export interface CatalogRecord {element_id?:number;element_sha256?:string;sources?:SourceReference[];id:number;epoch:string;omm:OMM;types:string[];facets:Record<string,string[]>;imported_at:string|null}
export interface History {element_sha256?:string;element_id:number;epoch:string;omm:OMM;source:string;filename:string;sha256:string;imported_at:string}
export interface EnrichmentObservation {
 id:number;kind:'satcat'|'gcat';source:string;record_key:string;norad_id:number|null;designator:string;
 fields:Record<string,string>;payload:Record<string,string>;filename:string;sha256:string;
 source_url:string;fetched_at:string|null;etag:string;last_modified:string;observed_at:string;imported_at:string;row_number:number;decision?:Decision;names:Record<string,ResolvedName[]>;status:'matched'|'review'|'unmatched'|'rejected';reason:string;candidates:number[];
}
export interface Decision {id:number;observation_id:number;object_id:number;action:'approve'|'reject';reviewer:string;reason:string;decided_at:string}
export interface ResolvedName {code:string;name:string;namespace:string;source:string;sha256:string;observed_at:string}
export interface Settings {fresh_hours:number;stale_hours:number}
export type WorkerRequest = {type:'init';elements:OMM[]} | {type:'override';index:number;record:CatalogRecord|null} | {type:'tick';time:number;version:number;range?:{start:number;end:number}};
export interface Positions {type:'positions';time:number;version:number;positions:Float64Array;errors:Uint8Array;start:number}
