import { provideZonelessChangeDetection } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { of } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DayStats, ExhibitionsApi } from '../../core/exhibitions-api';
import {
  DAY_COUNTER_REFRESH_MS,
  DayCounterComponent,
  dayCounterTitle,
} from './day-counter.component';

const stats: DayStats = {
  day: '2026-12-26',
  visitors: 42,
  new_visitors: 30,
  returning: 12,
  interested: 20,
  no_card: 3,
  orders: 9,
  pieces: 57,
};

describe('dayCounterTitle', () => {
  it('names today, another date or every day', () => {
    expect(dayCounterTitle('2026-12-26', '2026-12-26')).toBe('Today');
    expect(dayCounterTitle('2026-12-27', '2026-12-26')).toBe('2026-12-27');
    expect(dayCounterTitle('', '2026-12-26')).toBe('All days so far');
  });
});

describe('DayCounterComponent', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('shows the counts and reads them again every minute', async () => {
    const api = { dayStats: vi.fn(() => of(stats)) };
    TestBed.resetTestingModule();
    TestBed.configureTestingModule({
      imports: [DayCounterComponent],
      providers: [provideZonelessChangeDetection(), { provide: ExhibitionsApi, useValue: api }],
    });
    const f = TestBed.createComponent(DayCounterComponent);
    f.componentRef.setInput('exhibitionId', 3);
    f.componentRef.setInput('day', '2026-12-26');
    f.detectChanges();
    await f.whenStable();
    f.detectChanges();
    const text = (f.nativeElement as HTMLElement).textContent ?? '';
    expect(api.dayStats).toHaveBeenCalledWith(3, '2026-12-26');
    for (const s of [
      '42visitors',
      '30new',
      '12returning',
      '9orders',
      '57pieces',
      '3no card photo',
    ]) {
      expect(text.replace(/\s+/g, '')).toContain(s.replace(/\s+/g, ''));
    }
    const calls = api.dayStats.mock.calls.length;
    vi.advanceTimersByTime(DAY_COUNTER_REFRESH_MS);
    f.detectChanges();
    await f.whenStable();
    expect(api.dayStats.mock.calls.length).toBeGreaterThan(calls);
  });
});
