import { Component, inject, input } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { ExhibitionsApi } from '../../core/exhibitions-api';

/** The day-end summary: designs ranked by pieces asked for, for the chosen day or every day. */
@Component({
  selector: 'app-top-designs',
  imports: [MatProgressBarModule],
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
  protected readonly top = rxResource({
    params: () => ({ id: this.exhibitionId(), day: this.day() }),
    stream: ({ params }) => this.api.topDesigns(params.id, params.day),
  });
}
