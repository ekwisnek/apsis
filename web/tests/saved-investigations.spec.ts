import {test,expect} from './fixtures';
import type {Page} from '@playwright/test';
async function signIn(page:Page){
 await page.goto('/#profile');await page.locator('#login-username').fill('browser-admin');await page.locator('#login-password').fill('browser fixture administrator password');await page.locator('#sign-in [type="submit"]').click();await expect(page.locator('#profile-form')).toBeVisible();await expect(page.locator('#investigations-tab')).toBeVisible();
}
async function history(page:Page){
 await page.locator('#explore-tab').click();await expect(page.locator('#render-count')).toContainText('2 propagated');await page.locator('#search').fill('25544');await page.locator('#results button').first().click();await page.locator('#analyze-object').click();await expect(page.locator('#analysis-history-chart')).toBeVisible();
}
async function captureNew(page:Page,title:string){
 await page.locator('#analysis-add-investigation').click();await expect(page.locator('#analysis-capture-form')).toBeVisible();await page.locator('#analysis-capture-target').selectOption('new');await page.locator('#analysis-capture-title').fill(title);await page.locator('#analysis-capture-confirm').click();await expect(page.locator('#analysis-investigation-status')).toContainText('saved privately');await expect(page.locator('#analysis-view')).toBeVisible();
}

test('Investigations tab guards anonymous access and follows visible-tab keyboard navigation',async({page})=>{
 const reads:string[]=[];page.on('request',request=>{if(request.url().includes('/api/investigations'))reads.push(request.url())});
 await page.goto('/#investigations');await expect(page.locator('#investigations-guard')).toBeVisible();await expect(page.locator('#investigations-tab')).toBeHidden();await expect(page.locator('#investigations-content')).toBeHidden();await expect(page.locator('#explore-tab')).toHaveAttribute('tabindex','0');expect(reads).toEqual([]);
 await page.locator('#explore-tab').focus();await page.keyboard.press('End');await expect(page.locator('#analysis-tab')).toBeFocused();
 await signIn(page);await page.locator('#explore-tab').focus();await page.keyboard.press('End');await expect(page.locator('#investigations-tab')).toBeFocused();await expect(page.locator('#investigations-view')).toBeVisible();await expect(page.locator('#investigations-tab')).toHaveAttribute('aria-selected','true');await page.keyboard.press('ArrowLeft');await expect(page.locator('#analysis-tab')).toBeFocused();
});

