import { Component, inject, input, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MatSnackBar } from '@angular/material/snack-bar';
import { toApiError } from '../../core/errors';
import { rxResource } from '@angular/core/rxjs-interop';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { ExhibitionsApi } from '../../core/exhibitions-api';

/** The day-end summary: designs ranked by pieces asked for, for the chosen day or every day. */
@Component({
  selector: 'app-top-designs',
  imports: [MatButtonModule, MatProgressBarModule],
  template: `
    @if (top.isLoading()) {
      <mat-progress-bar mode="indeterminate" aria-label="Loading" />
    }
    @if (top.value(); as rows) {
      @if (rows.length) {
        <table class="table">
          <thead>
            <tr>
              <th>#</th>
              <th>Design</th>
              <th class="num">Pieces</th>
              <th class="num">Orders</th>
            </tr>
          </thead>
          <tbody>
            @for (r of rows; track r.design_code; let i = $index) {
              <tr>
                <td>{{ i + 1 }}</td>
                <td>
                  <span class="mono">{{ r.design_code }}</span> {{ r.design_name }}
                </td>
                <td class="num">{{ r.pieces }}</td>
                <td class="num">{{ r.orders }}</td>
              </tr>
            }
          </tbody>
        </table>
        @if (canSend()) {
          <p>
            <button matButton="tonal" (click)="send()" [disabled]="busy()">
              Send this list to visitors on WhatsApp
            </button>
          </p>
          <p class="muted">
            Goes only to this exhibition's visitors who agreed to WhatsApp updates and did not opt
            out, through the queue with the pause between messages.
          </p>
        }
      } @else {
        <p class="muted">No orders {{ day() ? 'on ' + day() : 'yet' }}.</p>
      }
    }
  `,
  styles: `
    .table {
      border-collapse: collapse;
      width: 100%;
    }
    .table th,
    .table td {
      text-align: left;
      padding: 6px 8px;
      border-bottom: 1px solid var(--mat-sys-outline-variant);
    }
    .num {
      text-align: right !important;
    }
  `,
})
export class TopDesignsComponent {
  private readonly api = inject(ExhibitionsApi);
  readonly exhibitionId = input.required<number>();
  readonly day = input('');
  readonly canSend = input(false);
  private readonly snack = inject(MatSnackBar);
  protected readonly busy = signal(false);

  send(): void {
    this.busy.set(true);
    this.api.sendTopDesigns(this.exhibitionId(), this.day(), true).subscribe({
      next: (p) => {
        const ok = confirm(
          `Send this to ${p.recipients} visitor${p.recipients === 1 ? '' : 's'} on WhatsApp?\n\n${p.message}`,
        );
        if (!ok || !p.recipients) {
          this.busy.set(false);
          return;
        }
        this.api.sendTopDesigns(this.exhibitionId(), this.day(), false).subscribe({
          next: (r) => {
            this.snack.open(`Queued for ${r.recipients} visitors`, 'OK', { duration: 4000 });
            this.busy.set(false);
          },
          error: async (e) => {
            this.snack.open((await toApiError(e)).message, 'OK');
            this.busy.set(false);
          },
        });
      },
      error: async (e) => {
        this.snack.open((await toApiError(e)).message, 'OK');
        this.busy.set(false);
      },
    });
  }
  protected readonly top = rxResource({
    params: () => ({ id: this.exhibitionId(), day: this.day() }),
    stream: ({ params }) => this.api.topDesigns(params.id, params.day),
  });
}
