import { DatePipe } from '@angular/common';
import { Component, inject, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { MatSnackBar } from '@angular/material/snack-bar';
import { toApiError } from '../../core/errors';
import { BulkResult, ExhibitionsApi } from '../../core/exhibitions-api';

/**
 * One WhatsApp message to many visitors, through the send queue with the pause from Settings.
 * It goes only to customers who agreed to updates, did not opt out, and whose number is checked
 * with a code or known to be on WhatsApp. A preview shows the count before anything is sent.
 */
@Component({
  selector: 'app-bulk-message',
  imports: [
    DatePipe,
    ReactiveFormsModule,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
    MatSelectModule,
  ],
  template: `
    <div class="page narrow">
      <h1>Message to many visitors</h1>
      <p class="muted">
        Goes only to customers who agreed to WhatsApp updates and whose number is checked with a
        code or known to be on WhatsApp. Messages go one at a time with the pause set in Settings.
      </p>
      <form class="col" (submit)="$event.preventDefault(); preview()">
        <mat-form-field appearance="outline">
          <mat-label>Who</mat-label>
          <mat-select [formControl]="exhibition">
            <mat-option [value]="0">Every customer</mat-option>
            @for (e of exhibitions.value() ?? []; track e.id) {
              <mat-option [value]="e.id">Visitors of {{ e.name }}</mat-option>
            }
          </mat-select>
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Message</mat-label>
          <textarea matInput rows="6" [formControl]="message"></textarea>
          <mat-hint
            >Tags: {{ '{' }}customer_name{{ '}' }}, {{ '{' }}shop_name{{ '}' }},
            {{ '{' }}exhibition_name{{ '}' }}, {{ '{' }}contact_name{{ '}' }},
            {{ '{' }}contact_numbers{{ '}' }}</mat-hint
          >
        </mat-form-field>
        @if (error()) {
          <div class="error-box" role="alert">{{ error() }}</div>
        }
        <div class="row">
          <button matButton="tonal" type="submit" [disabled]="busy()">Preview</button>
        </div>
      </form>
      @if (checked(); as p) {
        <h2>Preview</h2>
        <pre class="preview">{{ p.preview }}</pre>
        <p>
          This goes to <strong>{{ p.recipients }}</strong>
          {{ p.recipients === 1 ? 'person' : 'people' }}.
        </p>
        <div class="row">
          <button matButton="filled" type="button" (click)="send()" [disabled]="busy()">
            Send to {{ p.recipients }} {{ p.recipients === 1 ? 'person' : 'people' }}
          </button>
          <button matButton type="button" (click)="checked.set(null)">Change it</button>
        </div>
      }

      <h2>Sent and waiting</h2>
      @if (batches.value(); as list) {
        @if (!list.length) {
          <p class="muted">No messages to many people yet.</p>
        } @else {
          <table class="plain stack" aria-label="Messages to many people">
            <thead>
              <tr>
                <th>When</th>
                <th>Message</th>
                <th>Progress</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              @for (b of list; track b.batch) {
                <tr>
                  <td data-label="When">{{ b.created_at | date: 'd MMM, h:mm a' }}</td>
                  <td data-label="Message" class="sample">{{ b.sample }}</td>
                  <td data-label="Progress">
                    {{ b.sent }} sent of {{ b.total
                    }}{{ b.queued ? ', ' + b.queued + ' waiting' : ''
                    }}{{ b.failed ? ', ' + b.failed + ' failed' : ''
                    }}{{ b.skipped ? ', ' + b.skipped + ' not sent' : '' }}
                  </td>
                  <td>
                    @if (b.queued) {
                      <button matButton type="button" (click)="cancel(b.batch)" [disabled]="busy()">
                        Stop the rest
                      </button>
                    }
                  </td>
                </tr>
              }
            </tbody>
          </table>
        }
        <button matButton type="button" (click)="batches.reload()">Refresh</button>
      }
    </div>
  `,
  styles: `
    .narrow {
      max-width: 760px;
    }
    .col {
      display: flex;
      flex-direction: column;
      gap: 8px;
    }
    .preview {
      white-space: pre-wrap;
      background: var(--mat-sys-surface-container);
      padding: 12px;
      border-radius: 8px;
    }
    .sample {
      max-width: 320px;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
  `,
})
export class BulkMessageComponent {
  private readonly api = inject(ExhibitionsApi);
  private readonly snack = inject(MatSnackBar);
  protected readonly exhibition = new FormControl(0, { nonNullable: true });
  protected readonly message = new FormControl('', { nonNullable: true });
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly checked = signal<BulkResult | null>(null);
  protected readonly exhibitions = rxResource({ stream: () => this.api.list() });
  protected readonly batches = rxResource({ stream: () => this.api.bulkBatches() });

  constructor() {
    // A change to who or what asks for a new preview before sending.
    this.exhibition.valueChanges.subscribe(() => this.checked.set(null));
    this.message.valueChanges.subscribe(() => this.checked.set(null));
  }

  preview(): void {
    this.call(true, (r) => this.checked.set(r));
  }

  send(): void {
    const n = this.checked()?.recipients ?? 0;
    if (!confirm(`Send this WhatsApp message to ${n} ${n === 1 ? 'person' : 'people'}?`)) return;
    this.call(false, (r) => {
      this.checked.set(null);
      this.message.setValue('');
      this.batches.reload();
      this.snack.open(`Queued for ${r.recipients}: they go one at a time`, 'OK', {
        duration: 5000,
      });
    });
  }

  cancel(batch: string): void {
    if (!confirm('Stop the messages of this send that have not gone yet?')) return;
    this.busy.set(true);
    this.api.cancelBulk(batch).subscribe({
      next: (r) => {
        this.busy.set(false);
        this.batches.reload();
        this.snack.open(`${r.cancelled} not sent`, 'OK', { duration: 4000 });
      },
      error: async (e) => {
        this.busy.set(false);
        this.error.set((await toApiError(e)).message);
      },
    });
  }

  private call(dryRun: boolean, done: (r: BulkResult) => void): void {
    this.busy.set(true);
    this.error.set('');
    this.api
      .sendBulk({
        exhibition_id: this.exhibition.value,
        message: this.message.value,
        dry_run: dryRun,
      })
      .subscribe({
        next: (r) => {
          this.busy.set(false);
          done(r);
        },
        error: async (e) => {
          this.busy.set(false);
          this.error.set((await toApiError(e)).message);
        },
      });
  }
}
