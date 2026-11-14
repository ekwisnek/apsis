const {chromium}=require('playwright'),assert=require('node:assert/strict');
(async()=>{const browser=await chromium.launch({args:['--no-sandbox','--use-gl=angle','--use-angle=swiftshader','--enable-unsafe-swiftshader']});try{
 const base=process.env.APSIS_URL||'http://app:8080',page=await browser.newPage({viewport:{width:1600,height:1000}}),errors=[],external=[];
 page.on('pageerror',e=>errors.push(e.message));
 await page.route('**/*',async route=>{const url=route.request().url();if(url.startsWith('http')&&new URL(url).origin!==new URL(base).origin){external.push(url);return route.abort()}
 // Expose the widget in this test response only; production has no test hook.
 if(/\/assets\/main-.*\.js$/.test(url)){const response=await route.fetch();const source=await response.text(),pattern=/new ([\w$]+)\("globe",/;assert(pattern.test(source));return route.fulfill({response,body:source.replace(pattern,'globalThis.__testGlobe=new $1("globe",')})}return route.continue()});
 await page.route('**/api/objects/25544/history',async route=>{const response=await route.fetch(),rows=await response.json();const h=structuredClone(rows[0]);h.element_id=100000001;h.epoch=new Date(Date.parse(h.epoch)-86400000).toISOString();h.omm.EPOCH=h.epoch;h.omm.MEAN_MOTION=2;h.omm.ECCENTRICITY=0.5;rows.push(h);await route.fulfill({response,json:rows})});
 await page.goto(base);await page.waitForFunction(()=>/[1-9][0-9,]* propagated/.test(document.querySelector('#render-count').textContent),{},{timeout:60000});
 const catalog=await (await page.request.get(base+'/api/catalog')).json();
 await page.evaluate(count=>{const primitives=__testGlobe.scene.primitives;for(let i=0;i<primitives.length;i++){const p=primitives.get(i);if(p.length===count&&typeof p.get==='function'){globalThis.__testPoints=p;break}}},catalog.length);
 const visible=()=>page.evaluate(()=>{let count=0;for(let i=0;i<__testPoints.length;i++)if(__testPoints.get(i).show)count++;return count});
 const initial=await visible();assert(initial>0);
 await page.locator('#orbit-controls > summary').click();assert.equal(await page.locator('#orbit-options input:checked').count(),6);
 const counts=Object.fromEntries(await page.locator('[data-orbit-count]').evaluateAll(nodes=>nodes.map(n=>[n.dataset.orbitCount,Number(n.textContent.replaceAll(',',''))])));assert.equal(Object.values(counts).reduce((a,b)=>a+b,0),catalog.length);
 await page.locator('#orbits-none').click();assert.equal(await visible(),0);assert.match(await page.locator('#result-count').textContent(),/^0 matches$/);
 await page.locator('#orbit-options input[value="LEO"]').check();assert.equal(Number((await page.locator('#result-count').textContent()).match(/[\d,]+(?= matches$)/)[0].replaceAll(',','')),counts.LEO);
 const leoVisible=await visible();assert(leoVisible>0);
 await page.locator('#orbit-options input[value="GEO"]').check();assert((await visible())>=leoVisible);assert.equal(await page.locator('#orbit-options input:checked').count(),2);
 await page.locator('#orbit-options input[value="LEO"]').uncheck();assert(await visible()<initial);
 await page.locator('#orbits-all').click();assert.equal(await visible(),initial);
 // Selection preserves class color, adds outline, then restores normal size.
 await page.locator('#search').fill('25544');await page.locator('#results button').first().click();const index=catalog.findIndex(r=>r.id===25544);
 const selected=await page.evaluate(i=>{const p=__testPoints.get(i);return {size:p.pixelSize,outline:p.outlineWidth,color:p.color.toCssHexString()}},index);assert.equal(selected.size,9);assert.equal(selected.outline,2);assert.equal(selected.color,'#71d6d0');
 await page.locator('#details summary').filter({hasText:'Orbital history & sources'}).click();await page.locator('#history [data-history="100000001"]').click();assert.equal(await page.evaluate(i=>__testPoints.get(i).color.toCssHexString(),index),'#df8cce');
 await page.locator('#orbit-options input[value="HEO"]').uncheck();assert.match(await page.locator('#selection-filtered').textContent(),/hidden/);await page.locator('#return-latest').click();assert.equal(await page.evaluate(i=>__testPoints.get(i).color.toCssHexString(),index),'#71d6d0');assert.equal(await page.evaluate(i=>__testPoints.get(i).show,index),true);await page.locator('#orbits-all').click();
 await page.locator('#orbit-options input[value="LEO"]').uncheck();assert.match(await page.locator('#selection-filtered').textContent(),/hidden/);assert.equal(await page.evaluate(i=>__testPoints.get(i).show,index),false);
 await page.locator('#orbits-all').click();await page.locator('#search').fill('');await page.locator('#results button').first().click();const restored=await page.evaluate(i=>{const p=__testPoints.get(i);return {size:p.pixelSize,outline:p.outlineWidth,color:p.color.toCssHexString()}},index);assert.equal(restored.size,3);assert.equal(restored.outline,0);assert.equal(restored.color,'#71d6d0');
 assert.equal(await page.locator('#orbit-legend span').count(),6);if(process.env.APSIS_SCREENSHOT)await page.screenshot({path:process.env.APSIS_SCREENSHOT});
 await page.setViewportSize({width:390,height:844});assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));assert.deepEqual(errors,[]);assert.deepEqual(external,[]);
 console.log('PASS: default all, none, single/multiple orbit classes, catalog counts, actual point visibility, class colors, selection/restoration, hidden selection, mobile and offline');console.log('Classes:',counts);
 }finally{await browser.close()}})().catch(error=>{console.error(error);process.exit(1)});
