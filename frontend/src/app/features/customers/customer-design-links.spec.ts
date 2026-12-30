import { provideZonelessChangeDetection } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { MatSnackBar } from '@angular/material/snack-bar';
import { of } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiService } from '../../core/api.service';
import { ExhibitionsApi, QueuedStatus } from '../../core/exhibitions-api';
import { CustomerDesignLinksComponent, sendLine } from './customer-design-links.component';

describe('sendLine', () => {
  it('gives the WhatsApp server reason when a send failed', () => {
    expect(
      sendLine({ id: 1, kind: 'design_link', status: 'failed', error: '502 Bad Gateway' }),
    ).toBe('WhatsApp could not send it: 502 Bad Gateway');
    expect(sendLine({ id: 1, kind: 'design_link', status: 'sent' })).toBe('Sent on WhatsApp.');
    expect(sendLine(null)).toBe('');
  });
});

describe('CustomerDesignLinksComponent', () => {
  let states: QueuedStatus[];
  const api = {
    list: () => of([{ id: 3, name: 'GGJS Surat' }]),
    designLinks: vi.fn(() => of([])),
    makeDesignLink: vi.fn(() =>
      of({ id: 9, path: '/pick/abc', url: 'https://p/pick/abc', queue_id: 41 }),
    ),
    queuedStatus: vi.fn(() => of(states.shift()!)),
    retryQueued: vi.fn(() => of({ id: 41, kind: 'design_link', status: 'queued' } as QueuedStatus)),
  };

  beforeEach(() => {
    vi.useFakeTimers();
    states = [];
    Object.values(api).forEach((f) => (f as { mockClear?: () => void }).mockClear?.());
    TestBed.configureTestingModule({
      providers: [
        provideZonelessChangeDetection(),
        { provide: ExhibitionsApi, useValue: api },
        { provide: ApiService, useValue: { categories: () => of([{ id: 5, name: 'Idols' }]) } },
        { provide: MatSnackBar, useValue: { open: vi.fn() } },
      ],
    });
  });
  afterEach(() => vi.useRealTimers());

  it('sends the link through the WhatsApp queue, shows a failure and sends again on a press', async () => {
    const f = TestBed.createComponent(CustomerDesignLinksComponent);
    f.componentRef.setInput('customerId', 7);
    f.componentRef.setInput('mobile', '9876543210');
    f.detectChanges();
    await f.whenStable();
    const el = f.nativeElement as HTMLElement;
    expect(el.querySelector('a[href*="wa.me"]')).toBeNull();
    const c = f.componentInstance as unknown as {
      categories: { setValue(v: number[]): void };
    };
    c.categories.setValue([5]);
    f.detectChanges();
    const send = [...el.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('Send a link'),
    )!;
    send.click();
    expect(api.makeDesignLink).toHaveBeenCalledWith(
      7,
      expect.objectContaining({ send: true, category_ids: [5] }),
    );
    f.detectChanges();
    expect(el.textContent).toContain('Sending on WhatsApp');

    states.push({ id: 41, kind: 'design_link', status: 'failed', error: '502 Bad Gateway' });
    await vi.advanceTimersByTimeAsync(3000);
    f.detectChanges();
    expect(el.querySelector('[role="alert"]')?.textContent).toContain(
      'WhatsApp could not send it: 502 Bad Gateway',
    );
    // Nothing goes again on its own.
    await vi.advanceTimersByTimeAsync(30000);
    expect(api.queuedStatus).toHaveBeenCalledTimes(1);

    const again = [...el.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('Send again'),
    )!;
    again.click();
    expect(api.retryQueued).toHaveBeenCalledWith(7, 41);
    states.push({ id: 41, kind: 'design_link', status: 'sent' });
    await vi.advanceTimersByTimeAsync(3000);
    f.detectChanges();
    expect(el.textContent).toContain('Sent on WhatsApp.');
  });
});
