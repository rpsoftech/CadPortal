import { HttpErrorResponse } from '@angular/common/http';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { MatSnackBar } from '@angular/material/snack-bar';
import { Router, provideRouter } from '@angular/router';
import { Observable, Subject, of, throwError } from 'rxjs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiService } from '../../core/api.service';
import { AuthService } from '../../core/auth.service';
import { BillingApi, BillingDoc, BillingItem, BillingLine } from '../../core/billing-api';
import { ExhibitionsApi } from '../../core/exhibitions-api';
import { BillingDocComponent } from './billing-doc.component';

const savedLine = (over: Partial<BillingLine> = {}): BillingLine => ({
  position: 1,
  design_code: '',
  item_name: 'Chain',
  category_id: null,
  category_name: '',
  pieces: null,
  purity: '',
  metal: 'gold',
  gross_weight_g: '10',
  net_weight_g: '10',
  touch: '91.6',
  wastage_pct: '0',
  labour_type: 'per_gram',
  labour_value: '0',
  fine_g: '9.16',
  labour_rs: '0',
  ...over,
});

const doc = (over: Partial<BillingDoc> = {}, line: Partial<BillingLine> = {}): BillingDoc => ({
  id: 7,
  kind: 'sale',
  number: 'EST-0007',
  doc_date: '2026-12-30',
  customer_id: null,
  party_name: 'Asha',
  party_mobile: '',
  notes: '',
  status: 'active',
  created_by_name: 'A',
  created_at: 't1',
  updated_at: 't1',
  totals: {
    gross_weight_g: '10',
    net_weight_g: '10',
    pieces: 0,
    fine_gold_g: '9.16',
    fine_silver_g: '0',
    labour_rs: '0',
  },
  lines: [savedLine(line)],
  ...over,
});

const offline = () => throwError(() => new HttpErrorResponse({ status: 0 }));

