import { PendingOrdersComponent } from './pending-orders.component';
import { DatePipe } from '@angular/common';
import { ExhibitionMessagesComponent } from './exhibition-messages.component';
import { TopDesignsComponent } from './top-designs.component';
import { Component, computed, inject, input, signal } from '@angular/core';
import { rxResource, toSignal } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatButtonToggleModule } from '@angular/material/button-toggle';
import { MatDialog } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSnackBar } from '@angular/material/snack-bar';
import { MatTabsModule } from '@angular/material/tabs';
import { Router, RouterLink } from '@angular/router';
import { AuthService } from '../../core/auth.service';
import { toApiError } from '../../core/errors';
import {
  Exhibition,
  ExhibitionsApi,
  ExOrderRow,
  Visitor,
  exhibitionToday,
  formatMobile,
} from '../../core/exhibitions-api';
import { saveBlob } from '../../shared/download';
import { PrintTagsData, PrintTagsDialogComponent } from '../../shared/print-tags-dialog.component';
import {
  CustomerDialogComponent,
  CustomerDialogData,
  CustomerDialogResult,
} from './customer-dialog.component';
import { receptionNext } from './reception-next';
import { DayCounterComponent } from './day-counter.component';
import { StallAssetsComponent } from './stall-assets.component';
import { ExhibitionDialogComponent } from './exhibition-dialog.component';

/**
 * One exhibition at the stall: the day's orders (print the day sheet, send unsent orders on WhatsApp
 * one by one) and the visitors (add one, mark interest). Admins also edit it and print the QR poster.
 */
