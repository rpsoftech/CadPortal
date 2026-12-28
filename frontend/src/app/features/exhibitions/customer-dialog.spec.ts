import { HttpErrorResponse } from '@angular/common/http';
import { provideZonelessChangeDetection } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { of, throwError } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Customer, ExhibitionsApi } from '../../core/exhibitions-api';
import { CustomerDialogComponent } from './customer-dialog.component';

const known = {
  id: 7,
  name: 'Mehta Jewellers',
  country_code: '91',
  mobile: '9876511111',
  city: 'Rajkot',
  shop_name: 'Mehta',
  customer_type: 'retail',
  gst_number: '',
  whatsapp_consent: true,
  whatsapp_verified_at: null,
} as unknown as Customer;

function mount(
  lookup: (cc: string, m: string) => unknown,
  data: object = { exhibitionId: 3 },
  admin = false,
  today: object | null = null,
) {
  const api = {
    whatsappStatus: () =>
      of({ enabled: false, staff_otp_required: false, can_change_mobile: admin }),
    lookupCustomer: vi.fn(lookup),
    addCustomer: vi.fn(() => of({ ...known, existing: true })),
    markVisit: vi.fn(() => of({ customer: known, already: false })),
    customerCities: vi.fn(() => of(['Rajkot', 'Surat', 'Navsari'])),
    current: vi.fn(() =>
      today ? of(today) : throwError(() => new HttpErrorResponse({ status: 404 })),
    ),
    updateCustomer: vi.fn(() => of(known)),
    changeCustomerMobile: vi.fn(() => of({ ...known, mobile: '9876511112' })),
  };
  const ref = { close: vi.fn() };
  TestBed.resetTestingModule();
  TestBed.configureTestingModule({
    imports: [CustomerDialogComponent],
    providers: [
      provideZonelessChangeDetection(),
      provideRouter([]),
      { provide: ExhibitionsApi, useValue: api },
      { provide: MatDialogRef, useValue: ref },
      { provide: MAT_DIALOG_DATA, useValue: data },
    ],
  });
  const fixture = TestBed.createComponent(CustomerDialogComponent);
  fixture.detectChanges();
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const c = fixture.componentInstance as any;
  const saveButton = () =>
    [...fixture.nativeElement.querySelectorAll('button')].find(
      (b: HTMLButtonElement) => b.textContent?.trim() === 'Save',
    ) as HTMLButtonElement;
  const button = (label: string) =>
    [...fixture.nativeElement.querySelectorAll('button')].find(
      (b: HTMLButtonElement) => b.textContent?.trim() === label,
    ) as HTMLButtonElement | undefined;
  return { fixture, c, api, ref, saveButton, button };
}

const notFound = () => throwError(() => new HttpErrorResponse({ status: 404 }));

