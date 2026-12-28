import { Component, inject, signal } from '@angular/core';
import { rxResource, toSignal } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatPaginatorModule, PageEvent } from '@angular/material/paginator';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSelectModule } from '@angular/material/select';
import { Router, RouterLink } from '@angular/router';
import { debounceTime, distinctUntilChanged } from 'rxjs';
import { AuthService } from '../../core/auth.service';
import { ExhibitionsApi, formatMobile } from '../../core/exhibitions-api';
import { CustomerImportDialogComponent } from './customer-import-dialog.component';
import { MatSnackBar } from '@angular/material/snack-bar';
import {
  CustomerDialogComponent,
  CustomerDialogData,
  CustomerDialogResult,
} from '../exhibitions/customer-dialog.component';
import { receptionNext } from '../exhibitions/reception-next';

/** The customer list shared by every exhibition: search by name, mobile, city or shop. */
@Component({
  selector: 'app-customers',
  imports: [
    ReactiveFormsModule,
    RouterLink,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
    MatPaginatorModule,
    MatSelectModule,
    MatProgressBarModule,
  ],
  template: `
    <div class="page">
      <div class="row">
        <h1>Customers</h1>
        <span class="spacer"></span>
        @if (auth.isAdmin()) {
          <button matButton (click)="importSheet()">Import from a sheet</button>
        }
        <button matButton="filled" (click)="add()">New customer</button>
      </div>
      <div class="row">
        <mat-form-field appearance="outline" class="q">
          <mat-label>Search name, mobile, city or shop</mat-label>
          <input matInput type="search" [formControl]="q" autocomplete="off" />
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>WhatsApp code</mat-label>
          <mat-select [formControl]="checked" aria-label="Filter by WhatsApp code check">
            <mat-option value="">All numbers</mat-option>
            <mat-option value="yes">Checked with a code</mat-option>
            <mat-option value="no">Not checked</mat-option>
          </mat-select>
        </mat-form-field>
      </div>
      @if (page.isLoading()) {
        <mat-progress-bar mode="indeterminate" aria-label="Loading customers" />
      }
      @if (page.value(); as p) {
        <p class="muted" role="status">{{ p.total }} customer{{ p.total === 1 ? '' : 's' }}</p>
        <table class="plain stack" aria-label="Customers">
          <thead>
            <tr>
              <th>Name</th>
              <th>Mobile</th>
              <th>City</th>
              <th>Shop</th>
              <th>Type</th>
              <th>WhatsApp</th>
              <th>Number</th>
            </tr>
          </thead>
          <tbody>
            @for (c of p.items; track c.id) {
              <tr>
                <td data-label="Name">
                  <a [routerLink]="['/customers', c.id]">{{ c.name }}</a>
                </td>
                <td data-label="Mobile" class="mono">{{ fmt(c.mobile, c.country_code) }}</td>
                <td data-label="City">{{ c.city }}</td>
                <td data-label="Shop">{{ c.shop_name }}</td>
                <td data-label="Type">{{ c.customer_type }}</td>
                <td data-label="WhatsApp">{{ c.whatsapp_consent ? 'agreed' : '-' }}</td>
                <td data-label="Number">
                  @if (c.whatsapp_verified_at) {
                    <span class="ok">Checked</span>
                  } @else {
                    <span class="warn">Not checked</span>
                  }
                </td>
              </tr>
            }
          </tbody>
        </table>
        <mat-paginator
          [length]="p.total"
          [pageSize]="size"
          [pageIndex]="index()"
          (page)="onPage($event)"
          [hidePageSize]="true"
        />
      }
    </div>
  `,
  styles: `
    .spacer {
      flex: 1;
    }
    .q {
      width: min(480px, 100%);
    }
    .ok {
      color: var(--mat-sys-primary);
    }
    .warn {
      color: var(--mat-sys-error);
      font-weight: 500;
    }
  `,
})
export class CustomersComponent {
  private readonly api = inject(ExhibitionsApi);
  private readonly dialog = inject(MatDialog);
  private readonly router = inject(Router);
  private readonly snack = inject(MatSnackBar);
  protected readonly auth = inject(AuthService);
  protected readonly fmt = formatMobile;
  protected readonly size = 50;
  protected readonly q = new FormControl('', { nonNullable: true });
  private readonly query = toSignal(
    this.q.valueChanges.pipe(debounceTime(250), distinctUntilChanged()),
    { initialValue: '' },
  );
  protected readonly checked = new FormControl<'' | 'yes' | 'no'>('', { nonNullable: true });
  private readonly checkedValue = toSignal(this.checked.valueChanges, {
    initialValue: '' as const,
  });
  protected readonly index = signal(0);
  protected readonly page = rxResource({
    params: () => ({ q: this.query().trim(), i: this.index(), checked: this.checkedValue() }),
    stream: ({ params }) =>
      this.api.customers(params.q, this.size, params.i * this.size, 0, params.checked),
  });

  onPage(e: PageEvent): void {
    this.index.set(e.pageIndex);
  }

  importSheet(): void {
    this.dialog
      .open(CustomerImportDialogComponent, { width: '640px', maxWidth: '95vw' })
      .afterClosed()
      .subscribe((done) => done && this.index.set(0));
  }

  /** Reception adds a visitor here too: the dialog ticks today's exhibition, then goes on to the card. */
  add(): void {
    this.dialog
      .open<CustomerDialogComponent, CustomerDialogData, CustomerDialogResult>(
        CustomerDialogComponent,
        { data: {} },
      )
      .afterClosed()
      .subscribe((r) => {
        if (!r) return;
        const n = receptionNext(r);
        this.snack.open(n.message, 'OK', { duration: 4000 });
        this.router.navigate(n.commands, { queryParams: n.queryParams });
      });
  }
}
