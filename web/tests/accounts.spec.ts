import {test, expect} from './fixtures';

test('anonymous API access excludes profiles, administration and review writes', async ({request}) => {
  expect((await request.get('/api/catalog')).status()).toBe(200);
  expect((await request.get('/api/auth/me')).status()).toBe(200);
  expect(await (await request.get('/api/auth/me')).json()).toEqual({user: null});
  for (const path of ['/api/profile', '/api/admin/users', '/api/investigations', '/api/investigations/saved-fixture']) expect((await request.get(path)).status()).toBe(401);
  expect((await request.post('/api/reviews', {data: {}})).status()).toBe(401);
});

test('local login, profile persistence, administrator user table and logout', async ({page}) => {
  await page.goto('/#profile');
  await page.locator('#login-username').fill('browser-admin');
  await page.locator('#login-password').fill('browser fixture administrator password');
  await page.locator('#sign-in [type="submit"]').click();
  await expect(page.locator('#profile-form')).toBeVisible();
  await expect(page.locator('#administration-tab')).toBeVisible();
  await page.locator('#my-profile-display_name').fill('CI Administrator');
  await page.locator('#my-profile-email').fill('ci@example.invalid');
  await page.locator('#profile-form [type="submit"]').click();
  await expect(page.locator('#profile-status')).toHaveText('Profile saved.');
  await page.reload();
  await expect(page.locator('#my-profile-display_name')).toHaveValue('CI Administrator');
  await page.locator('#administration-tab').click();
  await expect(page.locator('#admin-users')).toContainText('browser-admin');
  await page.locator('#account-button').click();
  await page.locator('#sign-out').click();
  await expect(page.locator('#sign-in')).toBeVisible();
  await expect(page.locator('#administration-tab')).toBeHidden();
  expect(await page.evaluate(async () => (await fetch('/api/profile')).status)).toBe(401);
});

test('email signup and recovery return to username sign-in', async ({page}) => {
  await page.route('**/api/auth/me', route => route.fulfill({json:{user:null,email_enabled:true}}));
  await page.route('**/api/auth/email', route => {
    const body = route.request().postDataJSON();
    return route.fulfill({json:body.code ? {username:'newuser'} : {accepted:true}});
  });
  await page.goto('/#profile');
  for (const reset of [false,true]) {
    await page.locator(reset?'#forgot':'#signup').click();
    await page.locator('#account-email').fill('person@example.invalid');
    await page.getByRole('button',{name:'Send code'}).click();
    await page.locator('#resend-code').click();
    await page.locator('#email-code').fill('fixture-code');
    if (!reset) await page.locator('#signup-name').fill('newuser');
    await page.locator('#email-password').fill('a long fixture password');
    await page.locator('#email-confirm').fill('a long fixture password');
    await page.locator('#email-account [type=submit]').click();
    await expect(page.locator('#login-username')).toHaveValue('newuser');
    await expect(page.locator('#profile-status')).toContainText(reset?'Password reset':'Account created');
  }
});
