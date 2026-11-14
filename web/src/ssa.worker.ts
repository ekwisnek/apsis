import {computeSSA} from './ssa-compute';
import type {SSASnapshot} from './ssa-types';
self.onmessage=async({data}:MessageEvent<Pick<SSASnapshot,'tool'|'inputs'|'evidence'>>)=>{try{const output=await computeSSA(data.tool,data.inputs,data.evidence,async(done,total)=>{self.postMessage({type:'progress',done,total});await new Promise(r=>setTimeout(r,0))});self.postMessage({type:'result',output})}catch(error){self.postMessage({type:'error',message:error instanceof Error?error.message:'Analysis failed'})}};
