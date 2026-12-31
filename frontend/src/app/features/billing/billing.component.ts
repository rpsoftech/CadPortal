import { DatePipe } from '@angular/common';
import { Component, computed, inject, input, linkedSignal, signal } from '@angular/core';
import { rxResource, toSignal } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatPaginatorModule, PageEvent } from '@angular/material/paginator';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSelectModule } from '@angular/material/select';
import { RouterLink } from '@angular/router';
import { debounceTime, distinctUntilChanged, map } from 'rxjs';
import { AuthService } from '../../core/auth.service';
import { BILLING_KINDS, BILLING_KIND_LABEL, BillingApi, BillingKind } from '../../core/billing-api';
import { padPlaces } from '../../core/billing-math';

/** Bills, purchases and opening stock, newest first; the kind is kept in the address (?kind=). */
@Component({
  selector: 'app-billing',
  imports: [
    DatePipe,
    ReactiveFormsModule,
    RouterLink,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
    MatPaginatorModule,
    MatProgressBarModule,
    MatSelectModule,
  ],
  template: `
    <div class="page">
      <h1>Billing</h1>
      <nav class="row kinds" aria-label="Kind">
        @if (kinds().length > 1) {
          @for (k of kinds(); track k) {
            <a
              [matButton]="k === kind() ? 'filled' : 'outlined'"
              routerLink="/billing"
              [queryParams]="{ kind: k }"
              [attr.aria-current]="k === kind() ? 'page' : null"
              >{{ tabs[k] }}</a
            >
          }
          <a matButton="outlined" routerLink="/billing/stock">Stock</a>
        }
        <span class="spacer"></span>
        <a matButton="tonal" [routerLink]="['/billing/new', kind()]">New {{ noun() }}</a>
      </nav>

      <form class="row filters" aria-label="Filter the list" (submit)="$event.preventDefault()">
        <mat-form-field appearance="outline" class="q">
          <mat-label>Search number, party or notes</mat-label>
          <input matInput type="search" [formControl]="q" autocomplete="off" />
        </mat-form-field>
        <mat-form-field appearance="outline" class="status">
          <mat-label>Status</mat-label>
          <mat-select [formControl]="status">
            <mat-option value="">All</mat-option>
            <mat-option value="active">Active</mat-option>
            <mat-option value="cancelled">Cancelled</mat-option>
          </mat-select>
        </mat-form-field>
      </form>

      @if (docs.isLoading()) {
        <mat-progress-bar mode="indeterminate" aria-label="Loading" />
      }
      @if (docs.error()) {
        <div class="error-box" role="alert">Could not load the list.</div>
      } @else if (docs.value(); as d) {
        <p class="muted" role="status">{{ d.total }} found</p>
        @if (d.items.length) {
          <table class="plain stack" [attr.aria-label]="tabs[kind()]">
            <thead>
              <tr>
                <th scope="col">Number</th>
                <th scope="col">Date</th>
                <th scope="col">Party</th>
                <th scope="col">Status</th>
                <th scope="col" class="num">Fine gold g</th>
                <th scope="col" class="num">Fine silver g</th>
                <th scope="col" class="num">Labour Rs</th>
              </tr>
            </thead>
            <tbody>
              @for (r of d.items; track r.id) {
                <tr>
                  <td data-label="Number">
                    <a class="mono" [routerLink]="['/billing', r.id]">{{ r.number }}</a>
                  </td>
                  <td data-label="Date">{{ r.doc_date | date: 'mediumDate' }}</td>
                  <td data-label="Party" class="party">{{ r.party_name || '–' }}</td>
                  <td data-label="Status">
                    {{ r.status === 'cancelled' ? 'Cancelled' : 'Active' }}
                  </td>
                  <td data-label="Fine gold g" class="num">{{ pad(r.totals.fine_gold_g, 3) }}</td>
                  <td data-label="Fine silver g" class="num">
                    {{ pad(r.totals.fine_silver_g, 3) }}
                  </td>
                  <td data-label="Labour Rs" class="num">{{ pad(r.totals.labour_rs, 2) }}</td>
                </tr>
              }
            </tbody>
          </table>
          @if (d.total > pageSizeOptions[0]) {
            <mat-paginator
              [length]="d.total"
              [pageSize]="pageSize()"
              [pageIndex]="pageIndex()"
              [pageSizeOptions]="pageSizeOptions"
              (page)="onPage($event)"
              showFirstLastButtons
              aria-label="Select page"
            />
          }
        } @else {
          <p class="muted">Nothing here yet.</p>
        }
      }
    </div>
  `,
  styles: `
    h1 {
      margin: 0 0 8px;
    }
    .kinds {
      margin-bottom: 16px;
    }
    .spacer {
      flex: 1;
    }
    .filters {
      gap: 12px;
      align-items: flex-start;
    }
    .q {
      flex: 1;
      min-width: 220px;
    }
    .status {
      width: 200px;
    }
    .party {
      max-width: 28ch;
      overflow-wrap: anywhere;
    }
    @media (max-width: 720px) {
      .status {
        width: 100%;
      }
      .party {
        max-width: none;
      }
    }
  `,
})
export class BillingComponent {
  private readonly api = inject(BillingApi);
  private readonly auth = inject(AuthService);

  /** ?kind= */
  readonly kindParam = input<string>(undefined, { alias: 'kind' });

  protected readonly pad = padPlaces;
  /** Reception makes bills only; the server refuses it the other kinds. */
  protected readonly kinds = computed<readonly BillingKind[]>(() =>
    this.auth.isReception() ? ['sale'] : BILLING_KINDS,
  );
  protected readonly tabs: Record<BillingKind, string> = {
    sale: 'Bills',
    purchase: 'Purchases',
    opening: 'Opening stock',
  };
  protected readonly kind = computed<BillingKind>(
    () => this.kinds().find((k) => k === this.kindParam()) ?? 'sale',
  );
  protected readonly noun = computed(() => BILLING_KIND_LABEL[this.kind()].toLowerCase());

  protected readonly q = new FormControl('', { nonNullable: true });
  protected readonly status = new FormControl('', { nonNullable: true });
  private readonly qValue = toSignal(
    this.q.valueChanges.pipe(
      debounceTime(300),
      map((v) => v.trim()),
      distinctUntilChanged(),
    ),
    { initialValue: '' },
  );
  private readonly statusValue = toSignal(this.status.valueChanges, { initialValue: '' });

  protected readonly pageSizeOptions = [25, 50, 100];
  protected readonly pageSize = signal(25);
  /** A new kind or filter starts again from the first page. */
  protected readonly pageIndex = linkedSignal(() => {
    this.kind();
    this.qValue();
    this.statusValue();
    return 0;
  });

  protected readonly docs = rxResource({
    params: () => ({
      kind: this.kind(),
      q: this.qValue(),
      status: this.statusValue(),
      limit: this.pageSize(),
      offset: this.pageIndex() * this.pageSize(),
    }),
    stream: ({ params }) => this.api.list(params),
  });

  protected onPage(e: PageEvent): void {
    this.pageSize.set(e.pageSize);
    this.pageIndex.set(e.pageIndex);
  }
}
