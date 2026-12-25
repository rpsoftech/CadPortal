import { DatePipe } from '@angular/common';
import { Component, inject, input, output, signal } from '@angular/core';
import { FormArray, FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { MatSnackBar } from '@angular/material/snack-bar';
import { COUNTRY_CODES, DEFAULT_COUNTRY_CODE } from '../../core/country-codes';
import { toApiError } from '../../core/errors';
import { ExhibitionsApi, ShopContact, formatMobile } from '../../core/exhibitions-api';

export const WA_STATUS: Record<string, string> = {
  unknown: 'WhatsApp not known yet',
  on_whatsapp: 'On WhatsApp',
  not_on_whatsapp: 'Not on WhatsApp',
};

type ContactRow = FormGroup<{
  name: FormControl<string>;
  role: FormControl<string>;
  cc: FormControl<string>;
  mobile: FormControl<string>;
}>;

function contactRow(): ContactRow {
  return new FormGroup({
    name: new FormControl('', { nonNullable: true }),
    role: new FormControl('owner', { nonNullable: true }),
    cc: new FormControl(DEFAULT_COUNTRY_CODE, { nonNullable: true }),
    mobile: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
  });
}

/**
 * A shop's other numbers (owners, partners, a manager), added by staff. Each shows whether it is on
 * WhatsApp (from the first message's answer), whether staff checked it against the visiting card,
 * and whether the person asked for no messages.
 */
@Component({
  selector: 'app-shop-contacts',
  imports: [
    DatePipe,
    ReactiveFormsModule,
    MatButtonModule,
    MatCheckboxModule,
    MatFormFieldModule,
    MatInputModule,
    MatSelectModule,
  ],
  template: `
    <ul class="contacts">
      @for (k of contacts(); track k.id) {
        <li>
          <strong>{{ k.name || 'No name' }}</strong>
          {{ k.role ? '(' + k.role + ')' : '' }}
          <span class="mono">{{ fmt(k.mobile, k.country_code) }}</span>
          · {{ waStatus[k.whatsapp_status] }}
          <mat-checkbox
            [checked]="!!k.staff_checked_at"
            (change)="mark(k, $event.checked, k.opted_out)"
            >Checked with visiting card</mat-checkbox
          >
          @if (k.staff_checked_at) {
            <span class="muted"
              >{{ k.staff_checked_by_name }} · {{ k.staff_checked_at | date: 'd MMM HH:mm' }}</span
            >
          }
          <mat-checkbox
            [checked]="k.opted_out"
            (change)="mark(k, !!k.staff_checked_at, $event.checked)"
            >No messages</mat-checkbox
          >
          <button matButton type="button" (click)="remove(k)">Remove</button>
        </li>
      } @empty {
        <li class="muted">No other numbers yet.</li>
      }
    </ul>
    <form [formGroup]="form" (submit)="$event.preventDefault(); add()">
      @for (row of rows.controls; track $index; let i = $index) {
        <div class="row" [formGroup]="row">
          <mat-form-field appearance="outline">
            <mat-label>Name</mat-label>
            <input matInput formControlName="name" />
          </mat-form-field>
          <mat-form-field appearance="outline" class="role">
            <mat-label>Role</mat-label>
            <mat-select formControlName="role">
              <mat-option value="owner">Owner</mat-option>
              <mat-option value="partner">Partner</mat-option>
              <mat-option value="manager">Manager</mat-option>
              <mat-option value="staff">Staff</mat-option>
              <mat-option value="other">Other</mat-option>
            </mat-select>
          </mat-form-field>
          <mat-form-field appearance="outline" class="cc">
            <mat-label>Code</mat-label>
            <mat-select formControlName="cc">
              @for (k of codes; track k.code) {
                <mat-option [value]="k.code">+{{ k.code }} {{ k.name }}</mat-option>
              }
            </mat-select>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Mobile number</mat-label>
            <input matInput formControlName="mobile" type="tel" inputmode="tel" />
          </mat-form-field>
          @if (rows.length > 1) {
            <button matButton type="button" (click)="rows.removeAt(i)">Remove line</button>
          }
        </div>
      }
      @if (taken(); as t) {
        <div class="error-box" role="alert">
          {{ t.message }}
          @if (t.movable) {
            <button matButton type="button" (click)="add(true)">Move it to this shop</button>
          }
        </div>
      }
      <div class="row">
        <button
          matButton
          type="button"
          (click)="rows.push(newRow())"
          [disabled]="rows.length >= 10"
        >
          Another number
        </button>
        <button matButton="tonal" type="submit" [disabled]="busy() || rows.invalid">
          Add numbers
        </button>
      </div>
      <p class="muted">
        One welcome message goes to all the new numbers at once; its answer shows which are on
        WhatsApp.
      </p>
    </form>
  `,
  styles: `
    .contacts {
      padding-left: 16px;
    }
    .contacts li {
      margin-bottom: 6px;
    }
    .role {
      width: 130px;
    }
    .cc {
      width: 120px;
    }
  `,
})
export class ShopContactsComponent {
  private readonly api = inject(ExhibitionsApi);
  private readonly snack = inject(MatSnackBar);
  readonly customerId = input.required<number>();
  readonly contacts = input.required<ShopContact[]>();
  readonly changed = output<void>();
  protected readonly fmt = formatMobile;
  protected readonly codes = COUNTRY_CODES;
  protected readonly waStatus = WA_STATUS;
  protected readonly busy = signal(false);
  protected readonly taken = signal<{ message: string; movable: boolean } | null>(null);
  protected readonly newRow = contactRow;
  protected readonly rows = new FormArray<ContactRow>([contactRow()]);
  protected readonly form = new FormGroup({ rows: this.rows });

  add(move = false): void {
    const contacts = this.rows.getRawValue().map((r) => ({
      name: r.name.trim(),
      role: r.role,
      country_code: r.cc,
      mobile: r.mobile,
    }));
    this.busy.set(true);
    this.taken.set(null);
    this.api.addContacts(this.customerId(), contacts, move).subscribe({
      next: () => {
        this.rows.clear();
        this.rows.push(contactRow());
        this.busy.set(false);
        this.changed.emit();
      },
      error: async (e) => {
        const err = await toApiError(e);
        const body = (e as { error?: { number_taken?: { movable: boolean } } }).error;
        this.taken.set({ message: err.message, movable: !!body?.number_taken?.movable });
        this.busy.set(false);
      },
    });
  }

  mark(k: ShopContact, staffChecked: boolean, optedOut: boolean): void {
    this.api
      .updateContact(this.customerId(), k.id, {
        name: k.name,
        role: k.role,
        staff_checked: staffChecked,
        opted_out: optedOut,
      })
      .subscribe({
        next: () => this.changed.emit(),
        error: async (e) => this.snack.open((await toApiError(e)).message, 'OK'),
      });
  }

  remove(k: ShopContact): void {
    if (!confirm(`Remove ${formatMobile(k.mobile, k.country_code)} from this shop?`)) return;
    this.api.deleteContact(this.customerId(), k.id).subscribe({
      next: () => this.changed.emit(),
      error: async (e) => this.snack.open((await toApiError(e)).message, 'OK'),
    });
  }
}
