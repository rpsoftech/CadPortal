import { HttpErrorResponse } from '@angular/common/http';
import { provideZonelessChangeDetection } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { of, throwError } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AuthService } from '../../core/auth.service';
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
) {
  const api = {
    whatsappStatus: () => of({ enabled: false, staff_otp_required: false }),
    lookupCustomer: vi.fn(lookup),
    addCustomer: vi.fn(() => of({ ...known, existing: true })),
    updateCustomer: vi.fn(() => of(known)),
    changeCustomerMobile: vi.fn(() => of({ ...known, mobile: '9876511112' })),
  };
  const ref = { close: vi.fn() };
  TestBed.resetTestingModule();
  TestBed.configureTestingModule({
    imports: [CustomerDialogComponent],
    providers: [
      provideZonelessChangeDetection(),
      { provide: ExhibitionsApi, useValue: api },
      { provide: MatDialogRef, useValue: ref },
      { provide: MAT_DIALOG_DATA, useValue: data },
      { provide: AuthService, useValue: { isAdmin: () => admin } },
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
  return { fixture, c, api, ref, saveButton };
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

  it('fills in a returning customer as soon as the number is typed', () => {
    const { c, api, fixture } = mount(() => of(known));
    c.form.controls.mobile.setValue('9876511111');
    vi.advanceTimersByTime(400);
    expect(api.lookupCustomer).toHaveBeenCalledWith('91', '9876511111');
    expect(c.form.controls.name.value).toBe('Mehta Jewellers');
    expect(c.form.controls.city.value).toBe('Rajkot');
    fixture.detectChanges();
    expect(fixture.nativeElement.textContent).toContain('Already in the list as Mehta Jewellers');
  });

  it('does not look up a half-typed number', () => {
    const { c, api } = mount(() => of(known));
    c.form.controls.mobile.setValue('98765');
    vi.advanceTimersByTime(400);
    expect(api.lookupCustomer).not.toHaveBeenCalled();
  });

  it('clears the details again when the number changes to an unknown one', () => {
    const { c } = mount((_cc: string, m: string) => (m === '9876511111' ? of(known) : notFound()));
    c.form.controls.mobile.setValue('9876511111');
    vi.advanceTimersByTime(400);
    expect(c.form.controls.name.value).toBe('Mehta Jewellers');
    c.form.controls.mobile.setValue('9876599999');
    vi.advanceTimersByTime(400);
    expect(c.found()).toBeNull();
    expect(c.form.controls.name.value).toBe('');
    expect(c.form.controls.city.value).toBe('');
  });

  it('keeps Save off while the lookup is on its way', () => {
    let answer: (v: Customer) => void = () => undefined;
    const { c, fixture, saveButton } = mount(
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
    expect(saveButton().disabled).toBe(false);
  });

  it("will not add a shop's other number as a new customer", () => {
    const { c, fixture, saveButton } = mount(() =>
      of({ ...known, matched_contact: { name: 'Ravi', role: 'manager' } }),
    );
    c.form.patchValue({ name: 'Ravi' });
    c.form.controls.mobile.setValue('9876522222');
    vi.advanceTimersByTime(400);
    fixture.detectChanges();
    expect(fixture.nativeElement.textContent).toContain('shop number of Mehta Jewellers');
    expect(saveButton().disabled).toBe(true);
    expect(c.found()).toBeNull();
  });

  it('saves edits to the returning customer instead of adding a new one', () => {
    const { c, api } = mount(() => of(known));
    c.form.controls.mobile.setValue('9876511111');
    vi.advanceTimersByTime(400);
    c.form.controls.city.setValue('Surat');
    c.save();
    expect(api.addCustomer).toHaveBeenCalled();
    expect(api.updateCustomer).toHaveBeenCalledWith(7, expect.objectContaining({ city: 'Surat' }));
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

  it('lets only the admin change a saved number', () => {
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
