import {test,expect} from './fixtures';

test('object radio metadata carries SatNOGS credit, source citations and a portable licensed download',async({page})=>{
 await page.goto('/');await expect(page.locator('#render-count')).toContainText('2 propagated');
 await page.locator('#search').fill('25544');await page.locator('#results button').first().click();
 const details=page.locator('#satnogs-details');await expect(details).toBeVisible();
 await details.locator(':scope > summary').click();
 await expect(details).toContainText('CI satellite metadata');await expect(details).toContainText('CI alternate name');
 await expect(details).toContainText('CI VHF telemetry');await expect(details).toContainText('145,825,000 Hz');
 await expect(details).toContainText('AFSK');await expect(details).toContainText('SatNOGS contributors / Libre Space Foundation');
 await expect(details.getByRole('link',{name:'CC BY-SA 4.0'})).toHaveAttribute('href','https://creativecommons.org/licenses/by-sa/4.0/');
 await expect(details).not.toContainText('FOLLOW ID ONLY');await expect(details).not.toContainText('FOLLOW ID RADIO');
 await expect(details).toContainText('Some transmitter satellite identifiers conflict');
 const downloadPromise=page.waitForEvent('download');await details.getByRole('link',{name:'Download SatNOGS JSON with attribution'}).click();
 const download=await downloadPromise;expect(download.suggestedFilename()).toBe('apsis-satnogs-25544.json');
 const stream=await download.createReadStream(),chunks:Buffer[]=[];for await(const chunk of stream!)chunks.push(chunk);
 const data=JSON.parse(Buffer.concat(chunks).toString());expect(data.attribution.license_id).toBe('CC-BY-SA-4.0');expect(data.attribution.changes).toContain('normalizes');
 expect(data.satellites[0].original.citation).toBe('https://example.invalid/satellite-source');
 expect(data.identity_conflicts).toBe(1);
 for(const record of [...data.satellites,...data.transmitters]){expect(record.attribution.license_id).toBe('CC-BY-SA-4.0');expect(record.provenance.sha256).toMatch(/^[a-f0-9]{64}$/)}
 await page.setViewportSize({width:390,height:844});
 await expect(details).toBeVisible();
 expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
 // This view is independent of captured orbital evidence and catalog filters.
 const catalog=await (await page.request.get('/api/catalog')).json();expect(catalog).toHaveLength(2);
});

test('delayed SatNOGS metadata cannot replace the next selected object',async({page})=>{
 await page.route('**/api/objects/25544/satnogs',async route=>{const response=await route.fetch();await new Promise(resolve=>setTimeout(resolve,800));await route.fulfill({response})});
 await page.goto('/');await expect(page.locator('#render-count')).toContainText('2 propagated');
 await page.locator('#search').fill('25544');await page.locator('#results button').first().click();
 await page.locator('#search').fill('900');await page.locator('#results button').first().click();
 await expect(page.locator('#satnogs-details')).toContainText('OTHER OBJECT');
 await page.waitForTimeout(1000);await expect(page.locator('#satnogs-details')).not.toContainText('CI satellite metadata');
});
