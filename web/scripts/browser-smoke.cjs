// Run against a local instance containing an imported catalog.
const {chromium}=require('playwright');
const assert=require('node:assert/strict');
(async()=>{
 const browser=await chromium.launch({headless:true,args:['--no-sandbox','--use-gl=angle','--use-angle=swiftshader','--enable-unsafe-swiftshader']});
 try {
  const base=process.env.APSIS_URL||'http://app:8080';
  const page=await browser.newPage({viewport:{width:1600,height:1000}});
  const errors=[],external=[];
  page.on('pageerror',error=>errors.push(error.message));
  page.on('console',message=>{if(message.type()==='error')errors.push(message.text())});
  await page.route('**/*',route=>{const url=route.request().url();if(url.startsWith('http')&&new URL(url).origin!==new URL(base).origin){external.push(url);return route.abort()}return route.continue()});
  await page.goto(base);
  await page.waitForFunction(()=>/\d.*propagated/.test(document.getElementById('render-count').textContent),{},{timeout:60000});
  assert(Number((await page.locator('#count').textContent()).replaceAll(',',''))>0);
  await page.locator('#snapshot').click();
  await page.waitForTimeout(2000);
  await page.locator('#results button').first().click();
  await page.waitForFunction(()=>document.querySelector('#history .observation'));
  assert(await page.locator('#age').textContent());
  await page.locator('#search').fill('25544');
  await page.locator('#results button').first().click();
  assert.match(await page.locator('#details').textContent(),/NORAD 25544/);
  if(process.env.APSIS_REQUIRE_ENRICHMENT){
   await page.waitForSelector('.object-overview');
   assert.match(await page.locator('.object-overview').textContent(),/Payload/);
   assert(!(await page.locator('#source-comparison').evaluate(e=>e.open)));
   assert.match(await page.locator('#source-comparison').textContent(),/celestrak.org/);
   const fallback=page.locator('.object-overview .country-flag');
   assert.equal(await fallback.getAttribute('data-country-flag'),'generic');
   assert.match(await fallback.getAttribute('alt'),/Generic flag/);
   await fallback.scrollIntoViewIfNeeded();await page.waitForFunction(()=>{const img=document.querySelector('.object-overview .country-flag');return img?.complete&&img.naturalWidth>0});
   await page.locator('#search').fill('900');await page.locator('#results button').first().click();
   await page.waitForSelector('.object-overview .country-flag[data-country-flag="us"]');
   const national=page.locator('.object-overview .country-flag');await national.scrollIntoViewIfNeeded();
   await page.waitForFunction(()=>{const img=document.querySelector('.object-overview .country-flag');return img?.complete&&img.naturalWidth>0});
   assert.match(await national.getAttribute('alt'),/United States/);
   assert.match(await page.locator('.object-overview').textContent(),/Code: US/);
   await page.screenshot({path:(process.env.APSIS_SCREENSHOT||'/tmp/apsis-browser-smoke.png').replace(/[^/]+$/,'country-flag.png')});
   await page.locator('#search').fill('25544');await page.locator('#results button').first().click();await page.waitForSelector('.object-overview .country-flag');

  }
  // Freshness guidance is disclosed beside the age, not permanently rendered.
  assert(!(await page.locator('#age-tooltip').isVisible()));
  await page.locator('#age-info').hover();
  assert(await page.locator('#age-tooltip').isVisible());
  assert.match(await page.locator('#age-tooltip').textContent(),/do not guarantee positional accuracy/);
  await page.locator('header').hover();
  assert(!(await page.locator('#age-tooltip').isVisible()));
  await page.locator('#age-info').focus();
  assert(await page.locator('#age-tooltip').isVisible());
  await page.keyboard.press('Escape');
  assert(!(await page.locator('#age-tooltip').isVisible()));
  await page.locator('#age-info').click();
  assert(await page.locator('#age-tooltip').isVisible());
  await page.locator('header').click();
  assert(!(await page.locator('#age-tooltip').isVisible()));
  // All four metadata filters use confirmed facts and intersect consistently.
  const catalog=await (await page.request.get(base+'/api/catalog')).json();
  const fields=['ownership','owner','operational_status','launch_year'];
  const target=catalog.find(r=>fields.every(field=>r.facets[field]?.length));
  assert(target,'catalog has an object with all filter facets');
  await page.locator('#search').fill('');await page.locator('#filter-toggle').click();
  assert((await page.locator('.scene').boundingBox()).height<=page.viewportSize().height,'expanded filters preserve the globe layout');
  let applied=[];
  for(const field of fields){
   await page.locator(`#${field}-filter`).selectOption(target.facets[field][0]);applied.push(field);
   const expected=catalog.filter(r=>applied.every(key=>r.facets[key]?.includes(target.facets[key][0]))).length;
   assert.match(await page.locator('#result-count').textContent(),new RegExp(`${expected.toLocaleString()} matches$`));
  }
  assert.equal(await page.locator('#filter-chips button').count(),4);
  const selectedLabel=await page.locator('#ownership-filter option:checked').textContent();
  if(target.facets.ownership[0]==='US')assert.match(selectedLabel,/United States/);
  for(const field of fields)await page.locator(`[data-clear="${field}"]`).click();
  assert.equal(await page.locator('#filter-chips button').count(),0);
  assert.match(await page.locator('#result-count').textContent(),new RegExp(`${catalog.length.toLocaleString()} matches$`));
  await page.setViewportSize({width:390,height:844});
  assert(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth));
  await page.locator('#age-info').click();
  const tooltip=await page.locator('#age-tooltip').boundingBox();assert(tooltip&&tooltip.x>=0&&tooltip.x+tooltip.width<=390);
  await page.keyboard.press('Escape');await page.setViewportSize({width:1600,height:1000});
  await page.locator('#filter-toggle').click();
  await page.locator('#age-info').hover();
  await page.screenshot({path:(process.env.APSIS_SCREENSHOT||'/tmp/apsis-browser-smoke.png').replace(/[^/]+$/,'age-help.png')});
  await page.locator('header').hover();
  await page.waitForTimeout(1500);
  const first=await page.locator('#clock').textContent();
  await page.waitForTimeout(1500);
  assert.notEqual(await page.locator('#clock').textContent(),first,'simulation clock advances');
  await page.locator('#pause').click();
  const paused=await page.locator('#clock').textContent();
  await page.waitForTimeout(1500);
  assert.equal(await page.locator('#clock').textContent(),paused,'pause freezes time');
  assert.equal(await page.locator('.site-footer a').count(),5);
  assert.equal(await page.locator('.site-footer a[href="/sources"]').getAttribute('target'),'_blank');
  const opened=page.waitForEvent('popup');await page.locator('.site-footer a[href="/sources"]').click();const information=await opened;await information.waitForFunction(()=>document.title==='Sources · Apsis');assert(await page.locator('#globe').count());await information.close();
  assert.deepEqual(external,[],'no upstream requests');
  assert.deepEqual(errors,[],'no browser or CSP errors');
  await page.screenshot({path:process.env.APSIS_SCREENSHOT||'/tmp/apsis-browser-smoke.png'});
  console.log('PASS: globe startup, catalog propagation, selection, search, provenance, advancing clock, pause, age tooltip, metadata filter intersections, country and generic flags, mobile layout, no upstream requests, no browser errors');
  console.log('Rendered:',await page.locator('#render-count').textContent());
 } finally {await browser.close()}
})().catch(error=>{console.error(error);process.exit(1)});
