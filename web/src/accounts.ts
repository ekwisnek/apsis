import './accounts.css';
export type Account={id:number;username:string;role:'administrator'|'public_analyst';disabled:boolean;must_change_password:boolean};
let user:Account|null=null,csrf='';
export const canReview=()=>user?.role==='administrator'&&!user.must_change_password;
export async function accountRequest(path:string,method:string,body:unknown={}) {
 const response=await fetch(path,{method,headers:{'Content-Type':'application/json','X-CSRF-Token':csrf},body:JSON.stringify(body)});
 if(!response.ok)throw new Error((await response.text()).trim());return response.json();
}
const escape=(s:unknown)=>String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]!));
export async function setupAccounts(){
 const button=document.createElement('button');button.id='account-button';button.className='subtle-button';button.type='button';button.textContent='Sign in';document.querySelector('header')!.insertBefore(button,document.getElementById('theme-toggle'));
 const dialog=document.createElement('dialog');dialog.id='account-dialog';dialog.setAttribute('aria-labelledby','account-title');document.body.append(dialog);
 let users:Account[]=[];
 const state=async()=>{const r=await fetch('/api/auth/me');if(!r.ok)throw new Error('Could not check account session');const data=await r.json();user=data.user;csrf=data.csrf_token||'';button.textContent=user?user.username:'Sign in';document.documentElement.dataset.role=canReview()?'administrator':'public_analyst'};
 function render(){
  const passwordFields='<label>Current password<input name="current_password" type="password" autocomplete="current-password" required maxlength="1024"></label><label>New password<input name="password" type="password" autocomplete="new-password" minlength="15" maxlength="1024" required></label><label>Confirm new password<input name="confirm" type="password" autocomplete="new-password" minlength="15" maxlength="1024" required></label>';
  dialog.innerHTML=`<div class="account-heading"><h2 id="account-title">${user?'Your account':'Sign in to Apsis'}</h2><button type="button" data-close aria-label="Close account panel">×</button></div>${user?`<p><strong>${escape(user.username)}</strong> · ${user.role==='administrator'?'Administrator':'Public orbital analyst'}</p>${user.must_change_password?'<p class="account-warning">Change your temporary password before using account features.</p>':''}<form id="password-form"><h3>Change password</h3>${passwordFields}<button type="submit" class="subtle-button">Change password</button></form><button type="button" id="sign-out" class="subtle-button">Sign out</button>${canReview()?`<details id="manage-accounts"><summary>Manage accounts</summary><p>Administrators manage accounts and shared catalog reviews. Public orbital analysts can browse and analyze public data.</p><form id="create-account"><h3>Create account</h3><label>Username<input name="username" autocomplete="off" required pattern="[a-zA-Z0-9][a-zA-Z0-9_.-]{2,63}" minlength="3" maxlength="64"></label><label>Temporary password<input name="password" type="password" autocomplete="new-password" minlength="15" maxlength="1024" required></label><label>Role<select name="role"><option value="public_analyst">Public orbital analyst</option><option value="administrator">Administrator</option></select></label><button type="submit" class="subtle-button">Create account</button></form><div id="account-list"></div></details>`:''}`:`<p>Public browsing is available without an account. An administrator can create an account for you.</p><form id="sign-in"><label>Username<input name="username" autocomplete="username" required maxlength="64" autocapitalize="none" spellcheck="false"></label><label>Password<input name="password" type="password" autocomplete="current-password" required maxlength="1024"></label><button type="submit" class="subtle-button">Sign in</button></form>`}<p id="account-status" role="status" aria-live="polite"></p>`;
  dialog.querySelector('[data-close]')!.addEventListener('click',()=>dialog.close());
  dialog.querySelector('#sign-out')?.addEventListener('click',()=>perform(async()=>{await accountRequest('/api/auth/logout','POST');location.reload()}));
  dialog.querySelector('#manage-accounts')?.addEventListener('toggle',async e=>{if((e.target as HTMLDetailsElement).open)await perform(loadUsers)});
 }
 async function loadUsers(){const r=await fetch('/api/admin/users');if(!r.ok)throw new Error((await r.text()).trim());users=await r.json();renderUsers()}
 function renderUsers(){
  const target=dialog.querySelector('#account-list');if(!target)return;
  target.innerHTML=users.map(u=>`<form data-user="${u.id}" class="account-row"><h3>${escape(u.username)}${u.id===user?.id?' (you)':''}</h3><label>Role<select name="role"><option value="public_analyst" ${u.role==='public_analyst'?'selected':''}>Public orbital analyst</option><option value="administrator" ${u.role==='administrator'?'selected':''}>Administrator</option></select></label><label class="account-check"><input type="checkbox" name="disabled" ${u.disabled?'checked':''}> Account disabled</label><label>Reset temporary password<input name="password" type="password" autocomplete="new-password" minlength="15" maxlength="1024" placeholder="Leave blank to keep password"></label>${u.must_change_password?'<p>Password change required at next sign-in.</p>':''}<button type="submit" class="subtle-button">Save account</button></form>`).join('');
 }
 async function perform(work:()=>Promise<void>){
  const status=dialog.querySelector<HTMLElement>('#account-status')!;status.textContent='Working…';dialog.querySelectorAll<HTMLButtonElement>('button').forEach(b=>b.disabled=true);
  try{await work();const next=dialog.querySelector<HTMLElement>('#account-status');if(next&&(!next.textContent||next.textContent==='Working…'))next.textContent='Done.'}catch(e){const next=dialog.querySelector<HTMLElement>('#account-status');if(next)next.textContent=e instanceof Error?e.message:'Account request failed'}finally{dialog.querySelectorAll<HTMLButtonElement>('button').forEach(b=>b.disabled=false)}
 }
 dialog.addEventListener('submit',event=>{event.preventDefault();const form=event.target as HTMLFormElement,data=new FormData(form);void perform(async()=>{
  if(form.id==='sign-in'){await accountRequest('/api/auth/login','POST',{username:data.get('username'),password:data.get('password')});await state();render();if(!user?.must_change_password)dialog.close()}
  else if(form.id==='password-form'){if(data.get('password')!==data.get('confirm'))throw new Error('New passwords do not match.');await accountRequest('/api/auth/password','POST',{current_password:data.get('current_password'),password:data.get('password')});await state();render();dialog.querySelector<HTMLElement>('#account-status')!.textContent='Password changed. Sign in with your new password.';return}
  else if(form.id==='create-account'){await accountRequest('/api/admin/users','POST',{username:data.get('username'),password:data.get('password'),role:data.get('role')});form.reset();await loadUsers()}
  else if(form.dataset.user){await accountRequest(`/api/admin/users/${form.dataset.user}`,'PATCH',{role:data.get('role'),disabled:data.has('disabled'),password:data.get('password')});if(Number(form.dataset.user)===user?.id){location.reload();return}await loadUsers()}
 })});
 button.addEventListener('click',()=>{void performOpen()});
 async function performOpen(){try{await state();render();dialog.showModal()}catch{render();dialog.showModal();dialog.querySelector<HTMLElement>('#account-status')!.textContent='Could not check account session. Try again.'}}
 // Keep public browsing usable during an account-service error.
 try{await state()}catch{button.title='Account service unavailable; click to retry'}
 render();if(user?.must_change_password)dialog.showModal();
}
