import { DatePipe } from '@angular/common';
import {
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { rxResource, toObservable, toSignal } from '@angular/core/rxjs-interop';
import {
  AbstractControl,
  FormArray,
  FormControl,
  FormGroup,
  ReactiveFormsModule,
  ValidationErrors,
  Validators,
} from '@angular/forms';
import { MatAutocompleteModule } from '@angular/material/autocomplete';
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MatDialog } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSelectModule } from '@angular/material/select';
import { MatSnackBar } from '@angular/material/snack-bar';
import { Router, RouterLink } from '@angular/router';
import { catchError, debounceTime, distinctUntilChanged, of, switchMap } from 'rxjs';
import { toApiError } from '../../core/errors';
import {
  Customer,
  ExhibitionsApi,
  ExOrder,
  ExOrderLineInput,
  StallDesign,
  chatLink,
  formatMobile,
} from '../../core/exhibitions-api';
import { ApiService } from '../../core/api.service';
import { saveBlob } from '../../shared/download';
import { shrinkImage } from '../../shared/image-shrink';
import { QrScanData, QrScanDialogComponent } from '../../shared/qr-scan-dialog.component';
import { CustomerDialogComponent, CustomerDialogData } from './customer-dialog.component';
import { OrderAlloyMemory } from './order-alloy';
import { OrderDraft, draftKey, dropDraft, keepDraft, readDraft } from './order-draft';
import {
  OfflineCustomer,
  isOffline,
  keepAlloys,
  keepDesigns,
  newRef,
  readAlloys,
  readDesigns,
  searchDesigns,
  unknownCodes,
} from './offline-orders';
import { OfflineOrdersService } from './offline-orders.service';
import { PendingOrder } from './offline-orders';
import { PendingOrdersComponent } from './pending-orders.component';
import { AuthService } from '../../core/auth.service';

type LineForm = FormGroup<{
  code: FormControl<string>;
  size: FormControl<string>;
  pieces: FormControl<number>;
  purity: FormControl<string>;
  /** A photo of the piece, for a design not on the portal yet (Keyur, Dec 27). */
  photoKey: FormControl<string>;
  photoUrl: FormControl<string>;
  notes: FormControl<string>;
}>;

/** A line is a design code, or a photo that waits for its code. */
function codeOrPhoto(g: AbstractControl): ValidationErrors | null {
  const v = (g as LineForm).getRawValue();
  return v.code.trim() || v.photoKey ? null : { codeOrPhoto: true };
}

/**
 * Taking an order at the stall, and the order afterwards. A new order picks the customer (search by
 * mobile or name, or add one), then a line per design: code (typed, or a barcode scanner that types
 * and presses Enter), pieces and purity. A saved order prints its slip, is sent on WhatsApp once, can
 * be changed while asked, or dropped.
 */
/**
 * Why an order's slip has not gone to the customer on WhatsApp, for the note on the order page, or ""
 * once it has been sent (or the order is dropped). Names the last failed try's reason when there is one.
 */
export function unsentReason(o: ExOrder | null, whatsAppOn: boolean): string {
  if (!o || o.status !== 'asked' || o.whatsapp_sent_at) return '';
  const failed = [...(o.messages ?? [])]
    .reverse()
    .find((m) => m.kind === 'order' && m.status === 'failed');
  const how = whatsAppOn
    ? 'Use Send on WhatsApp to send it.'
    : 'WhatsApp sending is not set up on the Settings screen.';
  return failed?.error ? `The last try failed: ${failed.error}. ${how}` : how;
}

/**
 * Where a scanned design goes on an order: the line that already has it (one more piece), else the
 * first empty line, else a new line (index -1). Codes match ignoring capitals and spaces round them.
 */
export function scanTarget(codes: string[], code: string): { index: number; existing: boolean } {
  const want = code.trim().toLowerCase();
  const same = codes.findIndex((c) => c.trim().toLowerCase() === want);
  if (same >= 0) return { index: same, existing: true };
  return { index: codes.findIndex((c) => !c.trim()), existing: false };
}

