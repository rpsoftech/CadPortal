import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideZonelessChangeDetection } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BotChatsComponent } from './chats.component';
import { LIVE_EVERY_MS } from './live';

const row = {
  id: 7,
  flow_id: 1,
  flow_name: 'GGJS',
  number: '919876500001',
  name: 'Ravi',
  status: 'paused',
  node_id: 'shop',
  test: false,
  last_text: 'Hello?',
  started_at: '2026-12-31T10:00:00Z',
  updated_at: '2026-12-31T10:05:00Z',
};
const line = (from: string, text: string, delivery = '') => ({
  from,
  kind: '',
  text,
  delivery,
  at: '2026-12-31T10:00:00Z',
});

describe('BotChatsComponent', () => {
  let http: HttpTestingController;

  beforeEach(() => {
    vi.useFakeTimers();
    TestBed.configureTestingModule({
      providers: [
        provideZonelessChangeDetection(),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    http = TestBed.inject(HttpTestingController);
  });
  afterEach(() => vi.useRealTimers());

  async function settle(f: { detectChanges(): void }) {
    await vi.advanceTimersByTimeAsync(0);
    f.detectChanges();
  }

  it('shows a chat as it goes on, and hands it back', async () => {
    const f = TestBed.createComponent(BotChatsComponent);
    f.detectChanges();
    http.expectOne('/api/v1/chatbot/conversations').flush([row]);
    http
      .expectOne('/api/v1/chatbot/hidden-senders')
      .flush([{ lid: '1@lid', name: 'Hidden', text: 'Price?', at: row.updated_at }]);
    await settle(f);
    const el = f.nativeElement as HTMLElement;
    expect(el.querySelector('.note')?.textContent).toContain('Price?');
    expect(el.querySelector('.chat')?.textContent).toContain('Waiting for a person, GGJS');

    (el.querySelector('.chat') as HTMLButtonElement).click();
    f.detectChanges();
    http
      .expectOne('/api/v1/chatbot/conversations/7')
      .flush({ ...row, lines: [line('visitor', ''), line('bot', 'Your shop?', 'failed')] });
    await settle(f);
    expect(el.querySelector('.visitor')?.textContent).toContain('(picture or voice note)');
    expect(el.querySelector('.bot')?.textContent).toContain('Not sent');

    await vi.advanceTimersByTimeAsync(LIVE_EVERY_MS);
    f.detectChanges();
    http.expectOne('/api/v1/chatbot/conversations').flush([row]);
    http.expectOne('/api/v1/chatbot/hidden-senders').flush([]);
    http
      .expectOne('/api/v1/chatbot/conversations/7')
      .flush({ ...row, lines: [line('bot', 'Your shop?', 'read'), line('visitor', 'Mehta')] });
    await settle(f);
    expect(el.querySelector('.bot')?.textContent).toContain('Read');
    expect(el.querySelectorAll('.lines li').length).toBe(2);

    const back = [...el.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('Hand back'),
    )!;
    back.click();
    http.expectOne('/api/v1/chatbot/conversations/7/hand-back').flush({ ok: true });
  });

  it('asks nothing while the page is hidden or closed', async () => {
    const f = TestBed.createComponent(BotChatsComponent);
    f.detectChanges();
    http.expectOne('/api/v1/chatbot/conversations').flush([]);
    http.expectOne('/api/v1/chatbot/hidden-senders').flush([]);
    await settle(f);
    const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    await vi.advanceTimersByTimeAsync(LIVE_EVERY_MS * 3);
    f.detectChanges();
    http.expectNone('/api/v1/chatbot/conversations');
    hidden.mockRestore();
    f.destroy();
    await vi.advanceTimersByTimeAsync(LIVE_EVERY_MS * 3);
    http.expectNone('/api/v1/chatbot/conversations');
  });

  const fail = (status: number) => [{ error: 'x' }, { status, statusText: 'x' }] as const;

  it('says when the hidden senders cannot be loaded, and tries again', async () => {
    const f = TestBed.createComponent(BotChatsComponent);
    f.detectChanges();
    http.expectOne('/api/v1/chatbot/conversations').flush([]);
    http.expectOne('/api/v1/chatbot/hidden-senders').flush(...fail(500));
    await settle(f);
    expect(f.nativeElement.querySelector('[role=alert]')?.textContent).toContain('WhatsApp hides');
    await vi.advanceTimersByTimeAsync(LIVE_EVERY_MS);
    f.detectChanges();
    http.expectOne('/api/v1/chatbot/conversations').flush([]);
    http.expectOne('/api/v1/chatbot/hidden-senders').flush([]);
    await settle(f);
    expect(f.nativeElement.querySelector('[role=alert]')).toBeNull();
    http.verify();
  });

  it.each([401, 403, 404])('stops asking after a %i', async (status) => {
    const f = TestBed.createComponent(BotChatsComponent);
    f.detectChanges();
    http.expectOne('/api/v1/chatbot/conversations').flush(...fail(status));
    http.expectOne('/api/v1/chatbot/hidden-senders').flush(...fail(status));
    await settle(f);
    await vi.advanceTimersByTimeAsync(LIVE_EVERY_MS * 3);
    f.detectChanges();
    http.verify();
    expect(f.nativeElement.querySelector('[role=alert]')?.textContent).not.toContain(
      'Trying again',
    );
  });
});