test('private investigations survive reload, detect competing edits, save copies and delete with confirmation',async({page},testInfo)=>{
 await signIn(page);await history(page);await expect(page.locator('#investigation-panel')).toBeHidden();await captureNew(page,'Private CI investigation');
 await page.locator('#analysis-review-investigation').click();await expect(page.locator('#investigations-view')).toBeVisible();await expect(page.locator('#investigation-runs tr')).toHaveCount(1);await page.locator('#investigation-notes').fill('Private analyst notes');await page.locator('#investigation-save').click();await expect(page.locator('#investigation-save-state')).toHaveText('Saved to your account');
 const list=await (await page.request.get('/api/investigations')).json();const original=list.find((item:{title:string})=>item.title==='Private CI investigation');expect(original).toBeTruthy();
 await page.reload();await expect(page.locator(`[data-open-investigation="${original.id}"]`)).toBeVisible();await page.locator('#investigation-library-search').fill('Private CI');await page.locator(`[data-open-investigation="${original.id}"]`).click();
 await expect(page.locator('#investigation-title')).toHaveValue('Private CI investigation');await expect(page.locator('#investigation-notes')).toHaveValue('Private analyst notes');await expect(page.locator('#investigation-run-summary')).toContainText('Orbital history');await expect(page.locator('#investigation-run-summary')).toContainText('NORAD 25544');await expect(page.locator('#analysis-view')).toBeHidden();
 await page.locator('#investigation-open').click();await expect(page.locator('#analysis-history-chart')).toBeVisible();await expect(page.locator('#analysis-investigation-status')).toContainText('Reviewing captured evidence');await page.locator('#investigations-tab').click();
 await page.locator('#investigation-reproduce').click();await expect(page.locator('#analysis-view')).toBeVisible();await expect(page.locator('#investigation-runs tr')).toHaveCount(2);await page.locator('#investigations-tab').click();await expect(page.locator('#investigation-run-table')).toContainText('Reproduced');
 const me=await (await page.request.get('/api/auth/me')).json();const saved=await (await page.request.get(`/api/investigations/${original.id}`)).json();saved.document.notes='Competing tab notes';
 const updated=await page.request.put(`/api/investigations/${original.id}`,{headers:{'X-CSRF-Token':me.csrf_token,'If-Match':`"${saved.revision}"`},data:saved.document});expect(updated.status()).toBe(200);
 await page.locator('#investigation-notes').fill('My unsaved conflicting notes');await page.locator('#investigation-save').click();await expect(page.locator('#investigation-status')).toContainText('saved investigation changed');await expect(page.locator('#investigation-notes')).toHaveValue('My unsaved conflicting notes');
 expect((await (await page.request.get(`/api/investigations/${original.id}`)).json()).document.notes).toBe('Competing tab notes');
 await page.locator('#investigation-save-copy').click();await expect(page.locator('#investigation-title')).toHaveValue('Private CI investigation (copy)');await expect(page.locator('#investigation-save-state')).toHaveText('Saved to your account');
 const copies=await (await page.request.get('/api/investigations')).json();expect(copies).toHaveLength(list.length+1);
 await page.locator('#investigation-notes').fill('Updated private copy');const saveResponse=page.waitForResponse(response=>response.request().method()==='PUT'&&response.url().includes('/api/investigations/'));await page.locator('#investigation-save').click();expect((await saveResponse).status()).toBe(200);await expect(page.locator('#investigation-save-state')).toHaveText('Saved to your account');
 const copy=copies.find((item:{title:string})=>item.title==='Private CI investigation (copy)');expect((await (await page.request.get(`/api/investigations/${copy.id}`)).json()).document.notes).toBe('Updated private copy');
 for(const theme of ['dark','light']){if(await page.locator('html').getAttribute('data-theme')!==theme)await page.locator('#theme-toggle').click();await page.evaluate(()=>window.scrollTo(0,0));const path=testInfo.outputPath(`investigations-desktop-${theme}.png`);await page.screenshot({path,fullPage:true});await testInfo.attach(`Investigations ${theme}`,{path,contentType:'image/png'})}await page.locator('#theme-toggle').click();
 await page.locator(`[data-open-investigation="${original.id}"]`).click();await expect(page.locator('#investigation-notes')).toHaveValue('Competing tab notes');await expect(page.locator('#investigations-view')).toBeVisible();
 await page.locator('#investigation-saved-delete').click();await expect(page.locator('#investigation-delete-confirm')).toBeVisible();await page.locator('#investigation-delete-no').click();expect((await page.request.get(`/api/investigations/${original.id}`)).status()).toBe(200);
 await page.locator('#investigation-saved-delete').click();await page.locator('#investigation-delete-yes').click();await expect(page.locator('#investigation-status')).toContainText('Deleted the saved investigation');expect((await page.request.get(`/api/investigations/${original.id}`)).status()).toBe(404);await expect(page.locator('#investigation-save-state')).toHaveText('Not saved to your account');
 for(const width of [1024,768,390,320]){await page.setViewportSize({width,height:900});expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1)).toBe(true);await expect(page.locator('#investigations-tab')).toBeVisible();if(width===390){await page.evaluate(()=>window.scrollTo(0,0));const path=testInfo.outputPath('investigations-mobile-dark.png');await page.screenshot({path,fullPage:true});await testInfo.attach('Investigations mobile',{path,contentType:'image/png'})}}
 await page.locator('#theme-toggle').click();await expect(page.locator('html')).toHaveAttribute('data-theme','light');
 await page.locator('#account-button').click();await page.locator('#sign-out').click();await expect(page.locator('#sign-in')).toBeVisible();await expect(page.locator('#investigations-tab')).toBeHidden();await expect(page.locator('#investigation-notes')).toHaveValue('');expect(await page.locator('#investigation-library-rows').textContent()).toBe('');
 await page.goto('/#investigations');await expect(page.locator('#investigations-guard')).toBeVisible();await expect(page.locator('#investigations-content')).toBeHidden();expect(await page.locator('#investigation-library-rows').textContent()).toBe('');await expect(page.locator('#investigation-notes')).toHaveValue('');
});

