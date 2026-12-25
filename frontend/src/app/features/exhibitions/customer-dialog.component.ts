import { Component, inject, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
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
        <mat-form-field appearance="outline">
          <mat-label>Name</mat-label>
          <input matInput formControlName="name" required />
          <mat-error>A name is required</mat-error>
        </mat-form-field>
        @if (data.customer) {
          <p class="muted">
            Mobile:
            <span class="mono">{{ fmt(data.customer.mobile, data.customer.country_code) }}</span>
            (cannot be changed)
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
              <input matInput formControlName="mobile" type="tel" inputmode="tel" required />
              <mat-hint>Without the country code</mat-hint>
              <mat-error>A mobile number is required</mat-error>
            </mat-form-field>
          </div>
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
        <button matButton="filled" type="submit" [disabled]="form.invalid || busy()">Save</button>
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
  private readonly c = this.data.customer;
  protected readonly form = new FormGroup({
    name: new FormControl(this.c?.name ?? '', {
      nonNullable: true,
      validators: [Validators.required],
    }),
    cc: new FormControl(DEFAULT_COUNTRY_CODE, { nonNullable: true }),
    mobile: new FormControl(this.data.mobile ?? '', {
      nonNullable: true,
      validators: this.c ? [] : [Validators.required, Validators.pattern(MOBILE_PATTERN)],
    }),
    city: new FormControl(this.c?.city ?? '', { nonNullable: true }),
    shop: new FormControl(this.c?.shop_name ?? '', { nonNullable: true }),
    type: new FormControl<CustomerType>(this.c?.customer_type ?? '', { nonNullable: true }),
    gst: new FormControl(this.c?.gst_number ?? '', { nonNullable: true }),
    consent: new FormControl(this.c?.whatsapp_consent ?? false, { nonNullable: true }),
  });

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
    const req = this.c
      ? this.api.updateCustomer(this.c.id, body)
      : this.api.addCustomer({ ...body, exhibition_id: this.data.exhibitionId });
    req.subscribe({
      next: (c) => this.ref.close(c),
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }
}
