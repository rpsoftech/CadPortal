import { Component, DestroyRef, computed, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { DayStats, ExhibitionsApi, exhibitionToday } from '../../core/exhibitions-api';

/** How often the counter reads the numbers again while the page is open. */
export const DAY_COUNTER_REFRESH_MS = 60_000;

/** The heading over the counter: "Today", the date picked, or every day. */
export function dayCounterTitle(day: string, today = exhibitionToday()): string {
  if (!day) return 'All days so far';
  return day === today ? 'Today' : day;
}

/**
 * Reception's big "today" counter at the top of an exhibition (Keyur, Dec 26): visitors so far, new
 * against returning, orders and pieces, and visitors still without a card photo. Counts only.
 */
@Component({
  selector: 'app-day-counter',
  template: `
    @if (stats.value(); as s) {
      <section class="counter" aria-label="Today's counts" aria-live="polite">
        <h2>{{ title() }}</h2>
        <div class="tiles">
          <div class="tile main">
            <span class="n">{{ s.visitors }}</span><span class="l">visitors</span>
          </div>
          <div class="tile">
            <span class="n">{{ s.new_visitors }}</span><span class="l">new</span>
          </div>
          <div class="tile">
            <span class="n">{{ s.returning }}</span><span class="l">returning</span>
          </div>
          <div class="tile">
            <span class="n">{{ s.orders }}</span><span class="l">orders</span>
          </div>
          <div class="tile">
            <span class="n">{{ s.pieces }}</span><span class="l">pieces</span>
          </div>
          <div class="tile">
            <span class="n">{{ s.interested }}</span><span class="l">interested</span>
          </div>
          <div class="tile" [class.warn]="s.no_card > 0">
            <span class="n">{{ s.no_card }}</span><span class="l">no card photo</span>
          </div>
        </div>
      </section>
    }
  `,
  styles: `
    .counter {
      margin: 8px 0 16px;
    }
    .counter h2 {
      margin: 0 0 8px;
      font-size: 1rem;
    }
    .tiles {
      display: flex;
      flex-wrap: wrap;
      gap: 8px;
    }
    .tile {
      display: flex;
      flex-direction: column;
      align-items: center;
      min-width: 84px;
      padding: 8px 12px;
      border: 1px solid var(--mat-sys-outline-variant, #ccc);
      border-radius: 8px;
    }
    .tile .n {
      font-size: 1.75rem;
      font-weight: 600;
      line-height: 1.1;
    }
    .tile.main .n {
      font-size: 2.5rem;
    }
    .tile .l {
      font-size: 0.8rem;
    }
    .tile.warn .n {
      color: #b45309;
    }
  `,
})
export class DayCounterComponent {
  private readonly api = inject(ExhibitionsApi);
  readonly exhibitionId = input.required<number>();
  /** The day picked on the page; "" counts every day. */
  readonly day = input('');
  /** Bumped by the page when it changes something the counts depend on. */
  readonly reload = input(0);
  private readonly tick = signal(0);
  protected readonly title = computed(() => dayCounterTitle(this.day()));
  protected readonly stats = rxResource<
    DayStats,
    { id: number; day: string; r: number; t: number }
  >({
    params: () => ({ id: this.exhibitionId(), day: this.day(), r: this.reload(), t: this.tick() }),
    stream: ({ params }) => this.api.dayStats(params.id, params.day),
  });

  constructor() {
    const timer = setInterval(() => this.tick.update((n) => n + 1), DAY_COUNTER_REFRESH_MS);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }
}
