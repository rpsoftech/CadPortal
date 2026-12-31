import { Component, computed, inject, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { RouterLink } from '@angular/router';
import { BillingApi, StockRow } from '../../core/billing-api';
import { padPlaces } from '../../core/billing-math';

/** What to look at before trusting a row; empty when nothing is wrong. */
export function stockWarning(r: StockRow): string {
  const notes: string[] = [];
  if (r.pieces < 0 || [r.gross_weight_g, r.net_weight_g, r.fine_g].some((w) => w.startsWith('-')))
    notes.push('Below zero: check the entries');
  const n = r.lines_without_pieces;
  if (n) notes.push(`${n} line${n === 1 ? '' : 's'} without pieces`);
  return notes.join('. ');
}

/** 3 decimals, below zero too. */
export function grams(v: string): string {
  return v.startsWith('-') ? `-${padPlaces(v.slice(1), 3)}` : padPlaces(v, 3);
}

/** Stock balance per item, worked out from opening stock, purchases and bills. */
@Component({
  selector: 'app-billing-stock',
  imports: [RouterLink, MatButtonModule, MatFormFieldModule, MatInputModule, MatProgressBarModule],
  template: `
    <div class="page">
      <h1>Stock</h1>
      <p class="muted">
        Opening stock + purchases − bills. Cancelled ones are left out. Fine is net × (touch +
        wastage), without labour.
      </p>
      <a matButton routerLink="/billing">Back to billing</a>
      <div>
        <mat-form-field appearance="outline">
          <mat-label>Find an item or purity</mat-label>
          <input
            matInput
            type="search"
            autocomplete="off"
            (input)="q.set($any($event.target).value)"
          />
        </mat-form-field>
      </div>
      @if (stock.isLoading()) {
        <mat-progress-bar mode="indeterminate" aria-label="Loading" />
      }
      @if (stock.error()) {
        <div class="error-box" role="alert">Could not load the stock.</div>
      } @else if (stock.hasValue()) {
        <p class="muted" role="status">{{ rows().length }} found</p>
        @if (rows().length) {
          <table class="plain stack" aria-label="Stock">
            <thead>
              <tr>
                <th scope="col">Item</th>
                <th scope="col">Metal</th>
                <th scope="col">Purity</th>
                <th scope="col" class="num">Pieces</th>
                <th scope="col" class="num">Gross g</th>
                <th scope="col" class="num">Net g</th>
                <th scope="col" class="num">Fine g</th>
                <th scope="col">Check</th>
              </tr>
            </thead>
            <tbody>
              @for (r of rows(); track $index) {
                <tr>
                  <td data-label="Item" class="item">
                    {{ r.design_code }}
                    @if (r.item_name !== r.design_code) {
                      {{ r.item_name }}
                    }
                  </td>
                  <td data-label="Metal">{{ r.metal === 'silver' ? 'Silver' : 'Gold' }}</td>
                  <td data-label="Purity">{{ r.purity || '–' }}</td>
                  <td data-label="Pieces" class="num">{{ r.pieces }}</td>
                  <td data-label="Gross g" class="num">{{ grams(r.gross_weight_g) }}</td>
                  <td data-label="Net g" class="num">{{ grams(r.net_weight_g) }}</td>
                  <td data-label="Fine g" class="num">{{ grams(r.fine_g) }}</td>
                  <td data-label="Check">{{ warning(r) || '–' }}</td>
                </tr>
              }
            </tbody>
          </table>
        }
      }
    </div>
  `,
  styles: `
    h1 {
      margin: 0 0 8px;
    }
    .item {
      max-width: 32ch;
      overflow-wrap: anywhere;
    }
  `,
})
export class BillingStockComponent {
  private readonly api = inject(BillingApi);
  protected readonly grams = grams;
  protected readonly warning = stockWarning;
  protected readonly q = signal('');
  protected readonly stock = rxResource({ stream: () => this.api.stock() });
  protected readonly rows = computed(() => {
    const q = this.q().trim().toLowerCase();
    return (this.stock.value() ?? []).filter((r) =>
      `${r.design_code} ${r.item_name} ${r.purity}`.toLowerCase().includes(q),
    );
  });
}
