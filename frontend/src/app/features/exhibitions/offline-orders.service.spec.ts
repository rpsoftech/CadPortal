import { HttpErrorResponse } from '@angular/common/http';
import { provideZonelessChangeDetection, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { MatSnackBar } from '@angular/material/snack-bar';
import { of, throwError } from 'rxjs';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AuthService } from '../../core/auth.service';
import { ExhibitionsApi } from '../../core/exhibitions-api';
import { PendingOrder, pendingKey, writePending } from './offline-orders';
import { OfflineOrdersService } from './offline-orders.service';

const kept = (ref: string): PendingOrder => ({
  ref,
  exhibitionId: 3,
  savedAt: 1,
  customer: null,
  newCustomer: { name: 'Mehta', country_code: '91', mobile: '9876543210' },
  notes: 'n',
  sendWhatsApp: true,
  lines: [{ design_code: 'Ganesh-1-1', pieces: 2, purity: '999' }],
  error: '',
});

describe('OfflineOrdersService', () => {
  const api = {
    addCustomer: vi.fn(),
    createOrder: vi.fn(),
  };
  const snack = { open: vi.fn() };

  function make(): OfflineOrdersService {
    TestBed.resetTestingModule();
    TestBed.configureTestingModule({
      providers: [
        provideZonelessChangeDetection(),
        { provide: ExhibitionsApi, useValue: api },
        { provide: MatSnackBar, useValue: snack },
        { provide: AuthService, useValue: { user: signal({ id: 7 }) } },
      ],
    });
    return TestBed.inject(OfflineOrdersService);
  }

  beforeEach(() => {
    localStorage.clear();
    api.addCustomer.mockReset().mockReturnValue(of({ id: 41, name: 'Mehta' }));
    api.createOrder.mockReset();
    snack.open.mockReset();
  });

  it('sends waiting orders once online, with the phone reference, and forgets them', async () => {
    writePending(localStorage, pendingKey(7), [kept('ph-aaaaaaaa')]);
    api.createOrder.mockReturnValue(of({ id: 9, number: 'EXH-0009', customer: { name: 'Mehta' } }));
    const svc = make();
    TestBed.tick();
    await svc.sendAll();
    expect(api.addCustomer).toHaveBeenCalledWith(
      expect.objectContaining({ mobile: '9876543210', exhibition_id: 3 }),
    );
    expect(api.createOrder).toHaveBeenCalledWith(
      3,
      expect.objectContaining({ customer_id: 41, client_ref: 'ph-aaaaaaaa' }),
    );
    expect(svc.count()).toBe(0);
    expect(snack.open.mock.calls[0][0]).toContain('EXH-0009');
  });

  it('keeps an order that cannot reach the server, and one the server refuses with its reason', async () => {
    writePending(localStorage, pendingKey(7), [kept('ph-bbbbbbbb'), kept('ph-cccccccc')]);
    api.createOrder.mockReturnValueOnce(throwError(() => new HttpErrorResponse({ status: 0 })));
    const svc = make();
    TestBed.tick();
    await svc.sendAll();
    // No answer: both wait, the second was not even tried, and the customer found is remembered.
    expect(svc.count()).toBe(2);
    expect(api.createOrder).toHaveBeenCalledTimes(1);
    expect(svc.pending()[0].customer?.id).toBe(41);
    expect(svc.pending()[0].error).toBe('');

    api.createOrder.mockReturnValue(
      throwError(
        () =>
          new HttpErrorResponse({ status: 400, error: { error: 'no design has the code Nope-1' } }),
      ),
    );
    await svc.sendAll();
    expect(svc.count()).toBe(2);
    expect(svc.pending()[0].error).toContain('Nope-1');
    // A refused order waits for staff: it is not sent again on its own.
    api.createOrder.mockClear();
    await svc.sendAll();
    expect(api.createOrder).not.toHaveBeenCalled();
  });
});
