import {test as base, expect} from '@playwright/test';
import type {APIRequestContext} from '@playwright/test';
export interface ProvisioningAdmin {api:APIRequestContext;csrf:string;baseURL:string}

// Check every page, popup and fetch in the context. Source links may be rendered,
// but tests must never follow them or contact data providers.
export const test = base.extend<{offlineGuard: void},{provisioningAdmin:ProvisioningAdmin}>({
  // One provisioning login per worker; feature suites can use their own analysts
  // without relaxing or exhausting the real per-user authentication limits.
  provisioningAdmin: [async ({playwright},use,workerInfo)=>{
    const baseURL=workerInfo.project.use.baseURL!;
    const api=await playwright.request.newContext({baseURL,extraHTTPHeaders:{Origin:baseURL}});
    try{const response=await api.post('/api/auth/login',{data:{username:'browser-admin',password:'browser fixture administrator password'}});expect(response.status()).toBe(200);const session=await response.json();await use({api,csrf:session.csrf_token,baseURL})}finally{await api.dispose()}
  },{scope:'worker'}],
  offlineGuard: [async ({context, page, baseURL}, use, testInfo) => {
    const external: string[] = [], errors: string[] = [];
    await context.route('**/*', route => {
      const url = route.request().url();
      if (/^https?:/.test(url) && new URL(url).origin !== new URL(baseURL!).origin) {
        external.push(url); return route.abort();
      }
      return route.continue();
    });
    const watch = (p: typeof page) => p.on('pageerror', error => errors.push(error.message));
    context.pages().forEach(watch);
    context.on('page', watch);
    await use();
    await testInfo.attach('browser-diagnostics', {body: JSON.stringify({external, errors}, null, 2), contentType: 'application/json'});
    expect(external, 'No external browser requests').toEqual([]);
    expect(errors, 'No uncaught browser errors').toEqual([]);
  }, {auto: true}],
});
export {expect};
