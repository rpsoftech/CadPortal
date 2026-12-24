import { Component, inject, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSlideToggleModule } from '@angular/material/slide-toggle';
import { toApiError } from '../../core/errors';
import { Exhibition, ExhibitionsApi } from '../../core/exhibitions-api';

/** Creates an exhibition, or edits one (admin). */
@Component({
  selector: 'app-exhibition-dialog',
  imports: [
    ReactiveFormsModule,
    MatButtonModule,
    MatDialogModule,
    MatFormFieldModule,
    MatInputModule,
    MatSlideToggleModule,
  ],
  template: `
    <h2 mat-dialog-title>{{ data ? 'Edit ' + data.name : 'New exhibition' }}</h2>
    <form [formGroup]="form" (ngSubmit)="save()">
      <mat-dialog-content class="col">
        <mat-form-field appearance="outline">
          <mat-label>Name</mat-label>
          <input matInput formControlName="name" placeholder="GGJS December 2026" />
          <mat-error>A name is required</mat-error>
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Place</mat-label>
          <input matInput formControlName="place" />
        </mat-form-field>
        <div class="row">
          <mat-form-field appearance="outline">
            <mat-label>First day</mat-label>
            <input matInput type="date" formControlName="starts" />
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Last day</mat-label>
            <input matInput type="date" formControlName="ends" />
          </mat-form-field>
        </div>
        <mat-form-field appearance="outline">
          <mat-label>Announcement group link</mat-label>
          <input matInput formControlName="link" placeholder="https://chat.whatsapp.com/..." />
          <mat-hint>Shown to visitors after they fill in the form</mat-hint>
        </mat-form-field>
        <mat-slide-toggle formControlName="open">Visitor form open</mat-slide-toggle>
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
    .col {
      display: flex;
      flex-direction: column;
      gap: 4px;
      min-width: min(420px, 80vw);
    }
  `,
})
export class ExhibitionDialogComponent {
  protected readonly data = inject<Exhibition | null>(MAT_DIALOG_DATA);
  private readonly ref = inject(MatDialogRef<ExhibitionDialogComponent, Exhibition>);
  private readonly api = inject(ExhibitionsApi);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly form = new FormGroup({
    name: new FormControl(this.data?.name ?? '', {
      nonNullable: true,
      validators: [Validators.required],
    }),
    place: new FormControl(this.data?.place ?? '', { nonNullable: true }),
    starts: new FormControl(this.data?.starts_on ?? '', {
      nonNullable: true,
      validators: [Validators.required],
    }),
    ends: new FormControl(this.data?.ends_on ?? '', {
      nonNullable: true,
      validators: [Validators.required],
    }),
    link: new FormControl(this.data?.announcement_link ?? '', { nonNullable: true }),
    open: new FormControl(this.data?.form_open ?? true, { nonNullable: true }),
  });

  save(): void {
    const v = this.form.getRawValue();
    const body = {
      name: v.name.trim(),
      place: v.place.trim(),
      starts_on: v.starts,
      ends_on: v.ends,
      announcement_link: v.link.trim(),
      form_open: v.open,
    };
    this.busy.set(true);
    this.error.set('');
    (this.data ? this.api.update(this.data.id, body) : this.api.create(body)).subscribe({
      next: (e) => this.ref.close(e),
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }
}
