export type Account={id:number;username:string;role:'administrator'|'public_analyst';disabled:boolean;must_change_password:boolean};
export type Profile={display_name:string;given_name:string;family_name:string;email:string;phone:string;organization:string;job_title:string;time_zone:string};
export type AccountRecord=Account&{profile:Profile;created_at:string;last_login_at:string|null;deleted_at:string|null};
export const emptyProfile=():Profile=>({display_name:'',given_name:'',family_name:'',email:'',phone:'',organization:'',job_title:'',time_zone:'UTC'});
export const escapeAccount=(s:unknown)=>String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]!));
export const roleLabel=(role:Account['role'])=>role==='administrator'?'Administrator':'Public orbital analyst';
export const accountDate=(s:string|null)=>s?new Date(s).toISOString().replace('T',' ').replace(/\.\d+Z$/,' UTC'):'Never';
