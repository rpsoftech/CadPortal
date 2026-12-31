import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { describe, expect, it } from 'vitest';
import { StockRow } from '../../core/billing-api';
import { BillingStockComponent, grams, stockWarning } from './billing-stock.component';

const row = (change: Partial<StockRow> = {}): StockRow => ({
  design_code: 'LR0001',
  item_name: 'Ring',
  metal: 'gold',
  purity: '22KY',
  pieces: 7,
  lines_without_pieces: 0,
  gross_weight_g: '70.5',
  net_weight_g: '70',
  fine_g: '64.12',
  ...change,
});

describe('stock', () => {
  it('pads weights, below zero too', () => {
    expect(grams('70.5')).toBe('70.500');
    expect(grams('-0.25')).toBe('-0.250');
  });

  it('says what to check', () => {
    expect(stockWarning(row())).toBe('');
    expect(stockWarning(row({ pieces: -1 }))).toContain('Below zero');
    expect(stockWarning(row({ net_weight_g: '-0.001' }))).toContain('Below zero');
    expect(stockWarning(row({ lines_without_pieces: 2 }))).toBe('2 lines without pieces');
  });

  it('lists the items and finds one', async () => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
    });
    const f = TestBed.createComponent(BillingStockComponent);
    f.detectChanges();
    TestBed.inject(HttpTestingController)
      .expectOne('/api/v1/billing/stock')
      .flush([row(), row({ design_code: '', item_name: 'Chain', purity: '18KY', pieces: -3 })]);
    await f.whenStable();
    const el: HTMLElement = f.nativeElement;
    expect(el.querySelectorAll('tbody tr')).toHaveLength(2);
    expect(el.textContent).toContain('70.500');
    expect(el.textContent).toContain('Below zero');
    const box = el.querySelector('input')!;
    box.value = '18k';
    box.dispatchEvent(new Event('input'));
    await f.whenStable();
    expect(el.querySelectorAll('tbody tr')).toHaveLength(1);
    expect(el.querySelector('tbody')!.textContent).toContain('Chain');
  });
});