@Component({
  selector: 'app-exhibition-detail',
  imports: [
    PendingOrdersComponent,
    DatePipe,
    DayCounterComponent,
    StallAssetsComponent,
    ReactiveFormsModule,
    RouterLink,
    MatButtonModule,
    MatButtonToggleModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
    MatTabsModule,
    ExhibitionMessagesComponent,
    TopDesignsComponent,
  ],
  template: `
    <div class="page">
      <p><a routerLink="/exhibitions">← Exhibitions</a></p>
      @if (ex.value(); as e) {
        <div class="row head">
          <div>
            <h1>{{ e.name }}</h1>
            <p class="muted">
              {{ e.starts_on }}{{ e.ends_on !== e.starts_on ? ' to ' + e.ends_on : '' }}
              {{ e.place ? '· ' + e.place : '' }} · visitor form
              {{ e.form_open ? 'open' : 'closed' }}
            </p>
          </div>
          <span class="spacer"></span>
          <button matButton (click)="poster(e)">Print QR poster</button>
          <button matButton (click)="tags()">Print item tags</button>
          <button matButton (click)="backupSlips(e)">Print paper backup slips</button>
          <button matButton (click)="copyLink(e)">Copy form link</button>
          @if (auth.isAdmin()) {
            <button matButton (click)="edit(e)">Edit</button>
          }
          <a matButton="filled" [routerLink]="['/exhibitions', e.id, 'orders', 'new']">New order</a>
        </div>

        <app-pending-orders [exhibitionId]="e.id" />
        <app-day-counter [exhibitionId]="e.id" [day]="day()" [reload]="reload()" />
        <app-stall-assets [exhibitionId]="e.id" [canManage]="auth.isAdmin()" />

        <mat-tab-group [selectedIndex]="tab() === 'visitors' ? 1 : 0">
          <mat-tab label="Orders">
            <div class="row tools">
              <mat-form-field appearance="outline" class="day">
                <mat-label>Day</mat-label>
                <input matInput type="date" [formControl]="dayCtl" />
                <mat-hint>Empty shows every day</mat-hint>
              </mat-form-field>
              <button matButton="outlined" (click)="dayPdf(e)">Print day sheet</button>
              @if (whatsapp.value()?.enabled) {
                <button
                  matButton="outlined"
                  (click)="sendUnsent()"
                  [disabled]="sending() || unsent().length === 0"
                >
                  Send {{ unsent().length }} unsent on WhatsApp
                </button>
              }
            </div>
            @if (!whatsapp.value()?.enabled && !whatsapp.isLoading()) {
              <p class="muted">
                WhatsApp sending is not set up on this server, so orders can be printed but not
                sent.
              </p>
            }
            @if (sending()) {
              <p role="status">
                Sending {{ sentCount() }} of {{ sendTotal() }}… keep this page open.
              </p>
              <mat-progress-bar
                mode="determinate"
                [value]="(100 * sentCount()) / (sendTotal() || 1)"
              />
            }
            @if (orders.isLoading()) {
              <mat-progress-bar mode="indeterminate" aria-label="Loading orders" />
            }
            @if (orders.value(); as rows) {
              <p class="muted" role="status">
                {{ rows.length }} order{{ rows.length === 1 ? '' : 's' }}, {{ pieces() }} pieces
              </p>
              @if (rows.length) {
                <table class="plain stack" aria-label="Orders">
                  <thead>
                    <tr>
                      <th>Order</th>
                      <th>Customer</th>
                      <th class="num">Pieces</th>
                      <th>WhatsApp</th>
                      <th>Taken</th>
                    </tr>
                  </thead>
                  <tbody>
                    @for (o of rows; track o.id) {
                      <tr [class.dropped]="o.status === 'dropped'">
                        <td data-label="Order">
                          <a [routerLink]="['/exhibition-orders', o.id]" class="mono">{{
                            o.number
                          }}</a>
                          @if (o.status === 'dropped') {
                            <span class="muted"> (dropped)</span>
                          } @else if (o.status === 'requested') {
                            <span class="flag"> Request to confirm</span>
                          }
                          @if (o.needs_design) {
                            <span class="flag"> {{ o.needs_design }} need a code</span>
                          }
                        </td>
                        <td data-label="Customer">
                          {{ o.customer_name }}
                          <span class="muted mono">{{
                            fmt(o.customer_mobile, o.customer_country_code)
                          }}</span>
                          {{ o.customer_city }}
                        </td>
                        <td data-label="Pieces" class="num">{{ o.pieces }}</td>
                        <td data-label="WhatsApp">
                          @if (o.whatsapp_sent_at) {
                            sent
                          } @else if (o.status !== 'dropped') {
                            <strong class="unsent-mark">Slip not sent</strong>
                          } @else {
                            not sent
                          }
                        </td>
                        <td data-label="Taken">
                          {{ o.created_at | date: 'd MMM HH:mm' }} {{ o.created_by_name }}
                        </td>
                      </tr>
                    }
                  </tbody>
                </table>
              }
            }
          </mat-tab>
          <mat-tab label="Visitors ({{ visitors.value()?.length ?? 0 }})">
            <div class="row tools">
              <button matButton="outlined" (click)="addVisitor(e)">Add visitor</button>
              <mat-form-field appearance="outline" class="q">
                <mat-label>Find by name, mobile or city</mat-label>
                <input matInput [formControl]="filterCtl" />
              </mat-form-field>
            </div>
            @if (shownVisitors(); as rows) {
              <table class="plain stack" aria-label="Visitors">
                <thead>
                  <tr>
                    <th>Name</th>
                    <th>Mobile</th>
                    <th>City / shop</th>
                    <th>Card</th>
                    <th class="num">Orders</th>
                    <th>Interest</th>
                  </tr>
                </thead>
                <tbody>
                  @for (v of rows; track v.id) {
                    <tr>
                      <td data-label="Name">
                        <a [routerLink]="['/customers', v.id]">{{ v.name }}</a>
                        @if (v.details_missing) {
                          <span class="missing" title="Fill the rest from the visiting card"
                            >· details missing</span
                          >
                        }
                      </td>
                      <td data-label="Mobile" class="mono">{{ fmt(v.mobile, v.country_code) }}</td>
                      <td data-label="City / shop">
                        {{ v.city }}{{ v.shop_name ? ' · ' + v.shop_name : '' }}
                      </td>
                      <td data-label="Card">
                        @if (v.has_card_photo) {
                          Saved
                        } @else {
                          <a
                            [routerLink]="['/customers', v.id]"
                            [queryParams]="{ visitorsOf: e.id }"
                            >Add photo</a
                          >
                        }
                      </td>
                      <td data-label="Orders" class="num">
                        <a
                          [routerLink]="['/exhibitions', e.id, 'orders', 'new']"
                          [queryParams]="{ customer: v.id }"
                          >{{ v.orders }} · new</a
                        >
                      </td>
                      <td data-label="Interest">
                        <mat-button-toggle-group
                          [value]="v.interest"
                          (change)="setInterest(e, v, $event.value)"
                          [attr.aria-label]="'Interest of ' + v.name"
                        >
                          <mat-button-toggle value="interested">Interested</mat-button-toggle>
                          <mat-button-toggle value="not_interested">Not</mat-button-toggle>
                        </mat-button-toggle-group>
                      </td>
                    </tr>
                  }
                </tbody>
              </table>
            }
          </mat-tab>
          <mat-tab label="Top designs">
            <p class="muted">
              Ranked by pieces asked for{{ day() ? ' on ' + day() : ', every day' }}. Pick a day on
              the Orders tab.
            </p>
            <app-top-designs [exhibitionId]="e.id" [day]="day()" [canSend]="auth.isAdmin()" />
          </mat-tab>
          <mat-tab label="WhatsApp messages">
            <app-exhibition-messages [exhibitionId]="e.id" [canEdit]="auth.isAdmin()" />
          </mat-tab>
        </mat-tab-group>
      } @else if (ex.error()) {
        <div class="error-box" role="alert">Could not load this exhibition.</div>
      } @else {
        <mat-progress-bar mode="indeterminate" aria-label="Loading" />
      }
    </div>
  `,
  styles: `
    .missing {
      color: var(--mat-sys-error);
      font-size: 0.85em;
    }
    .head h1 {
      margin: 0;
    }
    .spacer {
      flex: 1;
    }
    .tools {
      margin: 12px 0;
    }
    .num {
      text-align: right;
    }
    .flag {
      color: #b45309;
      font-size: 0.85em;
    }
    .dropped {
      opacity: 0.6;
    }
    .q {
      min-width: 260px;
    }
    .unsent-mark {
      color: #b45309;
    }
  `,
})
export class ExhibitionDetailComponent {
  protected readonly auth = inject(AuthService);
  private readonly api = inject(ExhibitionsApi);
  private readonly dialog = inject(MatDialog);
  private readonly snack = inject(MatSnackBar);
  readonly id = input.required<string>();
  /** ?tab=visitors opens the Visitors tab (reception lands here after adding a visitor). */
  readonly tab = input<string>();
  private readonly router = inject(Router);
  protected readonly fmt = formatMobile;

