import { expect, test } from '@playwright/test';
import { SESSION_KEY, admin } from './auth';

// The chat bot through the web container: the webhooks as the WhatsApp server calls them, and the chat
// showing on an open screen by itself. No WhatsApp server here, so the bot's answers stay waiting to be
// sent. Its flow and chat stay for the accessibility scans.

const SECRET = 'e2e-webhook-secret-0001';

test('Chat bot: a visitor writes, and the open Chats tab shows it as it happens', async ({
  page,
}) => {
  // New names each time, so a retry does not meet the chat of the try before.
  const run = Date.now();
  const code = `E2E${run}`;
  const who = `Ravi E2E ${run}`;
  const visitor = `9198${String(run).slice(-8)}`;
  await admin(page);
  const made = await page.evaluate(
    async ([key, secret, code]) => {
      const { token } = JSON.parse(sessionStorage.getItem(key)!);
      const headers = { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' };
      const put = await fetch('/api/v1/chatbot/settings', {
        method: 'PUT',
        headers,
        body: JSON.stringify({ secret }),
      });
      const flow = await fetch('/api/v1/chatbot/flows', {
        method: 'POST',
        headers,
        body: JSON.stringify({
          name: 'E2E stall',
          on: true,
          trigger_code: code,
          graph: {
            start: 'ask',
            nodes: [
              { id: 'ask', type: 'question', text: 'Which city are you from?', x: 40, y: 40 },
              { id: 'person', type: 'handoff', text: 'Someone will reply soon.', x: 340, y: 40 },
            ],
            edges: [{ from: 'ask', to: 'person' }],
            settings: {},
          },
        }),
      });
      return { put: put.status, flow: flow.status, id: (await flow.json()).id as number };
    },
    [SESSION_KEY, SECRET, code],
  );
  expect(made).toMatchObject({ put: 200, flow: 200 });

  let n = 0;
  const write = async (text: string, secret = SECRET) =>
    page.request.post('/api/v1/public/whatsapp/incoming', {
      headers: { 'X-Webhook-Secret': secret },
      data: { message_id: `E2E-${run}-${n++}`, from: visitor, name: who, text },
    });
  expect((await write(`Hi (${code})`, 'not-the-right-secret')).status()).toBe(401);

  await page.goto('/chatbot');
  await page.getByRole('tab', { name: 'Chats' }).click();
  await expect(page.getByRole('list', { name: 'Chats' })).toBeVisible();
  expect(await (await write(`Hi (${code})`)).json()).toEqual({ ok: true, handled: 'started' });

  // Nothing is pressed: the open screen finds it.
  const chat = page.getByRole('button', { name: who });
  await expect(chat).toContainText('Which city are you from?', { timeout: 15_000 });
  await chat.click();
  const lines = page.getByRole('list', { name: 'Chat, oldest first' }).getByRole('listitem');
  await expect(lines).toHaveCount(2);
  await expect(lines.nth(1)).toContainText('Waiting to be sent');

  expect((await (await write('Surat')).json()).handled).toBe('handoff');
  await expect(lines).toHaveCount(4, { timeout: 15_000 });
  await page.getByRole('checkbox', { name: 'Only chats waiting for a person' }).check();
  await expect(chat).toContainText('Waiting for a person');
  await page.getByRole('button', { name: 'Hand back to the bot' }).click();
  await expect(chat).toHaveCount(0, { timeout: 15_000 });

  // The flow's page: the counts on the canvas and the same chat below it.
  await page.goto(`/chatbot/flows/${made.id}`);
  await expect(page.locator('svg g.box .reached').first()).toHaveText(/[1-9]/);
  await expect(page.getByRole('button', { name: who })).toBeVisible();

  // A choice's link follows its new id, and goes with the choice when it is removed: both can be saved.
  const saved = page.getByText('Flow saved');
  const save = async () => {
    await page.getByRole('button', { name: 'Save the flow' }).click();
    await expect(saved).toBeVisible();
    await page.getByRole('button', { name: 'OK' }).click();
    await expect(saved).toHaveCount(0);
  };
  await page.getByRole('button', { name: 'Add a choice' }).click();
  await page.getByRole('textbox', { name: 'Label', exact: true }).fill('Rings');
  await page.getByRole('combobox', { name: 'choice: Rings' }).click();
  await page.getByRole('option', { name: /^person/ }).click();
  const id = page.getByRole('textbox', { name: 'Id', exact: true });
  await id.fill('rings');
  await id.press('Tab');
  await save();
  await expect(id).toHaveValue('rings');
  await expect(page.getByRole('combobox', { name: 'choice: Rings' })).toContainText('person');
  await page
    .locator('.row', { has: id })
    .getByRole('button', { name: 'Remove choice 1', exact: true })
    .click();
  await save();
  await expect(page.locator('.error-box')).toHaveCount(0);
});