describe('new customer dialog: phone lookup', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('asks for the number before the name', () => {
    const { fixture } = mount(notFound);
    const labels = [...fixture.nativeElement.querySelectorAll('mat-label')].map((l: Element) =>
      l.textContent?.trim(),
    );
    expect(labels.indexOf('Mobile number')).toBeLessThan(labels.indexOf('Name'));
  });

  it('shows a returning customer read-only as soon as the number is typed', () => {
    const { c, api, fixture, button } = mount(() =>
      of({
        ...known,
        visited: false,
        contacts: [{ name: 'Ravi', role: 'manager', country_code: '91', mobile: '9876522222' }],
      }),
    );
    c.form.controls.mobile.setValue('9876511111');
    vi.advanceTimersByTime(400);
    expect(api.lookupCustomer).toHaveBeenCalledWith('91', '9876511111', 3);
    fixture.detectChanges();
    const text = fixture.nativeElement.textContent;
    expect(text).toContain('Already in the list: Mehta Jewellers');
    expect(text).toContain('Ravi (manager)');
    expect(text).toContain('Visiting card: no photo yet');
    expect(text).toContain('Not marked yet as a visitor');
    // No editing from here: the detail fields and Save are gone, the visit button is offered.
    const labels = [...fixture.nativeElement.querySelectorAll('mat-label')].map((l: Element) =>
      l.textContent?.trim(),
    );
    expect(labels).not.toContain('City');
    expect(button('Save')).toBeUndefined();
    expect(button("Mark today's visit")).toBeDefined();
  });

  it('shows their orders (to open), liked designs and last remarks', () => {
    const { c, fixture } = mount(() =>
      of({
        ...known,
        visited: true,
        recent_orders: [
          {
            id: 41,
            number: 'EXO-0041',
            status: 'asked',
            created_at: '2026-12-26T10:00:00Z',
            exhibition_name: 'GGJS',
            pieces: 3,
            items: 'Lakshmiji-1-1 × 2 999, Ganesh-1-1 × 1 22K',
          },
        ],
        liked_designs: [{ code: 'Ganesh-1-1', name: 'Ganesh' }],
        last_remarks: [
          {
            body: 'Wants 999 only',
            by: 'Asha',
            exhibition_name: 'GGJS',
            at: '2026-12-26T10:00:00Z',
          },
        ],
      }),
    );
    c.form.controls.mobile.setValue('9876511111');
    vi.advanceTimersByTime(400);
    fixture.detectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const link = el.querySelector('a[href="/exhibition-orders/41"]');
    expect(link?.textContent).toContain('EXO-0041');
    expect(el.textContent).toContain('Lakshmiji-1-1 × 2 999, Ganesh-1-1 × 1 22K');
    expect(el.textContent).toContain('Liked: Ganesh-1-1');
    expect(el.textContent).toContain('Wants 999 only');
  });

  it("marks today's visit without changing the customer", () => {
    const { c, api, ref } = mount(() => of({ ...known, visited: false }));
    c.form.controls.mobile.setValue('9876511111');
    vi.advanceTimersByTime(400);
    c.markVisit();
    expect(api.markVisit).toHaveBeenCalledWith(3, 7);
    expect(api.updateCustomer).not.toHaveBeenCalled();
    expect(api.addCustomer).not.toHaveBeenCalled();
    expect(ref.close).toHaveBeenCalledWith(
      expect.objectContaining({
        id: 7,
        existing: true,
        visit_exhibition_id: 3,
        visit_already: false,
      }),
    );
  });

  it('says so when the visitor is already marked, and offers no second mark', () => {
    const { c, fixture, button } = mount(() => of({ ...known, visited: true }), {
      exhibitionId: 3,
      exhibitionName: 'GGJS',
    });
    c.form.controls.mobile.setValue('9876511111');
    vi.advanceTimersByTime(400);
    fixture.detectChanges();
    expect(fixture.nativeElement.textContent).toContain('Already marked as a visitor of GGJS');
    expect(button("Mark today's visit")).toBeUndefined();
    expect(button('Open customer')).toBeDefined();
  });

  it('does not look up a half-typed number', () => {
    const { c, api } = mount(() => of(known));
    c.form.controls.mobile.setValue('98765');
    vi.advanceTimersByTime(400);
    expect(api.lookupCustomer).not.toHaveBeenCalled();
  });

  it('goes back to typing a new visitor when the number changes to an unknown one', () => {
    const { c } = mount((_cc: string, m: string) => (m === '9876511111' ? of(known) : notFound()));
    c.form.controls.mobile.setValue('9876511111');
    vi.advanceTimersByTime(400);
    expect(c.found()?.id).toBe(7);
    c.form.controls.mobile.setValue('9876599999');
    vi.advanceTimersByTime(400);
    expect(c.found()).toBeNull();
    expect(c.form.controls.name.value).toBe('');
  });

  it('keeps Save off while the lookup is on its way', () => {
    let answer: (v: Customer) => void = () => undefined;
    const { c, fixture, saveButton, button } = mount(
      () =>
        new (class {
          subscribe(o: { next: (v: Customer) => void }) {
            answer = o.next;
            return { unsubscribe: () => undefined };
          }
        })(),
    );
    c.form.patchValue({ name: 'Someone' });
    c.form.controls.mobile.setValue('9876511111');
    vi.advanceTimersByTime(400);
    fixture.detectChanges();
    expect(saveButton().disabled).toBe(true);
    answer(known);
    fixture.detectChanges();
    // The number was known: the visit button stands where Save was, ready to press.
    expect(saveButton()).toBeUndefined();
    expect(button("Mark today's visit")?.disabled).toBe(false);
  });

  it("shows the shop for a shop's other number instead of adding it as a new customer", () => {
    const { c, fixture, button } = mount(() =>
      of({ ...known, visited: false, matched_contact: { name: 'Ravi', role: 'manager' } }),
    );
    c.form.controls.mobile.setValue('9876522222');
    vi.advanceTimersByTime(400);
    fixture.detectChanges();
    expect(fixture.nativeElement.textContent).toContain('saved for Ravi (manager) at this shop');
    expect(button('Save')).toBeUndefined();
    expect(c.found()?.id).toBe(7);
  });

  it('saves a new visitor at the exhibition it was opened from', () => {
    const { c, api, ref } = mount(notFound);
    c.form.controls.mobile.setValue('9876599999');
    vi.advanceTimersByTime(400);
    c.form.patchValue({ name: 'New Shop' });
    c.save();
    expect(api.addCustomer).toHaveBeenCalledWith(expect.objectContaining({ exhibition_id: 3 }));
    expect(ref.close).toHaveBeenCalledWith(expect.objectContaining({ visit_exhibition_id: 3 }));
  });
});

describe('customer dialog: city suggestions', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('offers the cities of earlier customers as staff type', () => {
    const { c } = mount(notFound);
    c.form.controls.city.setValue('s');
    expect(c.cityOptions()).toEqual(['Surat', 'Navsari']);
  });

  it('saves a known city in its usual spelling', () => {
    const { c, api } = mount(notFound);
    c.form.controls.mobile.setValue('9876599999');
    vi.advanceTimersByTime(400);
    c.form.patchValue({ name: 'New Shop', city: ' surat ' });
    c.save();
    expect(api.addCustomer).toHaveBeenCalledWith(expect.objectContaining({ city: 'Surat' }));
  });
});

