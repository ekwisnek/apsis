import {test as base, expect} from '@playwright/test';

// Check every page, popup and fetch in the context. Source links may be rendered,
// but tests must never follow them or contact data providers.
export const test = base.extend<{offlineGuard: void}>({
  offlineGuard: [async ({context, page, baseURL}, use, testInfo) => {
    const external: string[] = [], errors: string[] = [];
    await context.route('**/*', route => {
      const url = route.request().url();
      if (/^https?:/.test(url) && new URL(url).origin !== new URL(baseURL!).origin) {
        external.push(url); return route.abort();
      }
      return route.continue();
    });
    const watch = (p: typeof page) => p.on('pageerror', error => errors.push(error.message));
    context.pages().forEach(watch);
    context.on('page', watch);
    await use();
    await testInfo.attach('browser-diagnostics', {body: JSON.stringify({external, errors}, null, 2), contentType: 'application/json'});
    expect(external, 'No external browser requests').toEqual([]);
    expect(errors, 'No uncaught browser errors').toEqual([]);
  }, {auto: true}],
});
export {expect};