@Component({
  selector: 'app-ex-order',
  imports: [
    DatePipe,
    ReactiveFormsModule,
    RouterLink,
    MatAutocompleteModule,
    MatButtonModule,
    MatCheckboxModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
    MatSelectModule,
    PendingOrdersComponent,
  ],
  template: `
    <div class="page narrow">
      @if (!order()) {
        @if (offline.offline()) {
          <div class="draft" role="status">
            No internet. You can still take the order: it is kept on this phone and gets its order
            number as soon as the phone is online again.
          </div>
        }
        <app-pending-orders
          [exhibitionId]="exhibitionIdNum()"
          [canFix]="true"
          (fix)="fixPending($event)"
        />
      }
      @if (exhibitionIdNum(); as eid) {
        <p>
          <a [routerLink]="['/exhibitions', eid]"
            >← {{ order()?.exhibition_name || 'Exhibition' }}</a
          >
        </p>
      }
      @if (otherDraft(); as d) {
        <div class="draft" role="status">
          <span
            >An order you did not save{{ d.customer ? ' for ' + d.customer.name : '' }} from
            {{ d.savedAt | date: 'HH:mm' }} is kept.</span
          >
          <button matButton type="button" (click)="bringBackDraft()">Bring it back</button>
          <button matButton type="button" (click)="discardDraft()">Discard it</button>
        </div>
      }
      @if (restoredAt(); as at) {
        <div class="draft" role="status">
          <span>Your order not saved yet from {{ at | date: 'HH:mm' }} is back.</span>
          <button matButton type="button" (click)="startOver()">Start over</button>
        </div>
      }
      <h1>
        @if (order(); as o) {
          Order <span class="mono">{{ o.number }}</span>
          @if (o.status === 'dropped') {
            <span class="muted"> (dropped)</span>
          } @else if (o.status === 'requested') {
            <span class="muted"> (request from the customer's design link)</span>
          }
        } @else {
          New order
        }
      </h1>

      @if (loading()) {
        <mat-progress-bar mode="indeterminate" aria-label="Loading" />
      }

      <!-- Customer -->
      <section aria-label="Customer">
        @if (customer(); as c) {
          <div class="card row">
            <div>
              <strong>{{ c.name }}</strong>
              <span class="mono">{{ fmt(c.mobile, c.country_code) }}</span>
              <div class="muted">{{ c.city }}{{ c.shop_name ? ' · ' + c.shop_name : '' }}</div>
            </div>
            <span class="spacer"></span>
            @if (!order()) {
              <button matButton type="button" (click)="customer.set(null)">Change</button>
            } @else {
              <a matButton [routerLink]="['/customers', c.id]">Customer page</a>
            }
          </div>
        } @else {
          <div class="row">
            <mat-form-field appearance="outline" class="grow">
              <mat-label>Customer: mobile or name</mat-label>
              <input
                matInput
                [formControl]="search"
                [matAutocomplete]="cust"
                autocomplete="off"
                inputmode="search"
              />
              <mat-autocomplete
                #cust="matAutocomplete"
                (optionSelected)="pickCustomer($event.option.value)"
              >
                @for (c of matches(); track c.id) {
                  <mat-option [value]="c"
                    >{{ c.name }} · {{ fmt(c.mobile, c.country_code) }} {{ c.city }}</mat-option
                  >
                }
              </mat-autocomplete>
            </mat-form-field>
            <button matButton="outlined" type="button" (click)="newCustomer()">New customer</button>
          </div>
          @if (offline.offline()) {
            <div class="row wrap" aria-label="New customer without internet">
              <mat-form-field appearance="outline">
                <mat-label>Name</mat-label>
                <input matInput [formControl]="offName" autocomplete="off" />
              </mat-form-field>
              <mat-form-field appearance="outline" class="cc">
                <mat-label>Code</mat-label>
                <input matInput [formControl]="offCc" inputmode="numeric" autocomplete="off" />
              </mat-form-field>
              <mat-form-field appearance="outline">
                <mat-label>Mobile</mat-label>
                <input matInput [formControl]="offMobile" inputmode="tel" autocomplete="off" />
                <mat-hint>Saved when the phone is online, without a WhatsApp code check</mat-hint>
              </mat-form-field>
            </div>
          }
        }
      </section>

      <!-- Lines -->
      <form [formGroup]="form" (ngSubmit)="save()">
        <div formArrayName="lines" class="lines">
          @for (g of lines.controls; track g; let i = $index) {
            <div
              class="line"
              [formGroupName]="i"
              [id]="'line-' + i"
              [class.just-added]="justAdded() === i"
            >
              @if (g.controls.photoUrl.value) {
                <img
                  class="thumb"
                  [src]="g.controls.photoUrl.value"
                  [alt]="'Photo of line ' + (i + 1)"
                />
              }
              <mat-form-field appearance="outline" class="code">
                <mat-label>{{
                  g.controls.photoKey.value ? 'Design code (add later)' : 'Design code'
                }}</mat-label>
                <input
                  matInput
                  formControlName="code"
                  class="mono"
                  autocomplete="off"
                  autocapitalize="off"
                  spellcheck="false"
                  [matAutocomplete]="des"
                  (focus)="activeLine.set(i)"
                  (keydown.enter)="enterOnCode($event, i)"
                  (blur)="checkLock(i)"
                  [attr.id]="'code-' + i"
                />
                <mat-autocomplete #des="matAutocomplete" (optionSelected)="checkLock(i)">
                  @for (d of designMatches(); track d.code) {
                    <mat-option [value]="d.code"
                      >{{ d.code }} · {{ d.name }}{{ d.size ? ' · ' + d.size : '' }}
                      @if (d.weights.length) {
                        <span class="muted">· {{ grossLine(d) }}</span>
                      }
                    </mat-option>
                  }
                </mat-autocomplete>
              </mat-form-field>
              <mat-form-field appearance="outline" class="size">
                <mat-label>Size</mat-label>
                <input
                  matInput
                  formControlName="size"
                  maxlength="40"
                  autocomplete="off"
                  placeholder="design's"
                />
              </mat-form-field>
              <mat-form-field appearance="outline" class="pcs">
                <mat-label>Pieces</mat-label>
                <input
                  matInput
                  type="number"
                  min="1"
                  inputmode="numeric"
                  formControlName="pieces"
                />
              </mat-form-field>
              <mat-form-field appearance="outline" class="pur">
                <mat-label>{{ lockFor()[i] ? 'Alloy (locked)' : 'Alloy' }}</mat-label>
                <mat-select
                  formControlName="purity"
                  [aria-label]="'Alloy for line ' + (i + 1)"
                  (selectionChange)="pickAlloy(i, $event.value)"
                >
                  @for (a of alloyOptions(i); track a) {
                    <mat-option [value]="a">{{ a }}</mat-option>
                  }
                </mat-select>
              </mat-form-field>
              @if (g.controls.photoKey.value) {
                <mat-form-field appearance="outline" class="full">
                  <mat-label>Notes about this piece</mat-label>
                  <input matInput formControlName="notes" maxlength="500" autocomplete="off" />
                  @if (!g.controls.code.value.trim()) {
                    <mat-hint class="needs"
                      >Needs a design code before it goes to the factory</mat-hint
                    >
                  }
                </mat-form-field>
              }
              <button
                matIconButton
                type="button"
                class="rm"
                (click)="removeLine(i)"
                [disabled]="lines.length === 1 || locked()"
                [attr.aria-label]="'Remove line ' + (i + 1)"
              >
                ✕
              </button>
            </div>
          }
        </div>
        @if (!locked()) {
          <button matButton type="button" (click)="addLine()">+ Add design</button>
          <!-- Not display:none: iPhone Safari will not open a picker for a hidden input. -->
          <input
            #photo
            class="hidden-file"
            type="file"
            accept="image/*"
            capture="environment"
            tabindex="-1"
            aria-hidden="true"
            (change)="addPhotoLine($event)"
          />
          <button
            matButton
            type="button"
            (click)="photo.click()"
            [disabled]="photoBusy() || !exhibitionIdNum() || offline.offline()"
          >
            {{ photoBusy() ? 'Saving the photo…' : '+ Photo item (no design code yet)' }}
          </button>
          <button matButton="tonal" type="button" (click)="scanTags()">
            Scan a tag with the camera
          </button>
        }
        <p class="muted">
          {{ totalPieces() }} pieces in {{ lines.length }} line{{ lines.length === 1 ? '' : 's' }}
        </p>

        <mat-form-field appearance="outline" class="full">
          <mat-label>Notes</mat-label>
          <textarea matInput formControlName="notes" rows="2"></textarea>
        </mat-form-field>
        @if (!order()) {
          <mat-checkbox formControlName="sendWhatsApp">
            Send the order slip to the customer on WhatsApp when saved
          </mat-checkbox>
        }

        @if (error()) {
          <div class="error-box" role="alert">{{ error() }}</div>
        }
        @if (needsDesign(); as n) {
          <div class="unsent" role="status">
            {{ n }} photo item{{ n === 1 ? ' needs' : 's need' }} a design code before this order
            goes to the factory. Type the code on the line when the design is on the portal.
          </div>
        }
        @if (unsentNote(); as note) {
          <div class="unsent" role="status">
            <strong>Slip not sent on WhatsApp.</strong> {{ note }}
          </div>
        }
        <div class="row actions">
          @if (!locked()) {
            <button matButton="filled" type="submit" [disabled]="busy() || !customer()">
              {{ order() ? 'Save changes' : 'Save order' }}
            </button>
          }
          @if (order(); as o) {
            <button matButton="outlined" type="button" (click)="slip(o)">Print slip</button>
            @if (whatsapp.value()?.enabled && o.status === 'asked') {
              <button matButton="outlined" type="button" (click)="send(o)" [disabled]="busy()">
                {{ o.whatsapp_sent_at ? 'Send again on WhatsApp' : 'Send on WhatsApp' }}
              </button>
            }
            <a
              matButton
              [href]="chat(o.customer.mobile, o.customer.country_code)"
              target="_blank"
              rel="noopener noreferrer"
              >Open WhatsApp chat</a
            >
            @if (o.status === 'requested') {
              <button
                matButton="filled"
                type="button"
                (click)="setStatus(o, 'asked')"
                [disabled]="busy()"
              >
                Confirm the request
              </button>
            }
            @if (o.status !== 'dropped') {
              <button matButton type="button" (click)="setStatus(o, 'dropped')" [disabled]="busy()">
                Drop order
              </button>
            } @else {
              <button matButton type="button" (click)="setStatus(o, 'asked')" [disabled]="busy()">
                Bring back
              </button>
            }
            @if (exhibitionIdNum(); as eid) {
              <a
                matButton
                [routerLink]="['/exhibitions', eid, 'orders', 'new']"
                [queryParams]="{ customer: o.customer.id }"
                >Another order for {{ o.customer.name }}</a
              >
            }
          }
        </div>
      </form>

      @if (order(); as o) {
        <p class="muted">
          Taken {{ o.created_at | date: 'd MMM y, HH:mm'
          }}{{ o.created_by_name ? ' by ' + o.created_by_name : '' }}. WhatsApp:
          {{
            o.whatsapp_sent_at ? 'sent ' + (o.whatsapp_sent_at | date: 'd MMM HH:mm') : 'not sent'
          }}.
        </p>
        @if (o.messages.length) {
          <h2>WhatsApp messages</h2>
          <ul>
            @for (m of o.messages; track m.id) {
              <li>
                {{ m.created_at | date: 'd MMM HH:mm' }} · {{ m.status
                }}{{ m.error ? ': ' + m.error : '' }}
                {{ m.sent_by_name ? '· ' + m.sent_by_name : '' }}
              </li>
            }
          </ul>
        }
      }
    </div>
  `,
  styles: `
    .narrow {
      max-width: 760px;
    }
    .card {
      border: 1px solid var(--mat-sys-outline-variant);
      border-radius: 8px;
      padding: 8px 12px;
      margin-bottom: 12px;
    }
    .spacer {
      flex: 1;
    }
    .grow {
      flex: 1;
      min-width: 240px;
    }
    .line {
      display: flex;
      gap: 8px;
      align-items: flex-start;
      flex-wrap: wrap;
      border-radius: 8px;
      transition: background-color 0.6s;
    }
    .draft {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 4px 8px;
      padding: 6px 12px;
      margin-bottom: 8px;
      border-radius: 8px;
      background: color-mix(in srgb, #0288d1 12%, transparent);
    }
    .unsent {
      padding: 8px 12px;
      border-radius: 8px;
      background: color-mix(in srgb, #ed6c02 15%, transparent);
      border: 1px solid color-mix(in srgb, #ed6c02 45%, transparent);
    }
    .line.just-added {
      background: color-mix(in srgb, #2e7d32 18%, transparent);
    }
    .code {
      flex: 3 1 200px;
    }
    .size {
      flex: 1 1 90px;
      max-width: 130px;
    }
    .pcs {
      flex: 1 1 80px;
      max-width: 110px;
    }
    .pur {
      flex: 1 1 90px;
      max-width: 130px;
    }
    .rm {
      margin-top: 8px;
    }
    .thumb {
      width: 56px;
      height: 56px;
      object-fit: cover;
      border-radius: 6px;
      margin-top: 4px;
    }
    .needs {
      color: #b45309;
    }
    .hidden-file {
      position: absolute;
      width: 1px;
      height: 1px;
      opacity: 0;
      overflow: hidden;
      pointer-events: none;
    }
    .full {
      width: 100%;
    }
    .actions {
      margin: 8px 0 16px;
    }
  `,
})
export class ExOrderComponent {
  private readonly api = inject(ExhibitionsApi);
  private readonly masters = inject(ApiService);
  /** The portal's alloys (Master data), offered for every line. */
  protected readonly alloys = rxResource({ stream: () => this.masters.metals() });
  private readonly alloyCodes = computed(() => {
    const live = (this.alloys.value() ?? []).filter((m) => m.active).map((m) => m.code);
    // Without internet the list comes from the phone's own copy.
    return live.length ? live : readAlloys(localStorage);
  });
  /** Orders that wait on this phone, and whether it is online. */
  protected readonly offline = inject(OfflineOrdersService);
  protected readonly offName = new FormControl('', { nonNullable: true });
  protected readonly offCc = new FormControl('91', { nonNullable: true });
  protected readonly offMobile = new FormControl('', { nonNullable: true });
  /** The alloy staff last picked on this order, for the next designs. */
  private readonly alloyMemory = new OrderAlloyMemory(() => this.defaultAlloy());
  /** Per line, the one alloy its design is made in (empty: any). */
  protected readonly lockFor = signal<Record<number, string>>({});
  private readonly dialog = inject(MatDialog);
  private readonly snack = inject(MatSnackBar);
  private readonly router = inject(Router);
  private readonly auth = inject(AuthService);
  /** When a new order is kept as a draft in this browser: until it is saved or staff start over. */
  protected readonly restoredAt = signal(0);
  /** A kept draft for another customer than the one this page was opened for, not brought back yet. */
  protected readonly otherDraft = signal<OrderDraft | null>(null);
  /** Drafts are kept for a new order only, once its exhibition and the staff login are known. */
  private draftsOn = false;
  private draftTimer: ReturnType<typeof setTimeout> | null = null;
  /** The order whose automatic slip send was looked at again already. */
  private refreshedFor = 0;

