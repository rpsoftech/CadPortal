import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { beforeEach, describe, expect, it } from 'vitest';
import { BillingApi, newClientRef } from './billing-api';

describe('billing endpoints', () => {
  let api: BillingApi;
  let http: HttpTestingController;
  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    api = TestBed.inject(BillingApi);
    http = TestBed.inject(HttpTestingController);
  });

  it('makes a new key each time, with or without randomUUID', () => {
    const shape = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;
    expect(newClientRef()).toMatch(shape);
    const real = crypto.randomUUID;
    try {
      Object.defineProperty(crypto, 'randomUUID', { value: undefined, configurable: true });
      expect(newClientRef()).toMatch(shape);
      expect(newClientRef()).not.toBe(newClientRef());
    } finally {
      Object.defineProperty(crypto, 'randomUUID', { value: real, configurable: true });
    }
  });

  it('lists one kind with the filters, and reads the total from the header', () => {
    let total = 0;
    api
      .list({ kind: 'purchase', q: 'mehta', status: '', limit: 25, offset: 50 })
      .subscribe((r) => (total = r.total));
    const req = http.expectOne((r) => r.url === '/api/v1/billing/docs');
    expect(req.request.params.get('kind')).toBe('purchase');
    expect(req.request.params.get('q')).toBe('mehta');
    expect(req.request.params.has('status')).toBe(false);
    expect(req.request.params.get('offset')).toBe('50');
    req.flush([], { headers: { 'X-Total-Count': '61' } });
    expect(total).toBe(61);
  });

  it('saves, changes status, and fetches the slip as a blob', () => {
    api.update(7, { notes: '', lines: [], updated_at: 't1' }).subscribe();
    const put = http.expectOne('/api/v1/billing/docs/7');
    expect(put.request.method).toBe('PUT');
    expect(put.request.body.updated_at).toBe('t1');
    put.flush({});

    api.setStatus(7, 'cancelled', 't1').subscribe();
    const s = http.expectOne('/api/v1/billing/docs/7/status');
    expect(s.request.body).toEqual({ status: 'cancelled', updated_at: 't1' });
    s.flush({});

    api.slip(7).subscribe();
    const pdf = http.expectOne('/api/v1/billing/docs/7/slip.pdf');
    expect(pdf.request.responseType).toBe('blob');
    pdf.flush(new Blob(['x']));
  });
});
