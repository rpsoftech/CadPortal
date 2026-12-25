import { Component, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatCardModule } from '@angular/material/card';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSelectModule } from '@angular/material/select';
import { COUNTRY_CODES, DEFAULT_COUNTRY_CODE } from '../../core/country-codes';
import { toApiError } from '../../core/errors';
import { CustomerType, ExhibitionsApi } from '../../core/exhibitions-api';

/** The number without its country code (picked beside it); spaces and dashes are fine. */
export const MOBILE_PATTERN = /^\s*(\+|00)?[\d\s\-().]{4,20}\s*$/;

/**
 * The visitor form a stall QR code opens: no sign-in. A visitor (or staff on their behalf) leaves
 * their details; the page never shows anyone's data, and says the same whether the number was new.
 * After sending it offers the announcement group link.
 */
@Component({
  selector: 'app-visit',
  imports: [
    ReactiveFormsModule,
    MatButtonModule,
    MatCardModule,
    MatCheckboxModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
    MatSelectModule,
  ],
  template: `
    <div class="wrap">
      <mat-card appearance="outlined">
        @if (exhibition.isLoading()) {
          <mat-progress-bar aria-label="Loading" mode="indeterminate" />
        } @else if (exhibition.error() || !exhibition.value()) {
          <mat-card-content>
            <h1>This form is not available</h1>
            <p>The link may be old. Please ask at the stall for the current QR code.</p>
          </mat-card-content>
        } @else if (exhibition.value(); as e) {
          <mat-card-header>
            <h1 mat-card-title>{{ e.name }}</h1>
            <p mat-card-subtitle>
              {{ e.place }}{{ e.place ? ' · ' : '' }}{{ dates(e.starts_on, e.ends_on) }}
            </p>
          </mat-card-header>
          @if (done()) {
            <mat-card-content>
              <p role="status" class="thanks">Thank you! We have your details.</p>
              @if (link()) {
                <p>Join our announcement group to see new designs first:</p>
                <a
                  matButton="filled"
                  class="join"
                  [href]="link()"
                  target="_blank"
                  rel="noopener noreferrer"
                  >Join the announcement group</a
                >
              }
              <p class="again">
                <button matButton type="button" (click)="reset()">Fill in for someone else</button>
              </p>
            </mat-card-content>
          } @else if (!e.open) {
            <mat-card-content>
              <p>This form is closed. Please ask at the stall.</p>
            </mat-card-content>
          } @else {
            <form [formGroup]="form" (ngSubmit)="submit()">
              <mat-card-content class="col">
                <p class="muted">Leave your details and we will share our new designs with you.</p>
                <mat-form-field appearance="outline">
                  <mat-label>Your name</mat-label>
                  <input matInput formControlName="name" autocomplete="name" required />
                  <mat-error>Please write your name</mat-error>
                </mat-form-field>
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
                    <mat-label>Mobile number (WhatsApp)</mat-label>
                    <input
                      matInput
                      formControlName="mobile"
                      type="tel"
                      inputmode="tel"
                      autocomplete="tel"
                      required
                    />
                    <mat-hint>Without the country code</mat-hint>
                    <mat-error>Please write a mobile number</mat-error>
                  </mat-form-field>
                </div>
                @if (e.otp_required && !proof()) {
                  @if (!codeSent()) {
                    <button
                      matButton="filled"
                      type="button"
                      (click)="sendCode()"
                      [disabled]="busy()"
                    >
                      Send me a code on WhatsApp
                    </button>
                  } @else {
                    <p class="muted">We sent a 6-digit code to +{{ codeTo() }} on WhatsApp.</p>
                    <mat-form-field appearance="outline">
                      <mat-label>Code from WhatsApp</mat-label>
                      <input
                        matInput
                        [formControl]="code"
                        inputmode="numeric"
                        autocomplete="one-time-code"
                        maxlength="6"
                      />
                    </mat-form-field>
                    <div class="row">
                      <button
                        matButton="filled"
                        type="button"
                        (click)="checkCode()"
                        [disabled]="busy()"
                      >
                        Check the code
                      </button>
                      <button matButton type="button" (click)="sendCode()" [disabled]="busy()">
                        Send again
                      </button>
                      <button matButton type="button" (click)="changeNumber()">
                        Change number
                      </button>
                    </div>
                  }
                  @if (error()) {
                    <div class="error-box" role="alert">{{ error() }}</div>
                  }
                } @else {
                  <mat-form-field appearance="outline">
                    <mat-label>City</mat-label>
                    <input matInput formControlName="city" autocomplete="address-level2" />
                  </mat-form-field>
                  <mat-form-field appearance="outline">
                    <mat-label>Shop or firm name</mat-label>
                    <input matInput formControlName="shop" autocomplete="organization" />
                  </mat-form-field>
                  <mat-form-field appearance="outline">
                    <mat-label>You are</mat-label>
                    <mat-select formControlName="type">
                      <mat-option value="">Prefer not to say</mat-option>
                      <mat-option value="retail">Retailer</mat-option>
                      <mat-option value="wholesale">Wholesaler</mat-option>
                    </mat-select>
                  </mat-form-field>
                  <!-- Left empty by people; filled only by bots, which are then ignored. -->
                  <div class="hp" aria-hidden="true">
                    <label
                      >Website <input tabindex="-1" autocomplete="off" formControlName="website"
                    /></label>
                  </div>
                  <mat-checkbox formControlName="consent">
                    Send me new designs and updates on WhatsApp
                  </mat-checkbox>
                  @if (error()) {
                    <div class="error-box" role="alert">{{ error() }}</div>
                  }
                }
              </mat-card-content>
              @if (!e.otp_required || proof()) {
                <mat-card-actions align="end">
                  <button matButton="filled" type="submit" [disabled]="busy()">Send</button>
                </mat-card-actions>
              }
            </form>
          }
        }
      </mat-card>
    </div>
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
    .wrap {
      max-width: 480px;
      margin: 16px auto;
      padding: 0 12px;
    }
    .col {
      display: flex;
      flex-direction: column;
      gap: 4px;
    }
    .thanks {
      font: var(--mat-sys-title-medium);
    }
    .join {
      width: 100%;
      min-height: 48px;
    }
    .again {
      margin-top: 16px;
    }
    .hp {
      position: absolute;
      left: -10000px;
      width: 1px;
      height: 1px;
      overflow: hidden;
    }
  `,
})
export class VisitComponent {
  private readonly api = inject(ExhibitionsApi);
  /** The route's :token (component input binding). */
  readonly token = input.required<string>();

