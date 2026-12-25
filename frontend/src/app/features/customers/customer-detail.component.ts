import { DatePipe } from '@angular/common';
import { Component, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSnackBar } from '@angular/material/snack-bar';
import { RouterLink } from '@angular/router';
import { toApiError } from '../../core/errors';
import {
  Customer,
  CustomerDetail,
  ExhibitionsApi,
  chatLink,
  formatMobile,
} from '../../core/exhibitions-api';
import {
  CustomerDialogComponent,
  CustomerDialogData,
} from '../exhibitions/customer-dialog.component';

/** One customer: details, visits, exhibition orders, remarks (with who and when) and messages sent. */
@Component({
  selector: 'app-customer-detail',
  imports: [
    DatePipe,
    ReactiveFormsModule,
    RouterLink,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
  ],
  template: `
    <div class="page narrow">
      <p><a routerLink="/customers">← Customers</a></p>
      @if (c.value(); as c) {
        <div class="row">
          <h1>{{ c.name }}</h1>
          <span class="spacer"></span>
          <button matButton (click)="edit(c)">Edit</button>
          <a
            matButton
            [href]="chat(c.mobile, c.country_code)"
            target="_blank"
            rel="noopener noreferrer"
            >Open WhatsApp chat</a
          >
        </div>
        <p>
          <span class="mono">{{ fmt(c.mobile, c.country_code) }}</span> ·
          {{ c.city || 'city not known' }}
          {{ c.shop_name ? '· ' + c.shop_name : '' }}
          {{ c.customer_type ? '· ' + c.customer_type : '' }}
          {{ c.gst_number ? '· GST ' + c.gst_number : '' }}
        </p>
        <p class="muted">
          WhatsApp updates: {{ c.whatsapp_consent ? 'agreed' : 'not agreed' }} · added
          {{ c.created_at | date: 'd MMM y' }}
          {{ c.source === 'visitor_form' ? 'from the visitor form' : '' }}
        </p>

        <h2>Orders</h2>
        @if (c.orders.length) {
          <ul>
            @for (o of c.orders; track o.id) {
              <li>
                <a [routerLink]="['/exhibition-orders', o.id]" class="mono">{{ o.number }}</a> ·
                {{ o.exhibition_name }} · {{ o.created_at | date: 'd MMM y'
                }}{{ o.status === 'dropped' ? ' · dropped' : '' }}
              </li>
            }
          </ul>
        } @else {
          <p class="muted">No orders yet.</p>
        }

        <h2>Remarks</h2>
        <div class="row">
          <mat-form-field appearance="outline" class="grow">
            <mat-label>Add a remark</mat-label>
            <textarea matInput rows="2" [formControl]="remark"></textarea>
          </mat-form-field>
          <button
            matButton="outlined"
            (click)="addRemark(c)"
            [disabled]="!remark.value.trim() || busy()"
          >
            Add
          </button>
        </div>
        <ul>
          @for (r of c.remarks; track r.id) {
            <li>
              {{ r.body }}
              <span class="muted"
                >· {{ r.created_by_name }} · {{ r.created_at | date: 'd MMM y HH:mm'
                }}{{ r.exhibition_name ? ' · ' + r.exhibition_name : '' }}</span
              >
            </li>
          }
        </ul>

        <h2>Visits</h2>
        <ul>
          @for (v of c.visits; track v.id) {
            <li>
              <a [routerLink]="['/exhibitions', v.exhibition_id]">{{ v.exhibition_name }}</a> ·
              {{ v.first_seen_at | date: 'd MMM y'
              }}{{ v.interest ? ' · ' + v.interest.replace('_', ' ') : '' }}
            </li>
          } @empty {
            <li class="muted">No visits recorded.</li>
          }
        </ul>

        <h2>WhatsApp messages</h2>
        <ul>
          @for (m of c.messages; track m.id) {
            <li>
              {{ m.created_at | date: 'd MMM y HH:mm' }} · {{ m.kind }} · {{ m.status
              }}{{ m.error ? ': ' + m.error : '' }}
            </li>
          } @empty {
            <li class="muted">None sent.</li>
          }
        </ul>
      } @else if (c.error()) {
        <div class="error-box" role="alert">Could not load this customer.</div>
      } @else {
        <mat-progress-bar mode="indeterminate" aria-label="Loading" />
      }
    </div>
  `,
  styles: `
    .narrow {
      max-width: 800px;
    }
    .spacer {
      flex: 1;
    }
    .grow {
      flex: 1;
      min-width: 240px;
    }
  `,
})
export class CustomerDetailComponent {
  private readonly api = inject(ExhibitionsApi);
  private readonly dialog = inject(MatDialog);
  private readonly snack = inject(MatSnackBar);
  readonly id = input.required<string>();
  protected readonly fmt = formatMobile;
  protected readonly chat = chatLink;
  protected readonly remark = new FormControl('', { nonNullable: true });
  protected readonly busy = signal(false);
  private readonly reload = signal(0);
  protected readonly c = rxResource({
    params: () => ({ id: +this.id(), r: this.reload() }),
    stream: ({ params }) => this.api.customer(params.id),
  });

  edit(c: CustomerDetail): void {
    this.dialog
      .open<CustomerDialogComponent, CustomerDialogData, Customer>(CustomerDialogComponent, {
        data: { customer: c },
      })
      .afterClosed()
      .subscribe((x) => x && this.reload.update((n) => n + 1));
  }

  addRemark(c: CustomerDetail): void {
    this.busy.set(true);
    this.api.addRemark(c.id, this.remark.value.trim()).subscribe({
      next: () => {
        this.remark.setValue('');
        this.busy.set(false);
        this.reload.update((n) => n + 1);
      },
      error: async (e) => {
        this.busy.set(false);
        this.snack.open((await toApiError(e)).message, 'OK');
      },
    });
  }
}
