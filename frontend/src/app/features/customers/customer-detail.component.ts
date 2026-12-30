import { firstValueFrom } from 'rxjs';
import { HttpEventType } from '@angular/common/http';
import { DatePipe } from '@angular/common';
import { Component, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { ShopContactsComponent, WA_STATUS } from './shop-contacts.component';
import { CustomerDesignLinksComponent } from './customer-design-links.component';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSnackBar } from '@angular/material/snack-bar';
import { Router, RouterLink } from '@angular/router';
import { QrScanData, QrScanDialogComponent } from '../../shared/qr-scan-dialog.component';
import { toApiError } from '../../core/errors';
import { CardCropData, CardCropDialogComponent } from '../../shared/card-crop-dialog.component';
import { UPLOAD_IDLE, UploadView, uploadView } from '../../shared/upload-view';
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
    CustomerDesignLinksComponent,
    DatePipe,
    ReactiveFormsModule,
    RouterLink,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
    MatCheckboxModule,
    ShopContactsComponent,
  ],
  template: `
    <div class="page narrow">
      @if (visitorsOf()) {
        <p>
          <a [routerLink]="['/exhibitions', visitorsOf()]" [queryParams]="{ tab: 'visitors' }"
            >← Today's visitors</a
          >
        </p>
      } @else {
        <p><a routerLink="/customers">← Customers</a></p>
      }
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
          {{ c.source === 'import' ? 'from the sheet import' : '' }}
          {{ c.source === 'whatsapp' ? 'from the WhatsApp chat' : '' }}
        </p>
        <p>
          {{
            c.whatsapp_verified_at
              ? 'Number checked with a WhatsApp code on ' +
                (c.whatsapp_verified_at | date: 'd MMM y')
              : 'Number not checked with a WhatsApp code'
          }}
          · {{ waStatus[c.whatsapp_status] }}
        </p>
        <div class="row">
          <mat-checkbox [checked]="!!c.staff_checked_at" (change)="staffCheck(c, $event.checked)"
            >Number checked with the visiting card</mat-checkbox
          >
          <mat-checkbox [checked]="c.whatsapp_opt_out" (change)="optOut(c, $event.checked)"
            >Asked for no WhatsApp messages</mat-checkbox
          >
        </div>

        <h2>Visiting card</h2>
        @if (visitorsOf() && !c.card_photo_url) {
          <p class="note" role="status">
            Take the visiting card photo now. Once it saves, you go back to today's visitor list.
          </p>
        }
        @if (c.card_photo_url) {
          <a [href]="c.card_photo_url" target="_blank" rel="noopener noreferrer"
            ><img class="card" [src]="c.card_photo_url" alt="Visiting card of {{ c.name }}"
          /></a>
        } @else {
          <p class="muted">No photo yet.</p>
        }
        <input
          #cardInput
          class="hidden-file"
          type="file"
          accept="image/*"
          capture="environment"
          (change)="cardPhoto(c, $event)"
        />
        <button
          matButton="outlined"
          type="button"
          (click)="cardInput.click()"
          [disabled]="cardUpload().busy"
        >
          {{ c.card_photo_url ? 'Replace the photo' : 'Add a photo' }}
        </button>
        @if (cardUpload(); as u) {
          @if (u.busy) {
            <div class="upload" role="status" aria-live="polite">
              <span>{{ u.label }}</span>
              <mat-progress-bar
                aria-label="Upload progress"
                [mode]="u.progress === null ? 'indeterminate' : 'determinate'"
                [value]="u.progress ?? 0"
              />
            </div>
          } @else if (u.error) {
            <div class="error-box" role="alert">
              The photo was not saved: {{ u.error }}
              <button matButton type="button" (click)="retryCardPhoto(c)">Try again</button>
            </div>
          }
        }

        <h2>Other numbers of this shop</h2>
        <app-shop-contacts [customerId]="c.id" [contacts]="c.contacts" (changed)="refresh()" />

        <h2>Designs they liked</h2>
        <div class="row">
          <mat-form-field appearance="outline">
            <mat-label>Design code</mat-label>
            <input matInput [formControl]="likeCode" (keydown.enter)="like(c)" />
          </mat-form-field>
          <button matButton="outlined" (click)="like(c)" [disabled]="!likeCode.value.trim()">
            Add
          </button>
          <button matButton="outlined" (click)="scanLike(c)">Scan a tag</button>
          <span class="spacer"></span>
          <button
            matButton="tonal"
            (click)="sendLiked(c)"
            [disabled]="!liked.value()?.length || c.whatsapp_opt_out"
          >
            Send the list on WhatsApp
          </button>
        </div>
        <ul>
          @for (d of liked.value() ?? []; track d.design_id) {
            <li>
              <span class="mono">{{ d.code }}</span> {{ d.name }}{{ d.size ? ' · ' + d.size : '' }}
              <button matButton (click)="unlike(c, d.design_id)">Remove</button>
            </li>
          } @empty {
            <li class="muted">None marked.</li>
          }
        </ul>

        <app-customer-design-links
          [customerId]="c.id"
          [name]="c.name"
          [countryCode]="c.country_code"
          [mobile]="c.mobile"
          [optOut]="c.whatsapp_opt_out"
        />

        <h2>Orders</h2>
        @if (c.orders.length) {
          <ul>
            @for (o of c.orders; track o.id) {
              <li>
                <a [routerLink]="['/exhibition-orders', o.id]" class="mono">{{ o.number }}</a> ·
                {{ o.exhibition_name }} · {{ o.created_at | date: 'd MMM y'
                }}{{ o.status === 'dropped' ? ' · dropped' : ''
                }}{{ o.status === 'requested' ? ' · request to confirm' : '' }}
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
              @if (!c.whatsapp_opt_out) {
                <button
                  matButton
                  type="button"
                  (click)="sendWelcome(c.id, v.exhibition_id)"
                  [disabled]="busy()"
                >
                  Send welcome
                </button>
              }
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
        <h3>Waiting or sent from the queue</h3>
        <ul>
          @for (q of c.queue; track q.id) {
            <li>
              {{ q.created_at | date: 'd MMM HH:mm' }} · {{ kinds[q.kind] ?? q.kind }} ·
              {{ q.status }}{{ q.error ? ': ' + q.error : '' }}
              @if (q.status === 'failed') {
                <button matButton type="button" (click)="retryQueued(c, q.id)">Send again</button>
              }
            </li>
          } @empty {
            <li class="muted">Nothing queued.</li>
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
    .note {
      margin: 0 0 8px;
      font-weight: 500;
    }
    .upload {
      display: flex;
      flex-direction: column;
      gap: 4px;
      max-width: 360px;
      margin: 8px 0;
    }
    .narrow {
      max-width: 800px;
    }
    .spacer {
      flex: 1;
    }
    .card {
      max-width: 320px;
      max-height: 200px;
      border-radius: 8px;
      display: block;
      margin-bottom: 8px;
    }
    .hidden-file {
      display: none;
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
  /** ?visitorsOf=<exhibition id>: reception came here from adding a visitor, to take the card photo. */
  readonly visitorsOf = input<string>();
  private readonly router = inject(Router);
  protected readonly fmt = formatMobile;
  protected readonly chat = chatLink;
  protected readonly remark = new FormControl('', { nonNullable: true });
  protected readonly busy = signal(false);
  private readonly reload = signal(0);
  protected readonly c = rxResource({
    params: () => ({ id: +this.id(), r: this.reload() }),
    stream: ({ params }) => this.api.customer(params.id),
  });

  protected readonly waStatus = WA_STATUS;
  protected readonly kinds: Record<string, string> = {
    greeting: 'welcome',
    contact_card: 'contact card',
    liked_designs: 'liked designs list',
    design_link: 'design link',
  };
  protected readonly likeCode = new FormControl('', { nonNullable: true });
  protected readonly liked = rxResource({
    params: () => ({ id: +this.id(), r: this.reload() }),
    stream: ({ params }) => this.api.likedDesigns(params.id),
  });

  refresh(): void {
    this.reload.update((n) => n + 1);
  }

  private done = {
    next: () => this.refresh(),
    error: async (e: unknown) => this.snack.open((await toApiError(e)).message, 'OK'),
  };

  staffCheck(c: CustomerDetail, checked: boolean): void {
    this.api.setStaffCheck(c.id, checked).subscribe(this.done);
  }

  optOut(c: CustomerDetail, optOut: boolean): void {
    this.api.setOptOut(c.id, optOut).subscribe(this.done);
  }

  /** The visiting card photo on its way: shown as a bar with the percentage, and an error with Try again. */
  protected readonly cardUpload = signal<UploadView>(UPLOAD_IDLE);
  private cardFile: File | null = null;

  async cardPhoto(c: CustomerDetail, ev: Event): Promise<void> {
    const input = ev.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = ''; // the same photo can be picked again
    if (!file) return;
    // Crop to the card first (photos carry a lot of table and background), which also makes it small.
    const cropped = await firstValueFrom(
      this.dialog
        .open<CardCropDialogComponent, CardCropData, File>(CardCropDialogComponent, {
          data: { file },
          maxWidth: '95vw',
          autoFocus: false,
        })
        .afterClosed(),
    );
    if (!cropped) return;
    this.cardFile = cropped;
    this.sendCardPhoto(c);
  }

  retryCardPhoto(c: CustomerDetail): void {
    if (this.cardFile) this.sendCardPhoto(c);
  }

  private sendCardPhoto(c: CustomerDetail): void {
    const file = this.cardFile;
    if (!file) return;
    this.cardUpload.set(uploadView(0, file.size));
    this.api.uploadCardPhoto(c.id, file).subscribe({
      next: (ev) => {
        if (ev.type === HttpEventType.UploadProgress)
          this.cardUpload.set(uploadView(ev.loaded, ev.total ?? file.size));
        else if (ev.type === HttpEventType.Response) {
          this.cardUpload.set(UPLOAD_IDLE);
          this.cardFile = null;
          this.snack.open('Visiting card photo saved', 'OK', { duration: 3000 });
          const back = this.visitorsOf();
          // Reception's flow: back to today's visitor list once the card is in.
          if (back)
            this.router.navigate(['/exhibitions', back], { queryParams: { tab: 'visitors' } });
          else this.refresh();
        }
      },
      error: async (e: unknown) =>
        this.cardUpload.set({ ...UPLOAD_IDLE, error: (await toApiError(e)).message }),
    });
  }

  like(c: CustomerDetail, scanned = false): void {
    const code = this.likeCode.value.trim();
    if (!code) return;
    const exhibition = c.visits[0]?.exhibition_id ?? 0;
    this.api.likeDesign(c.id, code, exhibition).subscribe({
      next: () => {
        this.likeCode.setValue('');
        this.refresh();
        if (scanned)
          this.snack
            .open(`${code} added to the liked designs`, 'Scan next', { duration: 6000 })
            .onAction()
            .subscribe(() => this.scanLike(c));
      },
      error: this.done.error,
    });
  }

  /** Scans a design tag with the camera and adds it to the liked list; the scanner closes on a read. */
  scanLike(c: CustomerDetail): void {
    this.dialog
      .open<QrScanDialogComponent, QrScanData, string>(QrScanDialogComponent, {
        data: { title: 'Scan a liked design' },
        maxWidth: '95vw',
      })
      .afterClosed()
      .subscribe((code) => {
        if (!code) return;
        this.likeCode.setValue(code);
        this.like(c, true);
      });
  }

  unlike(c: CustomerDetail, designId: number): void {
    this.api.unlikeDesign(c.id, designId).subscribe(this.done);
  }

  sendLiked(c: CustomerDetail): void {
    this.api.sendLikedDesigns(c.id).subscribe({
      next: () => {
        this.snack.open('The list will go out with the next queued messages', 'OK', {
          duration: 4000,
        });
        this.refresh();
      },
      error: this.done.error,
    });
  }

  /** A failed message goes again only when staff press for it (no retry on its own). */
  retryQueued(c: CustomerDetail, id: number): void {
    this.api.retryQueued(c.id, id).subscribe({
      next: () => {
        this.snack.open('Queued again: it goes with the next queued messages', 'OK', {
          duration: 4000,
        });
        this.refresh();
      },
      error: this.done.error,
    });
  }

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

  /** Queues the exhibition's welcome; when one already went, asks before sending another. */
  sendWelcome(customerId: number, exhibitionId: number, again = false): void {
    this.busy.set(true);
    this.api.sendWelcome(customerId, exhibitionId, again).subscribe({
      next: () => {
        this.busy.set(false);
        this.reload.update((n) => n + 1);
        this.snack.open('Welcome queued: it goes with the next queued messages', 'OK', {
          duration: 4000,
        });
      },
      error: async (e) => {
        this.busy.set(false);
        const body = (e as { error?: { already_sent?: boolean } })?.error;
        if (!again && body?.already_sent) {
          const msg = (await toApiError(e)).message;
          if (confirm(msg.charAt(0).toUpperCase() + msg.slice(1) + '. Send it again?')) {
            this.sendWelcome(customerId, exhibitionId, true);
          }
          return;
        }
        this.snack.open((await toApiError(e)).message, 'OK', { duration: 6000 });
      },
    });
  }
}
