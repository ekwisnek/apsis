// Run against a disposable instance seeded from internal/catalog/testdata.
const {chromium}=require('playwright');
const assert=require('node:assert/strict');
(async()=>{
 const browser=await chromium.launch({headless:true,args:['--no-sandbox','--use-gl=angle','--use-angle=swiftshader','--enable-unsafe-swiftshader']});
 try {
  const base=process.env.APSIS_URL||'http://apsis-enrichment-test:8080';
  const page=await browser.newPage({viewport:{width:1600,height:1000}});
  const errors=[],external=[];
  page.on('pageerror',error=>errors.push(error.message));
  page.on('console',message=>{if(message.type()==='error')errors.push(message.text())});
  await page.route('**/*',route=>{const url=route.request().url();if(url.startsWith('http')&&new URL(url).origin!==new URL(base).origin){external.push(url);return route.abort()}return route.continue()});
  await page.goto(base);
  // Disposable test instance only: provision this fixture administrator first.
  await page.locator('#account-button').click();
  await page.locator('#sign-in [name="username"]').fill(process.env.APSIS_TEST_USERNAME||'browser-admin');
  await page.locator('#sign-in [name="password"]').fill(process.env.APSIS_TEST_PASSWORD||'browser fixture administrator password');
  await page.locator('#sign-in button[type="submit"]').click();
  await page.locator('#profile-form').waitFor();
  await page.locator('#explore-tab').click();

  await page.waitForFunction(()=>/propagated/.test(document.getElementById('render-count').textContent));
  await page.locator('#search').fill('25544');
  await page.locator('#results button').first().click();
  await page.waitForSelector('.object-overview');
  assert.match(await page.locator('.object-overview').textContent(),/Object type/);
  assert.match(await page.locator('.object-overview').textContent(),/Sources differ/);
  assert.match(await page.locator('.object-overview').textContent(),/Operational/);
  assert(!(await page.locator('#source-comparison').evaluate(e=>e.open)));
  assert(!(await page.locator('#identifiers').evaluate(e=>e.open)));
  assert(!(await page.locator('#enrichment-review').evaluate(e=>e.open)));
  assert(!/MODULE_OWNER/.test(await page.locator('.object-overview').textContent()));
  await page.locator('#identifiers summary').first().click();
  assert(await page.getByText('Synthetic alternate',{exact:true}).first().isVisible());
  await page.locator('#source-comparison summary').first().click();
  assert(await page.locator('#source-comparison').getByText('OTHER',{exact:true}).first().isVisible());
  await page.locator('#enrichment-review summary').first().click();
  assert.match(await page.locator('#enrichment-review').textContent(),/identity requires review/);
  await page.locator('#enrichment-review .enrichment-provenance>details>summary').first().click();
  assert(await page.locator('#enrichment-review').getByText('MODULE_OWNER',{exact:true}).isVisible());
  assert((await page.locator('.scene').boundingBox()).height<=1100,'expanded sources keep the globe layout bounded');
  await page.screenshot({path:process.env.APSIS_SCREENSHOT||'/tmp/apsis-enrichment.png'});
  // No enrichment remains a useful, selectable object with its orbital data.
  await page.locator('#search').fill('900');
  await page.locator('#results button').first().click();
  await page.waitForFunction(()=>document.getElementById('enrichment').textContent.includes('No enrichment'));
  assert(await page.locator('#age').textContent());
  // Filters keep globe visibility and list membership in sync.
  await page.locator('#search').fill('');
  await page.locator('#filter-toggle').click();
  await page.locator('#type-filter').selectOption('Payload');
  assert.equal(await page.locator('#results button').count(),1);
  await page.waitForFunction(()=>document.getElementById('render-count').textContent.includes('1 shown'));
  await page.locator('#type-filter').selectOption('Unknown');
  assert.match(await page.locator('#results').textContent(),/unenriched/);
  await page.locator('#freshness-filter').selectOption('future');
  assert.equal(await page.locator('#results button').count(),0);
  await page.locator('[data-clear="type"]').click();await page.locator('[data-clear="freshness"]').click();
  await page.locator('#search').fill('25544');await page.locator('#results button').first().click();
  await page.waitForSelector('.object-overview');
  assert.match(await page.locator('.object-overview').textContent(),/Test Ownership Organization/);
  assert.match(await page.locator('.object-overview').textContent(),/Code: TEST/);
  // Historical elements alter only the selected record, at its own epoch.
  await page.waitForFunction(()=>document.querySelectorAll('#history [data-history]').length===2);
  await page.getByText('Orbital history & sources',{exact:true}).click();
  await page.locator('#history [data-history]').last().click();
  assert.match(await page.locator('#history-mode').textContent(),/selected object only/);
  assert.match(await page.locator('#clock').textContent(),/2026-10-01/);
  assert.match(await page.locator('#freshness').textContent(),/Stale at current UTC/);
  assert.match(await page.locator('#orbital-fields').textContent(),/15.100000/);
  await page.locator('#return-latest').click();
  assert.equal(await page.locator('#history-mode').textContent(),'');
  assert.match(await page.locator('#orbital-fields').textContent(),/15.500000/);
  // Approve, reject, and inspect the append-only evidence trail.
  await page.locator('#enrichment-review>summary').click();
  const form=page.locator('#enrichment-review form').first();
  const observation=await form.getAttribute('data-observation');
  await form.locator('..').locator('summary').first().click();
  await form.locator('[name="reason"]').fill('Synthetic evidence confirms this association');
  await form.locator('[data-review-action="approve"]').click();
  await page.waitForFunction(()=>document.getElementById('source-comparison').textContent.includes('Manually approved association'));
  await page.locator('#source-comparison>summary').click();
  const approved=page.locator(`form[data-observation="${observation}"]`);
  await approved.locator('..').locator('summary').first().click();
  await approved.locator('[name="reason"]').fill('Synthetic later evidence rejects association');
  await approved.locator('[data-review-action="reject"]').click();
  await page.waitForFunction(()=>document.getElementById('enrichment-review')?.textContent.includes('Manually rejected association'));
  await page.locator('#enrichment-review>summary').click();
  await page.locator(`[data-review-history="${observation}"]`).click();
  await page.waitForFunction(()=>document.querySelector('.decision-history')?.textContent.includes('Synthetic later evidence'));
  assert.match(await page.locator('.decision-history').textContent(),/Synthetic evidence confirms/);
  // A source failure does not prevent element details or leave a loading state.
  await page.route('**/api/objects/25544/enrichment',route=>route.fulfill({status:503,body:'unavailable'}));
  await page.locator('#search').fill('25544');await page.locator('#results button').first().click();
  await page.waitForFunction(()=>document.getElementById('enrichment').textContent.includes('Could not load enrichment'));
  assert(await page.locator('#age').textContent());
  assert.deepEqual(external,[]);
  assert.deepEqual(errors.filter(e=>!e.includes('503')),[]);
  // Layout remains usable with a narrow viewport.
  await page.setViewportSize({width:390,height:844});
  assert(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth));
  console.log('PASS: enriched overview, conflicting sources, collapsed disclosures, identifiers, isolated review facts, empty enrichment, source failure, filters, historical element selection, manual review audit, readable codes, mobile width, no upstream requests');
 }finally{await browser.close()}
})().catch(error=>{console.error(error);process.exit(1)});
