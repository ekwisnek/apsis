import {test, expect} from './fixtures';

test('catalog propagates, animates, filters and selects retained objects', async ({page}) => {
  await page.goto('/');
  await expect(page.locator('#render-count')).toContainText('2 propagated');
  const initialClock = await page.locator('#clock').textContent();
  await expect.poll(() => page.locator('#clock').textContent()).not.toBe(initialClock);
  await page.locator('#pause').click();
  await expect(page.locator('#pause')).toHaveText('Resume');
  await page.locator('#search').fill('25544');
  await page.locator('#results button').first().click();
  await expect(page.locator('#details')).toContainText('NORAD 25544');
  await expect(page.locator('.object-overview')).toContainText('Sources differ');
  await expect(page.locator('.object-overview')).toContainText('Operational');
  await expect(page.locator('#age')).not.toBeEmpty();
  await page.locator('#age-info').click();
  await expect(page.locator('#age-tooltip')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.locator('#age-tooltip')).toBeHidden();
  await page.locator('#orbit-controls > summary').click();
  await page.locator('#orbits-none').click();
  await expect(page.locator('#render-count')).toContainText('0 shown');
  await expect(page.locator('#selection-filtered')).toContainText('hidden');
  await page.locator('#orbit-options input[value="LEO"]').check();
  await expect(page.locator('#render-count')).toContainText('2 shown');
  await page.locator('#orbits-all').click();
  await page.locator('#search').fill('no-such-object');
  await expect(page.locator('#results button')).toHaveCount(0);
  await expect(page.locator('#result-count')).toHaveText('0 matches');
});

test('theme preference persists and the compact header fits mobile', async ({page}) => {
  await page.goto('/');
  await expect(page.locator('#render-count')).toContainText('2 propagated');
  await page.getByRole('button', {name: 'Switch to light mode', exact: true}).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  for (const width of [390, 320]) {
    await page.setViewportSize({width, height: 844});
    await expect(page.getByRole('link', {name: 'Apsis home', exact: true})).toBeVisible();
    await expect(page.locator('#analysis-tab')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  }
});
