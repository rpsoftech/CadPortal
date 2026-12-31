import { expect, test } from '@playwright/test';
import { SESSION_KEY, admin } from './auth';

// White label: a firm's name, colours and logo set in Settings show on the sign-in page of someone who
// is not signed in, in the tab and in the installed app. The neutral brand is put back at the end.

test('Settings: a firm sets its brand, and the sign-in page shows it', async ({
  page,
  browser,
}) => {
  await admin(page);
  await page.goto('/settings');
  const save = async () => {
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.getByText('Settings saved')).toBeVisible();
  };

  try {
    // A real PNG, made by the server itself.
    const png = await (await page.request.get('/api/v1/brand/images/icon-512.png')).body();
    await page.getByLabel('Firm name').fill('Silver Line Exports');
    await page.getByLabel('Brand colour', { exact: true }).fill('#003366');
    await page
      .getByLabel('Logo on the sign-in page file')
      .setInputFiles({ name: 'logo.png', mimeType: 'image/png', buffer: png });
    await expect(page.getByRole('img', { name: 'Logo on the sign-in page' })).toBeVisible();
    await expect(page.getByLabel('Firm name')).toHaveValue('Silver Line Exports');
    await save();
    await expect(page.getByRole('link', { name: 'Silver Line Exports, home' })).toBeVisible();

    const other = await browser.newContext();
    try {
      const visitor = await other.newPage();
      const problems: string[] = [];
      visitor.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
      await visitor.goto('/login');
      const logo = visitor.getByRole('img', { name: 'Silver Line Exports' });
      await expect(logo).toBeVisible();
      expect(await logo.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(512);
      await expect(visitor.locator('mat-toolbar')).toHaveCSS('background-color', 'rgb(0, 51, 102)');
      const href = await visitor.locator('link[rel=manifest]').getAttribute('href');
      const manifest = await (await visitor.request.get(href!)).json();
      expect(manifest.name).toBe('Silver Line Exports');
      expect(
        manifest.icons.map((i: { sizes: string; purpose: string }) => [i.sizes, i.purpose]),
      ).toEqual([
        ['192x192', 'any'],
        ['512x512', 'any'],
        ['512x512', 'maskable'],
      ]);
      for (const icon of manifest.icons)
        expect((await visitor.request.get(icon.src)).ok()).toBe(true);
      expect(problems).toEqual([]);
    } finally {
      await other.close();
    }

    await page.getByRole('button', { name: 'Remove Logo on the sign-in page' }).click();
    await expect(page.getByRole('img', { name: 'Logo on the sign-in page' })).toHaveCount(0);
    await page.getByLabel('Firm name').fill('');
    await page.getByLabel('Brand colour', { exact: true }).fill('#37474f');
    await save();
    await expect(page.getByRole('link', { name: 'CAD Portal, home' })).toBeVisible();
  } finally {
    // Also after a failure in the middle: the other tests expect the neutral brand.
    const codes = await page.evaluate(async (key) => {
      const { token } = JSON.parse(sessionStorage.getItem(key)!);
      const headers = { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' };
      const body = JSON.stringify({ firm_name: '', brand_color: '', brand_text_color: '' });
      const replies = [
        await fetch('/api/v1/settings', { method: 'PUT', headers, body }),
        await fetch('/api/v1/settings/brand/logo', { method: 'DELETE', headers }),
      ];
      return replies.map((r) => r.status);
    }, SESSION_KEY);
    expect(codes).toEqual([200, 200]);
  }
});
