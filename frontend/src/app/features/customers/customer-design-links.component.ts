import { DatePipe } from '@angular/common';
import { Component, DestroyRef, effect, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatSelectModule } from '@angular/material/select';
import { MatSnackBar } from '@angular/material/snack-bar';
import { ApiService } from '../../core/api.service';
import { toApiError } from '../../core/errors';
import { DesignLink, ExhibitionsApi, QueuedStatus } from '../../core/exhibitions-api';

/** How often, and for how long, the screen asks whether a queued link went. */
const POLL_MS = 3000;
const POLL_TRIES = 60;

/** The line staff read about a link sent on WhatsApp. */
export function sendLine(m: QueuedStatus | null): string {
  if (!m) return '';
  switch (m.status) {
    case 'queued':
      return 'Sending on WhatsApp…';
    case 'sent':
      return 'Sent on WhatsApp.';
    case 'failed':
      return `WhatsApp could not send it: ${m.error || 'no reason given'}`;
    default:
      return `Not sent: ${m.error || 'skipped'}`;
  }
}

/**
 * A customer's own design link (Keyur, Dec 27): staff pick the categories and how long it lasts. It
 * goes to the customer through the portal's WhatsApp server and send queue (Keyur, Dec 28: "Always
 * use the API"), never through a wa.me link. A failed send shows the server's reason and goes again
 * only when staff press Send again. The visitor's cart comes back as an order request.
 */
@Component({
  selector: 'app-customer-design-links',
  imports: [DatePipe, ReactiveFormsModule, MatButtonModule, MatFormFieldModule, MatSelectModule],
  template: `
    <h2>Design link</h2>
    <p class="muted small">
      The customer's own page of designs to pick from: photo, code, name and size, no prices or
      weights. What they send comes in as an order request for you to confirm. The link can be
      forwarded, so it expires and you can turn it off.
    </p>
    <div class="row wrap">
      <mat-form-field appearance="outline">
        <mat-label>Exhibition</mat-label>
        <mat-select [formControl]="exhibition">
          @for (e of exhibitions.value() ?? []; track e.id) {
            <mat-option [value]="e.id">{{ e.name }}</mat-option>
          }
        </mat-select>
      </mat-form-field>
      <mat-form-field appearance="outline" class="cats">
        <mat-label>Categories to show</mat-label>
        <mat-select [formControl]="categories" multiple>
          @for (c of categoryList.value() ?? []; track c.id) {
            <mat-option [value]="c.id">{{ c.name }}</mat-option>
          }
        </mat-select>
      </mat-form-field>
      <mat-form-field appearance="outline">
        <mat-label>Lasts</mat-label>
        <mat-select [formControl]="days">
          @for (d of dayChoices; track d) {
            <mat-option [value]="d">{{ d }} day{{ d === 1 ? '' : 's' }}</mat-option>
          }
        </mat-select>
      </mat-form-field>
      <button
        matButton="filled"
        type="button"
        (click)="make(true)"
        [disabled]="busy() || !exhibition.value || !categories.value.length || optOut()"
      >
        Send a link on WhatsApp
      </button>
      <button
        matButton="outlined"
        type="button"
        (click)="make(false)"
        [disabled]="busy() || !exhibition.value || !categories.value.length"
      >
        Make a link only
      </button>
    </div>
    @if (optOut()) {
      <p class="muted small">They asked for no WhatsApp messages, so a link can only be copied.</p>
    }
    @if (!categories.value.length) {
      <p class="muted small">Pick at least one category.</p>
    }
    @if (made(); as m) {
      <div class="made" role="status">
        <div class="mono link">{{ m }}</div>
        @if (sent(); as q) {
          <div
            [class.error-box]="q.status === 'failed' || q.status === 'skipped'"
            [attr.role]="q.status === 'failed' ? 'alert' : 'status'"
          >
            {{ line(q) }}
          </div>
        }
        <div class="row wrap">
          <button matButton type="button" (click)="copy(m)">Copy the link</button>
          @if (sent()?.status === 'failed') {
            <button matButton="filled" type="button" (click)="retry()" [disabled]="busy()">
              Send again
            </button>
          }
        </div>
        <p class="muted small">
          This is the only time the link is shown. Make a new one if it is lost.
        </p>
      </div>
    }
    @if (error()) {
      <div class="error-box" role="alert">{{ error() }}</div>
    }
    @if (links.value(); as list) {
      @for (l of list; track l.id) {
        <div class="row wrap item">
          <span>{{ l.exhibition_name }}</span>
          <span class="muted"
            >made {{ l.created_at | date: 'd MMM' }} ·
            {{ l.active ? 'open until ' + (l.expires_at | date: 'd MMM') : 'closed' }} · opened
            {{ l.opens }} time{{ l.opens === 1 ? '' : 's' }} · {{ l.requests }} request{{
              l.requests === 1 ? '' : 's'
            }}</span
          >
          <span class="spacer"></span>
          @if (l.active) {
            <button matButton type="button" (click)="revoke(l)" [disabled]="busy()">
              Turn off
            </button>
          }
        </div>
      }
    }
  `,
  styles: `
    .wrap {
      flex-wrap: wrap;
      gap: 8px;
      align-items: baseline;
    }
    .cats {
      min-width: 240px;
    }
    .small {
      font-size: 0.85em;
    }
    .spacer {
      flex: 1;
    }
    .item {
      border-bottom: 1px solid var(--mat-sys-outline-variant);
      padding: 4px 0;
    }
    .made {
      padding: 8px 12px;
      border-radius: 8px;
      background: var(--mat-sys-surface-container);
      margin-bottom: 8px;
    }
    .link {
      word-break: break-all;
    }
  `,
})
export class CustomerDesignLinksComponent {
  private readonly api = inject(ExhibitionsApi);
  private readonly masters = inject(ApiService);
  private readonly snack = inject(MatSnackBar);
  readonly customerId = input.required<number>();
  readonly name = input('');
  readonly countryCode = input('91');
  readonly mobile = input('');
  readonly optOut = input(false);
  protected readonly dayChoices = [1, 3, 7, 14, 30];
  protected readonly exhibition = new FormControl<number | null>(null);
  protected readonly categories = new FormControl<number[]>([], { nonNullable: true });
  protected readonly days = new FormControl(7, { nonNullable: true });
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly made = signal('');
  /** The WhatsApp message carrying the link just made, while it is checked. */
  protected readonly sent = signal<QueuedStatus | null>(null);
  protected readonly line = sendLine;
  private timer: ReturnType<typeof setTimeout> | undefined;
  protected readonly exhibitions = rxResource({ stream: () => this.api.list() });
  protected readonly categoryList = rxResource({ stream: () => this.masters.categories() });
  protected readonly links = rxResource({
    params: () => this.customerId(),
    stream: ({ params }) => this.api.designLinks(params),
  });
  constructor() {
    inject(DestroyRef).onDestroy(() => clearTimeout(this.timer));
    // Start on the newest exhibition.
    effect(() => {
      const list = this.exhibitions.value();
      if (list?.length && !this.exhibition.value) this.exhibition.setValue(list[0].id);
    });
  }

