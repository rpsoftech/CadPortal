import { DatePipe } from '@angular/common';
import { Component, computed, inject, input, output } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { PendingOrder } from './offline-orders';
import { OfflineOrdersService } from './offline-orders.service';

/**
 * The orders kept on this phone for an exhibition, waiting for internet. Each shows who it is for and,
 * when the server refused it, why, with Try again, Fix in the form and Remove.
 */
@Component({
  selector: 'app-pending-orders',
  imports: [DatePipe, MatButtonModule],
  template: `
    @if (mine().length) {
      <section class="pending" aria-label="Orders kept on this phone">
        <h2>{{ mine().length }} order{{ mine().length === 1 ? '' : 's' }} kept on this phone</h2>
        <p class="muted small">
          @if (svc.offline()) {
            They go to the portal and get their order numbers as soon as the phone is online.
          } @else {
            Sending now; the order numbers come from the portal.
          }
        </p>
        @for (o of mine(); track o.ref) {
          <div class="item">
            <div>
              <strong>{{ who(o) }}</strong>
              <span class="muted">
                · {{ o.lines.length }} line{{ o.lines.length === 1 ? '' : 's' }} · kept
                {{ o.savedAt | date: 'd MMM HH:mm' }}</span
              >
              @if (o.error) {
                <div class="error-box" role="alert">Not saved: {{ o.error }}</div>
              }
            </div>
            <div class="row">
              @if (!svc.offline()) {
                <button matButton type="button" (click)="svc.retry(o.ref)">Try again</button>
              }
              @if (canFix()) {
                <button matButton type="button" (click)="fix.emit(o)">Fix in the form</button>
              }
              <button matButton type="button" (click)="remove(o)">Remove</button>
            </div>
          </div>
        }
      </section>
    }
  `,
  styles: `
    .pending {
      border: 1px solid var(--mat-sys-outline-variant);
      border-radius: 12px;
      padding: 8px 12px;
      margin-bottom: 12px;
    }
    h2 {
      font-size: 1.05rem;
      margin: 4px 0;
    }
    .item {
      border-top: 1px solid var(--mat-sys-outline-variant);
      padding: 6px 0;
    }
    .small {
      font-size: 0.85em;
    }
  `,
})
export class PendingOrdersComponent {
  protected readonly svc = inject(OfflineOrdersService);
  /** Only this exhibition's orders; 0 shows all. */
  readonly exhibitionId = input(0);
  /** Whether the page has an order form to fix an order in. */
  readonly canFix = input(false);
  /** Staff chose to fix an order in the form. */
  readonly fix = output<PendingOrder>();
  protected readonly mine = computed(() =>
    this.svc
      .pending()
      .filter((o) => !this.exhibitionId() || o.exhibitionId === this.exhibitionId()),
  );

  protected who(o: PendingOrder): string {
    return o.customer?.name || o.newCustomer?.name || 'Customer';
  }

  protected remove(o: PendingOrder): void {
    if (
      confirm(
        `Remove the order for ${this.who(o)} from this phone? It was never saved in the portal.`,
      )
    )
      this.svc.remove(o.ref);
  }
}
