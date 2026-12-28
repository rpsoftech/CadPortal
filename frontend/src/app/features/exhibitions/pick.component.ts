import { DatePipe } from '@angular/common';
import { Component, computed, effect, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSelectModule } from '@angular/material/select';
import { toApiError } from '../../core/errors';
import { ExhibitionsApi, PickDesign } from '../../core/exhibitions-api';
import { CartItem, byCategory, cartLines, searchDesigns } from './pick-cart';

/**
 * A stall visitor's own page (no login): the designs staff chose for them, to pick with pieces and
 * alloy and send as an order request. Staff confirm it; nothing is ordered until then.
 */
@Component({
  selector: 'app-pick',
  imports: [
    DatePipe,
    FormsModule,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
    MatSelectModule,
  ],
  template: `
    <div class="page pick">
      @if (page.isLoading()) {
        <mat-progress-bar mode="indeterminate" aria-label="Loading the designs" />
      }
      @if (loadError(); as e) {
        <div class="error-box" role="alert">{{ e }}</div>
      }
      @if (sent(); as s) {
        <h1>Thank you{{ page.value()?.name ? ', ' + page.value()?.name : '' }}</h1>
        <p>
          Your order request <strong class="mono">{{ s.number }}</strong> for {{ s.pieces }}
          pieces has reached us. We will confirm it with you.
        </p>
        @if (canSendMore()) {
          <button matButton type="button" (click)="sent.set(null)">Pick more designs</button>
        }
      } @else if (page.value(); as p) {
        <h1>{{ p.name ? 'Hi ' + p.name : 'Welcome' }}</h1>
        <p class="muted">
          Designs from {{ p.exhibition }}. Choose pieces for the ones you like and send your order
          request. This page is open until {{ p.expires_at | date: 'd MMM y' }}.
        </p>
        <mat-form-field appearance="outline" class="full">
          <mat-label>Find a design</mat-label>
          <input matInput [(ngModel)]="query" (ngModelChange)="q.set($event)" autocomplete="off" />
        </mat-form-field>
        @for (g of groups(); track g.category) {
          <h2>{{ g.category }}</h2>
          <div class="grid">
            @for (d of g.designs; track d.code) {
              <div class="tile" [class.picked]="(cart()[d.code]?.pieces ?? 0) > 0">
                @if (d.photo_url) {
                  <img [src]="d.photo_url" [alt]="d.name || d.code" loading="lazy" />
                } @else {
                  <div class="nophoto">No photo</div>
                }
                <div class="mono code">{{ d.code }}</div>
                <div class="small">{{ d.name }}{{ d.size ? ' · ' + d.size : '' }}</div>
                <div class="row qty">
                  <button
                    matIconButton
                    type="button"
                    (click)="add(d, -1)"
                    [attr.aria-label]="'One less ' + d.code"
                  >
                    −
                  </button>
                  <span class="n">{{ cart()[d.code]?.pieces ?? 0 }}</span>
                  <button
                    matIconButton
                    type="button"
                    (click)="add(d, 1)"
                    [attr.aria-label]="'One more ' + d.code"
                  >
                    +
                  </button>
                </div>
                @if ((cart()[d.code]?.pieces ?? 0) > 0) {
                  @if (d.locked_alloy) {
                    <div class="small muted">Made in {{ d.locked_alloy }}</div>
                  } @else {
                    <select
                      class="alloy"
                      [ngModel]="cart()[d.code].purity"
                      (ngModelChange)="setAlloy(d, $event)"
                      [attr.aria-label]="'Alloy for ' + d.code"
                    >
                      @for (a of p.alloys; track a) {
                        <option [value]="a">{{ a }}</option>
                      }
                    </select>
                  }
                }
              </div>
            }
          </div>
        }
        @if (!groups().length) {
          <p class="muted">No designs match.</p>
        }
        <div class="bar">
          <mat-form-field appearance="outline" class="full">
            <mat-label>A note for us (optional)</mat-label>
            <textarea matInput rows="2" maxlength="500" [(ngModel)]="notes"></textarea>
          </mat-form-field>
          @if (sendError()) {
            <div class="error-box" role="alert">{{ sendError() }}</div>
          }
          <div class="row">
            <strong>{{ lines().length }} designs, {{ pieces() }} pieces</strong>
            <span class="spacer"></span>
            <button
              matButton="filled"
              type="button"
              (click)="send()"
              [disabled]="busy() || !lines().length || !canSendMore()"
            >
              Send my order request
            </button>
          </div>
          @if (!canSendMore()) {
            <p class="muted small">This link has sent all its requests. Ask us for a new one.</p>
          }
        </div>
      }
    </div>
  `,
  styles: `
    .pick {
      max-width: 1000px;
      padding-bottom: 180px;
    }
    .full {
      width: 100%;
    }
    .grid {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
      gap: 12px;
    }
    .tile {
      border: 1px solid var(--mat-sys-outline-variant);
      border-radius: 10px;
      padding: 8px;
      display: flex;
      flex-direction: column;
      gap: 4px;
    }
    .tile.picked {
      border-color: var(--mat-sys-primary);
      box-shadow: 0 0 0 1px var(--mat-sys-primary);
    }
    .tile img,
    .nophoto {
      width: 100%;
      aspect-ratio: 1;
      object-fit: cover;
      border-radius: 6px;
      background: var(--mat-sys-surface-container);
    }
    .nophoto {
      display: flex;
      align-items: center;
      justify-content: center;
      color: var(--mat-sys-on-surface-variant);
    }
    .code {
      font-weight: 600;
      word-break: break-all;
    }
    .small {
      font-size: 0.85em;
    }
    .qty {
      align-items: center;
      justify-content: center;
    }
    .n {
      min-width: 32px;
      text-align: center;
      font-weight: 600;
    }
    .alloy {
      width: 100%;
      padding: 6px;
      border-radius: 6px;
    }
    .bar {
      position: fixed;
      left: 0;
      right: 0;
      bottom: 0;
      padding: 8px 16px;
      background: var(--mat-sys-surface);
      border-top: 1px solid var(--mat-sys-outline-variant);
      max-width: 1000px;
      margin: 0 auto;
    }
    .spacer {
      flex: 1;
    }
  `,
})
export class PickComponent {
  private readonly api = inject(ExhibitionsApi);
  readonly token = input.required<string>();
  protected readonly page = rxResource({
    params: () => this.token(),
    stream: ({ params }) => this.api.publicPick(params),
  });
  protected readonly loadError = signal('');
  protected readonly cart = signal<Record<string, CartItem>>({});
  protected readonly q = signal('');
  protected query = '';
  protected notes = '';
  protected readonly busy = signal(false);
  protected readonly sendError = signal('');
  protected readonly sent = signal<{ number: string; pieces: number } | null>(null);
  private readonly sentCount = signal(0);
  protected readonly groups = computed(() =>
    byCategory(searchDesigns(this.page.value()?.designs ?? [], this.q())),
  );
  protected readonly lines = computed(() =>
    cartLines(this.page.value()?.designs ?? [], this.cart()),
  );
  protected readonly pieces = computed(() => this.lines().reduce((n, l) => n + l.pieces, 0));
  protected readonly canSendMore = computed(() => {
    const p = this.page.value();
    return !p || p.requests + this.sentCount() < p.max_requests;
  });

  constructor() {
    effect(async () => {
      const e = this.page.error();
      this.loadError.set(e ? (await toApiError(e)).message : '');
    });
  }

  protected add(d: PickDesign, by: number): void {
    const p = this.page.value();
    this.cart.update((c) => {
      const cur = c[d.code] ?? { pieces: 0, purity: d.locked_alloy || p?.alloys[0] || '' };
      const pieces = Math.max(0, Math.min(100000, cur.pieces + by));
      return { ...c, [d.code]: { ...cur, pieces } };
    });
  }

  protected setAlloy(d: PickDesign, purity: string): void {
    this.cart.update((c) => ({ ...c, [d.code]: { ...c[d.code], purity } }));
  }

  protected send(): void {
    this.busy.set(true);
    this.sendError.set('');
    this.api
      .sendPickOrder(this.token(), { notes: this.notes.trim(), lines: this.lines() })
      .subscribe({
        next: (r) => {
          this.busy.set(false);
          this.sent.set(r);
          this.sentCount.update((n) => n + 1);
          this.cart.set({});
          this.notes = '';
          window.scrollTo({ top: 0 });
        },
        error: async (e) => {
          this.busy.set(false);
          this.sendError.set((await toApiError(e)).message);
        },
      });
  }
}
