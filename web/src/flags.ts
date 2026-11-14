import countries from 'flag-icons/country.json' with {type:'json'};

// Catalog ownership codes are not ISO codes. In particular, SATCAT organizations
// and joint ownership must not accidentally resolve to unrelated national flags.
const satcat:Record<string,string>={
 ALG:'dz',ANG:'ao',ARGN:'ar',ARM:'am',ASRA:'at',AUS:'au',AZER:'az',BEL:'be',BELA:'by',BERM:'bm',BGD:'bd',BHR:'bh',BHUT:'bt',BOL:'bo',BRAZ:'br',BUL:'bg',BWA:'bw',CA:'ca',CHLE:'cl',COL:'co',CRI:'cr',CZCH:'cz',DEN:'dk',DJI:'dj',ECU:'ec',EGYP:'eg',EST:'ee',ETH:'et',FIN:'fi',FR:'fr',GER:'de',GHA:'gh',GREC:'gr',GUAT:'gt',HRV:'hr',HUN:'hu',IND:'in',INDO:'id',IRAN:'ir',IRAQ:'iq',IRL:'ie',ISRA:'il',IT:'it',JPN:'jp',KAZ:'kz',KEN:'ke',LAOS:'la',LKA:'lk',LTU:'lt',LUXE:'lu',MA:'ma',MALA:'my',MCO:'mc',MDA:'md',MEX:'mx',MMR:'mm',MNE:'me',MNG:'mn',MUS:'mu',NETH:'nl',NIG:'ng',NKOR:'kp',NOR:'no',NPL:'np',NZ:'nz',PAKI:'pk',PERU:'pe',POL:'pl',POR:'pt',PRC:'cn',PRY:'py',QAT:'qa',ROC:'tw',ROM:'ro',RP:'ph',RWA:'rw',SAFR:'za',SAUD:'sa',SDN:'sd',SEN:'sn',SING:'sg',SKOR:'kr',SLB:'sb',SPN:'es',SVN:'si',SWED:'se',SWTZ:'ch',THAI:'th',TUN:'tn',TURK:'tr',UAE:'ae',UK:'gb',UKR:'ua',URY:'uy',US:'us',VAT:'va',VENZ:'ve',VTNM:'vn',ZWE:'zw',
};
const gcat:Record<string,string>=Object.fromEntries(
 'AF AG AM AO AQ AR AT AU AZ BB BD BG BH BM BO BR BS BT BW BY CA CD CH CI CK CL CM CN CO CR CU CY CZ DJ DK DZ EC EE EG ET FI GE GH GI GL GR GT GU HK HR HU ID IE IL IN IQ IR IS JO KE KI KG KH KN KP KR KW KZ LA LB LK LT LV LY MA MC MD ME MH MN MR MT MU MV MX MY NG NL NP NZ OM PE PG PK PH PL PR PW PY QA RO RU RW SA SB SD SG SH SI SK SN SR SY TC TF TJ TM TN TO TR TW UA UG US UY UZ VA VE VN YE ZA ZW'.split(' ').map(code=>[code,code.toLowerCase()]),
);
Object.assign(gcat,{B:'be',D:'de',E:'es',F:'fr',I:'it',J:'jp',L:'lu',N:'no',P:'pt',S:'se',T:'th',UK:'gb',UAE:'ae',BVI:'vg',CYM:'ky',GRD:'gd',GUF:'gf',MYM:'mm',PAR:'pa'});
const isoNames=new Map(countries.filter(country=>country.iso).map(country=>[country.code,country.name]));

export interface CountryFlag {src:string;label:string;iso:string|null}
export function countryFlag(kind:'satcat'|'gcat',code:string):CountryFlag {
 const iso=(kind==='satcat'?satcat:gcat)[code.trim().toUpperCase()];
 const name=isoNames.get(iso);
 return name?{src:`/flags/${iso}.svg`,label:`Flag of ${name}`,iso}:{src:'/flags/generic.svg',label:'Generic flag (no matching country flag)',iso:null};
}