  /** /exhibitions/:id/orders/new */
  readonly id = input<string>();
  /** /exhibition-orders/:orderId */
  readonly orderId = input<string>();
  /** ?customer= to start an order for a known customer */
  readonly customerParam = input<string>(undefined, { alias: 'customer' });

  protected readonly fmt = formatMobile;
  protected readonly chat = chatLink;
  protected readonly order = signal<ExOrder | null>(null);
  protected readonly customer = signal<Customer | null>(null);
  protected readonly busy = signal(false);
  protected readonly loading = signal(false);
  protected readonly error = signal('');
  protected readonly activeLine = signal(0);
  /** The line a camera scan just filled, shown green for a moment. */
  protected readonly justAdded = signal(-1);
  private justAddedTimer: ReturnType<typeof setTimeout> | null = null;
  protected readonly locked = computed(() => this.order()?.status === 'dropped');
  protected readonly photoBusy = signal(false);
  /** Why an order's slip has not gone to the customer yet, shown until a send succeeds. */
  /** Photo lines that still wait for their design code. */
  protected readonly needsDesign = computed(
    () => (this.linesValue() ?? []).filter((l) => l.photoKey && !l.code?.trim()).length,
  );
  protected readonly unsentNote = computed(() =>
    unsentReason(this.order(), !!this.whatsapp.value()?.enabled),
  );
  protected readonly exhibitionIdNum = computed(
    () => this.order()?.exhibition_id ?? (this.id() ? +this.id()! : 0),
  );

