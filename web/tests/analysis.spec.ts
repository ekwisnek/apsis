import {test, expect} from './fixtures';

test('retained history is captured, exported and reproduced without overwriting evidence', async ({page}) => {
  await page.goto('/');
  await expect(page.locator('#render-count')).toContainText('2 propagated');
  await page.locator('#search').fill('25544');
  await page.locator('#results button').first().click();
  await page.locator('#analyze-object').click();
  await expect(page.locator('#analysis-history-chart')).toBeVisible();
  await expect(page.locator('#analysis-history-chart circle')).toHaveCount(2);
  await page.locator('#investigation-panel > summary').click();
  await page.locator('#investigation-title').fill('CI retained history');
  await page.locator('#investigation-capture').click();
  await expect(page.locator('#investigation-run option')).toHaveCount(1);
  const downloadPromise = page.waitForEvent('download');
  await page.locator('#investigation-export').click();
  const download = await downloadPromise;
  expect(download.suggestedFilename()).toMatch(/\.apsis\.json$/);
  const stream = await download.createReadStream();
  const chunks: Buffer[] = []; for await (const chunk of stream!) chunks.push(chunk);
  const saved = JSON.parse(Buffer.concat(chunks).toString());
  expect(saved.format).toBe('apsis-investigation');
  expect(saved.runs).toHaveLength(1);
  await page.locator('#investigation-reproduce').click();
  await expect(page.locator('#investigation-run option')).toHaveCount(2);
  await page.locator('#explore-tab').click();
  await expect(page.locator('#search')).toHaveValue('25544');
});
