import { Component, inject, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatSelectModule } from '@angular/material/select';
import { toApiError } from '../../core/errors';
import { CustomerImportResult, ExhibitionsApi } from '../../core/exhibitions-api';

const FIELDS: { key: string; label: string }[] = [
  { key: 'mobile', label: 'Mobile number (needed)' },
  { key: 'country_code', label: 'Country code (empty means +91)' },
  { key: 'name', label: 'Name' },
  { key: 'shop_name', label: 'Shop or firm' },
  { key: 'city', label: 'City' },
  { key: 'customer_type', label: 'Retail or wholesale' },
  { key: 'gst_number', label: 'GST number' },
];

/**
 * Imports the old visitor list from a sheet saved as CSV: choose which column is which, look at the
 * preview and the problem rows, then import. A number already in the list is updated, not added
 * twice, and imported numbers stay unchecked until the person proves them with a WhatsApp code.
 */
@Component({
  selector: 'app-customer-import-dialog',
  imports: [
    ReactiveFormsModule,
    MatButtonModule,
    MatDialogModule,
    MatFormFieldModule,
    MatSelectModule,
  ],
  template: `
    <h2 mat-dialog-title>Import customers from a sheet</h2>
    <mat-dialog-content class="col">
      <p class="muted">
        In Excel or Google Sheets use Save as, or Download, and pick CSV. Then choose the file here.
      </p>
      <input type="file" accept=".csv,text/csv" (change)="pick($event)" aria-label="CSV file" />
      @if (result(); as r) {
        @if (r.headings.length) {
          <form class="col" [formGroup]="mapping">
            @for (f of fields; track f.key) {
              <mat-form-field appearance="outline">
                <mat-label>{{ f.label }}</mat-label>
                <mat-select [formControlName]="f.key">
                  <mat-option value="">Not in the sheet</mat-option>
                  @for (h of r.headings; track h) {
                    <mat-option [value]="h">{{ h }}</mat-option>
                  }
                </mat-select>
              </mat-form-field>
            }
          </form>
        }
        @if (previewed()) {
          <p role="status">
            {{ r.committed ? 'Imported' : 'Ready to import' }}: {{ r.new }} new,
            {{ r.updated }} already in the list (updated), {{ r.problems.length }} rows with
            problems.
          </p>
          @if (r.problems.length) {
            <h3>Rows that will be left out</h3>
            <ul>
              @for (p of r.problems; track $index) {
                <li>Line {{ p.line }}: {{ p.message }}</li>
              }
            </ul>
          }
          @if (r.preview.length) {
            <h3>First rows</h3>
            <ul>
              @for (p of r.preview; track p.line) {
                <li>
                  {{ p.name }} · +{{ p.country_code }} {{ p.mobile }}
                  {{ p.shop_name ? '· ' + p.shop_name : '' }} {{ p.city ? '· ' + p.city : ''
                  }}{{ p.existing ? ' · already in the list' : '' }}
                </li>
              }
            </ul>
          }
        }
      }
      @if (error()) {
        <div class="error-box" role="alert">{{ error() }}</div>
      }
    </mat-dialog-content>
    <mat-dialog-actions align="end">
      <button matButton type="button" [mat-dialog-close]="result()?.committed">
        {{ result()?.committed ? 'Close' : 'Cancel' }}
      </button>
      @if (!result()?.committed) {
        <button matButton type="button" (click)="run(false)" [disabled]="!csv() || busy()">
          Preview
        </button>
        <button
          matButton="filled"
          type="button"
          (click)="run(true)"
          [disabled]="!previewed() || busy() || !(result()?.new || result()?.updated)"
        >
          Import
        </button>
      }
    </mat-dialog-actions>
  `,
  styles: `
    .col {
      display: flex;
      flex-direction: column;
      gap: 8px;
    }
  `,
})
export class CustomerImportDialogComponent {
  private readonly api = inject(ExhibitionsApi);
  protected readonly ref = inject(MatDialogRef<CustomerImportDialogComponent, boolean>);
  protected readonly fields = FIELDS;
  protected readonly csv = signal('');
  protected readonly result = signal<CustomerImportResult | null>(null);
  protected readonly previewed = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly mapping = new FormGroup(
    Object.fromEntries(FIELDS.map((f) => [f.key, new FormControl('', { nonNullable: true })])),
  );

  pick(ev: Event): void {
    const file = (ev.target as HTMLInputElement).files?.[0];
    if (!file) return;
    if (file.size > 5 * 1024 * 1024) {
      this.error.set('The sheet is over 5 MB; split it into smaller files.');
      return;
    }
    file.text().then((text) => {
      this.csv.set(text);
      this.previewed.set(false);
      this.error.set('');
      // An empty mapping asks for the headings and a guess of which column is which.
      this.api.importCustomers(text, {}, false).subscribe({
        next: (r) => {
          this.result.set(r);
          this.mapping.reset();
          this.mapping.patchValue(r.guess);
        },
        error: async (e) => this.error.set((await toApiError(e)).message),
      });
    });
  }

  run(commit: boolean): void {
    const m = Object.fromEntries(
      Object.entries(this.mapping.getRawValue()).filter(([, v]) => !!v),
    ) as Record<string, string>;
    this.busy.set(true);
    this.error.set('');
    this.api.importCustomers(this.csv(), m, commit).subscribe({
      next: (r) => {
        this.result.set(r);
        this.previewed.set(true);
        this.busy.set(false);
      },
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }
}