  protected readonly whatsapp = rxResource({ stream: () => this.api.whatsappStatus() });

  protected readonly search = new FormControl<string | Customer>('', { nonNullable: true });
  protected readonly form = new FormGroup({
    lines: new FormArray<LineForm>([this.newLine()]),
    notes: new FormControl('', { nonNullable: true }),
    sendWhatsApp: new FormControl(true, { nonNullable: true }),
  });
  protected get lines(): FormArray<LineForm> {
    return this.form.controls.lines;
  }

  private readonly searchText = toSignal(this.search.valueChanges, { initialValue: '' });
  protected readonly matches = toSignal(
    toObservable(
      computed(() =>
        typeof this.searchText() === 'string' ? (this.searchText() as string).trim() : '',
      ),
    ).pipe(
      debounceTime(200),
      distinctUntilChanged(),
      switchMap((q) =>
        q.length < 2
          ? of([] as Customer[])
          : this.api.customers(q, 8).pipe(catchError(() => of({ items: [], total: 0 }))),
      ),
      switchMap((r) => of(Array.isArray(r) ? r : r.items)),
    ),
    { initialValue: [] as Customer[] },
  );

  private readonly linesValue = toSignal(this.form.controls.lines.valueChanges, {
    initialValue: this.form.controls.lines.value,
  });
  protected readonly totalPieces = computed(() =>
    (this.linesValue() ?? []).reduce(
      (n, l) => n + (Number(l.pieces) > 0 ? Number(l.pieces) : 0),
      0,
    ),
  );
  private readonly activeCode = computed(() =>
    ((this.linesValue() ?? [])[this.activeLine()]?.code ?? '').trim(),
  );
  protected readonly designMatches = toSignal(
    toObservable(this.activeCode).pipe(
      debounceTime(200),
      distinctUntilChanged(),
      switchMap((q) =>
        q.length < 2
          ? of([] as StallDesign[])
          : this.api.suggestDesigns(q).pipe(catchError(() => of(this.fromCopy(q)))),
      ),
    ),
    { initialValue: [] as StallDesign[] },
  );