test('adding a run to existing saved work preserves analysis inputs and earlier runs',async({page})=>{
 await signIn(page);await history(page);await captureNew(page,'Ad hoc additions');
 const list=await (await page.request.get('/api/investigations')).json();const original=list.find((item:{title:string})=>item.title==='Ad hoc additions');
 const before=await (await page.request.get(`/api/investigations/${original.id}`)).json();await page.locator('#analysis-history-metric').selectOption('period');
 await page.locator('#analysis-add-investigation').click();await page.locator('#analysis-capture-target').selectOption(`saved:${original.id}`);await page.locator('#analysis-capture-confirm').click();await expect(page.locator('#analysis-investigation-status')).toContainText('saved privately');await expect(page.locator('#analysis-view')).toBeVisible();await expect(page.locator('#analysis-history-metric')).toHaveValue('period');
 const after=await (await page.request.get(`/api/investigations/${original.id}`)).json();expect(after.document.runs).toHaveLength(2);expect(after.document.runs[0]).toEqual(before.document.runs[0]);expect(after.document.runs[1].snapshot.inputs.metric).toBe('period');
 await page.locator('#analysis-review-investigation').click();await expect(page.locator('#investigation-runs tr')).toHaveCount(2);await page.locator('#investigation-runs [data-review-run]').first().click();await expect(page.locator('#investigation-run-summary')).toContainText('Orbital history');
 await page.locator('#analysis-tab').click();await expect(page.locator('#analysis-history-metric')).toHaveValue('period');await page.locator('#investigations-tab').click();await expect(page.locator('#investigation-runs tr')).toHaveCount(2);
 await page.locator('#investigation-notes').fill('Unsaved draft to retain');await page.locator('#analysis-tab').click();await page.locator('#analysis-add-investigation').click();await page.locator('#analysis-capture-cancel').click();
 expect((await (await page.request.get(`/api/investigations/${original.id}`)).json()).document.runs).toHaveLength(2);await page.locator('#investigations-tab').click();await expect(page.locator('#investigation-notes')).toHaveValue('Unsaved draft to retain');
 // A detected expired session clears private work and the pending capture chooser.
 await page.locator('#analysis-tab').click();await page.locator('#analysis-add-investigation').click();await page.evaluate(()=>document.dispatchEvent(new Event('apsis:session-expired')));await expect(page.locator('#analysis-capture-form')).toBeHidden();await expect(page.locator('#investigation-notes')).toHaveValue('');expect(await page.locator('#analysis-capture-target option').count()).toBe(0);
});

test('a delayed private load cannot repopulate the workspace after logout',async({page})=>{
 await signIn(page);await history(page);await captureNew(page,'Delayed private load');
 const list=await (await page.request.get('/api/investigations')).json(),saved=list.find((item:{title:string})=>item.title==='Delayed private load');
 await page.locator('#analysis-review-investigation').click();await page.reload();await expect(page.locator(`[data-open-investigation="${saved.id}"]`)).toBeVisible();
 let release!:()=>void,ready!:()=>void;const gate=new Promise<void>(resolve=>{release=resolve}),fetched=new Promise<void>(resolve=>{ready=resolve});
 await page.route(`**/api/investigations/${saved.id}`,async route=>{const response=await route.fetch();ready();await gate;await route.fulfill({response})});
 try{
  await page.locator(`[data-open-investigation="${saved.id}"]`).click();await fetched;
  await page.locator('#account-button').click();await page.locator('#sign-out').click();await expect(page.locator('#sign-in')).toBeVisible();
  release();await expect(page.locator('#analysis-investigation-status')).toContainText('account session changed');
  await expect(page.locator('#investigation-title')).not.toHaveValue('Delayed private load');expect(await page.locator('#investigation-library-rows').textContent()).toBe('');await expect(page.locator('#investigations-tab')).toBeHidden();
 }finally{release()}
});