  protected make(send: boolean): void {
    const eid = this.exhibition.value;
    if (!eid) return;
    this.busy.set(true);
    this.error.set('');
    clearTimeout(this.timer);
    this.sent.set(null);
    this.api
      .makeDesignLink(this.customerId(), {
        exhibition_id: eid,
        category_ids: this.categories.value,
        days: this.days.value,
        send,
      })
      .subscribe({
        next: (l) => {
          this.busy.set(false);
          this.made.set(l.url || location.origin + (l.path ?? ''));
          this.links.reload();
          if (l.queue_id) this.watch({ id: l.queue_id, kind: 'design_link', status: 'queued' }, 0);
        },
        error: async (e) => {
          this.busy.set(false);
          this.error.set((await toApiError(e)).message);
        },
      });
  }

  /** Shows the message's state and asks again every few seconds until it went or failed. */
  private watch(m: QueuedStatus, tries: number): void {
    this.sent.set(m);
    if (m.status !== 'queued') return;
    if (tries >= POLL_TRIES) {
      this.error.set(
        'The link is still waiting in the WhatsApp queue. Its state shows under WhatsApp messages on this page.',
      );
      return;
    }
    this.timer = setTimeout(() => {
      this.api.queuedStatus(this.customerId(), m.id).subscribe({
        next: (n) => this.watch(n, tries + 1),
        error: () => this.watch(m, tries + 1),
      });
    }, POLL_MS);
  }

  protected retry(): void {
    const m = this.sent();
    if (!m) return;
    this.busy.set(true);
    this.error.set('');
    this.api.retryQueued(this.customerId(), m.id).subscribe({
      next: (n) => {
        this.busy.set(false);
        this.watch(n, 0);
      },
      error: async (e) => {
        this.busy.set(false);
        this.error.set((await toApiError(e)).message);
      },
    });
  }

  protected copy(url: string): void {
    navigator.clipboard.writeText(url).then(
      () => this.snack.open('Link copied', 'OK', { duration: 2000 }),
      () => this.snack.open('Could not copy; select the link instead', 'OK', { duration: 4000 }),
    );
  }

  protected revoke(l: DesignLink): void {
    this.busy.set(true);
    this.api.revokeDesignLink(l.id).subscribe({
      next: () => {
        this.busy.set(false);
        this.links.reload();
      },
      error: async (e) => {
        this.busy.set(false);
        this.error.set((await toApiError(e)).message);
      },
    });
  }
}
