// Run with Playwright against a seeded instance; optional APSIS_ARTIFACTS.
const {chromium}=require('playwright'),assert=require('node:assert/strict');
(async()=>{const browser=await chromium.launch({args:['--no-sandbox','--use-gl=angle','--use-angle=swiftshader','--enable-unsafe-swiftshader']});try{
 const base=process.env.APSIS_URL||'http://app:8080',context=await browser.newContext({viewport:{width:1600,height:1000},colorScheme:'light'}),page=await context.newPage(),errors=[],external=[];
 page.on('pageerror',e=>errors.push(e.message));page.on('console',m=>{if(m.type()==='error')errors.push(m.text())});
 await context.route('**/*',route=>{const url=route.request().url();if(url.startsWith('http')&&new URL(url).origin!==new URL(base).origin){external.push(url);return route.abort()}return route.continue()});
 await page.goto(base);await page.waitForFunction(()=>/[1-9][0-9,]* propagated/.test(document.querySelector('#render-count').textContent),{},{timeout:60000});
 assert.equal(await page.locator('html').getAttribute('data-theme'),'light');assert.equal(await page.locator('#theme-toggle').getAttribute('aria-label'),'Switch to dark mode');assert.equal(await page.locator('#theme-toggle').getAttribute('title'),'Switch to dark mode');assert(await page.locator('.theme-moon').isVisible());assert(await page.locator('.theme-sun').isHidden());
 assert(!/LOCAL SNAPSHOT|LOCAL OPERATIONS|Loading local|No upstream connections|local enrichment/i.test(await page.locator('body').textContent()));
 const colors=await page.evaluate(()=>({background:getComputedStyle(document.documentElement).backgroundColor,text:getComputedStyle(document.documentElement).color,input:getComputedStyle(document.querySelector('#search')).backgroundColor}));assert.equal(colors.background,'rgb(245, 247, 250)');assert.equal(colors.input,'rgb(255, 255, 255)');
 await page.locator('#search').fill('25544');await page.locator('#results button').first().click();await page.waitForSelector('.object-overview');
 await page.locator('#orbit-controls > summary').click();await page.locator('#orbits-none').click();assert.match(await page.locator('#selection-filtered').textContent(),/hidden/);await page.locator('#orbits-all').click();
 await page.locator('#filter-toggle').click();await page.locator('#freshness-filter').selectOption('fresh');await page.locator('[data-clear="freshness"]').click();await page.locator('#filter-toggle').click();
 await page.locator('#details summary').filter({hasText:'Orbital history & sources'}).click();await page.locator('#history-metric').selectOption('period');assert(await page.locator('#history-chart').isVisible());
 await page.locator('#age-info').click();assert(await page.locator('#age-tooltip').isVisible());await page.keyboard.press('Escape');
 if(process.env.APSIS_ARTIFACTS)await page.screenshot({path:process.env.APSIS_ARTIFACTS+'/light-mode.png',timeout:20000});
 // Follow the system until the user explicitly chooses a preference.
 await page.emulateMedia({colorScheme:'dark'});await page.waitForFunction(()=>document.documentElement.dataset.theme==='dark');assert.equal(await page.locator('html').getAttribute('data-theme'),'dark');assert(await page.locator('.theme-sun').isVisible());assert(await page.locator('.theme-moon').isHidden());await page.locator('#theme-toggle').click();assert.equal(await page.locator('html').getAttribute('data-theme'),'light');assert.equal(await page.evaluate(()=>localStorage.getItem('apsis.theme')),'light');
 await page.emulateMedia({colorScheme:'dark'});assert.equal(await page.locator('html').getAttribute('data-theme'),'light');await page.reload();await page.locator('#theme-toggle').waitFor();assert.equal(await page.locator('html').getAttribute('data-theme'),'light');
 await page.locator('#theme-toggle').click();assert.equal(await page.locator('html').getAttribute('data-theme'),'dark');await page.reload();await page.locator('#theme-toggle').waitFor();assert.equal(await page.locator('html').getAttribute('data-theme'),'dark');
 // Same-origin tabs synchronize preference changes.
 const tab=await context.newPage();await tab.goto(base);await tab.locator('#theme-toggle').click();await page.waitForFunction(()=>document.documentElement.dataset.theme==='light');await tab.close();
 await page.setViewportSize({width:390,height:844});assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));assert(await page.locator('#theme-toggle').isVisible());await page.locator('#theme-toggle').click();assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 assert.deepEqual(errors,[]);assert.deepEqual(external,[]);console.log('PASS: light styling, wording cleanup, selection, filters, orbit controls, chart, tooltip, system preference, saved preference, reload, cross-tab sync, mobile and no external browser requests');
 await context.close();
 // Browsers that deny storage still support switching themes for the session.
 const restricted=await browser.newContext({colorScheme:'light'});await restricted.addInitScript(()=>{Object.defineProperty(window,'localStorage',{get(){throw new DOMException('Denied','SecurityError')}})});const p=await restricted.newPage();await p.goto(base);await p.locator('#theme-toggle').click();assert.equal(await p.locator('html').getAttribute('data-theme'),'dark');await restricted.close();console.log('PASS: theme toggle with unavailable storage');
 }finally{await browser.close()}})().catch(error=>{console.error(error);process.exit(1)});
