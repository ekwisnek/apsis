import './accounts.css';
import {setupAdministration} from './administration';
import type {Account,AccountRecord} from './account-types';
import {accountDate,escapeAccount as esc,roleLabel} from './account-types';
import {profileFields,readProfile} from './profile-fields';
export type {Account} from './account-types';
let user:Account|null=null,csrf='';
export const currentAccount=()=>user;
export const canReview=()=>user?.role==='administrator'&&!user.must_change_password;
export async function accountRequest(path:string,method:string,body:unknown={},headers:Record<string,string>={}) {
 const response=await fetch(path,{method,headers:{'Content-Type':'application/json','X-CSRF-Token':csrf,...headers},...(method==='GET'?{}:{body:JSON.stringify(body)})});
 if(!response.ok){const message=(await response.text()).trim();if(response.status===401&&path!=='/api/auth/login')document.dispatchEvent(new Event('apsis:session-expired'));throw new Error(message)}return response.json();
}
export async function setupAccounts(){
 const header=document.querySelector('header')!,theme=document.getElementById('theme-toggle')!;
 const adminButton=document.createElement('button');adminButton.id='administration-tab';adminButton.type='button';adminButton.className='account-navigation-tab';adminButton.textContent='Administration';adminButton.hidden=true;adminButton.setAttribute('aria-controls','administration-view');header.insertBefore(adminButton,theme);
 const button=document.createElement('button');button.id='account-button';button.className='subtle-button';button.type='button';button.textContent='Sign in';button.setAttribute('aria-controls','profile-view');header.insertBefore(button,theme);
 const profile=document.createElement('section');profile.id='profile-view';profile.className='account-page';profile.hidden=true;profile.setAttribute('aria-labelledby','profile-title');
 const administration=document.createElement('section');administration.id='administration-view';administration.className='account-page';administration.hidden=true;administration.setAttribute('aria-label','Administration');
 const footer=document.querySelector('#app > footer')!;footer.before(profile,administration);
 let profileOwner:number|null|undefined,emailEnabled=false,initial=true,busy=false,identitySequence=0,profileSequence=0,record:AccountRecord|null=null;
 const admin=setupAdministration(administration,{user:()=>user,request:accountRequest,refresh:refreshIdentity});
 async function refreshIdentity(){const ticket=++identitySequence;const response=await fetch('/api/auth/me');if(!response.ok)throw new Error('Could not check account session');const data=await response.json();if(ticket!==identitySequence)return;const previous=user;user=data.user;emailEnabled=data.email_enabled===true;csrf=data.csrf_token||'';
  if(previous?.id!==user?.id||previous?.role!==user?.role||previous?.must_change_password!==user?.must_change_password){profileOwner=undefined;profileSequence++;record=null;admin.clear()}
  button.textContent=user?user.username:'Sign in';button.title=user?'Open your profile':'Sign in to Apsis';adminButton.hidden=!canReview();document.documentElement.dataset.role=canReview()?'administrator':'public_analyst';
  document.dispatchEvent(new CustomEvent('apsis:identity',{detail:user}));
 }
 function markNavigation(){const view=location.hash.slice(1).split('/')[0];for(const [el,active] of [[button,view==='profile'],[adminButton,view==='administration']] as const){if(active)el.setAttribute('aria-current','page');else el.removeAttribute('aria-current')}}
 async function route(){markNavigation();const view=location.hash.slice(1).split('/')[0];if(view==='profile'){try{if(!initial)await refreshIdentity();await showProfile()}catch(error){showUnavailable(profile,error)}}else if(view==='administration'){try{if(!initial)await refreshIdentity();await admin.show()}catch(error){showUnavailable(administration,error)}}}
 function showUnavailable(section:HTMLElement,error:unknown){section.innerHTML=`<div class="account-page-heading"><div><h1 id="${section===profile?'profile-title':'admin-unavailable-title'}">Account service unavailable</h1><p>${esc(error instanceof Error?error.message:'Could not load account details.')}</p><button class="subtle-button" type="button" data-retry-account>Retry</button></div></div>`;section.querySelector('[data-retry-account]')!.addEventListener('click',()=>{profileOwner=undefined;void route()})}
 function message(text:string){const e=profile.querySelector<HTMLElement>('#profile-status');if(e)e.textContent=text}
 function renderLogin(){profileOwner=null;record=null;profile.innerHTML=`<div class="account-page-heading"><div><div class="eyebrow">Your account</div><h1 id="profile-title">Sign in to Apsis</h1><p>Public browsing is available without an account.${emailEnabled?'':' An administrator can create an account for you.'}</p></div></div><section class="account-card account-sign-in"><form id="sign-in"><label for="login-username">Username</label><input id="login-username" name="username" autocomplete="username" required maxlength="64" autocapitalize="none" spellcheck="false"><label for="login-password">Password</label><input id="login-password" name="password" type="password" autocomplete="current-password" required maxlength="1024"><button type="submit" class="subtle-button account-primary">Sign in</button></form>${emailEnabled?'<div class="account-page-actions"><button id="signup" class="subtle-button">Create account</button><button id="forgot" class="subtle-button">Forgot password?</button></div>':'<p class="hint">If you forgot your password, contact an administrator for a temporary password.</p>'}</section><p id="profile-status" class="account-message" role="status" aria-live="polite"></p>`;
 profile.querySelector('#signup')?.addEventListener('click',()=>renderEmail(false));
 profile.querySelector('#forgot')?.addEventListener('click',()=>renderEmail(true));
 }
 function renderEmail(reset:boolean,email=''){
  const title=reset?'Reset password':'Create account';
  const action=reset?'reset':'signup';
  profile.innerHTML=`<div class="account-page-heading"><div><div class="eyebrow">Your account</div>
   <h1 id="profile-title">${title}</h1>
   <p>${reset?'Use the address you signed up with. For administrator-created accounts, contact your administrator.':'Register as a public analyst. Keep access to this address for password recovery. Editing your profile will not change it.'}</p></div></div>
   <section class="account-card account-sign-in">
    <form id="email-account">
     <label for="account-email">Email address</label>
     <input id="account-email" type="email" name="email" autocomplete="email" required maxlength="254" ${email?'readonly':''}>
     ${email?`<p>If eligible, you’ll receive a code by email. Use the latest code within 20 minutes.</p>
      <label for="email-code">Verification code</label>
      <input id="email-code" name="code" autocomplete="one-time-code" required autocapitalize="none" spellcheck="false">
      ${reset?'':`<label for="signup-name">Username</label>
       <input id="signup-name" name="username" autocomplete="username" required maxlength="64" minlength="3" autocapitalize="none" spellcheck="false">
       <p class="hint">Start with a letter or number. Use 3–64 English letters, numbers, dots, underscores or hyphens.</p>`}
      <label for="email-password">New password (at least 15 characters)</label>
      <input id="email-password" type="password" name="password" autocomplete="new-password" minlength="15" maxlength="1024" required>
      <label for="email-confirm">Confirm new password</label>
      <input id="email-confirm" type="password" name="confirm" autocomplete="new-password" required>`:''}
     <button class="subtle-button account-primary" type="submit">${email?title:'Send code'}</button>
    </form>
    <div class="account-page-actions">${email?'<button class="subtle-button" id="resend-code">Resend code</button>':''}
     <button class="subtle-button" id="back-login">Back to sign in</button></div>
   </section><p id="profile-status" class="account-message" role="status"></p>`;
  const input=profile.querySelector<HTMLInputElement>('#account-email')!;
  input.value=email;
  profile.querySelector('#back-login')!.addEventListener('click',renderLogin);
  profile.querySelector('#resend-code')?.addEventListener('click',()=>void perform(async()=>{
   await accountRequest('/api/auth/email','POST',{action,email});
   message('If eligible, you’ll receive a new code. Use the latest one.');
  }));
  profile.querySelector('form')!.onsubmit=event=>{
   event.preventDefault();
   event.stopPropagation();
   const data=new FormData(event.currentTarget as HTMLFormElement);
   void perform(async()=>{
    if(!email){
     await accountRequest('/api/auth/email','POST',{action,email:input.value});
     renderEmail(reset,input.value);
     return;
    }
    if(data.get('password')!==data.get('confirm'))throw new Error('New passwords do not match.');
    const result=await accountRequest('/api/auth/email','POST',{action,email,code:data.get('code'),username:data.get('username')||'',password:data.get('password')});
    renderLogin();
    profile.querySelector<HTMLInputElement>('#login-username')!.value=result.username;
    message(reset?'Password reset. All sessions ended. Sign in again.':'Account created. Sign in with your new password.');
   });
  };
  profile.querySelector<HTMLInputElement>(email?'#email-code':'#account-email')?.focus();
 }
 async function showProfile(force=false){if(!force&&profileOwner===(user?.id??null)&&profile.querySelector('#profile-status'))return;const ticket=++profileSequence;if(!user){renderLogin();return}const response=await fetch('/api/profile');if(!response.ok){if(response.status===401){await refreshIdentity();renderLogin();return}throw new Error((await response.text()).trim())}const loaded:AccountRecord=await response.json();if(ticket!==profileSequence||loaded.id!==user?.id)return;record=loaded;profileOwner=user.id;
 profile.innerHTML=`<div class="account-page-heading"><div><div class="eyebrow">Your account</div><h1 id="profile-title">Your profile</h1><p>Manage your personal details, contact information, and password.</p></div><button id="sign-out" type="button" class="subtle-button">Sign out</button></div><dl class="account-metadata"><div><dt>Username</dt><dd>${esc(user.username)}</dd></div><div><dt>Role</dt><dd>${esc(roleLabel(user.role))}</dd></div><div><dt>Created</dt><dd>${esc(accountDate(loaded.created_at))}</dd></div><div><dt>Last sign-in</dt><dd>${esc(accountDate(loaded.last_login_at))}</dd></div></dl><p id="profile-status" class="account-message" role="status" aria-live="polite">${user.must_change_password?'Change your temporary password before using account features.':''}</p><div class="profile-layout"><section class="account-card"><h2>Personal details</h2><p>Contact details can be used for future alerts, notifications, and reports. Email is not verified and is not used for sign-in or password recovery.</p><form id="profile-form"><fieldset ${user.must_change_password?'disabled':''}>${profileFields('my-profile',loaded.profile)}<button type="submit" class="subtle-button account-primary">Save profile</button></fieldset></form></section><section class="account-card" aria-labelledby="profile-security-title"><h2 id="profile-security-title">Password & security</h2><form id="password-form"><label for="current-password">Current password</label><input id="current-password" name="current_password" type="password" autocomplete="current-password" required maxlength="1024"><label for="new-password">New password</label><input id="new-password" name="password" type="password" autocomplete="new-password" minlength="15" maxlength="1024" required><label for="confirm-password">Confirm new password</label><input id="confirm-password" name="confirm" type="password" autocomplete="new-password" minlength="15" maxlength="1024" required><p class="hint">Use at least 15 characters. Changing your password signs out all sessions; sign in again with the new password.</p><button type="submit" class="subtle-button account-primary">Change password</button></form><p class="hint">If you forgot your current password, contact an administrator.</p></section></div>`;
 profile.querySelector('#sign-out')!.addEventListener('click',()=>void perform(async()=>{await accountRequest('/api/auth/logout','POST');await refreshIdentity();renderLogin();message('Signed out.')}));
 }
 async function perform(work:()=>Promise<void>){if(busy)return;busy=true;message('Working…');profile.querySelectorAll<HTMLButtonElement>('button').forEach(b=>b.disabled=true);try{await work();if(profile.querySelector('#profile-status')?.textContent==='Working…')message('Done.')}catch(error){message(error instanceof Error?error.message:'Account request failed.')}finally{busy=false;profile.querySelectorAll<HTMLButtonElement>('button').forEach(b=>b.disabled=false)}}
 profile.addEventListener('submit',event=>{event.preventDefault();const form=event.target as HTMLFormElement,data=new FormData(form);void perform(async()=>{
  if(form.id==='sign-in'){await accountRequest('/api/auth/login','POST',{username:data.get('username'),password:data.get('password')});await refreshIdentity();await showProfile(true);message(user?.must_change_password?'Change your temporary password before using account features.':'Signed in.');if(user?.must_change_password)profile.querySelector<HTMLInputElement>('#current-password')?.focus()}
  else if(form.id==='profile-form'){record=await accountRequest('/api/profile','PATCH',readProfile(form));message('Profile saved.')}
  else if(form.id==='password-form'){if(data.get('password')!==data.get('confirm'))throw new Error('New passwords do not match.');await accountRequest('/api/auth/password','POST',{current_password:data.get('current_password'),password:data.get('password')});await refreshIdentity();renderLogin();message('Password changed. Sign in with your new password.')}
 })});
 button.addEventListener('click',()=>{if(location.hash==='#profile')void route();else location.hash='#profile'});adminButton.addEventListener('click',()=>{if(location.hash==='#administration')void admin.show();else location.hash='#administration'});
 document.addEventListener('apsis:session-expired',()=>{void(async()=>{try{await refreshIdentity();await route();if(location.hash==='#profile')message('Your session ended. Sign in again.')}catch{/* The current request already displays a service error. */}})()});
 window.addEventListener('hashchange',()=>void route());
 try{await refreshIdentity()}catch{button.title='Account service unavailable; open to retry'}
 if(user?.must_change_password)location.hash='#profile';await route();initial=false;
 // A resumed browser tab must not keep exposing an expired account workspace.
 document.addEventListener('visibilitychange',()=>{if(!document.hidden&&['profile','administration','investigations'].includes(location.hash.slice(1).split('/')[0]))void route()});
}