  constructor() {
    // A new order online refreshes the phone's own copy of the designs and alloys.
    if (!this.offline.offline()) this.refreshCopy();
    effect(() => {
      const ms = (this.alloys.value() ?? []).filter((m) => m.active);
      if (!ms.length) return;
      const def = (ms.find((m) => m.is_default_input) ?? ms[0]).code;
      keepAlloys(localStorage, [def, ...ms.map((m) => m.code).filter((c) => c !== def)]);
    });
    effect(() => {
      const oid = this.orderId();
      if (oid) this.load(+oid);
    });
    // Once the alloy list loads, lines still without an alloy take the default.
    effect(() => {
      if (!this.defaultAlloy()) return;
      untracked(() => {
        for (const l of this.lines.controls)
          if (!l.value.purity) l.controls.purity.setValue(this.alloyMemory.current());
      });
    });
    effect(() => {
      const cid = this.customerParam();
      if (cid && !this.orderId()) {
        this.api.customer(+cid).subscribe({ next: (c) => this.customer.set(c) });
      }
    });
    // A new order not saved yet is kept in this browser as it is typed, so a sign-out, a reload or a phone
    // that closes the page loses nothing; it comes back the next time this staff login opens a new order here.
    effect(() => {
      const key = this.draftKeyNow();
      if (key) untracked(() => this.startDrafts(key));
    });
    effect(() => {
      this.customer();
      untracked(() => this.draftChanged());
    });
    this.form.valueChanges.subscribe(() => this.draftChanged());
    const onHide = () => {
      if (document.visibilityState === 'hidden') this.keepDraftNow();
    };
    document.addEventListener('visibilitychange', onHide);
    inject(DestroyRef).onDestroy(() => {
      document.removeEventListener('visibilitychange', onHide);
      this.keepDraftNow();
    });
  }

  private readonly draftKeyNow = computed(() => {
    const uid = this.auth.user()?.id;
    const eid = this.id() ? +this.id()! : 0;
    return !this.orderId() && uid && eid ? draftKey(uid, eid) : '';
  });

  private startDrafts(key: string): void {
    const d = readDraft(localStorage, key, Date.now());
    const cid = this.customerParam();
    if (d && cid && d.customer && d.customer.id !== +cid) {
      // Opened for another customer: keep the old draft untouched until staff choose what to do with it.
      this.otherDraft.set(d);
      return;
    }
    if (d) this.restoreDraft(d);
    this.draftsOn = true;
  }

  private restoreDraft(d: OrderDraft): void {
    if (d.customer) this.customer.set(d.customer);
    this.form.controls.notes.setValue(d.notes);
    this.form.controls.sendWhatsApp.setValue(d.sendWhatsApp);
    this.lines.clear();
    for (const l of d.lines)
      this.lines.push(
        this.newLine({ design_code: l.code, size: l.size, pieces: l.pieces, purity: l.purity }),
      );
    if (this.lines.length === 0) this.lines.push(this.newLine());
    const last = d.lines.at(-1)?.purity;
    if (last) this.alloyMemory.reset(last);
    this.lines.controls.forEach((_, i) => this.checkLock(i));
    this.restoredAt.set(d.savedAt);
  }

  protected bringBackDraft(): void {
    const d = this.otherDraft();
    this.otherDraft.set(null);
    if (d) this.restoreDraft(d);
    this.draftsOn = true;
  }

  protected discardDraft(): void {
    const key = this.draftKeyNow();
    if (key) dropDraft(localStorage, key);
    this.otherDraft.set(null);
    this.draftsOn = true;
    this.draftChanged();
  }

  /** Clears the brought-back order and forgets its draft. */
  protected startOver(): void {
    const key = this.draftKeyNow();
    if (key) dropDraft(localStorage, key);
    this.restoredAt.set(0);
    if (!this.customerParam()) this.customer.set(null);
    this.form.controls.notes.setValue('');
    this.form.controls.sendWhatsApp.setValue(true);
    this.lines.clear();
    this.lines.push(this.newLine());
    this.lockFor.set({});
    this.alloyMemory.reset();
  }

  private draftChanged(): void {
    if (!this.draftsOn) return;
    if (this.draftTimer) clearTimeout(this.draftTimer);
    this.draftTimer = setTimeout(() => this.keepDraftNow(), 400);
  }

  private keepDraftNow(): void {
    if (this.draftTimer) clearTimeout(this.draftTimer);
    this.draftTimer = null;
    const key = this.draftKeyNow();
    if (!this.draftsOn || !key) return;
    keepDraft(
      localStorage,
      key,
      {
        customer: this.customer(),
        notes: this.form.controls.notes.value,
        sendWhatsApp: this.form.controls.sendWhatsApp.value,
        lines: this.lines.getRawValue(),
      },
      Date.now(),
    );
  }

  /** "22KY 13.550g, 18KY 11.116g": the gross weights stall staff may see. */
  protected grossLine(d: StallDesign): string {
    return d.weights.map((w) => `${w.metal} ${w.gross_g ? w.gross_g + 'g' : '-'}`).join(', ');
  }

  /** The alloys a line may take: only the locked one, else all, keeping a saved value that is not listed. */
  protected alloyOptions(i: number): string[] {
    const lock = this.lockFor()[i];
    if (lock) return [lock];
    const list = this.alloyCodes();
    const cur = this.lines.at(i)?.value.purity ?? '';
    return cur && !list.includes(cur) ? [cur, ...list] : list;
  }