describe('wholeNumber', () => {
  it('waits for ten digits in India and six elsewhere', async () => {
    const { wholeNumber } = await import('./customer-dialog.component');
    expect(wholeNumber('91', '98765 4321')).toBe(false);
    expect(wholeNumber('91', '98765 43210')).toBe(true);
    expect(wholeNumber('91', '098765-43210')).toBe(true);
    expect(wholeNumber('971', '50123')).toBe(false);
    expect(wholeNumber('971', '501234')).toBe(true);
  });
});

describe('customer dialog: mobile number rules', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('wants 10 digits for an Indian number before Save', () => {
    const { c } = mount(notFound);
    c.form.patchValue({ name: 'Ramesh' });
    c.form.controls.mobile.setValue('98765 4321');
    expect(c.form.controls.mobile.hasError('indian')).toBe(true);
    c.form.controls.mobile.setValue('98765 43210');
    expect(c.form.controls.mobile.valid).toBe(true);
    c.form.controls.cc.setValue('971');
    c.form.controls.mobile.setValue('501234567');
    expect(c.form.controls.mobile.valid).toBe(true);
  });

  it('offers Change number only to the login named on the server', () => {
    const staff = mount(notFound, { customer: known }, false);
    staff.fixture.detectChanges();
    expect(staff.fixture.nativeElement.textContent).not.toContain('Change number');
    const admin = mount(notFound, { customer: known }, true);
    admin.fixture.detectChanges();
    expect(admin.fixture.nativeElement.textContent).toContain('Change number');
  });

  it('saves a corrected number first, then the other details', () => {
    const { c, api } = mount(notFound, { customer: known }, true);
    c.startNumberChange();
    expect(c.newMobile.value).toBe('9876511111');
    c.newMobile.setValue('9876511112');
    c.form.controls.city.setValue('Surat');
    c.save();
    expect(api.changeCustomerMobile).toHaveBeenCalledWith(7, '91', '9876511112');
    expect(api.updateCustomer).toHaveBeenCalledWith(7, expect.objectContaining({ city: 'Surat' }));
  });

  it('does not call the number change when the number stays the same', () => {
    const { c, api } = mount(notFound, { customer: known }, true);
    c.startNumberChange();
    c.save();
    expect(api.changeCustomerMobile).not.toHaveBeenCalled();
    expect(api.updateCustomer).toHaveBeenCalled();
  });
});

describe('indianMobileOk', () => {
  it('follows the server rule', async () => {
    const { indianMobileOk } = await import('./customer-dialog.component');
    expect(indianMobileOk('98765 43210')).toBe(true);
    expect(indianMobileOk('098765 43210')).toBe(true);
    expect(indianMobileOk('+91 98765 43210')).toBe(true);
    expect(indianMobileOk('98765 4321')).toBe(false);
    expect(indianMobileOk('58765 43210')).toBe(false);
  });
});

describe("customer dialog: today's exhibition from the customer list", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());
  const today = { id: 5, name: 'GGJS Dec', starts_on: '2026-12-26', ends_on: '2026-12-28' };

  it("ticks today's exhibition and saves the new visitor there", () => {
    const { c, api, fixture } = mount(notFound, {}, false, today);
    fixture.detectChanges();
    expect(fixture.nativeElement.textContent).toContain('Visiting GGJS Dec today');
    c.form.controls.mobile.setValue('9876599999');
    vi.advanceTimersByTime(400);
    c.form.patchValue({ name: 'New Shop' });
    c.save();
    expect(api.addCustomer).toHaveBeenCalledWith(expect.objectContaining({ exhibition_id: 5 }));
  });

  it('saves without a visit when the tick is taken off', () => {
    const { c, api } = mount(notFound, {}, false, today);
    c.visitToday.setValue(false);
    c.form.controls.mobile.setValue('9876599999');
    vi.advanceTimersByTime(400);
    c.form.patchValue({ name: 'New Shop' });
    c.save();
    expect(api.addCustomer).toHaveBeenCalledWith(
      expect.objectContaining({ exhibition_id: undefined }),
    );
  });

  it("asks the lookup about the visit to today's exhibition", () => {
    const { c, api } = mount(() => of({ ...known, visited: false }), {}, false, today);
    c.form.controls.mobile.setValue('9876511111');
    vi.advanceTimersByTime(400);
    expect(api.lookupCustomer).toHaveBeenLastCalledWith('91', '9876511111', 5);
  });

  it('offers no tick when no exhibition is on today', () => {
    const { fixture, c } = mount(notFound, {}, false, null);
    fixture.detectChanges();
    expect(fixture.nativeElement.textContent).not.toContain('Visiting');
    expect(c.visitExhibitionId()).toBe(0);
  });
});
