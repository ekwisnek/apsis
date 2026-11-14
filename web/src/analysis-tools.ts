export const ANALYSIS_GROUPS=[
 {label:'Evidence & investigation',tools:[['history','Orbital history','Retained elements & trends'],['changes','What changed?','Source snapshot comparisons'],['sources','Sources & briefing','Agreement and evidence']]},
 {label:'Earth-orbit SSA',tools:[['conjunctions','Close approaches','Geometric screening & reports'],['decay','Decay trends','Low-perigee monitoring'],['anomalies','Orbital changes','Discontinuities & revisions'],['weather','Space weather','Imported context & drag trends']]},
 {label:'Observation & access',tools:[['passes','Place-based passes','Visibility from a location'],['observation','Observation planner','Dark sky & satellite sunlight'],['revisit','Regional access','Access opportunities & gaps']]},
 {label:'Catalog intelligence',tools:[['fleets','Fleets & planes','Groups and orbital structure'],['launches','Launch families','Payloads, stages & debris'],['related','Related objects','Recorded links & orbital similarity']]},
] as const;
export type AnalysisTool=typeof ANALYSIS_GROUPS[number]['tools'][number][0];
export const ANALYSIS_TOOLS=ANALYSIS_GROUPS.flatMap(group=>group.tools.map(tool=>({id:tool[0],label:tool[1],description:tool[2],group:group.label})));
export const SSA_TOOLS=['conjunctions','decay','anomalies','weather','observation','revisit','fleets','launches','related','sources'] as const;
export type SSATool=typeof SSA_TOOLS[number];
