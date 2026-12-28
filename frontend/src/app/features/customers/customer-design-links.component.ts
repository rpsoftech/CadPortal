import { DatePipe } from '@angular/common';
import { Component, computed, effect, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatSelectModule } from '@angular/material/select';
import { MatSnackBar } from '@angular/material/snack-bar';
import { ApiService } from '../../core/api.service';
import { toApiError } from '../../core/errors';
import { DesignLink, ExhibitionsApi } from '../../core/exhibitions-api';

/** The WhatsApp message staff send from their own phone with the link in it. */
export function linkMessage(url: string, name: string, exhibition: string): string {
  const hi = name && name !== 'Visitor' ? `Hi ${name}, ` : 'Hi, ';
  return `${hi}thank you for visiting us at ${exhibition}. Pick the designs you like here and send us your order: ${url}`;
}

/**
 * A customer's own design link (Keyur, Dec 27): staff pick the categories and how long it lasts, then
 * copy it or send it from their own WhatsApp. The visitor's cart comes back as an order request.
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
        matButton="outlined"
        type="button"
        (click)="make()"
        [disabled]="busy() || !exhibition.value || !categories.value.length"
      >
        Make a link
      </button>
    </div>
    @if (!categories.value.length) {
      <p class="muted small">Pick at least one category.</p>
    }
    @if (made(); as m) {
      <div class="made" role="status">
        <div class="mono link">{{ m }}</div>
        <div class="row wrap">
          <button matButton type="button" (click)="copy(m)">Copy the link</button>
          <a matButton [href]="share(m)" target="_blank" rel="noopener noreferrer"
            >Send from my WhatsApp</a
          >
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
  protected readonly dayChoices = [1, 3, 7, 14, 30];
  protected readonly exhibition = new FormControl<number | null>(null);
  protected readonly categories = new FormControl<number[]>([], { nonNullable: true });
  protected readonly days = new FormControl(7, { nonNullable: true });
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly made = signal('');
  protected readonly exhibitions = rxResource({ stream: () => this.api.list() });
  protected readonly categoryList = rxResource({ stream: () => this.masters.categories() });
  protected readonly links = rxResource({
    params: () => this.customerId(),
    stream: ({ params }) => this.api.designLinks(params),
  });
  private readonly exhibitionName = computed(
    () => (this.exhibitions.value() ?? []).find((e) => e.id === this.exhibition.value)?.name ?? '',
  );

  constructor() {
    // Start on the newest exhibition.
    effect(() => {
      const list = this.exhibitions.value();
      if (list?.length && !this.exhibition.value) this.exhibition.setValue(list[0].id);
    });
  }

  protected make(): void {
    const eid = this.exhibition.value;
    if (!eid) return;
    this.busy.set(true);
    this.error.set('');
    this.api
      .makeDesignLink(this.customerId(), {
        exhibition_id: eid,
        category_ids: this.categories.value,
        days: this.days.value,
      })
      .subscribe({
        next: (l) => {
          this.busy.set(false);
          this.made.set(l.url || location.origin + (l.path ?? ''));
          this.links.reload();
        },
        error: async (e) => {
          this.busy.set(false);
          this.error.set((await toApiError(e)).message);
        },
      });
  }

  protected share(url: string): string {
    const text = linkMessage(url, this.name(), this.exhibitionName());
    return `https://wa.me/${this.countryCode()}${this.mobile()}?text=${encodeURIComponent(text)}`;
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