  private defaultAlloy(): string {
    const ms = (this.alloys.value() ?? []).filter((m) => m.active);
    if (!ms.length) return readAlloys(localStorage)[0] ?? '';
    return (ms.find((m) => m.is_default_input) ?? ms[0])?.code ?? '';
  }

  /** Staff picked an alloy: the next designs, and lines not filled yet, start with it. */
  pickAlloy(i: number, alloy: string): void {
    if (this.lockFor()[i]) return;
    this.alloyMemory.pick(alloy);
    this.lines.controls.forEach((l, j) => {
      if (j !== i && !l.value.code?.trim() && !l.value.photoKey && !this.lockFor()[j])
        l.controls.purity.setValue(alloy);
    });
  }

  /** Records a line's lock and sets its alloy: the locked one, else the remembered one. */
  private setLock(i: number, lock: string): void {
    const before = this.lockFor()[i] ?? '';
    this.lockFor.update((m) => ({ ...m, [i]: lock }));
    const ctl = this.lines.at(i)?.controls.purity;
    if (!ctl) return;
    const next = this.alloyMemory.forLine(lock, ctl.value, before);
    if (next !== ctl.value) ctl.setValue(next);
  }

  /** Looks the line's design up; a design locked to one alloy sets that alloy. */
  checkLock(i: number): void {
    const code = this.lines.at(i)?.value.code?.trim();
    if (!code) {
      this.setLock(i, '');
      return;
    }
    const apply = (ds: { code: string; locked_alloy?: string }[]) => {
      const d = ds.find((x) => x.code.toLowerCase() === code.toLowerCase());
      this.setLock(i, d?.locked_alloy ?? '');
    };
    this.api.suggestDesigns(code).subscribe({
      next: apply,
      error: () => apply(this.fromCopy(code)),
    });
  }

  private newLine(l?: ExOrderLineInput & { photo_url?: string }): LineForm {
    return new FormGroup(
      {
        code: new FormControl(l?.design_code ?? '', { nonNullable: true }),
        size: new FormControl(l?.size ?? '', {
          nonNullable: true,
          validators: [Validators.maxLength(40)],
        }),
        pieces: new FormControl(l?.pieces ?? 1, {
          nonNullable: true,
          validators: [Validators.required, Validators.min(1)],
        }),
        purity: new FormControl(l?.purity || this.alloyMemory.current(), {
          nonNullable: true,
          validators: [Validators.required],
        }),
        photoKey: new FormControl(l?.photo_key ?? '', { nonNullable: true }),
        photoUrl: new FormControl(l?.photo_url ?? '', { nonNullable: true }),
        notes: new FormControl(l?.notes ?? '', {
          nonNullable: true,
          validators: [Validators.maxLength(500)],
        }),
      },
      { validators: codeOrPhoto },
    );
  }

  /** Staff photographed a piece whose design is not on the portal yet: a new line with the photo. */
  async addPhotoLine(ev: Event): Promise<void> {
    const input = ev.target as HTMLInputElement;
    const picked = input.files?.[0];
    input.value = '';
    if (!picked) return;
    this.photoBusy.set(true);
    this.error.set('');
    // Always a JPEG (an iPhone's HEIC too), small enough for slow stall internet and the slip.
    const file = await shrinkImage(picked, 1600, true);
    if (file.type !== 'image/jpeg' && file.type !== 'image/png' && file.type !== 'image/webp') {
      this.photoBusy.set(false);
      this.error.set('That photo could not be read. Take it again, or pick a JPEG.');
      return;
    }
    this.api.addOrderPhoto(this.exhibitionIdNum(), file).subscribe({
      next: (p) => {
        this.photoBusy.set(false);
        const empty = this.lines.controls.findIndex(
          (l) => !l.value.code?.trim() && !l.value.photoKey,
        );
        const line = this.newLine({
          design_code: '',
          pieces: 1,
          purity: this.alloyMemory.current(),
          size: '',
          photo_key: p.key,
          photo_url: p.view_url,
        });
        if (empty >= 0) this.lines.setControl(empty, line);
        else this.lines.push(line);
      },
      error: async (e) => {
        this.photoBusy.set(false);
        this.error.set((await toApiError(e)).message);
      },
    });
  }

