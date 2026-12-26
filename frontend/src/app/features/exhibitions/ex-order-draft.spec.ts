import { provideZonelessChangeDetection } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { MatDialog } from '@angular/material/dialog';
import { MatSnackBar } from '@angular/material/snack-bar';
import { Router, provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiService } from '../../core/api.service';
import { AuthService } from '../../core/auth.service';
import { Customer, ExhibitionsApi } from '../../core/exhibitions-api';
import { ExOrderComponent } from './ex-order.component';
import { draftKey, keepDraft, readDraft } from './order-draft';

const cust = {
  id: 7,
  name: 'Shah Jewellers',
  mobile: '9876543210',
  country_code: '91',
} as Customer;
const key = draftKey(3, 12);

function mount(customer?: string) {
  const api = {
    whatsappStatus: () => of({ enabled: true }),
    customers: () => of({ items: [], total: 0 }),
    suggestDesigns: () => of([]),
    customer: (id: number) => of({ ...cust, id, name: 'Other' }),
    createOrder: vi.fn(() => of({ id: 99, number: 'GG-1', auto_send: 'sending' })),
  };
  TestBed.resetTestingModule();
  TestBed.configureTestingModule({
    imports: [ExOrderComponent],
    providers: [
      provideZonelessChangeDetection(),
      provideRouter([]),
      { provide: ExhibitionsApi, useValue: api },
      { provide: ApiService, useValue: { metals: () => of([]) } },
      { provide: AuthService, useValue: { user: () => ({ id: 3 }) } },
      { provide: MatDialog, useValue: { open: vi.fn() } },
      { provide: MatSnackBar, useValue: { open: vi.fn(() => ({ onAction: () => of() })) } },
    ],
  });
  vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
  const fixture = TestBed.createComponent(ExOrderComponent);
  fixture.componentRef.setInput('id', '12');
  if (customer) fixture.componentRef.setInput('customer', customer);
  fixture.detectChanges();
  TestBed.tick();
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const c = fixture.componentInstance as any;
  return { fixture, c, api };
}

describe('order form drafts', () => {
  beforeEach(() => {
    localStorage.clear();
    vi.useFakeTimers();
  });
  afterEach(() => vi.useRealTimers());

  it('keeps a half-done order as it is typed', () => {
    const { c, fixture } = mount();
    c.customer.set(cust);
    c.lines.at(0).controls.code.setValue('GANESH-1-1');
    c.lines.at(0).controls.pieces.setValue(3);
    TestBed.tick();
    vi.advanceTimersByTime(500);
    const d = readDraft(localStorage, key, Date.now());
    expect(d?.customer?.id).toBe(7);
    expect(d?.lines[0]).toMatchObject({ code: 'GANESH-1-1', pieces: 3 });
    fixture.destroy();
  });

  it('brings a kept order back after signing in again', () => {
    keepDraft(
      localStorage,
      key,
      {
        customer: cust,
        notes: 'call at 5',
        sendWhatsApp: false,
        lines: [
          { code: 'A-1', size: '', pieces: 2, purity: '999' },
          { code: 'B-2', size: '4 in', pieces: 1, purity: '925' },
        ],
      },
      Date.now(),
    );
    const { c, fixture } = mount();
    expect(c.customer()?.id).toBe(7);
    expect(c.form.controls.notes.value).toBe('call at 5');
    expect(c.form.controls.sendWhatsApp.value).toBe(false);
    expect(c.lines.getRawValue().map((l: { code: string }) => l.code)).toEqual(['A-1', 'B-2']);
    expect(c.restoredAt()).toBeGreaterThan(0);
    fixture.detectChanges();
    expect(fixture.nativeElement.textContent).toContain('is back');
    fixture.destroy();
  });

  it('forgets the draft once the order is saved', () => {
    keepDraft(
      localStorage,
      key,
      {
        customer: cust,
        notes: '',
        sendWhatsApp: true,
        lines: [{ code: 'A-1', size: '', pieces: 1, purity: '999' }],
      },
      Date.now(),
    );
    const { c, api, fixture } = mount();
    c.save();
    expect(api.createOrder).toHaveBeenCalled();
    fixture.destroy();
    vi.advanceTimersByTime(1_000);
    expect(localStorage.getItem(key)).toBeNull();
  });

  it('does not overwrite a draft for another customer until staff choose', () => {
    keepDraft(
      localStorage,
      key,
      { customer: cust, notes: 'old', sendWhatsApp: true, lines: [] },
      Date.now(),
    );
    const { c, fixture } = mount('8');
    expect(c.otherDraft()?.customer?.id).toBe(7);
    c.form.controls.notes.setValue('new one');
    vi.advanceTimersByTime(1_000);
    expect(readDraft(localStorage, key, Date.now())?.notes).toBe('old');
    c.bringBackDraft();
    expect(c.customer()?.id).toBe(7);
    expect(c.form.controls.notes.value).toBe('old');
    fixture.destroy();
  });

  it('start over clears the brought-back order and its draft', () => {
    keepDraft(
      localStorage,
      key,
      { customer: cust, notes: 'x', sendWhatsApp: true, lines: [] },
      Date.now(),
    );
    const { c, fixture } = mount();
    c.startOver();
    expect(c.customer()).toBeNull();
    expect(c.form.controls.notes.value).toBe('');
    expect(localStorage.getItem(key)).toBeNull();
    fixture.destroy();
    expect(localStorage.getItem(key)).toBeNull();
  });
});
