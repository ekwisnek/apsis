import {test,expect} from './fixtures';

test('DISCOS shows derived bands with compact expandable attribution and no raw download',async({page})=>{
 await page.goto('/');await expect(page.locator('#render-count')).toContainText('2 propagated');
 await page.locator('#search').fill('25544');await page.locator('#results button').first().click();
 const details=page.locator('#discos-details');await expect(details).toBeVisible();
 await details.locator(':scope > summary').click();
 await expect(details).toContainText('1,000–<10,000 kg');await expect(details).toContainText('10 m or more');
 await expect(details).toContainText('source association(s) withheld');
 await expect(details).not.toContainText('SYNTHETIC PRIVATE ORIGINAL');await expect(details).not.toContainText('1234.567');
 const attribution=details.locator('.enrichment-provenance');
 await expect(attribution).not.toHaveAttribute('open','');
 await attribution.locator('summary').click();await expect(attribution).toHaveAttribute('open','');
 await expect(attribution).toContainText("We acknowledge ESA's efforts");
 await expect(details.locator('a[download]')).toHaveCount(0);
 const response=await page.request.get('/api/objects/25544/discos?download=1');const data=await response.json();
 expect(data.attribution.notice).toContain('For providing our services');expect(JSON.stringify(data)).not.toContain('1234.567');
 await page.setViewportSize({width:390,height:844});expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
});

test('DISCOS responses cannot overwrite the next object selection',async({page})=>{
 await page.route('**/api/objects/25544/discos',async route=>{const response=await route.fetch();await new Promise(resolve=>setTimeout(resolve,800));await route.fulfill({response})});
 await page.goto('/');await expect(page.locator('#render-count')).toContainText('2 propagated');
 await page.locator('#search').fill('25544');await page.locator('#results button').first().click();
 await page.locator('#search').fill('900');await page.locator('#results button').first().click();
 await page.waitForTimeout(1000);await expect(page.locator('#discos-details')).toHaveCount(0);
});
