// Information pages are static; contact uses direct email links only.
const {chromium}=require('playwright'),assert=require('node:assert/strict');
(async()=>{const browser=await chromium.launch({args:['--no-sandbox']});try{
 const base=process.env.APSIS_URL||'http://app:8080',dir=process.env.APSIS_ARTIFACTS||'/tmp',page=await browser.newPage({viewport:{width:1440,height:1000}}),requests=[],external=[],errors=[];
 page.on('request',r=>requests.push(r.url()));page.on('pageerror',e=>errors.push(e.message));await page.route('**/*',r=>{const url=r.request().url();if(url.startsWith('http')&&new URL(url).origin!==new URL(base).origin){external.push(url);return r.abort()}return r.continue()});
 for(const name of ['about','sources','methods','contact','privacy']){
  await page.goto(`${base}/${name}`);await page.waitForFunction(name=>document.title.endsWith(' · Apsis')&&document.querySelector(`[data-page="${name}"]`).hidden===false,name);assert.equal(await page.locator('main section:visible').count(),1);assert.equal(await page.locator('.site-footer a').count(),5);assert.equal(await page.locator('#information-nav [aria-current="page"]').getAttribute('href'),'/'+name);
 }
 assert(!requests.some(url=>/\/api\/|\/cesium\/|\/assets\/main-|\.worker-/.test(url)),'public pages must not load workspace data or contact APIs');
 await page.goto(base+'/contact');await page.waitForFunction(()=>document.title==='Contact & support · Apsis');assert.equal(await page.locator('form').count(),0);assert.equal(await page.locator('[data-page="contact"] [data-support-email]').getAttribute('href'),'mailto:apsis_support@ctrlplane.net');assert.match(await page.locator('[data-page="contact"]').textContent(),/direct email only/);assert.equal(await page.locator('[data-page="contact"] a[href^="mailto:"]').count(),3);
 await page.setViewportSize({width:390,height:844});assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));await page.screenshot({path:dir+'/contact-direct-mobile.png',fullPage:true});await page.setViewportSize({width:1440,height:1000});await page.goto(base+'/sources');await page.locator('#theme-toggle').click();await page.screenshot({path:dir+'/sources-desktop.png',fullPage:true});
 assert.deepEqual(errors,[]);assert.deepEqual(external,[]);console.log('PASS five public pages, attribution navigation, no workspace/API requests, direct email only, mobile layout and theme');
}finally{await browser.close()}})().catch(e=>{console.error(e);process.exit(1)});
