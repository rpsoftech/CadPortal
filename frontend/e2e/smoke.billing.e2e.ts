import { Page, expect, test } from '@playwright/test';
import { SESSION_KEY, admin, signInViaForm } from './auth';

// Billing (estimate slips): a bill with two lines, its totals, the printed slip, cancel and bring back,
// and opening stock on a phone. Needs only the master categories, so it may run first.

const line = (page: Page, n: number) => page.getByRole('group', { name: `Line ${n}`, exact: true });

async function weights(page: Page, n: number, net: string, touch: string, wastage: string) {
  const l = line(page, n);
  await l.getByLabel('Gross g').fill(net);
  await l.getByLabel('Net g').fill(net);
  await l.getByLabel('Touch %').fill(touch);
  await l.getByLabel('Wastage %').fill(wastage);
}

test('a bill: type the lines, save, print the slip, cancel and bring back', async ({ page }) => {
  await admin(page);
  const party = `Bill party ${Date.now()}`;
  await page.goto('/billing');
  await page.getByRole('link', { name: 'New bill' }).click();
  await page.getByLabel('Party name').fill(party);

  await line(page, 1).getByRole('combobox', { name: 'Item', exact: true }).fill('Chain');
  await weights(page, 1, '100', '91.6', '3');
  const value = line(page, 1).getByLabel('Labour value');
  await value.fill('50');
  await expect(line(page, 1)).toContainText('Rs per gram net');
  await expect(line(page, 1)).toContainText('94.600');
  await expect(line(page, 1)).toContainText('5000.00');

  // Enter in the last box starts the next line
  await value.press('Enter');
  await expect(line(page, 2).getByRole('combobox', { name: 'Item', exact: true })).toBeFocused();
  await line(page, 2).getByRole('combobox', { name: 'Item', exact: true }).fill('Ring');
  await weights(page, 2, '10', '91.6', '3');

  const totals = page.getByRole('region', { name: 'Totals' });
  await expect(totals).toContainText('104.060');
  await expect(totals).toContainText('5000.00');

  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/Bill EST-\d{4}/);
  await expect(totals).toContainText('104.060');

  const [dl] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('button', { name: 'Print slip' }).click(),
  ]);
  expect(dl.suggestedFilename()).toMatch(/^EST-\d{4}\.pdf$/);

  page.once('dialog', (d) => void d.accept());
  await page.getByRole('button', { name: 'Cancel bill' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toContainText('(cancelled)');
  await expect(page.getByRole('button', { name: 'Save', exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Bring back' }).click();
  await expect(page.getByRole('button', { name: 'Cancel bill' })).toBeVisible();

  await page.goto('/billing?kind=sale');
  await page.getByLabel('Search number, party or notes').fill(party);
  await expect(page.getByRole('table', { name: 'Bills' }).locator('tbody tr')).toHaveCount(1);
  await expect(page.getByRole('table', { name: 'Bills' })).toContainText('104.060');
});

test('opening stock on a phone: category and pieces are needed, and nothing scrolls sideways', async ({
  page,
}) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await admin(page);
  await page.goto('/billing/new/opening');
  await expect(page.getByLabel('Party name')).toHaveCount(0);
  await weights(page, 1, '50', '92.5', '');
  await line(page, 1).getByRole('combobox', { name: 'Metal' }).click();
  await page.getByRole('option', { name: 'Silver' }).click();
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('not complete');

  // by keyboard: the empty field's label sits over the middle of the box
  await line(page, 1).getByRole('combobox', { name: 'Category' }).press('Enter');
  await page.getByRole('option', { name: 'Rings', exact: true }).click();
  await line(page, 1).getByLabel('Pieces').fill('4');
  const width = () => page.evaluate(() => document.documentElement.scrollWidth);
  expect(await width()).toBeLessThanOrEqual(375);

  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/Opening stock OPN-\d{4}/);
  // the empty name took the category's
  await expect(line(page, 1).getByRole('combobox', { name: 'Item', exact: true })).toHaveValue(
    'Rings',
  );
  await expect(page.getByRole('region', { name: 'Totals' })).toContainText('46.250');
  expect(await width()).toBeLessThanOrEqual(375);
});

test('reception makes a bill, and sees no purchases or opening stock', async ({
  page,
  browser,
}) => {
  await admin(page);
  const email = `e2e-reception-${Date.now()}@example.com`;
  const password = `Pw-${crypto.randomUUID()}`;
  const made = await page.evaluate(
    async ([key, body]) => {
      const token = JSON.parse(sessionStorage.getItem(key)!).token;
      const r = await fetch('/api/v1/users', {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body,
      });
      return r.status;
    },
    [SESSION_KEY, JSON.stringify({ email, name: 'E2E reception', role: 'reception', password })],
  );
  expect(made).toBe(201);

  const context = await browser.newContext();
  const stall = await context.newPage();
  await signInViaForm(stall, email, password, 'Exhibitions');
  await stall.getByRole('link', { name: 'Billing', exact: true }).click();
  await expect(stall.getByRole('heading', { level: 1 })).toHaveText('Billing');
  await expect(stall.getByRole('link', { name: 'Purchases' })).toHaveCount(0);
  await expect(stall.getByRole('link', { name: 'Opening stock' })).toHaveCount(0);

  await stall.getByRole('link', { name: 'New bill' }).click();
  await stall.getByLabel('Party name').fill('Stall customer');
  await line(stall, 1).getByRole('combobox', { name: 'Item', exact: true }).fill('Chain');
  await weights(stall, 1, '100', '91.6', '3');
  await stall.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(stall.getByRole('heading', { level: 1 })).toHaveText(/Bill EST-\d{4}/);
  const [dl] = await Promise.all([
    stall.waitForEvent('download'),
    stall.getByRole('button', { name: 'Print slip' }).click(),
  ]);
  expect(dl.suggestedFilename()).toMatch(/^EST-\d{4}\.pdf$/);
  await context.close();
});

test('stock: opening stock less a bill', async ({ page }) => {
  await admin(page);
  const item = `Stock item ${Date.now()}`;
  for (const [kind, pieces, net] of [
    ['opening', '10', '100'],
    ['sale', '4', '30'],
  ]) {
    await page.goto(`/billing/new/${kind}`);
    if (kind === 'sale') await page.getByLabel('Party name').fill('Stock party');
    else {
      await line(page, 1).getByRole('combobox', { name: 'Category' }).press('Enter');
      await page.getByRole('option', { name: 'Rings', exact: true }).click();
    }
    await line(page, 1).getByRole('combobox', { name: 'Item', exact: true }).fill(item);
    await line(page, 1).getByLabel('Pieces').fill(pieces);
    await weights(page, 1, net, '91.6', '3');
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(/(OPN|EST)-\d{4}/);
  }
  await page.goto('/billing');
  await page.getByRole('link', { name: 'Stock', exact: true }).click();
  await page.getByLabel('Find an item or purity').fill(item);
  const row = page.getByRole('table', { name: 'Stock' }).locator('tbody tr');
  await expect(row).toHaveCount(1);
  await expect(row.locator('td').nth(3)).toHaveText('6');
  await expect(row).toContainText('70.000');
  await expect(row).toContainText('64.120');
});