  protected readonly exhibition = rxResource({
    params: () => this.token(),
    stream: ({ params }) => this.api.publicVisit(params),
  });
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly done = signal(false);
  protected readonly link = signal('');
  protected readonly codes = COUNTRY_CODES;
  protected readonly codeSent = signal(false);
  protected readonly codeTo = signal('');
  protected readonly proof = signal('');
  protected readonly code = new FormControl('', { nonNullable: true });

  protected readonly form = new FormGroup({
    name: new FormControl('', {
      nonNullable: true,
      validators: [Validators.required, Validators.maxLength(120)],
    }),
    cc: new FormControl(DEFAULT_COUNTRY_CODE, { nonNullable: true }),
    mobile: new FormControl('', {
      nonNullable: true,
      validators: [Validators.required, Validators.pattern(MOBILE_PATTERN)],
    }),
    city: new FormControl('', { nonNullable: true, validators: [Validators.maxLength(80)] }),
    shop: new FormControl('', { nonNullable: true, validators: [Validators.maxLength(120)] }),
    type: new FormControl<CustomerType>('', { nonNullable: true }),
    consent: new FormControl(true, { nonNullable: true }),
    website: new FormControl('', { nonNullable: true }),
  });

  protected dates(a: string, b: string): string {
    return a === b ? a : `${a} to ${b}`;
  }

  sendCode(): void {
    const { cc, mobile } = this.form.getRawValue();
    if (this.form.controls.mobile.invalid) {
      this.form.controls.mobile.markAsTouched();
      return;
    }
    this.busy.set(true);
    this.error.set('');
    this.api.visitorSendOtp(this.token(), cc, mobile).subscribe({
      next: (r) => {
        this.codeTo.set(`${r.country_code} ${r.mobile}`);
        this.codeSent.set(true);
        this.code.setValue('');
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
    this.api.visitorCheckOtp(this.token(), cc, mobile, this.code.value.trim()).subscribe({
      next: (r) => {
        this.proof.set(r.otp_proof);
        this.form.controls.cc.disable();
        this.form.controls.mobile.disable();
        if (r.known) {
          this.form.patchValue({
            name: r.known.name,
            city: r.known.city,
            shop: r.known.shop_name,
            type: r.known.customer_type,
          });
        }
        this.busy.set(false);
      },
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }

  changeNumber(): void {
    this.codeSent.set(false);
    this.error.set('');
  }

  submit(): void {
    if (this.form.invalid) {
      this.form.markAllAsTouched();
      return;
    }
    const v = this.form.getRawValue();
    this.busy.set(true);
    this.error.set('');
    this.api
      .submitVisit(this.token(), {
        name: v.name.trim(),
        country_code: v.cc,
        mobile: v.mobile,
        city: v.city.trim(),
        shop_name: v.shop.trim(),
        customer_type: v.type,
        whatsapp_consent: v.consent,
        otp_proof: this.proof() || undefined,
        website: v.website,
      })
      .subscribe({
        next: (r) => {
          this.link.set(r.announcement_link ?? '');
          this.done.set(true);
          this.busy.set(false);
        },
        error: async (e) => {
          this.error.set((await toApiError(e)).message);
          this.busy.set(false);
        },
      });
  }

  reset(): void {
    this.form.reset({
      name: '',
      cc: DEFAULT_COUNTRY_CODE,
      mobile: '',
      city: '',
      shop: '',
      type: '',
      consent: true,
      website: '',
    });
    this.form.controls.cc.enable();
    this.form.controls.mobile.enable();
    this.proof.set('');
    this.codeSent.set(false);
    this.code.setValue('');
    this.done.set(false);
  }
}
