import { Component, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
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
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { COUNTRY_CODES, DEFAULT_COUNTRY_CODE } from '../../core/country-codes';
import { toApiError } from '../../core/errors';
import { Customer, CustomerType, ExhibitionsApi, formatMobile } from '../../core/exhibitions-api';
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
  /** Record a new customer as a visitor of this exhibition. */
  exhibitionId?: number;
  /** Prefill the mobile number (from a search that found nobody). */
  mobile?: string;
}

/** Adds a customer typed in by staff, or edits one. The mobile number cannot be changed later. */
@Component({
  selector: 'app-customer-dialog',
  imports: [
    ReactiveFormsModule,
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
          } @else if (shopNumber(); as f) {
            <p class="note" role="alert">
              This number is saved as a shop number of {{ f.name
              }}{{ f.shop_name ? ' (' + f.shop_name + ')' : ''
              }}{{ f.matched_contact?.name ? ', for ' + f.matched_contact?.name : '' }}. Pick
              {{ f.name }} instead of adding them again.
            </p>
          } @else if (found(); as f) {
            <p class="note" role="status">
              Already in the list as {{ f.name }}. Their details are filled in; your changes are
              saved to the same customer.
            </p>
          }
          @if (waOn()) {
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
        @if (!data.customer) {
          <mat-form-field appearance="outline">
            <mat-label>Name</mat-label>
            <input matInput formControlName="name" required />
            <mat-error>A name is required</mat-error>
          </mat-form-field>
        }
        <mat-form-field appearance="outline">
          <mat-label>City</mat-label>
          <input matInput formControlName="city" />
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
        <mat-checkbox formControlName="consent">Agreed to get new designs on WhatsApp</mat-checkbox>
        @if (error()) {
          <div class="error-box" role="alert">{{ error() }}</div>
        }
      </mat-dialog-content>
      <mat-dialog-actions align="end">
        <button matButton type="button" mat-dialog-close>Cancel</button>
        <button
          matButton="filled"
          type="submit"
          [disabled]="
            form.invalid ||
            busy() ||
            looking() ||
            !!shopNumber() ||
            (changingNumber() && newMobile.invalid)
          "
        >
          Save
        </button>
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
  private readonly ref = inject(MatDialogRef<CustomerDialogComponent, Customer>);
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
  protected readonly found = signal<Customer | null>(null);
  /** The number is one of another customer's shop numbers: that customer, so staff pick them instead. */
  protected readonly shopNumber = signal<Customer | null>(null);
  protected readonly looking = signal(false);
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
    if (!this.c) {
      merge(this.form.controls.mobile.valueChanges, this.form.controls.cc.valueChanges)
        .pipe(debounceTime(350), takeUntilDestroyed())
        .subscribe(() => {
          const { cc, mobile } = this.form.getRawValue();
          if (wholeNumber(cc, mobile)) this.lookup();
          else this.forget();
        });
    }
  }

  /** A returning customer: fill in what is saved for the number, so staff need not type it again. */
  lookup(): void {
    const { cc, mobile } = this.form.getRawValue();
    const key = `${cc} ${mobile.trim()}`;
    if (this.c || key === this.lookedUp) return;
    if (this.form.controls.mobile.invalid) {
      this.forget();
      return;
    }
    this.lookedUp = key;
    this.looking.set(true);
    this.lookupSub?.unsubscribe();
    this.lookupSub = this.api.lookupCustomer(cc, mobile).subscribe({
      next: (c) => {
        this.looking.set(false);
        if (c.matched_contact) {
          this.forget();
          this.lookedUp = key;
          this.shopNumber.set(c);
          return;
        }
        this.shopNumber.set(null);
        this.found.set(c);
        this.form.patchValue({
          name: c.name,
          city: c.city,
          shop: c.shop_name,
          type: c.customer_type,
          gst: c.gst_number,
          consent: c.whatsapp_consent,
        });
        if (c.whatsapp_verified_at) this.proof.set('');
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

  /** The number changed away from a found customer: their details must not be saved under it. */
  private forget(): void {
    this.lookedUp = '';
    this.shopNumber.set(null);
    if (this.found()) {
      this.found.set(null);
      this.form.patchValue({ name: '', city: '', shop: '', type: '', gst: '', consent: false });
    }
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
      city: v.city.trim(),
      shop_name: v.shop.trim(),
      customer_type: v.type,
      gst_number: v.gst.trim(),
      whatsapp_consent: v.consent,
    };
    this.busy.set(true);
    this.error.set('');
    const found = this.found();
    const c = this.c;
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
      : this.api
          .addCustomer({
            ...body,
            otp_proof: this.proof() || undefined,
            exhibition_id: this.data.exhibitionId,
          })
          .pipe(
            // A returning customer: adding records the visit; the edits go to the same record.
            switchMap((c) => (found && c.existing ? this.api.updateCustomer(c.id, body) : of(c))),
          );
    req.subscribe({
      next: (c) => this.ref.close(c),
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }
}
