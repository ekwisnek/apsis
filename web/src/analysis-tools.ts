export const ANALYSIS_GROUPS=[
 {label:'Evidence & investigation',tools:[['history','Orbital history','Retained elements & trends'],['changes','What changed?','Source snapshot comparisons'],['sources','Sources & briefing','Agreement and evidence'],['supgp','GP–SupGP comparison','Source trajectory disagreement']]},
 {label:'Earth-orbit SSA',tools:[['conjunctions','Close approaches','Geometric screening & reports'],['lifecycle','Lifecycle & reentry','Reported events & low-perigee watch'],['decay','Decay trends','Orbital trends & reported lifecycle'],['anomalies','Orbital changes','Discontinuities & revisions'],['weather','Space weather','Imported context & drag trends']]},
 {label:'Observation & access',tools:[['passes','Place-based passes','Visibility from a location'],['observation','Observation planner','Dark sky & satellite sunlight'],['revisit','Regional access','Access opportunities & gaps']]},
 {label:'Catalog intelligence',tools:[['fleets','Fleets & planes','Groups and orbital structure'],['launch-events','Launch tracking','Upcoming, recent & schedule changes'],['launches','Launch families','Payloads, stages & debris'],['related','Related objects','Recorded links & orbital similarity']]},
] as const;
export type AnalysisTool=typeof ANALYSIS_GROUPS[number]['tools'][number][0];
export const ANALYSIS_TOOLS=ANALYSIS_GROUPS.flatMap(group=>group.tools.map(tool=>({id:tool[0],label:tool[1],description:tool[2],group:group.label})));
export const SSA_TOOLS=['supgp','lifecycle','launch-events','conjunctions','decay','anomalies','weather','observation','revisit','fleets','launches','related','sources'] as const;
export type SSATool=typeof SSA_TOOLS[number];
