import {compareRuns} from './run-comparison';
import type {InvestigationRun} from './investigation';
self.onmessage=({data}:MessageEvent<{a:InvestigationRun;b:InvestigationRun}>)=>{try{self.postMessage({result:compareRuns(data.a,data.b)})}catch(error){self.postMessage({error:error instanceof Error?error.message:'Could not compare these runs.'})}};