  protected readonly dayCtl = new FormControl(exhibitionToday(), { nonNullable: true });
  protected readonly filterCtl = new FormControl('', { nonNullable: true });
  protected readonly day = toSignal(this.dayCtl.valueChanges, { initialValue: this.dayCtl.value });
  protected readonly filter = toSignal(this.filterCtl.valueChanges, { initialValue: '' });
  protected readonly sending = signal(false);
  protected readonly sentCount = signal(0);
  protected readonly sendTotal = signal(0);
  protected readonly reload = signal(0);

  protected readonly ex = rxResource({
    params: () => ({ id: +this.id(), r: this.reload() }),
    stream: ({ params }) => this.api.get(params.id),
  });
  protected readonly orders = rxResource({
    params: () => ({ id: +this.id(), day: this.day(), r: this.reload() }),
    stream: ({ params }) => this.api.orders(params.id, params.day),
  });
  protected readonly visitors = rxResource({
    params: () => ({ id: +this.id(), r: this.reload() }),
    stream: ({ params }) => this.api.visitors(params.id),
  });
  protected readonly whatsapp = rxResource({ stream: () => this.api.whatsappStatus() });

  protected readonly pieces = computed(() =>
    (this.orders.value() ?? [])
      .filter((o) => o.status !== 'dropped')
      .reduce((n, o) => n + o.pieces, 0),
  );
  protected readonly unsent = computed<ExOrderRow[]>(() =>
    (this.orders.value() ?? []).filter((o) => o.status !== 'dropped' && !o.whatsapp_sent_at),
  );
  protected readonly shownVisitors = computed<Visitor[]>(() => {
    const q = this.filter().trim().toLowerCase();
    const digits = q.replace(/\D/g, '');
    return (this.visitors.value() ?? []).filter(
      (v) =>
        !q ||
        v.name.toLowerCase().includes(q) ||
        v.city.toLowerCase().includes(q) ||
        v.shop_name.toLowerCase().includes(q) ||
        (digits.length >= 3 && v.mobile.includes(digits)),
    );
  });