  private load(id: number): void {
    this.loading.set(true);
    this.api.order(id).subscribe({
      next: (o) => {
        this.apply(o);
        this.loading.set(false);
      },
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.loading.set(false);
      },
    });
  }

  private apply(o: ExOrder): void {
    this.order.set(o);
    // A just-made order's slip is being sent: look again once, so the page shows "sent" or why not.
    if (
      !o.whatsapp_sent_at &&
      !o.messages?.length &&
      Date.now() - new Date(o.created_at).getTime() < 30_000 &&
      this.refreshedFor !== o.id
    ) {
      this.refreshedFor = o.id;
      setTimeout(() => {
        if (this.order()?.id === o.id) this.load(o.id);
      }, 5000);
    }
    this.customer.set(o.customer);
    this.lines.clear();
    for (const l of o.lines) this.lines.push(this.newLine(l));
    if (this.lines.length === 0) this.lines.push(this.newLine());
    this.lockFor.set({});
    this.alloyMemory.reset(o.lines.at(-1)?.purity ?? '');
    for (let i = 0; i < o.lines.length; i++) this.checkLock(i);
    this.form.controls.notes.setValue(o.notes);
    if (o.status === 'dropped') this.form.disable();
    else this.form.enable();
  }

  pickCustomer(c: Customer): void {
    this.customer.set(c);
    this.search.setValue('');
    setTimeout(() => document.getElementById('code-0')?.focus());
  }

  newCustomer(): void {
    const typed = typeof this.search.value === 'string' ? this.search.value.trim() : '';
    const data: CustomerDialogData = {
      exhibitionId: this.exhibitionIdNum() || undefined,
      pickLabel: 'Use this customer',
    };
    if (/\d{6,}/.test(typed.replace(/\D/g, ''))) data.mobile = typed;
    this.dialog
      .open<CustomerDialogComponent, CustomerDialogData, Customer>(CustomerDialogComponent, {
        data,
      })
      .afterClosed()
      .subscribe((c) => {
        if (!c) return;
        if (c.existing)
          this.snack.open(`${c.name} was already in the customer list`, 'OK', { duration: 3000 });
        this.pickCustomer(c);
      });
  }

  addLine(focus = true): void {
    this.lines.push(
      this.newLine({
        design_code: '',
        pieces: 1,
        purity: this.alloyMemory.current(),
        size: '',
      }),
    );
    if (focus)
      setTimeout(() => document.getElementById('code-' + (this.lines.length - 1))?.focus());
  }

  removeLine(i: number): void {
    this.lines.removeAt(i);
    const next: Record<number, string> = {};
    for (const [k, v] of Object.entries(this.lockFor())) {
      const n = +k;
      if (n < i) next[n] = v;
      else if (n > i) next[n - 1] = v;
    }
    this.lockFor.set(next);
  }

  /**
   * Camera scanning: the scanner closes as soon as it reads a tag, the design goes on the order
   * (a new line, or one more piece on its line if it is there already), the line flashes green and a
   * note says what happened, with a button to scan the next tag.
   */
  scanTags(): void {
    this.dialog
      .open<QrScanDialogComponent, QrScanData, string>(QrScanDialogComponent, {
        data: { title: 'Scan a design tag' },
        maxWidth: '95vw',
      })
      .afterClosed()
      .subscribe((code) => {
        if (!code) return;
        const { line, pieces } = this.addScanned(code);
        this.showAdded(line);
        const what =
          pieces > 1
            ? `${code}: line ${line + 1} now has ${pieces} pieces`
            : `${code} added on line ${line + 1}`;
        this.snack
          .open(what, 'Scan next', { duration: 6000 })
          .onAction()
          .subscribe(() => this.scanTags());
      });
  }

  /** Puts a scanned design on the order and says where: one more piece if it is on a line already. */
  private addScanned(code: string): { line: number; pieces: number } {
    const t = scanTarget(
      // A photo line has no code but is not empty.
      this.lines.controls.map((l) =>
        l.value.photoKey && !l.value.code ? '\u0000photo' : (l.value.code ?? ''),
      ),
      code,
    );
    if (t.existing) {
      const ctl = this.lines.at(t.index).controls.pieces;
      ctl.setValue((Number(ctl.value) || 0) + 1);
      return { line: t.index, pieces: ctl.value };
    }
    let i = t.index;
    if (i < 0) {
      this.addLine(false);
      i = this.lines.length - 1;
    }
    this.lines.at(i).controls.code.setValue(code);
    this.checkLock(i);
    return { line: i, pieces: 1 };
  }

  private showAdded(i: number): void {
    this.justAdded.set(i);
    if (this.justAddedTimer) clearTimeout(this.justAddedTimer);
    this.justAddedTimer = setTimeout(() => this.justAdded.set(-1), 2500);
    setTimeout(() =>
      document.getElementById('line-' + i)?.scrollIntoView({ behavior: 'smooth', block: 'center' }),
    );
  }

  /** A scanner types the code and presses Enter: move on to a fresh line instead of submitting. */
  enterOnCode(ev: Event, i: number): void {
    ev.preventDefault();
    if (!this.lines.at(i).value.code?.trim()) return;
    this.checkLock(i);
    if (i === this.lines.length - 1) this.addLine();
    else document.getElementById('code-' + (i + 1))?.focus();
  }

  /** Moves an order kept on the phone into the form, to fix and save it again. */
  protected fixPending(p: PendingOrder): void {
    const o = this.offline.take(p.ref);
    if (!o) return;
    const photos = o.lines.filter((l) => l.photo_key).length;
    this.restoreDraft({
      savedAt: o.savedAt,
      customer: o.customer,
      notes: o.notes,
      sendWhatsApp: o.sendWhatsApp,
      lines: o.lines
        .filter((l) => !l.photo_key)
        .map((l) => ({
          code: l.design_code,
          size: l.size ?? '',
          pieces: l.pieces,
          purity: l.purity,
        })),
    });
    if (o.newCustomer) {
      this.offName.setValue(o.newCustomer.name);
      this.offCc.setValue(o.newCustomer.country_code);
      this.offMobile.setValue(o.newCustomer.mobile);
    }
    this.draftsOn = true;
    this.draftChanged();
    this.error.set(o.error ? `Not saved before: ${o.error}` : '');
    if (photos)
      this.snack.open(
        `${photos} photo item${photos === 1 ? '' : 's'} could not come back; add again.`,
        'OK',
        {
          duration: 6000,
        },
      );
  }

  /** Designs from the phone's own copy, shaped like the server's suggestions. */
  private fromCopy(q: string): StallDesign[] {
    return searchDesigns(readDesigns(localStorage)?.designs ?? [], q).map((d) => ({
      id: 0,
      ...d,
      weights: [],
    }));
  }

  /** While online, the phone keeps its own copy of the design list and alloys for orders without internet. */
  private refreshCopy(): void {
    this.api.stallDesignCodes().subscribe({
      next: (ds) => {
        if (!keepDesigns(localStorage, ds))
          this.snack.open(
            'This phone has no room to keep the design list for use without internet.',
            'OK',
            {
              duration: 6000,
            },
          );
      },
      error: () => undefined,
    });
  }

  /** The new customer typed without internet, or null with a reason when it is not complete. */
  private offlineCustomer(): OfflineCustomer | string {
    const name = this.offName.value.trim();
    const cc = this.offCc.value.replace(/\D/g, '') || '91';
    const mobile = this.offMobile.value.replace(/\D/g, '');
    if (!name || mobile.length < 6)
      return "Pick a customer, or type the new customer's name and mobile.";
    return { name, country_code: cc, mobile };
  }

  /** Keeps a new order on this phone until it is online; the order number comes then. */
  private keepOnPhone(lines: ExOrderLineInput[], notes: string): void {
    const c = this.customer();
    let newCustomer: OfflineCustomer | null = null;
    if (!c) {
      const nc = this.offlineCustomer();
      if (typeof nc === 'string') {
        this.error.set(nc);
        return;
      }
      newCustomer = nc;
    }
    const copy = readDesigns(localStorage)?.designs ?? [];
    const unknown = copy.length ? unknownCodes(copy, lines) : [];
    if (unknown.length) {
      this.error.set(`Not in this phone's design list: ${unknown.join(', ')}. Check the codes.`);
      return;
    }
    const kept = this.offline.add({
      ref: newRef(),
      exhibitionId: this.exhibitionIdNum(),
      savedAt: Date.now(),
      customer: c,
      newCustomer,
      notes,
      sendWhatsApp: this.form.controls.sendWhatsApp.value,
      lines,
      error: '',
    });
    if (!kept) {
      this.error.set('This phone has no room left to keep the order. It is still in the form.');
      return;
    }
    this.draftsOn = false;
    const key = this.draftKeyNow();
    if (key) dropDraft(localStorage, key);
    this.snack.open(
      'Kept on this phone. It gets its order number when the phone is online.',
      'OK',
      {
        duration: 6000,
      },
    );
    void this.router.navigate(['/exhibitions', this.exhibitionIdNum()]);
  }

  save(): void {
    const c = this.customer();
    const phone = !this.order() && this.offline.offline();
    if (!c && !phone) return;
    // Empty trailing lines (left by a scanner) are ignored.
    const lines = this.lines
      .getRawValue()
      .filter((l) => l.code.trim() || l.photoKey)
      .map((l) => ({
        design_code: l.code.trim(),
        pieces: Number(l.pieces),
        purity: l.purity.trim(),
        size: l.size.trim(),
        ...(l.photoKey ? { photo_key: l.photoKey, notes: l.notes.trim() } : {}),
      }));
    if (!lines.length) {
      this.error.set('Add at least one design code or photo item.');
      return;
    }
    const notes = this.form.controls.notes.value.trim();
    this.error.set('');
    if (phone) {
      this.keepOnPhone(lines, notes);
      return;
    }
    this.busy.set(true);
    const o = this.order();
    const req = o
      ? this.api.updateOrder(o.id, { notes, lines })
      : this.api.createOrder(this.exhibitionIdNum(), {
          customer_id: c!.id,
          notes,
          lines,
          send_whatsapp: this.form.controls.sendWhatsApp.value,
        });
    req.subscribe({
      next: (saved) => {
        this.busy.set(false);
        if (o) {
          this.snack.open('Saved', 'OK', { duration: 3000 });
          this.apply(saved);
          return;
        }
        // Saved: the draft has done its job.
        this.draftsOn = false;
        const key = this.draftKeyNow();
        if (key) dropDraft(localStorage, key);
        // A new order's slip goes to the customer on WhatsApp straight away (or the note says why not).
        const sending = saved.auto_send === 'sending';
        this.snack.open(
          sending
            ? `Order ${saved.number} saved. The slip is on its way to the customer on WhatsApp.`
            : `Order ${saved.number} saved.${saved.auto_send ? ' Note: ' + saved.auto_send + '.' : ''}`,
          'OK',
          { duration: sending ? 5000 : 10000 },
        );
        this.router.navigate(['/exhibition-orders', saved.id]);
      },
      error: async (e) => {
        this.busy.set(false);
        // A new order that cannot reach the server waits on the phone instead of being lost.
        if (!o && isOffline(e)) {
          this.keepOnPhone(lines, notes);
          return;
        }
        this.error.set((await toApiError(e)).message);
      },
    });
  }

  slip(o: ExOrder): void {
    this.api.slip(o.id).subscribe({
      next: (b) => saveBlob(b, `${o.number}.pdf`),
      error: async (e) => this.snack.open((await toApiError(e)).message, 'OK'),
    });
  }

  send(o: ExOrder): void {
    const again = !!o.whatsapp_sent_at;
    if (
      again &&
      !confirm(
        `${o.number} was already sent. Send it to ${formatMobile(o.customer.mobile, o.customer.country_code)} again?`,
      )
    )
      return;
    this.busy.set(true);
    this.api.sendWhatsApp(o.id, again).subscribe({
      next: (r) => {
        this.apply(r);
        this.busy.set(false);
        this.snack.open(
          `Sent to ${formatMobile(r.customer.mobile, r.customer.country_code)}`,
          'OK',
          { duration: 3000 },
        );
      },
      error: async (e) => {
        this.busy.set(false);
        this.snack.open((await toApiError(e)).message, 'OK');
        this.load(o.id);
      },
    });
  }

  setStatus(o: ExOrder, status: 'asked' | 'dropped'): void {
    // Confirming a request keeps the order as the visitor sent it; staff change lines with Save.
    this.busy.set(true);
    this.api.updateOrder(o.id, { notes: o.notes, status }).subscribe({
      next: (r) => {
        this.apply(r);
        this.busy.set(false);
      },
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }
}
