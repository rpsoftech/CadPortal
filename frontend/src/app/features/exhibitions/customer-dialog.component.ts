import { DatePipe } from '@angular/common';
import { Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { takeUntilDestroyed, toObservable, toSignal } from '@angular/core/rxjs-interop';
import { Subscription, catchError, debounceTime, merge, of, switchMap } from 'rxjs';
import {
  AbstractControl,
  FormControl,
  FormGroup,
  ReactiveFormsModule,
  ValidationErrors,
  ValidatorFn,
  Validators,
} from '@angular/forms';
import { MatAutocompleteModule } from '@angular/material/autocomplete';
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { COUNTRY_CODES, DEFAULT_COUNTRY_CODE } from '../../core/country-codes';
import { toApiError } from '../../core/errors';
import {
  Customer,
  CustomerType,
  Exhibition,
  ExhibitionsApi,
  formatMobile,
} from '../../core/exhibitions-api';
import { canonicalCity, citySuggestions } from './city-suggest';
import { MOBILE_PATTERN } from './visit.component';

/**
 * Whether a typed number looks complete enough to look up while typing: 10 digits for India, 6 or more
 * elsewhere. Leaving the field looks up any valid number.
 */
export function wholeNumber(cc: string, mobile: string): boolean {
  const digits = mobile.replace(/\D/g, '').replace(/^0+/, '');
  return cc === '91' ? digits.length >= 10 : digits.length >= 6;
}

/** India's rule, as the server checks it: 10 digits starting with 6 to 9 (a 0 or 91 in front is fine). */
export function indianMobileOk(mobile: string): boolean {
  let d = mobile.replace(/\D/g, '').replace(/^0+/, '');
  if (d.length === 12 && d.startsWith('91')) d = d.slice(2);
  return /^[6-9]\d{9}$/.test(d);
}

/** A number field's check: required, the general pattern, and India's 10 digits for +91. */
export function mobileValidator(cc: () => string): ValidatorFn {
  return (c: AbstractControl): ValidationErrors | null => {
    const v = String(c.value ?? '');
    if (!v.trim()) return { required: true };
    if (!MOBILE_PATTERN.test(v)) return { pattern: true };
    if (cc() === '91' && !indianMobileOk(v)) return { indian: true };
    return null;
  };
}

export interface CustomerDialogData {
  /** Edit this customer; without it a new one is added (or the one with the same number found). */
  customer?: Customer;
  /**
   * Record the customer as a visitor of this exhibition. Without it the dialog offers today's exhibition
   * (the one whose dates cover today), ticked.
   */
  exhibitionId?: number;
  /** The name of exhibitionId, for the summary. */
  exhibitionName?: string;
  /** Prefill the mobile number (from a search that found nobody). */
  mobile?: string;
  /** The button for a found customer with no visit to mark; "Open customer" when not given. */
  pickLabel?: string;
}

/** What the dialog closes with: the customer, and the exhibition they were marked as a visitor of. */
export interface CustomerDialogResult extends Customer {
  visit_exhibition_id?: number;
  /** The customer was already marked as a visitor of it before. */
  visit_already?: boolean;
}

/**
 * Adds a customer typed in by staff, or edits one. Staff type the number first: a saved customer is shown
 * read-only, with a button to mark today's visit (Keyur, Dec 26: reception must not edit them from here);
 * a new one is typed in and saved as a visitor of today's exhibition.
 */
@Component({
  selector: 'app-customer-dialog',
  imports: [
    DatePipe,
    RouterLink,
    ReactiveFormsModule,
    MatAutocompleteModule,
    MatButtonModule,
    MatCheckboxModule,
    MatDialogModule,
    MatFormFieldModule,
    MatInputModule,
    MatSelectModule,
  ],
  template: `
    <h2 mat-dialog-title>{{ data.customer ? 'Edit ' + data.customer.name : 'New customer' }}</h2>
    <form [formGroup]="form" (ngSubmit)="save()">
      <mat-dialog-content class="col">
        @if (data.customer) {
          <mat-form-field appearance="outline">
            <mat-label>Name</mat-label>
            <input matInput formControlName="name" required />
            <mat-error>A name is required</mat-error>
          </mat-form-field>
        }
        @if (data.customer && !changingNumber()) {
          <p class="muted">
            Mobile:
            <span class="mono">{{ fmt(data.customer.mobile, data.customer.country_code) }}</span>
            @if (mayChangeNumber()) {
              <button matButton type="button" (click)="startNumberChange()">Change number</button>
            }
          </p>
        } @else if (data.customer) {
          <div class="phone">
            <mat-form-field appearance="outline" class="cc">
              <mat-label>Code</mat-label>
              <mat-select [formControl]="newCc" aria-label="Country code">
                @for (k of codes; track k.code) {
                  <mat-option [value]="k.code">+{{ k.code }} {{ k.name }}</mat-option>
                }
              </mat-select>
            </mat-form-field>
            <mat-form-field appearance="outline" class="num">
              <mat-label>New mobile number</mat-label>
              <input matInput [formControl]="newMobile" type="tel" inputmode="tel" required />
              <mat-hint>Without the country code</mat-hint>
              <mat-error>{{ numberError(newCc.value, newMobile.value) }}</mat-error>
            </mat-form-field>
          </div>
          <p class="note muted">
            A changed number counts as not checked until the customer confirms a new WhatsApp code.
            <button matButton type="button" (click)="changingNumber.set(false)">
              Keep the old number
            </button>
          </p>
        } @else {
          <div class="phone">
            <mat-form-field appearance="outline" class="cc">
              <mat-label>Code</mat-label>
              <mat-select formControlName="cc" aria-label="Country code">
                @for (k of codes; track k.code) {
                  <mat-option [value]="k.code">+{{ k.code }} {{ k.name }}</mat-option>
                }
              </mat-select>
            </mat-form-field>
            <mat-form-field appearance="outline" class="num">
              <mat-label>Mobile number</mat-label>
              <input
                matInput
                formControlName="mobile"
                type="tel"
                inputmode="tel"
                required
                cdkFocusInitial
                (blur)="lookup()"
              />
              <mat-hint>Without the country code</mat-hint>
              <mat-error>{{
                numberError(form.controls.cc.value, form.controls.mobile.value)
              }}</mat-error>
            </mat-form-field>
          </div>
          @if (looking()) {
            <p class="note muted" role="status">Looking up this number…</p>
          } @else if (found(); as f) {
            <section class="summary" role="status" aria-label="Saved customer">
              <p class="title">
                Already in the list: <strong>{{ f.name }}</strong>{{
                  f.shop_name ? ' · ' + f.shop_name : ''
                }}{{ f.city ? ' · ' + f.city : '' }}
              </p>
              @if (f.matched_contact; as k) {
                <p>
                  This number is saved for {{ k.name || 'a contact'
                  }}{{ k.role ? ' (' + k.role + ')' : '' }} at this shop.
                </p>
              }
              <p>
                Number: <span class="mono">{{ fmt(f.mobile, f.country_code) }}</span>
                {{ f.whatsapp_verified_at ? '· checked with a WhatsApp code' : '· not checked' }}
              </p>
              @if (f.contacts?.length) {
                <p>Other numbers:</p>
                <ul>
                  @for (k of f.contacts; track k.mobile) {
                    <li>
                      {{ k.name || 'Contact' }}{{ k.role ? ' (' + k.role + ')' : '' }}:
                      <span class="mono">{{ fmt(k.mobile, k.country_code) }}</span>
                    </li>
                  }
                </ul>
              }
              <p>Visiting card: {{ f.card_photo_key ? 'photo saved' : 'no photo yet' }}</p>
              @if (f.recent_orders?.length) {
                <p>Orders:</p>
                <ul>
                  @for (o of f.recent_orders; track o.id) {
                    <li>
                      <a [routerLink]="['/exhibition-orders', o.id]" class="mono">{{ o.number }}</a>
                      {{ o.exhibition_name }} · {{ o.created_at | date: 'd MMM' }} ·
                      {{ o.pieces }} pcs{{ o.status === 'dropped' ? ' · dropped' : '' }}:
                      {{ o.items }}
                    </li>
                  }
                </ul>
              }
              @if (f.liked_designs?.length) {
                <p>
                  Liked:
                  @for (l of f.liked_designs; track l.code; let last = $last) {
                    <span class="mono">{{ l.code }}</span>{{ last ? '' : ', ' }}
                  }
                </p>
              }
              @if (f.last_remarks?.length) {
                <p>Last remarks:</p>
                <ul>
                  @for (r of f.last_remarks; track $index) {
                    <li>
                      {{ r.body }}
                      <span class="muted"
                        >({{ r.by || 'staff' }}, {{ r.at | date: 'd MMM'
                        }}{{ r.exhibition_name ? ', ' + r.exhibition_name : '' }})</span
                      >
                    </li>
                  }
                </ul>
              }
              <p>
                @if (!visitExhibitionId()) {
                  Visit: not marked for an exhibition.
                } @else if (f.visited) {
                  <strong>Already marked as a visitor of {{ visitExhibitionName() }}.</strong>
                } @else {
                  Not marked yet as a visitor of {{ visitExhibitionName() }}.
                }
              </p>
              <p class="muted">Change their details on their customer page.</p>
            </section>
          }
          @if (waOn() && !found()) {
            @if (proof()) {
              <p class="note" role="status">Number checked with a WhatsApp code.</p>
            } @else if (!codeSent()) {
              <div class="row">
                <button matButton type="button" (click)="sendCode()" [disabled]="busy()">
                  Send a code on WhatsApp
                </button>
                @if (mustCheck()) {
                  <span class="muted">A new number must be checked with a WhatsApp code.</span>
                } @else {
                  <span class="muted"
                    >If the code cannot be sent, save without it: the customer is marked as not
                    checked.</span
                  >
                }
              </div>
            } @else {
              <div class="row">
                <mat-form-field appearance="outline">
                  <mat-label>Code from their WhatsApp</mat-label>
                  <input matInput [formControl]="code" inputmode="numeric" maxlength="6" />
                </mat-form-field>
                <button matButton="tonal" type="button" (click)="checkCode()" [disabled]="busy()">
                  Check
                </button>
                <button matButton type="button" (click)="sendCode()" [disabled]="busy()">
                  Send again
                </button>
              </div>
            }
          }
        }
        @if (!found()) {
          @if (!data.customer) {
            <mat-form-field appearance="outline">
              <mat-label>Name</mat-label>
              <input matInput formControlName="name" required />
              <mat-error>A name is required</mat-error>
            </mat-form-field>
          }
          <mat-form-field appearance="outline">
            <mat-label>City</mat-label>
            <input
              matInput
              formControlName="city"
              [matAutocomplete]="cityList"
              autocomplete="off"
            />
            <mat-autocomplete #cityList="matAutocomplete">
              @for (city of cityOptions(); track city) {
                <mat-option [value]="city">{{ city }}</mat-option>
              }
            </mat-autocomplete>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Shop or firm</mat-label>
            <input matInput formControlName="shop" />
          </mat-form-field>
          <div class="row">
            <mat-form-field appearance="outline">
              <mat-label>Type</mat-label>
              <mat-select formControlName="type">
                <mat-option value="">Not known</mat-option>
                <mat-option value="retail">Retail</mat-option>
                <mat-option value="wholesale">Wholesale</mat-option>
              </mat-select>
            </mat-form-field>
            <mat-form-field appearance="outline">
              <mat-label>GST number</mat-label>
              <input matInput formControlName="gst" />
            </mat-form-field>
          </div>
          <mat-checkbox formControlName="consent"
            >Agreed to get new designs on WhatsApp</mat-checkbox
          >
        }
        @if (!data.customer && !data.exhibitionId && today(); as t) {
          <mat-checkbox [formControl]="visitToday"
            >Visiting {{ t.name }} today ({{ t.starts_on }} to {{ t.ends_on }})</mat-checkbox
          >
        }
        @if (error()) {
          <div class="error-box" role="alert">{{ error() }}</div>
        }
      </mat-dialog-content>
      <mat-dialog-actions align="end">
        <button matButton type="button" mat-dialog-close>Cancel</button>
        @if (found(); as f) {
          @if (visitExhibitionId() && !f.visited) {
            <button matButton="filled" type="button" (click)="markVisit()" [disabled]="busy()">
              Mark today's visit
            </button>
          } @else {
            <button matButton="filled" type="button" (click)="pickFound()">
              {{ data.pickLabel || 'Open customer' }}
            </button>
          }
        } @else {
          <button
            matButton="filled"
            type="submit"
            [disabled]="
              form.invalid || busy() || looking() || (changingNumber() && newMobile.invalid)
            "
          >
            Save
          </button>
        }
      </mat-dialog-actions>
    </form>
  `,
  styles: `
    .phone {
      display: flex;
      gap: 8px;
    }
    .phone .cc {
      flex: 0 0 120px;
    }
    .phone .num {
      flex: 1;
    }
    .note {
      margin: 0 0 8px;
    }
    .summary {
      border: 1px solid var(--mat-sys-outline-variant, #ccc);
      border-radius: 8px;
      padding: 8px 12px;
      margin: 0 0 12px;
    }
    .summary p {
      margin: 4px 0;
    }
    .summary ul {
      margin: 0 0 4px;
      padding-left: 20px;
    }
    .col {
      display: flex;
      flex-direction: column;
      gap: 4px;
      min-width: min(420px, 80vw);
    }
  `,
})
export class CustomerDialogComponent {
  protected readonly data = inject<CustomerDialogData>(MAT_DIALOG_DATA);
  private readonly ref = inject(MatDialogRef<CustomerDialogComponent, CustomerDialogResult>);
  private readonly api = inject(ExhibitionsApi);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly fmt = formatMobile;
  protected readonly codes = COUNTRY_CODES;
  private readonly waStatus = toSignal(
    this.api
      .whatsappStatus()
      .pipe(
        catchError(() =>
          of({ enabled: false, staff_otp_required: false, can_change_mobile: false }),
        ),
      ),
    { initialValue: { enabled: false, staff_otp_required: false, can_change_mobile: false } },
  );
  protected readonly waOn = computed(() => this.waStatus().enabled);
  /** The Settings switch: a new number needs a checked code before it can be saved. */
  protected readonly mustCheck = computed(() => !!this.waStatus().staff_otp_required);
  /** The customer saved for the typed number (their own number or one of the shop's other numbers). */
  protected readonly found = signal<Customer | null>(null);
  protected readonly looking = signal(false);
  /** Today's exhibition, offered (ticked) when the dialog is not opened from one. */
  protected readonly today = toSignal<Exhibition | null>(
    this.data.customer || this.data.exhibitionId
      ? of(null)
      : this.api.current().pipe(catchError(() => of(null))),
    { initialValue: null },
  );
  protected readonly visitToday = new FormControl(true, { nonNullable: true });
  private readonly visitTodayOn = toSignal(this.visitToday.valueChanges, { initialValue: true });
  /** The exhibition a save or "Mark today's visit" records the customer at; 0 for none. */
  protected readonly visitExhibitionId = computed(
    () => this.data.exhibitionId || (this.visitTodayOn() ? (this.today()?.id ?? 0) : 0),
  );
  protected readonly visitExhibitionName = computed(() =>
    this.data.exhibitionId
      ? this.data.exhibitionName || 'this exhibition'
      : (this.today()?.name ?? ''),
  );
  private lookupSub: Subscription | null = null;
  protected readonly codeSent = signal(false);
  protected readonly proof = signal('');
  protected readonly code = new FormControl('', { nonNullable: true });
  private lookedUp = '';
  /** Only the logins named on the server (CUSTOMER_MOBILE_EDITORS) may correct a saved number. */
  protected readonly mayChangeNumber = computed(() => !!this.waStatus().can_change_mobile);
  /** Admin only: the number of a saved customer is being corrected. */
  protected readonly changingNumber = signal(false);
  protected readonly newCc = new FormControl(DEFAULT_COUNTRY_CODE, { nonNullable: true });
  protected readonly newMobile = new FormControl('', {
    nonNullable: true,
    validators: [mobileValidator(() => this.newCc.value)],
  });
  private readonly c = this.data.customer;
  private readonly ccCtl = new FormControl(DEFAULT_COUNTRY_CODE, { nonNullable: true });
  protected readonly form = new FormGroup({
    name: new FormControl(this.c?.name ?? '', {
      nonNullable: true,
      validators: [Validators.required],
    }),
    cc: this.ccCtl,
    mobile: new FormControl(this.data.mobile ?? '', {
      nonNullable: true,
      validators: this.c ? [] : [mobileValidator(() => this.ccCtl.value)],
    }),
    city: new FormControl(this.c?.city ?? '', { nonNullable: true }),
    shop: new FormControl(this.c?.shop_name ?? '', { nonNullable: true }),
    type: new FormControl<CustomerType>(this.c?.customer_type ?? '', { nonNullable: true }),
    gst: new FormControl(this.c?.gst_number ?? '', { nonNullable: true }),
    consent: new FormControl(this.c?.whatsapp_consent ?? false, { nonNullable: true }),
  });

  /** Cities saved on earlier customers, most used first (Keyur, Dec 27: pick, don't type). */
  private readonly cities = toSignal(
    this.api.customerCities().pipe(catchError(() => of<string[]>([]))),
    { initialValue: [] as string[] },
  );
  private readonly cityTyped = toSignal(this.form.controls.city.valueChanges, {
    initialValue: this.form.controls.city.value,
  });
  protected readonly cityOptions = computed(() => citySuggestions(this.cities(), this.cityTyped()));

  protected startNumberChange(): void {
    this.newCc.setValue(this.c?.country_code || DEFAULT_COUNTRY_CODE);
    this.newMobile.setValue(this.c?.mobile ?? '');
    this.changingNumber.set(true);
  }

  protected numberError(cc: string, mobile: string): string {
    if (!mobile.trim()) return 'A mobile number is required';
    if (cc === '91' && !indianMobileOk(mobile))
      return 'An Indian mobile has 10 digits and starts with 6, 7, 8 or 9';
    return 'Check the number';
  }

  constructor() {
    // A change of country code checks the number again (India needs 10 digits).
    this.form.controls.cc.valueChanges
      .pipe(takeUntilDestroyed())
      .subscribe(() => this.form.controls.mobile.updateValueAndValidity({ emitEvent: false }));
    this.newCc.valueChanges
      .pipe(takeUntilDestroyed())
      .subscribe(() => this.newMobile.updateValueAndValidity());
    // Staff type the number first: as soon as it is a whole number, a returning customer's details are
    // filled in (no need to leave the field), and Save waits for the answer so nobody is added twice.
    // A change of the exhibition (today's loaded, or the tick) looks up again for its visit answer.
    if (!this.c) {
      merge(
        this.form.controls.mobile.valueChanges,
        this.form.controls.cc.valueChanges,
        toObservable(this.visitExhibitionId),
      )
        .pipe(debounceTime(350), takeUntilDestroyed())
        .subscribe(() => {
          const { cc, mobile } = this.form.getRawValue();
          if (wholeNumber(cc, mobile)) this.lookup();
          else this.forget();
        });
    }
  }

  /** A returning customer: show what is saved for the number, so staff mark the visit, not type it again. */
  lookup(): void {
    const { cc, mobile } = this.form.getRawValue();
    const eid = this.visitExhibitionId();
    const key = `${cc} ${mobile.trim()} ${eid}`;
    if (this.c || key === this.lookedUp) return;
    if (this.form.controls.mobile.invalid) {
      this.forget();
      return;
    }
    this.lookedUp = key;
    this.looking.set(true);
    this.lookupSub?.unsubscribe();
    this.lookupSub = this.api.lookupCustomer(cc, mobile, eid).subscribe({
      next: (c) => {
        this.looking.set(false);
        this.found.set(c);
      },
      // Not found (a new number) or the lookup failed: staff type the details; saving still finds a
      // returning customer on the server.
      error: () => {
        this.looking.set(false);
        this.forget();
        this.lookedUp = key;
      },
    });
  }

  /** The number changed away from a found customer: back to typing in a new one. */
  private forget(): void {
    this.lookedUp = '';
    this.found.set(null);
  }

  /** Reception's "Mark today's visit" for a found customer; nothing else about them changes. */
  markVisit(): void {
    const f = this.found();
    const eid = this.visitExhibitionId();
    if (!f || !eid) return;
    this.busy.set(true);
    this.error.set('');
    this.api.markVisit(eid, f.id).subscribe({
      next: (r) =>
        this.ref.close({
          ...f,
          ...r.customer,
          existing: true,
          visit_exhibition_id: eid,
          visit_already: r.already,
        }),
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }

  /** A found customer with no visit to mark: close with them as they are. */
  pickFound(): void {
    const f = this.found();
    if (!f) return;
    const eid = this.visitExhibitionId();
    this.ref.close({
      ...f,
      existing: true,
      visit_exhibition_id: eid && f.visited ? eid : undefined,
      visit_already: !!f.visited,
    });
  }

  sendCode(): void {
    const { cc, mobile } = this.form.getRawValue();
    this.busy.set(true);
    this.error.set('');
    this.api.staffSendOtp(cc, mobile).subscribe({
      next: () => {
        this.codeSent.set(true);
        this.busy.set(false);
      },
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }

  checkCode(): void {
    const { cc, mobile } = this.form.getRawValue();
    this.busy.set(true);
    this.error.set('');
    this.api.staffCheckOtp(cc, mobile, this.code.value.trim()).subscribe({
      next: (r) => {
        this.proof.set(r.otp_proof);
        this.form.controls.cc.disable();
        this.form.controls.mobile.disable();
        this.busy.set(false);
      },
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }

  save(): void {
    const v = this.form.getRawValue();
    const body = {
      name: v.name.trim(),
      country_code: v.cc,
      mobile: v.mobile,
      city: canonicalCity(this.cities(), v.city),
      shop_name: v.shop.trim(),
      customer_type: v.type,
      gst_number: v.gst.trim(),
      whatsapp_consent: v.consent,
    };
    this.busy.set(true);
    this.error.set('');
    const c = this.c;
    const eid = this.visitExhibitionId();
    const numberChanged =
      !!c &&
      this.changingNumber() &&
      (this.newCc.value !== c.country_code || this.newMobile.value.trim() !== c.mobile);
    const req = c
      ? numberChanged
        ? this.api
            .changeCustomerMobile(c.id, this.newCc.value, this.newMobile.value)
            .pipe(switchMap(() => this.api.updateCustomer(c.id, body)))
        : this.api.updateCustomer(c.id, body)
      : this.api.addCustomer({
          ...body,
          otp_proof: this.proof() || undefined,
          exhibition_id: eid || undefined,
        });
    req.subscribe({
      next: (r) =>
        this.ref.close(
          c ? r : { ...r, visit_exhibition_id: eid || undefined, visit_already: false },
        ),
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }
}