  tags(): void {
    this.dialog.open<PrintTagsDialogComponent, PrintTagsData>(PrintTagsDialogComponent, {
      data: {},
      maxWidth: '95vw',
    });
  }

  backupSlips(e: Exhibition): void {
    this.api.backupSlipsPdf(e.id, 5).subscribe({
      next: (b) => saveBlob(b, `${e.name} backup order slips.pdf`),
      error: async (err) => this.snack.open((await toApiError(err)).message, 'OK'),
    });
  }

  poster(e: Exhibition): void {
    this.api.visitorPoster(e.id).subscribe({
      next: (b) => saveBlob(b, `${e.name} visitor QR.pdf`),
      error: async (err) => this.snack.open((await toApiError(err)).message, 'OK'),
    });
  }

  copyLink(e: Exhibition): void {
    const link = e.visitor_url || location.origin + e.visitor_path;
    navigator.clipboard?.writeText(link).then(
      () => this.snack.open('Visitor form link copied', 'OK', { duration: 3000 }),
      () => this.snack.open(link, 'OK'),
    );
  }

  edit(e: Exhibition): void {
    this.dialog
      .open<ExhibitionDialogComponent, Exhibition | null, Exhibition>(ExhibitionDialogComponent, {
        data: e,
      })
      .afterClosed()
      .subscribe((x) => x && this.reload.update((n) => n + 1));
  }

  dayPdf(e: Exhibition): void {
    this.api.dayPdf(e.id, this.day()).subscribe({
      next: (b) => saveBlob(b, `${e.name} orders ${this.day() || 'all days'}.pdf`),
      error: async (err) => this.snack.open((await toApiError(err)).message, 'OK'),
    });
  }

  /** Reception adds a visitor: one without a card photo goes on to their page for it, then back here. */
  addVisitor(e: Exhibition): void {
    this.dialog
      .open<CustomerDialogComponent, CustomerDialogData, CustomerDialogResult>(
        CustomerDialogComponent,
        { data: { exhibitionId: e.id, exhibitionName: e.name, pickLabel: 'Close' } },
      )
      .afterClosed()
      .subscribe((r) => {
        if (!r) return;
        const n = receptionNext(r);
        this.snack.open(n.message, 'OK', { duration: 4000 });
        if (n.commands[0] === '/customers')
          this.router.navigate(n.commands, { queryParams: n.queryParams });
        else this.reload.update((x) => x + 1);
      });
  }

  setInterest(e: Exhibition, v: Visitor, interest: Visitor['interest']): void {
    this.api.setInterest(e.id, v.id, interest ?? '').subscribe({
      error: async (err) => this.snack.open((await toApiError(err)).message, 'OK'),
    });
  }

  /** Sends the unsent orders one at a time, a few seconds apart, so the WhatsApp number is not flagged. */
  async sendUnsent(): Promise<void> {
    const list = this.unsent();
    this.sending.set(true);
    this.sentCount.set(0);
    this.sendTotal.set(list.length);
    const failed: string[] = [];
    for (const o of list) {
      try {
        await new Promise<void>((resolve, reject) =>
          this.api.sendWhatsApp(o.id).subscribe({ next: () => resolve(), error: reject }),
        );
      } catch {
        failed.push(o.number);
      }
      this.sentCount.update((n) => n + 1);
      await new Promise((r) => setTimeout(r, 4000));
    }
    this.sending.set(false);
    this.reload.update((n) => n + 1);
    this.snack.open(
      failed.length
        ? `Not sent: ${failed.join(', ')}. Open each order to see why.`
        : `Sent ${list.length} orders`,
      'OK',
    );
  }
}
