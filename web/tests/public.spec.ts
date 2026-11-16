import {test, expect} from './fixtures';

for (const [path, title] of [['about', 'About'], ['sources', 'Sources'], ['methods', 'Methods & limitations'], ['contact', 'Contact & support'], ['privacy', 'Privacy']]) {
  test(`public ${path} page loads without catalog APIs or globe assets`, async ({page}) => {
    const workspaceRequests: string[] = [];
    page.on('request', request => {if (/\/api\/|\/cesium\/|\.worker-/.test(request.url())) workspaceRequests.push(request.url());});
    await page.goto(`/${path}`);
    await expect(page).toHaveTitle(`${title} · Apsis`);
    await expect(page.locator('main section:visible')).toHaveCount(1);
    await expect(page.locator('#information-nav [aria-current="page"]')).toHaveAttribute('href', `/${path}`);
    await expect(page.locator('.site-footer a')).toHaveCount(5);
    await page.setViewportSize({width: 390, height: 844});
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)).toBe(true);
    if (path === 'contact') {
      await expect(page.locator('form')).toHaveCount(0);
      await expect(page.locator('[data-page="contact"] [data-support-email]')).toHaveAttribute('href', 'mailto:apsis_support@ctrlplane.net');
    }
    expect(workspaceRequests).toEqual([]);
  });
}