async function setup(opts: { id?: string; saved?: BillingDoc; items?: BillingItem[] } = {}) {
  // the date box starts at today: keep it the same as the saved documents'
  vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-12-30T06:00:00Z') });
  const api = {
    get: vi.fn(() => of(opts.saved ?? doc())),
    create: vi.fn((_: any): Observable<BillingDoc> => of(doc())),
    update: vi.fn((_: number, __: any): Observable<BillingDoc> => of(doc({ updated_at: 't2' }))),
    items: vi.fn((_: string): Observable<BillingItem[]> => of(opts.items ?? [])),
    setStatus: vi.fn(),
    slip: vi.fn(),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: BillingApi, useValue: api },
      { provide: ExhibitionsApi, useValue: { customers: () => of({ items: [], total: 0 }) } },
      { provide: ApiService, useValue: { categories: () => of([]), metals: () => of([]) } },
      { provide: AuthService, useValue: { user: signal({ role: 'admin' }) } },
      { provide: MatSnackBar, useValue: { open: vi.fn() } },
    ],
  });
  const navigate = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
  const fixture = TestBed.createComponent(BillingDocComponent);
  if (opts.id) fixture.componentRef.setInput('id', opts.id);
  else fixture.componentRef.setInput('kind', 'sale');
  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };
  await settle();
  const c = fixture.componentInstance as any;
  const el = fixture.nativeElement as HTMLElement;
  // the number boxes bind their control name, so they are found by their label
  const labels: Record<string, string> = {
    gross_weight_g: 'Gross g',
    net_weight_g: 'Net g',
    touch: 'Touch %',
  };
  const box = (control: string) =>
    (labels[control]
      ? [...el.querySelectorAll('mat-form-field')]
          .find((f) => f.querySelector('mat-label')?.textContent?.trim() === labels[control])!
          .querySelector('input')
      : el.querySelector<HTMLInputElement>(`[formcontrolname="${control}"]`))!;
  /** Types into a box as a person would, so the control counts as changed. */
  const type = (control: string, value: string) => {
    box(control).value = value;
    box(control).dispatchEvent(new Event('input'));
  };
  const fill = () => {
    type('party_name', 'Asha');
    type('item_name', 'Chain');
    type('gross_weight_g', '10');
    type('net_weight_g', '10');
    type('touch', '91.6');
  };
  const save = async () => {
    await c.save();
    await settle();
  };
  const alert = () => el.querySelector('[role="alert"]')?.textContent ?? '';
  const go = async (inputs: Record<string, string | undefined>) => {
    for (const [k, v] of Object.entries(inputs)) fixture.componentRef.setInput(k, v);
    await settle();
  };
  return { api, navigate, go, el, c, box, type, fill, save, settle, alert };
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('BillingDocComponent', () => {
  it('saves a new bill and goes to it, staying busy until it gets there', async () => {
    const t = await setup();
    let arrive!: (v: boolean) => void;
    t.navigate.mockReturnValue(new Promise<boolean>((r) => (arrive = r)));
    t.fill();
    void t.c.save();
    await new Promise((r) => setTimeout(r));
    expect(t.navigate).toHaveBeenCalledWith(['/billing', 7]);
    expect(t.c.busy()).toBe(true);
    void t.c.save();
    expect(t.api.create).toHaveBeenCalledTimes(1);
    expect(t.api.update).not.toHaveBeenCalled();
    expect(t.c.canLeave()).toBe(true);
    arrive(true);
    await t.settle();
    expect(t.c.busy()).toBe(false);
  });

  it('makes one create for a double click, with the boxes locked meanwhile', async () => {
    const t = await setup();
    t.api.create.mockReturnValue(new Subject<BillingDoc>());
    t.fill();
    void t.c.save();
    void t.c.save();
    await t.settle();
    expect(t.api.create).toHaveBeenCalledTimes(1);
    expect(t.box('touch').disabled).toBe(true);
  });

  it('keeps the values and the key when a save fails', async () => {
    const t = await setup();
    t.api.create.mockReturnValue(offline());
    t.fill();
    await t.save();
    expect(t.alert()).toContain('pressing Save again is safe');
    expect(t.box('item_name').value).toBe('Chain');
    expect(t.box('item_name').disabled).toBe(false);
    await t.save();
    const [first, second] = t.api.create.mock.calls.map((x) => x[0].client_ref);
    expect(first).toBeTruthy();
    expect(second).toBe(first);
  });

  it('saves a change made after a lost answer as an edit of the bill already made', async () => {
    const t = await setup();
    t.api.create.mockReturnValueOnce(offline());
    t.fill();
    await t.save();
    t.type('net_weight_g', '9');
    await t.save();
    expect(t.api.update).toHaveBeenCalledTimes(1);
    const [id, body] = t.api.update.mock.calls[0];
    expect(id).toBe(7);
    expect(body.updated_at).toBe('t1');
    expect(body.lines[0].net_weight_g).toBe('9.000');
    expect(t.navigate).toHaveBeenCalledWith(['/billing', 7]);
  });

  it('never overwrites what someone else changed after a lost answer', async () => {
    const t = await setup();
    t.api.create.mockReturnValueOnce(offline());
    t.fill();
    await t.save();
    t.api.create.mockReturnValueOnce(
      of(doc({ updated_at: 't2', notes: 'other person' }, { net_weight_g: '5' })),
    );
    await t.save();
    expect(t.api.update).not.toHaveBeenCalled();
    expect(t.alert()).toContain('changed by someone else');
    expect(t.c.stale()).toBe(true);
    expect(t.box('item_name').disabled).toBe(false);
    // Save again without a reload carries the old time stamp, which the server refuses
    await t.save();
    expect(t.api.update.mock.calls[0][1].updated_at).toBe('t1');
  });

  it('takes the returned bill as saved when it holds what was sent', async () => {
    const t = await setup();
    t.api.create.mockReturnValueOnce(offline());
    t.fill();
    await t.save();
    await t.save();
    expect(t.api.update).not.toHaveBeenCalled();
    expect(t.navigate).toHaveBeenCalledWith(['/billing', 7]);
  });

  it('keeps what was typed on a stale save, and reload reads the bill again', async () => {
    const t = await setup({ id: '7' });
    t.api.update.mockReturnValue(
      throwError(() => new HttpErrorResponse({ status: 409, error: { error: 'changed, reload' } })),
    );
    t.type('item_name', 'Bangle');
    await t.save();
    expect(t.alert()).toContain('changed, reload');
    expect(t.box('item_name').value).toBe('Bangle');
    t.c.reload();
    await t.settle();
    expect(t.api.get).toHaveBeenCalledTimes(2);
    expect(t.box('item_name').value).toBe('Chain');
    expect(t.alert()).toBe('');
  });

  const item: BillingItem = {
    code: 'LR0001',
    name: 'Ring',
    category_id: 1,
    locked_alloy: '18KR',
    earlier_code: '',
  };

  it.each([
    ['18KR', true],
    ['', false],
    ['22KY', false],
  ])('sends a saved purity "%s" unchanged, fixed: %s', async (purity, fixed) => {
    const line = { design_code: 'LR0001', item_name: 'Ring', category_id: 1, purity };
    const t = await setup({ id: '7', saved: doc({}, line), items: [item] });
    expect(t.box('purity').readOnly).toBe(fixed);
    await t.save();
    const body = t.api.update.mock.calls[0][1];
    expect(body).toMatchObject({ party_name: 'Asha', doc_date: '2026-12-30', updated_at: 't1' });
    expect(body.lines[0]).toMatchObject({ ...line, net_weight_g: '10.000', touch: '91.600' });
  });

  it('waits for a design lookup before reading the lines', async () => {
    const t = await setup();
    const found = new Subject<BillingItem[]>();
    t.api.items.mockReturnValue(found);
    t.fill();
    t.type('item_name', 'lr0001');
    t.box('item_name').dispatchEvent(new Event('blur'));
    const saving = t.c.save();
    expect(t.box('touch').disabled).toBe(true);
    expect(t.api.create).not.toHaveBeenCalled();
    found.next([item]);
    found.complete();
    await saving;
    expect(t.api.create.mock.calls[0][0].lines[0]).toMatchObject({
      design_code: 'LR0001',
      purity: '18KR',
    });
  });

  it('finds a renamed design by the number on its old tag', async () => {
    const t = await setup({ items: [{ ...item, code: 'NEW-1', earlier_code: 'LR0001' }] });
    t.fill();
    t.type('item_name', 'lr0001');
    t.box('item_name').dispatchEvent(new Event('blur'));
    await t.c.save();
    expect(t.api.create.mock.calls[0][0].lines[0]).toMatchObject({
      design_code: 'NEW-1',
      purity: '18KR',
    });
  });

  it('starts clean when the kind of a new entry changes', async () => {
    const t = await setup();
    t.fill();
    t.type('notes', 'for Asha');
    t.type('doc_date', '2026-12-01');
    t.c.customer.set({ id: 3, name: 'Asha', mobile: '' });
    t.c.error.set('Some error');
    await t.go({ kind: 'opening' });
    expect(t.c.form.getRawValue()).toMatchObject({
      party_name: '',
      notes: '',
      doc_date: '2026-12-30',
    });
    expect(t.c.lines.length).toBe(1);
    expect(t.box('item_name').value).toBe('');
    expect(t.c.customer()).toBeNull();
    expect(t.alert()).toBe('');
    expect(t.c.canLeave()).toBe(true);
  });

  it('drops the answer of a save once the page shows another entry', async () => {
    const t = await setup();
    const answer = new Subject<BillingDoc>();
    t.api.create.mockReturnValue(answer);
    t.fill();
    void t.c.save();
    await t.settle();
    await t.go({ kind: 'purchase' });
    expect(t.box('item_name').disabled).toBe(false);
    answer.next(doc());
    await t.settle();
    expect(t.c.doc()).toBeNull();
    expect(t.navigate).not.toHaveBeenCalled();
  });

  it('shows the entry asked for last, whichever answer comes last', async () => {
    const t = await setup({ id: '7' });
    const slow = new Subject<BillingDoc>();
    t.api.get.mockReturnValueOnce(slow);
    await t.go({ id: '8' });
    t.api.get.mockReturnValueOnce(of(doc({ id: 9, number: 'EST-0009' })));
    await t.go({ id: '9' });
    slow.next(doc({ id: 8, number: 'EST-0008' }));
    await t.settle();
    expect(t.c.doc().number).toBe('EST-0009');
  });

  it('cancels with the time stamp read, and holds the print button while a slip is made', async () => {
    const t = await setup({ id: '7' });
    vi.stubGlobal('confirm', () => true);
    t.api.setStatus.mockReturnValue(of(doc({ status: 'cancelled' })));
    t.c.setStatus(t.c.doc(), 'cancelled');
    expect(t.api.setStatus).toHaveBeenCalledWith(7, 'cancelled', 't1');
    const pdf = new Subject<Blob>();
    t.api.slip.mockReturnValue(pdf);
    await t.settle();
    const button = [...t.el.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('Print slip'),
    )!;
    button.click();
    await t.settle();
    expect(button.disabled).toBe(true);
    pdf.error(new HttpErrorResponse({ status: 500 }));
    await t.settle();
    expect(button.disabled).toBe(false);
  });

  it('shows empty percent labour as 0', async () => {
    const t = await setup();
    const g = t.c.lines.at(0);
    g.controls.labour_type.setValue('percent');
    expect(t.c.labourNote(g)).toBe('0 % adds to fine');
  });

  it('asks before leaving unsaved lines, and not otherwise', async () => {
    const t = await setup();
    const ask = vi.fn(() => false);
    vi.stubGlobal('confirm', ask);
    const unload = () => {
      const e = new Event('beforeunload', { cancelable: true });
      window.dispatchEvent(e);
      return e.defaultPrevented;
    };
    expect(t.c.canLeave()).toBe(true);
    expect(unload()).toBe(false);
    t.fill();
    expect(t.c.canLeave()).toBe(false);
    expect(ask).toHaveBeenCalledTimes(1);
    expect(unload()).toBe(true);
  });
});
